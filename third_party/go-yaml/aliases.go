package yaml

// Changed for Camus: this file, and its calls in decode.go (parse, DecodeFromNodeContext).
//
// The decoder gives each alias the value of its anchor, shared, so a document of a few hundred bytes whose anchors
// each name the one before several times (a "billion laughs") decodes fast into a small graph of shared values. Each
// walk through those values goes through every copy, though: writing them as JSON or YAML, looking for the links of a
// page. Ten levels of ten aliases are ten billion copies, which no server survives. checkAliases counts the values of
// a file with its aliases written out, each anchor once, and refuses the file before it is decoded where the aliases
// add more than maxAliasValues values, or more than aliasRatio times the values of the file itself where that is more.
// A few aliases, as a configuration uses them, are read as before.

import (
	"errors"
	"fmt"

	"github.com/goccy/go-yaml/ast"
)

const (
	maxAliasValues = 100_000
	aliasRatio     = 10
)

// ErrExcessiveAliasing is the error of a document whose aliases, written out, would make it too large.
var ErrExcessiveAliasing = errors.New("yaml: the aliases of the document, written out, would make it too large")

// checkAliases refuses nodes whose aliases add too many values (see the top of this file). Anchors count across the
// nodes, as the decoder takes them.
func checkAliases(nodes ...ast.Node) error {
	counter := &aliasCounter{anchors: map[string]ast.Node{}, sizes: map[ast.Node]int64{}, open: map[ast.Node]bool{}}
	var written int64
	for _, node := range nodes {
		written = saturated(written, counter.size(node))
	}
	own := counter.own
	if extra := written - own; extra > max(maxAliasValues, aliasRatio*own) {
		return fmt.Errorf("%w: %d values of its own, more than %d with its aliases written out", ErrExcessiveAliasing,
			own, written)
	}
	return nil
}

// aliasCounter counts the values of nodes with their aliases written out.
type aliasCounter struct {
	anchors map[string]ast.Node // the value of each anchor, by its name, the last one of the name so far
	sizes   map[ast.Node]int64  // the size of the value of an anchor, once counted
	open    map[ast.Node]bool   // the values of anchors being counted: an alias in itself counts one
	own     int64               // the values of the nodes themselves, an alias one
}

// limit bounds the counts, far above what is refused, so that no sum overflows.
const limit = int64(1) << 50

func saturated(a, b int64) int64 { return min(a+b, limit) }

// size is the number of values of node with its aliases written out.
func (c *aliasCounter) size(node ast.Node) int64 {
	if node == nil {
		return 0
	}
	switch n := node.(type) {
	case *ast.AliasNode:
		c.own++
		if n == nil || n.Value == nil {
			return 1
		}
		return c.anchorSize(c.anchors[n.Value.GetToken().Value])
	case *ast.AnchorNode:
		if n == nil {
			return 0
		}
		if n.Name != nil {
			c.anchors[n.Name.GetToken().Value] = n.Value
		}
		return c.anchorSize(n.Value)
	case *ast.DocumentNode:
		if n == nil {
			return 0
		}
		return c.size(n.Body)
	case *ast.MappingNode:
		c.own++
		if n == nil {
			return 1
		}
		total := int64(1)
		for _, value := range n.Values {
			total = saturated(total, c.size(value))
		}
		return total
	case *ast.MappingValueNode:
		if n == nil {
			return 0
		}
		return saturated(c.size(n.Key), c.size(n.Value))
	case *ast.MappingKeyNode:
		if n == nil {
			return 0
		}
		return c.size(n.Value)
	case *ast.SequenceNode:
		c.own++
		if n == nil {
			return 1
		}
		total := int64(1)
		for _, value := range n.Values {
			total = saturated(total, c.size(value))
		}
		return total
	case *ast.TagNode:
		if n == nil {
			return 0
		}
		return c.size(n.Value)
	case *ast.CommentGroupNode:
		return 0
	}
	c.own++
	return 1
}

// anchorSize is the size of the value of an anchor, counted once, where the anchor stands: an alias after it takes
// the count, and adds nothing to the values of the document itself.
func (c *aliasCounter) anchorSize(value ast.Node) int64 {
	if value == nil {
		return 1
	}
	if size, ok := c.sizes[value]; ok {
		return size
	}
	if c.open[value] {
		return 1 // an alias in the value of its own anchor: the decoder leaves it empty
	}
	c.open[value] = true
	size := c.size(value)
	delete(c.open, value)
	c.sizes[value] = size
	return size
}
