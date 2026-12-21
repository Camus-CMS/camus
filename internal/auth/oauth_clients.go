package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/transport"
)

// The apps of OAuth (see oauth.go): an app registers itself and gets its registration back sealed as its client ID,
// or its client ID is the address of a document that describes it, which Camus fetches from the internet when a person
// connects it.

const (
	// registrationTTL: how long a registration counts, as long as the key of the sessions, in effect.
	registrationTTL = 50 * 365 * 24 * time.Hour
	// maxRedirects: how many addresses an app sends people back to at most; maxAddress how long one is, or the address
	// of a document.
	maxRedirects = 10
	maxAddress   = 512
	maxAppName   = 100
	// documentTTL: how long a document that was read counts; maxDocuments how many are kept; maxDocument how large one
	// is at most.
	documentTTL  = 10 * time.Minute
	maxDocuments = 256
	maxDocument  = 64 << 10
)

// TokenClient is the app an agent connected with through OAuth, as the token of its connection keeps it.
type TokenClient struct {
	// ID: the SHA-256 of its client ID, hex; the app names it at every exchange.
	ID string `json:"id"`
	// Document: the address of its metadata document, which is its client ID; "" for an app that registered itself.
	Document string `json:"document,omitempty"`
	// Name and URI: what it calls itself and its home page, as it registered or as its document says.
	Name string `json:"name"`
	URI  string `json:"uri,omitempty"`
	// Redirect: the host it sent the person back to.
	Redirect string `json:"redirect"`
	// Resource: the MCP server its access tokens are for.
	Resource string `json:"resource"`
}

var clientIDHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (c *TokenClient) valid() bool {
	return clientIDHash.MatchString(c.ID) && c.Resource != "" && len(c.Name) <= 4*maxAppName
}

// ClientView is the app of a connection as My account shows it.
type ClientView struct {
	Name     string `json:"name"`
	URI      string `json:"uri,omitempty"`
	Redirect string `json:"redirect"`
	Document string `json:"document,omitempty"`
}

// oauthClient is an app as Camus knows it: as it registered (sealed in its client ID), or as its document says.
type oauthClient struct {
	Name      string   `json:"n,omitempty"`
	URI       string   `json:"u,omitempty"`
	Redirects []string `json:"r,omitempty"`
	// Auth: how it signs in at the token endpoint: "none" (an app that keeps no secret, which PKCE protects), or with
	// its secret, "client_secret_post" or "client_secret_basic".
	Auth string `json:"a,omitempty"`
	// Secret: the SHA-256 of its secret, hex; "" without one.
	Secret string `json:"s,omitempty"`
	// Document: the address of its document, its client ID; "" for an app that registered itself.
	Document string `json:"d,omitempty"`
}

// clientHash is what Camus keeps of a client ID: its SHA-256, hex.
func clientHash(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

// hostOf is the host of an address, or the address where it has none (an app on the device: "cursor://…").
func hostOf(address string) string {
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		return u.Host
	}
	return address
}

// isDocumentID reports whether a client ID is the address of a document.
func isDocumentID(id string) bool { return strings.HasPrefix(id, "https://") }

// knownClient is the app of a client ID: its registration, or for the address of a document an app to fetch it for
// (see Service.document), where the address is fit for that.
func (s *Service) knownClient(id string) (oauthClient, error) {
	if isDocumentID(id) {
		if err := validDocumentAddress(id); err != nil {
			return oauthClient{}, err
		}
		return oauthClient{Document: id, Auth: "none"}, nil
	}
	var client oauthClient
	if id == "" || !s.OpenValue(sealClient, id, &client) {
		return oauthClient{}, errors.New("the app is not known: register it first")
	}
	return client, nil
}

// clientOf is the app that makes a request to the token endpoint, with its client ID: one that keeps a secret signs in
// with it (in the form or with Basic, RFC 6749 2.3.1), the others name their client ID.
func (s *Service) clientOf(r *http.Request) (string, *oauthClient, error) {
	id, secret, basic := r.BasicAuth()
	if basic {
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
	} else {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	client, err := s.knownClient(id)
	if err != nil {
		return "", nil, err
	}
	switch {
	case client.Auth == "none" && secret != "":
		return "", nil, errors.New("the app has no secret")
	case client.Auth != "none" && subtle.ConstantTimeCompare([]byte(hashSecret(secret)), []byte(client.Secret)) != 1:
		return "", nil, errors.New("the secret of the app is wrong")
	}
	return id, &client, nil
}

// redirectFor is the address of the app that the request names, where the app has it; with none named, its only one.
// An address on the device itself (127.0.0.1, ::1, localhost) counts on any port (RFC 8252 7.3).
func (c oauthClient) redirectFor(given string) (string, bool) {
	if given == "" {
		if len(c.Redirects) == 1 {
			return c.Redirects[0], true
		}
		return "", false
	}
	for _, known := range c.Redirects {
		if known == given || sameLoopback(known, given) {
			return given, true
		}
	}
	return "", false
}

// sameLoopback reports whether two addresses on the device itself differ in their port at most.
func sameLoopback(known, given string) bool {
	a, errA := url.Parse(known)
	b, errB := url.Parse(given)
	if errA != nil || errB != nil || a.Scheme != "http" || b.Scheme != "http" || !loopbackHost(a.Hostname()) {
		return false
	}
	return a.Hostname() == b.Hostname() && a.Path == b.Path && a.RawQuery == b.RawQuery
}

func loopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// refusedSchemes are the schemes no app sends a person back with: they run code, or show what is not an app.
var refusedSchemes = []string{
	"javascript", "data", "vbscript", "file", "about", "blob", "filesystem", "ws", "wss",
	"ftp", "mailto", "tel", "sms",
}

var schemeName = regexp.MustCompile(`^[a-z][a-z0-9+.-]*$`)

// validRedirect checks an address an app sends a person back to: https, http on the device itself, or the scheme of
// an app on the device (RFC 8252 7.1), absolute, without a fragment or a user.
func validRedirect(address string) error {
	parsed, err := url.Parse(address)
	switch {
	case address == "" || len(address) > maxAddress || err != nil:
		return errors.New("an address to send people back to is needed")
	case parsed.Fragment != "" || strings.Contains(address, "#") || parsed.User != nil:
		return errors.New("the address has a fragment or a user")
	case parsed.Scheme == "https":
		if parsed.Host == "" {
			return errors.New("the address has no host")
		}
	case parsed.Scheme == "http":
		if !loopbackHost(parsed.Hostname()) {
			return errors.New("http only on the device itself (127.0.0.1, ::1, localhost)")
		}
	case !schemeName.MatchString(parsed.Scheme) || slices.Contains(refusedSchemes, parsed.Scheme):
		return fmt.Errorf("the scheme %q sends nobody back to an app", parsed.Scheme)
	}
	return nil
}

// validDocumentAddress checks the client ID that is the address of a document: https, with a path, without a
// fragment, a user, or a step back ("..").
func validDocumentAddress(id string) error {
	u, err := url.Parse(id)
	if err != nil || len(id) > maxAddress || u.Scheme != "https" || u.Host == "" || u.User != nil ||
		u.Fragment != "" || u.Path == "" || u.Path == "/" || slices.Contains(strings.Split(u.Path, "/"), "..") ||
		slices.Contains(strings.Split(u.Path, "/"), ".") {
		return errors.New("the client ID is no address of a document Camus reads")
	}
	return nil
}

// appName checks what an app calls itself: up to maxAppName characters on one line; "" stays "".
func appName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxAppName || strings.ContainsFunc(name, unicode.IsControl) {
		return "", fmt.Errorf("the name has at most %d characters, on one line", maxAppName)
	}
	return name, nil
}

// homePage checks the home page of an app: https, or none.
func homePage(address string) error {
	if address == "" {
		return nil
	}
	if u, err := url.Parse(address); err != nil || u.Scheme != "https" || u.Host == "" || len(address) > maxAddress {
		return errors.New("the client_uri is an https address")
	}
	return nil
}

// clientMetadata are the values of an app in a registration (RFC 7591 2) and in its document.
type clientMetadata struct {
	ClientID                string   `json:"client_id,omitempty"`
	RedirectURIs            []string `json:"redirect_uris"`
	ClientName              string   `json:"client_name,omitempty"`
	ClientURI               string   `json:"client_uri,omitempty"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method,omitempty"`
	GrantTypes              []string `json:"grant_types,omitempty"`
	ResponseTypes           []string `json:"response_types,omitempty"`
	Scope                   string   `json:"scope,omitempty"`
}

// client checks the values and makes the app of them.
func (m clientMetadata) client() (oauthClient, error) {
	var client oauthClient
	if len(m.RedirectURIs) == 0 || len(m.RedirectURIs) > maxRedirects {
		return client, fmt.Errorf("an app names 1 to %d redirect_uris", maxRedirects)
	}
	for _, address := range m.RedirectURIs {
		if err := validRedirect(address); err != nil {
			return client, fmt.Errorf("redirect_uri %q: %w", address, err)
		}
	}
	// An app may name more than Camus does (claude.ai names jwt-bearer as well): what Camus does not do it leaves
	// aside, as RFC 7591 2 allows, as long as the app signs in with a code at all.
	if len(m.GrantTypes) > 0 && !slices.Contains(m.GrantTypes, "authorization_code") {
		return client, errors.New("the grant_types do not name authorization_code, the only way to connect an app")
	}
	if len(m.ResponseTypes) > 0 && !slices.Contains(m.ResponseTypes, "code") {
		return client, errors.New("the response_types do not name code, the only one Camus answers with")
	}
	name, err := appName(m.ClientName)
	if err != nil {
		return client, err
	}
	if err := homePage(m.ClientURI); err != nil {
		return client, err
	}
	return oauthClient{Name: name, URI: m.ClientURI, Redirects: slices.Clone(m.RedirectURIs)}, nil
}

// register registers an app (RFC 7591): the answer names its client ID, in which its registration is sealed, and its
// secret where it keeps one (token_endpoint_auth_method client_secret_basic, the default, or client_secret_post).
func (s *Service) register(w http.ResponseWriter, r *http.Request) {
	var in clientMetadata
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		oauthFail(w, http.StatusBadRequest, "invalid_client_metadata", "the body is the metadata of the app, in JSON")
		return
	}
	client, err := in.client()
	if err != nil {
		code := "invalid_client_metadata"
		if strings.HasPrefix(err.Error(), "redirect_uri") || strings.HasPrefix(err.Error(), "an app names") {
			code = "invalid_redirect_uri"
		}
		oauthFail(w, http.StatusBadRequest, code, err.Error())
		return
	}
	client.Auth = in.TokenEndpointAuthMethod
	if client.Auth == "" {
		client.Auth = "client_secret_basic"
	}
	var secret string
	switch client.Auth {
	case "none":
	case "client_secret_basic", "client_secret_post":
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			oauthFail(w, http.StatusServiceUnavailable, "temporarily_unavailable", "please try again later")
			return
		}
		secret = base64.RawURLEncoding.EncodeToString(raw)
		client.Secret = hashSecret(secret)
	default:
		oauthFail(w, http.StatusBadRequest, "invalid_client_metadata",
			"token_endpoint_auth_method is none, client_secret_basic or client_secret_post")
		return
	}
	id, err := s.SealValue(sealClient, client, registrationTTL)
	if err != nil {
		oauthFail(w, http.StatusServiceUnavailable, "temporarily_unavailable", "please try again later")
		return
	}
	answer := map[string]any{
		"client_id":                  id,
		"client_id_issued_at":        s.now().Unix(),
		"redirect_uris":              client.Redirects,
		"token_endpoint_auth_method": client.Auth,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
	}
	if client.Name != "" {
		answer["client_name"] = client.Name
	}
	if client.URI != "" {
		answer["client_uri"] = client.URI
	}
	if in.Scope != "" {
		answer["scope"] = in.Scope
	}
	if secret != "" {
		answer["client_secret"], answer["client_secret_expires_at"] = secret, 0
	}
	s.log.InfoContext(r.Context(), "an app registered itself for OAuth", "name", client.Name,
		"redirect", hostOf(client.Redirects[0]))
	writeJSON(w, http.StatusCreated, answer)
}

// documents keeps the documents of the apps that were read, for documentTTL.
type documents struct {
	mu   sync.Mutex
	read map[string]readDocument
}

type readDocument struct {
	client oauthClient
	until  time.Time
}

// document reads the metadata document of the app whose client ID is its address (Client ID Metadata Document): it
// names the same client ID, and the addresses the app sends people back to. Camus reads it over the internet alone:
// never from an address of a private network or of the server itself, without following a redirect, and only so
// much of it.
func (s *Service) document(ctx context.Context, id string) (*oauthClient, error) {
	now := s.now()
	s.documents.mu.Lock()
	if read, ok := s.documents.read[id]; ok && now.Before(read.until) {
		s.documents.mu.Unlock()
		return &read.client, nil
	}
	s.documents.mu.Unlock()
	if err := validDocumentAddress(id); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, id, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	client := s.ClientDocuments
	if client == nil {
		client = publicClient
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the document answers %s", res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxDocument+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxDocument {
		return nil, errors.New("the document is too large")
	}
	var metadata clientMetadata
	if err := json.Unmarshal(body, &metadata); err != nil {
		return nil, fmt.Errorf("the document is no JSON: %w", err)
	}
	if metadata.ClientID != id {
		return nil, errors.New("the document names another client_id")
	}
	if method := metadata.TokenEndpointAuthMethod; method != "" && method != "none" {
		return nil, fmt.Errorf("an app of a document signs in with none, not %s", method)
	}
	app, err := metadata.client()
	if err != nil {
		return nil, err
	}
	app.Auth, app.Document = "none", id
	s.documents.mu.Lock()
	defer s.documents.mu.Unlock()
	if s.documents.read == nil || len(s.documents.read) >= maxDocuments {
		s.documents.read = map[string]readDocument{} // the old ones are read again when they are needed
	}
	s.documents.read[id] = readDocument{client: app, until: now.Add(documentTTL)}
	return &app, nil
}

// publicClient reads from the internet alone (see document).
var publicClient = &http.Client{
	Timeout: 5 * time.Second,
	Transport: &http.Transport{
		Proxy:                  nil, // a proxy would reach what the dialer refuses
		DialContext:            (&net.Dialer{Timeout: 5 * time.Second, Control: transport.PublicOnly}).DialContext,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  5 * time.Second,
		MaxResponseHeaderBytes: 16 << 10,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}
