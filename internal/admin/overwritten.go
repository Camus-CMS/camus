package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/usersettings"
	"github.com/camus-cms/camus/internal/workspace"
	"github.com/camus-cms/camus/internal/yamlmerge"
)

// Whoever made changes to a page that somebody else then saved over without having seen them learns of it: what of
// their changes is lost, who saved, and when. That is a draft saved anyway although the page was saved since it
// began, a draft that began over a version of the page its editor had not seen (with "Keep my version"), and a merge
// that kept the version of the one who merged where both changed a field. What their changes were comes from the
// page the saved version began from (draft.Draft.Origin) and the page it replaced: the journal tells who made the
// changes between the two (see journal.Chain), yamlmerge.Lost what of them the saved version does not keep. Nothing is
// told where it keeps everything.
//
// They learn it until they dismiss it (usersettings.Notice): in the editor of the page (with the heartbeat, see
// presence_api.go), on the dashboard, and by e-mail where they leave that on (usersettings.MailOverwritten).
//
//	GET  /_camus/api/notices          what the user is told, the newest first
//	POST /_camus/api/notices/dismiss  {"ids"}: seen

func (a *API) registerNotices(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/notices", a.need(RoleEditor, a.listNotices))
	mux.HandleFunc("POST /_camus/api/notices/dismiss", a.need(RoleEditor, a.dismissNotices))
}

// noticeOut is a notice for the UI: the fields lost with names for people, who did it with their name, and the site
// of the page.
type noticeOut struct {
	usersettings.Notice
	Fields []mergeField `json:"fields,omitempty"`
	ByName string       `json:"by_name"`
	Site   string       `json:"site,omitempty"`
}

func (a *API) noticeOut(ctx context.Context, notice usersettings.Notice) noticeOut {
	out := noticeOut{Notice: notice, ByName: a.displayName(ctx, notice.By)}
	if len(notice.Fields) > 0 {
		out.Fields = mergeFields(notice.Fields)
	}
	if found := a.sites().ForResource(notice.Path); found != nil {
		out.Site = found.Name
	}
	return out
}

// noticesOf returns what a user is told, the newest first; with match, only that.
func (a *API) noticesOf(ctx context.Context, user string, match func(usersettings.Notice) bool) ([]noticeOut, error) {
	out := []noticeOut{}
	if a.UserSettings == nil || user == "" {
		return out, nil
	}
	notices, err := a.UserSettings.Notices(ctx, user)
	if err != nil {
		return nil, err
	}
	for _, notice := range slices.Backward(notices) {
		if match == nil || match(notice) {
			out = append(out, a.noticeOut(ctx, notice))
		}
	}
	return out, nil
}

func (a *API) listNotices(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	notices, err := a.noticesOf(r.Context(), who.User, nil)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, notices)
}

func (a *API) dismissNotices(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || len(in.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New(`"ids" names the notices seen`))
		return
	}
	if a.UserSettings == nil || who.User == "" {
		writeJSON(w, http.StatusOK, map[string]int{"dismissed": 0})
		return
	}
	n, err := a.UserSettings.DismissNotices(r.Context(), who.User, in.IDs)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"dismissed": n})
}

// contentSum is the SHA-256 (hex) of a content, as the journal records it.
func contentSum(content []byte) string {
	digest := sha256.Sum256(content)
	return hex.EncodeToString(digest[:])
}

// overwrite is a save of a page over changes its saver had not seen.
type overwrite struct {
	path   string
	origin []byte // the page the saved version began from
	before []byte // the page it replaced
	after  []byte // the page as saved
	merged bool   // after is a merge with before
}

// tellOverwritten tells who made the changes from origin to before what of them the save loses, unless the saver made
// them; the save is done.
func (a *API) tellOverwritten(ctx context.Context, saver string, save overwrite) {
	if a.UserSettings == nil || a.Journal == nil || len(save.origin) == 0 || save.before == nil ||
		string(save.origin) == string(save.before) {
		return
	}
	var lost []string
	if origin, err := yamlmerge.Parse(save.origin); err == nil {
		before, errBefore := yamlmerge.Parse(save.before)
		after, errAfter := yamlmerge.Parse(save.after)
		if errBefore == nil && errAfter == nil {
			if lost = yamlmerge.Lost(origin, before, after); len(lost) == 0 {
				return // the save keeps all of it
			}
		}
	}
	from, to := contentSum(save.origin), contentSum(save.before)
	chain, complete, err := a.Journal(ctx).Chain(ctx, save.path, from, to, time.Now())
	if err != nil {
		a.Log.ErrorContext(ctx, "who saved what a save replaces", "path", save.path, "err", err)
		return
	}
	if !complete { // the page did not come from origin through Camus alone: only the last save is known
		chain = chain[max(len(chain)-1, 0):]
	}
	if len(chain) == 0 {
		return
	}
	var authors []string
	for _, entry := range chain {
		for _, user := range append([]string{entry.User}, entry.With...) {
			if user != "" && user != saver && !slices.Contains(authors, user) {
				authors = append(authors, user)
			}
		}
	}
	notice := usersettings.Notice{
		Kind: usersettings.NoticeOverwritten, By: saver, Path: save.path, Workspace: workspace.NameFrom(ctx),
		Fields: lost, Merged: save.merged, At: time.Now().UTC(),
	}
	if page, err := model.Parse(save.path, save.before); err == nil {
		notice.Title = page.Title
	}
	if last := chain[len(chain)-1]; last.Kept {
		notice.State = last.After // the history shows it again
	}
	for _, author := range authors {
		told, err := a.UserSettings.AddNotice(ctx, author, notice)
		if err != nil {
			a.Log.ErrorContext(ctx, "telling somebody that their changes were saved over failed", "path", save.path,
				"user", author, "err", err)
			continue
		}
		a.Log.InfoContext(ctx, "changes saved over", "path", save.path, "user", author, "by", saver,
			"fields", len(lost), "merged", save.merged)
		a.mailOverwritten(ctx, author, told)
	}
}

// mailOverwritten tells somebody by e-mail that their changes were saved over, where they leave that on.
func (a *API) mailOverwritten(ctx context.Context, user string, notice usersettings.Notice) {
	if a.Mail == nil {
		return
	}
	person, ok := a.addresseeNamed(ctx, user)
	if !ok {
		return
	}
	name := a.displayName(ctx, notice.By)
	loc := time.UTC
	if found := a.sites().ForResource(notice.Path); found != nil {
		loc = found.Location()
	}
	space := ""
	if notice.Workspace != "" {
		space = notice.Workspace
		if found, err := a.workspaceNamed(ctx, notice.Workspace); err == nil && found != nil && found.Title != "" {
			space = found.Title
		}
	}
	fields := make([]string, 0, len(notice.Fields))
	for _, field := range notice.Fields {
		fields = append(fields, mergeFieldName(field))
	}
	a.tell(ctx, person, usersettings.MailOverwritten, func(lang string) (string, string) {
		title := notice.Title
		if title == "" {
			title = notice.Path
		}
		params := map[string]string{
			"by": name, "title": title, "path": notice.Path, "time": a.notifyTime(lang, notice.At, loc),
			"in": "", "fields": "", "history": "", "link": a.link(noticeLink(notice)),
		}
		if space != "" {
			params["in"] = a.notifyText(lang, "in", map[string]string{"workspace": space})
		}
		if len(fields) > 0 {
			params["fields"] = a.notifyText(lang, "overwritten.fields", map[string]string{
				"fields": strings.Join(fields, ", "),
			})
		}
		if notice.State != "" {
			params["history"] = a.notifyText(lang, "overwritten.history", nil)
		}
		key := "overwritten.text"
		if notice.Merged {
			key = "overwritten.merged"
		}
		return a.notifyText(lang, "overwritten.subj", params), a.notifyText(lang, key, params)
	})
}

// noticeLink is the place in the UI a notice leads to: the history of the page, comparing it as it is with the
// version the user's changes had left, where it is kept; else the page.
func noticeLink(notice usersettings.Notice) string {
	if notice.State != "" {
		return "#/history" + notice.Path + "?with=" + url.QueryEscape(notice.State)
	}
	return "#/edit" + notice.Path
}
