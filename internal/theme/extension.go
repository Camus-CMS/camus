package theme

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"path"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
)

// An extension is a directory in the virtual file system under /extensions/<name>/ that can bring page types, content
// elements and shared meta fields, views for them, and themes. Every part is optional:
//
//	extension.yaml        title, version, description, author; license, homepage, the versions of Camus and the
//	                      icon (see PackageFields)
//	types.yaml            types, elements, meta, translations (see package schema)
//	templates/*.gohtml    views of its types and elements (<type>.<view>.gohtml, element-<type>.gohtml), used
//	                      where a theme has none
//	themes/<name>/        themes, like /themes/<name>/
//
// A site uses the extensions it lists in _site.yaml (fields.extensions) and the extension of its theme, if the theme
// comes from one. Types belong to extensions, not to themes: switching the theme never changes which types a site has,
// apart from those of an extension that only came with the theme. Like themes, extensions live in the working tree and
// are part of every release.

// ExtensionsDir is where extensions are mounted.
const ExtensionsDir = "/extensions"

// ExtensionManifest is the content of extension.yaml.
type ExtensionManifest struct {
	Title       string `yaml:"title"       json:"title"`
	Version     string `yaml:"version"     json:"version"`
	Description string `yaml:"description" json:"description,omitempty"`
	Author      string `yaml:"author"      json:"author,omitempty"`
	// Editable marks an extension made in the editorial UI (Extensions → Types): the editor writes its types.yaml anew
	// on every change, which would lose the comments and the layout of one written by hand, so it writes only these.
	Editable bool `yaml:"editable" json:"editable,omitempty"`
	// the license, the homepage, the versions of Camus and the icon of the extension as a package
	PackageFields `yaml:",inline"`
}

// Extension is a loaded extension.
type Extension struct {
	Name     string
	Dir      string // /extensions/<name>
	Manifest *ExtensionManifest
	Source   *schema.Source // types.yaml; empty if there is none
	Themes   []string       // names of the themes in themes/, sorted
	Origin   Origin         // the catalog it was installed from (see switchoff.go)

	tpl *template.Template
}

// extensionError is a missing or invalid extension: its message names the extension, and it matches ErrNotFound or
// ErrInvalid.
type extensionError struct {
	kind error
	msg  string
}

func (e *extensionError) Error() string { return e.msg }
func (e *extensionError) Unwrap() error { return e.kind }

// LoadExtension reads and checks /extensions/<name>. All problems are collected; any of them makes the extension
// invalid.
func LoadExtension(ctx context.Context, driver resource.Driver, name string) (*Extension, error) {
	if !ValidName(name) {
		return nil, &extensionError{ErrInvalid, fmt.Sprintf("invalid extension name %q", name)}
	}
	dir := path.Join(ExtensionsDir, name)
	if _, err := driver.List(ctx, dir); err != nil {
		if errors.Is(err, resource.ErrNotFound) {
			return nil, &extensionError{ErrNotFound, fmt.Sprintf("extension %s not found", name)}
		}
		return nil, err
	}
	var problems []string
	x := &Extension{
		Name:     name,
		Dir:      dir,
		Manifest: &ExtensionManifest{},
		Source:   &schema.Source{Name: "extension " + name},
		Origin:   readOrigin(ctx, driver, dir),
	}
	switch loaded, err := driver.Get(ctx, path.Join(dir, "extension.yaml")); {
	case errors.Is(err, resource.ErrNotFound):
		problems = append(problems, "extension.yaml is missing")
	case err != nil:
		return nil, err
	default:
		if err := yaml.UnmarshalWithOptions(loaded.Data, x.Manifest, yaml.Strict()); err != nil {
			problems = append(problems, fmt.Sprintf("extension.yaml: %v", err))
			break
		}
		if strings.TrimSpace(x.Manifest.Version) == "" {
			problems = append(problems, "extension.yaml: version is required")
		}
		problems = append(problems, x.Manifest.PackageFields.Problems("extension.yaml")...)
		iconProblems, err := x.Manifest.iconProblems(ctx, driver, dir, "extension.yaml")
		if err != nil {
			return nil, err
		}
		problems = append(problems, iconProblems...)
	}
	switch loaded, err := driver.Get(ctx, path.Join(dir, "types.yaml")); {
	case errors.Is(err, resource.ErrNotFound):
	case err != nil:
		return nil, err
	default:
		source, err := schema.ParseSource("extension "+name, loaded.Data)
		if err != nil {
			problems = append(problems, fmt.Sprintf("types.yaml: %v", err))
		} else {
			source.Editable = x.Manifest.Editable
			x.Source = source
			for _, p := range source.Problems() {
				problems = append(problems, "types.yaml: "+p)
			}
		}
	}
	tpl, tplProblems, err := parseTemplates(ctx, driver, path.Join(dir, "templates"))
	if err != nil {
		return nil, err
	}
	x.tpl, problems = tpl, append(problems, tplProblems...)
	entries, err := driver.List(ctx, path.Join(dir, "themes"))
	if err != nil && !errors.Is(err, resource.ErrNotFound) {
		return nil, err
	}
	for _, en := range entries {
		switch {
		case !en.IsDir:
		case !ValidName(en.Name) || en.Name == Builtin:
			problems = append(problems, fmt.Sprintf("themes/%s: invalid theme name", en.Name))
		default:
			x.Themes = append(x.Themes, en.Name)
		}
	}
	sort.Strings(x.Themes)
	if len(problems) > 0 {
		return nil, &extensionError{
			ErrInvalid,
			fmt.Sprintf("invalid extension %s: %s", name, strings.Join(problems, "; ")),
		}
	}
	return x, nil
}

// ListExtensions returns the names of the installed extensions (the directories under /extensions), sorted; none if
// nothing is mounted there.
func ListExtensions(ctx context.Context, driver resource.Driver) ([]string, error) {
	entries, err := driver.List(ctx, ExtensionsDir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, en := range entries {
		if en.IsDir && !strings.HasPrefix(en.Name, ".") {
			out = append(out, en.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// Template returns the extension's own view of a type ("<type>.<view>.gohtml"), or nil.
func (x *Extension) Template(typ, view string) *template.Template {
	return x.tpl.Lookup(typ + "." + view + ".gohtml")
}

// ElementTemplate returns the extension's own view of a content element ("element-<type>.gohtml"), or nil.
func (x *Extension) ElementTemplate(typ string) *template.Template {
	return x.tpl.Lookup("element-" + typ + ".gohtml")
}

// Types lists the types the extension has a full view for.
func (x *Extension) Types() []string { return fullViews(x.tpl) }

// parseTemplates compiles every *.gohtml below dir into one set, named by file name (so partials can be shared within
// the set). A missing directory gives an empty set. Problems are the files that do not compile or exist twice.
func parseTemplates(ctx context.Context, driver resource.Driver, dir string) (*template.Template, []string, error) {
	tmpl := template.New("").Funcs(funcs)
	var problems []string
	seen := map[string]bool{}
	err := resource.WalkFiles(ctx, driver, dir, func(resourcePath string) error {
		if !strings.HasSuffix(resourcePath, ".gohtml") {
			return nil
		}
		base := path.Base(resourcePath)
		if seen[base] {
			problems = append(problems, fmt.Sprintf("template %s exists twice (template names are file names)", base))
			return nil
		}
		seen[base] = true
		r, err := driver.Get(ctx, resourcePath)
		if err != nil {
			return err
		}
		if _, err := tmpl.New(base).Parse(string(r.Data)); err != nil {
			problems = append(problems, fmt.Sprintf("templates: %v", err))
		}
		return nil
	})
	if errors.Is(err, resource.ErrNotFound) {
		err = nil
	}
	return tmpl, problems, err
}

// fullViews lists the types a template set has a full view for ("<type>.full.gohtml"), without default, layout and
// private names.
func fullViews(t *template.Template) []string {
	var out []string
	for _, tpl := range t.Templates() {
		parts := strings.Split(strings.TrimSuffix(tpl.Name(), ".gohtml"), ".")
		if len(parts) == 2 && parts[1] == "full" && parts[0] != "default" && parts[0] != "layout" &&
			!strings.HasPrefix(parts[0], "_") {
			out = append(out, parts[0])
		}
	}
	sort.Strings(out)
	return out
}

// View returns the template for a type and a view on a site: the theme's own, otherwise the view of the first extension
// that has one, otherwise, for a type whose view the core gives every theme (builtinViews), the built-in theme's,
// otherwise the theme's default view, and for the view MailView, which the core gives every theme, the built-in theme's
// after that. That is how an extension shows its types in any theme, and a theme can still restyle them. The built-in
// theme is the plain one of every site without a theme: there an extension's view comes before its own, so that an
// extension that adds fields to a type of the core (the speakers of an event) shows them.
func View(theme *Theme, extensions []*Extension, typ, view string) *template.Template {
	name := typ + "." + view + ".gohtml"
	own := theme.tpl.Lookup(name)
	if own != nil && theme.Name != Builtin {
		return own
	}
	for _, x := range extensions {
		if tpl := x.Template(typ, view); tpl != nil {
			return tpl
		}
	}
	if own != nil {
		return own
	}
	if builtinViews[typ] {
		if builtin, err := BuiltinTheme(); err == nil && builtin != theme {
			if tpl := builtin.tpl.Lookup(name); tpl != nil {
				return tpl
			}
		}
	}
	if fallback := theme.tpl.Lookup("default." + view + ".gohtml"); fallback != nil || view != MailView {
		return fallback
	}
	builtin, err := BuiltinTheme()
	if err != nil || builtin == theme {
		return nil
	}
	if tpl := builtin.tpl.Lookup(name); tpl != nil {
		return tpl
	}
	return builtin.tpl.Lookup("default." + view + ".gohtml")
}

// MailView is the view of a page as an e-mail of a newsletter (see visitor/announce.go): the HTML of its content
// alone, which the frame of the e-mails (mail.gohtml) puts in the body. The built-in theme has it for every type, for
// the themes without one of their own.
const MailView = "mail"

// builtinViews are the types of the core whose views the built-in theme gives every theme without views of its own for
// them: the search page, which shows what a search finds, and the pages for visitors, whose forms the core makes; the
// same in every theme but for its look.
var builtinViews = map[string]bool{"search": true, "subscribe": true, "account": true, "form": true}

// ElementView returns the template of a content element on a site: the theme's own, otherwise an extension's, otherwise
// the built-in one.
func ElementView(theme *Theme, extensions []*Extension, typ string) *template.Template {
	if own := theme.tpl.Lookup("element-" + typ + ".gohtml"); own != nil {
		return own
	}
	for _, x := range extensions {
		if tpl := x.ElementTemplate(typ); tpl != nil {
			return tpl
		}
	}
	return theme.ElementTemplate(typ)
}
