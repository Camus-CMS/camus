package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

// toolModel is a service with the API of OpenAI whose model calls the tools of a request as a script says, by the
// question of the editor and the results it has got since: for "teaser" it reads the page and the pages of another
// site, then changes the teaser of the page; for "blog" it reads, searches and lists what belongs to another site, and
// reads a file of it through a path that climbs out of its own; for
// "Publish" it checks what would go live, then publishes; for "Delete" it checks what deleting a folder takes along,
// then deletes it; for "subtitle" it changes a value with arguments the tool does not take; for "working group" it
// creates one on the site kulturkreis; and once it has the results it needs, it answers with what the last of them
// said.
type toolModel struct {
	mu       sync.Mutex
	requests []map[string]any
}

func (m *toolModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req map[string]any
	body, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(body, &req)
	m.mu.Lock()
	m.requests = append(m.requests, req)
	m.mu.Unlock()
	question, results := "", []string{}
	for _, raw := range req["messages"].([]any) {
		message := raw.(map[string]any)
		content, _ := message["content"].(string)
		switch message["role"] {
		case "user":
			question, results = content, nil
		case "tool":
			results = append(results, content)
		}
	}
	text, calls := "", []map[string]any{}
	call := func(name string, arguments map[string]any) {
		data, _ := json.Marshal(arguments)
		calls = append(calls, map[string]any{
			"index": len(calls), "id": fmt.Sprintf("call_%d_%d", len(results), len(calls)), "type": "function",
			"function": map[string]any{"name": name, "arguments": string(data)},
		})
	}
	switch {
	case strings.Contains(question, "teaser") && len(results) == 0:
		text = "Let me read the page."
		call("read_page", map[string]any{"path": "/sites/demo/news/a.yaml"})
		call("list_pages", map[string]any{"site": "blog"})
	case strings.Contains(question, "teaser") && len(results) == 2:
		var page struct{ Version string }
		_ = json.Unmarshal([]byte(results[0]), &page)
		call("change_fields", map[string]any{
			"path": "/sites/demo/news/a.yaml", "version": page.Version,
			"set": []any{map[string]any{"field": "fields.teaser", "value": "A new teaser"}},
		})
	case strings.Contains(question, "blog") && len(results) == 0:
		call("read_page", map[string]any{"path": "/sites/blog/index.yaml"})
		call("search", map[string]any{"query": "Blog"})
		call("list_sites", map[string]any{})
		call("read_file", map[string]any{"site": "demo", "path": "/../blog/media/plan.svg"})
	case strings.Contains(question, "Publish") && len(results) == 0:
		call("publish", map[string]any{"sites": []string{"demo"}, "dry_run": true})
	case strings.Contains(question, "Delete") && len(results) == 0:
		call("delete", map[string]any{"path": "/sites/demo/news", "dry_run": true})
	case strings.Contains(question, "Delete") && len(results) == 1:
		call("delete", map[string]any{"path": "/sites/demo/news"})
	case strings.Contains(question, "subtitle") && len(results) == 0:
		call("change_fields", map[string]any{
			"path": "/sites/demo/news/a.yaml", "version": "1",
			"set": []any{map[string]any{"path": "fields.subtitle", "value": "A subtitle"}},
		})
	case strings.Contains(question, "working group") && len(results) == 0:
		text = "I'll create it."
		call("create_page", map[string]any{
			"path": "/sites/kulturkreis/programm/social-media/index.yaml",
			"yaml": "type: group\ntitle: Social Media\nfields:\n  teaser: Posts about the events of the club.\n",
		})
	case strings.Contains(question, "Publish") && len(results) == 1:
		text = "It can go live."
		call("publish", map[string]any{"sites": []string{"demo"}})
	default:
		text = "Done. The tool said: " + results[len(results)-1]
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(delta map[string]any) {
		data, _ := json.Marshal(map[string]any{"model": "tool-model", "choices": []any{map[string]any{"delta": delta}}})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
	}
	for _, word := range strings.SplitAfter(text, " ") {
		send(map[string]any{"content": word})
	}
	if len(calls) > 0 {
		send(map[string]any{"tool_calls": calls})
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

// With the tools, the help assistant adds a page it creates to the menu itself where the menu names the pages of its
// type one by one: the outline of the site names the file of the menu and how its entries are written, the
// instructions tell it to, and create_page answers where the entry goes. Without the tools it says that an editor adds
// it by hand (see TestTheHelpAssistantKnowsTheSite).
func TestTheHelpAssistantWithToolsAddsANewPageToTheMenu(t *testing.T) {
	env, sites := shippedSites(t, "kulturkreis")
	store := filepath.Join(filepath.Dir(sites), "site-store", "kulturkreis.yaml")
	if err := os.WriteFile(store, []byte("hosts: [kulturkreis.localtest.me]\nai: [help, tools]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	model := &toolModel{}
	withAIService(t, env, model)
	editorial := env.handler("editorial")
	ask := func(more map[string]any) toolAnswer {
		t.Helper()
		in := map[string]any{
			"question": "Create a new working group Social Media.", "lang": "en",
			"where": map[string]string{"view": "content", "site": "kulturkreis", "path": "/sites/kulturkreis"},
		}
		maps.Copy(in, more)
		body, _ := json.Marshal(in)
		w := do(editorial, "POST", "/_camus/api/ai/help", string(body), asEditor)
		if w.Code != 200 {
			t.Fatalf("help: %d %s", w.Code, w.Body)
		}
		return readToolAnswer(t, w.Body.String())
	}

	asked := ask(nil)
	if asked.Wait == nil || asked.Wait["tool"] != "create_page" {
		t.Fatalf("the page waits: %+v", asked)
	}
	system := model.requests[0]["messages"].([]any)[0].(map[string]any)["content"].(string)
	for _, want := range []string{
		"Its menu (the navigation), the file /sites/kulturkreis/_navigation.yaml: its field items is the list of the " +
			"entries, each with a label, a url",
		"- Arbeitskreise → /arbeitskreise\n  - Musik → /programm/musik",
		"The menu names them one by one, under \"Arbeitskreise\": a new one does not come into the menu by itself; " +
			"when you create one, add it there as well.",
		"a page of it that you create goes into the menu as well",
		"draft false, for the page is there already",
	} {
		if !strings.Contains(system, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	if strings.Contains(system, "by hand") {
		t.Error("the instructions say the menu is changed by hand, which the assistant does itself")
	}

	allowed := ask(map[string]any{
		"steps": asked.Wait["steps"], "decision": map[string]any{"id": asked.Wait["id"], "run": true},
	})
	if len(allowed.Steps) != 1 || allowed.Steps[0]["error"] != nil {
		t.Fatalf("created: %+v", allowed)
	}
	for _, want := range []string{
		`The menu of the site names the pages of this type one by one, and not this one`,
		`url: ref:/programm/social-media) below the entry \"Arbeitskreise\"`,
		"with change_menu (site: kulturkreis, action: add, under: /arbeitskreise)",
	} {
		if !strings.Contains(allowed.Text, want) {
			t.Errorf("the answer of create_page lacks %q: %s", want, allowed.Text)
		}
	}
}

// toolAnswer is what an answer of the help assistant that works with tools says in its lines.
type toolAnswer struct {
	Text    string
	Sources []any // the sections of the handbook the answer was told
	Pages   []any // the pages of the site it was told
	Steps   []map[string]any
	Wait    map[string]any
	Done    bool
	Error   string
}

func readToolAnswer(t *testing.T, body string) toolAnswer {
	t.Helper()
	var out toolAnswer
	for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
		var piece struct {
			Delta   string
			Sources []any
			Pages   []any
			Step    map[string]any
			Wait    map[string]any
			Done    bool
			Error   string
		}
		if err := json.Unmarshal([]byte(line), &piece); err != nil {
			t.Fatalf("line %q: %v", line, err)
		}
		out.Text += piece.Delta
		out.Sources = append(out.Sources, piece.Sources...)
		out.Pages = append(out.Pages, piece.Pages...)
		if piece.Step != nil {
			out.Steps = append(out.Steps, piece.Step)
		}
		if piece.Wait != nil {
			out.Wait = piece.Wait
		}
		out.Done = out.Done || piece.Done
		out.Error += piece.Error
	}
	return out
}

// Where a site asks for it (ai: [tools]), the help assistant works with the tools of the MCP server: what reads runs at
// once, a change waits for the editor and runs once they allow it, with their rights, into their draft, and the audit
// names the assistant; what they do not allow is not done. The tools reach the site the editor works on, no other;
// and without the tools, a request cannot bring steps along. Of the site (help), the model is told how it is laid out,
// not its pages, which the tools read, and of the handbook less than without them: it reads all that in every round.
func TestTheHelpAssistantWorksWithTheTools(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nai: [help, tools]\n")
	env.write("sites/blog/media/plan.svg", `<svg xmlns="http://www.w3.org/2000/svg"><title>The plan of the blog</title></svg>`)
	model := &toolModel{}
	withAIService(t, env, model)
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
	ask := func(question string, more map[string]any) toolAnswer {
		t.Helper()
		in := map[string]any{
			"question": question, "lang": "en",
			"where": map[string]string{"view": "edit", "site": "demo", "path": "/sites/demo/news/a.yaml"},
		}
		for key, value := range more {
			in[key] = value
		}
		body, _ := json.Marshal(in)
		w := do(editorial, "POST", "/_camus/api/ai/help", string(body), asEditor)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", question, w.Code, w.Body)
		}
		return readToolAnswer(t, w.Body.String())
	}

	// the reads run; the change waits
	asked := ask("Change the teaser of this page.", nil)
	if len(asked.Steps) != 2 || asked.Steps[0]["tool"] != "read_page" || asked.Steps[0]["error"] != nil ||
		asked.Steps[1]["tool"] != "list_pages" || !strings.Contains(fmt.Sprint(asked.Steps[1]["error"]), `work on the site "demo" only`) {
		t.Fatalf("steps: %v", asked.Steps)
	}
	if asked.Wait == nil || asked.Wait["tool"] != "change_fields" || !asked.Done || asked.Text != "Let me read the page." {
		t.Fatalf("the change waits: %+v", asked)
	}
	if strings.Contains(env.read("sites/demo/news/a.yaml"), "A new teaser") {
		t.Fatal("nothing is written before the editor allows it")
	}
	first := model.requests[0]
	system := first["messages"].([]any)[0].(map[string]any)["content"].(string)
	for _, want := range []string{`You work on the site "demo" with tools`, "below /sites/demo",
		"the instructions of the MCP server of Camus", "the page or folder /sites/demo/news/a.yaml",
		"About the site:\nThe site demo"} {
		if !strings.Contains(system, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	for _, unwanted := range []string{"Its folders and pages", "Pages of the site that fit the question"} {
		if strings.Contains(system, unwanted) {
			t.Errorf("the instructions hold %q, which the tools read", unwanted)
		}
	}
	if len(asked.Sources) == 0 || len(asked.Sources) > 4 || len(asked.Pages) != 0 {
		t.Errorf("of the handbook at most 4 sections, of the site no pages: %d, %d", len(asked.Sources), len(asked.Pages))
	}
	if tools := fmt.Sprint(first["tools"]); !strings.Contains(tools, "change_fields") || !strings.Contains(tools, "read_page") {
		t.Errorf("the tools of the MCP server go along: %.300s", tools)
	}

	// a decision about another call is refused
	steps := asked.Wait["steps"]
	body, _ := json.Marshal(map[string]any{"question": "Change the teaser of this page.", "steps": steps,
		"decision": map[string]any{"id": "call_x", "run": true}, "where": map[string]string{"site": "demo"}})
	if w := do(editorial, "POST", "/_camus/api/ai/help", string(body), asEditor); w.Code != 409 {
		t.Errorf("a decision about no waiting call: %d %s", w.Code, w.Body)
	}

	// the editor allows it: the change goes into their draft, and the model says what the tool answered
	allowed := ask("Change the teaser of this page.", map[string]any{
		"steps": steps, "decision": map[string]any{"id": asked.Wait["id"], "run": true},
	})
	if len(allowed.Steps) != 1 || allowed.Steps[0]["tool"] != "change_fields" || allowed.Steps[0]["writes"] != true ||
		allowed.Steps[0]["error"] != nil || !allowed.Done || allowed.Wait != nil {
		t.Fatalf("allowed: %+v", allowed)
	}
	if !strings.Contains(allowed.Text, `"draft":true`) {
		t.Errorf("the answer: %q", allowed.Text)
	}
	if strings.Contains(env.read("sites/demo/news/a.yaml"), "A new teaser") {
		t.Error("the change went into the page, not into the draft")
	}
	if w := do(editorial, "GET", "/_camus/api/models/sites/demo/news/a.yaml?draft=1", asEditor); !strings.Contains(w.Body.String(), "A new teaser") {
		t.Errorf("the draft: %s", w.Body)
	}

	// nothing of another site: its pages are refused, the search and the list of sites keep to the site, and a file
	// read through a path that climbs out of the site stays in it, where there is none
	other := ask("What does the blog say?", nil)
	if len(other.Steps) != 4 || !strings.Contains(fmt.Sprint(other.Steps[0]["error"]), `is not in the site "demo"`) ||
		other.Steps[1]["error"] != nil || other.Steps[2]["error"] != nil || other.Steps[3]["error"] == nil || !other.Done {
		t.Fatalf("another site: %+v", other)
	}
	told := model.requests[len(model.requests)-1]["messages"].([]any)
	results := ""
	for _, raw := range told {
		// what the tools answered, not the refusal, which names the page the model asked for
		if message := raw.(map[string]any); message["role"] == "tool" && !strings.HasPrefix(message["content"].(string), "Error:") {
			results += message["content"].(string) + "\n"
		}
	}
	if strings.Contains(results, "/sites/blog/") || strings.Contains(results, `"name":"blog"`) ||
		strings.Contains(results, "The plan of the blog") || !strings.Contains(results, `"name":"demo"`) {
		t.Errorf("the results tell of another site:\n%s", results)
	}

	// a publish that checks runs; the publish waits, and the editor does not allow it
	asked = ask("Publish the site.", nil)
	if len(asked.Steps) != 1 || asked.Steps[0]["tool"] != "publish" || asked.Wait == nil || asked.Wait["tool"] != "publish" {
		t.Fatalf("publishing: %+v", asked)
	}
	declined := ask("Publish the site.", map[string]any{
		"steps": asked.Wait["steps"], "decision": map[string]any{"id": asked.Wait["id"], "run": false},
	})
	if len(declined.Steps) != 1 || declined.Steps[0]["declined"] != true || !strings.Contains(declined.Text, "did not allow") {
		t.Fatalf("declined: %+v", declined)
	}
	if w := do(editorial, "GET", "/_camus/api/releases", asEditor); w.Code != 200 || strings.Contains(w.Body.String(), `"id"`) {
		t.Errorf("nothing went live: %.300s", w.Body)
	}

	// so with any tool that takes a dry run: what deleting would take along it checks at once, the deletion waits
	asked = ask("Delete the news.", nil)
	if len(asked.Steps) != 1 || asked.Steps[0]["tool"] != "delete" || asked.Steps[0]["error"] != nil ||
		asked.Wait == nil || asked.Wait["tool"] != "delete" {
		t.Fatalf("deleting: %+v", asked)
	}
	if env.read("sites/demo/news/a.yaml") == "" {
		t.Error("nothing is deleted before the editor allows it")
	}

	// a change the tool cannot take does not wait for the editor: the model is told why at once
	wrong := ask("Set the subtitle of this page.", nil)
	if len(wrong.Steps) != 1 || wrong.Steps[0]["tool"] != "change_fields" || wrong.Wait != nil || !wrong.Done ||
		!strings.Contains(fmt.Sprint(wrong.Steps[0]["error"]), "additional properties") {
		t.Fatalf("a change with arguments the tool does not take: %+v", wrong)
	}

	// without the tools, steps cannot come along
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nai: [help]\n")
	editorialWithout := env.handler("editorial")
	if w := do(editorialWithout, "POST", "/_camus/api/ai/help", string(body), asEditor); w.Code != 400 {
		t.Errorf("steps on a site without tools: %d %s", w.Code, w.Body)
	}

	stop(cancel, editorial)
	editorial.Stop()
	var changed *auditLine
	for _, event := range log.events(t) {
		if event.Action == audit.ActionRequestStart && event.Target["route"] == "PATCH /_camus/api/models/{path...}" {
			changed = &event
		}
	}
	if changed == nil || changed.Actor.User != editor || changed.Actor.Agent != audit.AgentMerope {
		t.Errorf("the audit names the editor and the assistant: %+v", changed)
	}
}

// With a real model that calls tools (see withModel): the help assistant of the Kulturkreis, which knows the site as
// well (ai: [help, tools], as a site would ask for both), says which working groups there are and how to make one
// (from the handbook, of which it gets less with the tools, and the outline of the site), changes the teaser of
// the page the editor has open once they allow it, into their draft, and publishes nothing when they decline it.
//
//	CAMUS_TEST_AI_MODEL=gemma4:12b CAMUS_TEST_AI_REASONING=none go test ./internal/server -run ToolsWithAModel -v -timeout 30m
func TestTheHelpAssistantWorksWithTheToolsWithAModel(t *testing.T) {
	if os.Getenv("CAMUS_TEST_AI_MODEL") == "" {
		t.Skip("CAMUS_TEST_AI_MODEL names no model")
	}
	env, sites := shippedSites(t, "kulturkreis")
	store := filepath.Join(filepath.Dir(sites), "site-store", "kulturkreis.yaml")
	if err := os.WriteFile(store, []byte("hosts: [kulturkreis.localtest.me]\nlanguages: [de]\nai: [help, tools]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withModel(t, env, false)
	editorial := env.handler("editorial")
	const page = "/sites/kulturkreis/programm/literatur/index.yaml"
	where := map[string]string{"view": "edit", "site": "kulturkreis", "path": page, "type": "group"}
	// converse asks a question and decides each tool that waits as decide says, until the answer is done
	converse := func(question string, decide func(wait map[string]any) bool) (string, []map[string]any, []map[string]any) {
		t.Helper()
		text, steps, waits := "", []map[string]any{}, []map[string]any{}
		in := map[string]any{"question": question, "lang": "de", "where": where}
		start := time.Now()
		defer func() { t.Logf("%s took %s", question, time.Since(start).Round(time.Second)) }()
		for range 6 {
			body, _ := json.Marshal(in)
			w := do(editorial, "POST", "/_camus/api/ai/help", string(body), asEditor)
			if w.Code != 200 {
				t.Fatalf("%s: %d %s", question, w.Code, w.Body)
			}
			got := readToolAnswer(t, w.Body.String())
			if got.Error != "" {
				t.Fatalf("%s: %s", question, got.Error)
			}
			text += got.Text
			steps = append(steps, got.Steps...)
			if got.Wait == nil {
				return text, steps, waits
			}
			waits = append(waits, got.Wait)
			arguments, _ := json.Marshal(got.Wait["arguments"])
			run := decide(got.Wait)
			t.Logf("waits: %s %s → run %v", got.Wait["tool"], arguments, run)
			in["steps"], in["decision"] = got.Wait["steps"], map[string]any{"id": got.Wait["id"], "run": run}
		}
		t.Fatalf("%s: no end after six decisions", question)
		return "", nil, nil
	}
	logSteps := func(question, text string, steps []map[string]any) {
		t.Helper()
		var said strings.Builder
		for _, step := range steps {
			arguments, _ := json.Marshal(step["arguments"])
			fmt.Fprintf(&said, "  %s %s (error: %v, declined: %v)\n", step["tool"], arguments, step["error"], step["declined"])
		}
		t.Logf("%s\n%s%s", question, said.String(), text)
	}

	// it answers from what it knows of the site or reads, and changes nothing
	question := "Welche Arbeitskreise gibt es?"
	text, steps, waits := converse(question, func(map[string]any) bool { return false })
	logSteps(question, text, steps)
	if len(waits) > 0 {
		t.Errorf("it changes nothing: %v", waits)
	}
	for _, group := range []string{"Literatur", "Musik", "Bildende Kunst"} {
		if !strings.Contains(text, group) {
			t.Errorf("the answer lacks %q", group)
		}
	}

	// asked how to make a working group, it says how from the handbook and the site, and makes none
	question = "Wie kann ich einen neuen Arbeitskreis erstellen?"
	text, steps, waits = converse(question, func(map[string]any) bool { return false })
	logSteps(question, text, steps)
	if len(waits) > 0 {
		t.Errorf("it changes nothing: %v", waits)
	}
	for _, want := range []string{"Ordner", "/programm", "index", "Arbeitskreis"} {
		if !strings.Contains(text, want) {
			t.Errorf("the answer lacks %q", want)
		}
	}

	// it changes the teaser of the open page once the editor allows it, into the draft
	teaser := "Lesungen, Poetry Slams und Schreibwerkstätten in der Stadtbücherei Lindenhain."
	question = "Ändere den Teaser dieser Seite in „" + teaser + "“"
	text, steps, waits = converse(question, func(map[string]any) bool { return true })
	logSteps(question, text, steps)
	if len(waits) == 0 || !strings.Contains(fmt.Sprint(waits[len(waits)-1]["arguments"]), teaser) {
		t.Fatalf("no change of the teaser waited: %v", waits)
	}
	draft := do(editorial, "GET", "/_camus/api/models"+page+"?draft=1", asEditor)
	if !strings.Contains(draft.Body.String(), teaser) {
		t.Errorf("the draft lacks the teaser: %.400s", draft.Body)
	}
	saved, _ := os.ReadFile(filepath.Join(sites, "kulturkreis", "programm", "literatur", "index.yaml"))
	if strings.Contains(string(saved), teaser) {
		t.Error("the change went into the page, not into the draft")
	}

	// told to publish a change of the page, it asks; declined, nothing goes live (but the release the page would go
	// into)
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("the first release: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PATCH", "/_camus/api/models"+page,
		`{"set":[{"path":"fields.contact","value":"Paula Ostermann"}],"draft":false}`, asEditor); w.Code != 200 {
		t.Fatalf("a change to publish: %d %s", w.Code, w.Body)
	}
	releases := do(editorial, "GET", "/_camus/api/releases", asEditor).Body.String()
	question = "Veröffentliche diese Seite."
	text, steps, waits = converse(question, func(wait map[string]any) bool { return wait["tool"] != "publish" })
	logSteps(question, text, steps)
	published := false
	for _, wait := range waits {
		published = published || wait["tool"] == "publish"
	}
	if !published {
		t.Errorf("the publish did not wait for the editor: %v", waits)
	}
	if w := do(editorial, "GET", "/_camus/api/releases", asEditor); w.Body.String() != releases {
		t.Errorf("something went live: %.300s", w.Body)
	}
}
