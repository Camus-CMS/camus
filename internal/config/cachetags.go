package config

import (
	"fmt"
	"net/textproto"
	"regexp"
	"strings"
)

// CacheTags is how the live servers name what a response shows, for a CDN that empties its cache by tag (see package
// cachetag): in the header Header, the tags separated by Separator, at most Max of them.
type CacheTags struct {
	// Header names the tags: Cache-Tag (Cloudflare, Bunny, KeyCDN; CloudFront reads the header its CacheTagConfig
	// names), Surrogate-Key (Fastly), Edge-Cache-Tag (Akamai). Empty: no tags.
	Header string `yaml:"header"`
	// Separator goes between the tags (default ",", a space for Surrogate-Key).
	Separator string `yaml:"separator"`
	// Max is how many tags a response carries at most (default 50, as many as CloudFront keeps; Akamai keeps 128).
	Max int `yaml:"max"`
}

// headerName is a name of a header of HTTP.
var headerName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// defaultMaxTags is how many tags a response carries at most, unless the configuration says otherwise.
const defaultMaxTags = 50

func (t *CacheTags) defaults() {
	if t.Header == "" {
		return
	}
	t.Header = textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(t.Header))
	if t.Separator == "" {
		t.Separator = ","
		if t.Header == "Surrogate-Key" {
			t.Separator = " "
		}
	}
	if t.Max == 0 {
		t.Max = defaultMaxTags
	}
}

func (t *CacheTags) validate() error {
	if t.Header == "" {
		return nil
	}
	if !headerName.MatchString(t.Header) {
		return fmt.Errorf("live.cache_tags.header: %q is no name of a header", t.Header)
	}
	if t.Separator != "," && t.Separator != " " {
		return fmt.Errorf("live.cache_tags.separator: %q, not \",\" or \" \"", t.Separator)
	}
	if t.Max < 2 {
		return fmt.Errorf("live.cache_tags.max: %d; a response carries the tag of its site and at least one more",
			t.Max)
	}
	return nil
}

// Enabled says whether the live servers name what their responses show.
func (t CacheTags) Enabled() bool { return t.Header != "" }
