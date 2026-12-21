package config

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"time"

	"github.com/camus-cms/camus/internal/catalog"
)

// Catalog is where the editorial server finds extensions and themes to install (see docs/CATALOG.md): the catalogs it
// trusts, each with its keys. None by default: until the official catalog runs, every source is configured. Check is
// how often the editorial server looks at them for newer versions of the packages installed from them and for
// withdrawn ones, and so how soon a version a catalog switches off is out of service (default 1h; 0: only when the view
// of the catalog opens, and nobody hears of them by e-mail).
type Catalog struct {
	Sources []CatalogSource `yaml:"sources"`
	Check   string          `yaml:"check"`
}

// defaultCatalogCheck is how often the editorial server looks at the catalogs when the configuration does not say.
// An index unchanged is not sent again (If-None-Match), so an hour costs the catalog little.
const defaultCatalogCheck = time.Hour

// CheckEvery is how often the editorial server looks at the catalogs (see Check); 0: not in the background.
func (c Catalog) CheckEvery() time.Duration {
	if c.Check == "" {
		return defaultCatalogCheck
	}
	every, _ := time.ParseDuration(c.Check) // checked by validate
	return every
}

// CatalogSource is a catalog: the address of its index (packages.json, of https or http), or a folder of this machine
// with the ZIPs of its packages, whose index Camus makes itself; and the keys that sign its packages, by their ID, each
// the base64 of its DER as camus package keygen prints it. Camus installs only what one of them signed. Builders are
// the keys of the pipelines that build its packages, named the same way: where there are any, Camus installs only a
// version whose build one of them signed as well (see catalog.Build). A folder may instead be unsigned, for the
// development of packages: Camus then takes its ZIPs as they are. MinAge is how long a version has to be in the
// catalog before it is offered as an update or installed as the newest (default 72h for an address, 0 for a folder;
// see catalog.Client.AvailableAt).
type CatalogSource struct {
	URL      string            `yaml:"url"`
	Dir      string            `yaml:"dir"`
	Keys     map[string]string `yaml:"keys"`
	Builders map[string]string `yaml:"builders"`
	Unsigned bool              `yaml:"unsigned"`
	MinAge   string            `yaml:"min_age"`
}

// defaultMinAge is how long a version of a catalog at an address waits before it is offered as an update: long enough
// for the catalog to withdraw what was published by somebody who should not have.
const defaultMinAge = 72 * time.Hour

// CatalogSources are the sources of the catalog with their keys read.
func (c Catalog) CatalogSources() ([]catalog.Source, error) {
	var out []catalog.Source
	for i, source := range c.Sources {
		read, err := source.read()
		if err != nil {
			return nil, fmt.Errorf("catalog.sources[%d]: %w", i, err)
		}
		for _, other := range out {
			if other.Address() == read.Address() {
				return nil, fmt.Errorf("catalog.sources[%d]: %s is named twice", i, read.Address())
			}
		}
		out = append(out, *read)
	}
	return out, nil
}

// read is the source with its keys read.
func (s CatalogSource) read() (*catalog.Source, error) {
	switch {
	case (s.URL == "") == (s.Dir == ""):
		return nil, errors.New("give either url, the address of an index, or dir, a folder of packages")
	case s.URL != "":
		u, err := url.Parse(s.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil ||
			u.Fragment != "" {
			return nil, fmt.Errorf("url %q is no address of https or http (without a user and a fragment)", s.URL)
		}
		if s.Unsigned {
			return nil, errors.New("only a folder (dir) can be unsigned")
		}
	case s.Unsigned && (len(s.Keys) > 0 || len(s.Builders) > 0):
		return nil, errors.New("an unsigned folder has no keys and no builders")
	}
	if len(s.Keys) == 0 && !s.Unsigned {
		return nil, errors.New("keys are missing; Camus installs only what a key of the catalog signed (a folder " +
			"for the development of packages can be unsigned: true)")
	}
	read := &catalog.Source{URL: s.URL, Dir: s.Dir, Unsigned: s.Unsigned}
	switch {
	case s.MinAge != "":
		minAge, err := time.ParseDuration(s.MinAge)
		if err != nil || minAge < 0 {
			return nil, fmt.Errorf(
				"min_age: %q is no duration (72h, for instance; 0: a new version is offered at once)", s.MinAge)
		}
		read.MinAge = minAge
	case s.URL != "":
		read.MinAge = defaultMinAge
	}
	var err error
	if read.Keys, err = publicKeys(s.Keys); err != nil {
		return nil, fmt.Errorf("keys: %w", err)
	}
	if read.Builders, err = publicKeys(s.Builders); err != nil {
		return nil, fmt.Errorf("builders: %w", err)
	}
	return read, nil
}

// publicKeys are the keys by their ID, sorted by it.
func publicKeys(encoded map[string]string) ([]*catalog.PublicKey, error) {
	ids := make([]string, 0, len(encoded))
	for id := range encoded {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []*catalog.PublicKey
	for _, id := range ids {
		key, err := catalog.ParsePublicKey(id, encoded[id])
		if err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, nil
}

// validate checks the sources. Only the editorial server talks to a catalog; the others ignore them.
func (c Catalog) validate() error {
	if c.Check != "" {
		if every, err := time.ParseDuration(c.Check); err != nil || every < 0 {
			return fmt.Errorf("catalog.check: %q is no duration (1h, for instance; 0: only when the view opens)",
				c.Check)
		}
	}
	_, err := c.CatalogSources()
	return err
}
