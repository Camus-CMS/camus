package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/site"
)

// The note of a release, written by the AI service (see ai.WriteReleaseNote): the dialog that publishes, schedules or
// submits changes suggests one from them by itself (the pages by their titles, the files counted); this one says what
// changed in them, as an editor would. The service is told the changes as a dry run of the user's request shows them
// (see beginRequest): what the user does not see stays out, and so do the texts of the sites that do not use it for
// writing, which it refuses.
//
//	POST /_camus/api/ai/release-note  {"sites", "paths", "with_files", "lang"}  the selection as publishing takes it,
//	     and the language of the note (that of the UI) → {"text"}

const (
	// mostNoteChanges: the changes the service is told of one by one; of the others, how many there are.
	mostNoteChanges = 40
	// mostNoteFields: the changed fields of a page it is told of, each before and after.
	mostNoteFields = 8
	// mostNoteValue: the characters of a value it is told (before or after), and twice that of the texts of a new page.
	mostNoteValue = 400
	// mostNoteText: about the most characters it is told in all.
	mostNoteText = 40_000
)

type aiReleaseNoteRequest struct {
	Sites     []string `json:"sites"`
	Paths     []string `json:"paths"`
	WithFiles bool     `json:"with_files"` // the files the chosen pages show go along (see withFiles)
	Lang      string   `json:"lang"`
}

func (a *API) aiReleaseNote(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in aiReleaseNoteRequest
	if !readBody(w, r, &in) {
		return
	}
	if a.AI == nil {
		writeErr(w, http.StatusForbidden, errNoAI)
		return
	}
	if in.WithFiles {
		in.Paths = a.withFiles(r.Context(), in.Paths)
	}
	selection := publish.Options{Sites: in.Sites, Paths: in.Paths}
	if err := a.narrow(r.Context(), who, &selection, false); err != nil { // a request: what who sees
		a.fail(w, r, err)
		return
	}
	if err := a.fromWorkspace(r.Context(), &selection); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := a.unseeing(site.WithAllSites(r.Context()), who)
	diff, err := a.Publisher.Preview(ctx, a.Guarded, selection, mostNoteChanges)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.narrowDiff(who, diff)
	var first *site.Site // the site the request is recorded for
	for _, change := range diff.Changes {
		name, ok := strings.CutPrefix(change.Scope, "site:")
		if !ok {
			continue
		}
		contentSite := a.sites().Site(name)
		if !slices.Contains(a.aiFunctions(contentSite), ai.Write) {
			writeErr(w, http.StatusForbidden, errNoAI)
			return
		}
		if first == nil {
			first = contentSite
		}
	}
	if first == nil { // a theme or an extension alone: no site that uses it
		writeErr(w, http.StatusForbidden, errNoAI)
		return
	}
	lang := in.Lang
	if !langpack.ValidCode(lang) {
		lang = first.Language()
	}
	a.allowLong(w, 1)
	note, err := a.AI.WriteReleaseNote(r.Context(), ai.Use{User: who.User, Function: ai.Write, Site: first.Name},
		ai.ReleaseNoteRequest{Lang: lang, Changes: a.describeChanges(ctx, diff)})
	if err != nil {
		a.failAI(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": note})
}

// describeChanges tells the service what a release changes: each page by its title and address, with the texts of a
// new one and the fields of a changed one before and after; a file by its path; a theme, an extension or a language
// pack by its name, with the number of its files; and the numbers of all.
func (a *API) describeChanges(ctx context.Context, diff *publish.Diff) string {
	var out strings.Builder
	fmt.Fprintf(&out, "In all: %d new, %d changed and %d deleted files.\n",
		diff.Total.Added, diff.Total.Modified, diff.Total.Deleted)
	packages := map[string]int{} // "changed extension:culture": its files
	var order []string
	for _, change := range diff.Changes {
		if out.Len() > mostNoteText {
			break
		}
		switch change.Type {
		case "model":
			a.describePage(ctx, &out, change)
		case "theme", "extension", "language":
			key := strings.ToLower(kindWord(change.Kind)) + " " + change.Scope
			if packages[key] == 0 {
				order = append(order, key)
			}
			packages[key]++
		case "meta":
			fmt.Fprintf(&out, "%s details of %s\n", kindWord(change.Kind), describedBy(change.Path))
		default:
			fmt.Fprintf(&out, "%s file %s\n", kindWord(change.Kind), change.Path)
		}
	}
	for _, key := range order {
		fmt.Fprintf(&out, "%s: %d files\n", key, packages[key])
	}
	if diff.Truncated || out.Len() > mostNoteText {
		out.WriteString("… and more changes, not listed.\n")
	}
	return out.String()
}

// describePage tells the service of a changed page (see describeChanges).
func (a *API) describePage(ctx context.Context, out *strings.Builder, change publish.Change) {
	title, where := change.Title, change.URL
	if title == "" {
		title = path.Base(change.Path)
	}
	if where == "" {
		where = change.Path
	}
	fmt.Fprintf(out, "%s page %q (%s", kindWord(change.Kind), title, where)
	if change.PageType != "" {
		fmt.Fprintf(out, ", type %s", change.PageType)
	}
	out.WriteString(")\n")
	if change.Kind == "deleted" {
		return
	}
	before, after, err := a.Publisher.States(ctx, change, a.Guarded)
	if err != nil {
		return
	}
	var older, newer map[string]any
	if before != nil && yaml.Unmarshal(before, &older) != nil || yaml.Unmarshal(after, &newer) != nil {
		return
	}
	if change.Kind == "added" {
		if texts := newPageTexts(newer); texts != "" {
			fmt.Fprintf(out, "  texts: %s\n", clipRunes(texts, 2*mostNoteValue))
		}
		return
	}
	for i, key := range publish.ChangedFields(older, newer) {
		if i == mostNoteFields {
			out.WriteString("  … and more fields\n")
			break
		}
		before, after := noteValue(noteFieldOf(older, key)), noteValue(noteFieldOf(newer, key))
		fmt.Fprintf(out, "  %s: %s → %s\n", key, before, after)
	}
}

// kindWord says what happened to a change.
func kindWord(kind string) string {
	switch kind {
	case "added":
		return "New"
	case "deleted":
		return "Deleted"
	}
	return "Changed"
}

// describedBy is what metadata describe: a file (".../_meta/x.jpg.yaml") or a folder (".../_meta/_folder.yaml").
func describedBy(metaPath string) string {
	dir, name := path.Split(metaPath)
	dir = strings.TrimSuffix(strings.TrimSuffix(dir, "/"), "/_meta")
	if name == "_folder.yaml" {
		return "the folder " + dir
	}
	return path.Join(dir, strings.TrimSuffix(strings.TrimSuffix(name, ".yaml"), ".yml"))
}

// noteFieldOf is the value of a key of a page as publish.ChangedFields names it: "title", "fields.text", "meta.tags".
func noteFieldOf(page map[string]any, key string) any {
	if group, name, ok := strings.Cut(key, "."); ok && (group == "fields" || group == "meta") {
		values, _ := page[group].(map[string]any)
		return values[name]
	}
	return page[key]
}

// noteValue is a value of a field as the service is told it: a text in quotes, anything else as JSON, both cut.
func noteValue(value any) string {
	switch v := value.(type) {
	case nil:
		return "(empty)"
	case string:
		return fmt.Sprintf("%q", clipRunes(v, mostNoteValue))
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return clipRunes(string(data), mostNoteValue)
}

// newPageTexts are the texts of a new page: its title, its description and the texts of its fields, without the links
// and paths among them.
func newPageTexts(page map[string]any) string {
	var texts []string
	var walk func(value any)
	walk = func(value any) {
		switch typed := value.(type) {
		case string:
			text := strings.TrimSpace(typed)
			if len(text) > 1 && !strings.HasPrefix(text, "ref:/") && !strings.HasPrefix(text, "lib:/") &&
				!strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "http") {
				texts = append(texts, text)
			}
		case []any:
			for _, item := range typed {
				walk(item)
			}
		case map[string]any:
			for _, key := range sortedKeys(typed) {
				walk(typed[key])
			}
		}
	}
	walk(page["title"])
	if meta, ok := page["meta"].(map[string]any); ok {
		walk(meta["description"])
	}
	walk(page["fields"])
	return strings.Join(strings.Fields(strings.Join(texts, " | ")), " ")
}

// sortedKeys are the keys of a map in order, so that the service is told the same texts the same way.
func sortedKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
