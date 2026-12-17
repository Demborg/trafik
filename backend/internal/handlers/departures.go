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
	err        error
}

func (h *Handler) Departures(w http.ResponseWriter, r *http.Request) {
	vBat, _ := strconv.ParseFloat(r.URL.Query().Get("v_bat"), 64)
	pBat, _ := strconv.Atoi(r.URL.Query().Get("p_bat"))
	version := r.URL.Query().Get("version")

	now := time.Now()
	telemetryDone := h.logTelemetryAsync(vBat, pBat, version)
	departuresCh := h.fetchDeparturesAsync(r.Context(), now)
	weatherCh := h.fetchWeatherAsync(r.Context(), now)

	dr := <-departuresCh
	weather := <-weatherCh
	<-telemetryDone

	if dr.err != nil {
		log.Printf("error fetching departures: %v", dr.err)
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}

	now = time.Now()
	northbound := buildNorthbound(dr.departures, now)

	resp := departuresResponse{
		Station:               stationName,
		Northbound:            northbound,
		Weather:               weather,
		SuggestedSleepSeconds: suggestedSleep(northbound, now),
		ServerTime:            now.Unix(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (h *Handler) logTelemetryAsync(vBat float64, pBat int, version string) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if (vBat == 0 && pBat == 0) || h.firestore == nil {
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		_, _, err := h.firestore.Collection("battery_telemetry").Add(ctx, map[string]interface{}{
			"v_bat":     vBat,
			"p_bat":     pBat,
			"version":   version,
			"timestamp": firestore.ServerTimestamp,
		})
		if err != nil {
			log.Printf("failed to log battery telemetry to firestore: %v", err)
		}
	}()
	return done
}

func (h *Handler) getDeparturesCached(ctx context.Context, now time.Time) ([]sl.Departure, error) {
	h.depMu.Lock()
	defer h.depMu.Unlock()

	if !h.depCachedAt.IsZero() && now.Sub(h.depCachedAt) < departuresCacheTTL {
		return h.depCached, nil
	}

	d, err := h.fetchSL(ctx)
	if err != nil {
		if !h.depCachedAt.IsZero() && now.Sub(h.depCachedAt) < departuresMaxStale {
			log.Printf("SL fetch failed (%v); serving cached departures from %s ago", err, now.Sub(h.depCachedAt).Round(time.Second))
			return h.depCached, nil
		}
		return nil, err
	}

	h.depCached = d
	h.depCachedAt = now
	return d, nil
}

func (h *Handler) getWeatherCached(ctx context.Context, now time.Time) *WeatherInfo {
	h.weatherMu.Lock()
	defer h.weatherMu.Unlock()

	if h.weatherCached != nil && now.Sub(h.weatherCachedAt) < weatherCacheTTL {
		return h.weatherCached
	}

	w, err := h.fetchWeather(ctx, now)
	if err != nil {
		if h.weatherCached != nil && now.Sub(h.weatherCachedAt) < weatherMaxStale {
			log.Printf("SMHI fetch failed (%v); serving cached weather from %s ago", err, now.Sub(h.weatherCachedAt).Round(time.Second))
			return h.weatherCached
		}
		log.Printf("weather fetch error: %v", err)
		return nil
	}

	h.weatherCached = w
	h.weatherCachedAt = now
	return w
}

func (h *Handler) fetchDeparturesAsync(ctx context.Context, now time.Time) <-chan departuresResult {
	ch := make(chan departuresResult, 1)
	go func() {
		d, err := h.getDeparturesCached(ctx, now)
		ch <- departuresResult{d, err}
	}()
	return ch
}

func (h *Handler) fetchWeatherAsync(ctx context.Context, now time.Time) <-chan *WeatherInfo {
	ch := make(chan *WeatherInfo, 1)
	go func() {
		ch <- h.getWeatherCached(ctx, now)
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
