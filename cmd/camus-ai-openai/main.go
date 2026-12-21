// Command camus-ai-openai is a plugin of Camus (see package github.com/camus-cms/camus/plugin) that is the provider of
// the AI service of the editorial server: it answers the requests of the AI assistance through the chat completions of
// the API of OpenAI, which OpenAI itself offers and every service that copies it: Ollama, vLLM, LM Studio, LiteLLM and
// others. The tools of a request (plugin.AIRequest.Tools) go to the API as functions, which a model that calls tools
// calls. The configuration of the server names it as its provider (ai.plugin).
//
// The environment of the plugin:
//
//	OPENAI_MODEL             the model for texts (required)
//	OPENAI_BASE_URL          the address of the API (default https://api.openai.com/v1; Ollama:
//	                         http://localhost:11434/v1)
//	OPENAI_API_KEY           the key of the API (Ollama needs none; pass it on from the server with pass_env)
//	OPENAI_VISION_MODEL      the model for images; without it the model for texts looks at them where OPENAI_VISION
//	                         is true
//	OPENAI_VISION            true: the model for texts can look at images
//	OPENAI_REASONING_EFFORT  how long a model that thinks before it answers may think (none, low, medium, high)
//	OPENAI_TIMEOUT           how long a request may take (default 5m)
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// version is the version of the plugin.
const version = "1.0.0"

func main() {
	conf, err := configure(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "camus-ai-openai:", err)
		os.Exit(2)
	}
	plugin.Serve(newProvider(conf).plugin())
}

// settings are what the environment says.
type settings struct {
	baseURL, model, visionModel, apiKey, reasoning string
	timeout                                        time.Duration
}

// defaultTimeout is how long a request may take where OPENAI_TIMEOUT does not say: a model that runs on the machine
// itself may need minutes.
const defaultTimeout = 5 * time.Minute

// configure reads the settings from the environment (getenv).
func configure(getenv func(string) string) (settings, error) {
	conf := settings{
		baseURL:   strings.TrimRight(strings.TrimSpace(getenv("OPENAI_BASE_URL")), "/"),
		model:     strings.TrimSpace(getenv("OPENAI_MODEL")),
		apiKey:    strings.TrimSpace(getenv("OPENAI_API_KEY")),
		reasoning: strings.TrimSpace(getenv("OPENAI_REASONING_EFFORT")),
		timeout:   defaultTimeout,
	}
	if conf.baseURL == "" {
		conf.baseURL = "https://api.openai.com/v1"
	}
	if u, err := url.Parse(conf.baseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return settings{}, fmt.Errorf("OPENAI_BASE_URL: %q is no http(s) address", conf.baseURL)
	}
	if conf.model == "" {
		return settings{}, errors.New("OPENAI_MODEL: which model answers? (say OPENAI_MODEL=…)")
	}
	switch vision := strings.TrimSpace(getenv("OPENAI_VISION")); {
	case getenv("OPENAI_VISION_MODEL") != "":
		conf.visionModel = strings.TrimSpace(getenv("OPENAI_VISION_MODEL"))
	case vision == "true":
		conf.visionModel = conf.model
	case vision != "" && vision != "false":
		return settings{}, fmt.Errorf("OPENAI_VISION: %q is neither true nor false", vision)
	}
	if text := strings.TrimSpace(getenv("OPENAI_TIMEOUT")); text != "" {
		d, err := time.ParseDuration(text)
		if err != nil || d <= 0 {
			return settings{}, fmt.Errorf("OPENAI_TIMEOUT: %q is no duration", text)
		}
		conf.timeout = d
	}
	return conf, nil
}

type provider struct {
	conf   settings
	client *http.Client
}

func newProvider(conf settings) *provider {
	return &provider{conf: conf, client: &http.Client{Timeout: conf.timeout}}
}

// plugin is the plugin that answers with the provider.
func (p *provider) plugin() *plugin.Plugin {
	return &plugin.Plugin{
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "openai", Version: version, Title: "OpenAI API",
			Description: description,
			Network:     []string{plugin.HostOf(p.conf.baseURL)},
			AI:          &plugin.AIProvider{Model: p.conf.model, Vision: p.conf.visionModel != ""},
			Translations: map[string]map[string]string{"de": {
				description: "Die KI-Unterstützung über die API von OpenAI: OpenAI selbst, oder ein Dienst, der sie " +
					"nachbildet, wie Ollama, vLLM, LM Studio oder LiteLLM.",
			}},
		},
		AIComplete: func(ctx context.Context, req plugin.AIRequest) (plugin.AIResponse, error) {
			return value(p.Complete(ctx, req))
		},
		AIStream: func(ctx context.Context, req plugin.AIRequest, emit func(string) error) (plugin.AIResponse, error) {
			return value(p.Stream(ctx, req, emit))
		},
	}
}

// value is the response resp points to, as package plugin wants it.
func value(resp *plugin.AIResponse, err error) (plugin.AIResponse, error) {
	if err != nil {
		return plugin.AIResponse{}, err
	}
	return *resp, nil
}

const description = "The AI assistance through the API of OpenAI: OpenAI itself, or a service that copies it, such " +
	"as Ollama, vLLM, LM Studio or LiteLLM."

// The chat completion as the API has it.
type (
	chatRequest struct {
		Model           string         `json:"model"`
		Messages        []chatMessage  `json:"messages"`
		ResponseFormat  *chatFormat    `json:"response_format,omitempty"`
		Temperature     *float64       `json:"temperature,omitempty"`
		ReasoningEffort string         `json:"reasoning_effort,omitempty"`
		Stream          bool           `json:"stream"`
		StreamOptions   *streamOptions `json:"stream_options,omitempty"`
		Tools           []chatTool     `json:"tools,omitempty"`
	}
	chatTool struct {
		Type     string       `json:"type"` // function
		Function chatFunction `json:"function"`
	}
	chatFunction struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters"`
	}
	// chatToolCall is the call of a tool in a message of the model; in a streamed answer a piece of one, which Index
	// names.
	chatToolCall struct {
		Index    int    `json:"index"`
		ID       string `json:"id,omitempty"`
		Type     string `json:"type,omitempty"` // function
		Function struct {
			Name      string `json:"name,omitempty"`
			Arguments string `json:"arguments"` // the JSON of the arguments, as a text
		} `json:"function"`
	}
	streamOptions struct {
		IncludeUsage bool `json:"include_usage"`
	}
	chatFormat struct {
		Type string `json:"type"`
	}
	// chatMessage holds its content as a text, or as parts when it shows an image; a message of the model the calls of
	// tools, and one of the role tool the result of the call it names.
	chatMessage struct {
		Role       string         `json:"role"`
		Content    any            `json:"content"`
		ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
		ToolCallID string         `json:"tool_call_id,omitempty"`
	}
	chatPart struct {
		Type     string    `json:"type"`
		Text     string    `json:"text,omitempty"`
		ImageURL *imageURL `json:"image_url,omitempty"`
	}
	imageURL struct {
		URL string `json:"url"`
	}
	chatResponse struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   string         `json:"content"`
				ToolCalls []chatToolCall `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	apiError struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
)

// Complete answers a request with a chat completion.
func (p *provider) Complete(ctx context.Context, req plugin.AIRequest) (*plugin.AIResponse, error) {
	resp, err := p.post(ctx, req, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	var out chatResponse
	if err := json.Unmarshal(answer, &out); err != nil {
		return nil, fmt.Errorf("the answer cannot be read: %w", err)
	}
	if len(out.Choices) == 0 {
		return nil, errors.New("the answer holds no message")
	}
	choice := out.Choices[0]
	if choice.FinishReason == "length" {
		return nil, errLength
	}
	calls := &toolCalls{}
	for i, call := range choice.Message.ToolCalls {
		call.Index = i // whole, not in pieces: a service may give every call the index 0
		calls.add(call)
	}
	return &plugin.AIResponse{
		Text:  withoutThinking(choice.Message.Content),
		Calls: calls.done(),
		Model: out.Model,
		Usage: plugin.AIUsage{Input: out.Usage.PromptTokens, Output: out.Usage.CompletionTokens},
	}, nil
}

// toolCalls gathers the calls of tools of an answer: a streamed answer sends each in pieces, its ID and name first,
// then its arguments a piece at a time, all with the index of the call.
type toolCalls struct {
	order []int
	calls map[int]*plugin.AICall
}

func (t *toolCalls) add(piece chatToolCall) {
	if t.calls == nil {
		t.calls = map[int]*plugin.AICall{}
	}
	call := t.calls[piece.Index]
	if call == nil {
		call = &plugin.AICall{}
		t.calls[piece.Index] = call
		t.order = append(t.order, piece.Index)
	}
	if piece.ID != "" {
		call.ID = piece.ID
	}
	if piece.Function.Name != "" {
		call.Name = piece.Function.Name
	}
	call.Arguments = append(call.Arguments, piece.Function.Arguments...)
}

// done returns the calls in their order, each with an ID (a service that gives none gets one), and arguments that
// are JSON: none are {}, and what is no JSON is the text of it, which the tool then refuses as no object.
func (t *toolCalls) done() []plugin.AICall {
	out := make([]plugin.AICall, 0, len(t.order))
	for i, index := range t.order {
		call := *t.calls[index]
		if call.ID == "" {
			call.ID = fmt.Sprintf("call_%d", i+1)
		}
		switch arguments := strings.TrimSpace(string(call.Arguments)); {
		case arguments == "":
			call.Arguments = json.RawMessage("{}")
		case !json.Valid([]byte(arguments)):
			quoted, _ := json.Marshal(arguments)
			call.Arguments = quoted
		default:
			call.Arguments = json.RawMessage(arguments)
		}
		out = append(out, call)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

var errLength = errors.New("the answer was cut off: it is longer than the model may write")

// streamChunk is a server-sent event of a streamed chat completion.
type streamChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content   string         `json:"content"`
			ToolCalls []chatToolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Stream answers a request with a streamed chat completion, handing its text on as it comes.
func (p *provider) Stream(
	ctx context.Context, req plugin.AIRequest, emit func(delta string) error,
) (*plugin.AIResponse, error) {
	resp, err := p.post(ctx, req, true)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out := &plugin.AIResponse{}
	filter := &thinkFilter{emit: emit}
	calls := &toolCalls{}
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(make([]byte, 64<<10), 4<<20)
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data:")
		data = strings.TrimSpace(data)
		if !ok || data == "" {
			continue
		}
		if data == "[DONE]" {
			out.Calls = calls.done()
			return out, filter.flush()
		}
		var piece streamChunk
		if err := json.Unmarshal([]byte(data), &piece); err != nil {
			return nil, fmt.Errorf("the answer cannot be read: %w", err)
		}
		if piece.Model != "" {
			out.Model = piece.Model
		}
		if piece.Usage != nil {
			out.Usage = plugin.AIUsage{Input: piece.Usage.PromptTokens, Output: piece.Usage.CompletionTokens}
		}
		for _, choice := range piece.Choices {
			if choice.FinishReason == "length" {
				return nil, errLength
			}
			if err := filter.write(choice.Delta.Content); err != nil {
				return nil, err
			}
			for _, call := range choice.Delta.ToolCalls {
				calls.add(call)
			}
		}
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	out.Calls = calls.done()
	return out, filter.flush() // a service that ends without [DONE]
}

// post sends the request as a chat completion and returns the answer, once the service has taken the request.
func (p *provider) post(ctx context.Context, req plugin.AIRequest, stream bool) (*http.Response, error) {
	conf := p.conf
	body := chatRequest{
		Model: conf.model, Temperature: req.Temperature, ReasoningEffort: conf.reasoning, Stream: stream,
	}
	if stream {
		body.StreamOptions = &streamOptions{IncludeUsage: true}
	}
	if req.HasImage() {
		if conf.visionModel == "" {
			return nil, plugin.Permanent(errors.New("no model that can look at images is configured " +
				"(OPENAI_VISION_MODEL)"))
		}
		body.Model = conf.visionModel
	}
	if req.JSON {
		body.ResponseFormat = &chatFormat{Type: "json_object"}
	}
	for _, tool := range req.Tools {
		function := chatFunction{Name: tool.Name, Description: tool.Description, Parameters: tool.Schema}
		if len(function.Parameters) == 0 {
			function.Parameters = json.RawMessage(`{"type":"object"}`)
		}
		body.Tools = append(body.Tools, chatTool{Type: "function", Function: function})
	}
	for _, message := range req.Messages {
		body.Messages = append(body.Messages, chatMessagesOf(message)...)
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	endpoint := conf.baseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if conf.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+conf.apiKey)
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var e apiError
	if json.Unmarshal(answer, &e) == nil && e.Error.Message != "" {
		return nil, fmt.Errorf("%s: %s", resp.Status, e.Error.Message)
	}
	return nil, fmt.Errorf("%s", resp.Status)
}

// thinkFilter passes the pieces of a streamed answer on, without what a model that thinks aloud writes before it
// (see thinking).
type thinkFilter struct {
	emit    func(string) error
	pending string // the start of the answer, while it may still begin with <think>; the thinking so far
	state   int
}

// The states of a thinkFilter.
const (
	atStart   = iota // nothing passed on yet: it may begin with <think>
	inThought        // inside <think>…</think>
	afterward        // after </think>: the space before the answer is left out too
	answering
)

const thinkOpen, thinkClose = "<think>", "</think>"

const space = " \t\r\n"

func (f *thinkFilter) write(text string) error {
	switch f.state {
	case answering:
		if text == "" {
			return nil
		}
		return f.emit(text)
	case afterward:
		if text = strings.TrimLeft(text, space); text == "" {
			return nil
		}
		f.state = answering
		return f.emit(text)
	case inThought:
		f.pending += text
		_, after, found := strings.Cut(f.pending, thinkClose)
		if !found {
			return nil
		}
		f.state, f.pending = afterward, ""
		return f.write(after)
	}
	f.pending += text
	start := strings.TrimLeft(f.pending, space)
	switch {
	case strings.HasPrefix(start, thinkOpen):
		f.state, f.pending = inThought, ""
		return f.write(start[len(thinkOpen):])
	case strings.HasPrefix(thinkOpen, start):
		return nil // perhaps <think> yet
	}
	f.state, f.pending = afterward, ""
	return f.write(start)
}

// flush passes on what is held back at the end of the answer.
func (f *thinkFilter) flush() error {
	if f.state == atStart && f.pending != "" {
		f.state = answering
		return f.emit(strings.TrimLeft(f.pending, space))
	}
	return nil
}

// chatMessagesOf writes a message as the API has it: a text as a text, a message with an image as parts, the image as
// a data: address. A message of the model that calls tools has its text and the calls; the results of tools are a
// message each, and a failed call says so before what it says.
func chatMessagesOf(message plugin.AIMessage) []chatMessage {
	var calls []chatToolCall
	var results []chatMessage
	var text strings.Builder
	media := false
	for _, part := range message.Parts {
		switch {
		case part.Call != nil:
			call := chatToolCall{ID: part.Call.ID, Type: "function"}
			call.Function.Name, call.Function.Arguments = part.Call.Name, string(part.Call.Arguments)
			calls = append(calls, call)
		case part.Result != nil:
			content := part.Result.Text
			if part.Result.Error {
				content = "Error: " + content
			}
			results = append(results, chatMessage{Role: "tool", ToolCallID: part.Result.ID, Content: content})
		case part.Image != nil:
			media = true
		default:
			text.WriteString(part.Text)
		}
	}
	switch {
	case results != nil:
		return results
	case calls != nil:
		return []chatMessage{{Role: message.Role, Content: text.String(), ToolCalls: calls}}
	case !media:
		return []chatMessage{{Role: message.Role, Content: text.String()}}
	}
	parts := make([]chatPart, 0, len(message.Parts))
	for _, part := range message.Parts {
		if part.Image != nil {
			address := "data:" + part.Image.MIME + ";base64," + base64.StdEncoding.EncodeToString(part.Image.Data)
			parts = append(parts, chatPart{Type: "image_url", ImageURL: &imageURL{URL: address}})
			continue
		}
		parts = append(parts, chatPart{Type: "text", Text: part.Text})
	}
	return []chatMessage{{Role: message.Role, Content: parts}}
}

// thinking is what a model that thinks aloud (Qwen, DeepSeek) writes before its answer, when the service does not take
// it out itself.
var thinking = regexp.MustCompile(`(?s)^\s*<think>.*?</think>`)

func withoutThinking(text string) string {
	return strings.TrimSpace(thinking.ReplaceAllString(text, ""))
}
