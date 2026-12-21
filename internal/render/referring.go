package render

import (
	"errors"
	"log/slog"
	"sort"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
)

// Referring returns the pages that name a page in a field of references: the other side of a link, such as the
// services an office is responsible for, or the sessions of a speaker:
//
//	{{ range .Env.Referring (dict "to" .Model "field" "offices" "source" "/services" "type" "service") }}
//	  <a href="{{$.Env.URL .}}">{{.Title}}</a>
//	{{ end }}
//
// options: to (the page, a model or "ref:/…"; required), field (the field that names it, a list of references or a
// single one; required), source (content path, default "/"; its own page and its subfolders count), type (only pages of
// this type; default every type), sort ("title", the default: by title as Alphabetical sorts; "newest": as a list of
// articles).
func (e *Env) Referring(opts map[string]any) ([]*model.Model, error) {
	field := optText(opts, "field", "")
	if field == "" || opts["to"] == nil {
		return nil, errors.New("Referring needs the page (to) and the field that names it (field)")
	}
	to := e.PublicPath(opts["to"])
	if to == "" {
		return nil, nil
	}
	source := optText(opts, "source", "/")
	typ := optText(opts, "type", "")
	models, err := e.gather(source, func(folder string, found *[]*model.Model) error {
		if err := e.collectFolder(folder, found); err != nil {
			return err
		}
		// the page of the folder itself, which collect leaves out: with "/" the home page (the podcast of its hosts)
		if index, err := e.load(folder); err == nil {
			if shown, ok := e.inList(index); ok {
				*found = append(*found, shown)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []*model.Model
	for _, pageModel := range models {
		if typ != "" && pageModel.Type != typ {
			continue
		}
		for _, ref := range references(pageModel.Fields[field]) {
			if e.PublicPath(ref) == to {
				out = append(out, pageModel)
				break
			}
		}
	}
	if optText(opts, "sort", "title") == "newest" {
		e.sortNewest(out)
	} else {
		keys := make(map[*model.Model]string, len(out))
		for _, m := range out {
			keys[m] = sortKey(m.Title)
		}
		sort.SliceStable(out, func(i, j int) bool { return keys[out[i]] < keys[out[j]] })
	}
	return out, nil
}

// referringRefs are the pages of a field "referring" of the page (see schema/referring.go): those of the type its "of"
// names whose field of references names the page, by their titles, as the references of a field are ("ref:/…"), so
// that Fields shows them as it shows references. A translation shares them with its original, as it shares its
// references: Referring finds the versions of them in its language.
func (e *Env) referringRefs(pageModel *model.Model, field schema.FieldDef) []any {
	ofType, ofField := field.OfField()
	if ofType == "" || ofField == "" {
		return nil
	}
	pages, err := e.Referring(map[string]any{"to": pageModel, "field": ofField, "type": ofType})
	if err != nil {
		slog.Warn("the pages that name a page could not be gathered", "site", e.Site.Name, "page", pageModel.Path,
			"field", field.Name, "err", err)
		return nil
	}
	refs := make([]any, 0, len(pages))
	for _, page := range pages {
		if address := e.PublicPath(page); address != "" {
			refs = append(refs, "ref:"+address)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	return refs
}

// references reads the references of a field: a list of them, or a single one.
func references(value any) []string {
	switch value := value.(type) {
	case string:
		return []string{value}
	case []any:
		var out []string
		for _, v := range value {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return value
	}
	return nil
}
