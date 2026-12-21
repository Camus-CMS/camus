package schema

import (
	_ "embed"
	"fmt"
	"strings"
	"sync"

	"github.com/goccy/go-yaml"
)

//go:embed core.yaml
var coreYAML []byte

var (
	coreOnce   sync.Once
	coreSource *Source
)

// Core returns the definitions of the core of Camus (core.yaml): the page types, the shared metadata and the content
// elements every site has, whatever its theme. The file is part of the binary and checked by the tests; it is read
// once, and a broken one panics.
func Core() *Source {
	coreOnce.Do(func() {
		source, err := ParseSource("core", coreYAML)
		if err != nil {
			panic(err)
		}
		if problems := source.Problems(); len(problems) > 0 {
			panic(fmt.Sprintf("schema: core.yaml: %s", strings.Join(problems, "; ")))
		}
		coreSource = source
	})
	return coreSource
}

// ParseSource reads the sections meta, types, elements, element_categories, element_display, files, folders and
// translations of a YAML document (and those that add to another source, see Source); any other key is an error.
func ParseSource(name string, data []byte) (*Source, error) {
	var s Source
	if err := yaml.UnmarshalWithOptions(data, &s, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("schema: %s: %w", name, err)
	}
	s.Name = name
	return &s, nil
}
