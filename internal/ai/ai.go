// Package ai connects the editorial server to a service that writes and reads with a language model (see "AI
// assistance" in docs/AI.md): it translates the texts of a page in advance, writes and revises texts in the form and
// suggests descriptions and focal points of images. The service is reached through a provider: a plugin like any other
// (see package plugins), whose manifest says it answers the requests of the AI service (plugin.AIProvider), and which
// the configuration names (ai.plugin). cmd/camus-ai-openai is the one that comes with Camus for every service with the
// API of OpenAI (OpenAI itself, Ollama, vLLM, LM Studio and others), cmd/camus-ai-bedrock the one for Amazon Bedrock.
// A function can have a provider of its own (ai.functions), with a model that suits it. Nothing leaves the server
// unless the configuration names a plugin and a site asks for the function.
package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/plugin"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// The functions a site can ask for (site.Definition.AI).
const (
	Translate = "translate" // translate the texts of a page in advance, into a draft of its translation
	Write     = "write"     // write and revise texts in the form
	Describe  = "describe"  // suggest descriptions of images
	Focus     = "focus"     // suggest focal points of images
	// Help: the help assistant of the editorial UI (see package ai/help), which the configuration switches on (ai.help)
	// and which answers from the documents of Camus, knows the site as well: its types, its folders and the texts of
	// its pages.
	Help = "help"
	// Create: the help assistant makes a page of the site when an editor tells it to: it proposes the page, which the
	// editor creates with a click (see package ai/help).
	Create = "create"
	// Channels: for the channels of the site (see plugin.Channel), the service suggests the value of a field of a
	// channel for a page (plugin.Field.Suggest), and writes the texts of the sheet of a channel: one an entry asks for
	// (plugin.SheetEntry.Write), one longer than the form takes shorter (plugin.SheetEntry.Max), and one an editor
	// has revised in the sheet.
	Channels = "channels"
	// Tools: the help assistant works with the tools of the MCP server of the editorial server on the site (see
	// package ai/help): it reads and searches its pages, and changes them when the editor tells it to, each change
	// once the editor has allowed it. It needs a model that calls tools (see plugin.AIRequest.Tools).
	Tools = "tools"
)

// Seeing are the functions that show the service images: only a model that can look at them does them.
var Seeing = []string{Describe, Focus}

// Functions are the functions there are, in the order the UI shows them.
var Functions = []string{Translate, Write, Describe, Focus, Help, Create, Tools, Channels, Comments}

// Info is what a provider says about itself.
type Info struct {
	Name   string `json:"name"`   // of the provider: the ID of its plugin ("camus-ai-openai")
	Model  string `json:"model"`  // the model for texts
	Vision bool   `json:"vision"` // it can look at images (Seeing)
}

// Provider answers requests with a language model: a plugin that is the provider of the AI service (see
// plugin.AIProvider and package plugins).
type Provider interface {
	// Info is what the provider says of itself now (its plugin tells it with its manifest, which may change while the
	// server runs); Info{} while it has not told it.
	Info() Info
	Complete(ctx context.Context, req plugin.AIRequest) (*plugin.AIResponse, error)
	// Stream answers like Complete, handing the answer to emit piece by piece as the model writes it (the pieces
	// together are the text); the response it returns has no text, but the calls of tools. An error of emit ends the
	// answer.
	Stream(ctx context.Context, req plugin.AIRequest, emit func(delta string) error) (*plugin.AIResponse, error)
}

// ErrLimit means somebody has used up the requests of the day (Options.DailyLimit).
var ErrLimit = errors.New("you have used up today's requests to the AI service")

// ErrNoVision means a request shows an image to a provider that cannot look at one.
var ErrNoVision = errors.New("the AI service cannot look at images")

// ServiceError is a request the provider could not answer: the service was not there, refused it or gave an answer
// that is no use.
type ServiceError struct{ Err error }

func (e *ServiceError) Error() string { return "the AI service failed: " + e.Err.Error() }
func (e *ServiceError) Unwrap() error { return e.Err }

// Options configure a Service.
type Options struct {
	// DailyLimit is how many requests one person may make in a day (0: as many as they like).
	DailyLimit int
	// Timeout is how long a request may take, waiting for its turn included.
	Timeout time.Duration
	// Concurrency is how many requests run at the same time at each provider; the others wait for their turn.
	Concurrency int
	// Functions are the providers of single functions (Tools, Translate, …), where they are not the provider of the
	// others: a model that works well with tools for Tools, say, and a cheaper one for the rest.
	Functions map[string]Provider
	Log       *slog.Logger
}

// Use says who asks for what: for the daily limit and the log, which records every request (but none of its texts).
type Use struct {
	User     string
	Function string
	Site     string
	Path     string
}

// Service makes the requests of the editorial server: one at a time per slot, within the daily limit of each person,
// each recorded in the log.
type Service struct {
	provider Provider
	opts     Options
	slots    map[Provider]chan struct{} // of each provider: a service of its own, with its own capacity

	mu    sync.Mutex
	day   string
	count map[string]int // requests of the day by user
}

// DefaultTimeout is how long a request may take when the configuration does not say: a model that runs on the machine
// itself may need minutes.
const DefaultTimeout = 5 * time.Minute

// New returns the service that makes requests to the provider.
func New(provider Provider, opts Options) *Service {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 2
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	slots := map[Provider]chan struct{}{provider: make(chan struct{}, opts.Concurrency)}
	for _, other := range opts.Functions {
		if slots[other] == nil {
			slots[other] = make(chan struct{}, opts.Concurrency)
		}
	}
	return &Service{provider: provider, opts: opts, slots: slots, count: map[string]int{}}
}

// Info is what the provider of the functions without one of their own says about itself now.
func (s *Service) Info() Info { return s.provider.Info() }

// InfoOf is what the provider of function says about itself now: whether it can look at images, for Describe.
func (s *Service) InfoOf(function string) Info { return s.providerOf(function).Info() }

// Models are the models of the providers, that of the functions without one of their own first, each once.
func (s *Service) Models() []string {
	var models []string
	for _, function := range slices.Concat([]string{""}, Functions, ServerFunctions) {
		if model := s.InfoOf(function).Model; model != "" && !slices.Contains(models, model) {
			models = append(models, model)
		}
	}
	return models
}

// providerOf is the provider that answers the requests of function.
func (s *Service) providerOf(function string) Provider {
	if provider, ok := s.opts.Functions[function]; ok {
		return provider
	}
	return s.provider
}

// Timeout is how long a request may take.
func (s *Service) Timeout() time.Duration { return s.opts.Timeout }

// Complete asks the provider, counting the request against the daily limit of use.User.
func (s *Service) Complete(ctx context.Context, use Use, req plugin.AIRequest) (*plugin.AIResponse, error) {
	resp, err := s.run(ctx, use, req, func(ctx context.Context, provider Provider) (*plugin.AIResponse, error) {
		return provider.Complete(ctx, req)
	})
	if err != nil {
		return nil, err
	}
	resp.Text = strings.TrimSpace(resp.Text)
	return resp, nil
}

// Stream asks the provider like Complete, handing the answer to emit as it is written.
func (s *Service) Stream(
	ctx context.Context, use Use, req plugin.AIRequest, emit func(delta string) error,
) (*plugin.AIResponse, error) {
	return s.run(ctx, use, req, func(ctx context.Context, provider Provider) (*plugin.AIResponse, error) {
		return provider.Stream(ctx, req, emit)
	})
}

// run makes a request of the provider of its function: within the daily limit of use.User, in a slot of that
// provider, within the time a request may take, and recorded in the log.
func (s *Service) run(
	ctx context.Context, use Use, req plugin.AIRequest,
	call func(ctx context.Context, provider Provider) (*plugin.AIResponse, error),
) (_ *plugin.AIResponse, err error) {
	provider := s.providerOf(use.Function)
	info := provider.Info()
	if req.HasImage() && !info.Vision {
		return nil, ErrNoVision
	}
	function := attribute.String("camus.ai.function", use.Function)
	if err := s.take(use.User); err != nil {
		aiRequests.Add(ctx, 1, metric.WithAttributes(function, attribute.String("camus.ai.result", "limit")))
		return nil, err
	}
	ctx, span := tracer.Start(ctx, "ai "+use.Function, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(
		function, attribute.String("camus.ai.provider", info.Name), attribute.String("camus.site", use.Site),
	))
	ctx, cancel := context.WithTimeout(ctx, s.opts.Timeout)
	began := time.Now()
	defer func() {
		cancel()
		result := "ok"
		if err != nil {
			result = "failed"
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		aiRequests.Add(ctx, 1, metric.WithAttributes(function, attribute.String("camus.ai.result", result)))
		aiDuration.Record(ctx, time.Since(began).Seconds(), metric.WithAttributes(function))
		span.End()
	}()
	select {
	case s.slots[provider] <- struct{}{}:
	case <-ctx.Done():
		return nil, &ServiceError{Err: errors.New("no turn came within the time a request may take")}
	}
	defer func() { <-s.slots[provider] }()
	resp, err := call(ctx, provider)
	attrs := []any{
		"user", use.User, "function", use.Function, "site", use.Site, "path", use.Path,
		"took", time.Since(began).Round(time.Millisecond),
	}
	if err != nil {
		s.opts.Log.WarnContext(ctx, "AI request failed", append(attrs, "err", err)...)
		if ctx.Err() != nil {
			err = fmt.Errorf("no answer within %s", s.opts.Timeout)
		}
		return nil, &ServiceError{Err: err}
	}
	// the model and, where the service has tiers that cost differently, the tier that answered: what the tokens cost
	served := []attribute.KeyValue{function, attribute.String("camus.ai.model", resp.Model)}
	attrs = append(attrs, "model", resp.Model)
	if resp.Tier != "" {
		served = append(served, attribute.String("camus.ai.tier", resp.Tier))
		attrs = append(attrs, "tier", resp.Tier)
	}
	s.opts.Log.InfoContext(ctx, "AI request", append(attrs,
		"input_tokens", resp.Usage.Input, "output_tokens", resp.Usage.Output, "tool_calls", len(resp.Calls))...)
	span.SetAttributes(served[1:]...)
	span.SetAttributes(attribute.Int("camus.ai.tokens.input", resp.Usage.Input),
		attribute.Int("camus.ai.tokens.output", resp.Usage.Output))
	aiTokens.Add(ctx, int64(resp.Usage.Input), metric.WithAttributes(append(served,
		attribute.String("camus.ai.direction", "input"))...))
	aiTokens.Add(ctx, int64(resp.Usage.Output), metric.WithAttributes(append(served,
		attribute.String("camus.ai.direction", "output"))...))
	return resp, nil
}

// take counts a request of user, unless the user has used up the day's.
func (s *Service) take(user string) error {
	if s.opts.DailyLimit <= 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if today := time.Now().Format(time.DateOnly); today != s.day {
		s.day, s.count = today, map[string]int{}
	}
	if s.count[user] >= s.opts.DailyLimit {
		return ErrLimit
	}
	s.count[user]++
	return nil
}
