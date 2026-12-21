package server

import (
	"net/http"
	"strings"

	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/telemetry"
)

// The functions for the visitors of a site (the accounts, the subscriptions, the script of the statistics, the feeds of
// the channels, the routes of the plugins, the probes) lie below the prefix of the site on its hosts
// (site.Site.Functions, /-/ by default): every other address there is a page or a file of the site, and nothing of the
// live server is below /_camus/, which is the editorial server's. Their handlers answer at the addresses below the
// prefix ("/account/"), alike for every site (see site.ForFunction).

// functionsFirst sends a request below the prefix of its site to the functions, and every other on to next. A request
// on a host that names no site (an address, as the probes of Kubernetes and of a load balancer ask for) has the
// functions below site.DefaultFunctionsPrefix as well, whatever the prefix of the default site.
func functionsFirst(
	siteOf func(*http.Request) (*site.Site, bool), functions http.Handler, next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contentSite, explicit := siteOf(r)
		prefix := contentSite.Functions()
		if !strings.HasPrefix(r.URL.Path, prefix) {
			if explicit || !strings.HasPrefix(r.URL.Path, site.DefaultFunctionsPrefix) {
				next.ServeHTTP(w, r)
				return
			}
			prefix = site.DefaultFunctionsPrefix
		}
		if info := telemetry.From(r.Context()); info != nil {
			info.Kind = telemetry.KindOther
		}
		functions.ServeHTTP(w, site.ForFunction(r, prefix))
	})
}

// siteOf is the site of a request on the live server, in the release it serves, and whether the host names it; nil
// before the first release.
func (a *ActiveSource) siteOf(r *http.Request) (*site.Site, bool) {
	_, sites, err := a.For(r)
	if err != nil || sites == nil {
		return nil, false
	}
	return sites.ResolveExplicit(r)
}

// editorialSiteOf is the site of a request on the editorial server: that of its host, else the one the preview shows
// (see previewOverride).
func editorialSiteOf(sites site.Provider) func(*http.Request) (*site.Site, bool) {
	chosen := previewOverride(sites)
	return func(r *http.Request) (*site.Site, bool) {
		contentSite, explicit := sites.Registry().ResolveExplicit(r)
		if !explicit {
			if preview := chosen(r, false); preview != nil {
				return preview, true
			}
		}
		return contentSite, explicit
	}
}
