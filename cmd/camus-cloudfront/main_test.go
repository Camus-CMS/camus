package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"

	"github.com/camus-cms/camus/plugin"
)

// batch is an invalidation the fake API was asked for.
type batch struct {
	distribution, reference string
	items                   []string
}

// fakeAPI is the API of CloudFront as far as the plugin uses it: it keeps the invalidations it was asked for, or
// answers with an error.
type fakeAPI struct {
	mu      sync.Mutex
	batches []batch
	status  int    // what it answers instead (default 201)
	code    string // the code of the error then
}

func (f *fakeAPI) serve(t *testing.T) *cloudfront.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		distribution, ok := strings.CutPrefix(r.URL.Path, "/2020-05-31/distribution/")
		distribution, ok2 := strings.CutSuffix(distribution, "/invalidation")
		if !ok || !ok2 || r.Method != http.MethodPost ||
			!strings.Contains(r.Header.Get("Authorization"), "Credential=AKIDTEST/") {
			http.Error(w, "unexpected", http.StatusBadRequest)
			return
		}
		var body struct {
			CallerReference string   `xml:"CallerReference"`
			Quantity        int      `xml:"Paths>Quantity"`
			Items           []string `xml:"Paths>Items>Path"`
		}
		if err := xml.NewDecoder(r.Body).Decode(&body); err != nil || body.Quantity != len(body.Items) {
			http.Error(w, "a bad batch", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "text/xml")
		if f.status != 0 {
			w.WriteHeader(f.status)
			_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><ErrorResponse xmlns="http://cloudfront.amazonaws.com/doc/2020-05-31/">`+
				`<Error><Type>Sender</Type><Code>%s</Code><Message>not now</Message></Error><RequestId>r1</RequestId>`+
				`</ErrorResponse>`, f.code)
			return
		}
		f.batches = append(f.batches, batch{distribution, body.CallerReference, body.Items})
		w.Header().Set("Location", "https://cloudfront.amazonaws.com/2020-05-31/distribution/"+distribution+
			"/invalidation/I1")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><Invalidation xmlns="http://cloudfront.amazonaws.com/doc/2020-05-31/">`+
			`<Id>I%d</Id><Status>InProgress</Status><CreateTime>2026-11-05T10:00:00Z</CreateTime></Invalidation>`,
			len(f.batches))
	}))
	t.Cleanup(server.Close)
	return cloudfront.New(cloudfront.Options{
		Region: "us-east-1", BaseEndpoint: aws.String(server.URL), HTTPClient: server.Client(),
		Credentials: credentials.NewStaticCredentialsProvider("AKIDTEST", "secret", ""), Retryer: aws.NopRetryer{},
	})
}

func (f *fakeAPI) asked() []batch {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.batches)
}

func newTestPlugin(t *testing.T, api *fakeAPI) *plugin.Plugin {
	t.Helper()
	plug := newPlugin(api.serve(t), func() time.Time { return time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC) })
	plug.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	return plug
}

func event(t *testing.T, id string, sites ...plugin.SiteChanges) plugin.Event {
	t.Helper()
	data, err := json.Marshal(plugin.ReleaseLive{Release: "r2", Sites: sites})
	if err != nil {
		t.Fatal(err)
	}
	return plugin.Event{SpecVersion: "1.0", ID: id, Type: plugin.EventReleaseLive, Data: data}
}

var demo = plugin.Site{
	Name: "demo", BaseURL: "https://www.example.org", Tag: "camus-site-demo",
	Settings: map[string]string{"distribution_id": "E1DEMO"},
}

func TestInvalidateWhatChanged(t *testing.T) {
	api := &fakeAPI{}
	plug := newTestPlugin(t, api)
	changed := plugin.SiteChanges{
		Site: demo, Paths: []string{"/", "/news", "/news/a", "/news-archive", "/über uns", "/a~b"},
	}
	for range 2 { // the same event twice: the same reference, so CloudFront makes one invalidation of it
		if err := plug.OnEvent(context.Background(), event(t, "r2@x", changed)); err != nil {
			t.Fatal(err)
		}
	}
	got := api.asked()
	if len(got) != 2 || got[0].distribution != "E1DEMO" || got[0].reference != got[1].reference {
		t.Fatalf("invalidations: %+v", got)
	}
	// /news takes /news/a and /news-archive along; the home page goes by itself and its variants; ~ is cut off
	if want := []string{"/", "/?*", "/a*", "/news*", "/%C3%BCber%20uns*"}; !slices.Equal(got[0].items, want) {
		t.Fatalf("items: %v, want %v", got[0].items, want)
	}
	if other := reference("r3@x", "demo"); other == got[0].reference || reference("r2@x", "blog") == other {
		t.Fatal("another event or site has another reference")
	}
}

func TestInvalidateEverythingWhenMuchChanged(t *testing.T) {
	api := &fakeAPI{}
	plug := newTestPlugin(t, api)
	var many []string
	for i := range maxWildcards + 1 {
		many = append(many, fmt.Sprintf("/page-%c", 'a'+i)) // none a prefix of another
	}
	err := plug.OnEvent(context.Background(), event(t, "r2@x",
		plugin.SiteChanges{Site: demo, Everything: true},
		plugin.SiteChanges{
			Site:  plugin.Site{Name: "blog", Settings: map[string]string{"distribution_id": "E2"}},
			Paths: many,
		},
	))
	if err != nil {
		t.Fatal(err)
	}
	got := api.asked()
	if len(got) != 2 || !slices.Equal(got[0].items, []string{"/*"}) || !slices.Equal(got[1].items, []string{"/*"}) ||
		got[1].distribution != "E2" {
		t.Fatalf("invalidations: %+v", got)
	}
}

func TestInvalidateByTag(t *testing.T) {
	api := &fakeAPI{}
	plug := newTestPlugin(t, api)
	byTag := demo
	byTag.Settings = map[string]string{"distribution_id": "E1DEMO", "invalidate_by": "tags"}
	tooMany := make([]string, 0, maxTags+1)
	for i := range maxTags + 1 {
		tooMany = append(tooMany, fmt.Sprintf("camus-%012x", i))
	}
	err := plug.OnEvent(context.Background(), event(t, "r2@x",
		// a shared part: by tag no longer all of it
		plugin.SiteChanges{Site: byTag, Everything: true, Tags: []string{"camus-0123456789ab", "camus-site-demo-every"}},
	))
	if err != nil {
		t.Fatal(err)
	}
	for _, tags := range [][]string{{"camus-site-demo"}, tooMany} { // all of it, and more than is worth naming
		if err := plug.OnEvent(context.Background(), event(t, "r3@x", plugin.SiteChanges{Site: byTag, Tags: tags})); err != nil {
			t.Fatal(err)
		}
	}
	got := api.asked()
	if len(got) != 3 || !slices.Equal(got[0].items, []string{"#camus-0123456789ab", "#camus-site-demo-every"}) ||
		!slices.Equal(got[1].items, []string{"/*"}) || !slices.Equal(got[2].items, []string{"/*"}) {
		t.Fatalf("invalidations: %+v", got)
	}
}

func TestErrorsThatGoAwayAndThoseThatDoNot(t *testing.T) {
	busy := &fakeAPI{status: http.StatusBadRequest, code: "TooManyInvalidationsInProgress"}
	err := newTestPlugin(t, busy).OnEvent(context.Background(), event(t, "r2@x",
		plugin.SiteChanges{Site: demo, Paths: []string{"/a"}}))
	if err == nil || plugin.IsPermanent(err) || !strings.Contains(err.Error(), "TooManyInvalidationsInProgress") {
		t.Fatalf("too many invalidations: %v", err)
	}
	down := &fakeAPI{status: http.StatusServiceUnavailable, code: "ServiceUnavailable"}
	if err := newTestPlugin(t, down).OnEvent(context.Background(), event(t, "r2@x",
		plugin.SiteChanges{Site: demo, Paths: []string{"/a"}})); err == nil || plugin.IsPermanent(err) {
		t.Fatalf("the API is down: %v", err)
	}
	gone := &fakeAPI{status: http.StatusNotFound, code: "NoSuchDistribution"}
	if err := newTestPlugin(t, gone).OnEvent(context.Background(), event(t, "r2@x",
		plugin.SiteChanges{Site: demo, Paths: []string{"/a"}})); !plugin.IsPermanent(err) {
		t.Fatalf("no such distribution: %v", err)
	}
	none := plugin.Site{Name: "demo", Settings: map[string]string{}}
	if err := newTestPlugin(t, &fakeAPI{}).OnEvent(context.Background(), event(t, "r2@x",
		plugin.SiteChanges{Site: none, Paths: []string{"/a"}})); !plugin.IsPermanent(err) {
		t.Fatalf("no distribution: %v", err)
	}
}

func TestActions(t *testing.T) {
	api := &fakeAPI{}
	handler := newTestPlugin(t, api).Handler("")
	call := func(action string, params map[string]string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(plugin.ActionRequest{Action: action, Site: demo, Params: params})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, plugin.PathActions+action,
			strings.NewReader(string(body))))
		return w
	}
	w := call("invalidate-site", nil)
	var result plugin.ActionResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 ||
		result.Message != siteMessage || !strings.HasSuffix(result.Link, "/distributions/E1DEMO") {
		t.Fatalf("invalidate-site: %d %s", w.Code, w.Body)
	}
	if w := call("invalidate-paths", map[string]string{
		"paths": "/events\nhttps://www.example.org/news/a\n\n/img/*\n",
	}); w.Code != 200 {
		t.Fatalf("invalidate-paths: %d %s", w.Code, w.Body)
	}
	if w := call("invalidate-paths", map[string]string{"paths": "events"}); w.Code != 422 {
		t.Fatalf("invalidate-paths without a path: %d %s", w.Code, w.Body)
	}
	if w := call("invalidate-paths", map[string]string{
		"paths": strings.Repeat("/a\n", maxNamed+1),
	}); w.Code != 422 || !strings.Contains(w.Body.String(), "at most") {
		t.Fatalf("invalidate-paths with too many: %d %s", w.Code, w.Body)
	}
	got := api.asked()
	if len(got) != 2 || !slices.Equal(got[0].items, []string{"/*"}) ||
		!slices.Equal(got[1].items, []string{"/events*", "/img/*", "/news/a*"}) || got[0].reference == got[1].reference {
		t.Fatalf("invalidations: %+v", got)
	}
	// every text of the manifest has its German translation
	for _, text := range manifestTexts() {
		if manifest.Translations["de"][text] == "" {
			t.Errorf("no German for %q", text)
		}
	}
}

func manifestTexts() []string {
	texts := []string{manifest.Description, siteMessage, pagesMessage}
	for _, field := range manifest.Settings {
		texts = append(texts, field.Label, field.Help)
		texts = append(texts, field.Options...)
	}
	for _, action := range manifest.Actions {
		texts = append(texts, action.Label, action.Description, action.Confirm)
		for _, field := range action.Params {
			texts = append(texts, field.Label, field.Help)
		}
	}
	return slices.DeleteFunc(texts, func(s string) bool { return s == "" })
}
