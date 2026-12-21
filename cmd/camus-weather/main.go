// Command camus-weather is a plugin of Camus (see package github.com/camus-cms/camus/plugin) that shows the weather on
// the pages of a site, from Open-Meteo (https://open-meteo.com), a service without a key: its functions give the
// templates the weather now and the forecast of a day, such as that of an event; its routes give the same to a script
// in the browser of a visitor, through the site, so that the address of the visitor does not reach Open-Meteo. It is a
// plugin of the live servers: live: true in its configuration.
//
// The data of Open-Meteo is under CC BY 4.0: a page that shows it names the source, as the answers say
// (attribution, in the language of the page, with the address of the source in source).
//
// The environment of the plugin: WEATHER_API_KEY, the key of a customer of the commercial API of Open-Meteo, which a
// site that is not non-commercial needs (the free API is for non-commercial use only); WEATHER_API_URL, the API
// (default https://customer-api.open-meteo.com/v1 with a key, else https://api.open-meteo.com/v1; a server of one's
// own names another).
//
// What each site sets for it (plugins: {weather: {…}}): latitude and longitude, the place whose weather its pages show
// where a call names none; unit, celsius (the default) or fahrenheit.
//
// Its functions, with the arguments a template gives (dict), each optional where the site has a place:
//
//	now {latitude, longitude}        the weather now: temperature, unit, wind (km/h or mph), code, text, time
//	day {date, latitude, longitude}  the forecast of the day (2026-11-25, or the start of an event): max, min,
//	                                 precipitation (the chance of rain, in percent), code, text; nothing for a day
//	                                 before today or beyond the 16 days of the forecast
//
// code is that of the WMO (0 clear sky … 99 thunderstorm with hail), text says it in the language of the page (English
// or German). Its routes answer GET /-/plugins/weather/now and …/day with the same as JSON, the arguments in the
// query.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// version is the version of the plugin.
const version = "1.0.0"

func main() {
	key, base := os.Getenv("WEATHER_API_KEY"), "https://api.open-meteo.com/v1"
	if key != "" {
		base = "https://customer-api.open-meteo.com/v1"
	}
	api := &openMeteo{
		base: strings.TrimRight(cmp.Or(os.Getenv("WEATHER_API_URL"), base), "/"),
		key:  key,
		http: &http.Client{Timeout: 10 * time.Second},
	}
	plugin.Serve(newPlugin(api))
}

// The texts of the plugin (translated by the manifest).
const (
	descPlugin = "Shows the weather from Open-Meteo on the pages of the site: the weather now, and the forecast of " +
		"the day of an event. It runs on the live servers; what it shows is made for each request."
	helpLatitude  = "The place whose weather the pages show where a template names none: its latitude, as 51.96."
	helpLongitude = "Its longitude, as 7.63."
	descNow       = "The weather now: temperature, wind and what it is like."
	descDay       = "The forecast of a day, up to 16 days ahead: the highest and lowest temperature and the chance " +
		"of rain."
	// source is where the data comes from, for a link with the attribution.
	source = "https://open-meteo.com/"
)

// attribution names the source of the data, as CC BY 4.0 asks, in English or German.
func attribution(language string) string {
	if strings.HasPrefix(language, "de") {
		return "Wetterdaten von Open-Meteo.com (CC BY 4.0)"
	}
	return "Weather data by Open-Meteo.com (CC BY 4.0)"
}

func newPlugin(api *openMeteo) *plugin.Plugin {
	forecast := &weather{api: api, now: time.Now}
	return &plugin.Plugin{
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "weather", Version: version, Title: "Weather", Description: descPlugin,
			Network: []string{plugin.HostOf(api.base)}, // the service it asks for the weather
			Settings: []plugin.Field{
				{Name: "latitude", Label: "Latitude", Help: helpLatitude},
				{Name: "longitude", Label: "Longitude", Help: helpLongitude},
				{
					Name: "unit", Label: "Unit", Type: plugin.FieldSelect, Options: []string{"celsius", "fahrenheit"},
					Default: "celsius",
				},
			},
			Functions: []plugin.Function{
				{Name: "now", Description: descNow, MaxAge: 600, Stale: 3600},
				{Name: "day", Description: descDay, MaxAge: 3600, Stale: 6 * 3600},
			},
			Routes: []plugin.Route{
				{Path: "/now", Description: descNow},
				{Path: "/day", Description: descDay},
			},
			Translations: map[string]map[string]string{"de": {
				"Weather": "Wetter",
				descPlugin: "Zeigt das Wetter von Open-Meteo auf den Seiten der Site: das Wetter jetzt und die " +
					"Vorhersage für den Tag eines Termins. Es läuft auf den Live-Servern; was es zeigt, entsteht für " +
					"jede Anfrage.",
				"Latitude": "Breitengrad",
				helpLatitude: "Der Ort, dessen Wetter die Seiten zeigen, wo ein Template keinen nennt: sein " +
					"Breitengrad, etwa 51.96.",
				"Longitude":   "Längengrad",
				helpLongitude: "Sein Längengrad, etwa 7.63.",
				"Unit":        "Einheit",
				"celsius":     "Celsius",
				"fahrenheit":  "Fahrenheit",
				descNow:       "Das Wetter jetzt: Temperatur, Wind und wie es ist.",
				descDay: "Die Vorhersage für einen Tag, bis zu 16 Tage voraus: die höchste und die tiefste " +
					"Temperatur und die Regenwahrscheinlichkeit.",
			}},
		},
		Functions: map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
			"now": func(ctx context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
				value, err := forecast.current(ctx, req.Site, req.Arg, req.Language)
				return plugin.FunctionResult{Value: value}, err
			},
			"day": func(ctx context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
				value, err := forecast.day(ctx, req.Site, req.Arg, req.Language) // nil for a day it does not forecast
				return plugin.FunctionResult{Value: value}, err
			},
		},
		OnRoute: forecast.route,
	}
}

// weather answers the functions and the routes.
type weather struct {
	api *openMeteo
	now func() time.Time
}

// current is the weather now at the place the arguments name, else at that of the site.
func (w *weather) current(
	ctx context.Context, st plugin.Site, arg func(string) string, language string,
) (map[string]any, error) {
	lat, lon, err := place(st, arg)
	if err != nil {
		return nil, err
	}
	unit := unitOf(st)
	got, err := w.api.current(ctx, lat, lon, unit)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"temperature": got.Temperature, "unit": unitSymbol(unit), "wind": got.Wind, "wind_unit": windUnit(unit),
		"code": got.Code, "text": describe(got.Code, language), "time": got.Time,
		"attribution": attribution(language), "source": source,
	}, nil
}

// day is the forecast of the day the arguments name; nil for a day the forecast does not reach.
func (w *weather) day(
	ctx context.Context, st plugin.Site, arg func(string) string, language string,
) (map[string]any, error) {
	date, ok := dateOf(arg("date"))
	if !ok {
		return nil, plugin.Permanent(fmt.Errorf("the date %q is none (2026-11-25)", arg("date")))
	}
	lat, lon, err := place(st, arg)
	if err != nil {
		return nil, err
	}
	today := w.now().UTC().Truncate(24 * time.Hour)
	if date.Before(today.AddDate(0, 0, -1)) || date.After(today.AddDate(0, 0, 15)) {
		return nil, nil // before today, or beyond the forecast (in the time zone of the place, give or take a day)
	}
	unit := unitOf(st)
	got, ok, err := w.api.day(ctx, lat, lon, unit, date.Format(time.DateOnly))
	if err != nil || !ok {
		return nil, err
	}
	return map[string]any{
		"date": date.Format(time.DateOnly), "max": got.Max, "min": got.Min, "unit": unitSymbol(unit),
		"precipitation": got.Precipitation, "code": got.Code, "text": describe(got.Code, language),
		"attribution": attribution(language), "source": source,
	}, nil
}

// route answers a script in the browser of a visitor: GET …/now and …/day, the arguments in the query.
func (w *weather) route(ctx context.Context, req plugin.RouteRequest) (plugin.RouteResponse, error) {
	query, _ := url.ParseQuery(req.Query)
	language := "en"
	if strings.HasPrefix(strings.ToLower(req.Headers["Accept-Language"]), "de") {
		language = "de"
	}
	var value map[string]any
	var err error
	maxAge := 600
	switch req.Path {
	case "/now":
		value, err = w.current(ctx, req.Site, query.Get, language)
	case "/day":
		value, err = w.day(ctx, req.Site, query.Get, language)
		maxAge = 3600
	default:
		return answer(http.StatusNotFound, map[string]any{"error": "no such address"}, 0), nil
	}
	if err != nil {
		if plugin.IsPermanent(err) {
			return answer(http.StatusBadRequest, map[string]any{"error": err.Error()}, 0), nil
		}
		return answer(http.StatusBadGateway, map[string]any{"error": "Open-Meteo did not answer"}, 0), nil
	}
	if value == nil {
		return answer(http.StatusNotFound, map[string]any{"error": "the forecast does not reach the day"}, 0), nil
	}
	return answer(http.StatusOK, value, maxAge), nil
}

// answer is an answer in JSON, kept by browsers and caches for maxAge seconds (0: not at all).
func answer(status int, value any, maxAge int) plugin.RouteResponse {
	body, _ := json.Marshal(value)
	cache := "no-store"
	if maxAge > 0 {
		cache = "public, max-age=" + strconv.Itoa(maxAge)
	}
	return plugin.RouteResponse{Status: status, Body: body, Headers: map[string]string{
		"Content-Type": "application/json; charset=utf-8", "Cache-Control": cache,
	}}
}

// place is the place the arguments name, else that of the site.
func place(st plugin.Site, arg func(string) string) (lat, lon float64, err error) {
	latText, lonText := arg("latitude"), arg("longitude")
	if latText == "" && lonText == "" {
		latText, lonText = st.Settings["latitude"], st.Settings["longitude"]
	}
	lat, errLat := strconv.ParseFloat(strings.TrimSpace(latText), 64)
	lon, errLon := strconv.ParseFloat(strings.TrimSpace(lonText), 64)
	if errLat != nil || errLon != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return 0, 0, plugin.Permanent(errors.New("no place: the call names no latitude and longitude, " +
			"and the site sets none"))
	}
	return lat, lon, nil
}

// dateOf reads a day: 2026-11-25, or the start of a time such as 2026-11-25T19:30:00+01:00.
func dateOf(text string) (time.Time, bool) {
	text = strings.TrimSpace(text)
	if len(text) < len(time.DateOnly) {
		return time.Time{}, false
	}
	date, err := time.Parse(time.DateOnly, text[:len(time.DateOnly)])
	return date, err == nil
}

func unitOf(st plugin.Site) string {
	if st.Settings["unit"] == "fahrenheit" {
		return "fahrenheit"
	}
	return "celsius"
}

func unitSymbol(unit string) string {
	if unit == "fahrenheit" {
		return "°F"
	}
	return "°C"
}

func windUnit(unit string) string {
	if unit == "fahrenheit" {
		return "mph"
	}
	return "km/h"
}

// openMeteo is the API of Open-Meteo, as far as the plugin uses it.
type openMeteo struct {
	base string
	key  string // of a customer of the commercial API ("" for the free one)
	http *http.Client
}

type currentWeather struct {
	Temperature float64 `json:"temperature_2m"`
	Wind        float64 `json:"wind_speed_10m"`
	Code        int     `json:"weather_code"`
	Time        string  `json:"time"`
}

type dayWeather struct {
	Max, Min      float64
	Precipitation int
	Code          int
}

func (o *openMeteo) current(ctx context.Context, lat, lon float64, unit string) (currentWeather, error) {
	var got struct {
		Current currentWeather `json:"current"`
	}
	err := o.get(ctx, url.Values{
		"latitude": {strconv.FormatFloat(lat, 'f', 4, 64)}, "longitude": {strconv.FormatFloat(lon, 'f', 4, 64)},
		"current": {"temperature_2m,weather_code,wind_speed_10m"}, "temperature_unit": {unit},
		"wind_speed_unit": {map[string]string{"celsius": "kmh", "fahrenheit": "mph"}[unit]}, "timezone": {"auto"},
	}, &got)
	return got.Current, err
}

// day is the forecast of the day; ok is false where it has none.
func (o *openMeteo) day(ctx context.Context, lat, lon float64, unit, date string) (dayWeather, bool, error) {
	var got struct {
		Daily struct {
			Time          []string   `json:"time"`
			Code          []*int     `json:"weather_code"`
			Max           []*float64 `json:"temperature_2m_max"`
			Min           []*float64 `json:"temperature_2m_min"`
			Precipitation []*int     `json:"precipitation_probability_max"`
		} `json:"daily"`
	}
	err := o.get(ctx, url.Values{
		"latitude": {strconv.FormatFloat(lat, 'f', 4, 64)}, "longitude": {strconv.FormatFloat(lon, 'f', 4, 64)},
		"daily":            {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max"},
		"temperature_unit": {unit}, "timezone": {"auto"}, "start_date": {date}, "end_date": {date},
	}, &got)
	var outOfRange *apiError
	if errors.As(err, &outOfRange) && outOfRange.status == http.StatusBadRequest {
		return dayWeather{}, false, nil // a day it does not forecast (the time zone of the place moved it)
	}
	daily := got.Daily
	if err != nil || len(daily.Time) == 0 || len(daily.Code) == 0 || daily.Code[0] == nil ||
		len(daily.Max) == 0 || daily.Max[0] == nil || len(daily.Min) == 0 || daily.Min[0] == nil {
		return dayWeather{}, false, err
	}
	out := dayWeather{Max: *daily.Max[0], Min: *daily.Min[0], Code: *daily.Code[0]}
	if len(daily.Precipitation) > 0 && daily.Precipitation[0] != nil {
		out.Precipitation = *daily.Precipitation[0]
	}
	return out, true, nil
}

// apiError is an answer of Open-Meteo that is no success.
type apiError struct {
	status int
	reason string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("Open-Meteo answered %d: %s", e.status, e.reason)
}

func (o *openMeteo) get(ctx context.Context, query url.Values, into any) error {
	if o.key != "" {
		query.Set("apikey", o.key)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.base+"/forecast?"+query.Encode(), nil)
	if err != nil {
		return errors.New("the address of the API of Open-Meteo is none") // without the address: the key is in it
	}
	req.Header.Set("Accept", "application/json")
	resp, err := o.http.Do(req)
	if err != nil {
		var failed *url.Error // without the address, which holds the key
		if errors.As(err, &failed) {
			return fmt.Errorf("Open-Meteo does not answer: %w", failed.Err)
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		var failed struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(body, &failed)
		return &apiError{status: resp.StatusCode, reason: failed.Reason}
	}
	return json.Unmarshal(body, into)
}

// describe says what the code of the WMO means, in English or German.
func describe(code int, language string) string {
	texts, ok := weatherTexts[code]
	if !ok {
		return ""
	}
	if strings.HasPrefix(language, "de") {
		return texts[1]
	}
	return texts[0]
}

// weatherTexts are the codes of the WMO that Open-Meteo gives (WMO 4677), in English and German.
var weatherTexts = map[int][2]string{
	0:  {"Clear sky", "Klarer Himmel"},
	1:  {"Mainly clear", "Überwiegend klar"},
	2:  {"Partly cloudy", "Teilweise bewölkt"},
	3:  {"Overcast", "Bedeckt"},
	45: {"Fog", "Nebel"},
	48: {"Freezing fog", "Gefrierender Nebel"},
	51: {"Light drizzle", "Leichter Nieselregen"},
	53: {"Drizzle", "Nieselregen"},
	55: {"Heavy drizzle", "Starker Nieselregen"},
	56: {"Freezing drizzle", "Gefrierender Nieselregen"},
	57: {"Heavy freezing drizzle", "Starker gefrierender Nieselregen"},
	61: {"Light rain", "Leichter Regen"},
	63: {"Rain", "Regen"},
	65: {"Heavy rain", "Starker Regen"},
	66: {"Freezing rain", "Gefrierender Regen"},
	67: {"Heavy freezing rain", "Starker gefrierender Regen"},
	71: {"Light snow", "Leichter Schneefall"},
	73: {"Snow", "Schneefall"},
	75: {"Heavy snow", "Starker Schneefall"},
	77: {"Snow grains", "Schneegriesel"},
	80: {"Light showers", "Leichte Regenschauer"},
	81: {"Showers", "Regenschauer"},
	82: {"Violent showers", "Heftige Regenschauer"},
	85: {"Snow showers", "Schneeschauer"},
	86: {"Heavy snow showers", "Starke Schneeschauer"},
	95: {"Thunderstorm", "Gewitter"},
	96: {"Thunderstorm with hail", "Gewitter mit Hagel"},
	99: {"Thunderstorm with heavy hail", "Gewitter mit starkem Hagel"},
}
