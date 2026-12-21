package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

// A plugin may be the provider of the AI service of the editorial server (see "AI assistance" in docs/AI.md): it
// answers with a language model, on the machine itself (Ollama) or at a service in the cloud. Its manifest says it is
// one (Manifest.AI), and the configuration of the server names it (ai.plugin); only then does it get the requests,
// whatever an administrator grants. It gets the texts and images the editors have the service work on, drafts as well
// as pages that are live, and what they ask the help assistant.
//
// Two requests: POST PathAIComplete with an AIRequest answers an AIResponse; POST PathAIStream answers the same piece
// by piece, in lines of JSON (ContentTypeNDJSON), each an AIChunk: the pieces of the text as the model writes them,
// then one with the response, or one with the error that ended the answer. The help assistant streams; the other
// functions complete. A request takes as long as the model needs (minutes, on the machine itself): Camus waits as long
// as the configuration says (ai.timeout), not the timeout of the plugin.

// AIProvider is what a plugin that answers the requests of the AI service says of itself (Manifest.AI).
type AIProvider struct {
	// Model is the model that writes the texts, as the log and the editorial UI name it.
	Model string `json:"model"`
	// Vision: it can look at images (AIImage). The editorial UI offers the functions that show it images only then
	// (describing images, finding their focal points), and Camus sends no image to a provider without it.
	Vision bool `json:"vision,omitempty"`
}

// ContentTypeNDJSON is the type of the answer to PathAIStream: a JSON value per line.
const ContentTypeNDJSON = "application/x-ndjson"

// The roles of a message.
const (
	AIRoleSystem    = "system"
	AIRoleUser      = "user"
	AIRoleAssistant = "assistant"
	// AIRoleTool: the results of the tools the model called in the message before (see AIPart.Result).
	AIRoleTool = "tool"
)

// AIImage is a picture a message shows the model: its media type and its bytes (in JSON as base64).
type AIImage struct {
	MIME string `json:"mime"`
	Data []byte `json:"data"`
}

// AIPart is a piece of a message: a text or an image; in a message of the model a call of a tool, and in one of the
// role AIRoleTool what a call came to.
type AIPart struct {
	Text   string    `json:"text,omitempty"`
	Image  *AIImage  `json:"image,omitempty"`
	Call   *AICall   `json:"call,omitempty"`
	Result *AIResult `json:"result,omitempty"`
}

// AITool is a function the model may call before it answers (see AIRequest.Tools): its name, what it does, and the
// JSON schema of its arguments, an object.
type AITool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Schema      json.RawMessage `json:"schema"`
}

// AICall is the call of a tool the model asks for (see AIResponse.Calls): the ID its result names, the tool, and its
// arguments, a JSON object as the model wrote it (which may be no object at all).
type AICall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// AIResult is what a call of a tool came to, which the next request tells the model in a message of the role
// AIRoleTool.
type AIResult struct {
	ID    string `json:"id"` // of the call
	Text  string `json:"text"`
	Error bool   `json:"error,omitempty"` // the call failed, or was not made: Text says why
}

// AIMessage is what one side says: instructions (system), a question (user) or an answer (assistant).
type AIMessage struct {
	Role  string   `json:"role"`
	Parts []AIPart `json:"parts"`
}

// AIText is a message of nothing but a text.
func AIText(role, text string) AIMessage { return AIMessage{Role: role, Parts: []AIPart{{Text: text}}} }

// AIRequest asks the model for an answer to the messages.
type AIRequest struct {
	Messages []AIMessage `json:"messages"`
	// JSON: the answer must be one JSON object (which the messages describe).
	JSON bool `json:"json,omitempty"`
	// Temperature: how freely the model chooses its words (0 to 2); nil leaves it to the provider.
	Temperature *float64 `json:"temperature,omitempty"`
	// Tools the model may call instead of answering: the response then names the calls (AIResponse.Calls), and the
	// next request brings them along with their results. A request whose messages hold calls names the tools too.
	Tools []AITool `json:"tools,omitempty"`
}

// HasImage says whether a message of the request shows an image.
func (r AIRequest) HasImage() bool {
	for _, message := range r.Messages {
		for _, part := range message.Parts {
			if part.Image != nil {
				return true
			}
		}
	}
	return false
}

// AIUsage is what a request cost, in tokens.
type AIUsage struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}

// AIResponse is the answer of the model.
type AIResponse struct {
	Text string `json:"text"`
	// Calls are the tools the model calls (see AIRequest.Tools), in their order: it answers once it has their results.
	// Text is then what it said before them, if anything.
	Calls []AICall `json:"calls,omitempty"`
	Model string   `json:"model,omitempty"` // the model that answered
	// Tier is the tier of the service that answered, where the service has tiers that cost differently (Amazon
	// Bedrock: default, priority, flex, reserved): the log and the metrics of the tokens name it.
	Tier  string  `json:"tier,omitempty"`
	Usage AIUsage `json:"usage"`
}

// AIChunk is a line of the answer to PathAIStream: a piece of the text (Delta), or, at the end, the response without
// its text (Response) or the error that ended the answer (Error).
type AIChunk struct {
	Delta    string      `json:"delta,omitempty"`
	Response *AIResponse `json:"response,omitempty"`
	Error    string      `json:"error,omitempty"`
}

// aiComplete answers a request of the AI service.
func (p *Plugin) aiComplete(w http.ResponseWriter, r *http.Request) {
	if p.AIComplete == nil {
		writeError(w, http.StatusNotFound, errors.New("the plugin is no provider of the AI service"))
		return
	}
	var req AIRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	resp, err := p.AIComplete(r.Context(), req)
	if err != nil {
		p.log().ErrorContext(r.Context(), "a request of the AI service failed", "err", err)
		writeError(w, failure(err), err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// aiStream answers a request of the AI service piece by piece. An error before the first piece is an answer that
// fails, as with aiComplete; one after it, the last line.
func (p *Plugin) aiStream(w http.ResponseWriter, r *http.Request) {
	if p.AIComplete == nil && p.AIStream == nil {
		writeError(w, http.StatusNotFound, errors.New("the plugin is no provider of the AI service"))
		return
	}
	var req AIRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	started := false
	lines, flusher := json.NewEncoder(w), http.NewResponseController(w)
	send := func(chunk AIChunk) error {
		if !started {
			w.Header().Set("Content-Type", ContentTypeNDJSON)
			w.WriteHeader(http.StatusOK)
			started = true
		}
		if err := lines.Encode(chunk); err != nil {
			return err
		}
		return flusher.Flush()
	}
	resp, err := p.streamed(r.Context(), req, func(delta string) error {
		if delta == "" {
			return nil
		}
		return send(AIChunk{Delta: delta})
	})
	if err != nil {
		p.log().ErrorContext(r.Context(), "a request of the AI service failed", "err", err)
		if !started {
			writeError(w, failure(err), err)
			return
		}
		_ = send(AIChunk{Error: err.Error()})
		return
	}
	resp.Text = ""
	_ = send(AIChunk{Response: &resp})
}

// streamed answers req with AIStream, or, where the plugin has none, with AIComplete, whose text is then one piece.
func (p *Plugin) streamed(
	ctx context.Context, req AIRequest, emit func(delta string) error,
) (AIResponse, error) {
	if p.AIStream != nil {
		return p.AIStream(ctx, req, emit)
	}
	resp, err := p.AIComplete(ctx, req)
	if err == nil {
		err = emit(resp.Text)
	}
	return resp, err
}
