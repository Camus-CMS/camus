package server_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/camus-cms/camus/plugin"
)

// shopPlugin is a ticket shop as a channel: it proposes the address of its shop for the page it hears of, and tells
// how it stands with the tickets of a page (see plugin.Channel.Availability).
type shopPlugin struct {
	mu   sync.Mutex
	args []map[string]any
}

func (sp *shopPlugin) asked() []map[string]any {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return append([]map[string]any(nil), sp.args...)
}

func (sp *shopPlugin) serve(t *testing.T) string {
	t.Helper()
	served := &plugin.Plugin{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "shop", Version: "1.0.0", Title: "Ticket shop",
			Events: []plugin.Subscription{
				{Type: plugin.EventPagePublished}, {Type: plugin.EventPageChanged}, {Type: plugin.EventPageWithdrawn},
			},
			Channel:   &plugin.Channel{PageTypes: []string{"event"}, Availability: "tickets"},
			Functions: []plugin.Function{{Name: "tickets", MaxAge: 60}},
		},
		OnPage: func(_ context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
			if event.Type == plugin.EventPageWithdrawn {
				return plugin.EventReply{Forget: true}, nil
			}
			return plugin.EventReply{Note: &plugin.Note{
				State: plugin.StateDone, Text: "In the shop",
				Proposals: []plugin.Proposal{
					{Field: "ticket_url", Value: "https://shop.example" + page.Page.URL, Label: "The shop"},
					{Field: "Not A Field", Value: "x"},
					{Field: "price", Value: "  "},
					{Field: "ticket_url", Value: "https://shop.example/twice"},
				},
			}}, nil
		},
		Functions: map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
			"tickets": func(_ context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
				sp.mu.Lock()
				sp.args = append(sp.args, req.Args)
				sp.mu.Unlock()
				switch req.Arg(plugin.ArgURL) {
				case "/events/a", "/events/d":
					return plugin.FunctionResult{Value: plugin.Availability{Left: 3, URL: "https://shop.example/a"}}, nil
				case "/events/b":
					return plugin.FunctionResult{Value: plugin.Availability{SoldOut: true}}, nil
				}
				return plugin.FunctionResult{Value: nil}, nil
			},
		},
	}
	server := httptest.NewServer(served.Handler(""))
	t.Cleanup(server.Close)
	return server.URL
}

// The view of an event shows how it stands with its tickets, as the ticket shop it is sent to tells it, on the live
// servers of the plugin and in the preview: few left, sold out; nothing for a cancelled one, of which the shop is not
// asked. The release keeps no HTML of such a page, but of an
// event that is sent nowhere. The values the shop proposes for the page come with its note, as far as they name a
// field.
func TestAnEventShowsTheTicketsAShopHasLeft(t *testing.T) {
	sp := &shopPlugin{}
	env := newEnv(t)
	env.write("themes/mini/theme.yaml", "title: Mini\nversion: 1.0.0\n")
	env.write("themes/mini/templates/default.full.gohtml", "<h1>{{.Model.Title}}</h1>")
	env.write("themes/mini/templates/event.full.gohtml", `<h1>{{.Model.Title}}</h1>`+
		`{{if ne (.Env.EventState .Model) "past"}}{{with .Env.Availability .Model}}<p class="availability{{if .sold_out}} sold-out{{end}}">{{if .sold_out}}<strong>{{$.Env.T "Sold out"}}</strong>{{else}}{{with .left}}<strong>{{$.Env.Tn . "Only one ticket left" "Only {n} tickets left"}}</strong> {{end}}{{with .url}}<a href="{{.}}" rel="noopener">{{$.Env.T "Tickets"}}</a>{{end}}{{end}}</p>{{end}}{{end}}`)
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  theme: mini\n")
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.test\n"+
		"plugins: {shop: {}}\n")
	env.write("sites/demo/events/_meta/_folder.yaml", "channels:\n  shop: {hall: big}\n")
	env.write("sites/demo/events/a.yaml", "type: event\ntitle: Concert A\nfields: {start: \"2030-12-07T20:00\", location: Hall}\n")
	env.write("sites/demo/events/b.yaml", "type: event\ntitle: Concert B\nfields: {start: \"2030-12-08T20:00\", location: Hall}\n")
	env.write("sites/demo/events/c.yaml", "type: event\ntitle: Concert C\nmeta: {channels: {shop: false}}\n"+
		"fields: {start: \"2030-12-09T20:00\", location: Hall}\n")
	env.write("sites/demo/events/d.yaml", "type: event\ntitle: Concert D\n"+
		"fields: {start: \"2030-12-10T20:00\", location: Hall, status: cancelled}\n")
	env.configure(fmt.Sprintf("plugins: {shop: {url: %q, rights: [channel, functions], live: true}}\n"+
		"plugin_data: {dir: %s}\n", sp.serve(t),
		t.TempDir()))
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")

	a := do(live, "GET", "/events/a", host("demo.test"))
	if a.Code != 200 || !strings.Contains(a.Body.String(), `<p class="availability"><strong>Only 3 tickets left</strong> `+
		`<a href="https://shop.example/a" rel="noopener">Tickets</a></p>`) {
		t.Fatalf("few left: %d %s", a.Code, a.Body)
	}
	if a.Header().Get("X-Camus-HTML") != "" {
		t.Error("the release keeps the HTML of a page that shows the tickets left")
	}
	if b := do(live, "GET", "/events/b", host("demo.test")); !strings.Contains(b.Body.String(),
		`<p class="availability sold-out"><strong>Sold out</strong></p>`) {
		t.Errorf("sold out: %d %s", b.Code, b.Body)
	}
	if c := do(live, "GET", "/events/c", host("demo.test")); c.Code != 200 ||
		strings.Contains(c.Body.String(), "availability") || c.Header().Get("X-Camus-HTML") == "" {
		t.Errorf("an event sent nowhere: %d %v %s", c.Code, c.Header(), c.Body)
	}
	if d := do(live, "GET", "/events/d", host("demo.test")); d.Code != 200 ||
		strings.Contains(d.Body.String(), "availability") {
		t.Errorf("a cancelled event: %d %s", d.Code, d.Body)
	}
	asked := sp.asked()
	if len(asked) == 0 {
		t.Fatal("the shop was not asked")
	}
	first := asked[0]
	channel, _ := first[plugin.ArgChannel].(map[string]any)
	if first[plugin.ArgURL] != "/events/a" || first[plugin.ArgLink] != "https://demo.test/events/a" ||
		first[plugin.ArgType] != "event" || first[plugin.ArgTitle] != "Concert A" || channel["hall"] != "big" {
		t.Fatalf("what the shop was asked: %+v", first)
	}
	for _, args := range asked {
		if args[plugin.ArgURL] == "/events/c" {
			t.Error("the shop was asked of an event sent nowhere")
		}
		if args[plugin.ArgURL] == "/events/d" {
			t.Error("the shop was asked of a cancelled event")
		}
	}
	// in the preview as well
	ed := env.handler("editorial")
	if p := do(ed, "GET", "/events/b", asEditor, host("demo.test")); !strings.Contains(p.Body.String(), "Sold out") {
		t.Errorf("the preview: %d %s", p.Code, p.Body)
	}

	// the note of the shop, with the values it proposes that name a field, once each
	var view struct {
		Channels []struct {
			Name string
			Note *plugin.Note
		}
	}
	eventually(t, "the note of the shop", func() bool {
		decodeJSON(t, do(ed, "GET", "/_camus/api/sites/demo/channels?path=/sites/demo/events/a.yaml", asEditor), &view)
		return len(view.Channels) == 1 && view.Channels[0].Note != nil
	})
	if proposals := view.Channels[0].Note.Proposals; len(proposals) != 1 || proposals[0].Field != "ticket_url" ||
		proposals[0].Value != "https://shop.example/events/a" || proposals[0].Label != "The shop" {
		t.Fatalf("the proposals: %+v", proposals)
	}
}
