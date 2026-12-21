package theme

import "html/template"

// ElementTemplate returns the template "element-<type>.gohtml": the theme's own, otherwise the built-in theme's. The
// element types themselves and their settings are described in the schema (see schema.Registry.Elements), not here.
func (t *Theme) ElementTemplate(typ string) *template.Template {
	name := "element-" + typ + ".gohtml"
	if own := t.tpl.Lookup(name); own != nil {
		return own
	}
	if builtin, err := BuiltinTheme(); err == nil && builtin != t {
		return builtin.tpl.Lookup(name)
	}
	return nil
}

// FieldTemplate returns the template "field-<group>.gohtml" that shows fields of a page by their kind where its view
// leaves that to Env.Fields: the theme's own, otherwise the built-in theme's. The groups are facts (the short values
// together), textarea, blocks, image, url and references (see render.Env.Fields).
func (t *Theme) FieldTemplate(group string) *template.Template {
	name := "field-" + group + ".gohtml"
	if own := t.tpl.Lookup(name); own != nil {
		return own
	}
	if builtin, err := BuiltinTheme(); err == nil && builtin != t {
		return builtin.tpl.Lookup(name)
	}
	return nil
}
