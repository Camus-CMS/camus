package app

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// camus wake posts to the path of the wake with the token of the variable or the file, prints the answer and fails
// where the server refuses it, so that the timer of the platform tries again.
func TestTheWakeCommand(t *testing.T) {
	var got []string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "Bearer right-token" {
			http.Error(w, "the token of the wake is missing or wrong", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"next":null,"done":true,"loops":[]}` + "\n"))
	}))
	defer backend.Close()
	address := strings.Replace(backend.URL, "127.0.0.1", "localhost", 1)

	t.Setenv("CAMUS_WAKE_TOKEN", "right-token")
	var stdout, stderr bytes.Buffer
	if code := runWake([]string{address}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), `"done":true`) {
		t.Fatalf("exit %d, out %q, errors %q", code, stdout.String(), stderr.String())
	}
	if len(got) != 1 || got[0] != "POST /_camus/wake Bearer right-token" {
		t.Errorf("the server got %q", got)
	}

	// the path given stays; the token of a file
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("right-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = nil
	if code := runWake([]string{"-token-file", file, address + "/_camus/wake"}, &stdout, &stderr); code != 0 ||
		len(got) != 1 || !strings.HasPrefix(got[0], "POST /_camus/wake ") {
		t.Errorf("with the path and a file: exit %d, the server got %q, errors %q", code, got, stderr.String())
	}

	// a wrong token is an error with the answer of the server
	t.Setenv("OTHER_TOKEN", "wrong-token")
	stderr.Reset()
	if code := runWake([]string{"-token-env", "OTHER_TOKEN", address}, &stdout, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "401") || !strings.Contains(stderr.String(), "missing or wrong") {
		t.Errorf("with a wrong token: exit %d, errors %q", code, stderr.String())
	}

	// usage: no token, no address, the token over plain HTTP to another machine
	t.Setenv("CAMUS_WAKE_TOKEN", "")
	for _, args := range [][]string{
		{address}, {}, {"-token-file", file, "http://www.example.org"}, {"-token-file", file, "www.example.org"},
	} {
		got = nil
		if code := runWake(args, &stdout, &stderr); code != 2 || len(got) != 0 {
			t.Errorf("camus wake %q: exit %d, the server got %q", args, code, got)
		}
	}
}
