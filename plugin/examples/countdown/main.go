// Command countdown is the example plugin of docs/PLUGINS.md: it counts the days until a date, such as the start of an
// event, for the pages of the sites that use it. ../python/countdown.py is the same plugin in Python, and both answer
// alike (a test of the server starts each and asks them the same).
//
//	go build -o countdown ./examples/countdown    # in plugin/, the module of the package
//
// What a site sets for it (plugins: {countdown: {time_zone: Europe/Berlin}}): the time zone in which the days are
// counted (default UTC). Its function until {date} gives the days until the date and says them in the language of the
// page; its route GET /-/plugins/countdown/until?date=… gives the same as JSON to a script in the browser; its
// action Count the days says them in the editorial UI; and it logs every release that goes live.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/camus-cms/camus/plugin"
)

func main() {
	plugin.Serve(newPlugin())
}

// logger writes JSON on stderr, which a server that started the plugin takes into its own log.
var logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))

// newPlugin is the plugin: its manifest, and what answers each of its requests.
func newPlugin() *plugin.Plugin {
	return &plugin.Plugin{
		Manifest: manifest,
		Log:      logger,
		OnEvent:  onEvent,
		Functions: map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
			"until": until,
		},
		OnRoute: onRoute,
		Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			"count": countDays,
		},
	}
}

// manifest says what the plugin is and offers. Its texts are in English; Translations has them in German.
var manifest = plugin.Manifest{
	API:         plugin.APIVersion,
	ID:          "countdown",
	Version:     "1.0.0",
	Title:       "Countdown",
	Description: "Counts the days until a date, such as the start of an event.",
	Settings: []plugin.Field{{
		Name: "time_zone", Label: "Time zone", Default: "UTC",
		Help: "The time zone in which the days are counted, such as Europe/Berlin.",
	}},
	Events: []plugin.Subscription{{Type: plugin.EventReleaseLive}},
	Functions: []plugin.Function{{
		Name: "until", Description: "The days until a date, and what that is in words.",
		MaxAge: 3600, Stale: -1, // an answer from yesterday would count wrong
	}},
	Routes: []plugin.Route{{Path: "/until", Description: "The days until ?date=…, as JSON."}},
	Actions: []plugin.Action{{
		ID: "count", Context: plugin.ContextSite, Label: "Count the days", Role: plugin.RoleEditor,
		Params: []plugin.Field{{Name: "date", Label: "Date", Help: "Such as 2026-12-24.", Required: true}},
	}},
	Translations: map[string]map[string]string{"de": {
		"Counts the days until a date, such as the start of an event.": "Zählt die Tage bis zu einem Datum, etwa " +
			"dem Beginn einer Veranstaltung.",
		"Time zone": "Zeitzone",
		"The time zone in which the days are counted, such as Europe/Berlin.": "Die Zeitzone, in der die Tage " +
			"gezählt werden, etwa Europe/Berlin.",
		"The days until a date, and what that is in words.": "Die Tage bis zu einem Datum, und was das in Worten ist.",
		"The days until ?date=…, as JSON.":                  "Die Tage bis ?date=…, als JSON.",
		"Count the days":                                    "Tage zählen",
		"Date":                                              "Datum",
		"Such as 2026-12-24.":                               "Etwa 2026-12-24.",
	}},
}

// until answers the function until: {{ with .Env.Plugin "countdown" "until" (dict "date" .Fields.start) }}.
func until(_ context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
	days, now, err := count(req.Site, req.Arg("date"))
	if err != nil {
		return plugin.FunctionResult{}, plugin.Permanent(err) // 422: this call gets nothing, the others go on
	}
	// the answer holds until the day ends in the time zone of the site
	return plugin.FunctionResult{Value: answer(days, req.Language), MaxAge: untilMidnight(now)}, nil
}

// onRoute answers GET /-/plugins/countdown/until?date=… with the same as the function, as JSON.
func onRoute(_ context.Context, req plugin.RouteRequest) (plugin.RouteResponse, error) {
	query, _ := url.ParseQuery(req.Query)
	days, _, err := count(req.Site, query.Get("date"))
	if err != nil {
		// a question the visitor asked wrong is answered, not failed
		return jsonResponse(http.StatusBadRequest, map[string]string{"error": err.Error()}, "no-store"), nil
	}
	return jsonResponse(http.StatusOK, answer(days, req.Headers["Accept-Language"]), "max-age=300"), nil
}

// countDays does the action Count the days.
func countDays(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
	date := req.Params["date"]
	days, _, err := count(req.Site, date)
	if err != nil {
		return plugin.ActionResult{}, plugin.Permanent(err) // the UI shows the error to the person
	}
	return plugin.ActionResult{Message: fmt.Sprintf("%s: %s.", date, say(days, "en"))}, nil
}

// onEvent hears of the releases that go live.
func onEvent(ctx context.Context, event plugin.Event) error {
	var live plugin.ReleaseLive
	if err := event.Decode(&live); err != nil {
		return err // permanent: the event is not sent again
	}
	sites := make([]string, 0, len(live.Sites))
	for _, s := range live.Sites {
		sites = append(sites, s.Name)
	}
	logger.InfoContext(ctx, "a release went live", "release", live.Release, "sites", strings.Join(sites, ","))
	return nil // taken; another error would have Camus send it again later
}

// count is how many days lie between today, in the time zone of the site, and the date (2026-12-24, or the start of
// an event such as 2026-12-24T19:00), and the time now in that zone.
func count(site plugin.Site, date string) (int, time.Time, error) {
	name := cmp.Or(site.Settings["time_zone"], "UTC")
	zone, err := time.LoadLocation(name)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("the time zone %q is unknown", name)
	}
	day, err := time.Parse(time.DateOnly, date[:min(len(date), len(time.DateOnly))])
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("%q is no date such as 2026-12-24", date)
	}
	now := time.Now().In(zone)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return int(day.Sub(today).Hours() / 24), now, nil
}

// untilMidnight is how many seconds are left of the day of now, in its time zone.
func untilMidnight(now time.Time) int {
	tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
	return max(1, min(86400, int(tomorrow.Sub(now).Seconds())))
}

// answer is what the function and the route give: the days, and what that is in words in the language.
func answer(days int, language string) map[string]any {
	return map[string]any{"days": days, "text": say(days, language)}
}

// texts are the words of the plugin, in English and in German.
var texts = map[string]struct{ today, tomorrow, yesterday, in, ago string }{
	"en": {"today", "tomorrow", "yesterday", "in %d days", "%d days ago"},
	"de": {"heute", "morgen", "gestern", "in %d Tagen", "vor %d Tagen"},
}

// say says the days in words, in German for a language such as "de" or "de-DE,de;q=0.9", else in English.
func say(days int, language string) string {
	words := texts["en"]
	if strings.HasPrefix(strings.ToLower(language), "de") {
		words = texts["de"]
	}
	switch {
	case days == 0:
		return words.today
	case days == 1:
		return words.tomorrow
	case days == -1:
		return words.yesterday
	case days > 1:
		return fmt.Sprintf(words.in, days)
	default:
		return fmt.Sprintf(words.ago, -days)
	}
}

// jsonResponse is an answer to a visitor with the value as JSON.
func jsonResponse(status int, value any, cacheControl string) plugin.RouteResponse {
	body, _ := json.Marshal(value)
	return plugin.RouteResponse{
		Status:  status,
		Headers: map[string]string{"Content-Type": "application/json", "Cache-Control": cacheControl},
		Body:    body,
	}
}
