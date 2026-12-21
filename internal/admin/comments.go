package admin

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/task"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/usersettings"
)

// Comments on a field of a page, or on a passage of its text, are tasks with an anchor (see task/anchor.go), and the
// API of the tasks serves them (tasks_api.go). What this file adds: where the passage of a comment is now, worked out
// for every comment the API shows, in the page as the user sees it in the editor (their draft of it, else the page),
// so that the editor puts the comment where its words are, also after they moved with their content element or their
// entry of a list; the entry a comment is put in, taken from the page; and the e-mail to the people a task or a
// comment mentions with an @.

// anchorInfo says where the place of a comment is now.
type anchorInfo struct {
	// Field is the path of the field the passage is in now (see task.Anchor.Field).
	Field string `json:"field"`
	// Lost: the passage is no longer in the page (its words changed, or the page is gone); the comment stays on the
	// field it was on.
	Lost bool `json:"lost,omitempty"`
}

// pageModelOf is a page (resource path) as who sees it in the editor: the user's draft of it, else the page; nil
// where neither can be read.
func (a *API) pageModelOf(ctx context.Context, who *authz.Principal, resourcePath string) *model.Model {
	var data []byte
	if a.Drafts != nil {
		if own, err := a.Drafts.Get(ctx, who.User, resourcePath); err == nil && own != nil {
			data = []byte(own.Data)
		}
	}
	if data == nil {
		loaded, err := a.Guarded.Get(ctx, resourcePath)
		if err != nil {
			return nil
		}
		data = loaded.Data
	}
	pageModel, err := model.Parse(resourcePath, data)
	if err != nil {
		return nil
	}
	return pageModel
}

// pageTexts is what the anchors of comments find their places in: the text of every field of a page (see
// task.Anchor.Locate), a text of running text also as the editor shows it, without its marks; and where each entry of
// a list of entries lies, by task.EntryKey.
type pageTexts struct {
	fields  []task.FieldText
	entries map[string]string
}

// textsOf collects the texts and the entries of a page.
func textsOf(pageModel *model.Model) *pageTexts {
	texts := &pageTexts{entries: map[string]string{}}
	texts.collect("title", pageModel.Title)
	texts.collect("fields", pageModel.Fields)
	texts.collect("meta", pageModel.Meta)
	return texts
}

// collect adds the texts in value, which lies at fieldPath in a page: a text itself, the texts in the fields of a
// mapping (by their names, sorted) and in the entries of a list (by their places), and where an entry with an id is.
func (texts *pageTexts) collect(fieldPath string, value any) {
	switch typed := value.(type) {
	case string:
		values := []string{typed}
		if plain := theme.PlainText(typed); plain != typed {
			values = append(values, plain)
		}
		texts.fields = append(texts.fields, task.FieldText{Path: fieldPath, Texts: values})
	case map[string]any:
		names := make([]string, 0, len(typed))
		for name := range typed {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			texts.collect(fieldPath+"."+name, typed[name])
		}
	case []any:
		for i, entry := range typed {
			at := fieldPath + "." + strconv.Itoa(i)
			if values, ok := entry.(map[string]any); ok {
				if id, ok := values["id"].(string); ok && id != "" {
					texts.entries[task.EntryKey(fieldPath, id)] = at
				}
			}
			texts.collect(at, entry)
		}
	}
}

// entryOfField is the id of the innermost entry of a list of entries that the path of a field leads through in a
// page; "" where it leads through none.
func entryOfField(pageModel *model.Model, fieldPath string) string {
	var value any = map[string]any{"fields": pageModel.Fields, "meta": pageModel.Meta}
	id := ""
	for _, segment := range strings.Split(fieldPath, ".") {
		switch typed := value.(type) {
		case map[string]any:
			value = typed[segment]
		case []any:
			i, err := strconv.Atoi(segment)
			if err != nil || i < 0 || i >= len(typed) {
				return id
			}
			value = typed[i]
			if entry, ok := value.(map[string]any); ok {
				if own, ok := entry["id"].(string); ok && own != "" {
					id = own
				}
			}
		default:
			return id
		}
	}
	return id
}

// placeAnchor puts into an anchor the entry its field lies in, in the page (subject) as who sees it in the editor,
// whatever the request said.
func (a *API) placeAnchor(ctx context.Context, who *authz.Principal, subject string, anchor *task.Anchor) {
	anchor.Entry = ""
	if pageModel := a.pageModelOf(ctx, who, subject); pageModel != nil {
		anchor.Entry = entryOfField(pageModel, anchor.Field)
	}
}

// anchorOf works out where the place of a comment is now, for who: the field where its entry lies now, and in it, or
// elsewhere, its words. pages holds the texts of the pages read so far (nil for one that cannot be read), so that
// every page is read once.
func (a *API) anchorOf(ctx context.Context, who *authz.Principal, commented *task.Task,
	pages map[string]*pageTexts,
) *anchorInfo {
	if commented.Anchor == nil || commented.Subject == "" {
		return nil
	}
	texts, read := pages[commented.Subject]
	if !read {
		if pageModel := a.pageModelOf(ctx, who, commented.Subject); pageModel != nil {
			texts = textsOf(pageModel)
		}
		pages[commented.Subject] = texts
	}
	if texts == nil {
		return &anchorInfo{Field: commented.Anchor.Field, Lost: true}
	}
	anchor := *commented.Anchor
	field, kept := anchor.FollowEntry(texts.entries)
	anchor.Field = field
	if !kept && anchor.Quote == "" {
		return &anchorInfo{Field: field, Lost: true}
	}
	field, found := anchor.Locate(texts.fields)
	return &anchorInfo{Field: field, Lost: !found}
}

// taskLink is the link in an e-mail to a task: a comment opens in the editor of its page, at its place, any other task
// in the list of tasks.
func (a *API) taskLink(about *task.Task) string {
	if about.Anchor != nil && model.IsModelFile(about.Subject) {
		return a.link("#/edit" + about.Subject + "?comment=" + about.ID)
	}
	return a.link("#/tasks?task=" + about.ID)
}

// notifyMentions tells the people that text, which by wrote in the task about, mentions with an @ (see task.Mentions)
// of it by e-mail: those Camus knows an address of, who see what the task is about; not by, nor who is among told and
// heard of it already.
func (a *API) notifyMentions(ctx context.Context, by, text string, about *task.Task, told ...string) {
	if a.Mail == nil {
		return
	}
	name := a.displayName(ctx, by)
	for _, user := range task.Mentions(text) {
		if user == by || slices.Contains(told, user) {
			continue
		}
		if mentioned, _ := a.PersonOf(ctx, user); mentioned != nil && about.Subject != "" &&
			a.sites().Hides(mentioned, about.Subject) {
			continue
		}
		person, ok := a.addresseeNamed(ctx, user)
		if !ok {
			continue
		}
		a.tell(ctx, person, usersettings.MailTasks, func(lang string) (string, string) {
			params := map[string]string{
				"by": name, "title": about.Title, "text": strings.TrimSpace(text), "link": a.taskLink(about),
				"quote": "",
			}
			if about.Anchor != nil && about.Anchor.Quote != "" {
				quote := map[string]string{"quote": about.Anchor.Quote}
				params["quote"] = a.notifyText(lang, "task.mention.quote", quote)
			}
			return a.notifyText(lang, "task.mention.subj", params), a.notifyText(lang, "task.mention.text", params)
		})
	}
}
