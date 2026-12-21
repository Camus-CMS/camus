package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// A webhook: a place with an address that takes the pages sent to it. Each page that is sent, changed or withdrawn
// goes there in a POST as JSON (see delivery), with
//
//	Content-Type: application/json
//	X-Camus-Event: published | changed | withdrawn
//	X-Camus-Delivery: the ID of the event, the same when it comes again (Camus delivers at least once)
//	X-Camus-Signature: t=<seconds since 1970>,sha256=<hex>   where the profile names a secret: the HMAC-SHA256 of
//	                   "<t>.<body>" with the secret, so that the place can tell that it comes from here, and not late
//	Authorization: Bearer <token>   where the profile names a token
//
// An answer of 2xx takes it: the page is noted as sent, or as the answer says, where it is JSON with "state" (done,
// pending, rejected), "message" and "url" (where it is there). 429 and 5xx, and an error of the network, may go away:
// Camus sends it again later. 401, 403 and 404 fail (the profile is wrong), another 4xx is a refusal, with the message
// of the answer.

// delivery is what a webhook gets.
type delivery struct {
	ID      string            `json:"id"`
	Type    string            `json:"type"` // published, changed, withdrawn
	Time    time.Time         `json:"time"`
	Site    deliverySite      `json:"site"`
	Page    deliveryPage      `json:"page"`
	Channel map[string]string `json:"channel,omitempty"`
	JSONLD  map[string]any    `json:"jsonld,omitempty"`
}

type deliverySite struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
	URL   string `json:"url,omitempty"`
}

type deliveryPage struct {
	URL      string `json:"url"`
	Link     string `json:"link,omitempty"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Language string `json:"language,omitempty"`
}

// webhookAnswer is what a webhook may answer.
type webhookAnswer struct {
	State   string `json:"state"`
	Message string `json:"message"`
	URL     string `json:"url"`
}

// webhook is a channel that is a webhook.
type webhook struct {
	url    string
	secret string
	token  string
	http   *http.Client
	now    func() time.Time
}

func newWebhook(profile *Profile, env func(string) string) (*webhook, error) {
	hook := &webhook{url: profile.URL, http: &http.Client{Timeout: 30 * time.Second}, now: time.Now}
	if profile.SecretEnv != "" {
		if hook.secret = strings.TrimSpace(env(profile.SecretEnv)); hook.secret == "" {
			return nil, fmt.Errorf("the variable %s of the secret is not set (pass_env)", profile.SecretEnv)
		}
	}
	if profile.TokenEnv != "" {
		if hook.token = strings.TrimSpace(env(profile.TokenEnv)); hook.token == "" {
			return nil, fmt.Errorf("the variable %s of the token is not set (pass_env)", profile.TokenEnv)
		}
	}
	return hook, nil
}

// eventNames are the types of the events as a webhook gets them.
var eventNames = map[string]string{
	plugin.EventPagePublished: "published",
	plugin.EventPageChanged:   "changed",
	plugin.EventPageWithdrawn: "withdrawn",
}

// onPage sends the page to the webhook.
func (w *webhook) onPage(ctx context.Context, event plugin.Event, data plugin.PageEvent) (plugin.EventReply, error) {
	kind, ok := eventNames[event.Type]
	if !ok {
		return plugin.EventReply{}, nil
	}
	page := data.Page
	body, err := json.Marshal(delivery{
		ID: event.ID, Type: kind, Time: event.Time,
		Site: deliverySite{Name: data.Site.Name, Title: data.Site.Title, URL: data.Site.BaseURL},
		Page: deliveryPage{
			URL: page.URL, Link: page.Link, Type: page.Type, Title: page.Title, Language: page.Language,
		},
		Channel: page.Channel, JSONLD: page.JSONLD,
	})
	if err != nil {
		return plugin.EventReply{}, plugin.Permanent(err)
	}
	status, answer, raw, err := w.post(ctx, kind, event.ID, body)
	if err != nil {
		return plugin.EventReply{}, err // the network: again later
	}
	switch {
	case status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
		return plugin.EventReply{}, fmt.Errorf("the webhook answered %d: %s", status, raw)
	case status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusNotFound:
		return plugin.EventReply{Note: &plugin.Note{
			State: plugin.StateFailed, Text: cmp.Or(answer.Message, fmt.Sprintf("HTTP %d", status)),
		}}, nil
	case status >= http.StatusBadRequest:
		return plugin.EventReply{Note: &plugin.Note{
			State: plugin.StateRejected, Text: cmp.Or(answer.Message, fmt.Sprintf("HTTP %d", status)),
		}}, nil
	}
	if kind == "withdrawn" {
		return plugin.EventReply{Forget: true}, nil
	}
	note := &plugin.Note{State: plugin.StateDone, Text: cmp.Or(answer.Message, noteSent)}
	if slices.Contains([]string{plugin.StateDone, plugin.StatePending, plugin.StateRejected}, answer.State) {
		note.State = answer.State
	}
	if isWebAddress(answer.URL, true) {
		note.Link = answer.URL
	}
	return plugin.EventReply{Note: note}, nil
}

// post sends the body to the webhook, signed; it returns the status of the answer, what it says, and its first bytes.
func (w *webhook) post(ctx context.Context, kind, id string, body []byte) (int, webhookAnswer, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(body))
	if err != nil {
		return 0, webhookAnswer{}, "", plugin.Permanent(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "camus-channel/"+version)
	req.Header.Set("X-Camus-Event", kind)
	req.Header.Set("X-Camus-Delivery", id)
	if w.secret != "" {
		req.Header.Set("X-Camus-Signature", Sign(w.secret, w.now(), body))
	}
	if w.token != "" {
		req.Header.Set("Authorization", "Bearer "+w.token)
	}
	resp, err := w.http.Do(req)
	if err != nil {
		return 0, webhookAnswer{}, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var answer webhookAnswer
	_ = json.Unmarshal(raw, &answer)
	answer.Message = strings.TrimSpace(answer.Message)
	if len(answer.Message) > 500 {
		answer.Message = cut(answer.Message, 500)
	}
	return resp.StatusCode, answer, strings.TrimSpace(cut(string(raw), 200)), nil
}

// Sign is the value of X-Camus-Signature for a body sent at a time: "t=<seconds>,sha256=<hex>", the HMAC-SHA256 of
// "<seconds>.<body>" with the secret.
func Sign(secret string, at time.Time, body []byte) string {
	seconds := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(seconds + "."))
	mac.Write(body)
	return "t=" + seconds + ",sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Verify says whether a signature (X-Camus-Signature) is that of the body with the secret, made at most maxAge before
// now: what a webhook checks (see the example in docs/PLUGINS.md).
func Verify(secret, signature string, body []byte, now time.Time, maxAge time.Duration) error {
	var seconds, sum string
	for part := range strings.SplitSeq(signature, ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch key {
		case "t":
			seconds = value
		case "sha256":
			sum = value
		}
	}
	unix, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil || sum == "" {
		return errors.New("the signature is not t=…,sha256=…")
	}
	if age := now.Sub(time.Unix(unix, 0)); age > maxAge || age < -maxAge {
		return errors.New("the signature is too old")
	}
	want := Sign(secret, time.Unix(unix, 0), body)
	if !hmac.Equal([]byte(want), []byte("t="+seconds+",sha256="+sum)) {
		return errors.New("the signature does not match")
	}
	return nil
}
