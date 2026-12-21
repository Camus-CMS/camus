package config

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

var (
	sectionsMu sync.Mutex
	sections   = map[string]bool{}
	checks     []func(*Config) error
)

// RegisterSection makes a section of the configuration known that a package of a program of its own reads (see
// Config.Section), usually in the init function of the package. The configuration is read strictly: a section nobody
// registered is an error, as is a field the package does not know. A name registered twice, or one that Camus uses
// itself, is a programming error.
func RegisterSection(name string) {
	sectionsMu.Lock()
	defer sectionsMu.Unlock()
	if sections[name] || ownSection(name) {
		panic("config: RegisterSection called twice, or for a section of Camus: " + name)
	}
	sections[name] = true
}

// RegisterCheck makes a check of a program of its own known, usually in the init function of a package: Load refuses a
// configuration the check returns an error for, such as one that switches off what the program relies on. It runs
// after the configuration of Camus was found valid.
func RegisterCheck(check func(*Config) error) {
	sectionsMu.Lock()
	defer sectionsMu.Unlock()
	if check == nil {
		panic("config: RegisterCheck called without a check")
	}
	checks = append(checks, check)
}

// check runs the checks of the program (see RegisterCheck).
func (c *Config) check() error {
	sectionsMu.Lock()
	registered := slices.Clone(checks)
	sectionsMu.Unlock()
	for _, check := range registered {
		if err := check(c); err != nil {
			return err
		}
	}
	return nil
}

// ownSection reports whether Config has a section of the name itself.
func ownSection(name string) bool {
	return slices.Contains(yamlFields, name)
}

// Section reads the section name (see RegisterSection) into value, a pointer, strictly: a field value does not have is
// an error. A section the configuration leaves out leaves value as it is.
func (c *Config) Section(name string, value any) error {
	sectionsMu.Lock()
	registered := sections[name]
	sectionsMu.Unlock()
	if !registered {
		return fmt.Errorf("config: no section %q is registered", name)
	}
	node := c.sections[name]
	if node == nil {
		return nil
	}
	if err := yaml.NodeToValue(node, value, yaml.Strict()); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// decode reads the configuration in b into cfg strictly, but for the registered sections, which it keeps in
// cfg.sections for Section.
func decode(b []byte, cfg *Config) error {
	file, err := parser.ParseBytes(b, 0)
	if err != nil {
		return err
	}
	if len(file.Docs) == 0 || file.Docs[0].Body == nil {
		return nil
	}
	sectionsMu.Lock()
	defer sectionsMu.Unlock()
	keep := func(value *ast.MappingValueNode) bool { // false: a registered section, kept for Section
		name := keyName(value.Key)
		if !sections[name] {
			return true
		}
		if cfg.sections == nil {
			cfg.sections = map[string]ast.Node{}
		}
		cfg.sections[name] = value.Value
		return false
	}
	switch body := file.Docs[0].Body.(type) {
	case *ast.MappingNode:
		own := *body
		own.Values = nil
		for _, value := range body.Values {
			if keep(value) {
				own.Values = append(own.Values, value)
			}
		}
		return yaml.NodeToValue(&own, cfg, yaml.Strict())
	case *ast.MappingValueNode:
		if !keep(body) {
			return nil
		}
	}
	return yaml.NodeToValue(file.Docs[0].Body, cfg, yaml.Strict())
}

// keyName is the name a key of a mapping gives, without quotes.
func keyName(key ast.MapKeyNode) string {
	if text, ok := key.(*ast.StringNode); ok {
		return text.Value
	}
	return key.String()
}

// yamlFields are the names of the sections of Config.
var yamlFields = func() []string {
	var names []string
	typ := reflect.TypeFor[Config]()
	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("yaml"), ",")
		if name != "" && name != "-" {
			names = append(names, name)
		}
	}
	return names
}()
