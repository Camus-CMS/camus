package plugins

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/transport"
	"github.com/camus-cms/camus/plugin"
)

// client reaches a plugin over HTTP: over TCP, or over a Unix socket.
type client struct {
	base    string // the address the paths are added to
	http    *http.Client
	token   string
	timeout time.Duration
}

// maxAnswer is the largest answer of a plugin that is read, maxRouteAnswer that to a request of a visitor (its body
// in base64, see plugin.RouteResponse).
const (
	maxAnswer      = 1 << 20
	maxRouteAnswer = 12 << 20
)

// newClient builds the client of a plugin at address (http://…, https://…, unix:/path).
func newClient(address, token string, timeout time.Duration) (*client, error) {
	parsed, err := config.PluginAddress(address)
	if err != nil {
		return nil, err
	}
	out := &client{token: token, timeout: timeout}
	toPlugin := transport.HTTP()
	if parsed.Scheme == "unix" {
		socket := parsed.Opaque + parsed.Path
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		toPlugin.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		}
		toPlugin.Proxy = nil
		out.base = "http://plugin"
	} else {
		out.base = strings.TrimRight(parsed.String(), "/")
	}
	out.http = &http.Client{
		Transport: toPlugin,
		// a plugin answers itself; following it elsewhere would take the token along
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return out, nil
}

// callError is an answer of a plugin that is no success.
type callError struct {
	Status  int
	Message string
}

func (e *callError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("the plugin answered %d %s", e.Status, http.StatusText(e.Status))
	}
	return fmt.Sprintf("the plugin answered %d: %s", e.Status, e.Message)
}

// permanent says whether the plugin will never take what it refused: an answer of 4xx, but for a request that took too
// long (408), one that came too early (425) and too many requests (429).
func permanent(err error) bool {
	var ce *callError
	if !errors.As(err, &ce) {
		return false
	}
	switch ce.Status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return false
	}
	return ce.Status >= 400 && ce.Status < 500
}

// errTooLarge says that the answer of a plugin is larger than it may be.
var errTooLarge = errors.New("the answer of the plugin is too large")

// call sends a request with the body in (nil: none) and reads the answer into out (nil: none is read), at most
// maxAnswer bytes of it.
func (c *client) call(ctx context.Context, method, path, contentType string, in, out any) error {
	return c.callLimited(ctx, method, path, contentType, in, out, maxAnswer)
}

// callLimited is call for an answer of at most limit bytes: a larger one is errTooLarge.
func (c *client) callLimited(
	ctx context.Context, method, path, contentType string, in, out any, limit int64,
) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	return c.exchange(ctx, method, path, contentType, in, out, limit)
}

// exchange is callLimited without the timeout of the plugin: ctx alone bounds how long it may take.
func (c *client) exchange(
	ctx context.Context, method, path, contentType string, in, out any, limit int64,
) error {
	resp, err := c.request(ctx, method, path, contentType, "application/json", in)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return errTooLarge
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return answerError(resp, data)
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("the answer of the plugin: %w", err)
	}
	return nil
}

// request sends a request with the body in (nil: none) and returns the answer, whatever its status.
func (c *client) request(
	ctx context.Context, method, path, contentType, accept string, in any,
) (*http.Response, error) {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", accept)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return c.http.Do(req)
}

// answerError is the error of an answer that is no success, data its body: what its ErrorBody says, or the text of a
// body that is no JSON.
func answerError(resp *http.Response, data []byte) error {
	var failed plugin.ErrorBody
	_ = json.Unmarshal(data, &failed)
	message := strings.TrimSpace(failed.Error)
	if message == "" && !strings.Contains(resp.Header.Get("Content-Type"), "json") {
		message = strings.TrimSpace(string(data))
	}
	return &callError{Status: resp.StatusCode, Message: truncate(message, 500)}
}

func (c *client) manifest(ctx context.Context) (*plugin.Manifest, error) {
	var m plugin.Manifest
	if err := c.call(ctx, http.MethodGet, plugin.PathManifest, "", nil, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (c *client) health(ctx context.Context) error {
	return c.call(ctx, http.MethodGet, plugin.PathHealth, "", nil, nil)
}

func (c *client) event(ctx context.Context, event plugin.Event) (plugin.EventReply, error) {
	var reply plugin.EventReply
	err := c.call(ctx, http.MethodPost, plugin.PathEvents, "application/cloudevents+json; charset=utf-8", event, &reply)
	return reply, err
}

func (c *client) action(ctx context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
	var result plugin.ActionResult
	err := c.call(ctx, http.MethodPost, plugin.PathActions+req.Action, "application/json", req, &result)
	return result, err
}

// check hands the plugin pages to check before they go live.
func (c *client) check(ctx context.Context, req plugin.CheckRequest) (plugin.CheckResult, error) {
	var result plugin.CheckResult
	err := c.call(ctx, http.MethodPost, plugin.PathChecks+req.Check, "application/json", req, &result)
	return result, err
}

// function calls a function; ctx bounds how long it may take.
func (c *client) function(ctx context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
	var result plugin.FunctionResult
	err := c.call(ctx, http.MethodPost, plugin.PathFunctions+req.Function, "application/json", req, &result)
	return result, err
}

// route hands the plugin the request of a visitor.
func (c *client) route(ctx context.Context, req plugin.RouteRequest) (plugin.RouteResponse, error) {
	var resp plugin.RouteResponse
	err := c.callLimited(ctx, http.MethodPost, plugin.PathRoutes, "application/json", req, &resp, maxRouteAnswer)
	return resp, err
}

// maxAIAnswer is the largest answer of a plugin to a request of the AI service, and the largest line of one it streams.
const maxAIAnswer = 16 << 20

// aiComplete hands the plugin a request of the AI service. ctx alone bounds how long it may take (ai.timeout), not the
// timeout of the plugin: a model on the machine itself may take minutes.
func (c *client) aiComplete(ctx context.Context, req plugin.AIRequest) (*plugin.AIResponse, error) {
	var resp plugin.AIResponse
	if err := c.exchange(ctx, http.MethodPost, plugin.PathAIComplete, "application/json", req, &resp,
		maxAIAnswer); err != nil {
		return nil, err
	}
	return &resp, nil
}

// errUnfinished is a streamed answer that ended before its last line.
var errUnfinished = errors.New("the plugin ended the answer before it was complete")

// aiStream hands the plugin a request of the AI service and emit the pieces of its answer as they come (see
// plugin.AIChunk), bounded by ctx alone like aiComplete.
func (c *client) aiStream(
	ctx context.Context, req plugin.AIRequest, emit func(delta string) error,
) (*plugin.AIResponse, error) {
	ctx, cancel := context.WithCancel(ctx) // ends the answer where emit refused a piece
	defer cancel()
	resp, err := c.request(ctx, http.MethodPost, plugin.PathAIStream, "application/json",
		plugin.ContentTypeNDJSON+", application/json", req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
		return nil, answerError(resp, data)
	}
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(make([]byte, 0, 64<<10), maxAIAnswer)
	for lines.Scan() {
		line := bytes.TrimSpace(lines.Bytes())
		if len(line) == 0 {
			continue
		}
		var chunk plugin.AIChunk
		if err := json.Unmarshal(line, &chunk); err != nil {
			return nil, fmt.Errorf("the answer of the plugin: %w", err)
		}
		switch {
		case chunk.Error != "":
			return nil, fmt.Errorf("the plugin failed: %s", truncate(chunk.Error, 500))
		case chunk.Response != nil:
			return chunk.Response, nil
		}
		if err := emit(chunk.Delta); err != nil {
			return nil, err
		}
	}
	if err := lines.Err(); errors.Is(err, bufio.ErrTooLong) {
		return nil, errTooLarge
	} else if err != nil {
		return nil, err
	}
	return nil, errUnfinished
}

// truncate shortens text to at most limit bytes, at the start of a character.
func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && text[limit]&0xC0 == 0x80 {
		limit--
	}
	return text[:limit] + "…"
}
