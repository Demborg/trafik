package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"time"
)

const (
	bagarmossenLat = 59.2753
	bagarmossenLon = 18.1328
)

var weatherHTTPClient = &http.Client{Timeout: 5 * time.Second}

var stockholmLoc = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Stockholm")
	if err != nil {
		return time.UTC
	}
	return loc
}()

type ForecastSlot struct {
	Hour   int `json:"hour"`
	Temp   int `json:"temp"`
	Symbol int `json:"symbol"`
}

type WeatherInfo struct {
	Temp   int            `json:"temp"`
	Symbol int            `json:"symbol"`
	Label  string         `json:"label"`
	Wind   int            `json:"wind"`
	Precip float64        `json:"precip"`
	Later  []ForecastSlot `json:"later,omitempty"`
}

type smhiSnow1gResponse struct {
	TimeSeries []struct {
		Time string `json:"time"`
		Data struct {
			AirTemperature          float64 `json:"air_temperature"`
			WindSpeed               float64 `json:"wind_speed"`
			PrecipitationAmountMean float64 `json:"precipitation_amount_mean"`
			SymbolCode              int     `json:"symbol_code"`
		} `json:"data"`
	} `json:"timeSeries"`
}

// fetchWeather fetches current conditions and upcoming slots from SMHI's snow1g API.
func fetchWeather(ctx context.Context, now time.Time) (*WeatherInfo, error) {
	url := fmt.Sprintf(
		"https://opendata-download-metfcst.smhi.se/api/category/snow1g/version/1/geotype/point/lon/%.4f/lat/%.4f/data.json",
		bagarmossenLon, bagarmossenLat,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := weatherHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("SMHI API returned %d", resp.StatusCode)
	}

	return parseSMHIWeather(resp.Body, now)
}

func parseSMHIWeather(r io.Reader, now time.Time) (*WeatherInfo, error) {
	var result smhiSnow1gResponse
	if err := json.NewDecoder(r).Decode(&result); err != nil {
		return nil, err
	}
	if len(result.TimeSeries) == 0 {
		return nil, fmt.Errorf("empty SMHI response")
	}

	type entry struct {
		t      time.Time
		temp   float64
		wind   float64
		precip float64
		symbol int
	}

	entries := make([]entry, 0, len(result.TimeSeries))
	for _, ts := range result.TimeSeries {
		parsed, err := time.Parse(time.RFC3339, ts.Time)
		if err != nil {
			continue
		}
		entries = append(entries, entry{
			t:      parsed,
			temp:   ts.Data.AirTemperature,
			wind:   ts.Data.WindSpeed,
			precip: ts.Data.PrecipitationAmountMean,
			symbol: ts.Data.SymbolCode,
		})
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no valid SMHI timestamps")
	}

	// Pick the entry closest to now (preferring current or next hour).
	curIdx := 0
	for i, e := range entries {
		if !e.t.After(now) {
			curIdx = i
		} else {
			if e.t.Sub(now) < now.Sub(entries[curIdx].t) {
				curIdx = i
			}
			break
		}
	}

	cur := entries[curIdx]
	info := &WeatherInfo{
		Temp:   int(math.Round(cur.temp)),
		Symbol: cur.symbol,
		Label:  smhiSymbolLabel(cur.symbol),
		Wind:   int(math.Round(cur.wind)),
		Precip: math.Round(cur.precip*10) / 10,
	}

	// Pick upcoming forecast slots at +3h, +6h, +9h.
	targetOffsets := []time.Duration{3 * time.Hour, 6 * time.Hour, 9 * time.Hour}
	for _, offset := range targetOffsets {
		target := cur.t.Add(offset)
		bestIdx := -1
		bestDiff := 2 * time.Hour
		for i := curIdx + 1; i < len(entries); i++ {
			diff := entries[i].t.Sub(target)
			if diff < 0 {
				diff = -diff
			}
			if diff < bestDiff {
				bestDiff = diff
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			e := entries[bestIdx]
			info.Later = append(info.Later, ForecastSlot{
				Hour:   e.t.In(stockholmLoc).Hour(),
				Temp:   int(math.Round(e.temp)),
				Symbol: e.symbol,
			})
		}
	}

	return info, nil
}

// smhiSymbolLabel maps SMHI weather symbol codes (1-27) to Swedish descriptions.
func smhiSymbolLabel(symbol int) string {
	switch symbol {
	case 1:
		return "klart"
	case 2:
		return "lätt molnigt"
	case 3:
		return "halvklart"
	case 4:
		return "halvmulnet"
	case 5:
		return "molnigt"
	case 6:
		return "mulet"
	case 7:
		return "dimma"
	case 8, 9, 10:
		return "regnskurar"
	case 11:
		return "åskskurar"
	case 12, 13, 14:
		return "snöblandad skur"
	case 15, 16, 17:
		return "snöbyar"
	case 18, 19, 20:
		return "regn"
	case 21:
		return "åska"
	case 22, 23, 24:
		return "snöblandat regn"
	case 25, 26, 27:
		return "snöfall"
	default:
		return ""
	}
}
