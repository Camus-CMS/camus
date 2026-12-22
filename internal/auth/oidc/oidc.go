// Package oidc signs people in to the accounts of Camus through an OpenID Connect service: Google (type google) or any
// other one, such as Keycloak (type oidc). Importing the package registers both types (see auth.RegisterProvider); an
// entry in authz.providers switches one on (one in visitors.providers for the visitors of the sites, see package
// visitor):
//
//	authz:
//	  providers:
//	    - name: google
//	      type: google
//	      client_id: 1234-abc.apps.googleusercontent.com
//	      client_secret_env: CAMUS_GOOGLE_CLIENT_SECRET
//	      domains: [example.org]   # only accounts of this Google Workspace
//	      accounts: domain         # everybody of the domain gets an account without roles (default: invite)
//	    - name: sso
//	      type: oidc
//	      issuer: https://sso.example.org/realms/example
//	      client_id: camus
//	      client_secret_file: /run/secrets/camus-sso
//	      groups:                  # the claim groups of the ID token puts people into groups of Camus
//	        claim: groups
//	        map: {redaktion-blog: redaktion}
//	      second_factor:           # only who signed in with a second factor at the service
//	        required: true
//	        acr_values: [gold]     # asked of the service: a level of its that needs one
//	        acr: [gold]            # an ID token of this level counts, or one whose amr names one of these:
//	        amr: [mfa, otp, hwk]
//
// The flow is the authorization code flow with PKCE (RFC 7636), state and nonce. The ID token comes straight from the
// token endpoint of the service, over TLS, in answer to the code and the client secret. Camus checks its signature all
// the same, with the keys the service publishes (its jwks_uri, see jws.go): what the token says about the second factor
// decides who gets in, and so a proxy that ends the TLS on the way, or whoever holds a false certificate of the
// service, cannot put a token of its own in its place. Then issuer, audience, expiry and nonce.
//
// Whether the person signed in with a second factor at the service, the ID token says: its claim amr names the
// methods (RFC 8176: mfa for several factors, otp for a code, hwk for a key), its claim acr the level. The session and
// every entry of the audit name both (see authz.Factors); a sign-in counts as one with a second factor where amr names
// mfa, or what second_factor names. With second_factor.required only such a sign-in admits. Google says nothing about
// it; a Workspace requires its 2-Step Verification itself.
//
// Roles never come from the service: an administrator grants them to the account or to its groups in Camus. With
// groups, the service says which groups the person is in, from a claim of the ID token: at every sign-in, a value of
// the claim the map names puts the account into that group of Camus, and it leaves the groups of the provider whose
// value is gone; values the map does not name count for nothing. A group gives the role admin through the provider
// only with admin: true.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/transport"
)

const (
	googleIssuer = "https://accounts.google.com"
	// flowTTL: how long a sign-in may take at the service.
	flowTTL = 10 * time.Minute
	// leeway: how far the clocks of Camus and the service may differ.
	leeway = 2 * time.Minute
	// rediscover: after this time the endpoints of the service are read again.
	rediscover = 24 * time.Hour
)

func init() {
	auth.RegisterProvider("google", func(cfg authz.ProviderConfig, host auth.Host) (auth.Provider, error) {
		return build(cfg, host, true)
	})
	auth.RegisterProvider("oidc", func(cfg authz.ProviderConfig, host auth.Host) (auth.Provider, error) {
		return build(cfg, host, false)
	})
	config.RegisterConnections(connections)
}

// connections are those to the services of the providers of these types, for the tokens and their keys: Google's
// always of https, those of oidc as their issuer says (of http only on this machine, see checkURL); of the accounts of
// Camus and of the visitors alike.
func connections(cfg *config.Config) []config.Connection {
	var out []config.Connection
	for list, entries := range map[string][]authz.ProviderConfig{
		"authz.providers": cfg.Authz.Providers, "visitors.providers": cfg.Visitors.Providers,
	} {
		for i, entry := range entries {
			key := list + "[" + strconv.Itoa(i) + "].issuer"
			switch entry.Type {
			case "google":
				out = append(out, config.Connection{Key: key, Address: googleIssuer, TLS: true})
			case "oidc":
				var conf settings
				if entry.Decode(&conf) == nil && conf.Issuer != "" {
					parsed, err := url.Parse(conf.Issuer)
					out = append(out, config.Connection{
						Key: key, Address: conf.Issuer,
						TLS: err == nil && parsed.Scheme == "https",
					})
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b config.Connection) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// settings is an entry of authz.providers of the types google and oidc.
type settings struct {
	Name  string `yaml:"name"`
	Type  string `yaml:"type"`
	Title string `yaml:"title"` // on the login page: "Sign in with <title>" (default: Google, or the name)
	// Issuer: the address of the service (type oidc only; Google's is known), such as
	// https://sso.example.org/realms/example.
	Issuer   string `yaml:"issuer"`
	ClientID string `yaml:"client_id"`
	// The client secret comes from an environment variable or a file, never from the configuration itself.
	ClientSecretEnv  string `yaml:"client_secret_env"`
	ClientSecretFile string `yaml:"client_secret_file"`
	// RedirectURL: the address the service sends the browser back to; by default the one of the request
	// (https://<host>/_camus/auth/<name>/callback; for visitors https://<host of the site>/-/account/auth/<name>/
	// callback, below the prefix of the functions of the site). It has to be registered at the service exactly so.
	RedirectURL string `yaml:"redirect_url"`
	// Domains: only these may sign in: for Google the domain of the Workspace (the claim hd), for other services the
	// domain of the e-mail address (one it does not confirm only once a link to it confirms it, see admits). Empty:
	// anybody whom an administrator invited.
	Domains []string `yaml:"domains"`
	// Accounts: invite (default): only invited accounts; domain: whoever of the domains signs in gets an account
	// without roles.
	Accounts string `yaml:"accounts"`
	// Groups: which groups of Camus the claim of the ID token puts the person in (see the package comment).
	Groups *groupSettings `yaml:"groups"`
	// SecondFactor: what counts as a sign-in with a second factor, and whether only such a one admits.
	SecondFactor *secondFactorSettings `yaml:"second_factor"`
}

// secondFactorSettings say which ID tokens Camus takes for a sign-in with a second factor at the service (see the
// package comment).
type secondFactorSettings struct {
	// Required: a sign-in without a second factor is refused.
	Required bool `yaml:"required"`
	// AMR: an ID token whose claim amr names one of these methods counts (default: mfa).
	AMR []string `yaml:"amr"`
	// ACR: so does one whose claim acr is one of these levels.
	ACR []string `yaml:"acr"`
	// ACRValues: the levels Camus asks the service for with every sign-in (the parameter acr_values), the one that
	// needs a second factor, say.
	ACRValues []string `yaml:"acr_values"`
}

const (
	// maxMethods and maxMethod limit what of the claim amr goes into the session: how many methods, how long each.
	maxMethods = 10
	maxMethod  = 64
)

// groupSettings map a claim of the ID token to groups of Camus.
type groupSettings struct {
	// Claim: its name, such as groups; dots lead into nested claims (realm_access.roles of Keycloak) unless a claim of
	// the whole name is there (https://example.org/groups).
	Claim string `yaml:"claim"`
	// Map: a value of the claim, the group of Camus it puts the person in.
	Map map[string]string `yaml:"map"`
	// Admin: a group through this provider may give the role admin (default: no).
	Admin bool `yaml:"admin"`
	// Scope: a further scope the service wants before it puts the claim into the token (Okta: groups).
	Scope string `yaml:"scope"`
}

// provider signs in through one service.
type provider struct {
	name, title  string
	issuer       string
	issuers      []string // what the tokens may name as their issuer
	google       bool
	clientID     string
	clientSecret string
	redirectURL  string
	domains      []string
	create       bool           // accounts: domain
	groups       *groupSettings // nil: the provider maps no groups
	secondFactor secondFactorSettings
	host         auth.Host
	client       *http.Client
	now          func() time.Time

	mu           sync.Mutex
	endpoints    *endpoints // nil until the first sign-in reads them
	discoveredAt time.Time
	keys         []publicKey // of the service, to check the signature of the ID token (see keysFor)
	keysFrom     string      // the jwks_uri they were read from
	keysAt       time.Time
}

func build(cfg authz.ProviderConfig, host auth.Host, google bool) (*provider, error) {
	var conf settings
	if err := cfg.Decode(&conf); err != nil {
		return nil, err
	}
	prov := &provider{
		name:     conf.Name,
		title:    strings.TrimSpace(conf.Title),
		clientID: strings.TrimSpace(conf.ClientID),
		host:     host,
		client:   transport.HTTPClient(10 * time.Second),
		now:      time.Now,
	}
	if google {
		if conf.Issuer != "" {
			return nil, errors.New("issuer: type google always signs in at Google, leave it out")
		}
		prov.issuer, prov.issuers, prov.google = googleIssuer, []string{googleIssuer, "accounts.google.com"}, true
		if prov.title == "" {
			prov.title = "Google"
		}
	} else {
		if conf.Issuer == "" {
			return nil, errors.New(
				"issuer is required: the address of the service, e.g. https://sso.example.org/realms/example")
		}
		if err := checkURL(conf.Issuer); err != nil {
			return nil, fmt.Errorf("issuer: %w", err)
		}
		prov.issuer, prov.issuers = conf.Issuer, []string{conf.Issuer}
		if prov.title == "" {
			prov.title = conf.Name
		}
	}
	if prov.clientID == "" {
		return nil, errors.New("client_id is required (from the OAuth client registered at the service)")
	}
	secret, err := readSecret(conf)
	if err != nil {
		return nil, err
	}
	prov.clientSecret = secret
	if conf.RedirectURL != "" {
		if err := checkURL(conf.RedirectURL); err != nil {
			return nil, fmt.Errorf("redirect_url: %w", err)
		}
		if want := host.Prefix() + conf.Name + "/callback"; !strings.HasSuffix(conf.RedirectURL, want) {
			return nil, fmt.Errorf("redirect_url must end in %s", want)
		}
		prov.redirectURL = conf.RedirectURL
	}
	for _, d := range conf.Domains {
		d = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "@"))
		if !strings.Contains(d, ".") || strings.ContainsAny(d, "@/: ") {
			return nil, fmt.Errorf("domains: %q is not a domain (like example.org)", d)
		}
		prov.domains = append(prov.domains, d)
	}
	switch conf.Accounts {
	case "", "invite":
	case "domain":
		if len(prov.domains) == 0 {
			return nil, errors.New("accounts: domain needs the domains whose people get an account")
		}
		prov.create = true
	default:
		return nil, fmt.Errorf("accounts must be invite or domain, not %q", conf.Accounts)
	}
	if conf.Groups != nil {
		if err := checkGroups(conf.Groups); err != nil {
			return nil, fmt.Errorf("groups: %w", err)
		}
		prov.groups = conf.Groups
	}
	prov.secondFactor = secondFactorSettings{AMR: []string{"mfa"}}
	if conf.SecondFactor != nil {
		if google {
			return nil, errors.New("second_factor: Google says nothing about a second factor in its ID tokens; " +
				"require the 2-Step Verification in the Workspace instead")
		}
		if err := checkSecondFactor(conf.SecondFactor); err != nil {
			return nil, fmt.Errorf("second_factor: %w", err)
		}
		prov.secondFactor = *conf.SecondFactor
		if len(prov.secondFactor.AMR) == 0 {
			prov.secondFactor.AMR = []string{"mfa"}
		}
	}
	return prov, nil
}

// checkSecondFactor refuses values with spaces (the parameter acr_values separates them by spaces) and empty ones.
func checkSecondFactor(conf *secondFactorSettings) error {
	for name, values := range map[string][]string{"amr": conf.AMR, "acr": conf.ACR, "acr_values": conf.ACRValues} {
		for _, value := range values {
			if value == "" || strings.ContainsAny(value, " \t\n") || len(value) > maxMethod {
				return fmt.Errorf("%s: %q is no value of the service (1 to %d characters without spaces)", name,
					value, maxMethod)
			}
		}
	}
	return nil
}

var groupName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func checkGroups(conf *groupSettings) error {
	switch {
	case strings.TrimSpace(conf.Claim) == "":
		return errors.New("claim is required: the claim of the ID token that names the groups, such as groups")
	case len(conf.Map) == 0:
		return errors.New("map is required: which value of the claim puts people into which group of Camus")
	case strings.ContainsAny(conf.Scope, " \t"):
		return fmt.Errorf("scope is one scope, not %q", conf.Scope)
	}
	for value, group := range conf.Map {
		if !groupName.MatchString(group) {
			return fmt.Errorf("map: %q is not the name of a group (1 to 32 characters a-z, 0-9, _ -), for %q",
				group, value)
		}
	}
	return nil
}

func readSecret(conf settings) (string, error) {
	if err := config.CheckSecret("client_secret", conf.ClientSecretEnv, conf.ClientSecretFile, true); err != nil {
		return "", err
	}
	return config.Secret("client_secret", conf.ClientSecretEnv, conf.ClientSecretFile)
}

// checkURL accepts HTTPS addresses, and HTTP on the own machine (for trying things out and for tests).
func checkURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%q is not an address like https://example.org/path", raw)
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme == "http" {
		host := parsed.Hostname()
		if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
			return nil
		}
	}
	return fmt.Errorf("%q must use https", raw)
}

func (p *provider) Info() auth.ProviderInfo {
	return auth.ProviderInfo{Name: p.name, Kind: auth.KindRedirect, Title: p.title, Start: p.path("start")}
}

func (p *provider) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+p.path("start"), p.start)
	mux.HandleFunc("GET "+p.path("callback"), p.callback)
}

// path is the address of an endpoint of the provider, below the prefix of its host.
func (p *provider) path(endpoint string) string { return p.host.Prefix() + p.name + "/" + endpoint }

// publicPath is where the browser reaches an endpoint for r (see auth.Host.PublicPrefix).
func (p *provider) publicPath(r *http.Request, endpoint string) string {
	return p.host.PublicPrefix(r) + p.name + "/" + endpoint
}

// MapsGroups reports whether the provider puts people into groups and whether these may give the role admin (see
// auth.GroupMapper).
func (p *provider) MapsGroups() (maps, admin bool) {
	return p.groups != nil, p.groups != nil && p.groups.Admin
}

func (p *provider) cookieName() string { return "camus_signin_" + p.name }

// endpoints are the parts of the discovery document (/.well-known/openid-configuration) the flow needs.
type endpoints struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"` // the keys the service signs its ID tokens with
}

// discover reads the endpoints of the service at the first sign-in and once a day afterwards; if the service cannot be
// reached then, the ones read before stay.
func (p *provider) discover(ctx context.Context) (*endpoints, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.endpoints != nil && p.now().Sub(p.discoveredAt) < rediscover {
		return p.endpoints, nil
	}
	ep, err := p.fetchEndpoints(ctx)
	if err != nil {
		if p.endpoints != nil {
			p.host.Logger().Warn("sign-in: reading the endpoints again failed", "via", p.name, "err", err)
			return p.endpoints, nil
		}
		return nil, err
	}
	p.endpoints, p.discoveredAt = ep, p.now()
	return ep, nil
}

func (p *provider) fetchEndpoints(ctx context.Context) (*endpoints, error) {
	address := strings.TrimSuffix(p.issuer, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", address, res.Status)
	}
	var ep endpoints
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&ep); err != nil {
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	if ep.Issuer != p.issuer {
		return nil, fmt.Errorf("the service names itself %q, not %q: write the issuer exactly so", ep.Issuer, p.issuer)
	}
	if ep.JWKSURI == "" {
		return nil, fmt.Errorf("%s: no jwks_uri: Camus checks the signature of the ID token with the keys the "+
			"service publishes there", address)
	}
	for _, u := range []string{ep.AuthorizationEndpoint, ep.TokenEndpoint, ep.JWKSURI} {
		if err := checkURL(strings.SplitN(u, "?", 2)[0]); err != nil {
			return nil, fmt.Errorf("%s: endpoint %w", address, err)
		}
	}
	return &ep, nil
}

// flow is what the browser keeps (encrypted, in a cookie) while the person signs in at the service.
type flow struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"` // PKCE
	Next     string `json:"x"`
	Redirect string `json:"r"` // the redirect URI the flow began with: the token request has to name it again
}

func random() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (p *provider) redirectFor(r *http.Request) string {
	if p.redirectURL != "" {
		return p.redirectURL
	}
	return p.host.Origin(r) + p.publicPath(r, "callback")
}

// start sends the browser to the service.
func (p *provider) start(w http.ResponseWriter, r *http.Request) {
	next := auth.SafeNext(r.URL.Query().Get("next"), "")
	ep, err := p.discover(r.Context())
	if err != nil {
		p.host.Logger().Error("sign-in: the service cannot be reached", "via", p.name, "err", err)
		p.host.Refuse(w, r, p.name, auth.ReasonFailed, next)
		return
	}
	pending := flow{State: random(), Nonce: random(), Verifier: random(), Next: next, Redirect: p.redirectFor(r)}
	sealed, err := p.host.SealValue("signin:"+p.name, pending, flowTTL)
	if err != nil {
		p.host.Logger().Error("sign-in: sealing the state failed", "via", p.name, "err", err)
		p.host.Refuse(w, r, p.name, auth.ReasonFailed, next)
		return
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name:     p.cookieName(),
		Value:    sealed,
		Path:     p.publicPath(r, ""),
		MaxAge:   int(flowTTL.Seconds()),
		HttpOnly: true,
		// the service sends the browser back with a top-level GET: the cookie comes along
		SameSite: http.SameSiteLaxMode,
		Secure:   p.host.Secure(r),
	})
	challenge := sha256.Sum256([]byte(pending.Verifier))
	scope := "openid email profile"
	if p.groups != nil && p.groups.Scope != "" {
		scope += " " + p.groups.Scope
	}
	params := url.Values{
		"response_type":         {"code"},
		"client_id":             {p.clientID},
		"redirect_uri":          {pending.Redirect},
		"scope":                 {scope},
		"state":                 {pending.State},
		"nonce":                 {pending.Nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}
	if levels := p.secondFactor.ACRValues; len(levels) > 0 {
		params.Set("acr_values", strings.Join(levels, " "))
	}
	if p.google {
		params.Set("prompt", "select_account") // whoever has several Google accounts chooses the right one
		if len(p.domains) == 1 {
			params.Set("hd", p.domains[0]) // Google offers the accounts of this Workspace (the check comes afterwards)
		}
	}
	sep := "?"
	if strings.Contains(ep.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	http.Redirect(w, r, ep.AuthorizationEndpoint+sep+params.Encode(), http.StatusFound)
}

// callback receives the browser back from the service, exchanges the code for the ID token and signs the person in.
func (p *provider) callback(w http.ResponseWriter, r *http.Request) {
	log := p.host.Logger()
	var pending flow
	cookie, err := r.Cookie(p.cookieName())
	known := err == nil && p.host.OpenValue("signin:"+p.name, cookie.Value, &pending)
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name:     p.cookieName(),
		Path:     p.publicPath(r, ""),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   p.host.Secure(r),
	})
	answer := r.URL.Query()
	refuse := func(reason, why string, args ...any) {
		log.Warn("sign-in refused: "+why, append([]any{"via", p.name}, args...)...)
		p.host.Refuse(w, r, p.name, reason, pending.Next)
	}
	switch {
	case !known:
		refuse(auth.ReasonFailed, "the state of the sign-in is missing or expired (took longer than 10 minutes?)")
		return
	case answer.Get("error") == "access_denied":
		refuse(auth.ReasonCancelled, "cancelled at the service")
		return
	case answer.Get("error") != "":
		refuse(auth.ReasonFailed, "the service reports an error", "error", answer.Get("error"),
			"description", answer.Get("error_description"))
		return
	case subtle.ConstantTimeCompare([]byte(answer.Get("state")), []byte(pending.State)) != 1:
		refuse(auth.ReasonFailed, "the state does not match")
		return
	case answer.Get("code") == "":
		refuse(auth.ReasonFailed, "no code")
		return
	}
	ep, err := p.discover(r.Context())
	if err != nil {
		refuse(auth.ReasonFailed, "the service cannot be reached", "err", err)
		return
	}
	idToken, err := p.exchange(r.Context(), ep, answer.Get("code"), pending)
	if err != nil {
		refuse(auth.ReasonFailed, "the code could not be exchanged", "err", err)
		return
	}
	signedIn, err := p.verify(r.Context(), ep, idToken, pending.Nonce)
	if err != nil {
		refuse(auth.ReasonFailed, "the ID token is not valid", "err", err)
		return
	}
	if !p.admits(signedIn) {
		refuse(auth.ReasonNotAllowed, "not of the allowed domains",
			"email", signedIn.Email, "hd", signedIn.HostedDomain)
		return
	}
	factors := p.factorsOf(signedIn)
	if p.secondFactor.Required && !factors.MFA {
		refuse(auth.ReasonSecondFactor, "signed in without a second factor", "email", signedIn.Email,
			"amr", factors.Methods, "acr", factors.Level)
		return
	}
	person := auth.Person{
		Provider:      p.name,
		Subject:       signedIn.Subject,
		Email:         signedIn.Email,
		EmailVerified: bool(signedIn.EmailVerified),
		Name:          signedIn.Name,
		Groups:        p.groupsOf(signedIn),
		Factors:       factors,
	}
	p.host.Complete(w, r, person, p.create, pending.Next)
}

// exchange asks the token endpoint for the ID token of the code (with the client secret and the PKCE verifier).
func (p *provider) exchange(ctx context.Context, ep *endpoints, code string, pending flow) (string, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {pending.Redirect},
		"client_id":     {p.clientID},
		"client_secret": {p.clientSecret},
		"code_verifier": {pending.Verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var body struct {
		IDToken     string `json:"id_token"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return "", fmt.Errorf("%s: %s", ep.TokenEndpoint, res.Status)
	}
	if res.StatusCode != http.StatusOK || body.Error != "" {
		return "", fmt.Errorf("%s: %s %s %s", ep.TokenEndpoint, res.Status, body.Error, body.Description)
	}
	if body.IDToken == "" {
		return "", errors.New("the answer holds no id_token (is the scope openid allowed?)")
	}
	return body.IDToken, nil
}

// claims are the parts of the ID token the sign-in uses.
type claims struct {
	Issuer          string   `json:"iss"`
	Subject         string   `json:"sub"`
	Audience        audience `json:"aud"`
	AuthorizedParty string   `json:"azp"`
	Expiry          float64  `json:"exp"`
	IssuedAt        float64  `json:"iat"`
	Nonce           string   `json:"nonce"`
	Email           string   `json:"email"`
	EmailVerified   flexBool `json:"email_verified"`
	Name            string   `json:"name"`
	HostedDomain    string   `json:"hd"` // Google: the domain of the Workspace the account belongs to

	all map[string]any // every claim, for the one of the groups
}

// audience is a single client or a list of them. The type and how it is read are those of github.com/coreos/go-oidc
// (oidc/oidc.go; Apache License 2.0, see THIRD_PARTY_NOTICES.md).
type audience []string

func (a *audience) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*a = audience{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*a = many
	return nil
}

// flexBool reads true and "true" alike (some services send the confirmation of the address as a string).
type flexBool bool

func (f *flexBool) UnmarshalJSON(data []byte) error {
	switch strings.Trim(string(data), `"`) {
	case "true":
		*f = true
	case "false", "null":
		*f = false
	default:
		return fmt.Errorf("not a boolean: %s", data)
	}
	return nil
}

// verify checks the signature of the ID token with the keys of the service, then its claims (see claimsOf).
func (p *provider) verify(ctx context.Context, ep *endpoints, token, nonce string) (*claims, error) {
	payload, err := p.signedPayload(ctx, ep, token)
	if err != nil {
		return nil, err
	}
	return p.claimsOf(payload, nonce)
}

// claimsOf reads the payload of a signed ID token and checks issuer, audience, times and nonce.
func (p *provider) claimsOf(payload []byte, nonce string) (*claims, error) {
	var got claims
	if err := json.Unmarshal(payload, &got); err != nil {
		return nil, fmt.Errorf("payload: %w", err)
	}
	if err := json.Unmarshal(payload, &got.all); err != nil {
		return nil, fmt.Errorf("payload: %w", err)
	}
	now := p.now()
	switch {
	case !slices.Contains(p.issuers, got.Issuer):
		return nil, fmt.Errorf("issuer %q", got.Issuer)
	case !slices.Contains(got.Audience, p.clientID):
		return nil, fmt.Errorf("audience %v does not name the client", got.Audience)
	case len(got.Audience) > 1 && got.AuthorizedParty != p.clientID:
		return nil, fmt.Errorf("authorized party %q is not the client", got.AuthorizedParty)
	case got.Subject == "":
		return nil, errors.New("no subject")
	case got.Expiry == 0 || now.After(time.Unix(int64(got.Expiry), 0).Add(leeway)):
		return nil, errors.New("expired")
	case got.IssuedAt != 0 && time.Unix(int64(got.IssuedAt), 0).After(now.Add(leeway)):
		return nil, errors.New("issued in the future")
	case subtle.ConstantTimeCompare([]byte(got.Nonce), []byte(nonce)) != 1:
		return nil, errors.New("the nonce does not match")
	}
	return &got, nil
}

// admits reports whether the person may sign in here: with domains only those of them (for Google the Workspace,
// otherwise the domain of the e-mail address). An address the service does not confirm (Microsoft Entra ID confirms
// none) admits by its domain as well, since it finds or makes no account until a link to it confirms it (see auth's
// through.go); an account linked to the person already signs in by the ID, with the domain of the address as given.
func (p *provider) admits(token *claims) bool {
	if len(p.domains) == 0 {
		return true
	}
	domain := strings.ToLower(token.HostedDomain)
	if !p.google {
		_, at, ok := strings.Cut(strings.ToLower(token.Email), "@")
		if !ok {
			return false
		}
		domain = at
	}
	return slices.Contains(p.domains, domain)
}

// factorsOf returns how the person proved who they are at the service, as the ID token says: the methods of its claim
// amr (at most maxMethods), the level of its claim acr, and whether that counts as a second factor.
func (p *provider) factorsOf(token *claims) authz.Factors {
	var factors authz.Factors
	for _, method := range claimValues(token.all, "amr") {
		if len(factors.Methods) < maxMethods && method != "" && len(method) <= maxMethod {
			factors.Methods = append(factors.Methods, method)
		}
	}
	switch level := token.all["acr"].(type) {
	case string:
		factors.Level = level
	case float64: // some services give the level as a number
		factors.Level = strconv.FormatFloat(level, 'f', -1, 64)
	}
	if len(factors.Level) > maxMethod {
		factors.Level = ""
	}
	factors.MFA = slices.ContainsFunc(factors.Methods, func(method string) bool {
		return slices.Contains(p.secondFactor.AMR, method)
	}) || factors.Level != "" && slices.Contains(p.secondFactor.ACR, factors.Level)
	return factors
}

// groupsOf returns the groups of Camus the values of the claim put the person in; nil if the provider maps none.
func (p *provider) groupsOf(token *claims) []string {
	if p.groups == nil {
		return nil
	}
	groups := []string{}
	var unmapped []string
	for _, value := range claimValues(token.all, p.groups.Claim) {
		switch group, ok := p.groups.Map[value]; {
		case !ok:
			unmapped = append(unmapped, value)
		case !slices.Contains(groups, group):
			groups = append(groups, group)
		}
	}
	if len(unmapped) > 0 {
		p.host.Logger().Debug("sign-in: values of the claim that map to no group", "via", p.name,
			"claim", p.groups.Claim, "values", unmapped)
	}
	return groups
}

// claimValues returns the strings of the claim of that name: a string or a list of them, at the top level or, by the
// dots in the name, nested.
func claimValues(all map[string]any, name string) []string {
	value, ok := all[name]
	if !ok {
		var node any = all
		for _, key := range strings.Split(name, ".") {
			object, isObject := node.(map[string]any)
			if !isObject {
				return nil
			}
			node = object[key]
		}
		value = node
	}
	switch v := value.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, item := range v {
			if s, isString := item.(string); isString {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
