package theme

import (
	"fmt"
	"strings"
)

// Styles: the looks a theme gives to a block of running text ("{.name}" at its end, see blocks) and to a span of text
// in it ("[text]{.name}", see inline). Both come out as the class style-<name> of their element; the theme's stylesheet
// says what it looks like. The core brings a few that every theme has (defaultStyles), with a look of their own that
// the page gets in its head (see StyleSheet); a theme that names one of them itself gives it its own look and label.
// The editor offers the styles of the site's theme, in the order of defaultStyles, then those of the theme.

// StyleSet is what theme.yaml says under "styles": the styles of blocks and of spans of text.
type StyleSet struct {
	Blocks []StyleDef `yaml:"blocks" json:"blocks"`
	Text   []StyleDef `yaml:"text"   json:"text"`
}

// StyleDef is a style: its name (letters, digits, "-" and "_") and what the editor calls it (translated with the
// translations of the theme; the name where it has none).
type StyleDef struct {
	Name  string `yaml:"name"  json:"name"`
	Label string `yaml:"label" json:"label"`
}

// StyleClass is the class of the element of a block or a span with the style name.
func StyleClass(name string) string { return "style-" + name }

// defaultStyle is a style of the core: whether it is one of blocks or of text, and its look (CSS declarations that
// fall back on colors most themes define).
type defaultStyle struct {
	StyleDef
	block bool
	css   string
}

// The look of a note: a bar on the left and a light background. The colors come from the theme, --accent-text (its
// accent as a color of text, light and dark) and --accent-soft (a light background in it); without them from the color
// of the text, so that they show on a light and a dark background alike.
const boxCSS = "padding:.75em 1em;border-radius:4px;border-left:4px solid "

var defaultStyles = []defaultStyle{
	{StyleDef{"lead", "Lead"}, true, "font-size:1.2em;line-height:1.5"},
	{
		StyleDef{"note", "Notice"},
		true,
		boxCSS + "var(--accent-text,color-mix(in srgb,currentColor 40%,#2563eb));" +
			"background:var(--accent-soft,color-mix(in srgb,currentColor 6%,transparent))",
	},
	{StyleDef{"warning", "Warning"}, true, boxCSS + "#d97706;background:color-mix(in srgb,#d97706 12%,transparent)"},
	{StyleDef{"small", "Small print"}, true, "font-size:.85em"},
	{StyleDef{"center", "Centered"}, true, "text-align:center"},
	{StyleDef{"accent", "Accent color"}, false, "color:var(--accent-text,color-mix(in srgb,currentColor 25%,#d9480f))"},
	{StyleDef{"large", "Large"}, false, "font-size:1.25em"},
	{StyleDef{"small", "Small"}, false, "font-size:.85em"},
}

// problems checks the styles theme.yaml names.
func (s StyleSet) problems() []string {
	var out []string
	for _, list := range []struct {
		key  string
		defs []StyleDef
	}{{"blocks", s.Blocks}, {"text", s.Text}} {
		seen := map[string]bool{}
		for _, def := range list.defs {
			switch {
			case !attrName.MatchString(def.Name):
				out = append(out, fmt.Sprintf("styles.%s: %q is no name (letters, digits, \"-\" and \"_\")",
					list.key, def.Name))
			case seen[def.Name]:
				out = append(out, fmt.Sprintf("styles.%s: %q twice", list.key, def.Name))
			}
			seen[def.Name] = true
		}
	}
	return out
}

// names: the names of the styles the set has, of blocks and of text.
func (s StyleSet) names() map[string]bool {
	out := map[string]bool{}
	for _, def := range append(append([]StyleDef{}, s.Blocks...), s.Text...) {
		out[def.Name] = true
	}
	return out
}

// Styles are the styles of the theme: those of the core, with the label the theme gives one it names itself, then its
// own. A nil theme (the site's cannot be loaded) has those of the core.
func (t *Theme) Styles() StyleSet {
	var own StyleSet
	if t != nil && t.Manifest != nil {
		own = t.Manifest.Styles
	}
	merge := func(block bool, defs []StyleDef) []StyleDef {
		out := []StyleDef{}
		named := map[string]bool{}
		for _, def := range defaultStyles {
			if def.block != block {
				continue
			}
			style := def.StyleDef
			for _, d := range defs {
				if d.Name == style.Name && d.Label != "" {
					style.Label = d.Label
				}
			}
			named[style.Name] = true
			out = append(out, style)
		}
		for _, def := range defs {
			if !named[def.Name] {
				if def.Label == "" {
					def.Label = def.Name
				}
				out = append(out, def)
			}
		}
		return out
	}
	return StyleSet{Blocks: merge(true, own.Blocks), Text: merge(false, own.Text)}
}

// tableCSS is the look of a table of running text (see tables.go) for a theme that gives it none: lines between the
// rows in the color of the text, the head above a stronger one.
const tableCSS = ":where(.text-table){overflow-x:auto;margin:0 0 1.2em}" +
	":where(.text-table table){border-collapse:collapse}" +
	":where(.text-table th,.text-table td){padding:.4em .8em;text-align:left;vertical-align:top;" +
	"border-bottom:1px solid color-mix(in srgb,currentColor 25%,transparent)}" +
	":where(.text-table thead th){border-bottom:2px solid color-mix(in srgb,currentColor 50%,transparent)}"

// StyleSheet is the look of the styles of the core the theme does not name itself, and of tables in running text, as
// CSS for the head of a page. Its selectors weigh nothing (:where), so that any rule of the theme for the same class
// or element wins.
func (t *Theme) StyleSheet() string {
	var named map[string]bool
	if t != nil && t.Manifest != nil {
		named = t.Manifest.Styles.names()
	}
	var out strings.Builder
	done := map[string]bool{}
	for _, def := range defaultStyles {
		if named[def.Name] || done[def.Name] {
			continue
		}
		done[def.Name] = true
		out.WriteString(":where(." + StyleClass(def.Name) + "){" + def.css + "}")
	}
	return out.String() + tableCSS
}
