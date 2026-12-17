package handlers

import (
	"context"
	"errors"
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
	got, err := h.getDeparturesCached(context.Background(), now)
	if err != nil || len(got) != 1 || calls != 1 {
		t.Fatalf("first fetch failed: len=%d calls=%d err=%v", len(got), calls, err)
	}

	// Second call within TTL hits cache without calling upstream.
	got, err = h.getDeparturesCached(context.Background(), now.Add(15*time.Second))
	if err != nil || len(got) != 1 || calls != 1 {
		t.Fatalf("expected cache hit: len=%d calls=%d err=%v", len(got), calls, err)
	}

	// After TTL, upstream returns 429 -> serves stale cache instead of 502.
	failNext = true
	got, err = h.getDeparturesCached(context.Background(), now.Add(45*time.Second))
	if err != nil || len(got) != 1 || calls != 2 {
		t.Fatalf("expected stale fallback on 429: len=%d calls=%d err=%v", len(got), calls, err)
	}

	// Beyond maxStale, upstream error is surfaced.
	_, err = h.getDeparturesCached(context.Background(), now.Add(10*time.Minute))
	if err == nil {
		t.Fatalf("expected error once cache exceeds maxStale")
	}
}
