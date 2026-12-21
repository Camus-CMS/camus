package server_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

// withHeaders sends every request of an MCP client with the headers of a person or a script.
type withHeaders struct {
	set  func(*http.Request)
	next http.RoundTripper
}

func (h withHeaders) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	h.set(r)
	return h.next.RoundTrip(r)
}

// mcpSession connects an MCP client to the editorial server, its requests made with set (who makes them), in the
// protocol version (""; the newest).
func mcpSession(t *testing.T, editorial http.Handler, set func(*http.Request), version string) *mcp.ClientSession {
	t.Helper()
	server := httptest.NewServer(editorial)
	t.Cleanup(server.Close)
	return mcpSessionAt(t, server.URL, set, version)
}

// mcpSessionAt connects an MCP client as mcpSession does, to the editorial server at address.
func mcpSessionAt(t *testing.T, address string, set func(*http.Request), version string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	transport := &mcp.StreamableClientTransport{
		Endpoint:             address + "/_camus/api/mcp",
		HTTPClient:           &http.Client{Transport: withHeaders{set: set, next: http.DefaultTransport}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}
	session, err := client.Connect(t.Context(), transport, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// callTool calls a tool and returns its answer as JSON (an object), or as text, and whether it is an error.
func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) (map[string]any, string, bool) {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text := ""
	for _, content := range res.Content {
		if typed, ok := content.(*mcp.TextContent); ok {
			text += typed.Text
		}
	}
	var out map[string]any
	if res.StructuredContent != nil {
		data, _ := json.Marshal(res.StructuredContent)
		_ = json.Unmarshal(data, &out)
	}
	return out, text, res.IsError
}

func toolNames(t *testing.T, session *mcp.ClientSession) []string {
	t.Helper()
	list, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

func TestAnAgentReadsChangesAndPublishesPagesThroughTheMCPServer(t *testing.T) {
	for _, version := range []string{"", "2025-11-25"} { // the newest protocol, and the one before it with a handshake
		t.Run("protocol "+version, func(t *testing.T) {
			env := newEnv(t)
			if err := env.publishAll(); err != nil { // a partial publish goes on from what is live
				t.Fatal(err)
			}
			editorial := env.handler("editorial")
			agent := mcpSession(t, editorial, asEditor, version)
			if names := toolNames(t, agent); len(names) != 36 || !slices.Contains(names, "publish") || !slices.Contains(names, "read_file") {
				t.Fatalf("the tools: %v", names)
			}
			if version == "" && agent.InitializeResult() != nil &&
				!strings.Contains(agent.InitializeResult().Instructions, "ref:/address") {
				t.Errorf("the instructions say how Camus keeps its content: %+v", agent.InitializeResult())
			}

			sites, _, failed := callTool(t, agent, "list_sites", nil)
			if failed || !strings.Contains(asJSON(sites), `"name":"demo"`) || !strings.Contains(asJSON(sites), `"may_publish":true`) {
				t.Fatalf("the sites: %v", sites)
			}
			described, _, failed := callTool(t, agent, "describe_site", map[string]any{"site": "demo"})
			if failed || !strings.Contains(asJSON(described), `"name":"event"`) || !strings.Contains(asJSON(described), `"/sites/demo/news/a.yaml"`) ||
				described["field_kinds"] == nil {
				t.Fatalf("the types with their fields and examples: %v", described)
			}
			if _, text, failed := callTool(t, agent, "describe_site", map[string]any{"site": "nowhere"}); !failed || !strings.Contains(text, "demo") {
				t.Errorf("an unknown site names those there are: %s", text)
			}
			pages, _, _ := callTool(t, agent, "list_pages", map[string]any{"site": "demo", "folder": "/news"})
			if pages["total"] != float64(1) || !strings.Contains(asJSON(pages), `"address":"/news/a"`) {
				t.Fatalf("the pages below /news: %v", pages)
			}

			page, _, failed := callTool(t, agent, "read_page", map[string]any{"path": "/sites/demo/news/a.yaml"})
			if failed || page["shows"] != "page" || !strings.Contains(page["yaml"].(string), "Teaser A") || page["version"] == "" {
				t.Fatalf("read: %v", page)
			}
			// a value into the draft: the page stays as it is until the draft is saved
			changed, _, failed := callTool(t, agent, "change_fields", map[string]any{
				"path": "/sites/demo/news/a.yaml", "version": page["version"],
				"set": []map[string]any{{"field": "fields.teaser", "value": "Teaser from the agent"}},
			})
			if failed || changed["draft"] != true || strings.Contains(env.read("sites/demo/news/a.yaml"), "from the agent") {
				t.Fatalf("into the draft: %v", changed)
			}
			draft, _, _ := callTool(t, agent, "read_page", map[string]any{"path": "sites/demo/news/a.yaml"})
			if draft["shows"] != "draft" || !strings.Contains(draft["yaml"].(string), "from the agent") {
				t.Fatalf("the draft is what the agent reads next: %v", draft)
			}
			if _, text, failed := callTool(t, agent, "update_page", map[string]any{
				"path": "/sites/demo/news/a.yaml", "version": page["version"], "yaml": "type: article\ntitle: Old\n",
			}); !failed || !strings.Contains(text, "409") {
				t.Errorf("a version the draft has left behind: %s", text)
			}
			if saved, _, failed := callTool(t, agent, "save_draft", map[string]any{"path": "/sites/demo/news/a.yaml"}); failed || saved["draft"] != false ||
				!strings.Contains(env.read("sites/demo/news/a.yaml"), "Teaser from the agent") {
				t.Fatalf("the draft became the page: %v", saved)
			}

			// a new page; one that lacks what its type requires says so
			created, _, failed := callTool(t, agent, "create_page", map[string]any{
				"path": "/sites/demo/news/b.yaml", "yaml": "type: article\ntitle: Article B\nfields:\n  teaser: Teaser B\n",
			})
			if failed || created["address"] != "/news/b" || created["problems"] != nil {
				t.Fatalf("created: %v", created)
			}
			if _, text, failed := callTool(t, agent, "create_page", map[string]any{
				"path": "/sites/demo/news/b.yaml", "yaml": "type: article\ntitle: Again\n",
			}); !failed || !strings.Contains(text, "already exists") {
				t.Errorf("never over a page: %s", text)
			}
			event, _, _ := callTool(t, agent, "create_page", map[string]any{
				"path": "/sites/demo/events/fair.yaml", "yaml": "type: event\ntitle: Fair\n",
			})
			if problems := asJSON(event["problems"]); !strings.Contains(problems, `\"Start\" is required`) || !strings.Contains(problems, `\"Venue\" is required`) {
				t.Errorf("an event without its start and its venue: %v", event)
			}
			if _, text, failed := callTool(t, agent, "read_page", map[string]any{"path": "/sites/demo/news"}); !failed || !strings.Contains(text, "ends in .yaml") {
				t.Errorf("a folder is no page: %s", text)
			}

			if found, _, _ := callTool(t, agent, "search", map[string]any{"query": "Article B"}); !strings.Contains(asJSON(found), "/sites/demo/news/b.yaml") {
				t.Errorf("the search finds the new page: %v", found)
			}
			if _, text, _ := callTool(t, agent, "list_changes", nil); !strings.Contains(text, "news/b.yaml") {
				t.Errorf("what is not live: %s", text)
			}
			if _, text, failed := callTool(t, agent, "publish", map[string]any{"message": "All"}); !failed || !strings.Contains(text, "sites or paths") {
				t.Errorf("an agent names what it publishes: %s", text)
			}
			checked, _, failed := callTool(t, agent, "publish", map[string]any{
				"paths": []string{"/sites/demo/news/b.yaml"}, "dry_run": true, // a dry run needs no message
			})
			if failed || checked["done"] != "checked" || !strings.Contains(asJSON(checked["changes"]), "news/b.yaml") {
				t.Fatalf("the dry run: %v", checked)
			}
			published, _, failed := callTool(t, agent, "publish", map[string]any{
				"message": "Article B", "paths": []string{"/sites/demo/news/b.yaml"},
			})
			if failed || published["done"] != "published" || published["id"] == nil {
				t.Fatalf("published: %v", published)
			}
			if _, text, _ := callTool(t, agent, "list_changes", nil); strings.Contains(text, "news/b.yaml") || !strings.Contains(text, "events/fair.yaml") {
				t.Errorf("only the page went live: %s", text)
			}
		})
	}
}

// A change names a value of the page: its title or type, a field of it or of its metadata. The API refuses a key
// beside them, which would be no part of the page ("teaser" for "fields.teaser"), and change_fields takes the name of
// a field alone for the field of the page, as models write it.
func TestAChangeNamesAValueOfThePage(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const file = "sites/demo/news/a.yaml"
	before := env.read(file)
	for name, body := range map[string]string{
		"a key beside the fields": `{"set":[{"path":"teaser","value":"Stray"}]}`,
		"the fields as a text":    `{"set":[{"path":"fields","value":"Stray"}]}`,
		"a key below another one": `{"set":[{"path":"other.teaser","value":"Stray"}]}`,
	} {
		if w := do(editorial, "PATCH", "/_camus/api/models/"+file, body, asEditor); w.Code != 400 || env.read(file) != before {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}

	agent := mcpSession(t, editorial, asEditor, "")
	page, _, _ := callTool(t, agent, "read_page", map[string]any{"path": "/" + file})
	changed, text, failed := callTool(t, agent, "change_fields", map[string]any{
		"path": "/" + file, "version": page["version"], "draft": false,
		"set": []map[string]any{{"field": "teaser", "value": "Teaser by its name"}, {"field": "title", "value": "Titled"}},
	})
	saved := env.read(file)
	if failed || changed["draft"] != false || !strings.Contains(saved, "  teaser: Teaser by its name") ||
		!strings.Contains(saved, "title: Titled") || strings.Contains(saved, "\nteaser:") {
		t.Errorf("a field by its name: %v %s\n%s", changed, text, saved)
	}
}

// asJSON is v as JSON text.
func asJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestWhereAnApprovalIsRequiredTheAgentSubmitsWhatItPublishes(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	env.configure("approval: {required: true}\n")
	agent := mcpSession(t, env.handler("editorial"), asEditor, "")
	created, _, failed := callTool(t, agent, "create_page", map[string]any{
		"path": "/sites/demo/news/c.yaml", "yaml": "type: article\ntitle: Article C\n",
	})
	if failed {
		t.Fatalf("created: %v", created)
	}
	checked, text, failed := callTool(t, agent, "publish", map[string]any{
		"message": "Article C", "paths": []string{"/sites/demo/news/c.yaml"}, "dry_run": true,
	})
	if failed || checked["done"] != "checked" {
		t.Fatalf("the dry run: %v %s", checked, text)
	}
	submitted, _, failed := callTool(t, agent, "publish", map[string]any{
		"message": "Article C", "paths": []string{"/sites/demo/news/c.yaml"},
	})
	if failed || submitted["done"] != "submitted" || submitted["state"] != "pending" {
		t.Fatalf("submitted for approval: %v", submitted)
	}
}

func TestAnAgentWorksWithTheTokenOfItsAccountAndNoFurther(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	env := localEnv(t, "local: {dir: @AUTHDIR@}")
	editorial := env.handler("editorial")
	admin, _ := loginAs(t, editorial, "rosa", "a long password")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, withSession(admin)); w.Code != 201 { // the base of a partial one
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/users", `{"username":"emil","roles":["editor"],"password":"a long password"}`, withSession(admin)); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	emil, _ := loginAs(t, editorial, "emil", "a long password")
	w := do(editorial, "POST", "/_camus/auth/password", `{"current":"a long password","new":"a new long password"}`, withSession(emil))
	if w.Code != 204 {
		t.Fatalf("password: %d %s", w.Code, w.Body)
	}
	emil = cookieOf(w)
	tokenOf := func(body string) func(*http.Request) {
		t.Helper()
		w := do(editorial, "POST", "/_camus/auth/tokens", `{"name":"Agent","roles":["editor"],"days":30,`+body+`"password":"a new long password"}`, withSession(emil))
		token, _ := jsonBody(t, w)["token"].(string)
		if w.Code != 201 || token == "" {
			t.Fatalf("made: %d %s", w.Code, w.Body)
		}
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	}

	// without a token: refused, with how to sign in
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`
	jsonRPC := func(r *http.Request) {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
	}
	if w := do(editorial, "POST", "/_camus/api/mcp", initialize, jsonRPC); w.Code != 401 || !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Bearer") {
		t.Errorf("no token: %d %v", w.Code, w.Header())
	}
	// a page of another origin in a browser
	if w := do(editorial, "POST", "/_camus/api/mcp", initialize, jsonRPC, tokenOf(""), hdr("Origin", "https://elsewhere.example")); w.Code != 403 {
		t.Errorf("another origin: %d %s", w.Code, w.Body)
	}

	// a token that only reads gets only the tools that read
	reader := mcpSession(t, editorial, tokenOf(`"read_only":true,`), "")
	if names := toolNames(t, reader); len(names) != 15 || slices.Contains(names, "update_page") || slices.Contains(names, "delete") || !slices.Contains(names, "read_page") {
		t.Errorf("the tools of a reading token: %v", names)
	}
	if page, _, failed := callTool(t, reader, "read_page", map[string]any{"path": "/sites/demo/news/a.yaml"}); failed || page["title"] != "Article A" {
		t.Errorf("it reads: %v", page)
	}

	// an editor's token: what the account may not publish it submits for approval, in the account's name
	agent := mcpSession(t, editorial, tokenOf(""), "")
	created, _, failed := callTool(t, agent, "create_page", map[string]any{
		"path": "/sites/blog/news.yaml", "yaml": "type: page\ntitle: News\n",
	})
	if failed {
		t.Fatalf("created: %v", created)
	}
	submitted, text, failed := callTool(t, agent, "publish", map[string]any{"message": "News", "sites": []string{"blog"}})
	if failed || submitted["done"] != "submitted" || submitted["by"] != "emil" {
		t.Fatalf("submitted: %v %s", submitted, text)
	}
}

// create_page says where a new page goes in the menu of its site when the menu names the pages of its type one by one:
// such a page does not come into the menu by itself. A page of a type the menu does not name one by one, and one the
// menu names already, get no such hint.
func TestCreatePageSaysWhereANewPageGoesInTheMenu(t *testing.T) {
	env, sites := shippedSites(t, "kulturkreis")
	agent := mcpSession(t, env.handler("editorial"), asEditor, "")

	group, _, failed := callTool(t, agent, "create_page", map[string]any{
		"path": "/sites/kulturkreis/programm/social-media/index.yaml",
		"yaml": "type: group\ntitle: Social Media\nfields:\n  teaser: Posts about the events of the club.\n",
	})
	hint, _ := group["menu"].(string)
	if failed || !strings.Contains(hint, `url: ref:/programm/social-media) below the entry "Arbeitskreise"`) ||
		!strings.Contains(hint, "/sites/kulturkreis/_navigation.yaml") {
		t.Fatalf("a working group: %v", group)
	}

	// the menu names it already: an agent added the entry before the page
	menu, _, _ := callTool(t, agent, "read_page", map[string]any{"path": "/sites/kulturkreis/_navigation.yaml"})
	text := menu["yaml"].(string)
	text = strings.Replace(text, "url: ref:/programm/musik\n", "url: ref:/programm/musik\n"+
		"        - label: Film\n          url: ref:/programm/film\n", 1)
	if _, _, failed := callTool(t, agent, "update_page", map[string]any{
		"path": "/sites/kulturkreis/_navigation.yaml", "version": menu["version"], "yaml": text, "draft": false,
	}); failed {
		t.Fatalf("the entry first:\n%s", text)
	}
	if saved, err := os.ReadFile(filepath.Join(sites, "kulturkreis", "_navigation.yaml")); err != nil ||
		!strings.Contains(string(saved), "ref:/programm/film") {
		t.Fatalf("the menu: %v\n%s", err, saved)
	}
	if film, _, failed := callTool(t, agent, "create_page", map[string]any{
		"path": "/sites/kulturkreis/programm/film/index.yaml",
		"yaml": "type: group\ntitle: Film\nfields:\n  teaser: Films in the hall of the club.\n",
	}); failed || film["menu"] != nil {
		t.Errorf("a working group the menu names already: %v", film)
	}

	// an event: the menu names none of them
	if event, _, failed := callTool(t, agent, "create_page", map[string]any{
		"path": "/sites/kulturkreis/programm/musik/2027/spring-concert.yaml", "yaml": "type: event\ntitle: Spring Concert\n",
	}); failed || event["menu"] != nil {
		t.Errorf("an event: %v", event)
	}
}

func TestTheMCPServerCanBeSwitchedOff(t *testing.T) {
	env := newEnv(t)
	env.configure("editorial: {mcp: {enabled: false}}\n")
	if w := do(env.handler("editorial"), "POST", "/_camus/api/mcp", `{}`, asEditor); w.Code != 404 {
		t.Errorf("switched off: %d %s", w.Code, w.Body)
	}
}

func TestTheAuditRecordsTheRequestsOfTheToolsNotTheProtocol(t *testing.T) {
	env := newEnv(t)
	cfg, err := config.Load(env.cfgPath, "editorial")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &lockedBuffer{}
	editorial, err := server.New(ctx, cfg, slog.New(slog.NewJSONHandler(log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	agent := mcpSession(t, editorial, asEditor, "")
	if _, text, failed := callTool(t, agent, "read_page", map[string]any{"path": "/sites/demo/news/a.yaml"}); failed {
		t.Fatal(text)
	}
	if _, text, failed := callTool(t, agent, "create_page", map[string]any{
		"path": "/sites/demo/news/b.yaml", "yaml": "type: article\ntitle: B\n",
	}); failed {
		t.Fatal(text)
	}
	stop(cancel, editorial)
	editorial.Stop()

	events := log.events(t)
	var actions []string
	for _, event := range events {
		actions = append(actions, event.Action)
	}
	want := []string{ // the read is none, nor is the protocol around the tools
		audit.ActionServerStart,
		audit.ActionRequestStart, audit.ActionContentWrite, audit.ActionRequestEnd,
		audit.ActionServerStop,
	}
	if strings.Join(actions, " ") != strings.Join(want, " ") {
		t.Fatalf("actions:\n%v\nwant\n%v", actions, want)
	}
	if start := events[1]; start.Target["route"] != "PUT /_camus/api/models/{path...}" ||
		start.Target["path"] != "sites/demo/news/b.yaml" || start.Actor.User != editor || start.Actor.Via != "header" {
		t.Errorf("the request of the tool, as the agent made it: %+v", start)
	}
}

func TestAnAgentTranslatesAPageWhereCamusProposes(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\n")
	agent := mcpSession(t, env.handler("editorial"), asEditor, "")
	plan, text, failed := callTool(t, agent, "create_translation", map[string]any{"path": "/sites/demo/news/a.yaml", "language": "en"})
	if failed || plan["done"] != true || plan["path"] != "/sites/demo/en/news/a.yaml" {
		t.Fatalf("translated: %v %s", plan, text)
	}
	page, _, _ := callTool(t, agent, "read_page", map[string]any{"path": "/sites/demo/en/news/a.yaml"})
	if !strings.Contains(asJSON(page["translation"]), "/sites/demo/news/a.yaml") {
		t.Errorf("the copy names its original: %v", page)
	}
	if _, text, failed := callTool(t, agent, "create_translation", map[string]any{"path": "/sites/demo/news/a.yaml", "language": "fr"}); !failed || !strings.Contains(text, "fr") {
		t.Errorf("a language the site does not have: %s", text)
	}
}
