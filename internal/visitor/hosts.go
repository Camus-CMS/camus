package visitor

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/site"
)

// The hosts of the languages (see site.Site.LanguageHosts): on the live server a further language may have hosts of its
// own, which show the pages of its folder without the folder (example.com/account is /en/account). The accounts keep
// to the hosts a request came on: its paths are read in the folder of their language, the forms and their answers stay
// there (the account page of a language on other hosts is not one of them: the page of the server at Path stands in),
// and the e-mails a visitor asks for there are in that language and lead back there.
//
// A session is a cookie of the host it was made on. So a sign-in on one of them goes through the others before it
// goes on (see carry): each takes the session over with a key that holds for carryTTL and once. Signing out ends every
// session anyway, with the epoch of the account.
//
// A passkey is for one host, the RP ID. On these sites it is the host of the public address of the site (base_url), on
// every one of its hosts: that host names the others in /.well-known/webauthn (see relatedOrigins), so that a browser
// on them makes and uses the passkeys of that host (WebAuthn Level 3, Related Origin Requests), and one passkey signs
// in on all of them. A browser that cannot (or does not reach that address) makes and uses those of its own host
// instead, which the server takes as well (see webauthn.Pending.For); such a passkey holds on that host only.

const (
	// RelatedOriginsPath is where the host of the passkeys of a site names its other hosts (see relatedOrigins).
	RelatedOriginsPath = "/.well-known/webauthn"
	// carryTTL is how long the key of a session holds that goes on to the next hosts.
	carryTTL = 2 * time.Minute
	// purposeCarry is the purpose of that key.
	purposeCarry = "visitor-carry:"
)

// hostsOf says on which hosts a request came where those of the languages count (Config.HostLanguage): the language
// whose hosts they are, "" for those of the site; false where the folders count (the editorial server, a site whose
// languages have no hosts of their own).
func (s *Service) hostsOf(r *http.Request, st *site.Site) (string, bool) {
	if s.cfg.HostLanguage == nil || !st.HasLanguageHosts() {
		return "", false
	}
	return s.cfg.HostLanguage(r), true
}

// sitePath is the path of the site that a path of the request names: in the folder of the language whose hosts it came
// on.
func (s *Service) sitePath(r *http.Request, st *site.Site, requestPath string) string {
	if lang, ok := s.hostsOf(r, st); ok {
		return st.HostPath(lang, requestPath)
	}
	return requestPath
}

// address is where a path of the site is for the request: its path, where the hosts of the request show it (without
// the folder of their language), else its address on the hosts that do.
func (s *Service) address(r *http.Request, st *site.Site, sitePath string) string {
	if lang, ok := s.hostsOf(r, st); ok {
		return st.Address(sitePath, lang)
	}
	return sitePath
}

// languageOf is the language of a path of the request (see sitePath).
func (s *Service) languageOf(r *http.Request, st *site.Site, requestPath string) string {
	return st.LanguageOf(s.sitePath(r, st, requestPath))
}

// home is the address of the home page of a language for the request.
func (s *Service) home(r *http.Request, st *site.Site, lang string) string {
	return s.address(r, st, st.LanguageRoot(lang))
}

// accountFor is the account page of the site in the language (see Offer.AccountFor) among those the hosts of the
// request show; false: none, and the page of the server at Path has the forms.
func (s *Service) accountFor(r *http.Request, st *site.Site, lang string) (Page, bool) {
	offer := s.offer(r, st)
	if hostLang, ok := s.hostsOf(r, st); ok {
		here := st.HostLanguage(hostLang)
		offer.Account = slices.DeleteFunc(slices.Clone(offer.Account), func(page Page) bool {
			served, _ := st.Served(page.Path)
			return served != here
		})
	}
	return offer.AccountFor(lang)
}

// hostsLanguage is the language of the hosts a request came on, where a language has hosts of its own, else the
// language of the site: that of the e-mails it asks for.
func (s *Service) hostsLanguage(r *http.Request, st *site.Site) string {
	if lang, ok := s.hostsOf(r, st); ok && lang != "" {
		return lang
	}
	return st.Language()
}

// rpID is the RP ID of the passkeys of the site for the request: where the hosts of its languages count, the host of
// the public address of the site; "" elsewhere, the host of the request.
func (s *Service) rpID(r *http.Request, st *site.Site) string {
	if _, ok := s.hostsOf(r, st); !ok {
		return ""
	}
	return site.HostOf(st.BaseURL)
}

// relatedOrigins answers /.well-known/webauthn on the host of the public address of a site whose languages have hosts
// of their own (see rpID): the origins of its hosts, whose browsers may use its passkeys. Elsewhere there is none.
func (s *Service) relatedOrigins(w http.ResponseWriter, r *http.Request, st *site.Site) {
	rpID := s.rpID(r, st)
	if rpID == "" || site.HostOf(auth.Origin(r, s.cfg.TrustForwarded)) != rpID {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_ = json.NewEncoder(w).Encode(struct {
		Origins []string `json:"origins"`
	}{originsOf(st)})
}

// originsOf are the origins of the hosts of a site: those of its public addresses (its own, then those of its
// languages in their order) and of each host it names in full (not *.example.com, no IP address), with the scheme and
// the port of the public address it goes with.
func originsOf(st *site.Site) []string {
	var out []string
	add := func(base string, hosts []string) {
		address, err := url.Parse(base)
		if err != nil || address.Host == "" {
			return
		}
		origins := []string{address.Scheme + "://" + strings.ToLower(address.Host)}
		for _, host := range hosts {
			if strings.HasPrefix(host, "*.") || net.ParseIP(host) != nil {
				continue
			}
			if port := address.Port(); port != "" {
				host = net.JoinHostPort(host, port)
			}
			origins = append(origins, address.Scheme+"://"+host)
		}
		for _, origin := range origins {
			if !slices.Contains(out, origin) {
				out = append(out, origin)
			}
		}
	}
	add(st.BaseURL, st.Hosts)
	for _, lang := range st.Languages {
		if own, ok := st.LanguageHosts[lang]; ok {
			add(own.BaseURL, own.Hosts)
		}
	}
	return out
}

// ---- A sign-in goes through the other hosts ------------------------------------------------------------------

// carried is what the key of a session that goes on to the next hosts holds: the session cookie, the public addresses
// of the hosts still to take it (the first is the one the key is for), and where the browser ends.
type carried struct {
	Session string   `json:"s"`
	Hosts   []string `json:"h"`
	Next    string   `json:"n"`
}

// redirect sends the browser on to location; an answer that signed it in (its session cookie) goes through the other
// hosts of the site first, where they count (see carry).
func (s *Service) redirect(w http.ResponseWriter, r *http.Request, st *site.Site, location string) {
	if session := issued(w); session != "" {
		if first := s.carry(r, st, session, location); first != "" {
			w.Header().Set("Referrer-Policy", "no-referrer")
			location = first
		}
	}
	http.Redirect(w, r, location, http.StatusSeeOther) //nolint:gosec // G710: an address of the site
}

// issued is the session cookie the answer sets, or "": it sets none, or ends one.
func issued(w http.ResponseWriter) string {
	for _, line := range w.Header().Values("Set-Cookie") {
		if cookie, err := http.ParseSetCookie(line); err == nil && cookie.Name == cookieName && cookie.MaxAge >= 0 {
			return cookie.Value
		}
	}
	return ""
}

// carry is the first of the other hosts of the site the session goes to, with location (on the hosts of the request)
// where it ends; "" where the hosts of the languages do not count, or there is no other.
func (s *Service) carry(r *http.Request, st *site.Site, session, location string) string {
	lang, ok := s.hostsOf(r, st)
	if !ok {
		return ""
	}
	here := site.HostOf(auth.Origin(r, s.cfg.TrustForwarded))
	var hosts []string
	for _, address := range hostAddresses(st) {
		if site.HostOf(address) != here {
			hosts = append(hosts, address)
		}
	}
	if len(hosts) == 0 {
		return ""
	}
	if strings.HasPrefix(location, "/") && !strings.HasPrefix(location, "//") {
		location = st.BaseURLOf(lang) + location
	}
	return s.carryLink(st, carried{Session: session, Hosts: hosts, Next: location})
}

// hostAddresses are the public addresses of the hosts of a site: its own, then those of its languages that have
// hosts of their own, in the order of the languages.
func hostAddresses(st *site.Site) []string {
	out := []string{st.BaseURL}
	for _, lang := range st.Languages {
		if own, ok := st.LanguageHosts[lang]; ok {
			out = append(out, own.BaseURL)
		}
	}
	return out
}

// carryLink is the address on the first host of what that carries, with its key; "" where it cannot be sealed.
func (s *Service) carryLink(st *site.Site, what carried) string {
	key, err := s.sessions.SealValue(purposeCarry+st.Name, what, carryTTL)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(what.Hosts[0], "/") + st.FunctionPath(Function+"carry") + "?" +
		url.Values{"key": {key}}.Encode()
}

// takeOver takes over the session that goes through the hosts of the site, on the host its key is for and once, and
// sends the browser on to the next host, or where it ends.
func (s *Service) takeOver(w http.ResponseWriter, r *http.Request, st *site.Site) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	key := r.URL.Query().Get("key")
	var what carried
	if !s.sessions.OpenValue(purposeCarry+st.Name, key, &what) || len(what.Hosts) == 0 ||
		site.HostOf(what.Hosts[0]) != site.HostOf(auth.Origin(r, s.cfg.TrustForwarded)) {
		http.Error(w, "the link is not valid", http.StatusBadRequest)
		return
	}
	var claims session
	if !s.sessions.OpenValue("visitor:"+st.Name, what.Session, &claims) ||
		!s.spend(r.Context(), purposeCarry+key, s.cfg.Now().Add(carryTTL+time.Minute)) {
		http.Error(w, "the link is not valid", http.StatusBadRequest)
		return
	}
	if left := s.cfg.SessionTTL - s.cfg.Now().Sub(time.Unix(claims.At, 0)); left > 0 {
		http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
			Name: cookieName, Value: what.Session, Path: "/", MaxAge: int(left.Seconds()),
			Expires: s.cfg.Now().Add(left), HttpOnly: true, SameSite: http.SameSiteLaxMode,
			Secure: s.sessions.Secure(r),
		})
	}
	location := what.Next
	if len(what.Hosts) > 1 {
		what.Hosts = what.Hosts[1:]
		if next := s.carryLink(st, what); next != "" {
			location = next
		}
	}
	http.Redirect(w, r, location, http.StatusSeeOther)
}
