package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/task"
)

// The tasks of the editors (see package task). Every editor sees every task, creates tasks, takes them over, changes
// and comments them; only who created a task, or an administrator, deletes it. Who wrote a comment changes it; who
// wrote it, or an administrator, deletes it. A task about a page, a file or a folder follows it when it moves
// (relocate_api.go), or its site is renamed (sites_api.go). A task made of a hint is done by itself once the hint no
// longer holds (hints_api.go): the list of tasks looks first. A comment on a field of a page or on a passage of its
// text is a task with an anchor (see comments.go); whom a task or a comment mentions with an @ hears of it.
//
//	GET    /_camus/api/tasks                  the tasks (?state=open|done, ?mine=true, ?subject=<path>&below=true)
//	POST   /_camus/api/tasks                  create one: {"title", "text", "subject", "assignee"|"role", "due"}, and
//	                                          "hint" for one made of a hint about the subject, "anchor" for a comment
//	                                          on a place in the page that is the subject: {"field", "label", "quote",
//	                                          "before", "after"}, its title taken from its text where it has none
//	GET    /_camus/api/tasks/{id}             one task
//	PATCH  /_camus/api/tasks/{id}             change fields of it (the same fields and "state"; "anchor" moves a
//	                                          comment to another place in its page)
//	POST   /_camus/api/tasks/{id}/comments    comment it: {"text"}
//	PATCH  /_camus/api/tasks/{id}/comments/{comment}
//	                                          change a comment of one's own: {"text"}
//	DELETE /_camus/api/tasks/{id}/comments/{comment}
//	                                          delete a comment (who wrote it, or an administrator)
//	DELETE /_camus/api/tasks/{id}             delete it (who created it, or an administrator)
//	GET    /_camus/api/people                 whom a task can be for: the people and the roles Camus knows
func (a *API) registerTasks(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/tasks", a.need(RoleEditor, a.withTasks(a.listTasks)))
	mux.HandleFunc("POST /_camus/api/tasks", a.need(RoleEditor, a.withTasks(a.createTask)))
	mux.HandleFunc("GET /_camus/api/tasks/{id}", a.need(RoleEditor, a.withTasks(a.getTask)))
	mux.HandleFunc("PATCH /_camus/api/tasks/{id}", a.need(RoleEditor, a.withTasks(a.updateTask)))
	mux.HandleFunc("DELETE /_camus/api/tasks/{id}", a.need(RoleEditor, a.withTasks(a.deleteTask)))
	mux.HandleFunc("POST /_camus/api/tasks/{id}/comments", a.need(RoleEditor, a.withTasks(a.commentTask)))
	mux.HandleFunc("PATCH /_camus/api/tasks/{id}/comments/{comment}", a.need(RoleEditor, a.withTasks(a.editComment)))
	mux.HandleFunc("DELETE /_camus/api/tasks/{id}/comments/{comment}",
		a.need(RoleEditor, a.withTasks(a.deleteComment)))
	mux.HandleFunc("GET /_camus/api/people", a.need(RoleEditor, a.people))
}

// errNoTasks: the server keeps no tasks.
var errNoTasks = errors.New("this server keeps no tasks")

// errAnchorNoPage: a comment on a place in something that is no page.
var errAnchorNoPage = fmt.Errorf("%w: a comment on a field or a passage is about a page", task.ErrInvalid)

// errNotYourTask: somebody who neither created a task nor is an administrator tried to delete it.
var errNotYourTask = errors.New("only who created a task, or an administrator, may delete it")

func (a *API) withTasks(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
		if a.Tasks == nil {
			writeErr(w, http.StatusNotImplemented, errNoTasks)
			return
		}
		next(w, r, who)
	}
}

// taskView is a task as the API shows it: with what its subject is, where the place of a comment is now (see
// comments.go), and what the user may do with it.
type taskView struct {
	*task.Task
	SubjectInfo *subjectInfo `json:"subject_info,omitempty"`
	AnchorInfo  *anchorInfo  `json:"anchor_info,omitempty"`
	// Mine: it is for the user (assigned to them or to a role of theirs) and not done.
	Mine      bool `json:"mine"`
	MayDelete bool `json:"may_delete"`
	// MayDeleteComments: the user may delete the comments of others too (an administrator); their own anybody may.
	MayDeleteComments bool `json:"may_delete_comments,omitempty"`
}

// subjectInfo says what the subject of a task is.
type subjectInfo struct {
	// Kind: "page", "file", "folder", "site" (the root of a site) or "library" (the root of the library).
	Kind string `json:"kind"`
	// Site is the name of the site it lies in (site.LibraryName for the library); "" when it lies in no site any more.
	Site string `json:"site"`
	// Rel is its path in the site ("/" for the site itself).
	Rel string `json:"rel"`
	// Title is the title of a page.
	Title string `json:"title,omitempty"`
	// Missing: it is not there (any more), e.g. the page was deleted.
	Missing bool `json:"missing,omitempty"`
}

// subjectOf works out what the resource path is: a page, a file, a folder, a site, or something that is not there.
func (a *API) subjectOf(ctx context.Context, resourcePath string) *subjectInfo {
	contentSite := a.sites().ForResource(resourcePath)
	if contentSite == nil || contentSite.IsLibrary() && !a.Library {
		return &subjectInfo{Kind: guessKind(resourcePath), Rel: resourcePath, Missing: true}
	}
	rel, _ := contentSite.Rel(resourcePath)
	if rel == "" {
		rel = "/"
	}
	info := &subjectInfo{Site: contentSite.Name, Rel: rel}
	if contentSite.IsLibrary() {
		info.Site = site.LibraryName
	}
	switch {
	case rel == "/":
		info.Kind = "site"
		if contentSite.IsLibrary() {
			info.Kind = "library"
		}
	case model.IsModelFile(resourcePath):
		info.Kind = "page"
		loaded, err := a.Guarded.Get(ctx, resourcePath)
		if err != nil {
			info.Missing = true
			break
		}
		if pageModel, err := model.Parse(resourcePath, loaded.Data); err == nil {
			info.Title = pageModel.Title
		}
	default:
		if exists, _ := a.folderExists(ctx, resourcePath); exists {
			info.Kind = "folder"
		} else if _, err := resource.StatOf(ctx, a.Guarded, resourcePath); err == nil {
			info.Kind = "file"
		} else {
			info.Kind, info.Missing = guessKind(resourcePath), true
		}
	}
	return info
}

// guessKind is the kind of something that is not there, by its name: a page, a file (it has an ending) or a folder.
func guessKind(p string) string {
	switch {
	case model.IsModelFile(p):
		return "page"
	case path.Ext(p) != "":
		return "file"
	}
	return "folder"
}

// checkSubject cleans the subject of a change and makes sure it is a page, a file or a folder of a site or of the
// library that is there, or a site itself.
func (a *API) checkSubject(ctx context.Context, change *task.Change) error {
	if change.Subject == nil || *change.Subject == "" {
		return nil
	}
	cleaned, err := resource.Clean(*change.Subject)
	if err != nil {
		return fmt.Errorf("%w: %q is no path", task.ErrInvalid, *change.Subject)
	}
	info := a.subjectOf(ctx, cleaned)
	if info.Site == "" {
		return fmt.Errorf("%w: a task can be about a page, a file or a folder of a site or of the library, not %s",
			task.ErrInvalid, cleaned)
	}
	if info.Missing {
		return fmt.Errorf("%w: %s does not exist", task.ErrInvalid, cleaned)
	}
	change.Subject = &cleaned
	return nil
}

// errAssigneeUnseen: a task for somebody about something they do not see (see site.Registry.Hides).
var errAssigneeUnseen = fmt.Errorf("%w: the person it is for does not see what it is about", task.ErrInvalid)

// checkAssignee refuses a task for somebody about something they do not see: a hidden part of a site they are not
// among the people of, say (before: the task as it is; nil for a new one). Somebody the editorial server does not know
// (yet) is not asked.
func (a *API) checkAssignee(ctx context.Context, change task.Change, before *task.Task) error {
	subject, assignee := "", ""
	if before != nil {
		subject, assignee = before.Subject, before.Assignee
	}
	if change.Subject != nil {
		subject = *change.Subject
	}
	if change.Assignee != nil {
		assignee = *change.Assignee
	}
	if subject == "" || assignee == "" || change.Subject == nil && change.Assignee == nil {
		return nil
	}
	if person, _ := a.PersonOf(ctx, assignee); person != nil && a.sites().Hides(person, subject) {
		return fmt.Errorf("%w: %s", errAssigneeUnseen, assignee)
	}
	return nil
}

// views turns tasks into what the API shows, working out each subject once, and reading each page with comments on it
// once.
func (a *API) views(ctx context.Context, who *authz.Principal, tasks []*task.Task) []taskView {
	subjects := map[string]*subjectInfo{}
	pages := map[string]*pageTexts{}
	out := make([]taskView, 0, len(tasks))
	for _, listed := range tasks {
		view := taskView{
			Task:              listed,
			Mine:              listed.IsMine(who.User, who.Has),
			MayDelete:         listed.Creator == who.User || who.Has(RoleAdmin),
			MayDeleteComments: who.Has(RoleAdmin),
		}
		if listed.Subject != "" {
			if subjects[listed.Subject] == nil {
				subjects[listed.Subject] = a.subjectOf(ctx, listed.Subject)
			}
			view.SubjectInfo = subjects[listed.Subject]
		}
		view.AnchorInfo = a.anchorOf(ctx, who, listed, pages)
		out = append(out, view)
	}
	return out
}

// sortTasks puts what is not done first, the earliest due first (without a due date after those with one), then the
// newest; what is done after it, the one done last first.
func sortTasks(tasks []*task.Task) {
	sort.SliceStable(tasks, func(i, j int) bool {
		x, y := tasks[i], tasks[j]
		if xd, yd := x.State == task.StateDone, y.State == task.StateDone; xd != yd {
			return !xd
		} else if xd {
			return x.Closed().After(y.Closed())
		}
		if x.Due != y.Due {
			return y.Due == "" || x.Due != "" && x.Due < y.Due
		}
		return x.Created.After(y.Created)
	})
}

func (a *API) listTasks(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	query := r.URL.Query()
	state, mine, below := query.Get("state"), query.Get("mine") == "true", query.Get("below") == "true"
	if state != "" && state != "open" && state != task.StateDone {
		writeErr(w, http.StatusBadRequest, errors.New("state is open or done"))
		return
	}
	subject := query.Get("subject")
	if subject != "" {
		cleaned, err := resource.Clean(subject)
		if err != nil {
			writeErr(w, http.StatusBadRequest, errors.New("invalid subject"))
			return
		}
		subject = cleaned
	}
	a.settleTasks(r.Context())
	tasks, err := a.Tasks.List(r.Context(), func(candidate *task.Task) bool {
		switch {
		case state == "open" && candidate.State == task.StateDone,
			state == task.StateDone && candidate.State != task.StateDone:
			return false
		case mine && !candidate.IsMine(who.User, who.Has), candidate.Subject != "" && !a.admits(who, candidate.Subject):
			return false
		case subject != "" && candidate.Subject != subject:
			return below && strings.HasPrefix(candidate.Subject, strings.TrimSuffix(subject, "/")+"/")
		}
		return true
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sortTasks(tasks)
	writeJSON(w, http.StatusOK, map[string]any{"tasks": a.views(r.Context(), who, tasks)})
}

// decodeChange reads the fields of a task from the body of a request; false when it is none (answered).
func decodeChange(w http.ResponseWriter, r *http.Request) (task.Change, bool) {
	var change task.Change
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&change); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return change, false
	}
	return change, true
}

func (a *API) createTask(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	change, ok := decodeChange(w, r)
	if !ok {
		return
	}
	if err := a.checkSubject(r.Context(), &change); err != nil {
		a.taskFail(w, r, err)
		return
	}
	if change.Anchor != nil {
		if change.Subject == nil || !model.IsModelFile(*change.Subject) {
			a.taskFail(w, r, errAnchorNoPage)
			return
		}
		a.placeAnchor(r.Context(), who, *change.Subject, change.Anchor)
	}
	if err := a.hintOfTask(r.Context(), change); err != nil {
		a.hintFail(w, r, err)
		return
	}
	if err := a.checkAssignee(r.Context(), change, nil); err != nil {
		a.taskFail(w, r, err)
		return
	}
	created, err := a.Tasks.Create(r.Context(), who.User, change)
	if err != nil {
		a.taskFail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "task created", "task", created.ID, "subject", created.Subject, "user", who.User)
	a.notifyTask(r.Context(), who.User, "", created)
	a.notifyMentions(r.Context(), who.User, created.Text, created, created.Assignee)
	writeJSON(w, http.StatusCreated, a.views(r.Context(), who, []*task.Task{created})[0])
}

func (a *API) getTask(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	found, err := a.visibleTask(r.Context(), who, r.PathValue("id"))
	if err != nil {
		a.taskFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.views(r.Context(), who, []*task.Task{found})[0])
}

func (a *API) updateTask(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	change, ok := decodeChange(w, r)
	if !ok {
		return
	}
	if err := a.checkSubject(r.Context(), &change); err != nil {
		a.taskFail(w, r, err)
		return
	}
	before, err := a.visibleTask(r.Context(), who, r.PathValue("id"))
	if err != nil {
		a.taskFail(w, r, err)
		return
	}
	if err := a.checkAssignee(r.Context(), change, before); err != nil {
		a.taskFail(w, r, err)
		return
	}
	if change.Anchor != nil {
		subject := before.Subject
		if change.Subject != nil {
			subject = *change.Subject
		}
		if !model.IsModelFile(subject) {
			a.taskFail(w, r, errAnchorNoPage)
			return
		}
		a.placeAnchor(r.Context(), who, subject, change.Anchor)
	}
	updated, err := a.Tasks.Update(r.Context(), r.PathValue("id"), who.User, change)
	if err != nil {
		a.taskFail(w, r, err)
		return
	}
	a.notifyTask(r.Context(), who.User, before.Assignee, updated)
	if updated.Text != before.Text {
		// only who is mentioned anew, and not the person it was given to just now: the others heard of it already
		told := task.Mentions(before.Text)
		if updated.Assignee != before.Assignee {
			told = append(told, updated.Assignee)
		}
		a.notifyMentions(r.Context(), who.User, updated.Text, updated, told...)
	}
	writeJSON(w, http.StatusOK, a.views(r.Context(), who, []*task.Task{updated})[0])
}

func (a *API) commentTask(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	if _, err := a.visibleTask(r.Context(), who, r.PathValue("id")); err != nil {
		a.taskFail(w, r, err)
		return
	}
	updated, err := a.Tasks.Comment(r.Context(), r.PathValue("id"), who.User, body.Text)
	if err != nil {
		a.taskFail(w, r, err)
		return
	}
	told := a.notifyComment(r.Context(), who.User, body.Text, updated)
	a.notifyMentions(r.Context(), who.User, body.Text, updated, told...)
	writeJSON(w, http.StatusOK, a.views(r.Context(), who, []*task.Task{updated})[0])
}

// editComment changes a comment of the user's own. Whom the new text mentions with an @, and the old did not, hears of
// it.
func (a *API) editComment(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	before, err := a.visibleTask(r.Context(), who, r.PathValue("id"))
	if err != nil {
		a.taskFail(w, r, err)
		return
	}
	edited, err := a.Tasks.EditComment(r.Context(), before.ID, r.PathValue("comment"), who.User, body.Text)
	if err != nil {
		a.taskFail(w, r, err)
		return
	}
	var told []string
	for _, entry := range before.Log {
		if entry.ID == r.PathValue("comment") {
			told = task.Mentions(entry.Text)
		}
	}
	a.notifyMentions(r.Context(), who.User, body.Text, edited, told...)
	writeJSON(w, http.StatusOK, a.views(r.Context(), who, []*task.Task{edited})[0])
}

// deleteComment deletes a comment: one's own, or as an administrator anyone's.
func (a *API) deleteComment(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	found, err := a.visibleTask(r.Context(), who, r.PathValue("id"))
	if err != nil {
		a.taskFail(w, r, err)
		return
	}
	commentID := r.PathValue("comment")
	deleted, err := a.Tasks.DeleteComment(r.Context(), found.ID, commentID, who.User, who.Has(RoleAdmin))
	if err != nil {
		a.taskFail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "comment deleted", "task", found.ID, "comment", commentID, "user", who.User)
	writeJSON(w, http.StatusOK, a.views(r.Context(), who, []*task.Task{deleted})[0])
}

func (a *API) deleteTask(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	found, err := a.visibleTask(r.Context(), who, r.PathValue("id"))
	if err != nil {
		a.taskFail(w, r, err)
		return
	}
	if found.Creator != who.User && !who.Has(RoleAdmin) {
		a.taskFail(w, r, errNotYourTask)
		return
	}
	if err := a.Tasks.Delete(r.Context(), found.ID); err != nil {
		a.taskFail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "task deleted", "task", found.ID, "title", found.Title, "user", who.User)
	w.WriteHeader(http.StatusNoContent)
}

// taskFail answers with what went wrong with a task.
func (a *API) taskFail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, task.ErrNotFound), errors.Is(err, task.ErrNoComment):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, task.ErrInvalid):
		writeErr(w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, errNotYourTask), errors.Is(err, task.ErrNotYours):
		writeErr(w, http.StatusForbidden, err)
	default:
		a.fail(w, r, err)
	}
}

// moveTasks gives the tasks about from, or about something in it, the same subject at to: a move took it there. A
// failure is only logged; the move is done either way.
func (a *API) moveTasks(ctx context.Context, user, from, to string) {
	if a.Tasks == nil {
		return
	}
	n, err := a.Tasks.MoveSubjects(ctx, user, from, to)
	if err != nil {
		a.Log.ErrorContext(ctx, "moving the tasks along failed", "from", from, "to", to, "err", err)
	} else if n > 0 {
		a.Log.InfoContext(ctx, "tasks moved along", "from", from, "to", to, "count", n)
	}
}

// person is somebody a task can be for: the user name and, where Camus knows it, the name to show.
type person struct {
	Name    string `json:"name"`
	Display string `json:"display,omitempty"`
}

// people answers whom a task can be for: the active accounts of the built-in login, everybody who appears in a task,
// and the user; and the roles: the standard ones, those of the accounts and their groups, of the settings of access
// (see package access) and of the tasks. With a gateway Camus knows only who used the tasks so far; any other name can
// be typed all the same.
func (a *API) people(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	display := map[string]string{who.User: who.Name}
	roles := map[string]bool{RoleEditor: true, RolePublisher: true, RoleAdmin: true}
	if a.Auth != nil {
		for _, user := range a.Auth.Store.List() {
			if user.Disabled {
				continue
			}
			display[user.Username] = user.DisplayName
			for _, role := range user.Roles {
				roles[role] = true
			}
		}
		for _, group := range a.Auth.Store.Groups() {
			for _, role := range group.Roles {
				roles[role] = true
			}
		}
	}
	for _, contentSite := range a.admittedSites(who) { // the roles that may see protected pages
		index, err := a.accessIndex(r.Context(), contentSite)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		for _, role := range index.Roles() {
			roles[role] = true
		}
	}
	if a.Tasks != nil {
		tasks, err := a.Tasks.List(r.Context(), nil)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		seen := func(name string) {
			if _, ok := display[name]; name != "" && !ok {
				display[name] = ""
			}
		}
		for _, listed := range tasks {
			seen(listed.Creator)
			seen(listed.Assignee)
			for _, entry := range listed.Log {
				seen(entry.User)
			}
			if listed.Role != "" {
				roles[listed.Role] = true
			}
		}
	}
	out := struct {
		People []person `json:"people"`
		Roles  []string `json:"roles"`
	}{People: []person{}, Roles: []string{}}
	for name, shown := range display {
		if shown == name {
			shown = ""
		}
		out.People = append(out.People, person{Name: name, Display: shown})
	}
	sort.Slice(out.People, func(i, j int) bool { return out.People[i].Name < out.People[j].Name })
	for role := range roles {
		out.Roles = append(out.Roles, role)
	}
	slices.Sort(out.Roles)
	writeJSON(w, http.StatusOK, out)
}
