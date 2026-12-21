package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/ai/help"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/buildinfo"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The help assistant works with the tools of the MCP server (mcp.go, mcp_tools.go) where the site the editor works on
// asks for it (ai: [tools]): it connects to the server in the process, with the session of the editor, and the model
// calls the tools before it answers. The tools are bound to that site (mcpCall.only): what another site holds goes to
// the AI service only where that site asks for it. Every request a tool makes is the editor's, with their rights, in
// the journal and in the audit, which names the assistant as well (audit.AgentMerope).
//
// A tool that only reads runs at once. One that changes something waits for the editor: POST /_camus/api/ai/help
// answers, besides the lines of ai_help.go,
//
//	{"step": {"id", "tool", "arguments", "writes", "done", "error",    a tool that ran, and what it came to ("done":
//	          "declined"}}                                             what a publish did: published, submitted, …)
//	{"wait": {"id", "tool", "arguments", "steps": [plugin.AIMessage]}}       the tool that waits for the editor, then
//	                                                                   {"done": true}
//
// and the UI shows what the tool is to do. The editor's decision comes back with the same question and history, the
// steps the answer gave ("steps": what the assistant did with the tools since the question) and "decision": {"id",
// "run"}: the server runs the tool or tells the model that the editor did not allow it, and the model goes on. The
// steps come back as the UI got them; what they could make up runs with the editor's rights, as any request of theirs.

// Limits of the work with tools.
const (
	maxToolRounds = 12    // answers of the model with calls of tools, in one request
	maxSteps      = 64    // messages of calls and results a request brings along
	maxToolResult = 24000 // characters of the result of a tool the model is told
)

var errNoDecision = errors.New("the help assistant waits for no such decision")

// toolDecision is what the editor decided about the tool the assistant waits for: whether it may run.
type toolDecision struct {
	ID  string `json:"id"`
	Run bool   `json:"run"`
}

// assistantKey marks the context of the requests the tools of the help assistant make (see forAssistant).
type assistantKey struct{}

// forAssistant says whether a request is one of a tool of the help assistant, which the audit names (see actor).
func forAssistant(ctx context.Context) bool { return ctx.Value(assistantKey{}) != nil }

// helpTools are the tools of the MCP server the help assistant works with: a session of a client in the process.
type helpTools struct {
	session      *mcp.ClientSession
	server       *mcp.ServerSession
	byName       map[string]*mcp.Tool
	schemas      map[string]*jsonschema.Resolved // of the arguments of each tool
	offered      []plugin.AITool                 // as the model is told them
	instructions string                          // of the server
}

// connectTools connects the help assistant to the MCP server, with the credentials of the request r of the editor,
// its tools bound to the site the editor works on; w is the answer to r, which a tool may give more time (a publish).
func (a *API) connectTools(
	ctx context.Context, w http.ResponseWriter, r *http.Request, who *authz.Principal, contentSite *site.Site,
) (*helpTools, error) {
	call := &mcpCall{
		api: a, mux: a.routes, outer: r.WithContext(context.WithValue(r.Context(), assistantKey{}, true)),
		answer: http.NewResponseController(w), ctx: ctx, who: who, only: contentSite,
	}
	serverEnd, clientEnd := mcp.NewInMemoryTransports()
	server, err := a.mcpServer(call).Connect(ctx, serverEnd, nil)
	if err != nil {
		return nil, fmt.Errorf("the MCP server: %w", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "merope", Title: "Merope", Version: buildinfo.Release}, nil)
	session, err := client.Connect(ctx, clientEnd, nil)
	if err != nil {
		_ = server.Close()
		return nil, fmt.Errorf("connect to the MCP server: %w", err)
	}
	tools := &helpTools{
		session: session, server: server, byName: map[string]*mcp.Tool{}, schemas: map[string]*jsonschema.Resolved{},
	}
	if result := session.InitializeResult(); result != nil {
		tools.instructions = result.Instructions
	}
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			tools.close()
			return nil, fmt.Errorf("the tools of the MCP server: %w", err)
		}
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			tools.close()
			return nil, err
		}
		tools.byName[tool.Name] = tool
		var arguments jsonschema.Schema
		if json.Unmarshal(schema, &arguments) == nil {
			if resolved, err := arguments.Resolve(nil); err == nil {
				tools.schemas[tool.Name] = resolved
			}
		}
		offered := plugin.AITool{Name: tool.Name, Description: tool.Description, Schema: schema}
		tools.offered = append(tools.offered, offered)
	}
	return tools, nil
}

func (t *helpTools) close() {
	_ = t.session.Close()
	_ = t.server.Close()
}

// waits says whether a call waits for the editor: a tool that changes something, but for a dry run of one that takes
// it (publish, delete, move, copy), which only says what would happen. A call the tool cannot take (see check) does
// not wait: it fails, and the model is told why, so that the editor is not asked to allow what cannot run.
func (t *helpTools) waits(call plugin.AICall) bool {
	tool := t.byName[call.Name]
	if _, err := t.check(call); err != nil || tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
		return false
	}
	var arguments struct {
		DryRun bool `json:"dry_run"`
	}
	return !takesDryRun(tool) || json.Unmarshal(call.Arguments, &arguments) != nil || !arguments.DryRun
}

// takesDryRun says whether the arguments of a tool have dry_run.
func takesDryRun(tool *mcp.Tool) bool {
	data, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return false
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	return json.Unmarshal(data, &schema) == nil && schema.Properties["dry_run"] != nil
}

// writes says whether a tool changes something (see waits).
func (t *helpTools) writes(name string) bool {
	tool := t.byName[name]
	return tool != nil && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint)
}

// check returns the arguments of a call, or why its tool cannot take them: a tool the server does not have, or
// arguments its schema does not allow (as the MCP server would answer, before anything runs).
func (t *helpTools) check(call plugin.AICall) (map[string]any, error) {
	if t.byName[call.Name] == nil {
		names := make([]string, 0, len(t.offered))
		for _, tool := range t.offered {
			names = append(names, tool.Name)
		}
		return nil, fmt.Errorf("there is no tool %q; the tools: %s", call.Name, strings.Join(names, ", "))
	}
	var arguments map[string]any
	if err := json.Unmarshal(call.Arguments, &arguments); err != nil || arguments == nil {
		return nil, errors.New("the arguments are no JSON object")
	}
	if schema := t.schemas[call.Name]; schema != nil {
		if err := schema.Validate(arguments); err != nil {
			return nil, fmt.Errorf("validating \"arguments\": %w", err)
		}
	}
	return arguments, nil
}

// run calls a tool, and returns what it came to as the model is told it: what the tool answered, or why it failed.
func (t *helpTools) run(ctx context.Context, call plugin.AICall) plugin.AIResult {
	failed := func(text string) plugin.AIResult { return plugin.AIResult{ID: call.ID, Text: text, Error: true} }
	arguments, err := t.check(call)
	if err != nil {
		return failed(err.Error())
	}
	result, err := t.session.CallTool(ctx, &mcp.CallToolParams{Name: call.Name, Arguments: arguments})
	if err != nil {
		return failed(err.Error())
	}
	var text strings.Builder
	for _, content := range result.Content {
		if piece, ok := content.(*mcp.TextContent); ok {
			if text.Len() > 0 {
				text.WriteString("\n")
			}
			text.WriteString(piece.Text)
		}
	}
	return plugin.AIResult{ID: call.ID, Text: clipResult(text.String()), Error: result.IsError}
}

// clipResult cuts the result of a tool to maxToolResult characters, saying so.
func clipResult(text string) string {
	if utf8.RuneCountInString(text) <= maxToolResult {
		return text
	}
	return string([]rune(text)[:maxToolResult]) + "\n… (cut off: ask for less, say with a limit or a folder)"
}

// checkSteps checks the steps a request brings along (see the top of the file): calls of the model, each message of
// them followed by one of their results, no more than maxSteps, and nothing else.
func checkSteps(steps []plugin.AIMessage) error {
	if len(steps) > maxSteps {
		return fmt.Errorf("at most %d steps", maxSteps)
	}
	for i, message := range steps {
		want := plugin.AIRoleAssistant
		if i%2 == 1 {
			want = plugin.AIRoleTool
		}
		if message.Role != want {
			return errors.New("the steps take turns: the calls of the assistant, then their results")
		}
		for _, part := range message.Parts {
			ok := part.Image == nil && (want == plugin.AIRoleAssistant && part.Result == nil ||
				want == plugin.AIRoleTool && part.Call == nil && part.Text == "" && part.Result != nil)
			if !ok {
				return errors.New("a step holds what it cannot")
			}
		}
	}
	return nil
}

// pendingCalls are the calls of the last message of the model in steps that have no result yet, in their order.
func pendingCalls(steps []plugin.AIMessage) []plugin.AICall {
	last := len(steps) - 1
	if last >= 0 && steps[last].Role == plugin.AIRoleTool {
		last--
	}
	if last < 0 {
		return nil
	}
	answered := map[string]bool{}
	if last+1 < len(steps) {
		for _, part := range steps[last+1].Parts {
			answered[part.Result.ID] = true
		}
	}
	var out []plugin.AICall
	for _, part := range steps[last].Parts {
		if part.Call != nil && !answered[part.Call.ID] {
			out = append(out, *part.Call)
		}
	}
	return out
}

// withResult adds the result of a call of the last message of the model to steps.
func withResult(steps []plugin.AIMessage, result plugin.AIResult) []plugin.AIMessage {
	if last := len(steps) - 1; last >= 0 && steps[last].Role == plugin.AIRoleTool {
		steps[last].Parts = append(steps[last].Parts, plugin.AIPart{Result: &result})
		return steps
	}
	return append(steps, plugin.AIMessage{Role: plugin.AIRoleTool, Parts: []plugin.AIPart{{Result: &result}}})
}

// toolStep is a line of the answer about a tool that ran (see the top of the file).
type toolStep struct {
	ID        string          `json:"id"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Writes    bool            `json:"writes,omitempty"`
	// Done is what the answer of the tool says it did, where it says that ("done" of a publish: published, submitted,
	// scheduled or checked).
	Done     string `json:"done,omitempty"`
	Error    string `json:"error,omitempty"`
	Declined bool   `json:"declined,omitempty"`
}

// toolWait is the line of the answer about the tool that waits for the editor.
type toolWait struct {
	ID        string             `json:"id"`
	Tool      string             `json:"tool"`
	Arguments json.RawMessage    `json:"arguments"`
	Steps     []plugin.AIMessage `json:"steps"`
}

// answerWithTools answers a question of an editor with the tools of the MCP server (see the top of the file), on the
// lines of lines.
func (a *API) answerWithTools(
	w http.ResponseWriter, r *http.Request, who *authz.Principal, contentSite *site.Site, in helpRequest,
	question help.Question, sections []help.Section, lines *helpLines,
) {
	ctx := r.Context()
	steps := in.Steps
	if err := checkSteps(steps); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("steps: %w", err))
		return
	}
	var pending []plugin.AICall
	if in.Decision != nil {
		if pending = pendingCalls(steps); len(pending) == 0 || pending[0].ID != in.Decision.ID {
			writeErr(w, http.StatusConflict, errNoDecision)
			return
		}
	}
	tools, err := a.connectTools(ctx, w, r, who, contentSite)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer tools.close()
	question.Tools = &help.Tools{Site: contentSite.Name, Root: contentSite.Root, Instructions: tools.instructions}
	messages := help.Messages(question, sections)
	ran := func(call plugin.AICall, result plugin.AIResult, declined bool) error {
		steps = withResult(steps, result)
		step := toolStep{
			ID: call.ID, Tool: call.Name, Arguments: call.Arguments, Writes: tools.writes(call.Name),
			Declined: declined,
		}
		var answer struct {
			Done any `json:"done"`
		}
		switch {
		case result.Error && !declined:
			step.Error = result.Text
		case !result.Error && json.Unmarshal([]byte(result.Text), &answer) == nil:
			step.Done, _ = answer.Done.(string)
		}
		return lines.send(map[string]any{"step": step})
	}
	if in.Decision != nil {
		call := pending[0]
		result := plugin.AIResult{ID: call.ID, Text: "The editor did not allow this: it was not done.", Error: true}
		if in.Decision.Run {
			result = tools.run(ctx, call)
		}
		if err := ran(call, result, !in.Decision.Run); err != nil {
			return
		}
	}
	use := ai.Use{User: who.User, Function: ai.Tools, Site: contentSite.Name, Path: in.Where.Path}
	wrote := false // whether the answer has a text yet, which the text of the next answer of the model follows
	for round := 0; ; round++ {
		for _, call := range pendingCalls(steps) {
			if tools.waits(call) {
				wait := toolWait{ID: call.ID, Tool: call.Name, Arguments: call.Arguments, Steps: steps}
				if lines.send(map[string]any{"wait": wait}) == nil {
					_ = lines.send(map[string]bool{"done": true})
				}
				return
			}
			if err := ran(call, tools.run(ctx, call), false); err != nil {
				return
			}
		}
		if round == maxToolRounds || len(steps) >= maxSteps {
			lines.fail(w, r, a, fmt.Errorf("the help assistant stopped after %d steps: ask again, or for less", round))
			return
		}
		a.allowLong(w, 1)
		var said strings.Builder
		resp, err := a.AI.Stream(ctx, use, plugin.AIRequest{Messages: append(messages, steps...), Tools: tools.offered},
			func(delta string) error {
				if said.Len() == 0 && wrote {
					delta = "\n\n" + delta
				}
				said.WriteString(delta)
				return lines.send(map[string]string{"delta": delta})
			})
		if err != nil {
			lines.fail(w, r, a, err)
			return
		}
		wrote = wrote || said.Len() > 0
		if len(resp.Calls) == 0 {
			_ = lines.send(map[string]bool{"done": true})
			return
		}
		var parts []plugin.AIPart
		if text := strings.TrimSpace(said.String()); text != "" {
			parts = append(parts, plugin.AIPart{Text: text})
		}
		for _, call := range resp.Calls {
			parts = append(parts, plugin.AIPart{Call: &call})
		}
		steps = append(steps, plugin.AIMessage{Role: plugin.AIRoleAssistant, Parts: parts})
	}
}

// helpLines writes the lines of an answer of the help assistant (application/x-ndjson): the first, with the sections
// and pages it answers from, before any other.
type helpLines struct {
	w       http.ResponseWriter
	first   map[string]any
	started bool
}

func (l *helpLines) send(line any) error {
	if !l.started {
		l.started = true
		l.w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		l.w.Header().Set("Cache-Control", "no-store")
		l.w.Header().Set("X-Accel-Buffering", "no") // a proxy passes every line on at once
		l.w.WriteHeader(http.StatusOK)
		if err := l.write(l.first); err != nil {
			return err
		}
	}
	return l.write(line)
}

func (l *helpLines) write(line any) error {
	data, err := json.Marshal(line)
	if err != nil {
		return err
	}
	if _, err := l.w.Write(append(data, '\n')); err != nil {
		return err
	}
	return http.NewResponseController(l.w).Flush()
}

// fail answers an error: as the answer, before its first line; after it, as its last line.
func (l *helpLines) fail(w http.ResponseWriter, r *http.Request, a *API, err error) {
	if !l.started {
		a.failAI(w, r, err)
		return
	}
	_ = l.write(map[string]string{"error": err.Error()})
}
