package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
)

// Record is what a server records of its configuration when it starts (the details "config" of
// audit.ActionServerStart): the file it read with its SHA-256, and each section of the file, a key at the top such as
// authz, listen or the section of a package (see RegisterSection), with its value as the file writes it, before the
// defaults, and the hash of that value; and the settings given instead of the file (Overrides). So the log of a server
// shows with which rules it ran, and whoever keeps the records sees what changed from one start to the next (see
// Changes).
//
// The hash of a section is SHA-256 over its value in JSON, with the keys of each mapping in order and nothing escaped
// for HTML: a comment, the order of the keys or another way of writing YAML changes the hash of the file, not that of
// a section. A secret never stands in the configuration (see Secret), and Load refuses a setting of free text whose
// name says it holds one (see checkNoSecret): the record holds none.
type Record struct {
	File     string                     `json:"file"`
	SHA256   string                     `json:"sha256"`
	Sections map[string]RecordedSection `json:"sections"`
	// Overrides are the settings given instead of the file, by their key (mode, listen, live.listen): by the command
	// line or its variables of the environment (CAMUS_MODE, CAMUS_LISTEN, CAMUS_LIVE_LISTEN), or for the live server
	// beside the editorial server.
	Overrides map[string]string `json:"overrides,omitempty"`
	// Changed and Since are for whoever keeps the records, as the audit log of a program does: the sections that
	// differ from the record of the previous start of the same mode (see Changes), and the time of that start. Load
	// leaves them empty.
	Changed []string `json:"changed,omitempty"`
	Since   string   `json:"since,omitempty"`
}

// RecordedSection is a section of the configuration in its Record: its value as JSON, and the SHA-256 of that JSON.
type RecordedSection struct {
	SHA256 string          `json:"sha256"`
	Value  json.RawMessage `json:"value"`
}

// Changes are the sections whose values differ from those of an earlier record, with those added and those removed,
// in order. A section of which the earlier record or this one has a setting given instead of the file, and the
// other another or none, counts as changed too: live for live.listen.
func (r Record) Changes(earlier Record) []string {
	changed := map[string]bool{}
	for name, section := range r.Sections {
		changed[name] = earlier.Sections[name].SHA256 != section.SHA256
	}
	for name := range earlier.Sections {
		if _, ok := r.Sections[name]; !ok {
			changed[name] = true
		}
	}
	for key := range maps.Keys(r.Overrides) {
		if r.Overrides[key] != earlier.Overrides[key] {
			section, _, _ := strings.Cut(key, ".")
			changed[section] = true
		}
	}
	for key := range maps.Keys(earlier.Overrides) {
		if _, ok := r.Overrides[key]; !ok {
			section, _, _ := strings.Cut(key, ".")
			changed[section] = true
		}
	}
	var names []string
	for name, is := range changed {
		if is {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Record is the record of the configuration for the start of a server (see Record); the zero Record for one that Load
// did not read.
func (c *Config) Record() Record { return c.record }

// Override sets a setting given instead of the file, listen or live.listen, and notes it in the record (see
// Record.Overrides); the mode is given to Load.
func (c *Config) Override(key, value string) {
	switch key {
	case "listen":
		c.Listen = value
	case "live.listen":
		c.Live.Listen = value
	default:
		panic("config: Override of a setting that cannot be given instead of the file: " + key)
	}
	c.record.override(key, value)
}

func (r *Record) override(key, value string) {
	if r.Overrides == nil {
		r.Overrides = map[string]string{}
	}
	r.Overrides[key] = value
}

// newRecord is the record of the configuration data read from the file at path (see Record).
func newRecord(path string, data []byte) (Record, error) {
	sum := sha256.Sum256(data)
	record := Record{File: path, SHA256: hex.EncodeToString(sum[:]), Sections: map[string]RecordedSection{}}
	if absolute, err := filepath.Abs(path); err == nil {
		record.File = absolute
	}
	var sections map[string]any // the whole document at once: an alias may name an anchor in another section
	if err := yaml.Unmarshal(data, &sections); err != nil {
		return Record{}, err
	}
	for name, value := range sections {
		var text bytes.Buffer
		encoder := json.NewEncoder(&text)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(value); err != nil {
			return Record{}, fmt.Errorf("%s: the section cannot be recorded: %w", name, err)
		}
		value := bytes.TrimSuffix(text.Bytes(), []byte("\n"))
		sum := sha256.Sum256(value)
		record.Sections[name] = RecordedSection{SHA256: hex.EncodeToString(sum[:]), Value: value}
	}
	return record, nil
}

// secretName is the name of a setting that holds a secret, by its end: api_key, ACCESS_TOKEN, client_secret,
// DB_PASSWORD, credentials.
var secretName = regexp.MustCompile(`(?i)(key|token|secret|password|passwd|credentials?)$`)

// checkNoSecret refuses a setting of free text or an environment variable of a plugin whose name says that it holds a
// secret: the configuration holds none, as every start records it (see Record), in an audit log that may keep it for
// years. key names the setting, instead the setting that takes the secret from elsewhere.
func checkNoSecret(key, name, instead string) error {
	if !secretName.MatchString(name) {
		return nil
	}
	return fmt.Errorf("%s: %s names a secret, which never stands in the configuration, as every start records it; "+
		"%s", key, name, instead)
}
