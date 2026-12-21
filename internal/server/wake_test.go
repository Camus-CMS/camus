package server_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// wakeAnswer is what the editorial server answers a wake.
type wakeAnswer struct {
	Next  *time.Time `json:"next"`
	Done  bool       `json:"done"`
	Loops []struct {
		Loop string    `json:"loop"`
		Next time.Time `json:"next"`
	} `json:"loops"`
}

// Something outside wakes the editorial server with the token of editorial.wake: the loops that work at times each do a
// round before it answers, and the answer says when the next work is due, here the release scheduled for later.
// Without the token the wake is refused; without editorial.wake, or with its variable not set, nothing answers there.
func TestSomethingOutsideWakesTheEditorialServer(t *testing.T) {
	env := newEnv(t)
	env.configure("editorial: {wake: {token_env: CAMUS_TEST_WAKE}}\n")
	if w := do(env.handler("editorial"), "POST", "/_camus/wake"); w.Code == http.StatusOK {
		t.Fatalf("without the variable nothing wakes the server: %d %s", w.Code, w.Body)
	}
	t.Setenv("CAMUS_TEST_WAKE", "a-token-to-wake")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Later"), asAnna)
	at := time.Now().Add(time.Hour).Truncate(time.Second)
	w := do(editorial, "POST", "/_camus/api/publish",
		`{"sites":["demo"],"message":"later","live_at":"`+at.Format(time.RFC3339)+`"}`, asAnna)
	if w.Code != 201 && w.Code != 202 {
		t.Fatalf("schedule: %d %s", w.Code, w.Body)
	}

	withToken := func(token string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	}
	if w := do(editorial, "POST", "/_camus/wake", withToken("a-wrong-token")); w.Code != http.StatusUnauthorized {
		t.Fatalf("a wrong token: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/wake", withToken("a-token-to-wake"))
	if w.Code != http.StatusOK {
		t.Fatalf("wake: %d %s", w.Code, w.Body)
	}
	var answer wakeAnswer
	decodeJSON(t, w, &answer)
	if !answer.Done || answer.Next == nil || !answer.Next.Equal(at) {
		t.Fatalf("done, and the next work due at %s: %s", at, w.Body)
	}
	found := false
	for _, loop := range answer.Loops {
		found = found || loop.Loop == "scheduled releases" && loop.Next.Equal(at)
	}
	if !found {
		t.Errorf("the loop of the scheduled releases is due at %s: %s", at, w.Body)
	}
}
