package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// signedInBrowser is the browser of a person signed in to the editorial server at base: it follows the request of an app to
// /_camus/connect and allows it what allow says (a JSON object with at least one field), as the page does (see
// auth/web/connect.js).
func signedInBrowser(base string, session *http.Cookie, allow string) mcpauth.AuthorizationCodeFetcher {
	return func(ctx context.Context, args *mcpauth.AuthorizationArgs) (*mcpauth.AuthorizationResult, error) {
		jar, _ := cookiejar.New(nil)
		home, _ := url.Parse(base)
		jar.SetCookies(home, []*http.Cookie{{Name: session.Name, Value: session.Value, Path: "/"}})
		client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
		res, err := client.Get(args.URL)
		if err != nil {
			return nil, err
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/_camus/connect" {
			return nil, errors.New("authorize answered " + res.Status + " to " + res.Header.Get("Location"))
		}
		// the page reads the request it shows, and names it in the answer
		res, err = client.Get(base + "/_camus/auth/oauth/request")
		if err != nil {
			return nil, err
		}
		var shown struct {
			Request string `json:"request"`
		}
		err = json.NewDecoder(res.Body).Decode(&shown)
		_ = res.Body.Close()
		if err != nil || shown.Request == "" {
			return nil, errors.New("the request shown: " + res.Status)
		}
		body := `{"request":"` + shown.Request + `",` + strings.TrimPrefix(allow, "{")
		req, _ := http.NewRequestWithContext(ctx, "POST", base+"/_camus/auth/oauth/allow", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		res, err = client.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() { _ = res.Body.Close() }()
		var answer struct {
			Redirect string `json:"redirect"`
			Error    string `json:"error"`
		}
		if err := json.NewDecoder(res.Body).Decode(&answer); err != nil || answer.Redirect == "" {
			return nil, errors.New("allow answered " + res.Status + ": " + answer.Error)
		}
		back, _ := url.Parse(answer.Redirect)
		query := back.Query()
		return &mcpauth.AuthorizationResult{Code: query.Get("code"), State: query.Get("state"), Iss: query.Get("iss")}, nil
	}
}

func TestAnAppConnectsThroughOAuthAndItsAgentWorksAsThePerson(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	env := localEnv(t, localOpts)
	editorial := env.handler("editorial")
	admin, _ := loginAs(t, editorial, "rosa", "a long password")
	if w := do(editorial, "POST", "/_camus/api/users", `{"username":"emil","roles":["editor"],"password":"a long password"}`, withSession(admin)); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	emil, _ := loginAs(t, editorial, "emil", "a long password")
	w := do(editorial, "POST", "/_camus/auth/password", `{"current":"a long password","new":"a new long password"}`, withSession(emil))
	if w.Code != 204 {
		t.Fatalf("password: %d %s", w.Code, w.Body)
	}
	emil = cookieOf(w)
	server := httptest.NewServer(editorial)
	defer server.Close()

	// Without a token the MCP server says where an app learns to sign in.
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`
	res, err := http.Post(server.URL+"/_camus/api/mcp", "application/json", strings.NewReader(initialize))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if challenge := res.Header.Get("WWW-Authenticate"); res.StatusCode != 401 ||
		!strings.Contains(challenge, `resource_metadata="`+server.URL+`/.well-known/oauth-protected-resource/_camus/api/mcp"`) {
		t.Fatalf("the challenge: %d %q", res.StatusCode, challenge)
	}

	// An app of the SDK finds the server, registers itself, sends emil to allow it, and works with his account.
	handler, err := mcpauth.NewAuthorizationCodeHandler(&mcpauth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &mcpauth.DynamicClientRegistrationConfig{
			Metadata: &oauthex.ClientRegistrationMetadata{
				ClientName:   "Test app",
				RedirectURIs: []string{"http://127.0.0.1:9/callback"},
				GrantTypes:   []string{"authorization_code", "refresh_token"},
			},
		},
		AuthorizationCodeFetcher: signedInBrowser(server.URL, emil,
			`{"roles":["editor"],"password":"a new long password"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-app", Version: "1"}, nil)
	agent, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: server.URL + "/_camus/api/mcp", OAuthHandler: handler, DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = agent.Close() }()
	if names := toolNames(t, agent); len(names) != 36 {
		t.Fatalf("the tools of emil: %v", names)
	}
	created, text, failed := callTool(t, agent, "create_page", map[string]any{
		"path": "/sites/blog/agent.yaml", "yaml": "type: page\ntitle: By the agent\n",
	})
	if failed {
		t.Fatalf("created: %v %s", created, text)
	}
	if w := do(editorial, "GET", "/_camus/api/models/sites/blog/agent.yaml", withSession(admin)); w.Code != 200 {
		t.Errorf("the page is there: %d", w.Code)
	}

	// My account lists the connection with its app.
	w = do(editorial, "GET", "/_camus/auth/tokens", withSession(emil))
	var listed struct {
		Tokens []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Client *struct {
				Name     string `json:"name"`
				Redirect string `json:"redirect"`
			} `json:"client"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil || len(listed.Tokens) != 1 ||
		listed.Tokens[0].Client == nil || listed.Tokens[0].Client.Name != "Test app" ||
		listed.Tokens[0].Client.Redirect != "127.0.0.1:9" {
		t.Fatalf("My account: %d %s", w.Code, w.Body)
	}

	// The access token reaches the MCP server alone, and no longer once the connection is revoked.
	source, _ := handler.TokenSource(t.Context())
	token, err := source.Token()
	if err != nil {
		t.Fatal(err)
	}
	bearer := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token.AccessToken) }
	if w := do(editorial, "GET", "/_camus/api/changes", bearer); w.Code != 401 {
		t.Errorf("an access token is no API token: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/auth/tokens/"+listed.Tokens[0].ID, withSession(emil)); w.Code != 204 {
		t.Fatalf("revoke: %d %s", w.Code, w.Body)
	}
	req, _ := http.NewRequest("POST", server.URL+"/_camus/api/mcp", strings.NewReader(initialize))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	bearer(req)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 401 || !strings.Contains(res.Header.Get("WWW-Authenticate"), `error="invalid_token"`) {
		t.Errorf("revoked: %d %q", res.StatusCode, res.Header.Get("WWW-Authenticate"))
	}
}

func TestOAuthCanBeSwitchedOffWhileTheMCPServerStays(t *testing.T) {
	env := localEnv(t, localOpts)
	env.configure("editorial: {mcp: {oauth: false}}\n")
	editorial := env.handler("editorial")
	w := do(editorial, "GET", "/.well-known/oauth-authorization-server")
	if w.Code == 200 && strings.Contains(w.Body.String(), "token_endpoint") {
		t.Errorf("no metadata: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/api/mcp", `{}`)
	if w.Code != 401 || strings.Contains(w.Header().Get("WWW-Authenticate"), "resource_metadata") {
		t.Errorf("an API token alone: %d %v", w.Code, w.Header())
	}
}
