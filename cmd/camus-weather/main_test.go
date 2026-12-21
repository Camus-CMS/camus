package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// fakeOpenMeteo answers /forecast as Open-Meteo does, for the days from today on: asked is what it was asked.
type fakeOpenMeteo struct {
	mu    sync.Mutex
	asked []url.Values
}

func (f *fakeOpenMeteo) serve(t *testing.T) *openMeteo {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		f.mu.Lock()
		f.asked = append(f.asked, query)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/forecast" {
			http.NotFound(w, r)
			return
		}
		if query.Get("current") != "" {
			_, _ = io.WriteString(w, `{"current":{"time":"2026-11-20T10:00","temperature_2m":8.4,`+
				`"weather_code":61,"wind_speed_10m":12.5}}`)
			return
		}
		if query.Get("start_date") == "2026-12-05" { // beyond the forecast, as the time zone of the place sees it
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":true,"reason":"Parameter 'start_date' is out of allowed range"}`)
			return
		}
		_, _ = io.WriteString(w, `{"daily":{"time":["`+query.Get("start_date")+`"],"weather_code":[3],`+
			`"temperature_2m_max":[11.2],"temperature_2m_min":[4.0],"precipitation_probability_max":[35]}}`)
	}))
	t.Cleanup(server.Close)
	return &openMeteo{base: server.URL + "/v1", http: server.Client()}
}

func (f *fakeOpenMeteo) last() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked[len(f.asked)-1]
}

// serve runs the plugin, at the 20th of November 2026.
func serve(t *testing.T, api *openMeteo) *httptest.Server {
	t.Helper()
	weatherPlugin := newPlugin(api)
	weatherPlugin.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	weatherPlugin.Functions["day"] = func(ctx context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
		w := &weather{api: api, now: func() time.Time { return time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC) }}
		value, err := w.day(ctx, req.Site, req.Arg, req.Language)
		return plugin.FunctionResult{Value: value}, err
	}
	server := httptest.NewServer(weatherPlugin.Handler(""))
	t.Cleanup(server.Close)
	return server
}

var site = plugin.Site{Name: "demo", Settings: map[string]string{"latitude": "51.96", "longitude": "7.63"}}

func call(t *testing.T, server *httptest.Server, function, language string, args map[string]any) (int, any) {
	t.Helper()
	body, _ := json.Marshal(plugin.FunctionRequest{Function: function, Site: site, Language: language, Args: args})
	resp, err := http.Post(server.URL+plugin.PathFunctions+function, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var result plugin.FunctionResult
	_ = json.NewDecoder(resp.Body).Decode(&result)
	return resp.StatusCode, result.Value
}

func TestTheWeatherNow(t *testing.T) {
	fake := &fakeOpenMeteo{}
	server := serve(t, fake.serve(t))
	status, value := call(t, server, "now", "de", nil)
	got, _ := value.(map[string]any)
	if status != 200 || got["temperature"] != 8.4 || got["unit"] != "°C" || got["text"] != "Leichter Regen" ||
		got["wind"] != 12.5 || got["attribution"] != "Wetterdaten von Open-Meteo.com (CC BY 4.0)" ||
		got["source"] != "https://open-meteo.com/" {
		t.Fatalf("now: %d %v", status, value)
	}
	if asked := fake.last(); asked.Get("latitude") != "51.9600" || asked.Get("longitude") != "7.6300" ||
		asked.Get("temperature_unit") != "celsius" {
		t.Errorf("asked: %v", asked)
	}
	// a place of the call instead of that of the site
	call(t, server, "now", "en", map[string]any{"latitude": 48.14, "longitude": "11.58"})
	if asked := fake.last(); asked.Get("latitude") != "48.1400" || asked.Get("longitude") != "11.5800" {
		t.Errorf("asked for another place: %v", asked)
	}
}

func TestTheForecastOfADay(t *testing.T) {
	fake := &fakeOpenMeteo{}
	server := serve(t, fake.serve(t))
	status, value := call(t, server, "day", "en", map[string]any{"date": "2026-11-25T19:30:00+01:00"})
	got, _ := value.(map[string]any)
	if status != 200 || got["date"] != "2026-11-25" || got["max"] != 11.2 || got["min"] != 4.0 ||
		got["precipitation"] != 35.0 || got["text"] != "Overcast" ||
		got["attribution"] != "Weather data by Open-Meteo.com (CC BY 4.0)" {
		t.Fatalf("day: %d %v", status, value)
	}
	// a day before today or beyond the forecast: nothing, and Open-Meteo is not asked for it
	asked := len(fake.asked)
	for _, date := range []string{"2026-11-01", "2027-01-15"} {
		if status, value := call(t, server, "day", "en", map[string]any{"date": date}); status != 200 || value != nil {
			t.Errorf("%s: %d %v", date, status, value)
		}
	}
	if len(fake.asked) != asked {
		t.Error("Open-Meteo was asked for a day it does not forecast")
	}
	// the last day of the forecast, which Open-Meteo refuses as the time zone of the place sees it: nothing either
	if status, value := call(t, server, "day", "en", map[string]any{"date": "2026-12-05"}); status != 200 || value != nil {
		t.Errorf("a day Open-Meteo refuses: %d %v", status, value)
	}
	if status, _ := call(t, server, "day", "en", map[string]any{"date": "soon"}); status != 422 {
		t.Errorf("no date: %d", status)
	}
}

func TestTheRoutesAnswerTheBrowser(t *testing.T) {
	fake := &fakeOpenMeteo{}
	forecast := &weather{api: fake.serve(t), now: time.Now}
	resp, err := forecast.route(context.Background(), plugin.RouteRequest{
		Site: site, Method: "GET", Path: "/now", Headers: map[string]string{"Accept-Language": "de-DE,de;q=0.9"},
	})
	var got map[string]any
	if err != nil || resp.Status != 200 || json.Unmarshal(resp.Body, &got) != nil || got["text"] != "Leichter Regen" ||
		resp.Headers["Cache-Control"] != "public, max-age=600" {
		t.Fatalf("now: %v %+v %s", err, resp, resp.Body)
	}
	noPlace := plugin.Site{Name: "blog", Settings: map[string]string{}}
	if resp, _ := forecast.route(context.Background(), plugin.RouteRequest{Site: noPlace, Path: "/now"}); resp.Status != 400 {
		t.Errorf("a site without a place: %d %s", resp.Status, resp.Body)
	}
	if resp, _ := forecast.route(context.Background(), plugin.RouteRequest{
		Site: site, Path: "/day",
		Query: "date=2026-01-01",
	}); resp.Status != 404 {
		t.Errorf("a day before today: %d %s", resp.Status, resp.Body)
	}
}

// The key of a customer goes to Open-Meteo with every request, and never into an error, which the log shows.
func TestTheKeyOfACustomer(t *testing.T) {
	fake := &fakeOpenMeteo{}
	api := fake.serve(t)
	api.key = "the-key-of-a-customer"
	w := &weather{api: api, now: time.Now}
	if _, err := w.current(context.Background(), site, func(string) string { return "" }, "en"); err != nil {
		t.Fatal(err)
	}
	if got := fake.last().Get("apikey"); got != "the-key-of-a-customer" {
		t.Errorf("apikey: %q", got)
	}
	away := &openMeteo{base: "http://127.0.0.1:1/v1", key: "the-key-of-a-customer", http: http.DefaultClient}
	_, err := away.current(context.Background(), 51.96, 7.63, "celsius")
	if err == nil || strings.Contains(err.Error(), "the-key-of-a-customer") {
		t.Errorf("an error of the network: %v", err)
	}
}
