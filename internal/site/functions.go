package site

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// The functions of the live server for the visitors of a site: their accounts, the subscriptions, the script of the
// visitor statistics, the feeds of the channels, the routes of the plugins and the probes. They lie below a path of
// their own on every host of the site (Site.FunctionsPrefix), so that every other address of a host is a page or a
// file of the site, and nothing on it is named after Camus: below /_camus/ lies only the editorial server.

// DefaultFunctionsPrefix is the path of the functions on a site that names none, and on a request for no site at all
// (the probes of Kubernetes and of a load balancer, which ask for an address).
const DefaultFunctionsPrefix = "/-/"

// functionsPrefixShape is a path of one or more folders, each a word of the characters an address keeps as they are
// (no dot at the start: "." and ".." are no folders, and .well-known is the place of others).
var functionsPrefixShape = regexp.MustCompile(`^(/[A-Za-z0-9_~-][A-Za-z0-9._~-]*)+/$`)

// reservedFolders are the first folders of the addresses of a host that are taken already: the editorial server, the
// library and the files of the theme.
var reservedFolders = []string{"_camus", strings.TrimPrefix(LibraryPath, "/"), "assets"}

// Functions is the path below which the live server answers the visitors of the site with its functions, starting and
// ending with "/": the site's FunctionsPrefix, else DefaultFunctionsPrefix.
func (s *Site) Functions() string {
	if s == nil || s.FunctionsPrefix == "" {
		return DefaultFunctionsPrefix
	}
	return s.FunctionsPrefix
}

// FunctionPath is the address of a function of the live server on the hosts of the site: FunctionPath("account/") is
// "/-/account/" where the site names no prefix of its own.
func (s *Site) FunctionPath(function string) string {
	return s.Functions() + strings.TrimPrefix(function, "/")
}

// UnderFunctions says whether an address on a host of the site lies below its functions, where no page can be.
func (s *Site) UnderFunctions(requestPath string) bool {
	return strings.HasPrefix(requestPath, s.Functions())
}

// BehindFunctions says whether a path of the site (relative to its root, such as /-/about.yaml) is on its hosts below
// the prefix of its functions, where the live server answers instead of a page or a file.
func (s *Site) BehindFunctions(sitePath string) bool {
	_, address := s.Served(sitePath)
	return s.UnderFunctions(address)
}

// FunctionFolders are the folders of the site (relative to its root) whose pages and files would be on its hosts below
// the prefix of its functions: that of the prefix, and the same in the folder of each language with hosts of its own.
func (s *Site) FunctionFolders() []string {
	folder := strings.TrimSuffix(s.Functions(), "/")
	out := []string{folder}
	for _, lang := range s.Languages {
		if _, own := s.LanguageHosts[lang]; own {
			out = append(out, "/"+lang+folder)
		}
	}
	return out
}

// normalizeFunctions checks the prefix of the functions; the default is written as none.
func (s *Site) normalizeFunctions() error {
	prefix := s.FunctionsPrefix
	if prefix == "" || prefix == DefaultFunctionsPrefix {
		s.FunctionsPrefix = ""
		return nil
	}
	if !functionsPrefixShape.MatchString(prefix) {
		return fmt.Errorf("invalid functions_prefix %q (a folder that starts and ends with /, such as /-/ or /_site/)",
			prefix)
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(prefix, "/"), "/")
	for _, reserved := range reservedFolders {
		if strings.EqualFold(first, reserved) {
			return fmt.Errorf("functions_prefix %s: /%s/ is taken already (by the editorial server, the library "+
				"or the files of the theme)", prefix, reserved)
		}
	}
	if s.IsLanguageFolder(first) {
		return fmt.Errorf("functions_prefix %s: /%s/ is the folder of the pages in a language of the site",
			prefix, first)
	}
	return nil
}

// functionsKey keeps the prefix a request for a function came with (see ForFunction).
type functionsKey struct{}

// ForFunction is the request for a function as the live server hands it to the handler of the function: at the
// address below the prefix, as "/account/" for "/-/account/" (prefix "/-/"), so that the handlers answer every site
// alike. PublicPath gives the address the browser asked for.
func ForFunction(r *http.Request, prefix string) *http.Request {
	inner := r.Clone(context.WithValue(r.Context(), functionsKey{}, prefix))
	inner.URL.Path = "/" + strings.TrimPrefix(r.URL.Path, prefix)
	if r.URL.RawPath != "" {
		inner.URL.RawPath = "/" + strings.TrimPrefix(r.URL.RawPath, prefix)
	}
	return inner
}

// PublicPath is the path of a request on the hosts of its site, as r.URL.Path: that of a request for a function with
// its prefix again (see ForFunction), that of every other as it is.
func PublicPath(r *http.Request) string {
	if prefix, ok := r.Context().Value(functionsKey{}).(string); ok {
		return prefix + strings.TrimPrefix(r.URL.Path, "/")
	}
	return r.URL.Path
}
