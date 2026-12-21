package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
)

// OAuth: the editorial server is the authorization server of its MCP server (see admin/mcp.go), so that an agent
// whose app sends no header of its own (the connectors of the chat apps, say) connects with the account of a person,
// as the authorization of MCP has it: OAuth 2.1 with PKCE, the metadata of RFC 9728 and RFC 8414, and apps that
// register themselves (RFC 7591) or name the address of their metadata (Client ID Metadata Documents).
//
//	GET  /.well-known/oauth-protected-resource/_camus/api/mcp   the MCP server and who signs in to it
//	GET  /.well-known/oauth-authorization-server                 the endpoints below
//	POST /_camus/oauth/register    an app registers itself, without asking anybody
//	GET  /_camus/oauth/authorize   the browser of the person comes from the app, and goes on to /_camus/connect
//	POST /_camus/oauth/token       the app trades the code for its tokens, and a refresh token for new ones
//	POST /_camus/oauth/revoke      the app ends its connection (RFC 7009)
//
// Camus keeps no list of the apps: a registration is sealed in the client ID it answers with (see oauthClient), and
// the metadata document of an app is fetched when a person connects it (see document). On /_camus/connect the person
// sees which app wants to work with their account and where it sends them back, chooses what it may (only read, the
// roles, the sites) and confirms it with their password, as for an API token (see confirmed). The code of that answer
// becomes a token of the account with a Client (see Token.Client), which My account lists with the API tokens and
// which ends the connection when it is revoked. Its refresh token lasts as long as an API token may
// (authz.local.api_tokens.max_ttl), and each use gives a new one; its access tokens last an hour, and count at the MCP
// server alone (see ForAgent and accessOf). Without API tokens there is no OAuth either.

// ViaOAuth is the way of signing in of the requests of the agents (authz.Principal.Via, audit.Actor.Via).
const ViaOAuth = "oauth"

// MCPPath is the address of the MCP server of the editorial server: the resource of the access tokens.
const MCPPath = APIPath + "mcp"

// The endpoints of OAuth (see above) and the page on which a person connects an app.
const (
	OAuthPrefix = "/_camus/oauth/"
	ConnectPath = "/_camus/connect"
	// resourceMetadataPath: where an app reads what the MCP server is (RFC 9728), from WWW-Authenticate.
	resourceMetadataPath = "/.well-known/oauth-protected-resource"
	serverMetadataPath   = "/.well-known/oauth-authorization-server"
)

const (
	accessPrefix  = "camus_at_"
	refreshPrefix = "camus_rt_"
	// accessTTL: how long an access token counts; answerTTL the code of an answer; requestTTL a request that waits
	// for the person on /_camus/connect.
	accessTTL  = time.Hour
	answerTTL  = 5 * time.Minute
	requestTTL = 15 * time.Minute
	// connectCookie keeps the request of an app while the person signs in and answers it.
	connectCookie = "camus_connect"
	// The scopes: read what the account sees, and change what it may change. An app that asks only to read gets an
	// answer that only reads.
	scopeRead  = "read"
	scopeWrite = "write"
	// The purposes of the sealed values of OAuth (see Sessions.SealValue).
	sealClient  = "oauth-client"
	sealRequest = "oauth-request"
	sealCode    = "oauth-code"
	sealAccess  = "oauth-access"
)

var (
	// pkce: a code_challenge of S256 (the SHA-256 in base64url) and a code_verifier (RFC 7636).
	pkceChallenge = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	pkceVerifier  = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

// agentKey marks the context of the requests of the MCP server (see ForAgent).
type agentKey struct{}

// ForAgent marks a request of the MCP server, and with it the requests its tools make to the API: only they take an
// access token of OAuth, which is meant for the MCP server alone.
func ForAgent(ctx context.Context) context.Context { return context.WithValue(ctx, agentKey{}, true) }

func forAgent(ctx context.Context) bool {
	marked, _ := ctx.Value(agentKey{}).(bool)
	return marked
}

// RegisterOAuth adds the endpoints of OAuth (see above) for the MCP server at MCPPath, and with them the access tokens
// of the agents.
func (s *Service) RegisterOAuth(mux *http.ServeMux) {
	s.oauth = true
	open := func(method, path string, handler http.HandlerFunc) {
		// apps in a browser read the metadata and trade their codes themselves, with no cookie (CORS)
		mux.HandleFunc(method+" "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			handler(w, r)
		})
		mux.HandleFunc("OPTIONS "+path, func(w http.ResponseWriter, _ *http.Request) {
			headers := w.Header()
			headers.Set("Access-Control-Allow-Origin", "*")
			headers.Set("Access-Control-Allow-Methods", method+", OPTIONS")
			headers.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Protocol-Version")
			headers.Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
		})
	}
	open(http.MethodGet, resourceMetadataPath+MCPPath, s.resourceMetadata)
	open(http.MethodGet, resourceMetadataPath, s.resourceMetadata) // for the apps that look at the root
	open(http.MethodGet, serverMetadataPath, s.serverMetadata)
	open(http.MethodPost, OAuthPrefix+"register", s.register)
	open(http.MethodPost, OAuthPrefix+"token", s.token)
	open(http.MethodPost, OAuthPrefix+"revoke", s.revoke)
	mux.HandleFunc("GET "+OAuthPrefix+"authorize", s.authorize)
	mux.HandleFunc("GET "+ConnectPath, s.page("connect.html"))
	mux.HandleFunc("GET /_camus/auth/oauth/request", s.connectRequest)
	mux.HandleFunc("POST /_camus/auth/oauth/allow", s.guarded(s.allow))
	mux.HandleFunc("POST /_camus/auth/oauth/deny", s.guarded(s.deny))
}

// OAuth reports whether agents connect through OAuth (see RegisterOAuth).
func (s *Service) OAuth() bool { return s.oauth }

// Challenge is the WWW-Authenticate of an answer 401 of the MCP server: where an app learns how to sign in, and
// whether the token the request brought counts no more, so that the app takes a new one.
func (s *Service) Challenge(r *http.Request) string {
	value := `Bearer realm="camus"`
	if s.oauth {
		value += `, resource_metadata="` + s.Origin(r) + resourceMetadataPath + MCPPath + `"`
	}
	if _, ok := bearer(r); ok {
		value += `, error="invalid_token"`
	}
	return value
}

// resourceOf is the MCP server the request is made to, as the access tokens name it.
func (s *Service) resourceOf(r *http.Request) string { return s.Origin(r) + MCPPath }

// resourceMetadata says what the MCP server is and which authorization server signs in to it (RFC 9728).
func (s *Service) resourceMetadata(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 s.resourceOf(r),
		"authorization_servers":    []string{s.Origin(r)},
		"scopes_supported":         []string{scopeRead, scopeWrite},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "Camus",
	})
}

// serverMetadata names the endpoints and what they support (RFC 8414).
func (s *Service) serverMetadata(w http.ResponseWriter, r *http.Request) {
	issuer := s.Origin(r)
	methods := []string{"none", "client_secret_post", "client_secret_basic"}
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         issuer,
		"authorization_endpoint":                         issuer + OAuthPrefix + "authorize",
		"token_endpoint":                                 issuer + OAuthPrefix + "token",
		"registration_endpoint":                          issuer + OAuthPrefix + "register",
		"revocation_endpoint":                            issuer + OAuthPrefix + "revoke",
		"response_types_supported":                       []string{"code"},
		"response_modes_supported":                       []string{"query"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          methods,
		"revocation_endpoint_auth_methods_supported":     methods,
		"scopes_supported":                               []string{scopeRead, scopeWrite},
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

// oauthFail answers with an error of OAuth (RFC 6749 5.2): its code, and what went wrong for the people who look.
func oauthFail(w http.ResponseWriter, status int, code, description string) {
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Basic realm="camus"`)
	}
	writeJSON(w, status, map[string]string{"error": code, "error_description": description})
}

// oauthRequest is the request of an app that waits for the person on /_camus/connect, in its cookie.
type oauthRequest struct {
	// ID names the request for the page that shows it, which sends it back with the answer (see sameRequest): another
	// app may put its own request into the cookie while the page is open.
	ID     string      `json:"j"`
	Client oauthClient `json:"c"`
	// ClientID: the client ID of the app, where it is the address of its metadata document, for the page to fetch
	// it ("" for a registered app, whose registration the authorize endpoint opened already); ClientHash its hash.
	ClientID   string   `json:"i,omitempty"`
	ClientHash string   `json:"h"`
	Redirect   string   `json:"r"`
	State      string   `json:"s,omitempty"`
	Challenge  string   `json:"p"`
	Scope      []string `json:"o,omitempty"`
	Resource   string   `json:"x"`
	Issuer     string   `json:"u"`
}

// readOnly says whether the app asks only to read.
func (q oauthRequest) readOnly() bool {
	return slices.Contains(q.Scope, scopeRead) && !slices.Contains(q.Scope, scopeWrite)
}

// answer is the address the person goes back to the app with: the code, or the error, with the state of the app and
// the issuer (RFC 9207).
func (q oauthRequest) answer(values url.Values) string {
	if q.State != "" {
		values.Set("state", q.State)
	}
	values.Set("iss", q.Issuer)
	separator := "?"
	if strings.Contains(q.Redirect, "?") {
		separator = "&"
	}
	return q.Redirect + separator + values.Encode()
}

// authorize takes the request of an app from the browser of the person (RFC 6749 4.1.1, with PKCE): it keeps it in a
// cookie and goes on to /_camus/connect, where the person signs in and answers. An app or an address to send them
// back to that is not known goes there with ?error, and never back to the app; the other errors go back to the app.
func (s *Service) authorize(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	clientID, redirect := query.Get("client_id"), query.Get("redirect_uri")
	shown := func(code string) { http.Redirect(w, r, ConnectPath+"?error="+code, http.StatusFound) }
	client, err := s.knownClient(clientID)
	if err != nil {
		shown("unknown_client")
		return
	}
	if client.Document == "" { // a registered app: its addresses are known now, those of a document after the fetch
		var ok bool
		if redirect, ok = client.redirectFor(redirect); !ok {
			shown("unknown_redirect")
			return
		}
	} else if validRedirect(redirect) != nil {
		shown("unknown_redirect")
		return
	}
	request := oauthRequest{
		Client: client, ClientHash: clientHash(clientID), Redirect: redirect, State: query.Get("state"),
		Challenge: query.Get("code_challenge"), Scope: strings.Fields(query.Get("scope")), Resource: s.resourceOf(r),
		Issuer: s.Origin(r),
	}
	request.Client.Redirects = nil // checked already, or with the document
	if client.Document != "" {
		request.ClientID = clientID
	}
	back := func(code, description string) {
		http.Redirect(w, r, request.answer(url.Values{"error": {code}, "error_description": {description}}),
			http.StatusFound)
	}
	switch resource := query.Get("resource"); {
	case query.Get("response_type") != "code":
		back("unsupported_response_type", "the response_type is code")
	case !pkceChallenge.MatchString(request.Challenge) || query.Get("code_challenge_method") != "S256":
		back("invalid_request", "a code_challenge of the method S256 is needed (PKCE)")
	case len(request.State) > 1024 || len(query.Get("scope")) > 512:
		back("invalid_request", "the state or the scope is too long")
	case resource != "" && strings.TrimSuffix(resource, "/") != request.Resource:
		back("invalid_target", "the resource is the MCP server, "+request.Resource)
	default:
		id := make([]byte, 16)
		if _, err := rand.Read(id); err != nil {
			back("server_error", "the request could not be kept")
			return
		}
		request.ID = hex.EncodeToString(id)
		sealed, err := s.SealValue(sealRequest, request, requestTTL)
		if err != nil {
			back("server_error", "the request could not be kept")
			return
		}
		http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
			Name: connectCookie, Value: sealed, Path: "/_camus/", MaxAge: int(requestTTL.Seconds()),
			HttpOnly: true, Secure: s.Secure(r), SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, ConnectPath, http.StatusFound)
	}
}

// pending is the request of an app that the cookie of the browser keeps; false where there is none, or its time is
// up.
func (s *Service) pending(r *http.Request) (oauthRequest, bool) {
	var request oauthRequest
	cookie, err := r.Cookie(connectCookie)
	if err != nil {
		return request, false
	}
	return request, s.OpenValue(sealRequest, cookie.Value, &request)
}

// endPending takes the request out of the browser once the person answered it.
func (s *Service) endPending(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name: connectCookie, Value: "", Path: "/_camus/", MaxAge: -1, HttpOnly: true, Secure: s.Secure(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// connecting is the request of the browser with the app, fetched where it is described by a document, and the person
// who answers it; nil where the answer is sent already (not signed in, no request, an unknown app).
func (s *Service) connecting(w http.ResponseWriter, r *http.Request) (*authz.Principal, *http.Request, *oauthRequest) {
	request, ok := s.pending(r)
	if !ok {
		fail(w, http.StatusGone, "This request has expired. Please connect again from the app.")
		return nil, r, nil
	}
	principal, r := passwordProvider{s}.signedIn(w, r)
	if principal == nil {
		return nil, r, nil
	}
	if request.ClientID != "" { // the metadata of the app, and where it may send the person back
		client, err := s.document(r.Context(), request.ClientID)
		if err != nil {
			s.log.InfoContext(r.Context(), "the metadata document of an app could not be read", "client",
				request.ClientID, "err", err)
			fail(w, http.StatusBadGateway, "The description of the app could not be read.")
			return nil, r, nil
		}
		if _, ok := client.redirectFor(request.Redirect); !ok {
			fail(w, http.StatusUnprocessableEntity, "The app may not send you back to this address.")
			return nil, r, nil
		}
		request.Client = *client
	}
	return principal, r, &request
}

// connectRequest tells /_camus/connect which app asks for what, and what the person may give it: their roles and
// sites, as for an API token.
func (s *Service) connectRequest(w http.ResponseWriter, r *http.Request) {
	principal, _, request := s.connecting(w, r)
	if request == nil {
		return
	}
	user, ok := s.Store.Get(principal.User)
	if !ok {
		fail(w, http.StatusUnauthorized, "Please sign in first.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request": request.ID,
		"client": map[string]any{
			"name": request.Client.Name, "uri": request.Client.URI, "redirect": hostOf(request.Redirect),
			"document": request.Client.Document,
		},
		"account":   map[string]string{"user": user.Username, "name": user.Name()},
		"read_only": request.readOnly(),
		"enabled":   s.tokens,
		"roles":     s.tokenChoices(principal),
		"sites":     s.siteChoices(principal),
		"days":      s.TokenDays(),
		"password":  user.HasPassword(),
	})
}

// oauthCode is what a code of an answer holds: who allowed which app what, until the app trades it (see exchange).
type oauthCode struct {
	ID         string      `json:"j"` // counts once (see Service.spentCodes)
	User       string      `json:"u"` // the ID of the account
	Client     oauthClient `json:"c"`
	ClientHash string      `json:"h"`
	Redirect   string      `json:"r"`
	Challenge  string      `json:"p"`
	Resource   string      `json:"x"`
	Roles      []string    `json:"o"`
	ReadOnly   bool        `json:"w,omitempty"`
	Sites      []string    `json:"s,omitempty"`
	Expires    int64       `json:"e"`
}

// sameRequest says whether an answer is for the request the browser keeps (given: the ID the page showed with it). An
// answer for another one ends that one and answers 409: another app put its own request into the cookie while the
// page was open, and a yes would give it what the person allowed the app they saw.
func (s *Service) sameRequest(w http.ResponseWriter, r *http.Request, request *oauthRequest, given string) bool {
	if given != "" && subtle.ConstantTimeCompare([]byte(given), []byte(request.ID)) == 1 {
		return true
	}
	s.endPending(w, r)
	s.log.WarnContext(r.Context(), "an answer was for another request of an app than the one the browser keeps",
		"client", request.Client.Name, "redirect", hostOf(request.Redirect))
	fail(w, http.StatusConflict,
		"Another app asked to connect in this browser meanwhile. Please connect again from the app.")
	return false
}

// allow answers the request of the app with yes ({"request", "roles", "read_only", "sites", "password"}), which the
// password confirms as for an API token: the answer is the address back to the app, with the code.
func (s *Service) allow(w http.ResponseWriter, r *http.Request) {
	principal, r, request := s.connecting(w, r)
	if request == nil {
		return
	}
	var in struct {
		Request  string   `json:"request"`
		Roles    []string `json:"roles"`
		ReadOnly bool     `json:"read_only"`
		Sites    []string `json:"sites"`
		Password string   `json:"password"`
	}
	if !decode(w, r, &in) || !s.sameRequest(w, r, request, in.Request) {
		return
	}
	user, err := s.confirmed(r, principal, in.Password)
	if err == nil && !s.tokens {
		err = ErrTokensOff
	}
	if err == nil {
		err = s.allowed(principal, user, in.Roles, in.Sites)
	}
	switch {
	case errors.Is(err, ErrSignInAgain):
		fail(w, http.StatusForbidden, "Please sign out and in again first, then connect the app.")
		return
	case err != nil:
		s.tokenRefused(w, r, principal, err)
		return
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		fail(w, http.StatusServiceUnavailable, "The app cannot be connected right now. Please try again later.")
		return
	}
	request.Client.Redirects = nil
	code := oauthCode{
		ID: hex.EncodeToString(id), User: user.ID, Client: request.Client, ClientHash: request.ClientHash,
		Redirect: request.Redirect, Challenge: request.Challenge, Resource: request.Resource,
		Roles: slices.Clone(in.Roles), ReadOnly: in.ReadOnly || request.readOnly(), Sites: slices.Clone(in.Sites),
		Expires: s.now().Add(answerTTL).Unix(),
	}
	sealed, err := s.SealValue(sealCode, code, answerTTL)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "The app cannot be connected right now. Please try again later.")
		return
	}
	s.endPending(w, r)
	s.log.InfoContext(r.Context(), "an agent was allowed to connect", "user", user.Username, "client",
		request.Client.Name, "redirect", hostOf(request.Redirect))
	writeJSON(w, http.StatusOK, map[string]string{"redirect": request.answer(url.Values{"code": {sealed}})})
}

// deny answers the request of the app with no ({"request"}): the answer is the address back to the app, with the
// error.
func (s *Service) deny(w http.ResponseWriter, r *http.Request) {
	_, r, request := s.connecting(w, r)
	if request == nil {
		return
	}
	var in struct {
		Request string `json:"request"`
	}
	if !decode(w, r, &in) || !s.sameRequest(w, r, request, in.Request) {
		return
	}
	s.endPending(w, r)
	writeJSON(w, http.StatusOK, map[string]string{"redirect": request.answer(url.Values{
		"error": {"access_denied"}, "error_description": {"the person did not allow it"},
	})})
}

// tokenRefused answers the errors of a new token, an API token or that of an agent.
func (s *Service) tokenRefused(w http.ResponseWriter, r *http.Request, principal *authz.Principal, err error) {
	switch {
	case throttled(w, err):
	case errors.Is(err, ErrInvalidCredentials):
		fail(w, http.StatusForbidden, "The current password is wrong.")
	case errors.Is(err, authz.ErrPasswordChange):
		fail(w, http.StatusForbidden, "You have to change your password first.")
	case errors.Is(err, ErrSignInAgain):
		fail(w, http.StatusForbidden, "Please sign out and in again first, then make the token.")
	case errors.Is(err, ErrTokensOff):
		fail(w, http.StatusNotFound, "API tokens are switched off.")
	case errors.Is(err, ErrTooManyTokens):
		fail(w, http.StatusConflict, "An account has at most 20 API tokens. Please revoke one first.")
	case errors.Is(err, ErrTokenRoles):
		fail(w, http.StatusUnprocessableEntity, "A token has only roles your account has.")
	case errors.Is(err, ErrTokenPolicy):
		fail(w, http.StatusForbidden, "The policy of the sign-in does not allow your tokens one of these roles.")
	case errors.Is(err, ErrInvalid):
		userError(w, err)
	default:
		s.log.ErrorContext(r.Context(), "making a token failed", "user", principal.User, "err", err)
		fail(w, http.StatusServiceUnavailable, "The token cannot be made right now. Please try again later.")
	}
}

// token is the token endpoint (RFC 6749 3.2): a code becomes the tokens of a new connection, a refresh token new
// tokens of its connection. Every refusal counts against the address, as a wrong API token does.
func (s *Service) token(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Pragma", "no-cache")
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthFail(w, http.StatusBadRequest, "invalid_request", "the body is a form (application/x-www-form-urlencoded)")
		return
	}
	ip := ClientIP(r, s.trustForwarded)
	if _, ok := s.tokenThrottle.Check(r.Context(), ViaOAuth, ip); !ok {
		s.refused(r, ViaOAuth, audit.ResultDenied, refusedThrottled, "")
		oauthFail(w, http.StatusTooManyRequests, "slow_down", "too many attempts")
		return
	}
	refuse := func(status int, code, description, reason, account string) {
		s.tokenThrottle.Fail(r.Context(), ViaOAuth, ip)
		s.refused(r, ViaOAuth, audit.ResultDenied, reason, account)
		oauthFail(w, status, code, description)
	}
	clientID, client, err := s.clientOf(r)
	if err != nil {
		refuse(http.StatusUnauthorized, "invalid_client", err.Error(), refusedClient, "")
		return
	}
	if !s.tokens {
		refuse(http.StatusBadRequest, "invalid_grant", "API tokens are switched off", refusedTokensOff, "")
		return
	}
	var issued *issuedTokens
	var reason, account string
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		issued, reason, account = s.exchange(r, clientHash(clientID), client)
	case "refresh_token":
		issued, reason, account = s.refresh(r, clientHash(clientID))
	default:
		oauthFail(w, http.StatusBadRequest, "unsupported_grant_type", "authorization_code or refresh_token")
		return
	}
	switch {
	case issued == nil && reason == "":
		oauthFail(w, http.StatusServiceUnavailable, "temporarily_unavailable", "please try again later")
		return
	case issued == nil:
		refuse(http.StatusBadRequest, "invalid_grant", grantRefusals[reason], reason, account)
		return
	}
	s.tokenThrottle.Success(r.Context(), ViaOAuth, ip)
	writeJSON(w, http.StatusOK, issued)
}

// The reasons a request at the token endpoint is refused (besides those of the API tokens), and what the app reads.
const (
	refusedClient   = "wrong_client"   // an app that is not known, or a wrong secret
	refusedVerifier = "wrong_verifier" // a code_verifier that does not fit the code_challenge
	refusedAgents   = "too_many_agents"
	// and refusedCode: a code that is wrong, spent, expired, or of another app
)

var grantRefusals = map[string]string{ //nolint:gosec // G101: the texts of refusals, no credentials
	refusedCode:         "the code is wrong, used or expired, or it is not of this app or this redirect_uri",
	refusedVerifier:     "the code_verifier does not fit the code_challenge",
	refusedToken:        "the refresh token is wrong or revoked, or it is not of this app",
	refusedTokenExpired: "the connection has expired: connect again",
	refusedLocked:       "the account is locked",
	refusedTokenPolicy:  "the policy of the sign-in does not allow the connection one of its roles",
	refusedAgents:       "an account has at most 20 connected agents: revoke one in My account first",
	refusedTokensOff:    "API tokens are switched off",
}

// issuedTokens is the answer of the token endpoint (RFC 6749 5.1).
type issuedTokens struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// accessClaims are what an access token holds: the connection (the ID of its token), its account, the MCP server it
// is for, and its end.
type accessClaims struct {
	Token    string `json:"g"`
	User     string `json:"u"`
	Resource string `json:"x"`
	Expires  int64  `json:"e"`
}

// issueTokens makes the tokens of the connection token of the account user, whose refresh token has the secret.
func (s *Service) issueTokens(token Token, user *User, secret string) (*issuedTokens, error) {
	now := s.now()
	claims := accessClaims{
		Token: token.ID, User: user.ID, Resource: token.Client.Resource, Expires: now.Add(accessTTL).Unix(),
	}
	// sealed for a day longer than it counts, so that an access token that expired is told from a wrong one
	sealed, err := s.SealValue(sealAccess, claims, accessTTL+24*time.Hour)
	if err != nil {
		return nil, err
	}
	scope := scopeRead + " " + scopeWrite
	if token.ReadOnly {
		scope = scopeRead
	}
	return &issuedTokens{
		AccessToken: accessPrefix + sealed, TokenType: "Bearer", ExpiresIn: int(accessTTL.Seconds()),
		RefreshToken: refreshPrefix + token.ID + "_" + secret, Scope: scope,
	}, nil
}

// exchange trades a code for the tokens of a new connection of the app (RFC 6749 4.1.3, RFC 7636 4.6), which takes
// the place of a connection the account had with the same app. It returns the tokens, or the reason of the refusal
// and the account.
func (s *Service) exchange(r *http.Request, client string, app *oauthClient) (*issuedTokens, string, string) {
	var code oauthCode
	now := s.now()
	form := r.PostForm
	if !s.OpenValue(sealCode, form.Get("code"), &code) || code.ClientHash != client ||
		code.Redirect != form.Get("redirect_uri") ||
		(form.Get("resource") != "" && strings.TrimSuffix(form.Get("resource"), "/") != code.Resource) ||
		!s.spentCodes.spendUntil(code.ID, now, time.Unix(code.Expires, 0)) {
		return nil, refusedCode, ""
	}
	verifier := form.Get("code_verifier")
	sum := sha256.Sum256([]byte(verifier))
	if !pkceVerifier.MatchString(verifier) || subtle.ConstantTimeCompare(
		[]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(code.Challenge)) != 1 {
		return nil, refusedVerifier, ""
	}
	user, ok := s.Store.GetByID(code.User)
	switch {
	case !ok:
		return nil, refusedCode, ""
	case user.Disabled:
		return nil, refusedLocked, user.Username
	case s.policyRefuses(s.signInAccount(user), code.Roles) != "":
		return nil, refusedTokenPolicy, user.Username
	}
	if app.Name != "" { // a registered app as it registered, an app of a document as it was read
		code.Client.Name, code.Client.URI = app.Name, app.URI
	}
	token, secret, err := newToken(clientName(code.Client, code.Redirect), code.Roles, code.ReadOnly, code.Sites, now)
	if err != nil {
		return nil, "", ""
	}
	token.Expires = token.Created.Add(s.tokenTTL)
	token.Client = &TokenClient{
		ID: client, Document: code.Client.Document, Name: code.Client.Name, URI: code.Client.URI,
		Redirect: hostOf(code.Redirect), Resource: code.Resource,
	}
	_, err = s.Store.Update(r.Context(), user.Username, func(x *User) error {
		x.Tokens = slices.DeleteFunc(x.Tokens, func(t Token) bool { return t.Client != nil && t.Client.ID == client })
		if len(x.Tokens)-scripts(x.Tokens) >= maxTokens {
			return ErrTooManyTokens
		}
		x.Tokens = append(x.Tokens, token)
		return nil
	})
	if errors.Is(err, ErrTooManyTokens) {
		return nil, refusedAgents, user.Username
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "an agent could not be connected", "user", user.Username, "err", err)
		return nil, "", user.Username
	}
	s.log.InfoContext(r.Context(), "agent connected", "user", user.Username, "token", token.ID, "client", token.Name)
	issued, err := s.issueTokens(token, user, secret)
	if err != nil {
		return nil, "", user.Username
	}
	return issued, "", ""
}

// refresh trades the refresh token of a connection of the app for new tokens (RFC 6749 6): the refresh token counts
// once, the answer brings the next.
func (s *Service) refresh(r *http.Request, client string) (*issuedTokens, string, string) {
	id, secret, ok := parseRefresh(r.PostForm.Get("refresh_token"))
	if !ok {
		return nil, refusedToken, ""
	}
	user, token, ok := s.Store.GetByToken(id)
	if !ok || token.Client == nil || token.Client.ID != client ||
		subtle.ConstantTimeCompare([]byte(hashSecret(secret)), []byte(token.Hash)) != 1 {
		return nil, refusedToken, ""
	}
	now := s.now()
	switch {
	case !now.Before(token.Expires):
		return nil, refusedTokenExpired, user.Username
	case user.Disabled:
		return nil, refusedLocked, user.Username
	case s.policyRefuses(s.signInAccount(user), counting(token, s.signInAccount(user).Roles)) != "":
		return nil, refusedTokenPolicy, user.Username
	}
	next := make([]byte, 32)
	if _, err := rand.Read(next); err != nil {
		return nil, "", ""
	}
	nextSecret := base64.RawURLEncoding.EncodeToString(next)
	_, err := s.Store.Update(r.Context(), user.Username, func(x *User) error {
		for i := range x.Tokens {
			if x.Tokens[i].ID == id && x.Tokens[i].Hash == token.Hash { // nobody refreshed it meanwhile
				x.Tokens[i].Hash = hashSecret(nextSecret)
				return nil
			}
		}
		return ErrNoToken
	})
	if errors.Is(err, ErrNoToken) {
		return nil, refusedToken, user.Username
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "the tokens of an agent could not be renewed", "user", user.Username,
			"err", err)
		return nil, "", user.Username
	}
	issued, err := s.issueTokens(token, user, nextSecret)
	if err != nil {
		return nil, "", user.Username
	}
	return issued, "", ""
}

// parseRefresh splits a refresh token into the ID of its connection and its secret.
func parseRefresh(value string) (id, secret string, ok bool) {
	rest, ok := strings.CutPrefix(value, refreshPrefix)
	if !ok {
		return "", "", false
	}
	id, secret, ok = strings.Cut(rest, "_")
	if !ok || !tokenID.MatchString(id) || !tokenSecret.MatchString(secret) {
		return "", "", false
	}
	return id, secret, true
}

// revoke ends the connection of a refresh or an access token of the app (RFC 7009). The answer is the same whether
// there was such a connection or not.
func (s *Service) revoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthFail(w, http.StatusBadRequest, "invalid_request", "the body is a form (application/x-www-form-urlencoded)")
		return
	}
	clientID, _, err := s.clientOf(r)
	if err != nil {
		oauthFail(w, http.StatusUnauthorized, "invalid_client", err.Error())
		return
	}
	value, id := r.PostForm.Get("token"), ""
	if refresh, _, ok := parseRefresh(value); ok {
		id = refresh
	} else if sealed, ok := strings.CutPrefix(value, accessPrefix); ok {
		var claims accessClaims
		if s.OpenValue(sealAccess, sealed, &claims) {
			id = claims.Token
		}
	}
	if user, token, ok := s.Store.GetByToken(id); ok && token.Client != nil && token.Client.ID == clientHash(clientID) {
		if err := s.RevokeToken(r.Context(), user.Username, id); err != nil && !errors.Is(err, ErrNoToken) {
			oauthFail(w, http.StatusServiceUnavailable, "temporarily_unavailable", "please try again later")
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

// accessOf returns the agent that makes the request with an access token (see Authenticate): at the MCP server it
// was given for alone, as long as its connection counts, with the roles of the connection as far as the account has
// them now. An access token whose hour is up is refused without a word: the app takes a new one.
func (s *Service) accessOf(r *http.Request, value string) *authz.Principal {
	ip := ClientIP(r, s.trustForwarded)
	refuse := func(reason, account string) *authz.Principal {
		s.tokenThrottle.Fail(r.Context(), ViaOAuth, ip)
		s.refused(r, ViaOAuth, audit.ResultDenied, reason, account)
		return nil
	}
	if _, ok := s.tokenThrottle.Check(r.Context(), ViaOAuth, ip); !ok {
		s.refused(r, ViaOAuth, audit.ResultDenied, refusedThrottled, "")
		return nil
	}
	if !s.oauth || !s.tokens {
		return refuse(refusedTokensOff, "")
	}
	var claims accessClaims
	if !s.OpenValue(sealAccess, strings.TrimPrefix(value, accessPrefix), &claims) {
		return refuse(refusedToken, "")
	}
	now := s.now()
	if now.Unix() >= claims.Expires {
		return nil
	}
	if !forAgent(r.Context()) || claims.Resource != s.resourceOf(r) {
		return refuse(refusedResource, "")
	}
	user, token, ok := s.Store.GetByToken(claims.Token)
	switch {
	case !ok || token.Client == nil || user.ID != claims.User:
		return refuse(refusedToken, "")
	case !now.Before(token.Expires):
		return refuse(refusedTokenExpired, user.Username)
	case user.Disabled:
		return refuse(refusedLocked, user.Username)
	}
	account := s.signInAccount(user)
	roles := counting(token, account.Roles)
	if s.policyRefuses(account, roles) != "" {
		return refuse(refusedTokenPolicy, user.Username)
	}
	s.tokenThrottle.Success(r.Context(), ViaOAuth, ip)
	if now.Sub(token.LastUsed) >= seenStep {
		s.tokenUsed(r.Context(), user.Username, token.ID, now, ip)
	}
	return &authz.Principal{
		User:               user.Username,
		Name:               user.Name(),
		Roles:              roles,
		Groups:             account.Groups,
		Source:             "local",
		Via:                ViaOAuth,
		Token:              token.ID,
		ReadOnly:           token.ReadOnly,
		Sites:              token.limit(),
		MustChangePassword: user.MustChangePassword,
	}
}

// refusedResource: an access token of OAuth at another address than the MCP server it was given for.
const refusedResource = "wrong_resource"

// clientName is what an app is called in My account: its name, or the host it sends the person back to.
func clientName(client oauthClient, redirect string) string {
	name := strings.TrimSpace(client.Name)
	if name == "" {
		name = hostOf(redirect)
	}
	if utf8.RuneCountInString(name) > maxTokenName {
		name = string([]rune(name)[:maxTokenName])
	}
	if validTokenName(name) != nil {
		name = "App"
	}
	return name
}
