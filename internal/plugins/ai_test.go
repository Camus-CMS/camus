package plugins

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/plugin"
)

// aiHost runs the plugins served by handlers (written with package plugin) at addresses of their own, until the test
// ends, and has told their manifests.
func aiHost(t *testing.T, served map[string]*plugin.Plugin, timeout string) *Host {
	t.Helper()
	cfgs := map[string]config.Plugin{}
	for name, served := range served {
		srv := httptest.NewServer(served.Handler(""))
		t.Cleanup(srv.Close)
		cfgs[name] = config.Plugin{URL: srv.URL, Timeout: timeout}
	}
	host, err := New(cfgs, nil, quiet)
	if err != nil {
		t.Fatal(err)
	}
	return host
}

// run runs the host until the test ends, once it has told the manifests.
func run(t *testing.T, host *Host) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	running.Go(func() { host.Run(ctx) })
	t.Cleanup(func() {
		cancel()
		running.Wait()
	})
	host.Ready(ctx, 10*time.Second)
}

// The AI service asks the plugin the configuration names: what it says of itself comes from its manifest, a request
// is answered whole or piece by piece, and the timeout of the plugin does not bound it (a model may take minutes).
func TestTheAIServiceAsksItsPlugin(t *testing.T) {
	var got plugin.AIRequest
	model := &plugin.Plugin{
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "model", Version: "1", Title: "Model",
			AI: &plugin.AIProvider{Model: "m-1", Vision: true},
		},
		AIComplete: func(_ context.Context, req plugin.AIRequest) (plugin.AIResponse, error) {
			got = req
			time.Sleep(300 * time.Millisecond) // longer than the timeout of the plugin
			return plugin.AIResponse{Text: "Hello, " + req.Messages[0].Parts[0].Text, Model: "m-1",
				Usage: plugin.AIUsage{Input: 3, Output: 2}}, nil
		},
		AIStream: func(_ context.Context, req plugin.AIRequest, emit func(string) error) (plugin.AIResponse, error) {
			for _, piece := range []string{"Click ", "**New page**", "."} {
				if err := emit(piece); err != nil {
					return plugin.AIResponse{}, err
				}
			}
			if req.Messages[0].Parts[0].Text == "fail" {
				return plugin.AIResponse{}, errors.New("the model went away")
			}
			return plugin.AIResponse{Model: "m-1", Calls: []plugin.AICall{{ID: "c1", Name: "read_page",
				Arguments: []byte(`{"path":"/"}`)}}}, nil
		},
	}
	host := aiHost(t, map[string]*plugin.Plugin{"model": model}, "100ms")
	provider, err := host.AI("model")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.AI("other"); err == nil {
		t.Error("a plugin that is not configured is made the provider")
	}
	if provider.Info() != (ai.Info{}) {
		t.Errorf("before the manifest: %+v", provider.Info())
	}
	run(t, host)
	if !host.Plugin("model").AI() {
		t.Error("the plugin does not say it is the provider")
	}
	if info := provider.Info(); info != (ai.Info{Name: "model", Model: "m-1", Vision: true}) {
		t.Errorf("info: %+v", info)
	}
	ctx := context.Background()
	image := &plugin.AIImage{MIME: "image/jpeg", Data: []byte{0xff, 0xd8, 0}}
	resp, err := provider.Complete(ctx, plugin.AIRequest{Messages: []plugin.AIMessage{
		{Role: plugin.AIRoleUser, Parts: []plugin.AIPart{{Text: "Ada"}, {Image: image}}},
	}})
	if err != nil || resp.Text != "Hello, Ada" || resp.Usage.Output != 2 {
		t.Fatalf("complete: %+v %v", resp, err)
	}
	if !got.HasImage() || string(got.Messages[0].Parts[1].Image.Data) != string(image.Data) {
		t.Errorf("the plugin got %+v", got)
	}

	var pieces []string
	collect := func(delta string) error {
		pieces = append(pieces, delta)
		return nil
	}
	ask := plugin.AIRequest{Messages: []plugin.AIMessage{plugin.AIText(plugin.AIRoleUser, "How?")}}
	resp, err = provider.Stream(ctx, ask, collect)
	if err != nil || strings.Join(pieces, "|") != "Click |**New page**|." || resp.Text != "" ||
		len(resp.Calls) != 1 || string(resp.Calls[0].Arguments) != `{"path":"/"}` {
		t.Fatalf("stream: %q %+v %v", pieces, resp, err)
	}
	// an error after the first pieces ends the answer
	pieces = nil
	if _, err := provider.Stream(ctx, plugin.AIRequest{Messages: []plugin.AIMessage{
		plugin.AIText(plugin.AIRoleUser, "fail"),
	}}, collect); err == nil || !strings.Contains(err.Error(), "the model went away") || len(pieces) != 3 {
		t.Errorf("a stream that fails: %q %v", pieces, err)
	}
	// a piece the server cannot take ends it as well
	refused := errors.New("the editor left")
	if _, err := provider.Stream(ctx, ask, func(string) error { return refused }); !errors.Is(err, refused) {
		t.Errorf("a piece refused: %v", err)
	}
}

// A plugin that answers only whole sends its answer as one piece when the server asks for it piece by piece; one that
// fails says why; and a plugin whose manifest makes it no provider gets no request.
func TestAPluginThatIsNoProviderGetsNoRequest(t *testing.T) {
	whole := &plugin.Plugin{
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "whole", Version: "1", Title: "Whole", AI: &plugin.AIProvider{Model: "w"},
		},
		AIComplete: func(_ context.Context, req plugin.AIRequest) (plugin.AIResponse, error) {
			if req.JSON {
				return plugin.AIResponse{}, plugin.Permanent(errors.New("no JSON here"))
			}
			return plugin.AIResponse{Text: "All at once.", Model: "w"}, nil
		},
	}
	asked := false
	other := &plugin.Plugin{
		Manifest: plugin.Manifest{API: plugin.APIVersion, ID: "other", Version: "1", Title: "Other"},
		AIComplete: func(context.Context, plugin.AIRequest) (plugin.AIResponse, error) {
			asked = true
			return plugin.AIResponse{}, nil
		},
	}
	host := aiHost(t, map[string]*plugin.Plugin{"whole": whole, "other": other}, "")
	wholeProvider, err := host.AI("whole")
	if err != nil {
		t.Fatal(err)
	}
	otherProvider, err := host.AI("other")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := wholeProvider.Complete(ctx, plugin.AIRequest{}); err == nil ||
		!strings.Contains(err.Error(), "has not told what it is") {
		t.Errorf("before the manifest: %v", err)
	}
	run(t, host)
	ask := plugin.AIRequest{Messages: []plugin.AIMessage{plugin.AIText(plugin.AIRoleUser, "Hi")}}
	var pieces []string
	resp, err := wholeProvider.Stream(ctx, ask, func(delta string) error {
		pieces = append(pieces, delta)
		return nil
	})
	if err != nil || len(pieces) != 1 || pieces[0] != "All at once." || resp.Model != "w" {
		t.Errorf("a plugin without a stream: %q %+v %v", pieces, resp, err)
	}
	ask.JSON = true
	if _, err := wholeProvider.Complete(ctx, ask); err == nil || !strings.Contains(err.Error(), "422: no JSON here") {
		t.Errorf("an error of the plugin: %v", err)
	}
	if _, err := wholeProvider.Stream(ctx, ask, func(string) error { return nil }); err == nil ||
		!strings.Contains(err.Error(), "no JSON here") {
		t.Errorf("an error of the plugin before the first piece: %v", err)
	}
	if otherProvider.Info() != (ai.Info{}) {
		t.Errorf("a plugin that is no provider: %+v", otherProvider.Info())
	}
	if _, err := otherProvider.Complete(ctx, ask); !errors.Is(err, errNoProvider) || asked {
		t.Errorf("a plugin that is no provider was asked: %v", err)
	}
}
