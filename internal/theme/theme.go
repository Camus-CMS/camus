// Package theme implements exchangeable themes and the extensions that bring types and themes (extension.go).
//
// A theme is a directory in the virtual file system under /themes/<name>/, or under
// /extensions/<extension>/themes/<name>/:
//
//	theme.yaml            metadata, fixed configuration, the settings it offers
//	templates/*.gohtml    <type>.<view>.gohtml, default.<view>.gohtml, optionally layout.gohtml (wraps the "full"
//	                      view, content in {{.Content}}) and mail.gohtml (the frame of the e-mails to the
//	                      visitors, see package mailhtml); any further files (also in subfolders such as partials/)
//	                      can provide {{define}} blocks for all templates
//	assets/…              static files, served under /assets/…
//
// Because themes live in the working tree, they are part of every release: rollback and audit show content with the
// theme of that time. Which site uses which theme is set in <site-root>/_site.yaml (see SiteConfig).
package theme

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"sync"

	"github.com/camus-cms/camus/internal/resource"
)

//go:embed all:builtin
var builtinFS embed.FS

// Builtin is the name of the built-in theme.
const Builtin = "camus-default"

// Errors of loading a theme.
var (
	ErrNotFound = errors.New("theme not found")
	ErrInvalid  = errors.New("invalid theme")
)

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ValidName reports whether n can name a theme: theme names are directory names, which prevents path tricks.
func ValidName(n string) bool { return nameRe.MatchString(n) }

// Theme is a loaded theme: its manifest and templates.
type Theme struct {
	Name      string
	Manifest  *Manifest
	Dir       string // e.g. /themes/paper or /extensions/aurora/themes/aurora (for the built-in theme: /camus-default)
	Extension string // the extension the theme comes with; "" for one under /themes and for the built-in theme
	Origin    Origin // the catalog it was installed from, for one under /themes (see switchoff.go)

	tpl    *template.Template
	static resource.Driver // only for the built-in theme: the source of the assets
}

// Load reads and compiles the theme in dir. All errors are collected.
func Load(ctx context.Context, driver resource.Driver, dir, name string) (*Theme, error) {
	if _, err := driver.List(ctx, dir); err != nil {
		if errors.Is(err, resource.ErrNotFound) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, name)
		}
		return nil, err
	}
	loaded, err := driver.Get(ctx, path.Join(dir, "theme.yaml"))
	if errors.Is(err, resource.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s: theme.yaml is missing", ErrInvalid, name)
	}
	if err != nil {
		return nil, err
	}
	man, err := ParseManifest(loaded.Data)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrInvalid, name, err)
	}
	problems := man.Problems()
	iconProblems, err := man.iconProblems(ctx, driver, dir, "theme.yaml")
	if err != nil {
		return nil, err
	}
	problems = append(problems, iconProblems...)
	templates, tplProblems, err := parseTemplates(ctx, driver, path.Join(dir, "templates"))
	if err != nil {
		return nil, err
	}
	problems = append(problems, tplProblems...)
	if templates.Lookup("default.full.gohtml") == nil {
		problems = append(problems, "templates/default.full.gohtml is required")
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("%w: %s: %s", ErrInvalid, name, strings.Join(problems, "; "))
	}
	return &Theme{Name: name, Manifest: man, Dir: dir, Origin: readOrigin(ctx, driver, dir), tpl: templates}, nil
}

// Template returns "<type>.<view>.gohtml", otherwise "default.<view>.gohtml".
func (t *Theme) Template(typ, view string) *template.Template {
	if x := t.tpl.Lookup(typ + "." + view + ".gohtml"); x != nil {
		return x
	}
	return t.tpl.Lookup("default." + view + ".gohtml")
}

// Types lists the model types for which the theme has a full view ("<type>.full.gohtml"). Which types exist is up to
// the schema (the core and the extensions of a site); a theme can show a type without a schema, and the types it has no
// view for appear with default.full.
func (t *Theme) Types() []string { return fullViews(t.tpl) }

// Layout wraps the view "full"; nil if the theme has none.
func (t *Theme) Layout() *template.Template { return t.tpl.Lookup("layout.gohtml") }

// Mail is the frame of the e-mails to the visitors of a site (templates/mail.gohtml, with a mailhtml.View); nil if the
// theme has none, and the built-in one frames them.
func (t *Theme) Mail() *template.Template { return t.tpl.Lookup("mail.gohtml") }

// ---- Assets ---------------------------------------------------------------

func (t *Theme) assetPath(relativePath string) (string, error) {
	cp, err := resource.Clean(relativePath)
	if err != nil || cp == "/" {
		return "", resource.ErrNotFound
	}
	return path.Join(t.Dir, "assets", cp), nil
}

// AssetResourcePath returns the path of the asset file in the source (cache key, logs).
func (t *Theme) AssetResourcePath(relativePath string) string {
	resourcePath, _ := t.assetPath(relativePath)
	return resourcePath
}

func (t *Theme) source(src resource.Driver) resource.Driver {
	if t.static != nil {
		return t.static
	}
	return src
}

// Asset reads a file of the theme's assets/.
func (t *Theme) Asset(ctx context.Context, src resource.Driver, relativePath string) (*resource.Resource, error) {
	resourcePath, err := t.assetPath(relativePath)
	if err != nil {
		return nil, err
	}
	return t.source(src).Get(ctx, resourcePath)
}

// HasAsset reports whether the theme's assets/ hold the file.
func (t *Theme) HasAsset(ctx context.Context, src resource.Driver, relativePath string) (bool, error) {
	resourcePath, err := t.assetPath(relativePath)
	if err != nil {
		return false, nil
	}
	return t.source(src).Exists(ctx, resourcePath)
}

// AssetVersion is the version of the asset file ("" if the source knows none, e.g. in the editorial UI).
func (t *Theme) AssetVersion(ctx context.Context, src resource.Driver, relativePath string) string {
	resourcePath, err := t.assetPath(relativePath)
	if err != nil {
		return ""
	}
	if v, ok := t.source(src).(resource.Versioned); ok {
		if version, err := v.Version(ctx, resourcePath); err == nil {
			return version
		}
	}
	return ""
}

// ---- eingebautes Theme ------------------------------------------------------

var (
	builtinOnce  sync.Once
	builtinTheme *Theme
	builtinErr   error
)

// BuiltinTheme returns the built-in default theme.
func BuiltinTheme() (*Theme, error) {
	builtinOnce.Do(func() {
		sub, err := fs.Sub(builtinFS, "builtin")
		if err != nil {
			builtinErr = err
			return
		}
		driver := resource.NewIOFS(sub)
		builtin, err := Load(context.Background(), driver, "/"+Builtin, Builtin)
		if err != nil {
			builtinErr = err
			return
		}
		builtin.static = driver
		builtinTheme = builtin
	})
	return builtinTheme, builtinErr
}

// LoadByName loads the built-in theme, /themes/<name>, or the theme of that name in an extension (see FindTheme).
func LoadByName(ctx context.Context, driver resource.Driver, name string) (*Theme, error) {
	if name == Builtin {
		return BuiltinTheme()
	}
	dir, extension, err := FindTheme(ctx, driver, name)
	if err != nil {
		return nil, err
	}
	t, err := Load(ctx, driver, dir, name)
	if err != nil {
		return nil, err
	}
	t.Extension = extension
	return t, nil
}

// FindTheme returns the directory of a theme and the extension it comes with: /themes/<name> if it exists (extension
// ""), otherwise /extensions/<extension>/themes/<name> in the first extension (by name) that has it.
func FindTheme(ctx context.Context, driver resource.Driver, name string) (dir, extension string, err error) {
	if !ValidName(name) {
		return "", "", fmt.Errorf("%w: invalid theme name %q", ErrInvalid, name)
	}
	own := "/themes/" + name
	if _, err := driver.List(ctx, own); err == nil {
		return own, "", nil
	} else if !errors.Is(err, resource.ErrNotFound) {
		return "", "", err
	}
	extensions, err := ListExtensions(ctx, driver)
	if err != nil {
		return "", "", err
	}
	for _, x := range extensions {
		candidate := path.Join(ExtensionsDir, x, "themes", name)
		if _, err := driver.List(ctx, candidate); err == nil {
			return candidate, x, nil
		} else if !errors.Is(err, resource.ErrNotFound) {
			return "", "", err
		}
	}
	return "", "", fmt.Errorf("%w: %s", ErrNotFound, name)
}
