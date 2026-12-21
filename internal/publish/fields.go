package publish

import (
	"context"
	"path"
	"reflect"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// What the changes of a comparison say of themselves in the words of the editors: which fields of a page changed (see
// NameFields), and the title of a part of a site (see nameParts).

// mostFields bounds the changed pages NameFields compares: each costs two reads and two parses, and a list of
// thousands (the first publish of a site, an import) is read for its groups, not page by page.
const mostFields = 500

// NameFields names, for every page of the listed changes that is changed (not added or deleted), the fields that
// differ from the state it is compared with (Change.Fields), for at most mostFields of them: the newer state from src
// (the working tree; nil: from the store, as in a comparison of two releases), the older one from the store. A change
// whose states cannot be read or parsed names none: its history shows the lines.
func (p *Publisher) NameFields(ctx context.Context, diff *Diff, src resource.Driver) {
	compared := 0
	for i := range diff.Changes {
		change := &diff.Changes[i]
		if change.Type != "model" || change.Kind != "modified" || change.before == "" {
			continue
		}
		if compared == mostFields {
			return
		}
		compared++
		before, after, err := p.States(ctx, *change, src)
		if err != nil {
			continue
		}
		var older, newer map[string]any
		if yaml.Unmarshal(before, &older) != nil || yaml.Unmarshal(after, &newer) != nil {
			continue
		}
		change.Fields = ChangedFields(older, newer)
	}
}

// States reads the two states of a change: the one it is compared with from the store (nil for a new file), and its
// own (nil for a deleted one) from src (the working tree; nil: from the store, as in a comparison of two releases).
func (p *Publisher) States(ctx context.Context, change Change, src resource.Driver) (before, after []byte, err error) {
	switch {
	case change.Kind == "deleted":
		before, err = p.Store.GetBlob(ctx, change.hash)
		return before, nil, err
	case change.before != "":
		if before, err = p.Store.GetBlob(ctx, change.before); err != nil {
			return nil, nil, err
		}
	}
	if src == nil {
		after, err = p.Store.GetBlob(ctx, change.hash)
		return before, after, err
	}
	res, err := src.Get(ctx, change.Path)
	if err != nil {
		return nil, nil, err
	}
	return before, res.Data, nil
}

// ChangedFields are the keys in which two states of a page differ: those of the page itself (title, type …), and
// below meta and fields the field that changed, as "meta.<name>" and "fields.<name>". They come in the order of the
// form: title, type, the rest of the page's own, the metadata, the fields; each of those by name (the UI orders the
// fields as the form of the type does).
func ChangedFields(older, newer map[string]any) []string {
	var changed []string
	for _, key := range unionOf(older, newer) {
		if reflect.DeepEqual(older[key], newer[key]) {
			continue
		}
		if key != "meta" && key != "fields" {
			changed = append(changed, key)
			continue
		}
		olderFields, _ := older[key].(map[string]any)
		newerFields, _ := newer[key].(map[string]any)
		for _, name := range unionOf(olderFields, newerFields) {
			if !reflect.DeepEqual(olderFields[name], newerFields[name]) {
				changed = append(changed, key+"."+name)
			}
		}
	}
	rank := func(key string) int {
		switch {
		case key == "title":
			return 0
		case key == "type":
			return 1
		case strings.HasPrefix(key, "meta."):
			return 3
		case strings.HasPrefix(key, "fields."):
			return 4
		}
		return 2
	}
	slices.SortStableFunc(changed, func(a, b string) int { return rank(a) - rank(b) })
	return changed
}

// nameParts gives the parts of the sites their titles (Part.Title), so that an editor chooses "Our team", not
// /sites/demo/team: a page its own, a folder that of its own page (index.yaml), from the changes or read from src.
// What has no title goes without, and so do the files whose names begin with "_" (the settings of the site, its
// navigation), which the UI names itself.
func (p *Publisher) nameParts(ctx context.Context, diff *Diff, src resource.Driver, siteOf func(string) *site.Site) {
	titles := map[string]string{} // the pages among the changes; a deleted one keeps its title there
	for _, change := range diff.Changes {
		if change.Title != "" {
			titles[change.Path] = change.Title
		}
	}
	for g := range diff.Groups {
		group := &diff.Groups[g]
		if !strings.HasPrefix(group.Scope, "site:") {
			continue
		}
		for i := range group.Parts {
			part := &group.Parts[i]
			if strings.HasPrefix(path.Base(part.Path), "_") || siteOf(part.Path) == nil {
				continue // the definition of a site, a file of its own
			}
			page := part.Path
			if !model.IsModelFile(page) {
				if path.Ext(page) != "" {
					continue // a file, named by its name
				}
				page = path.Join(page, "index.yaml")
			}
			if title, ok := titles[page]; ok {
				part.Title = title
				continue
			}
			if res, err := src.Get(ctx, page); err == nil {
				if pageModel, err := model.Parse(page, res.Data); err == nil {
					part.Title = pageModel.Title
				}
			}
		}
	}
}

// unionOf are the keys of both maps, sorted.
func unionOf(older, newer map[string]any) []string {
	keys := make([]string, 0, len(older)+len(newer))
	for key := range older {
		keys = append(keys, key)
	}
	for key := range newer {
		if _, ok := older[key]; !ok {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}
