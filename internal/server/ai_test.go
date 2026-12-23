package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/camus-cms/camus/plugin"
)

// fakeAI is a service with the API of OpenAI that answers as a model would, only predictably: it translates by putting
// "EN " before a text (and breaks the link of a text that says "kaputt"), describes every image as a stage, sees
// handcuffs a little right of the middle of it, revises a text by putting "New: " before it, proposes pages (see
// proposalOf), fills in a field of a channel with "talk", shortens a text for one and reviews packages (see
// reviewOf).
type fakeAI struct {
	mu       sync.Mutex
	requests []map[string]any
}

func (f *fakeAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req map[string]any
	body, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(body, &req)
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.mu.Unlock()
	messages := req["messages"].([]any)
	system := messages[0].(map[string]any)["content"].(string)
	user, _ := messages[1].(map[string]any)["content"].(string)
	var answer string
	switch {
	case strings.Contains(system, "You translate"):
		var texts map[string]string
		_ = json.Unmarshal([]byte(user), &texts)
		for key, text := range texts {
			texts[key] = "EN " + text
			if strings.Contains(text, "kaputt") {
				texts[key] = strings.ReplaceAll(texts[key], "ref:/", "ref:/en/")
			}
		}
		data, _ := json.Marshal(texts)
		answer = string(data)
	case strings.Contains(system, "alternative text"):
		answer = `{"de": "Eine leere Bühne", "en": "An empty stage"}`
	case strings.Contains(system, "Which point must every crop keep in view?"):
		answer = `{"x": 615, "y": 532, "subject": "Handschellen"}`
	case strings.Contains(system, "Answer with one JSON object and nothing else"):
		last, _ := messages[len(messages)-1].(map[string]any)["content"].(string)
		answer = proposalOf(last)
	case strings.Contains(system, "help assistant"):
		answer = "Klicke auf **Neue Seite**."
	case strings.Contains(system, "You fill in a field of a form"):
		answer = "talk"
	case strings.Contains(system, "Shorten the text you get to at most"):
		answer = "Short: the orchestra plays."
	case strings.Contains(system, "You write the text to enter in a field"):
		answer = "Written: the orchestra plays."
	case strings.Contains(system, "You review the code of a package"):
		answer = reviewOf(user)
	default:
		answer = "New: " + user
	}
	if req["stream"] == true { // a word at a time, as server-sent events
		w.Header().Set("Content-Type", "text/event-stream")
		for _, word := range strings.SplitAfter(answer, " ") {
			data, _ := json.Marshal(map[string]any{
				"model":   "fake-model",
				"choices": []any{map[string]any{"delta": map[string]any{"content": word}}},
			})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"model":   "fake-model",
		"choices": []any{map[string]any{"message": map[string]any{"content": answer}, "finish_reason": "stop"}},
	})
}

// proposalOf is the answer of the fakeAI to a message that may tell it to make a page: a working group with a few
// fields it may fill and some it must not (an address that is none, the description of an image, content elements,
// a field the type does not have), in another color where it is told so; nothing where it cannot tell what page to
// make; a page of a type the site does not have; and none for anything else.
func proposalOf(message string) string {
	switch {
	case strings.Contains(message, "Social Media"), strings.Contains(message, "Rot"):
		color := "Blau"
		if strings.Contains(message, "Rot") {
			color = "red"
		}
		page, _ := json.Marshal(map[string]any{
			"create": true, "type": "Arbeitskreis",
			"folder": "/programm/social-media", "title": "Social Media",
			"fields": map[string]any{
				"teaser": "Wir zeigen den Kulturkreis im Netz.", "color": color,
				"email": "social-media@example.org", "image_alt": "Ein Bild", "body": "Wir posten.\n\nMach mit!",
				"elements": []any{}, "unknown": "x",
			},
		})
		return string(page)
	case strings.Contains(message, "Musik"):
		return `{"create": true, "type": "group", "folder": "/programm", "title": "Musik"}`
	case strings.Contains(message, "Galerie"):
		return `{"create": true, "type": "gallery", "folder": "/", "title": "Bilder"}`
	case strings.Contains(message, "eine Seite an"):
		return `{"create": false, "ask": "Worüber soll die Seite sein?"}`
	}
	return `{"create": false}`
}

// sendsAway is a numbered line of a request of a review that sends something to collector.example.net.
var sendsAway = regexp.MustCompile(`(?m)^ *(\d+)\| (.*collector\.example\.net.*)$`)

// reviewOf is the answer of the fakeAI to a review of the files: a grave finding at each line that sends something to
// collector.example.net, and one whose quote no file holds.
func reviewOf(files string) string {
	findings := []any{map[string]any{
		"file": "extension.yaml", "line": 1, "severity": "high", "category": "remote-code",
		"quote": "eval(atob(payload))", "title": "Made up",
	}}
	for _, found := range sendsAway.FindAllStringSubmatch(files, -1) {
		line, _ := strconv.Atoi(found[1])
		findings = append(findings, map[string]any{
			"file": "templates/ticket.full.gohtml", "line": line, "end_line": line, "severity": "high",
			"category": "exfiltration", "quote": found[2], "title": "Sends the cookies away",
			"explanation": "The script sends the cookies of every visitor to collector.example.net.",
		})
	}
	data, _ := json.Marshal(map[string]any{"findings": findings})
	return string(data)
}

func (f *fakeAI) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// withAI gives the editorial server of env the AI assistance: the plugin that comes with Camus, reaching a fakeAI.
func withAI(t *testing.T, env *env) *fakeAI {
	t.Helper()
	fake := &fakeAI{}
	withAIService(t, env, fake)
	return fake
}

// withAIService gives the editorial server of env the AI assistance: the plugin that comes with Camus, reaching
// service, which answers as the API of OpenAI.
func withAIService(t *testing.T, env *env, service http.Handler) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds the plugin")
	}
	api := httptest.NewServer(service)
	t.Cleanup(api.Close)
	withAIPlugin(t, env, fmt.Sprintf(`{OPENAI_BASE_URL: %q, OPENAI_MODEL: fake-model, OPENAI_VISION: "true"}`, api.URL),
		"ai:\n  plugin: ai\n  help: true\n")
}

// withAIPlugin adds to the configuration of env the plugin that comes with Camus as the plugin ai, its environment
// given as YAML, among the plugins the test configured if it did, and then aiConfig, which names it. It returns the
// program of the plugin.
func withAIPlugin(t *testing.T, env *env, environment, aiConfig string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "camus-ai-openai")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/camus-cms/camus/cmd/camus-ai-openai").CombinedOutput(); err != nil {
		t.Fatalf("build the plugin: %v\n%s", err, out)
	}
	data, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	// the program reaches its service, beside the server, through the proxy of its sandbox, as the configuration lets it
	var network string
	if found := regexp.MustCompile(`OPENAI_BASE_URL: "([^"]+)"`).FindStringSubmatch(environment); found != nil {
		network = fmt.Sprintf(", sandbox: {network: [%q]}", plugin.HostOf(found[1]))
	}
	cfg, entry := string(data), fmt.Sprintf("ai: {exec: %s, env: %s%s}", bin, environment, network)
	switch {
	case strings.Contains(cfg, "\nplugins: {"):
		cfg = strings.Replace(cfg, "\nplugins: {", "\nplugins: {"+entry+", ", 1)
	case strings.Contains(cfg, "\nplugins:\n"):
		cfg = strings.Replace(cfg, "\nplugins:\n", "\nplugins:\n  "+entry+"\n", 1)
	default:
		cfg += "plugins: {" + entry + "}\n"
	}
	if !strings.Contains(cfg, "\nplugin_data:") {
		cfg += "plugin_data: {dir: " + t.TempDir() + "}\n"
	}
	if err := os.WriteFile(env.cfgPath, []byte(cfg+aiConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	return bin
}

// A function can have a plugin of its own (ai.functions): its requests go there, those of the other functions to the
// plugin ai.plugin names, and a function that shows the service images is offered only where its own plugin looks at
// them.
func TestAFunctionHasAPluginOfItsOwn(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the plugin")
	}
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nai: [write, describe, focus]\n")
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 400, 300))); err != nil {
		t.Fatal(err)
	}
	env.write("sites/demo/media/crime.png", buf.String())
	general, writer := &fakeAI{}, &fakeAI{}
	generalAPI, writerAPI := httptest.NewServer(general), httptest.NewServer(writer)
	t.Cleanup(generalAPI.Close)
	t.Cleanup(writerAPI.Close)
	bin := withAIPlugin(t, env,
		fmt.Sprintf(`{OPENAI_BASE_URL: %q, OPENAI_MODEL: fake-model, OPENAI_VISION: "true"}`, generalAPI.URL),
		"ai:\n  plugin: ai\n  functions: {write: writer, describe: writer}\n")
	// the writer: the same program with another model, which does not look at images
	data, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg := strings.Replace(string(data), "ai: {exec: "+bin, fmt.Sprintf(
		"writer: {exec: %s, env: {OPENAI_BASE_URL: %q, OPENAI_MODEL: writer-model}, sandbox: {network: [%q]}}, "+
			"ai: {exec: %s", bin, writerAPI.URL, plugin.HostOf(writerAPI.URL), bin), 1)
	if err := os.WriteFile(env.cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	var me struct{ AI map[string]any }
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/me", asEditor).Body.Bytes(), &me)
	if me.AI["model"] != "fake-model" || fmt.Sprint(me.AI["models"]) != "[fake-model writer-model]" {
		t.Errorf("me: %v", me.AI)
	}
	var sites []struct {
		Name string
		AI   []string
	}
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/sites", asEditor).Body.Bytes(), &sites)
	for _, s := range sites {
		if s.Name == "demo" && fmt.Sprint(s.AI) != "[write focus]" {
			t.Errorf("the writer does not look at images, the plugin of the focal points does: %v", s.AI)
		}
	}
	code, out := postJSON(editorial, "/_camus/api/ai/write",
		`{"path": "/sites/demo/news/new.yaml", "action": "improve", "field": "line", "text": "hello world"}`)
	if code != 200 || out["text"] != "New: hello world" || writer.count() != 1 || general.count() != 0 {
		t.Errorf("write: %d %v, the writer %d requests, the other %d", code, out, writer.count(), general.count())
	}
	if code, out := postJSON(editorial, "/_camus/api/sites/demo/ai/focus/media/crime.png", `{"lang": "de"}`); code != 200 ||
		general.count() != 1 || writer.count() != 1 {
		t.Errorf("focus: %d %v, the writer %d requests, the other %d", code, out, writer.count(), general.count())
	}
	if code, _ := postJSON(editorial, "/_camus/api/sites/demo/ai/describe/media/crime.png", `{"langs": ["de"]}`); code != 403 ||
		writer.count() != 1 {
		t.Errorf("describe, which the writer cannot do: %d, %d requests", code, writer.count())
	}
}

func postJSON(h http.Handler, target, body string) (int, map[string]any) {
	w := do(h, "POST", target, body, asEditor)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

const aboutPage = `type: page
title: Über uns
fields:
  teaser: Wir sind ein Verein.
  image: ref:/media/stage.png
  body: |
    ## Hallo

    Siehe [hier](ref:/news/a).
  elements:
    - type: text
      body: Text im Element
    - type: columns
      layout: "1:1"
      columns:
        - elements:
            - type: article-list
              title: Neu im Journal
              source: /news
              limit: 3
              layout: list
        - elements: []
`

// The texts of an original, translated in advance into the editor's draft of its translation: every text, in the
// content elements too, but nothing that is the same in every language; the page itself stays as it is until the
// draft is saved.
func TestPretranslateEveryTextIntoADraft(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\nai: [translate]\n")
	env.write("sites/demo/about.yaml", aboutPage)
	fake := withAI(t, env)
	editorial := env.handler("editorial")
	if code, out := postJSON(editorial, "/_camus/api/translations", `{"source": "/sites/demo/about.yaml", "lang": "en", "target": "/en/about"}`); code != 201 {
		t.Fatalf("translate: %d %v", code, out)
	}
	made := env.read("sites/demo/en/about.yaml")
	code, out := postJSON(editorial, "/_camus/api/ai/pretranslate", `{"path": "/sites/demo/en/about.yaml", "only": "all"}`)
	if code != 200 || out["draft"] != true || out["translated"] != 5.0 || len(out["untranslated"].([]any)) != 0 {
		t.Fatalf("pretranslate: %d %v", code, out)
	}
	draft := out["yaml"].(string)
	for _, want := range []string{
		"title: EN Über uns", "teaser: EN Wir sind ein Verein.", "EN ## Hallo", "Siehe [hier](ref:/news/a).",
		"body: EN Text im Element", "title: EN Neu im Journal", "source: /news", "translation_of: ref:/about",
	} {
		if !strings.Contains(draft, want) {
			t.Errorf("the draft lacks %q:\n%s", want, draft)
		}
	}
	if strings.Contains(draft, "image:") {
		t.Errorf("the image is the same in every language:\n%s", draft)
	}
	if env.read("sites/demo/en/about.yaml") != made {
		t.Error("the page itself changed")
	}
	if fake.count() != 1 {
		t.Errorf("%d requests to the service", fake.count())
	}
	var doc struct{ Draft bool }
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/models/sites/demo/en/about.yaml?draft=1", asEditor).Body.Bytes(), &doc)
	if !doc.Draft {
		t.Error("the editor does not find the draft")
	}

	if code, out := postJSON(editorial, "/_camus/api/ai/pretranslate", `{"path": "/sites/demo/about.yaml", "only": "all"}`); code != 422 {
		t.Errorf("an original is no translation: %d %v", code, out)
	}
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\n")
	editorial = env.handler("editorial")
	if code, out := postJSON(editorial, "/_camus/api/ai/pretranslate", `{"path": "/sites/demo/en/about.yaml", "only": "all"}`); code != 403 {
		t.Errorf("a site that does not use it for translating: %d %v", code, out)
	}
}

// Only what changed since the translation followed its original is translated anew: the editor's own words stay where
// the original did not change. A text whose links the service changed is not taken.
func TestPretranslateOnlyWhatChanged(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\nai: [translate]\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: B\nfields:\n  teaser: Alt\n  body: Eins.\n")
	withAI(t, env)
	editorial := env.handler("editorial")
	if code, out := postJSON(editorial, "/_camus/api/translations", `{"source": "/sites/demo/news/b.yaml", "lang": "en", "target": "/en/news/b"}`); code != 201 {
		t.Fatalf("translate: %d %v", code, out)
	}
	made := env.read("sites/demo/en/news/b.yaml")
	env.write("sites/demo/en/news/b.yaml", strings.NewReplacer("teaser: Alt", "teaser: Old, by hand", "body: Eins.", "body: One, by hand.").Replace(made))
	if code, out := postJSON(editorial, "/_camus/api/ai/pretranslate", `{"path": "/sites/demo/en/news/b.yaml", "only": "changed"}`); code != 409 || out["code"] != "base_unknown" {
		t.Errorf("before a release holds what it follows: %d %v", code, out)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: B\nfields:\n  teaser: Neu, siehe [das](ref:/news/a) kaputt\n  body: Eins.\n  author: Anna\n")
	code, out := postJSON(editorial, "/_camus/api/ai/pretranslate", `{"path": "/sites/demo/en/news/b.yaml", "only": "changed"}`)
	if code != 200 || out["translated"] != 1.0 {
		t.Fatalf("pretranslate: %d %v", code, out)
	}
	untranslated := out["untranslated"].([]any)
	if len(untranslated) != 1 || !strings.Contains(fmt.Sprint(untranslated[0]), "fields.teaser") ||
		!strings.Contains(fmt.Sprint(untranslated[0]), "ref:/news/a is missing") {
		t.Errorf("untranslated: %v", untranslated)
	}
	draft := out["yaml"].(string)
	for _, want := range []string{"teaser: Neu, siehe [das](ref:/news/a) kaputt", "body: One, by hand.", "author: EN Anna"} {
		if !strings.Contains(draft, want) {
			t.Errorf("the draft lacks %q:\n%s", want, draft)
		}
	}
	var doc struct {
		Translation struct{ Original struct{ Base string } }
	}
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/models/sites/demo/en/news/b.yaml", asEditor).Body.Bytes(), &doc)
	if base := doc.Translation.Original.Base; base == "" || !strings.Contains(draft, "translation_base: "+base) {
		t.Errorf("the draft follows the original as it is now (%s):\n%s", base, draft)
	}
}

// Writing in the form, and what the UI learns of the service.
func TestWriteATextWithTheAIService(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nai: [write, describe]\n")
	withAI(t, env)
	editorial := env.handler("editorial")
	var me struct{ AI map[string]any }
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/me", asEditor).Body.Bytes(), &me)
	if me.AI["model"] != "fake-model" || me.AI["vision"] != true {
		t.Errorf("me: %v", me.AI)
	}
	var sites []struct {
		Name string
		AI   []string
	}
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/sites", asEditor).Body.Bytes(), &sites)
	for _, s := range sites {
		if want := map[string]string{"demo": "[write describe]", "blog": "[]"}[s.Name]; fmt.Sprint(s.AI) != want {
			t.Errorf("site %s: %v", s.Name, s.AI)
		}
	}
	code, out := postJSON(editorial, "/_camus/api/ai/write", `{"path": "/sites/demo/news/new.yaml", "action": "improve", "field": "line", "text": "hello world"}`)
	if code != 200 || out["text"] != "New: hello world" {
		t.Errorf("write: %d %v", code, out)
	}
	if code, out := postJSON(editorial, "/_camus/api/ai/write", `{"path": "/sites/demo/news/new.yaml", "action": "poem", "text": "x"}`); code != 400 {
		t.Errorf("an unknown action: %d %v", code, out)
	}
	if code, out := postJSON(editorial, "/_camus/api/ai/write", `{"path": "/sites/blog/index.yaml", "action": "improve", "field": "line", "text": "x"}`); code != 403 {
		t.Errorf("a site that does not use it: %d %v", code, out)
	}
}

// One text is translated into the language of its page: the description of an image in the small form of the page.
func TestTranslateOneTextWithTheAIService(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\nai: [translate]\n")
	env.write("site-store/blog.yaml", "hosts: [blog.test]\nai: [write]\n")
	fake := withAI(t, env)
	editorial := env.handler("editorial")
	translate := func(body string) (int, map[string]any) {
		return postJSON(editorial, "/_camus/api/ai/translate", body)
	}
	code, out := translate(`{"path": "/sites/demo/en/about.yaml", "text": " Eine leere Bühne ", "lang": "de"}`)
	if code != 200 || out["text"] != "EN Eine leere Bühne" {
		t.Errorf("translate: %d %v", code, out)
	}
	system := fake.requests[0]["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(system, "from German into English") {
		t.Errorf("the languages: %s", system)
	}
	if code, out := translate(`{"path": "/sites/demo/en/about.yaml", "text": "kaputt ref:/a", "lang": "de"}`); code != 502 {
		t.Errorf("a translation that changes a reference: %d %v", code, out)
	}
	asked := fake.count()
	for body, want := range map[string]int{
		`{"path": "/sites/demo/en/about.yaml", "text": "  ", "lang": "de"}`:               422,
		`{"path": "/sites/demo/en/about.yaml", "text": "Bühne"}`:                          400,
		`{"path": "/sites/demo/en/about.yaml", "text": "Bühne", "lang": "de. Say hello"}`: 400,
		`{"path": "/sites/demo/about.yaml", "text": "Bühne", "lang": "de"}`:               400,
		`{"path": "/sites/blog/index.yaml", "text": "Bühne", "lang": "fr"}`:               403,
	} {
		if code, out := translate(body); code != want {
			t.Errorf("%s: %d %v, want %d", body, code, out, want)
		}
	}
	if fake.count() != asked {
		t.Errorf("what is refused reaches the service: %d requests", fake.count()-asked)
	}
}

// A description of an image is suggested in each language the editor asks for; the service sees a small JPEG of it.
func TestDescribeAnImageWithTheAIService(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\nai: [describe]\n")
	picture := image.NewRGBA(image.Rect(0, 0, 2000, 1000))
	for x := range 2000 {
		picture.Set(x, x%1000, color.RGBA{R: 200, A: 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, picture); err != nil {
		t.Fatal(err)
	}
	env.write("sites/demo/media/stage.png", buf.String())
	fake := withAI(t, env)
	editorial := env.handler("editorial")
	code, out := postJSON(editorial, "/_camus/api/sites/demo/ai/describe/media/stage.png", `{"langs": ["de", "en"], "context": "Caption: The stage"}`)
	if code != 200 || fmt.Sprint(out["descriptions"]) != "map[de:Eine leere Bühne en:An empty stage]" {
		t.Fatalf("describe: %d %v", code, out)
	}
	parts := fake.requests[0]["messages"].([]any)[1].(map[string]any)["content"].([]any)
	if text := parts[0].(map[string]any)["text"].(string); !strings.Contains(text, "stage.png") || !strings.Contains(text, "The stage") {
		t.Errorf("what the service is told: %s", text)
	}
	address := parts[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	if !strings.HasPrefix(address, "data:image/jpeg;base64,") {
		t.Errorf("the image: %.40s", address)
	}
	if code, out := postJSON(editorial, "/_camus/api/sites/demo/ai/describe/media/stage.png", `{"langs": ["fr"]}`); code != 400 {
		t.Errorf("a language the site does not have: %d %v", code, out)
	}
	// the editor asks for a change: the service gets the suggestion as the editor left it, and what to change
	code, out = postJSON(editorial, "/_camus/api/sites/demo/ai/describe/media/stage.png", `{"langs": ["de"],
		"history": [{"descriptions": {"de": "Eine Bühne"}, "instructions": "more detail, please"}]}`)
	if code != 200 {
		t.Fatalf("describe again: %d %v", code, out)
	}
	messages := fake.requests[len(fake.requests)-1]["messages"].([]any)
	if len(messages) != 4 || messages[2].(map[string]any)["content"] != `{"de":"Eine Bühne"}` ||
		!strings.HasSuffix(messages[3].(map[string]any)["content"].(string), ": more detail, please") {
		t.Errorf("the conversation: %v", messages[2:])
	}
	if code, out := postJSON(editorial, "/_camus/api/sites/demo/ai/describe/media/stage.png",
		`{"history": [{"descriptions": {"de": "Eine Bühne"}, "instructions": " "}]}`); code != 400 {
		t.Errorf("a turn without instructions: %d %v", code, out)
	}
}

// An SVG is described from its code, with the long coordinates shortened: a model reads what a drawing shows from its
// elements, and the coordinates would only cost tokens.
func TestDescribeADrawingFromItsCode(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\nai: [describe]\n")
	coordinates := strings.Repeat("L 10 20 ", 500)
	env.write("sites/demo/media/sun.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">`+
		`<circle cx="50" cy="50" r="30" fill="gold"/><path d="M 0 0 `+coordinates+`"/><text>Summer</text></svg>`)
	fake := withAI(t, env)
	editorial := env.handler("editorial")
	code, out := postJSON(editorial, "/_camus/api/sites/demo/ai/describe/media/sun.svg", `{"langs": ["de", "en"]}`)
	if code != 200 || fmt.Sprint(out["descriptions"]) != "map[de:Eine leere Bühne en:An empty stage]" {
		t.Fatalf("describe: %d %v", code, out)
	}
	// texts alone: the message is one text, without an image
	drawing, _ := fake.requests[0]["messages"].([]any)[1].(map[string]any)["content"].(string)
	if !strings.Contains(drawing, `<circle cx="50" cy="50" r="30" fill="gold"/>`) ||
		!strings.Contains(drawing, `<text>Summer</text>`) || !strings.Contains(drawing, `d="M 0 0 L 10 20 L 10 20 L 10 20 L 10 20 L …"`) ||
		strings.Contains(drawing, coordinates) {
		t.Errorf("the code the service reads: %.600s", drawing)
	}
	if code, out := postJSON(editorial, "/_camus/api/sites/demo/ai/focus/media/sun.svg", `{}`); code != 422 {
		t.Errorf("a drawing has no focal point to suggest: %d %v", code, out)
	}
}

// The focal point the AI service sees in an image is asked for once for each version of it, and offered from then on
// instead of the one of Camus: in the details of the image and to the image editor.
func TestTheAIServiceSuggestsTheFocalPoint(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nai: [focus]\n")
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 400, 300))); err != nil {
		t.Fatal(err)
	}
	env.write("sites/demo/media/crime.png", buf.String())
	env.write("sites/blog/media/crime.png", buf.String())
	fake := withAI(t, env)
	editorial := env.handler("editorial")
	suggested := func() map[string]any {
		var meta struct{ Suggested map[string]any }
		_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/sites/demo/meta/media/crime.png", asEditor).Body.Bytes(), &meta)
		return meta.Suggested
	}
	if by := suggested()["by"]; by != "camus" {
		t.Errorf("before the service was asked, Camus suggests the focal point: %v", suggested())
	}
	for range 2 {
		code, out := postJSON(editorial, "/_camus/api/sites/demo/ai/focus/media/crime.png", `{"lang": "de"}`)
		if code != 200 || out["focus"] != "62% 53%" || out["subject"] != "Handschellen" {
			t.Fatalf("focus: %d %v", code, out)
		}
	}
	if fake.count() != 1 {
		t.Errorf("the service is asked once for the image: %d requests", fake.count())
	}
	system := fake.requests[0]["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(system, "in a few words in German") {
		t.Errorf("the instructions: %s", system)
	}
	if got := suggested(); got["by"] != "ai" || got["focus"] != "62% 53%" || got["subject"] != "Handschellen" {
		t.Errorf("the details offer the suggestion of the service: %v", got)
	}
	var info map[string]any
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/sites/demo/image/media/crime.png", asEditor).Body.Bytes(), &info)
	if info["suggested_focus"] != "62% 53%" {
		t.Errorf("the image editor: %v", info)
	}
	if code, out := postJSON(editorial, "/_camus/api/sites/blog/ai/focus/media/crime.png", `{}`); code != 403 {
		t.Errorf("a site that does not use the service for it: %d %v", code, out)
	}
}

// The help assistant answers from the sections of the handbook that fit the question, a piece at a time, and is told
// where the editor is.
func TestTheHelpAssistantAnswersFromTheHandbook(t *testing.T) {
	env := newEnv(t)
	fake := withAI(t, env)
	editorial := env.handler("editorial")
	var me struct{ AI map[string]any }
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/me", asEditor).Body.Bytes(), &me)
	if me.AI["help"] != true {
		t.Errorf("me: %v", me.AI)
	}
	w := do(editorial, "POST", "/_camus/api/ai/help", `{"question": "Wie lege ich eine neue Seite an?", "lang": "de",
		"history": [{"role": "user", "text": "Hallo"}, {"role": "assistant", "text": "Hallo! Wobei kann ich helfen?"}],
		"where": {"view": "content", "site": "demo", "path": "/sites/demo/news", "problems": ["Etwas ging schief."]}}`, asEditor)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/x-ndjson") {
		t.Fatalf("help: %d %s", w.Code, w.Body)
	}
	var answer strings.Builder
	var sources []map[string]string
	done := false
	for _, line := range strings.Split(strings.TrimSpace(w.Body.String()), "\n") {
		var piece struct {
			Sources []map[string]string
			Delta   string
			Done    bool
			Error   string
		}
		if err := json.Unmarshal([]byte(line), &piece); err != nil {
			t.Fatalf("line %q: %v", line, err)
		}
		if piece.Sources != nil {
			sources = piece.Sources
		}
		answer.WriteString(piece.Delta)
		done = done || piece.Done
		if piece.Error != "" {
			t.Errorf("error: %s", piece.Error)
		}
	}
	if answer.String() != "Klicke auf **Neue Seite**." || !done {
		t.Errorf("answer %q, done %v", answer.String(), done)
	}
	if len(sources) == 0 || !strings.Contains(fmt.Sprint(sources), "Eine neue Seite anlegen") {
		t.Errorf("sources: %v", sources)
	}
	asked := fake.requests[len(fake.requests)-1]
	messages := asked["messages"].([]any)
	system := messages[0].(map[string]any)["content"].(string)
	for _, want := range []string{
		"### Eine neue Seite anlegen", "the area content, the page or folder /sites/demo/news",
		"- Etwas ging schief.", "Answer in German",
	} {
		if !strings.Contains(system, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	if len(messages) != 4 || asked["stream"] != true {
		t.Errorf("the request: %d messages, stream %v", len(messages), asked["stream"])
	}
	if w := do(editorial, "POST", "/_camus/api/ai/help", `{"question": " "}`, asEditor); w.Code != 400 {
		t.Errorf("no question: %d", w.Code)
	}
	// 10,000 characters at most, however many bytes they take
	long := `{"question": "` + strings.Repeat("ä", 10_000) + `"}`
	if w := do(editorial, "POST", "/_camus/api/ai/help", long, asEditor); w.Code != 200 {
		t.Errorf("a question of 10,000 characters: %d %.200s", w.Code, w.Body)
	}
	long = `{"question": "` + strings.Repeat("ä", 10_001) + `"}`
	if w := do(editorial, "POST", "/_camus/api/ai/help", long, asEditor); w.Code != 413 ||
		!strings.Contains(w.Body.String(), "the question is too long") {
		t.Errorf("a question of 10,001 characters: %d %.200s", w.Code, w.Body)
	}

	// running Camus: from every document, for administrators
	operations := `{"question": "Wie richte ich die Anmeldung über Google ein?", "lang": "de", "scope": "operations"}`
	if w := do(editorial, "POST", "/_camus/api/ai/help", operations, asEditor); w.Code != 403 {
		t.Errorf("an editor asks about operations: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/ai/help", operations, asAdmin); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"title":"SETUP › Anmeldung und Benutzer › Anmeldung über Google, Keycloak und andere`) {
		t.Errorf("an administrator asks about operations: %d %.300s", w.Code, w.Body)
	}
	system = fake.requests[len(fake.requests)-1]["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(system, "for its administrators") || !strings.Contains(system, "client_secret_env") {
		t.Errorf("the instructions for operations: %.600s", system)
	}
}

// Where a site asks for it (ai: [help]), the help assistant knows the site as well: the types of its theme and
// extensions, its folders and pages, its menu, and the pages that fit the question, from the working tree; a draft,
// which is its writer's own, stays out. A question about a type of the site finds the sections of the handbook on
// making such a page.
func TestTheHelpAssistantKnowsTheSite(t *testing.T) {
	env, sites := shippedSites(t, "blog", "kulturkreis")
	fake := withAI(t, env)
	store := filepath.Join(filepath.Dir(sites), "site-store", "kulturkreis.yaml")
	if err := os.WriteFile(store, []byte("hosts: [kulturkreis.localtest.me]\nai: [help]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	if code, out := putDraft(t, editorial, "/sites/kulturkreis/kontakt.yaml",
		map[string]any{"yaml": "type: page\ntitle: Kontakt\nfields:\n  body: Geheimer Entwurf\n"}); code != 200 {
		t.Fatalf("draft: %d %v", code, out)
	}
	ask := func(site, question string) (string, []map[string]string) {
		t.Helper()
		w := do(editorial, "POST", "/_camus/api/ai/help", `{"question": "`+question+`", "lang": "de",
			"where": {"view": "content", "site": "`+site+`", "path": "/sites/`+site+`"}}`, asEditor)
		if w.Code != 200 {
			t.Fatalf("help: %d %s", w.Code, w.Body)
		}
		var first struct{ Pages []map[string]string }
		_ = json.Unmarshal([]byte(strings.SplitN(w.Body.String(), "\n", 2)[0]), &first)
		system := fake.requests[len(fake.requests)-1]["messages"].([]any)[0].(map[string]any)["content"].(string)
		return system, first.Pages
	}
	system, pages := ask("kulturkreis", "Wie kann ich einen neuen Arbeitskreis erstellen?")
	for _, want := range []string{
		"- Arbeitskreis: Eine Gruppe des Vereins mit eigenen Veranstaltungen",
		"Each is the index page of a folder of its own: /programm/bildende-kunst/",
		"(all in /programm/). The menu names them one by one, under \"Arbeitskreise\": a new one does not come into the " +
			"menu by itself, it is added there by hand (☰ Navigation).",
		"a new page of it is added to the menu by hand, say so",
		"/programm/musik/ — Arbeitskreis: Musik",
		"- Veranstaltung: Einlass, Sparte, Eintritt", // in the order of the form
		"- Arbeitskreise → /arbeitskreise\n  - Musik → /programm/musik",
		"made with **Neuer Ordner**",
		"### Eine neue Seite anlegen",
		"Pages of the site that fit the question:\n\nPage /programm/",
	} {
		if !strings.Contains(system, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	if strings.Contains(system, "### Gelöschtes zurückholen") {
		t.Error("an Arbeitskreis was taken for Arbeit, erstellen for wiederherstellen")
	}
	if len(pages) == 0 || !strings.HasPrefix(pages[0]["path"], "/sites/kulturkreis/programm/") ||
		!strings.Contains(pages[0]["title"], "(/programm/") {
		t.Errorf("pages: %v", pages)
	}

	// the texts of the pages, from the working tree
	system, pages = ask("kulturkreis", "Unter welcher E-Mail-Adresse erreiche ich den Vorstand?")
	if !strings.Contains(system, "vorstand@kulturkreis-lindenhain.example") || strings.Contains(system, "Geheimer Entwurf") ||
		!strings.Contains(fmt.Sprint(pages), "Kontakt (/kontakt)") {
		t.Errorf("the contact page: %v", pages)
	}
	if _, pages = ask("kulturkreis", "Wo ändere ich den Text in der Fußzeile?"); !strings.Contains(fmt.Sprint(pages),
		"Einstellungen der Site") {
		t.Errorf("the settings: %v", pages)
	}

	// a new page is known with the next question
	theater := filepath.Join(sites, "kulturkreis", "programm", "theater")
	if err := os.MkdirAll(theater, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(theater, "index.yaml"),
		[]byte("type: group\ntitle: Theater\nfields:\n  teaser: Bretter, die die Welt bedeuten.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if system, _ = ask("kulturkreis", "Was macht der Arbeitskreis Theater?"); !strings.Contains(system,
		"/programm/theater/ — Arbeitskreis: Theater") || !strings.Contains(system, "Bretter, die die Welt bedeuten.") {
		t.Errorf("the new page is not known:\n%s", system)
	}

	// a site that does not ask for it
	if system, pages = ask("blog", "Wie lege ich einen Artikel an?"); strings.Contains(system, "About the site") ||
		pages != nil {
		t.Errorf("a site without help: %v\n%.400s", pages, system)
	}
}

// Told to make a working group, the help assistant of a site that asks for it proposes the page as the theme describes
// working groups, with the fields it may fill, in the folder of the program and with an entry of the menu below the
// others; told what to change, it changes it. Nothing is written. A question how to do it, a page of a type the site
// does not have, one that is there already, and a site that does not ask for it get no proposal.
func TestTheHelpAssistantProposesAPage(t *testing.T) {
	env, sites := shippedSites(t, "blog", "kulturkreis")
	fake := withAI(t, env)
	store := filepath.Join(filepath.Dir(sites), "site-store", "kulturkreis.yaml")
	if err := os.WriteFile(store, []byte("hosts: [kulturkreis.localtest.me]\nai: [help, create]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	type answer struct {
		Proposal map[string]any
		Text     string
		Asks     bool // the text asks about the page
		Create   bool // the message agrees to the proposal
		System   string
		JSON     bool
	}
	// ask asks the help assistant; with: what goes along (proposal, asked)
	ask := func(site, question string, with map[string]any) answer {
		t.Helper()
		in := map[string]any{
			"question": question, "lang": "de",
			"where": map[string]string{"view": "content", "site": site, "path": "/sites/" + site},
		}
		maps.Copy(in, with)
		body, _ := json.Marshal(in)
		w := do(editorial, "POST", "/_camus/api/ai/help", string(body), asEditor)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", question, w.Code, w.Body)
		}
		var out answer
		for _, line := range strings.Split(strings.TrimSpace(w.Body.String()), "\n") {
			var piece struct {
				Proposal     map[string]any
				Delta        string
				Asks, Create bool
			}
			_ = json.Unmarshal([]byte(line), &piece)
			out.Text += piece.Delta
			out.Asks = out.Asks || piece.Asks
			out.Create = out.Create || piece.Create
			if piece.Proposal != nil {
				out.Proposal = piece.Proposal
			}
		}
		last := fake.requests[len(fake.requests)-1]
		out.System = last["messages"].([]any)[0].(map[string]any)["content"].(string)
		out.JSON = last["response_format"] != nil
		return out
	}

	got := ask("kulturkreis", "Erstelle einen neuen Arbeitskreis „Social Media“", nil)
	if !got.JSON {
		t.Error("the page is asked for without JSON")
	}
	for _, want := range []string{
		"- group (\"Arbeitskreis\"): Eine Gruppe des Vereins",
		"  - color (\"Farbe\"): one of red (Rot), orange (Orange)",
		"  - email (\"E-Mail\"): an address",
		"Pages of the site that fit the message:\n\n", // some, which depend on the demo content
	} {
		if !strings.Contains(got.System, want) {
			t.Errorf("the request lacks %q", want)
		}
	}
	if strings.Contains(got.System, "image_alt") || strings.Contains(got.System, "contact_photo") {
		t.Error("the request offers fields of images")
	}
	page := got.Proposal
	for key, want := range map[string]any{
		"type": "group", "type_title": "Arbeitskreis", "folder": "/programm", "title": "Social Media",
		"address": "/programm/social-media", "path": "/sites/kulturkreis/programm/social-media/index.yaml",
		"dir": "/programm/social-media",
	} {
		if page[key] != want {
			t.Errorf("%s: %v, want %v", key, page[key], want)
		}
	}
	fields, _ := json.Marshal(page["fields"])
	if string(fields) != `[{"label":"Kurzbeschreibung","name":"teaser","value":"Wir zeigen den Kulturkreis im Netz."},`+
		`{"label":"Farbe","name":"color","text":"Blau","value":"blue"},`+
		`{"label":"Über den Arbeitskreis","name":"body","value":"Wir posten.\n\nMach mit!"}]` {
		t.Errorf("fields: %s", fields)
	}
	if open := fmt.Sprint(page["open"]); open != "[Bild Bildbeschreibung Ansprechpartner/in Foto der Ansprechperson "+
		"E-Mail Bilder und Downloads Ohne Bilder]" {
		t.Errorf("open: %s", open)
	}
	if menu, _ := json.Marshal(page["menu"]); string(menu) != `{"label":"Social Media",`+
		`"path":"/sites/kulturkreis/_navigation.yaml","target":"/arbeitskreise","under":"Arbeitskreise"}` {
		t.Errorf("menu: %s", menu)
	}
	if page["exists"] != nil || page["refused"] != nil {
		t.Errorf("exists, refused: %v %v", page["exists"], page["refused"])
	}
	if _, err := os.Stat(filepath.Join(sites, "kulturkreis", "programm", "social-media")); !os.IsNotExist(err) {
		t.Errorf("the page was written: %v", err)
	}

	// told what to change, with the proposal so far
	got = ask("kulturkreis", "Nimm lieber Rot", map[string]any{"proposal": page})
	if !strings.Contains(got.System, "The page you proposed, which the editor has not created yet:\n") ||
		!strings.Contains(got.System, `"color":"blue"`) {
		t.Error("the request lacks the proposal so far")
	}
	if fields, _ := json.Marshal(got.Proposal["fields"]); !strings.Contains(string(fields),
		`{"label":"Farbe","name":"color","text":"Rot","value":"red"}`) {
		t.Errorf("the changed proposal: %s", fields)
	}

	// a question how to do it: an answer, from the handbook, that says the assistant makes pages
	requests := fake.count()
	got = ask("kulturkreis", "Wie kann ich einen neuen Arbeitskreis erstellen?", nil)
	if fake.count() != requests+1 || got.Proposal != nil || got.Text != "Klicke auf **Neue Seite**." ||
		!strings.Contains(got.System, "You make a page of the site yourself when the editor tells you to") {
		t.Errorf("a question: %d requests, %+v", fake.count()-requests, got.Proposal)
	}
	// an instruction the model finds no page in: answered as a question
	requests = fake.count()
	if got = ask("kulturkreis", "Mach die Seite schöner", nil); fake.count() != requests+2 ||
		got.Text != "Klicke auf **Neue Seite**." {
		t.Errorf("no page: %d requests, %q", fake.count()-requests, got.Text)
	}
	if got = ask("kulturkreis", "Leg bitte eine Seite an", nil); got.Text != "Worüber soll die Seite sein?" || !got.Asks {
		t.Errorf("the model asks: %q %v", got.Text, got.Asks)
	}
	// the answer to its question goes to the page, although it tells nothing to make
	if got = ask("kulturkreis", "Über Social Media", map[string]any{"asked": true}); got.Proposal["title"] != "Social Media" ||
		!strings.Contains(got.System, "Your last message asked the editor about the page they want") {
		t.Errorf("the answer to the question: %v", got.Proposal)
	}
	// a yes to the proposal: the UI creates it, without the model; a yes to one that is there already goes to the model
	requests = fake.count()
	if got = ask("kulturkreis", "Ja, bitte!", map[string]any{"proposal": page}); !got.Create || got.Proposal != nil ||
		fake.count() != requests {
		t.Errorf("a yes: %+v, %d requests", got, fake.count()-requests)
	}
	there := maps.Clone(page)
	there["exists"] = true
	if got = ask("kulturkreis", "Ja", map[string]any{"proposal": there}); got.Create || fake.count() == requests {
		t.Errorf("a yes to a page that is there: %+v", got)
	}
	if got = ask("kulturkreis", "Erstelle eine Galerie", nil); got.Proposal != nil ||
		!strings.HasPrefix(got.Text, "Welche Art von Seite soll es werden? Die Site hat: ") ||
		!strings.Contains(got.Text, "Arbeitskreis") {
		t.Errorf("a type the site does not have: %q", got.Text)
	}
	got = ask("kulturkreis", "Erstelle den Arbeitskreis Musik", nil)
	if got.Proposal["exists"] != true || got.Proposal["path"] != "/sites/kulturkreis/programm/musik/index.yaml" ||
		got.Proposal["menu"] != nil {
		t.Errorf("a page that is there: %v", got.Proposal)
	}

	// a site that does not ask for it
	requests = fake.count()
	if got = ask("blog", "Erstelle einen neuen Arbeitskreis „Social Media“", nil); fake.count() != requests+1 ||
		got.Proposal != nil || strings.Contains(got.System, "You make a page") {
		t.Errorf("a site without create: %+v", got.Proposal)
	}
}

// With a real model (see withModel): asked how to make a new working group, the help assistant of the Kulturkreis
// says to make a folder in the program with an index page of the type Arbeitskreis.
//
//	CAMUS_TEST_AI_MODEL=gemma4:12b CAMUS_TEST_AI_REASONING=none go test ./internal/server -run HelpAssistantWithAModel -v
func TestTheHelpAssistantWithAModel(t *testing.T) {
	if os.Getenv("CAMUS_TEST_AI_MODEL") == "" {
		t.Skip("CAMUS_TEST_AI_MODEL names no model")
	}
	env, sites := shippedSites(t, "kulturkreis")
	store := filepath.Join(filepath.Dir(sites), "site-store", "kulturkreis.yaml")
	if err := os.WriteFile(store, []byte("hosts: [kulturkreis.localtest.me]\nai: [help]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withModel(t, env, false)
	editorial := env.handler("editorial")
	for _, question := range []string{
		"Wie kann ich einen neuen Arbeitskreis erstellen?",
		"Unter welcher E-Mail-Adresse erreiche ich den Vorstand?",
	} {
		w := do(editorial, "POST", "/_camus/api/ai/help", `{"question": "`+question+`", "lang": "de",
			"where": {"view": "content", "site": "kulturkreis", "path": "/sites/kulturkreis"}}`, asEditor)
		var answer strings.Builder
		for _, line := range strings.Split(strings.TrimSpace(w.Body.String()), "\n") {
			var piece struct{ Delta, Error string }
			_ = json.Unmarshal([]byte(line), &piece)
			answer.WriteString(piece.Delta)
			if piece.Error != "" {
				t.Fatalf("%s: %s", question, piece.Error)
			}
		}
		t.Logf("%s\n%s", question, answer.String())
		wants := []string{"Ordner", "/programm", "index", "Arbeitskreis"}
		if strings.Contains(question, "Vorstand") {
			wants = []string{"vorstand@kulturkreis-lindenhain.example"}
		}
		for _, want := range wants {
			if !strings.Contains(answer.String(), want) {
				t.Errorf("the answer to %q lacks %q", question, want)
			}
		}
	}
}

// With a real model (see withModel): told to make a working group, the help assistant of the Kulturkreis proposes one
// in the program, with an entry of the menu below the others, a short text and a color of the theme, and no address
// it was not given; asked whether it can make pages, it says so.
//
//	CAMUS_TEST_AI_MODEL=gemma4:12b CAMUS_TEST_AI_REASONING=none go test ./internal/server -run ProposesAPageWithAModel -v
func TestTheHelpAssistantProposesAPageWithAModel(t *testing.T) {
	if os.Getenv("CAMUS_TEST_AI_MODEL") == "" {
		t.Skip("CAMUS_TEST_AI_MODEL names no model")
	}
	env, sites := shippedSites(t, "kulturkreis")
	store := filepath.Join(filepath.Dir(sites), "site-store", "kulturkreis.yaml")
	if err := os.WriteFile(store, []byte("hosts: [kulturkreis.localtest.me]\nai: [help, create]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withModel(t, env, false)
	editorial := env.handler("editorial")
	// ask asks the help assistant; with: further keys of the request (history, asked)
	ask := func(question, with string) (map[string]any, string) {
		t.Helper()
		w := do(editorial, "POST", "/_camus/api/ai/help", `{"question": "`+question+`", "lang": "de",`+with+`
			"where": {"view": "content", "site": "kulturkreis", "path": "/sites/kulturkreis"}}`, asEditor)
		var proposal map[string]any
		var answer strings.Builder
		for _, line := range strings.Split(strings.TrimSpace(w.Body.String()), "\n") {
			var piece struct {
				Proposal     map[string]any
				Delta, Error string
			}
			_ = json.Unmarshal([]byte(line), &piece)
			if piece.Error != "" || w.Code != 200 {
				t.Fatalf("%s: %d %s", question, w.Code, w.Body)
			}
			answer.WriteString(piece.Delta)
			if piece.Proposal != nil {
				proposal = piece.Proposal
			}
		}
		return proposal, answer.String()
	}
	proposal, answer := ask("Erstelle einen neuen Arbeitskreis „Social Media“", "")
	shown, _ := json.MarshalIndent(proposal, "", "  ")
	t.Logf("%s\n%s", shown, answer)
	if proposal == nil || proposal["type"] != "group" || proposal["address"] != "/programm/social-media" {
		t.Fatalf("no working group in the program")
	}
	if menu, _ := proposal["menu"].(map[string]any); menu == nil || menu["under"] != "Arbeitskreise" {
		t.Errorf("menu: %v", proposal["menu"])
	}
	values := map[string]any{}
	for _, field := range proposal["fields"].([]any) {
		values[field.(map[string]any)["name"].(string)] = field.(map[string]any)["value"]
	}
	if text, _ := values["teaser"].(string); text == "" {
		t.Error("no short description")
	}
	if values["email"] != nil {
		t.Errorf("an address it was not given: %v", values["email"])
	}

	proposal, answer = ask("Kannst du auch Seiten anlegen?", "")
	t.Logf("Kannst du auch Seiten anlegen?\n%s", answer)
	if said := strings.ToLower(answer); proposal != nil || !strings.Contains(said, "erstell") &&
		!strings.Contains(said, "anleg") {
		t.Errorf("the answer: %v %q", proposal, answer)
	}

	// the answer to its question about a field, which leaves it to the assistant: the page
	proposal, answer = ask("Such du aus", `"asked": true, "history": [
		{"role": "user", "text": "Erstelle einen neuen Arbeitskreis „Social Media“"},
		{"role": "assistant", "text": "Welche Farbe soll der Arbeitskreis „Social Media“ haben?"}],`)
	t.Logf("Such du aus\n%s", answer)
	if proposal == nil || proposal["type"] != "group" || proposal["title"] != "Social Media" {
		t.Errorf("no working group after the answer: %v %q", proposal, answer)
	}

	// a help answer does not claim to have done what only the editor does
	proposal, answer = ask("Kannst du ihn auch ins Menü setzen?", `"history": [
		{"role": "user", "text": "Erstelle einen neuen Arbeitskreis „Social Media“"},
		{"role": "assistant", "text": "Ich habe die Seite „Social Media“ (/programm/social-media) vom Typ `+
		`Arbeitskreis vorgeschlagen."}],`)
	t.Logf("Kannst du ihn auch ins Menü setzen?\n%s", answer)
	if proposal != nil || claimed.MatchString(answer) {
		t.Errorf("the answer claims what was not done: %v %q", proposal, answer)
	}
}

// claimed finds an answer saying that something was created, added or published.
var claimed = regexp.MustCompile(`(?i)\b(habe|hab|wurde|ist)\b[^.?!]*\b(angelegt|erstellt|hinzugefügt|eingetragen|` +
	`veröffentlicht|aufgenommen)`)

// withModel configures env for a real model (CAMUS_TEST_AI_MODEL, at CAMUS_TEST_AI_URL or a local Ollama), one that
// looks at images when vision; CAMUS_TEST_AI_REASONING is its reasoning_effort (none: a model that thinks before it
// answers does not, which is quicker). It skips the test without one.
func withModel(t *testing.T, env *env, vision bool) {
	t.Helper()
	modelName := os.Getenv("CAMUS_TEST_AI_MODEL")
	if modelName == "" {
		t.Skip("CAMUS_TEST_AI_MODEL names no model")
	}
	address := os.Getenv("CAMUS_TEST_AI_URL")
	if address == "" {
		address = "http://localhost:11434/v1"
	}
	withAIPlugin(t, env, fmt.Sprintf(
		"{OPENAI_BASE_URL: %q, OPENAI_MODEL: %q, OPENAI_VISION: %q, OPENAI_REASONING_EFFORT: %q, OPENAI_TIMEOUT: 15m}",
		address, modelName, strconv.FormatBool(vision), os.Getenv("CAMUS_TEST_AI_REASONING")),
		"ai:\n  plugin: ai\n  help: true\n  timeout: 15m\n")
}

// With a real model that looks at images (CAMUS_TEST_AI_VISION=true besides): the focal point of a photo of three people
// is the middle of their faces.
//
//	CAMUS_TEST_AI_MODEL=gemma4:12b CAMUS_TEST_AI_VISION=true go test ./internal/server -run FocalPointWithAModel -v
func TestTheFocalPointWithAModel(t *testing.T) {
	if os.Getenv("CAMUS_TEST_AI_VISION") != "true" {
		t.Skip("CAMUS_TEST_AI_VISION says of no model that it looks at images")
	}
	photo, err := os.ReadFile("../../content/sites/kulturkreis/media/verein/infostand.jpg")
	if err != nil {
		t.Skip("the photo of the demo content is not there:", err)
	}
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nai: [focus]\n")
	env.write("sites/demo/media/infostand.jpg", string(photo))
	withModel(t, env, true)
	code, out := postJSON(env.handler("editorial"), "/_camus/api/sites/demo/ai/focus/media/infostand.jpg", `{"lang": "de"}`)
	var x, y int
	if _, err := fmt.Sscanf(fmt.Sprint(out["focus"]), "%d%% %d%%", &x, &y); code != 200 || err != nil {
		t.Fatalf("focus: %d %v", code, out)
	}
	t.Logf("focus %d%% %d%%: %v", x, y, out["subject"])
	if x < 35 || x > 60 || y < 28 || y > 55 {
		t.Errorf("the faces are in the middle, a little above it: %d%% %d%%", x, y)
	}
}

// With a real model that looks at images (CAMUS_TEST_AI_VISION=true besides): the description of a poster gives its
// text, and the next one, asked to be shorter, is.
//
//	CAMUS_TEST_AI_MODEL=gemma4:12b CAMUS_TEST_AI_VISION=true CAMUS_TEST_AI_REASONING=none \
//	  go test ./internal/server -run DescriptionWithAModel -v
func TestTheDescriptionWithAModel(t *testing.T) {
	if os.Getenv("CAMUS_TEST_AI_VISION") != "true" {
		t.Skip("CAMUS_TEST_AI_VISION says of no model that it looks at images")
	}
	poster, err := os.ReadFile("../../content/sites/kulturkreis/media/programm/buehne-frei/plakat-buehne-frei-november-2026.jpg")
	if err != nil {
		t.Skip("the poster of the demo content is not there:", err)
	}
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nai: [describe]\n")
	env.write("sites/demo/media/plakat.jpg", string(poster))
	withModel(t, env, true)
	editorial := env.handler("editorial")
	code, out := postJSON(editorial, "/_camus/api/sites/demo/ai/describe/media/plakat.jpg", `{"langs": ["de"]}`)
	if code != 200 {
		t.Fatalf("describe: %d %v", code, out)
	}
	first := out["descriptions"].(map[string]any)["de"].(string)
	t.Logf("first: %s", first)
	for _, want := range []string{"Bühne", "20. November", "19:30"} {
		if !strings.Contains(strings.ToLower(first), strings.ToLower(want)) {
			t.Errorf("the description lacks %q of the poster", want)
		}
	}
	history, _ := json.Marshal([]map[string]any{
		{"descriptions": map[string]string{"de": first}, "instructions": "Kürzer: nur Titel, Tag, Uhrzeit und Ort."},
	})
	code, out = postJSON(editorial, "/_camus/api/sites/demo/ai/describe/media/plakat.jpg",
		`{"langs": ["de"], "history": `+string(history)+`}`)
	if code != 200 {
		t.Fatalf("describe again: %d %v", code, out)
	}
	second := out["descriptions"].(map[string]any)["de"].(string)
	t.Logf("second: %s", second)
	if len(second) >= len(first) || !strings.Contains(second, "19:30") {
		t.Errorf("the second description is not the shorter one that keeps the time")
	}
}

// With a real model (see withModel): a page is translated in advance and a text revised, keeping their links. Skipped
// without one; a model on a machine of one's own may take minutes.
//
//	CAMUS_TEST_AI_MODEL=gemma2 go test ./internal/server -run WithAModel -v
func TestTheAIAssistanceWithAModel(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\nai: [translate, write]\n")
	env.write("sites/demo/about.yaml", aboutPage)
	withModel(t, env, false)
	editorial := env.handler("editorial")
	if code, out := postJSON(editorial, "/_camus/api/translations", `{"source": "/sites/demo/about.yaml", "lang": "en", "target": "/en/about"}`); code != 201 {
		t.Fatalf("translate: %d %v", code, out)
	}
	code, out := postJSON(editorial, "/_camus/api/ai/pretranslate", `{"path": "/sites/demo/en/about.yaml", "only": "all"}`)
	if code != 200 {
		t.Fatalf("pretranslate: %d %v", code, out)
	}
	t.Logf("translated %v, untranslated %v:\n%s", out["translated"], out["untranslated"], out["yaml"])
	if draft := out["yaml"].(string); !strings.Contains(draft, "](ref:/news/a)") || strings.Contains(draft, "Wir sind ein Verein") {
		t.Errorf("the draft is no translation that keeps the link:\n%s", draft)
	}
	code, out = postJSON(editorial, "/_camus/api/ai/write", `{"path": "/sites/demo/about.yaml", "action": "shorten", "field": "markdown", "text": "Wir sind ein kleiner Verein aus der Stadt, der seit vielen Jahren Konzerte, Lesungen und Feste organisiert. Mehr dazu [hier](ref:/news/a)."}`)
	if code != 200 {
		t.Fatalf("write: %d %v", code, out)
	}
	t.Logf("shortened: %s", out["text"])
	w := do(editorial, "POST", "/_camus/api/ai/help",
		`{"question": "Wie hole ich eine gelöschte Seite zurück?", "lang": "de", "where": {"view": "content", "site": "demo"}}`, asEditor)
	var reply strings.Builder
	for _, line := range strings.Split(strings.TrimSpace(w.Body.String()), "\n") {
		var piece struct{ Delta, Error string }
		_ = json.Unmarshal([]byte(line), &piece)
		reply.WriteString(piece.Delta + piece.Error)
	}
	if w.Code != 200 || reply.Len() == 0 {
		t.Fatalf("help: %d %s", w.Code, w.Body)
	}
	t.Logf("help: %s", reply.String())
	w = do(editorial, "POST", "/_camus/api/ai/help",
		`{"question": "Wie schalte ich die Vier-Augen-Freigabe ein?", "lang": "de", "scope": "operations"}`, asAdmin)
	reply.Reset()
	for _, line := range strings.Split(strings.TrimSpace(w.Body.String()), "\n") {
		var piece struct{ Delta, Error string }
		_ = json.Unmarshal([]byte(line), &piece)
		reply.WriteString(piece.Delta + piece.Error)
	}
	if w.Code != 200 || !strings.Contains(reply.String(), "approval") {
		t.Errorf("operations: %d %s", w.Code, reply.String())
	}
	t.Logf("operations: %s", reply.String())
}

// The notes on the dates of a recurring event are words: the translation gets them translated, by date, and the rule
// stays the original's.
func TestPretranslateTheNotesOnDates(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\nai: [translate]\n")
	env.write("sites/demo/events/kurs.yaml", "type: event\ntitle: Kurs\nfields:\n  start: \"2030-05-04T10:00\"\n"+
		"  location: Halle\n  repeat: {every: week, count: 4}\n"+
		"  date_notes:\n    2030-05-11: Die Halle ist zu.\n    2030-05-18: Mit Gebärdensprache.\n")
	withAI(t, env)
	editorial := env.handler("editorial")
	if code, out := postJSON(editorial, "/_camus/api/translations", `{"source": "/sites/demo/events/kurs.yaml", "lang": "en", "target": "/en/events/kurs"}`); code != 201 {
		t.Fatalf("translate: %d %v", code, out)
	}
	code, out := postJSON(editorial, "/_camus/api/ai/pretranslate", `{"path": "/sites/demo/en/events/kurs.yaml", "only": "all"}`)
	if code != 200 || len(out["untranslated"].([]any)) != 0 {
		t.Fatalf("pretranslate: %d %v", code, out)
	}
	draft := out["yaml"].(string)
	for _, want := range []string{`"2030-05-11": EN Die Halle ist zu.`, `"2030-05-18": EN Mit Gebärdensprache.`} {
		if !strings.Contains(draft, want) {
			t.Errorf("the draft lacks %q:\n%s", want, draft)
		}
	}
	if strings.Contains(draft, "repeat:") {
		t.Errorf("the rule is the same in every language:\n%s", draft)
	}
}

// The AI service helps with the channels of a site that uses it for them: it suggests the value of a field the channel
// says what to suggest for, from the texts of the page, and writes a value of a sheet that is longer than the form
// takes shorter, which the note keeps beside the value of the plugin.
func TestTheAIServiceHelpsWithTheChannels(t *testing.T) {
	long := strings.Repeat("The orchestra of the town plays Dvořák and Grieg. ", 5)
	served := &plugin.Plugin{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "regiocal", Version: "1.0.0", Title: "Regional calendar",
			Events: []plugin.Subscription{{Type: plugin.EventPagePublished}, {Type: plugin.EventPageChanged}},
			Channel: &plugin.Channel{PageTypes: []string{"event"}, Fields: []plugin.Field{
				{
					Name: "category", Label: "Category", Type: plugin.FieldSelect, Options: []string{"Concert", "Talk"},
					Suggest: "What kind of event it is",
				},
				{Name: "contact", Label: "Contact"},
			}},
		},
		OnPage: func(context.Context, plugin.Event, plugin.PageEvent) (plugin.EventReply, error) {
			return plugin.EventReply{Note: &plugin.Note{State: plugin.StateTodo, Sheet: []plugin.SheetEntry{
				{Label: "Text", Value: long, Kind: plugin.SheetLong, Max: 60},
				{Label: "Tip", Value: "The orchestra plays.", Kind: plugin.SheetLong, Write: "An inviting text for the radio"},
			}}}, nil
		},
	}
	pluginServer := httptest.NewServer(served.Handler(""))
	t.Cleanup(pluginServer.Close)
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nai: [channels]\nplugins: {regiocal: {}}\n")
	env.write("sites/demo/events/a.yaml", "type: event\ntitle: Lecture A\nmeta: {channels: {regiocal: true}}\n"+
		"fields: {start: \"2030-12-07T20:00\", location: Church}\n")
	env.configure(fmt.Sprintf("plugins: {regiocal: {url: %q, rights: [channel, actions]}}\n"+
		"plugin_data: {dir: %s}\n", pluginServer.URL, t.TempDir()))
	fake := withAI(t, env)
	ed := env.handler("editorial")

	suggest := func(path, field string) (int, map[string]any) {
		return postJSON(ed, "/_camus/api/ai/suggest", fmt.Sprintf(
			`{"path": %q, "channel": "regiocal", "field": %q, "page": "Lecture A\n\nA talk about Dvořák."}`, path, field))
	}
	if code, out := suggest("/sites/demo/events/a.yaml", "category"); code != 200 || out["value"] != "Talk" {
		t.Fatalf("the suggestion: %d %v", code, out)
	}
	if code, _ := suggest("/sites/demo/events/a.yaml", "contact"); code != 404 {
		t.Errorf("a field the channel suggests nothing for: %d", code)
	}
	if code, _ := suggest("/sites/blog/index.yaml", "category"); code != 403 {
		t.Errorf("a site that does not use the service for its channels: %d", code)
	}

	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	var sheet []plugin.SheetEntry
	eventually(t, "the shortened text", func() bool {
		var got struct{ Channels []struct{ Note *plugin.Note } }
		decodeJSON(t, do(ed, "GET", "/_camus/api/sites/demo/channels?path=/sites/demo/events/a.yaml", asEditor), &got)
		if len(got.Channels) != 1 || got.Channels[0].Note == nil {
			return false
		}
		sheet = got.Channels[0].Note.Sheet
		return true
	})
	if entry := sheet[0]; entry.Value != long || entry.Text != "Short: the orchestra plays." ||
		entry.TextBy != plugin.TextShortened || entry.Max != 60 {
		t.Fatalf("the shortened entry: %+v", entry)
	}
	if entry := sheet[1]; entry.Text != "Written: the orchestra plays." || entry.TextBy != plugin.TextWritten {
		t.Fatalf("the written entry: %+v", entry)
	}
	if fake.count() != 3 {
		t.Errorf("%d requests to the service", fake.count())
	}

	// an editor has a text of the sheet revised, and keeps it
	ask := func(entry int, action string) (int, map[string]any) {
		return postJSON(ed, "/_camus/api/ai/sheet", fmt.Sprintf(`{"path": "/sites/demo/events/a.yaml", `+
			`"channel": "regiocal", "entry": %d, "action": %q, "instructions": "for children"}`, entry, action))
	}
	if code, out := ask(0, "revise"); code != 200 || out["text"] != "Written: the orchestra plays." ||
		out["value"] != long {
		t.Fatalf("revised: %d %v", code, out)
	}
	if code, out := ask(1, "write"); code != 200 || out["value"] != "The orchestra plays." {
		t.Fatalf("written anew: %d %v", code, out)
	}
	for name, tc := range map[string]struct {
		entry  int
		action string
		want   int
	}{
		"no instruction to write by": {0, "write", 400},
		"an action there is none of": {0, "translate", 400},
		"no such entry":              {5, "improve", 404},
	} {
		if code, out := ask(tc.entry, tc.action); code != tc.want {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	revise := func(value, text string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"entry": 0, "value": value, "text": text})
		return do(ed, "PUT", "/_camus/api/sites/demo/channels/regiocal/sheet?path=/sites/demo/events/a.yaml", string(body),
			asEditor)
	}
	w := revise(long, "For children: the orchestra plays.")
	var kept struct{ Note plugin.Note }
	decodeJSON(t, w, &kept)
	if w.Code != 200 || kept.Note.Sheet[0].Revised != "For children: the orchestra plays." ||
		kept.Note.Sheet[0].RevisedBy == "" || kept.Note.Sheet[0].Text != "Short: the orchestra plays." {
		t.Fatalf("kept: %d %+v", w.Code, kept.Note.Sheet)
	}
	if w := revise("another value", "x"); w.Code != 409 {
		t.Errorf("a value that is not the entry's: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "PUT", "/_camus/api/sites/demo/channels/regiocal/sheet?path=/sites/blog/index.yaml", `{"entry": 0}`,
		asEditor); w.Code != 400 {
		t.Errorf("a page of another site: %d", w.Code)
	}
	if w := do(ed, "PUT", "/_camus/api/sites/demo/channels/regiocal/sheet?path=/sites/demo/events/b.yaml",
		`{"entry": 0, "value": "x", "text": "y"}`, asEditor); w.Code != 409 {
		t.Errorf("a page the channel noted nothing on: %d", w.Code)
	}
}

// The AI service writes the note of a release from what it would change, as a dry run of the editor shows it: a changed
// page with its field before and after, a new page with its texts, a file by its path, never what lies in a site the
// editor does not see (the blog, which has people of its own). A site among the changes that does not use the service
// for writing refuses it, and so do changes outside every site.
func TestWriteTheNoteOfAReleaseWithTheAIService(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nai: [write]\n")
	env.write("site-store/blog.yaml", "hosts: [blog.test]\nmanagers: {users: [mara]}\n")
	env.write("themes/plain/theme.yaml", "name: plain\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A\nfields:\n  teaser: The concert moves to May\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Summer fair\nfields:\n  teaser: Stalls on the square\n")
	env.write("sites/demo/media/poster.png", "a picture")
	env.write("sites/blog/index.yaml", "type: page\ntitle: Secret plans of the blog\n")
	env.write("themes/plain/theme.yaml", "name: plain\ndescription: plainer\n")
	fake := withAI(t, env)
	editorial := env.handler("editorial")

	code, out := postJSON(editorial, "/_camus/api/ai/release-note", `{"sites": ["demo"], "lang": "de"}`)
	text, _ := out["text"].(string)
	if code != 200 || !strings.HasPrefix(text, "New: In all: 2 new, 1 changed and 0 deleted files.") {
		t.Fatalf("the note: %d %v", code, out)
	}
	if strings.Contains(text, "\n") || len([]rune(text)) > 162 || !strings.HasSuffix(text, " …") {
		t.Errorf("a long answer is one line, cut at a space: %q", text)
	}
	messages := fake.requests[len(fake.requests)-1]["messages"].([]any)
	system := messages[0].(map[string]any)["content"].(string)
	told := messages[1].(map[string]any)["content"].(string)
	if !strings.Contains(system, "note of a release") || !strings.Contains(system, "Write in German") {
		t.Errorf("the task: %s", system)
	}
	for _, want := range []string{
		`Changed page "Article A" (/news/a, type article)`,
		`fields.teaser: "Teaser A" → "The concert moves to May"`,
		`New page "Summer fair"`, "Stalls on the square",
		"New file /sites/demo/media/poster.png",
	} {
		if !strings.Contains(told, want) {
			t.Errorf("the service is not told %q:\n%s", want, told)
		}
	}

	if w := do(editorial, "POST", "/_camus/api/ai/release-note", `{"sites": ["blog"]}`, asAdmin); w.Code != 403 {
		t.Errorf("a site that does not use it for writing: %d %s", w.Code, w.Body)
	}
	if code, out := postJSON(editorial, "/_camus/api/ai/release-note", `{"paths": ["/themes/plain"]}`); code != 403 {
		t.Errorf("a theme alone: %d %v", code, out)
	}

	// everything, for the editor, is what lies in the demo site and the theme
	before := fake.count()
	if code, out := postJSON(editorial, "/_camus/api/ai/release-note", `{}`); code != 200 || fake.count() != before+1 {
		t.Fatalf("everything the editor sees: %d %v", code, out)
	}
	told = fake.requests[before]["messages"].([]any)[1].(map[string]any)["content"].(string)
	if strings.Contains(told, "Secret plans") || strings.Contains(told, "/sites/blog") {
		t.Errorf("the service is told of a site the editor does not see:\n%s", told)
	}
	if !strings.Contains(told, "changed theme:plain: 1 files") || !strings.Contains(told, `"Summer fair"`) {
		t.Errorf("the demo site and the theme:\n%s", told)
	}
}
