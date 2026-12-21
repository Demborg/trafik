package handlers

import (
	"context"
	"errors"
	"math"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/demborg/trafik/backend/internal/sl"
)

func makeDep(mode, line, dest string, dirCode int, expected time.Time) sl.Departure {
	var d sl.Departure
	d.Line.TransportMode = mode
	d.Line.Designation = line
	d.Destination = dest
	d.DirectionCode = dirCode
	d.ExpectedTime.Time = expected
	return d
}

func TestBuildNorthbound(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 45, 0, 0, time.UTC)

	deps := []sl.Departure{
		makeDep("METRO", "17", "Skarpnäck", 2, now.Add(2*time.Minute)),
		makeDep("BUS", "161", "Gröndal", 1, now.Add(1*time.Minute)),
		makeDep("METRO", "17", "Hässelby strand", 1, now.Add(9*time.Minute)),
		makeDep("METRO", "17", "Åkeshov", 1, now.Add(-1*time.Minute)), // past
		makeDep("METRO", "17", "Åkeshov", 1, now.Add(4*time.Minute)),
		makeDep("METRO", "17", "Odenplan", 1, now.Add(15*time.Minute)),
	}

	got := buildNorthbound(deps, now)
	if len(got) != 3 {
		t.Fatalf("expected 3 northbound metro departures, got %d: %+v", len(got), got)
	}
	wantDests := []string{"Åkeshov", "Hässelby strand", "Odenplan"}
	for i, want := range wantDests {
		if got[i].Destination != want {
			t.Errorf("index %d: got destination %q, want %q", i, got[i].Destination, want)
		}
	}
}

func TestSuggestedSleep(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 45, 0, 0, time.UTC)

	if got := suggestedSleep(nil, now); got != 600 {
		t.Errorf("empty departures: got %d, want 600", got)
	}
	if got := suggestedSleep([]departureView{{Departure: now.Add(2 * time.Minute).Unix()}}, now); got != 120 {
		t.Errorf("imminent departure: got %d, want 120", got)
	}
	if got := suggestedSleep([]departureView{{Departure: now.Add(8 * time.Minute).Unix()}}, now); got != 300 {
		t.Errorf("8 min away: got %d, want 300", got)
	}
	if got := suggestedSleep([]departureView{{Departure: now.Add(20 * time.Minute).Unix()}}, now); got != 600 {
		t.Errorf("20 min away: got %d, want 600", got)
	}
}

func TestParseSMHIWeather(t *testing.T) {
	payload := `{
		"timeSeries": [
			{"time": "2026-12-17T09:00:00Z", "data": {"air_temperature": 2.8, "wind_speed": 2.4, "precipitation_amount_mean": 0.0, "symbol_code": 6}},
			{"time": "2026-12-17T12:00:00Z", "data": {"air_temperature": 3.6, "wind_speed": 3.1, "precipitation_amount_mean": 0.2, "symbol_code": 5}},
			{"time": "2026-12-17T15:00:00Z", "data": {"air_temperature": 1.4, "wind_speed": 4.0, "precipitation_amount_mean": 0.8, "symbol_code": 18}},
			{"time": "2026-12-17T18:00:00Z", "data": {"air_temperature": -0.6, "wind_speed": 2.0, "precipitation_amount_mean": 0.4, "symbol_code": 25}}
		]
	}`

	now := time.Date(2026, 12, 17, 9, 15, 0, 0, time.UTC)
	got, err := parseSMHIWeather(strings.NewReader(payload), now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Temp != 3 || got.Symbol != 6 || got.Label != "mulet" || got.Wind != 2 {
		t.Errorf("unexpected current weather: %+v", got)
	}
	if len(got.Later) != 3 {
		t.Fatalf("expected 3 forecast slots, got %d", len(got.Later))
	}
	if got.Later[0].Hour != 13 || got.Later[0].Temp != 4 || got.Later[0].Symbol != 5 {
		t.Errorf("unexpected first slot: %+v", got.Later[0])
	}
	if got.Later[2].Hour != 19 || got.Later[2].Temp != -1 || got.Later[2].Symbol != 25 {
		t.Errorf("unexpected third slot: %+v", got.Later[2])
	}
}

func TestDeparturesCacheAndStaleFallback(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	sample := []sl.Departure{makeDep("METRO", "17", "Åkeshov", 1, now.Add(5*time.Minute))}

	calls := 0
	failNext := false
	h := &Handler{
		fetchSL: func(ctx context.Context) ([]sl.Departure, error) {
			calls++
			if failNext {
				return nil, errors.New("SL API returned 429")
			}
			return sample, nil
		},
	}

	// First call populates cache.
	got, hit, err := h.getDeparturesCached(context.Background(), now)
	if err != nil || hit || len(got) != 1 || calls != 1 {
		t.Fatalf("first fetch failed: len=%d hit=%v calls=%d err=%v", len(got), hit, calls, err)
	}

	// Second call within TTL hits cache without calling upstream.
	got, hit, err = h.getDeparturesCached(context.Background(), now.Add(15*time.Second))
	if err != nil || !hit || len(got) != 1 || calls != 1 {
		t.Fatalf("expected cache hit: len=%d hit=%v calls=%d err=%v", len(got), hit, calls, err)
	}

	// After TTL, upstream returns 429 -> serves stale cache instead of 502.
	failNext = true
	got, hit, err = h.getDeparturesCached(context.Background(), now.Add(45*time.Second))
	if err != nil || !hit || len(got) != 1 || calls != 2 {
		t.Fatalf("expected stale fallback on 429: len=%d hit=%v calls=%d err=%v", len(got), hit, calls, err)
	}

	// Beyond maxStale, upstream error is surfaced.
	_, _, err = h.getDeparturesCached(context.Background(), now.Add(10*time.Minute))
	if err == nil {
		t.Fatalf("expected error once cache exceeds maxStale")
	}
}

func TestParseTelemetryInput(t *testing.T) {
	browserReq := httptest.NewRequest("GET", "/departures", nil)
	if parseTelemetryInput(browserReq).isDevice() {
		t.Fatalf("expected browser request without params not to be treated as device")
	}

	devReq := httptest.NewRequest("GET", "/departures?v_bat=3.91&p_bat=74&version=abc1234&dev=a1b2c3&boot=42&rst=deepsleep&rssi=-59&wifi_conn_ms=850&wakes=4&net_fail=1&epd_full=1&epd_part=3&epd_skip=0&wifi_ms=2100&http_ms=420&epd_ms=4800&awake_ms=7200&sleep_s=240", nil)
	in := parseTelemetryInput(devReq)
	if !in.isDevice() || !in.hasRich {
		t.Fatalf("expected rich device telemetry: %+v", in)
	}
	if in.deviceID != "a1b2c3" || in.bootCount != 42 || in.rssi != -59 || in.wakes != 4 || in.netFail != 1 || in.epdPart != 3 || in.sleepSec != 240 {
		t.Fatalf("unexpected parsed fields: %+v", in)
	}
}

func TestDownsamplePointsUniform(t *testing.T) {
	base := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	pts := make([]BatteryPoint, 599)
	for i := range pts {
		pts[i] = BatteryPoint{Timestamp: base.Add(time.Duration(i) * time.Minute), VBat: 4.0}
	}

	got := downsamplePoints(pts, 300)
	if len(got) != 300 {
		t.Fatalf("expected exactly 300 downsampled points for 599 input points, got %d", len(got))
	}
	if !got[0].Timestamp.Equal(pts[0].Timestamp) {
		t.Errorf("first point timestamp mismatch")
	}
	if !got[len(got)-1].Timestamp.Equal(pts[len(pts)-1].Timestamp) {
		t.Errorf("last point timestamp mismatch")
	}
}

func TestBuildTelemetryResponseSummaryAndVersions(t *testing.T) {
	base := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)

	// 400 rich points for hallway device (exceeds 300 downsample cap) + 2 USB points for dev unit.
	var all []BatteryPoint
	for i := 0; i < 400; i++ {
		version := "v1"
		if i >= 200 {
			version = "v2"
		}
		rst := "deepsleep"
		if i == 0 {
			rst = "poweron"
		} else if i == 250 {
			rst = "brownout"
		}
		// 4 minutes between polls (240s), linear drain of 0.0005V / poll (~0.18V / day)
		all = append(all, BatteryPoint{
			VBat:            4.10 - float64(i)*0.0005,
			PBat:            90 - i/10,
			Version:         version,
			Timestamp:       base.Add(time.Duration(i) * 4 * time.Minute),
			DeviceID:        "hall01",
			BootCount:       i * 4,
			ResetReason:     rst,
			RSSI:            -60,
			WifiConnMs:      900,
			Wakes:           4,
			NetFail:         0,
			EpdFull:         0,
			EpdPart:         4,
			EpdSkip:         0,
			WifiMs:          1400,
			HttpMs:          400,
			EpdMs:           3600,
			AwakeMs:         5400,
			SleepSec:        240,
			SuggestedSleepS: 240,
			ReqMs:           80,
			SLCacheHit:      i%2 == 0,
		})
	}
	all = append(all, BatteryPoint{
		VBat:      0.40,
		PBat:      0,
		Version:   "v2",
		Timestamp: base.Add(10 * time.Minute),
		DeviceID:  "dev002",
	})

	resp := buildTelemetryResponse(all, "hall01")
	if len(resp.Devices) != 2 || resp.Devices[0] != "dev002" || resp.Devices[1] != "hall01" {
		t.Fatalf("unexpected devices list: %+v", resp.Devices)
	}
	if resp.TotalPoints != 400 {
		t.Fatalf("expected 400 total points for hall01, got %d", resp.TotalPoints)
	}
	if len(resp.Points) != 300 {
		t.Fatalf("expected 300 downsampled chart points, got %d", len(resp.Points))
	}

	// True undownsampled median poll interval must still be 240s despite downsampling!
	if resp.Summary.MedianPollS != 240 {
		t.Errorf("expected undownsampled median poll 240s, got %.1f", resp.Summary.MedianPollS)
	}
	if resp.Summary.WakesPerPoll != 4 {
		t.Errorf("expected 4 wakes/poll, got %.2f", resp.Summary.WakesPerPoll)
	}
	if resp.Summary.Resets != 2 || resp.Summary.Brownouts != 1 {
		t.Errorf("expected 2 resets and 1 brownout, got resets=%d brownouts=%d", resp.Summary.Resets, resp.Summary.Brownouts)
	}
	if resp.Summary.Power == nil || resp.Summary.Power.TotalMAhDay <= 0 {
		t.Fatalf("expected non-nil power budget: %+v", resp.Summary.Power)
	}
	if math.Abs(resp.Summary.SLCacheHitPct-50.0) > 0.2 {
		t.Errorf("expected ~50%% SL cache hit rate, got %.1f%%", resp.Summary.SLCacheHitPct)
	}
	if len(resp.ByVersion) != 2 || resp.ByVersion[0].Version != "v1" || resp.ByVersion[1].Version != "v2" {
		t.Fatalf("unexpected version summaries: %+v", resp.ByVersion)
	}
	if resp.Summary.MeasuredMvDay <= 0 {
		t.Errorf("expected positive measured mV/day drain, got %.1f", resp.Summary.MeasuredMvDay)
	}
}

func TestBatchedTelemetryPolls(t *testing.T) {
	base := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	pts := []BatteryPoint{
		{
			VBat:            4.10,
			PBat:            92,
			Version:         "batch1",
			Timestamp:       base,
			DeviceID:        "hall01",
			SuggestedSleepS: 180,
		},
		{
			VBat:            4.10,
			PBat:            92,
			Version:         "batch1",
			Timestamp:       base.Add(15 * time.Minute),
			DeviceID:        "hall01",
			Polls:           5,
			Wakes:           15,
			EpdPart:         15,
			WifiMs:          10000, // 2000 ms avg per poll across 5 polls
			HttpMs:          7500,  // 1500 ms avg per poll across 5 polls
			EpdMs:           19500,
			AwakeMs:         30000,
			SleepSec:        900,
			SuggestedSleepS: 180,
		},
	}

	resp := buildTelemetryResponse(pts, "hall01")
	if resp.Summary.RichPolls != 5 {
		t.Errorf("expected RichPolls=5, got %d", resp.Summary.RichPolls)
	}
	if resp.Summary.WakesPerPoll != 3 {
		t.Errorf("expected WakesPerPoll=3, got %.2f", resp.Summary.WakesPerPoll)
	}
	if resp.Summary.AvgHttpMs != 1500 {
		t.Errorf("expected AvgHttpMs=1500, got %.1f", resp.Summary.AvgHttpMs)
	}
	// Per-poll interval = (900s + 30s) / 5 = 186s (NOT 900s!)
	if resp.Summary.MedianPollS != 186 {
		t.Errorf("expected MedianPollS=186s for batched 5-poll upload, got %.1f", resp.Summary.MedianPollS)
	}
}
