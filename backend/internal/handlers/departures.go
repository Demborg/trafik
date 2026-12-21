package handlers

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/demborg/trafik/backend/internal/sl"
)

const (
	stationName       = "Bagarmossen"
	northboundDirCode = 1
	maxNorthbound     = 6

	departuresCacheTTL   = 30 * time.Second
	departuresMaxStale   = 5 * time.Minute
	weatherCacheTTL      = 15 * time.Minute
	weatherMaxStale      = 2 * time.Hour
)

type departuresFetcher func(ctx context.Context) ([]sl.Departure, error)
type weatherFetcher func(ctx context.Context, now time.Time) (*WeatherInfo, error)

type Handler struct {
	sl        *sl.Client
	firestore *firestore.Client

	fetchSL      departuresFetcher
	fetchWeather weatherFetcher

	depMu       sync.Mutex
	depCached   []sl.Departure
	depCachedAt time.Time

	weatherMu       sync.Mutex
	weatherCached   *WeatherInfo
	weatherCachedAt time.Time
}

func New(client *sl.Client, fs *firestore.Client) *Handler {
	return &Handler{
		sl:        client,
		firestore: fs,
		fetchSL: func(ctx context.Context) ([]sl.Departure, error) {
			return client.GetDepartures(ctx, sl.BagarmossenSiteID)
		},
		fetchWeather: fetchWeather,
	}
}

type departureView struct {
	Line        string `json:"line"`
	Destination string `json:"destination"`
	Departure   int64  `json:"departure"` // unix timestamp
}

type departuresResponse struct {
	Station               string          `json:"station"`
	Northbound            []departureView `json:"northbound"`
	Weather               *WeatherInfo    `json:"weather,omitempty"`
	SuggestedSleepSeconds int             `json:"suggested_sleep_seconds"`
	ServerTime            int64           `json:"server_time"` // unix timestamp for client clock sync
}

type departuresResult struct {
	departures []sl.Departure
	cacheHit   bool
	err        error
}

type weatherResult struct {
	weather  *WeatherInfo
	cacheHit bool
}

type telemetryInput struct {
	vBat       float64
	pBat       int
	version    string
	deviceID   string
	bootCount  int
	reset      string
	rssi       int
	wifiConnMs int
	polls      int
	wakes      int
	netFail    int
	epdFull    int
	epdPart    int
	epdSkip    int
	wifiMs     int
	httpMs     int
	epdMs      int
	awakeMs    int
	sleepSec   int
	hasRich    bool
}

func (t telemetryInput) isDevice() bool {
	return t.vBat != 0 || t.pBat != 0 || t.deviceID != ""
}

func parseTelemetryInput(r *http.Request) telemetryInput {
	q := r.URL.Query()
	vBat, _ := strconv.ParseFloat(q.Get("v_bat"), 64)
	pBat, _ := strconv.Atoi(q.Get("p_bat"))
	boot, _ := strconv.Atoi(q.Get("boot"))
	rssi, _ := strconv.Atoi(q.Get("rssi"))
	wifiConnMs, _ := strconv.Atoi(q.Get("wifi_conn_ms"))
	polls, _ := strconv.Atoi(q.Get("polls"))
	wakes, _ := strconv.Atoi(q.Get("wakes"))
	netFail, _ := strconv.Atoi(q.Get("net_fail"))
	epdFull, _ := strconv.Atoi(q.Get("epd_full"))
	epdPart, _ := strconv.Atoi(q.Get("epd_part"))
	epdSkip, _ := strconv.Atoi(q.Get("epd_skip"))
	wifiMs, _ := strconv.Atoi(q.Get("wifi_ms"))
	httpMs, _ := strconv.Atoi(q.Get("http_ms"))
	epdMs, _ := strconv.Atoi(q.Get("epd_ms"))
	awakeMs, _ := strconv.Atoi(q.Get("awake_ms"))
	sleepSec, _ := strconv.Atoi(q.Get("sleep_s"))

	dev := q.Get("dev")
	hasRich := dev != "" || q.Has("boot") || q.Has("wakes")

	return telemetryInput{
		vBat:       vBat,
		pBat:       pBat,
		version:    q.Get("version"),
		deviceID:   dev,
		bootCount:  boot,
		reset:      q.Get("rst"),
		rssi:       rssi,
		wifiConnMs: wifiConnMs,
		polls:      polls,
		wakes:      wakes,
		netFail:    netFail,
		epdFull:    epdFull,
		epdPart:    epdPart,
		epdSkip:    epdSkip,
		wifiMs:     wifiMs,
		httpMs:     httpMs,
		epdMs:      epdMs,
		awakeMs:    awakeMs,
		sleepSec:   sleepSec,
		hasRich:    hasRich,
	}
}

func (h *Handler) Departures(w http.ResponseWriter, r *http.Request) {
	reqStart := time.Now()
	in := parseTelemetryInput(r)

	now := time.Now()
	departuresCh := h.fetchDeparturesAsync(r.Context(), now)
	weatherCh := h.fetchWeatherAsync(r.Context(), now)

	dr := <-departuresCh
	wr := <-weatherCh

	if dr.err != nil {
		h.logTelemetry(in, 0, int(time.Since(reqStart).Milliseconds()), dr.cacheHit, wr.cacheHit)
		log.Printf("error fetching departures: %v", dr.err)
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}

	now = time.Now()
	northbound := buildNorthbound(dr.departures, now)
	suggested := suggestedSleep(northbound, now)
	reqMs := int(time.Since(reqStart).Milliseconds())

	resp := departuresResponse{
		Station:               stationName,
		Northbound:            northbound,
		Weather:               wr.weather,
		SuggestedSleepSeconds: suggested,
		ServerTime:            now.Unix(),
	}

	payload, err := json.Marshal(resp)
	if err != nil {
		log.Printf("error marshaling departures response: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
	w.Write(payload)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}

	// Write telemetry after flushing the response so the ESP32 can power down
	// WiFi immediately without waiting on Firestore latency.
	h.logTelemetry(in, suggested, reqMs, dr.cacheHit, wr.cacheHit)
}

func (h *Handler) logTelemetry(in telemetryInput, suggestedSleepS, reqMs int, slCacheHit, weatherCacheHit bool) {
	if !in.isDevice() || h.firestore == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	doc := map[string]interface{}{
		"v_bat":             in.vBat,
		"p_bat":             in.pBat,
		"version":           in.version,
		"timestamp":         firestore.ServerTimestamp,
		"suggested_sleep_s": suggestedSleepS,
		"req_ms":            reqMs,
		"sl_cache_hit":      slCacheHit,
		"weather_cache_hit": weatherCacheHit,
	}
	if in.hasRich {
		doc["device_id"] = in.deviceID
		doc["boot_count"] = in.bootCount
		doc["reset_reason"] = in.reset
		doc["rssi"] = in.rssi
		doc["wifi_conn_ms"] = in.wifiConnMs
		if in.polls > 0 {
			doc["polls"] = in.polls
		}
		doc["wakes"] = in.wakes
		doc["net_fail"] = in.netFail
		doc["epd_full"] = in.epdFull
		doc["epd_part"] = in.epdPart
		doc["epd_skip"] = in.epdSkip
		doc["wifi_ms"] = in.wifiMs
		doc["http_ms"] = in.httpMs
		doc["epd_ms"] = in.epdMs
		doc["awake_ms"] = in.awakeMs
		doc["sleep_s"] = in.sleepSec
	}

	_, _, err := h.firestore.Collection("battery_telemetry").Add(ctx, doc)
	if err != nil {
		log.Printf("failed to log battery telemetry to firestore: %v", err)
	}
}

func (h *Handler) getDeparturesCached(ctx context.Context, now time.Time) ([]sl.Departure, bool, error) {
	h.depMu.Lock()
	defer h.depMu.Unlock()

	if !h.depCachedAt.IsZero() && now.Sub(h.depCachedAt) < departuresCacheTTL {
		return h.depCached, true, nil
	}

	d, err := h.fetchSL(ctx)
	if err != nil {
		if !h.depCachedAt.IsZero() && now.Sub(h.depCachedAt) < departuresMaxStale {
			log.Printf("SL fetch failed (%v); serving cached departures from %s ago", err, now.Sub(h.depCachedAt).Round(time.Second))
			return h.depCached, true, nil
		}
		return nil, false, err
	}

	h.depCached = d
	h.depCachedAt = now
	return d, false, nil
}

func (h *Handler) getWeatherCached(ctx context.Context, now time.Time) (*WeatherInfo, bool) {
	h.weatherMu.Lock()
	defer h.weatherMu.Unlock()

	if h.weatherCached != nil && now.Sub(h.weatherCachedAt) < weatherCacheTTL {
		return h.weatherCached, true
	}

	w, err := h.fetchWeather(ctx, now)
	if err != nil {
		if h.weatherCached != nil && now.Sub(h.weatherCachedAt) < weatherMaxStale {
			log.Printf("SMHI fetch failed (%v); serving cached weather from %s ago", err, now.Sub(h.weatherCachedAt).Round(time.Second))
			return h.weatherCached, true
		}
		log.Printf("weather fetch error: %v", err)
		return nil, false
	}

	h.weatherCached = w
	h.weatherCachedAt = now
	return w, false
}

func (h *Handler) fetchDeparturesAsync(ctx context.Context, now time.Time) <-chan departuresResult {
	ch := make(chan departuresResult, 1)
	go func() {
		d, hit, err := h.getDeparturesCached(ctx, now)
		ch <- departuresResult{departures: d, cacheHit: hit, err: err}
	}()
	return ch
}

func (h *Handler) fetchWeatherAsync(ctx context.Context, now time.Time) <-chan weatherResult {
	ch := make(chan weatherResult, 1)
	go func() {
		w, hit := h.getWeatherCached(ctx, now)
		ch <- weatherResult{weather: w, cacheHit: hit}
	}()
	return ch
}

// buildNorthbound filters to upcoming northbound metro departures (direction_code 1),
// sorted chronologically and capped to keep the payload compact for the ESP32.
func buildNorthbound(departures []sl.Departure, now time.Time) []departureView {
	upcoming := make([]departureView, 0, maxNorthbound)
	for _, d := range departures {
		if !strings.EqualFold(d.Line.TransportMode, "METRO") {
			continue
		}
		if d.DirectionCode != northboundDirCode {
			continue
		}
		if d.ExpectedTime.Before(now) {
			continue
		}
		upcoming = append(upcoming, departureView{
			Line:        d.Line.Designation,
			Destination: d.Destination,
			Departure:   d.ExpectedTime.Unix(),
		})
	}

	sort.Slice(upcoming, func(i, j int) bool {
		return upcoming[i].Departure < upcoming[j].Departure
	})

	if len(upcoming) > maxNorthbound {
		upcoming = upcoming[:maxNorthbound]
	}
	return upcoming
}

// suggestedSleep returns a recommended network-poll interval in seconds,
// waking a few minutes before the next northbound train while avoiding rapid WiFi polling.
func suggestedSleep(northbound []departureView, now time.Time) int {
	const (
		minSleep     = 120
		maxSleep     = 600
		wakeAheadSec = 3 * 60
	)
	if len(northbound) == 0 {
		return maxSleep
	}
	sleep := int(northbound[0].Departure - now.Unix() - wakeAheadSec)
	if sleep < minSleep {
		return minSleep
	}
	if sleep > maxSleep {
		return maxSleep
	}
	return sleep
}
