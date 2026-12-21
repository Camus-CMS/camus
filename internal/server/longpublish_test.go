package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// writeTimeout stands in for the WriteTimeout of the server (30 seconds, see app.newHTTPServer), which no other answer
// of the tests here comes near.
const writeTimeout = 300 * time.Millisecond

// longPublishServer serves the editorial server of a site with many pages, whose publish takes longer than the server
// writes its other answers, as a large site or slow storage does: on a share in the network every publish took about
// 30 seconds, and the editor saw an error for a publish that went live.
func longPublishServer(t *testing.T) *httptest.Server {
	t.Helper()
	env := newEnv(t)
	if err := env.publishAll(); err != nil { // a publish of a site goes on from what is live
		t.Fatal(err)
	}
	for i := range 1500 {
		env.write(fmt.Sprintf("sites/demo/notes/note-%04d.yaml", i),
			fmt.Sprintf("type: page\ntitle: Note %d\nfields:\n  text: The note of number %d.\n", i, i))
	}
	server := httptest.NewUnstartedServer(env.handler("editorial"))
	server.Config.WriteTimeout = writeTimeout
	server.Start()
	t.Cleanup(server.Close)
	return server
}

// A publish keeps its answer however long it takes.
func TestALongPublishKeepsItsAnswer(t *testing.T) {
	server := longPublishServer(t)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/_camus/api/publish",
		strings.NewReader(`{"message":"All the notes"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "demo.test"
	request.Header.Set("Content-Type", "application/json")
	asEditor(request)
	began := time.Now()
	response, err := server.Client().Do(request)
	took := time.Since(began)
	if err != nil {
		t.Fatalf("a publish of %v lost its answer: %v", took.Round(time.Millisecond), err)
	}
	defer response.Body.Close()
	if took <= writeTimeout {
		t.Fatalf("the publish took %v, no longer than the server writes its answers: it shows nothing", took)
	}
	if response.StatusCode != http.StatusCreated {
		t.Errorf("a publish of %v: %d", took.Round(time.Millisecond), response.StatusCode)
	}
}

// An agent that publishes through the MCP server gets the answer of its tool however long the publish takes: the
// request of the tool gives the request of the agent its time.
func TestALongPublishOfAnAgentKeepsItsAnswer(t *testing.T) {
	server := longPublishServer(t)
	agent := mcpSessionAt(t, server.URL, asEditor, "")
	began := time.Now()
	published, text, failed := callTool(t, agent, "publish", map[string]any{
		"message": "All the notes", "sites": []string{"demo"},
	})
	took := time.Since(began)
	if took <= writeTimeout {
		t.Fatalf("the publish took %v, no longer than the server writes its answers: it shows nothing (%s)", took, text)
	}
	if failed || published["done"] != "published" {
		t.Errorf("a publish of %v: %s", took.Round(time.Millisecond), text)
	}
}
