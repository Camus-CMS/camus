package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/camus-cms/camus/plugin"
)

// openAI is the provider as the environment env configures it.
func openAI(t *testing.T, env map[string]string) *provider {
	t.Helper()
	conf, err := configure(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	return newProvider(conf)
}

func TestTheRequestIsAChatCompletion(t *testing.T) {
	var got map[string]any
	var auth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		auth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		_, _ = io.WriteString(w, `{"model":"vision-1","choices":[{"message":{"content":"<think>Hm, a dog.</think>\n\n{\"en\":\"A dog\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":120,"completion_tokens":8}}`)
	}))
	defer api.Close()
	openai := openAI(t, map[string]string{
		"OPENAI_BASE_URL": api.URL + "/v1/", "OPENAI_MODEL": "text-1", "OPENAI_VISION_MODEL": "vision-1",
		"OPENAI_API_KEY": "sk-test", "OPENAI_REASONING_EFFORT": "none",
	})
	if told := openai.plugin().Manifest.AI; *told != (plugin.AIProvider{Model: "text-1", Vision: true}) {
		t.Fatalf("the manifest = %+v", told)
	}
	resp, err := openai.Complete(context.Background(), plugin.AIRequest{
		Messages: []plugin.AIMessage{
			plugin.AIText(plugin.AIRoleSystem, "Describe the image."),
			{Role: plugin.AIRoleUser, Parts: []plugin.AIPart{{Text: "Languages: en"}, {Image: &plugin.AIImage{MIME: "image/jpeg", Data: []byte("JPEG")}}}},
		},
		JSON: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != `{"en":"A dog"}` || resp.Model != "vision-1" || resp.Usage != (plugin.AIUsage{Input: 120, Output: 8}) {
		t.Errorf("response = %+v", resp)
	}
	if auth != "Bearer sk-test" {
		t.Errorf("Authorization = %q", auth)
	}
	if got["model"] != "vision-1" || got["reasoning_effort"] != "none" || got["stream"] != false {
		t.Errorf("request = %v", got)
	}
	if format, _ := got["response_format"].(map[string]any); format["type"] != "json_object" {
		t.Errorf("response_format = %v", got["response_format"])
	}
	messages := got["messages"].([]any)
	if system := messages[0].(map[string]any); system["content"] != "Describe the image." {
		t.Errorf("a message of a text = %v", system)
	}
	parts := messages[1].(map[string]any)["content"].([]any)
	image := parts[1].(map[string]any)["image_url"].(map[string]any)["url"]
	if image != "data:image/jpeg;base64,SlBFRw==" {
		t.Errorf("the image = %v", image)
	}
}

func TestTheErrorsOfTheAPIAreSaid(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"message":"model \"qwen\" not found, try pulling it first"}}`)
	}))
	defer api.Close()
	openai := openAI(t, map[string]string{"OPENAI_BASE_URL": api.URL, "OPENAI_MODEL": "qwen"})
	_, err := openai.Complete(context.Background(), plugin.AIRequest{Messages: []plugin.AIMessage{plugin.AIText(plugin.AIRoleUser, "hi")}})
	if err == nil || !strings.Contains(err.Error(), `404 Not Found: model "qwen" not found`) {
		t.Errorf("error = %v", err)
	}
	if _, err := openai.Complete(context.Background(), plugin.AIRequest{Messages: []plugin.AIMessage{
		{Role: plugin.AIRoleUser, Parts: []plugin.AIPart{{Image: &plugin.AIImage{MIME: "image/png", Data: []byte("x")}}}},
	}}); err == nil || !strings.Contains(err.Error(), "OPENAI_VISION_MODEL") {
		t.Errorf("an image without a model for images = %v", err)
	}
}

func TestTheSettingsAreChecked(t *testing.T) {
	for _, env := range []map[string]string{
		{},
		{"OPENAI_MODEL": "m", "OPENAI_BASE_URL": "localhost:11434"},
		{"OPENAI_MODEL": "m", "OPENAI_VISION": "yes"},
		{"OPENAI_MODEL": "m", "OPENAI_TIMEOUT": "soon"},
	} {
		if _, err := configure(func(key string) string { return env[key] }); err == nil {
			t.Errorf("%v was taken", env)
		}
	}
	openai := openAI(t, map[string]string{"OPENAI_MODEL": "m", "OPENAI_VISION": "true"})
	if told := openai.plugin().Manifest.AI; !told.Vision || openai.conf.visionModel != "m" {
		t.Errorf("OPENAI_VISION=true: %+v", told)
	}
	if openai.conf.baseURL != "https://api.openai.com/v1" || openai.conf.timeout != defaultTimeout {
		t.Errorf("the defaults: %+v", openai.conf)
	}
}

func TestAStreamedAnswerComesInPieces(t *testing.T) {
	var got map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, piece := range []string{"<thi", "nk>Hm.</th", "ink>\n\nClick ", "**New page**", "."} {
			data, _ := json.Marshal(map[string]any{"model": "m1", "choices": []any{map[string]any{"delta": map[string]any{"content": piece}}}})
			_, _ = io.WriteString(w, "data: "+string(data)+"\n\n")
		}
		_, _ = io.WriteString(w, `data: {"model":"m1","choices":[],"usage":{"prompt_tokens":40,"completion_tokens":7}}`+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer api.Close()
	p := openAI(t, map[string]string{"OPENAI_BASE_URL": api.URL, "OPENAI_MODEL": "m1"})
	var pieces []string
	resp, err := p.Stream(context.Background(), plugin.AIRequest{Messages: []plugin.AIMessage{plugin.AIText(plugin.AIRoleUser, "How?")}},
		func(delta string) error {
			pieces = append(pieces, delta)
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(pieces, "") != "Click **New page**." || pieces[0] != "Click " {
		t.Errorf("pieces = %q", pieces)
	}
	if resp.Model != "m1" || resp.Usage != (plugin.AIUsage{Input: 40, Output: 7}) {
		t.Errorf("response = %+v", resp)
	}
	if got["stream"] != true || got["stream_options"].(map[string]any)["include_usage"] != true {
		t.Errorf("request = %v", got)
	}
}

func TestTheThinkingIsLeftOutOfAStreamOnlyAtItsStart(t *testing.T) {
	for _, test := range []struct {
		pieces []string
		want   string
	}{
		{[]string{"<", "think>a</think>", " b"}, "b"},
		{[]string{"A <think> in the middle of the text"}, "A <think> in the middle of the text"},
		{[]string{"<th"}, "<th"},
		{[]string{"  Answer"}, "Answer"},
	} {
		var out strings.Builder
		filter := &thinkFilter{emit: func(s string) error { out.WriteString(s); return nil }}
		for _, piece := range test.pieces {
			if err := filter.write(piece); err != nil {
				t.Fatal(err)
			}
		}
		if err := filter.flush(); err != nil {
			t.Fatal(err)
		}
		if out.String() != test.want {
			t.Errorf("%q → %q, want %q", test.pieces, out.String(), test.want)
		}
	}
}

// toolTalk is a request with a tool the model called before: its call, and what it came to.
var toolTalk = plugin.AIRequest{
	Messages: []plugin.AIMessage{
		plugin.AIText(plugin.AIRoleSystem, "Help."),
		plugin.AIText(plugin.AIRoleUser, "What is on the page about the summer party?"),
		{Role: plugin.AIRoleAssistant, Parts: []plugin.AIPart{
			{Text: "Let me look."},
			{Call: &plugin.AICall{ID: "call_1", Name: "search", Arguments: json.RawMessage(`{"query":"summer party"}`)}},
		}},
		{Role: plugin.AIRoleTool, Parts: []plugin.AIPart{
			{Result: &plugin.AIResult{ID: "call_1", Text: `{"hits":[{"path":"/sites/blog/posts/party.yaml"}]}`}},
		}},
	},
	Tools: []plugin.AITool{
		{Name: "search", Description: "Searches the pages.", Schema: json.RawMessage(`{"type":"object"}`)},
		{Name: "read_page", Description: "Reads a page."},
	},
}

func TestToolsGoAlongAndTheModelCallsThem(t *testing.T) {
	var got map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		_, _ = io.WriteString(w, `{"model":"m","choices":[{"message":{"content":"","tool_calls":[
			{"id":"call_2","type":"function","function":{"name":"read_page","arguments":"{\"path\":\"/sites/blog/posts/party.yaml\"}"}},
			{"type":"function","function":{"name":"read_page","arguments":"not json"}}]},
			"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
	}))
	defer api.Close()
	openai := openAI(t, map[string]string{"OPENAI_BASE_URL": api.URL, "OPENAI_MODEL": "m"})
	resp, err := openai.Complete(context.Background(), toolTalk)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Calls) != 2 || resp.Calls[0].ID != "call_2" || resp.Calls[0].Name != "read_page" ||
		string(resp.Calls[0].Arguments) != `{"path":"/sites/blog/posts/party.yaml"}` {
		t.Fatalf("calls = %+v", resp.Calls)
	}
	if resp.Calls[1].ID == "" || string(resp.Calls[1].Arguments) != `"not json"` {
		t.Errorf("a call without an ID gets one, and arguments that are no JSON stay its text: %+v", resp.Calls[1])
	}
	tools := got["tools"].([]any)
	first := tools[0].(map[string]any)
	function := first["function"].(map[string]any)
	if len(tools) != 2 || first["type"] != "function" || function["name"] != "search" ||
		function["description"] != "Searches the pages." {
		t.Errorf("tools = %v", tools)
	}
	if parameters := tools[1].(map[string]any)["function"].(map[string]any)["parameters"].(map[string]any); parameters["type"] != "object" {
		t.Errorf("a tool without a schema takes an object: %v", parameters)
	}
	messages := got["messages"].([]any)
	called := messages[2].(map[string]any)
	calls := called["tool_calls"].([]any)
	call := calls[0].(map[string]any)
	if called["role"] != "assistant" || called["content"] != "Let me look." || call["id"] != "call_1" ||
		call["function"].(map[string]any)["arguments"] != `{"query":"summer party"}` {
		t.Errorf("the message with the call = %v", called)
	}
	result := messages[3].(map[string]any)
	if result["role"] != "tool" || result["tool_call_id"] != "call_1" || !strings.Contains(result["content"].(string), "party.yaml") {
		t.Errorf("the result = %v", result)
	}
}

func TestAStreamedAnswerBringsTheCallsInPieces(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, data := range []string{
			`{"model":"m","choices":[{"delta":{"content":"Reading it."}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_7","type":"function","function":{"name":"read_page","arguments":""}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"/sites/blog/a.yaml\"}"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"call_8","type":"function","function":{"name":"list_drafts"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`,
			`[DONE]`,
		} {
			_, _ = io.WriteString(w, "data: "+data+"\n\n")
		}
	}))
	defer api.Close()
	openai := openAI(t, map[string]string{"OPENAI_BASE_URL": api.URL, "OPENAI_MODEL": "m"})
	var text strings.Builder
	resp, err := openai.Stream(context.Background(), toolTalk, func(delta string) error {
		text.WriteString(delta)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if text.String() != "Reading it." || len(resp.Calls) != 2 {
		t.Fatalf("text %q, calls %+v", text.String(), resp.Calls)
	}
	if resp.Calls[0].ID != "call_7" || resp.Calls[0].Name != "read_page" ||
		string(resp.Calls[0].Arguments) != `{"path":"/sites/blog/a.yaml"}` {
		t.Errorf("the first call = %+v (%s)", resp.Calls[0], resp.Calls[0].Arguments)
	}
	if resp.Calls[1].Name != "list_drafts" || string(resp.Calls[1].Arguments) != "{}" {
		t.Errorf("a call without arguments takes none: %+v", resp.Calls[1])
	}
}
