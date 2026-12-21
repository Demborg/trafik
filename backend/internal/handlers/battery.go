package handlers

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
)

const (
	// Estimated ESP32-C3 + Waveshare 4.26" e-ink current draw constants used for
	// subsystem power share estimation (clearly labeled as model estimates in UI).
	estWifiCurrentMA   = 110.0
	estEpdCurrentMA    = 35.0
	estCpuCurrentMA    = 25.0
	estSleepCurrentMA  = 0.10
	batteryCapacityMAh = 2000.0
	usbVoltageCutoff   = 2.50
	maxTelemetryPoints = 300
)

type BatteryPoint struct {
	VBat            float64   `json:"v_bat" firestore:"v_bat"`
	PBat            int       `json:"p_bat" firestore:"p_bat"`
	Version         string    `json:"version" firestore:"version"`
	Timestamp       time.Time `json:"timestamp" firestore:"timestamp"`
	DeviceID        string    `json:"device_id,omitempty" firestore:"device_id"`
	BootCount       int       `json:"boot_count,omitempty" firestore:"boot_count"`
	ResetReason     string    `json:"reset_reason,omitempty" firestore:"reset_reason"`
	RSSI            int       `json:"rssi,omitempty" firestore:"rssi"`
	WifiConnMs      int       `json:"wifi_conn_ms,omitempty" firestore:"wifi_conn_ms"`
	Polls           int       `json:"polls,omitempty" firestore:"polls"`
	Wakes           int       `json:"wakes,omitempty" firestore:"wakes"`
	NetFail         int       `json:"net_fail,omitempty" firestore:"net_fail"`
	EpdFull         int       `json:"epd_full,omitempty" firestore:"epd_full"`
	EpdPart         int       `json:"epd_part,omitempty" firestore:"epd_part"`
	EpdSkip         int       `json:"epd_skip,omitempty" firestore:"epd_skip"`
	WifiMs          int       `json:"wifi_ms,omitempty" firestore:"wifi_ms"`
	HttpMs          int       `json:"http_ms,omitempty" firestore:"http_ms"`
	EpdMs           int       `json:"epd_ms,omitempty" firestore:"epd_ms"`
	AwakeMs         int       `json:"awake_ms,omitempty" firestore:"awake_ms"`
	SleepSec        int       `json:"sleep_s,omitempty" firestore:"sleep_s"`
	SuggestedSleepS int       `json:"suggested_sleep_s,omitempty" firestore:"suggested_sleep_s"`
	ReqMs           int       `json:"req_ms,omitempty" firestore:"req_ms"`
	SLCacheHit      bool      `json:"sl_cache_hit,omitempty" firestore:"sl_cache_hit"`
	WeatherCacheHit bool      `json:"weather_cache_hit,omitempty" firestore:"weather_cache_hit"`

	// Computed over undownsampled points before downsampling.
	ActualIntervalS int `json:"actual_interval_s,omitempty" firestore:"-"`
}

type PowerBudget struct {
	WifiMAhDay      float64 `json:"wifi_mah_day"`
	EpdMAhDay       float64 `json:"epd_mah_day"`
	CpuMAhDay       float64 `json:"cpu_mah_day"`
	SleepMAhDay     float64 `json:"sleep_mah_day"`
	TotalMAhDay     float64 `json:"total_mah_day"`
	EstDaysOn2000mA float64 `json:"est_days_on_2000mah"`
}

type TelemetrySummary struct {
	Polls            int          `json:"polls"`
	RichPolls        int          `json:"rich_polls"`
	HasRichTelemetry bool         `json:"has_rich_telemetry"`
	WindowHours      float64      `json:"window_hours"`
	MedianPollS      float64      `json:"median_poll_s"`
	AvgSuggestedS    float64      `json:"avg_suggested_s"`
	PollAdherence    float64      `json:"poll_adherence"`
	TotalWakes       int          `json:"total_wakes"`
	WakesPerPoll     float64      `json:"wakes_per_poll"`
	NetFails         int          `json:"net_fails"`
	Resets           int          `json:"resets"`
	Brownouts        int          `json:"brownouts"`
	EpdFull          int          `json:"epd_full"`
	EpdPart          int          `json:"epd_part"`
	EpdSkip          int          `json:"epd_skip"`
	AvgEpdMs         float64      `json:"avg_epd_ms"`
	TotalSleepS      int          `json:"total_sleep_s"`
	TotalAwakeMs     int          `json:"total_awake_ms"`
	TotalWifiMs      int          `json:"total_wifi_ms"`
	TotalHttpMs      int          `json:"total_http_ms"`
	TotalEpdMs       int          `json:"total_epd_ms"`
	TotalOtherCpuMs  int          `json:"total_other_cpu_ms"`
	DutyCyclePct     float64      `json:"duty_cycle_pct"`
	AvgWifiConnMs    float64      `json:"avg_wifi_conn_ms"`
	AvgHttpMs        float64      `json:"avg_http_ms"`
	AvgRSSI          float64      `json:"avg_rssi"`
	AvgReqMs         float64      `json:"avg_req_ms"`
	SLCacheHitPct    float64      `json:"sl_cache_hit_pct"`
	Power            *PowerBudget `json:"power,omitempty"`
	MeasuredPctDay   float64      `json:"measured_pct_day,omitempty"`
	MeasuredMvDay    float64      `json:"measured_mv_day,omitempty"`
	MeasuredDaysLeft float64      `json:"measured_days_left,omitempty"`
}

type VersionSummary struct {
	Version string           `json:"version"`
	Summary TelemetrySummary `json:"summary"`
}

type TelemetryResponse struct {
	Devices        []string         `json:"devices"`
	SelectedDevice string           `json:"selected_device"`
	TotalPoints    int              `json:"total_points"`
	Summary        TelemetrySummary `json:"summary"`
	ByVersion      []VersionSummary `json:"by_version"`
	Points         []BatteryPoint   `json:"points"`
}

func (h *Handler) fetchBatteryPoints(ctx context.Context, days int) ([]BatteryPoint, error) {
	since := time.Now().AddDate(0, 0, -days)
	iter := h.firestore.Collection("battery_telemetry").
		Where("timestamp", ">=", since).
		OrderBy("timestamp", firestore.Asc).
		Documents(ctx)

	var allPoints []BatteryPoint
	for {
		doc, err := iter.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}

		var p BatteryPoint
		if err := doc.DataTo(&p); err != nil {
			log.Printf("failed to parse battery point: %v", err)
			continue
		}
		allPoints = append(allPoints, p)
	}
	return allPoints, nil
}

func parseDaysParam(r *http.Request) int {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 {
		return 1
	}
	return days
}

// Battery returns downsampled battery points (kept backwards-compatible as a JSON array).
func (h *Handler) Battery(w http.ResponseWriter, r *http.Request) {
	if h.firestore == nil {
		http.Error(w, "firestore not initialized", http.StatusInternalServerError)
		return
	}

	allPoints, err := h.fetchBatteryPoints(r.Context(), parseDaysParam(r))
	if err != nil {
		log.Printf("failed to iterate battery telemetry: %v", err)
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}

	device := r.URL.Query().Get("device")
	filtered := filterByDevice(allPoints, device)
	annotateIntervals(filtered)
	points := downsamplePoints(filtered, maxTelemetryPoints)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(points)
}

// Telemetry returns exact undownsampled power/scheme summaries alongside downsampled chart points.
func (h *Handler) Telemetry(w http.ResponseWriter, r *http.Request) {
	if h.firestore == nil {
		http.Error(w, "firestore not initialized", http.StatusInternalServerError)
		return
	}

	allPoints, err := h.fetchBatteryPoints(r.Context(), parseDaysParam(r))
	if err != nil {
		log.Printf("failed to iterate battery telemetry: %v", err)
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}

	resp := buildTelemetryResponse(allPoints, r.URL.Query().Get("device"))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func buildTelemetryResponse(allPoints []BatteryPoint, selectedDevice string) TelemetryResponse {
	devices := collectDevices(allPoints)
	filtered := filterByDevice(allPoints, selectedDevice)
	annotateIntervals(filtered)

	summary := computeSummary(filtered)
	byVersion := computeByVersion(filtered)
	points := downsamplePoints(filtered, maxTelemetryPoints)
	if points == nil {
		points = []BatteryPoint{}
	}

	return TelemetryResponse{
		Devices:        devices,
		SelectedDevice: selectedDevice,
		TotalPoints:    len(filtered),
		Summary:        summary,
		ByVersion:      byVersion,
		Points:         points,
	}
}

func collectDevices(points []BatteryPoint) []string {
	seen := make(map[string]bool)
	hasEmpty := false
	var named []string

	for _, p := range points {
		if p.DeviceID == "" {
			hasEmpty = true
			continue
		}
		if !seen[p.DeviceID] {
			seen[p.DeviceID] = true
			named = append(named, p.DeviceID)
		}
	}
	sort.Strings(named)
	if hasEmpty && len(named) > 0 {
		named = append(named, "legacy")
	}
	if named == nil {
		return []string{}
	}
	return named
}

func filterByDevice(points []BatteryPoint, device string) []BatteryPoint {
	if device == "" {
		out := make([]BatteryPoint, len(points))
		copy(out, points)
		return out
	}
	var out []BatteryPoint
	for _, p := range points {
		if device == "legacy" {
			if p.DeviceID == "" {
				out = append(out, p)
			}
		} else if p.DeviceID == device {
			out = append(out, p)
		}
	}
	return out
}

func annotateIntervals(points []BatteryPoint) {
	lastByDev := make(map[string]time.Time)
	for i := range points {
		key := points[i].DeviceID
		if points[i].Polls > 1 && points[i].SleepSec > 0 {
			// Batched telemetry point covering multiple network polls:
			// compute average per-poll interval across the batch.
			perPoll := (float64(points[i].SleepSec) + float64(points[i].AwakeMs)/1000.0) / float64(points[i].Polls)
			if perPoll >= 10 && perPoll <= 7200 {
				points[i].ActualIntervalS = int(math.Round(perPoll))
			}
		} else if prev, ok := lastByDev[key]; ok {
			dt := points[i].Timestamp.Sub(prev).Seconds()
			if dt >= 10 && dt <= 7200 {
				points[i].ActualIntervalS = int(math.Round(dt))
			}
		}
		lastByDev[key] = points[i].Timestamp
	}
}

func downsamplePoints(allPoints []BatteryPoint, maxPoints int) []BatteryPoint {
	n := len(allPoints)
	if n <= maxPoints || maxPoints < 2 {
		return allPoints
	}

	points := make([]BatteryPoint, 0, maxPoints)
	lastIdx := -1
	for i := 0; i < maxPoints; i++ {
		idx := int(math.Round(float64(i) * float64(n-1) / float64(maxPoints-1)))
		if idx == lastIdx {
			continue
		}
		lastIdx = idx
		points = append(points, allPoints[idx])
	}
	return points
}

func computeByVersion(points []BatteryPoint) []VersionSummary {
	var order []string
	grouped := make(map[string][]BatteryPoint)
	for _, p := range points {
		v := p.Version
		if v == "" {
			v = "unknown"
		}
		if _, exists := grouped[v]; !exists {
			order = append(order, v)
		}
		grouped[v] = append(grouped[v], p)
	}

	out := make([]VersionSummary, 0, len(order))
	for _, v := range order {
		out = append(out, VersionSummary{
			Version: v,
			Summary: computeSummary(grouped[v]),
		})
	}
	return out
}

func computeSummary(points []BatteryPoint) TelemetrySummary {
	s := TelemetrySummary{Polls: len(points)}
	if len(points) == 0 {
		return s
	}

	if len(points) >= 2 {
		s.WindowHours = round2(points[len(points)-1].Timestamp.Sub(points[0].Timestamp).Hours())
	}

	var intervals []float64
	var suggestedSum, suggestedCount int
	var wifiConnSum, wifiConnCount int
	var rssiSum, rssiCount int
	var reqMsSum, reqMsCount int
	var slCacheHits, slCacheSamples int

	for _, p := range points {
		if p.ActualIntervalS > 0 {
			intervals = append(intervals, float64(p.ActualIntervalS))
		}
		if p.SuggestedSleepS > 0 {
			suggestedSum += p.SuggestedSleepS
			suggestedCount++
			slCacheSamples++
			if p.SLCacheHit {
				slCacheHits++
			}
		}
		if p.ReqMs > 0 {
			reqMsSum += p.ReqMs
			reqMsCount++
		}
		if p.WifiConnMs > 0 {
			wifiConnSum += p.WifiConnMs
			wifiConnCount++
		}
		if p.RSSI < 0 {
			rssiSum += p.RSSI
			rssiCount++
		}
		if p.ResetReason != "" && p.ResetReason != "deepsleep" {
			s.Resets++
			if p.ResetReason == "brownout" {
				s.Brownouts++
			}
		}

		// Period accumulators are non-zero on completed cycles (boot 0 sends 0s).
		if p.Wakes > 0 || p.AwakeMs > 0 || p.SleepSec > 0 {
			batchPolls := p.Polls
			if batchPolls <= 0 {
				batchPolls = 1
			}
			s.HasRichTelemetry = true
			s.RichPolls += batchPolls
			s.TotalWakes += p.Wakes
			s.NetFails += p.NetFail
			s.EpdFull += p.EpdFull
			s.EpdPart += p.EpdPart
			s.EpdSkip += p.EpdSkip
			s.TotalSleepS += p.SleepSec
			s.TotalAwakeMs += p.AwakeMs
			s.TotalWifiMs += p.WifiMs
			s.TotalHttpMs += p.HttpMs
			s.TotalEpdMs += p.EpdMs
		}
	}

	if len(intervals) > 0 {
		sort.Float64s(intervals)
		s.MedianPollS = round1(intervals[len(intervals)/2])
	}
	if suggestedCount > 0 {
		s.AvgSuggestedS = round1(float64(suggestedSum) / float64(suggestedCount))
		if s.MedianPollS > 0 && s.AvgSuggestedS > 0 {
			s.PollAdherence = round2(s.MedianPollS / s.AvgSuggestedS)
		}
	}
	if slCacheSamples > 0 {
		s.SLCacheHitPct = round1(100.0 * float64(slCacheHits) / float64(slCacheSamples))
	}
	if reqMsCount > 0 {
		s.AvgReqMs = round1(float64(reqMsSum) / float64(reqMsCount))
	}
	if wifiConnCount > 0 {
		s.AvgWifiConnMs = round1(float64(wifiConnSum) / float64(wifiConnCount))
	}
	if rssiCount > 0 {
		s.AvgRSSI = round1(float64(rssiSum) / float64(rssiCount))
	}

	if s.RichPolls > 0 {
		s.WakesPerPoll = round2(float64(s.TotalWakes) / float64(s.RichPolls))
		s.AvgHttpMs = round1(float64(s.TotalHttpMs) / float64(s.RichPolls))

		refreshes := s.EpdFull + s.EpdPart
		if refreshes > 0 {
			s.AvgEpdMs = round1(float64(s.TotalEpdMs) / float64(refreshes))
		}

		otherCpu := s.TotalAwakeMs - s.TotalWifiMs - s.TotalEpdMs
		if otherCpu < 0 {
			otherCpu = 0
		}
		s.TotalOtherCpuMs = otherCpu

		totalPeriodMs := float64(s.TotalSleepS)*1000.0 + float64(s.TotalAwakeMs)
		if totalPeriodMs > 0 {
			s.DutyCyclePct = round2(100.0 * float64(s.TotalAwakeMs) / totalPeriodMs)
			totalHours := totalPeriodMs / 3_600_000.0
			if totalHours > 0 {
				scale := 24.0 / totalHours
				wifiMAhDay := (float64(s.TotalWifiMs) / 3_600_000.0) * estWifiCurrentMA * scale
				epdMAhDay := (float64(s.TotalEpdMs) / 3_600_000.0) * estEpdCurrentMA * scale
				cpuMAhDay := (float64(otherCpu) / 3_600_000.0) * estCpuCurrentMA * scale
				sleepMAhDay := (float64(s.TotalSleepS) / 3600.0) * estSleepCurrentMA * scale
				totalMAhDay := wifiMAhDay + epdMAhDay + cpuMAhDay + sleepMAhDay

				estDays := 0.0
				if totalMAhDay > 0 {
					estDays = batteryCapacityMAh / totalMAhDay
				}
				s.Power = &PowerBudget{
					WifiMAhDay:      round2(wifiMAhDay),
					EpdMAhDay:       round2(epdMAhDay),
					CpuMAhDay:       round2(cpuMAhDay),
					SleepMAhDay:     round2(sleepMAhDay),
					TotalMAhDay:     round2(totalMAhDay),
					EstDaysOn2000mA: round1(estDays),
				}
			}
		}
	}

	pctDay, mvDay := computeMeasuredDrain(points)
	s.MeasuredPctDay = pctDay
	s.MeasuredMvDay = mvDay
	latest := points[len(points)-1]
	if pctDay > 0.1 && latest.VBat >= usbVoltageCutoff && latest.PBat > 0 {
		s.MeasuredDaysLeft = round1(float64(latest.PBat) / pctDay)
	}

	return s
}

// computeMeasuredDrain computes battery discharge rate across continuous non-charging
// battery segments (>= 1h), ignoring USB readings and recharge jumps.
func computeMeasuredDrain(points []BatteryPoint) (pctPerDay float64, mvPerDay float64) {
	var totalDays, totalPctDrop, totalVDrop float64

	var seg []BatteryPoint
	flush := func() {
		if len(seg) >= 2 {
			dur := seg[len(seg)-1].Timestamp.Sub(seg[0].Timestamp)
			if dur >= time.Hour {
				days := dur.Hours() / 24.0
				vDrop := seg[0].VBat - seg[len(seg)-1].VBat
				pctDrop := float64(seg[0].PBat - seg[len(seg)-1].PBat)
				if vDrop >= 0 {
					totalDays += days
					totalVDrop += vDrop
					if pctDrop >= 0 {
						totalPctDrop += pctDrop
					}
				}
			}
		}
		seg = seg[:0]
	}

	for _, p := range points {
		if p.VBat < usbVoltageCutoff {
			flush()
			continue
		}
		if len(seg) > 0 {
			prev := seg[len(seg)-1]
			dt := p.Timestamp.Sub(prev.Timestamp)
			// Split on device switch, long offline gap, or charging jump.
			if p.DeviceID != prev.DeviceID || dt > 6*time.Hour || (p.VBat-prev.VBat) > 0.08 {
				flush()
			}
		}
		seg = append(seg, p)
	}
	flush()

	if totalDays <= 0 {
		return 0, 0
	}
	return round2(totalPctDrop / totalDays), round1((totalVDrop * 1000.0) / totalDays)
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
