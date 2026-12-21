package a11y

import (
	"context"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// Page checks a page as visitors get it at the time at (see render.Renderer.PageToCheck), reading its pages and files
// from src and the theme, the settings and the translations of the site from saved (src itself, or what src shows the
// drafts of an editor over): the HTML, and before it the images the page shows without a description (see
// UndescribedImages), which the HTML cannot tell from decoration. nil where the page has no HTML of its own to check.
func Page(
	ctx context.Context, renderer *render.Renderer, saved, src resource.Driver, contentSite *site.Site,
	pageModel *model.Model, at time.Time, opts Options,
) (*Report, error) {
	body, err := renderer.PageToCheck(ctx, saved, src, contentSite, pageModel, at)
	if err != nil || body == nil {
		return nil, err
	}
	checked := Check(body, opts)
	report := &Report{Lang: checked.Lang, Findings: ImageFindings(ctx, src, contentSite, pageModel)}
	report.Findings = append(report.Findings, checked.Findings...)
	return report, nil
}

// ImageFindings are the findings of the images a page shows without a description (see UndescribedImages), which
// only the media tell, not the HTML.
func ImageFindings(ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model) []Finding {
	out := []Finding{}
	for _, use := range UndescribedImages(ctx, src, contentSite, pageModel) {
		ref := use.Ref
		if use.Library {
			ref = model.LibPrefix + ref
		}
		out = append(out, Finding{
			Rule: RuleImageDescription, Level: rules[RuleImageDescription].level,
			WCAG: rules[RuleImageDescription].wcag, Text: ref, Tag: "img",
			Field: use.Field, Element: elementOf(use.Field),
		})
	}
	return out
}

// OptionsOf are the options of the check with the language packs of packs: the texts of links that say nothing, by
// language.
func OptionsOf(packs func() *langpack.Set) Options {
	return Options{VagueLinks: func(lang string) []string {
		if lang == "" {
			return nil
		}
		return packs().Formats(lang).VagueLinks
	}}
}

// elementPath is the path of a content element at the start of a field path: "fields.elements.2" in
// "fields.elements.2.image", the innermost one inside columns.
var elementPath = regexp.MustCompile(`^.*\.elements\.\d+`)

// elementOf is the content element a field lies in, "" for a field of the page itself.
func elementOf(fieldPath string) string { return elementPath.FindString(fieldPath) }

// UndescribedImages are the images a page shows without a description: neither the page gives one its own (image_alt
// beside image, alt in an image element, <field>_alt beside <field>), nor has the medium one (alt in its metadata), nor
// is the medium marked as decoration. Each image once, at one of the fields that show it.
func UndescribedImages(
	ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model,
) []model.MediaUse {
	var out []model.MediaUse
	seen := map[string]bool{}
	for _, use := range pageModel.MediaUses() {
		root, prefix := contentSite.Root, "ref:"
		if use.Library {
			root, prefix = site.LibraryDir, model.LibPrefix
		}
		if use.Alt != "" || media.KindOf(use.Ref) != media.KindImage || seen[prefix+use.Ref] {
			continue
		}
		cleaned, err := resource.Clean(use.Ref)
		if err != nil {
			continue
		}
		var values map[string]any
		if loaded, err := src.Get(ctx, model.MetaFileOf(path.Join(root, cleaned))); err == nil {
			values, _ = model.ParseMeta(loaded.Path, loaded.Data)
		}
		if alt, _ := values["alt"].(string); strings.TrimSpace(alt) != "" || values["decorative"] == true {
			continue
		}
		seen[prefix+use.Ref] = true
		out = append(out, use)
	}
	return out
}
