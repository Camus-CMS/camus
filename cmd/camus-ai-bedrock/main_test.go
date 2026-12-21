package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/plugins"
	"github.com/camus-cms/camus/plugin"
)

// fakeBedrock answers the Converse API: a message, or the stream of one, and an error for the model "denied". It
// says it served a request in the tier the request asked for.
type fakeBedrock struct {
	path   string
	got    map[string]any
	header http.Header
}

func (f *fakeBedrock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.path, f.header = r.URL.EscapedPath(), r.Header
	body, _ := io.ReadAll(r.Body)
	f.got = nil
	_ = json.Unmarshal(body, &f.got)
	served := ""
	if tier, ok := f.got["serviceTier"].(map[string]any); ok {
		served = `, "serviceTier": {"type": "` + tier["type"].(string) + `"}`
	}
	switch {
	case strings.Contains(r.URL.Path, "denied"):
		w.Header().Set("X-Amzn-ErrorType", "AccessDeniedException")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message": "You don't have access to the model with the specified model ID."}`)
	case strings.Contains(r.URL.Path, "caller") && strings.HasSuffix(r.URL.Path, "/converse-stream"):
		w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
		encoder := eventstream.NewEncoder()
		send := func(kind, payload string) {
			var headers eventstream.Headers
			headers.Set(":message-type", eventstream.StringValue("event"))
			headers.Set(":event-type", eventstream.StringValue(kind))
			headers.Set(":content-type", eventstream.StringValue("application/json"))
			var buf bytes.Buffer
			_ = encoder.Encode(&buf, eventstream.Message{Headers: headers, Payload: []byte(payload)})
			_, _ = w.Write(buf.Bytes())
		}
		send("messageStart", `{"role": "assistant"}`)
		send("contentBlockDelta", `{"contentBlockIndex": 0, "delta": {"text": "Reading it."}}`)
		send("contentBlockStop", `{"contentBlockIndex": 0}`)
		send("contentBlockStart", `{"contentBlockIndex": 1, "start": {"toolUse": {"toolUseId": "tooluse_7", "name": "read_page"}}}`)
		send("contentBlockDelta", `{"contentBlockIndex": 1, "delta": {"toolUse": {"input": "{\"path\":"}}}`)
		send("contentBlockDelta", `{"contentBlockIndex": 1, "delta": {"toolUse": {"input": "\"/sites/blog/a.yaml\"}"}}}`)
		send("contentBlockStop", `{"contentBlockIndex": 1}`)
		send("contentBlockStart", `{"contentBlockIndex": 2, "start": {"toolUse": {"toolUseId": "tooluse_8", "name": "list_drafts"}}}`)
		send("contentBlockStop", `{"contentBlockIndex": 2}`)
		send("messageStop", `{"stopReason": "tool_use"}`)
		send("metadata", `{"usage": {"inputTokens": 40, "outputTokens": 7, "totalTokens": 47}, "metrics": {"latencyMs": 9}}`)
	case strings.Contains(r.URL.Path, "caller"):
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"output": {"message": {"role": "assistant", "content": [{"text": "Let me read it."},
			{"toolUse": {"toolUseId": "tooluse_2", "name": "read_page", "input": {"path": "/sites/blog/posts/party.yaml"}}}]}},
			"stopReason": "tool_use", "usage": {"inputTokens": 120, "outputTokens": 8, "totalTokens": 128}, "metrics": {"latencyMs": 12}}`)
	case strings.HasSuffix(r.URL.Path, "/converse-stream"):
		w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
		encoder := eventstream.NewEncoder()
		send := func(kind, payload string) {
			var headers eventstream.Headers
			headers.Set(":message-type", eventstream.StringValue("event"))
			headers.Set(":event-type", eventstream.StringValue(kind))
			headers.Set(":content-type", eventstream.StringValue("application/json"))
			var buf bytes.Buffer
			_ = encoder.Encode(&buf, eventstream.Message{Headers: headers, Payload: []byte(payload)})
			_, _ = w.Write(buf.Bytes())
		}
		send("messageStart", `{"role": "assistant"}`)
		for _, piece := range []string{"Click ", "**New ", "page**."} {
			data, _ := json.Marshal(piece)
			send("contentBlockDelta", `{"contentBlockIndex": 0, "delta": {"text": `+string(data)+`}}`)
		}
		send("contentBlockStop", `{"contentBlockIndex": 0}`)
		send("messageStop", `{"stopReason": "end_turn"}`)
		send("metadata", `{"usage": {"inputTokens": 40, "outputTokens": 7, "totalTokens": 47}, "metrics": {"latencyMs": 9}`+served+`}`)
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"output": {"message": {"role": "assistant", "content": [{"text": "A dog in the snow"}]}},
			"stopReason": "end_turn", "usage": {"inputTokens": 120, "outputTokens": 8, "totalTokens": 128}, "metrics": {"latencyMs": 12}`+served+`}`)
	}
}

// signedIn gives the process what AWS needs to sign a request, and nothing of whoever runs the test.
func signedIn(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir()) // no ~/.aws
	t.Setenv("AWS_REGION", "eu-central-1")
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIDEXAMPLE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
}

// configured is the provider that reaches fake, with the environment of the plugin and more.
func configured(t *testing.T, fake *fakeBedrock, more map[string]string) *provider {
	t.Helper()
	signedIn(t)
	api := httptest.NewServer(fake)
	t.Cleanup(api.Close)
	env := map[string]string{"BEDROCK_MODEL": "eu.amazon.nova-pro-v1:0", "BEDROCK_ENDPOINT": api.URL}
	for key, value := range more {
		env[key] = value
	}
	bedrock, err := newProvider(context.Background(), func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	if told := bedrock.plugin().Manifest; told.ID != "bedrock" || told.AI.Model != env["BEDROCK_MODEL"] {
		t.Errorf("the manifest = %+v", told)
	}
	return bedrock
}

func TestARequestIsAConversation(t *testing.T) {
	fake := &fakeBedrock{}
	p := configured(t, fake, map[string]string{
		"BEDROCK_VISION_MODEL": "eu.amazon.nova-lite-v1:0", "BEDROCK_MAX_TOKENS": "1000",
	})
	temperature := 0.2
	resp, err := p.Complete(context.Background(), plugin.AIRequest{
		Messages: []plugin.AIMessage{
			plugin.AIText(plugin.AIRoleSystem, "Describe the image."),
			{Role: plugin.AIRoleUser, Parts: []plugin.AIPart{{Text: "Languages: en"}, {Image: &plugin.AIImage{MIME: "image/jpeg", Data: []byte("JPEG")}}}},
		},
		JSON:        true,
		Temperature: &temperature,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "A dog in the snow" || resp.Usage != (plugin.AIUsage{Input: 120, Output: 8}) || resp.Model != "eu.amazon.nova-lite-v1:0" {
		t.Errorf("response = %+v", resp)
	}
	if fake.path != "/model/eu.amazon.nova-lite-v1%3A0/converse" {
		t.Errorf("path = %s (the image goes to the model for images)", fake.path)
	}
	if !strings.HasPrefix(fake.header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") ||
		!strings.Contains(fake.header.Get("Authorization"), "/eu-central-1/bedrock/aws4_request") {
		t.Errorf("Authorization = %s", fake.header.Get("Authorization"))
	}
	system, _ := json.Marshal(fake.got["system"])
	if !strings.Contains(string(system), "Describe the image.") || !strings.Contains(string(system), jsonOnly) {
		t.Errorf("system = %s", system)
	}
	messages := fake.got["messages"].([]any)
	content := messages[0].(map[string]any)["content"].([]any)
	image := content[1].(map[string]any)["image"].(map[string]any)
	if messages[0].(map[string]any)["role"] != "user" || image["format"] != "jpeg" ||
		image["source"].(map[string]any)["bytes"] != base64.StdEncoding.EncodeToString([]byte("JPEG")) {
		t.Errorf("messages = %v", messages)
	}
	inference := fake.got["inferenceConfig"].(map[string]any)
	if inference["maxTokens"] != 1000.0 || inference["temperature"].(float64) < 0.19 {
		t.Errorf("inferenceConfig = %v", inference)
	}
	if _, asked := fake.got["serviceTier"]; asked || resp.Tier != "" {
		t.Errorf("without BEDROCK_SERVICE_TIER, a request asks for no tier: %v, %q", fake.got["serviceTier"], resp.Tier)
	}
}

// With BEDROCK_SERVICE_TIER, every request asks Bedrock for that tier, the streamed ones too, and the answer says
// which tier served it, for the log and the metrics of Camus.
func TestARequestAsksForTheTierOfTheSettings(t *testing.T) {
	fake := &fakeBedrock{}
	bedrock := configured(t, fake, map[string]string{"BEDROCK_SERVICE_TIER": "flex"})
	resp, err := bedrock.Complete(context.Background(), plugin.AIRequest{Messages: []plugin.AIMessage{
		plugin.AIText(plugin.AIRoleUser, "Translate this."),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if tier, _ := json.Marshal(fake.got["serviceTier"]); string(tier) != `{"type":"flex"}` || resp.Tier != "flex" {
		t.Errorf("serviceTier = %s, the response says %q", tier, resp.Tier)
	}
	streamed, err := bedrock.Stream(context.Background(), plugin.AIRequest{Messages: []plugin.AIMessage{
		plugin.AIText(plugin.AIRoleUser, "How do I create a page?"),
	}}, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if tier, _ := json.Marshal(fake.got["serviceTier"]); string(tier) != `{"type":"flex"}` || streamed.Tier != "flex" {
		t.Errorf("streamed: serviceTier = %s, the response says %q", tier, streamed.Tier)
	}
}

func TestAStreamedAnswerComesInPieces(t *testing.T) {
	fake := &fakeBedrock{}
	p := configured(t, fake, nil)
	var pieces []string
	resp, err := p.Stream(context.Background(), plugin.AIRequest{Messages: []plugin.AIMessage{
		plugin.AIText(plugin.AIRoleSystem, "Help."),
		plugin.AIText(plugin.AIRoleUser, "Hello"),
		plugin.AIText(plugin.AIRoleAssistant, "How can I help?"),
		plugin.AIText(plugin.AIRoleUser, "How do I create a page?"),
		plugin.AIText(plugin.AIRoleUser, "Quickly, please."),
	}}, func(delta string) error {
		pieces = append(pieces, delta)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(pieces, "|") != "Click |**New |page**." || resp.Usage != (plugin.AIUsage{Input: 40, Output: 7}) {
		t.Errorf("pieces %q, response %+v", pieces, resp)
	}
	if fake.path != "/model/eu.amazon.nova-pro-v1%3A0/converse-stream" {
		t.Errorf("path = %s", fake.path)
	}
	messages := fake.got["messages"].([]any)
	if len(messages) != 3 || len(messages[2].(map[string]any)["content"].([]any)) != 2 {
		t.Errorf("the messages take turns, two of the user in a row are one: %v", messages)
	}
}

func TestTheErrorsOfBedrockAreSaid(t *testing.T) {
	fake := &fakeBedrock{}
	p := configured(t, fake, map[string]string{"BEDROCK_MODEL": "denied"})
	_, err := p.Complete(context.Background(), plugin.AIRequest{Messages: []plugin.AIMessage{plugin.AIText(plugin.AIRoleUser, "Hello")}})
	if err == nil || err.Error() != "AccessDeniedException: You don't have access to the model with the specified model ID." {
		t.Errorf("error = %v", err)
	}
	if _, err := p.Complete(context.Background(), plugin.AIRequest{Messages: []plugin.AIMessage{
		{Role: plugin.AIRoleUser, Parts: []plugin.AIPart{{Image: &plugin.AIImage{MIME: "image/jpeg", Data: []byte("x")}}}},
	}}); err == nil || !strings.Contains(err.Error(), "BEDROCK_VISION_MODEL") {
		t.Errorf("an image without a model for images = %v", err)
	}
}

func TestTheSettingsAreChecked(t *testing.T) {
	signedIn(t)
	for _, env := range []map[string]string{
		{},
		{"BEDROCK_MODEL": "m", "BEDROCK_VISION": "yes"},
		{"BEDROCK_MODEL": "m", "BEDROCK_MAX_TOKENS": "many"},
		{"BEDROCK_MODEL": "m", "BEDROCK_SERVICE_TIER": "cheap"},
	} {
		if _, err := newProvider(context.Background(), func(key string) string { return env[key] }); err == nil {
			t.Errorf("%v was taken", env)
		}
	}
	t.Setenv("AWS_REGION", "")
	if _, err := newProvider(context.Background(), func(key string) string {
		return map[string]string{"BEDROCK_MODEL": "m"}[key]
	}); err == nil ||
		!strings.Contains(err.Error(), "region") {
		t.Errorf("without a region: %v", err)
	}
}

// As a plugin of the server, it signs in with what the environment of the server has for AWS, once pass_env passes it
// on; without that it sees none of it, and does not start.
func TestThePluginSignsInWithTheEnvironmentItIsGiven(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the plugin")
	}
	bin := filepath.Join(t.TempDir(), "camus-ai-bedrock")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/camus-cms/camus/cmd/camus-ai-bedrock").CombinedOutput(); err != nil {
		t.Fatalf("build the plugin: %v\n%s", err, out)
	}
	fake := &fakeBedrock{}
	api := httptest.NewServer(fake)
	defer api.Close()
	t.Setenv("HOME", t.TempDir()) // no ~/.aws of whoever runs the test
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIDFROMTHEPOD")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	t.Setenv("AWS_REGION", "eu-west-1")
	env := map[string]string{"BEDROCK_MODEL": "eu.amazon.nova-pro-v1:0", "BEDROCK_ENDPOINT": api.URL}
	// Where the system holds the plugin in a sandbox (Linux), it reaches the fake Bedrock on this computer only as an
	// administrator lets it reach an endpoint in the cluster: by sandbox.network.
	sandbox := config.PluginSandbox{Network: []string{strings.TrimPrefix(api.URL, "http://")}}
	host, err := plugins.New(map[string]config.Plugin{
		"closed": {Exec: bin, Env: env, Sandbox: sandbox},
		"open":   {Exec: bin, Env: env, PassEnv: []string{"AWS_*"}, Sandbox: sandbox},
	}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	closed, err := host.AI("closed")
	if err != nil {
		t.Fatal(err)
	}
	open, err := host.AI("open")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go host.Run(ctx)
	for deadline := time.Now().Add(20 * time.Second); open.Info().Model == "" && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}

	request := plugin.AIRequest{Messages: []plugin.AIMessage{plugin.AIText(plugin.AIRoleUser, "Hello")}}
	if _, err := closed.Complete(ctx, request); err == nil || closed.Info().Model != "" {
		t.Errorf("without pass_env the plugin knows no region and does not start: %v", err)
	}
	if info := open.Info(); info.Name != "bedrock" || info.Model != env["BEDROCK_MODEL"] || info.Vision {
		t.Errorf("info = %+v", info)
	}
	resp, err := open.Complete(ctx, request)
	if err != nil || resp.Text != "A dog in the snow" {
		t.Fatalf("complete = %+v, %v", resp, err)
	}
	if auth := fake.header.Get("Authorization"); !strings.Contains(auth, "Credential=AKIDFROMTHEPOD/") ||
		!strings.Contains(auth, "/eu-west-1/bedrock/") {
		t.Errorf("Authorization = %s", auth)
	}
}
