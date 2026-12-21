package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type taskAnswer struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Subject     string `json:"subject"`
	State       string `json:"state"`
	Assignee    string `json:"assignee"`
	Role        string `json:"role"`
	Due         string `json:"due"`
	Creator     string `json:"creator"`
	Hint        string `json:"hint"`
	Mine        bool   `json:"mine"`
	MayDelete   bool   `json:"may_delete"`
	SubjectInfo *struct {
		Kind    string `json:"kind"`
		Site    string `json:"site"`
		Rel     string `json:"rel"`
		Title   string `json:"title"`
		Missing bool   `json:"missing"`
	} `json:"subject_info"`
	Log []struct {
		ID      string `json:"id"`
		User    string `json:"user"`
		Kind    string `json:"kind"`
		Text    string `json:"text"`
		Deleted bool   `json:"deleted"`
	} `json:"log"`
	MayDeleteComments bool `json:"may_delete_comments"`
}

func taskOf(t *testing.T, w *httptest.ResponseRecorder, status int) taskAnswer {
	t.Helper()
	var out taskAnswer
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("want %d, got %d %s", status, w.Code, w.Body)
	}
	return out
}

func tasksOf(t *testing.T, h http.Handler, query string, who func(*http.Request)) []taskAnswer {
	t.Helper()
	var out struct{ Tasks []taskAnswer }
	w := do(h, "GET", "/_camus/api/tasks"+query, who)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("tasks%s: %d %s", query, w.Code, w.Body)
	}
	return out.Tasks
}

func titles(tasks []taskAnswer) string {
	out := make([]string, 0, len(tasks))
	for _, x := range tasks {
		out = append(out, x.Title)
	}
	return strings.Join(out, ", ")
}

// Editors keep tasks: about a page, a folder, a site or nothing in particular, for a person or a role, with a due date
// and comments. Everybody sees them all; the list says which are the user's.
func TestEditorsKeepTasks(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")

	page := taskOf(t, do(editorial, "POST", "/_camus/api/tasks",
		`{"title":"Picture in Article A","subject":"/sites/demo/news/a.yaml","assignee":"ben","due":"2026-11-30"}`, asEditor), 201)
	if page.Creator != editor || page.State != "open" || page.Mine || !page.MayDelete || page.SubjectInfo == nil ||
		*page.SubjectInfo != (struct {
			Kind    string `json:"kind"`
			Site    string `json:"site"`
			Rel     string `json:"rel"`
			Title   string `json:"title"`
			Missing bool   `json:"missing"`
		}{Kind: "page", Site: "demo", Rel: "/news/a.yaml", Title: "Article A"}) {
		t.Fatalf("a task about a page: %+v %+v", page, page.SubjectInfo)
	}
	taskOf(t, do(editorial, "POST", "/_camus/api/tasks", `{"title":"Tidy up the news section","subject":"/sites/demo/news","role":"editor"}`, asEditor), 201)
	taskOf(t, do(editorial, "POST", "/_camus/api/tasks", `{"title":"Redesign the blog","subject":"/sites/blog","due":"2026-11-15"}`, asBen), 201)
	general := taskOf(t, do(editorial, "POST", "/_camus/api/tasks", `{"title":"Have the legal notice checked","text":"by the lawyer"}`, asBen), 201)
	if general.SubjectInfo != nil || general.Creator != "ben" {
		t.Fatalf("a task about nothing in particular: %+v", general)
	}

	// Everybody sees every task; what is due first comes first.
	if got := titles(tasksOf(t, editorial, "", asEditor)); got != "Redesign the blog, Picture in Article A, Have the legal notice checked, Tidy up the news section" {
		t.Errorf("all tasks: %s", got)
	}
	if got := titles(tasksOf(t, editorial, "?mine=true", asBen)); got !=
		"Picture in Article A, Tidy up the news section" {
		t.Errorf("ben's: assigned to him, or to his role: %s", got)
	}
	if got := titles(tasksOf(t, editorial, "?subject=/sites/demo/news&below=true", asEditor)); got != "Picture in Article A, Tidy up the news section" {
		t.Errorf("about the folder and what is in it: %s", got)
	}
	if got := titles(tasksOf(t, editorial, "?subject=/sites/demo/news/a.yaml", asEditor)); got !=
		"Picture in Article A" {
		t.Errorf("about the page: %s", got)
	}
	if got := tasksOf(t, editorial, "?state=open", asBen); got[1].Title != "Picture in Article A" || !got[1].Mine {
		t.Errorf("the list says which are the user's: %+v", got)
	}

	// Ben works on it, comments it, and finishes it; then it is no longer his, and done comes last.
	update := func(body string, who func(*http.Request), status int) taskAnswer {
		t.Helper()
		return taskOf(t, do(editorial, "PATCH", "/_camus/api/tasks/"+page.ID, body, who), status)
	}
	if got := update(`{"state":"doing"}`, asBen, 200); got.State != "doing" || got.Log[len(got.Log)-1].User != "ben" {
		t.Errorf("in progress: %+v", got)
	}
	if got := taskOf(t, do(editorial, "POST", "/_camus/api/tasks/"+page.ID+"/comments", `{"text":"Photo is requested"}`, asBen), 200); got.Log[len(got.Log)-1].Kind != "comment" {
		t.Errorf("a comment: %+v", got.Log)
	}
	if got := update(`{"state":"done"}`, asBen, 200); got.Mine {
		t.Errorf("done: no longer his: %+v", got)
	}
	if got := titles(tasksOf(t, editorial, "?mine=true", asBen)); got != "Tidy up the news section" {
		t.Errorf("ben's open ones: %s", got)
	}
	if got := titles(tasksOf(t, editorial, "?state=done", asEditor)); got != "Picture in Article A" {
		t.Errorf("done: %s", got)
	}
	if got := tasksOf(t, editorial, "", asEditor); got[len(got)-1].Title != "Picture in Article A" {
		t.Errorf("done comes last: %s", titles(got))
	}

	// What a task cannot be.
	for body, status := range map[string]int{
		`{"subject":"/sites/demo/missing.yaml"}`: 422,
		`{"subject":"/themes/paper/theme.yaml"}`: 422, // no part of a site
		`{"subject":"../etc"}`:                   422,
		`{"title":""}`:                           422,
		`{"state":"later"}`:                      422,
		`{"due":"30.11.2026"}`:                   422,
		`{"assignee":"anna","role":"editor"}`:    422,
		`{"color":"red"}`:                        400,
	} {
		if w := do(editorial, "PATCH", "/_camus/api/tasks/"+page.ID, body, asEditor); w.Code != status {
			t.Errorf("%s: want %d, got %d %s", body, status, w.Code, w.Body)
		}
	}
	if w := do(editorial, "POST", "/_camus/api/tasks", `{"text":"without a title"}`, asEditor); w.Code != 422 {
		t.Errorf("a task needs a title: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/tasks/0123456789abcdef", asEditor); w.Code != 404 {
		t.Errorf("an unknown task: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/api/tasks"); w.Code != 401 {
		t.Errorf("not signed in: %d", w.Code)
	}
	crossSite := func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }
	if w := do(editorial, "POST", "/_camus/api/tasks", `{"title":"x"}`, asEditor, crossSite); w.Code != 403 {
		t.Errorf("another site cannot create one for the user: %d", w.Code)
	}

	// Only who created a task, or an administrator, deletes it.
	if w := do(editorial, "DELETE", "/_camus/api/tasks/"+general.ID, asEditor); w.Code != 403 {
		t.Errorf("anna did not create it: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/tasks/"+general.ID, asAdmin); w.Code != 204 {
		t.Errorf("an administrator: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/tasks/"+general.ID, asEditor); w.Code != 404 {
		t.Errorf("deleted: %d", w.Code)
	}

	// Whom a task can be for: the people who appear in the tasks, and the roles.
	var people struct {
		People []struct{ Name string }
		Roles  []string
	}
	if w := do(editorial, "GET", "/_camus/api/people", asEditor); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &people) != nil {
		t.Fatalf("people: %d %s", w.Code, w.Body)
	}
	names := []string{}
	for _, p := range people.People {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "anna,ben" || strings.Join(people.Roles, ",") != "admin,editor,publisher" {
		t.Errorf("people %v, roles %v", names, people.Roles)
	}
}

// A task follows what it is about when that moves or its site is renamed; when it is deleted, the task stays and says
// so.
func TestTasksFollowWhatTheyAreAbout(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	page := taskOf(t, do(editorial, "POST", "/_camus/api/tasks", `{"title":"Shorten the teaser","subject":"/sites/demo/news/a.yaml"}`, asEditor), 201)
	folder := taskOf(t, do(editorial, "POST", "/_camus/api/tasks", `{"title":"Check the section","subject":"/sites/demo/news"}`, asEditor), 201)
	blog := taskOf(t, do(editorial, "POST", "/_camus/api/tasks", `{"title":"Home page","subject":"/sites/blog/index.yaml"}`, asEditor), 201)
	get := func(id string) taskAnswer {
		t.Helper()
		return taskOf(t, do(editorial, "GET", "/_camus/api/tasks/"+id, asEditor), 200)
	}

	if w := do(editorial, "POST", "/_camus/api/files/move", `{"source":"/sites/demo/news","target":"/sites/demo/latest"}`, asEditor); w.Code != 200 {
		t.Fatalf("move: %d %s", w.Code, w.Body)
	}
	if got := get(page.ID); got.Subject != "/sites/demo/latest/a.yaml" || got.SubjectInfo.Missing || got.Log[len(got.Log)-1].Kind != "subject" {
		t.Errorf("the page moved with its folder: %+v", got)
	}
	if got := get(folder.ID); got.Subject != "/sites/demo/latest" || got.SubjectInfo.Kind != "folder" {
		t.Errorf("the folder moved: %+v %+v", got, got.SubjectInfo)
	}
	if w := do(editorial, "POST", "/_camus/api/files/copy", `{"source":"/sites/demo/latest/a.yaml","target":"/sites/demo/latest/copy.yaml"}`, asEditor); w.Code != 200 {
		t.Fatalf("copy: %d %s", w.Code, w.Body)
	}
	if got := get(page.ID); got.Subject != "/sites/demo/latest/a.yaml" {
		t.Errorf("a copy leaves the task where it is: %+v", got)
	}

	if w := do(editorial, "POST", "/_camus/api/site-store/blog/rename", `{"name":"diary"}`, asAdmin); w.Code != 200 {
		t.Fatalf("rename the site: %d %s", w.Code, w.Body)
	}
	if got := get(blog.ID); got.Subject != "/sites/diary/index.yaml" || got.SubjectInfo.Site != "diary" || got.SubjectInfo.Missing {
		t.Errorf("the task went with the site: %+v %+v", got, got.SubjectInfo)
	}

	copied := taskOf(t, do(editorial, "POST", "/_camus/api/tasks", `{"title":"Copy","subject":"/sites/demo/latest/copy.yaml"}`, asEditor), 201)
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/latest/copy.yaml", asEditor); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if got := get(copied.ID); !got.SubjectInfo.Missing || got.SubjectInfo.Kind != "page" {
		t.Errorf("the page is gone, the task says so: %+v", got.SubjectInfo)
	}
}

// A comment on a passage of a page is a task with an anchor: the list says where its words are now, in the page as the
// user sees it in the editor (their draft, else the page), also after they moved to another field, and when they are
// gone.
func TestACommentStaysWithItsPassage(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A\nfields:\n  teaser: Teaser A\n"+
		"  body: \"Doors open at seven. Tickets at the **door** from six.\\n\\nSee you there.\"\n")
	editorial := env.handler("editorial")

	type commentAnswer struct {
		Title  string `json:"title"`
		ID     string `json:"id"`
		Anchor *struct {
			Field, Label, Quote string
		} `json:"anchor"`
		AnchorInfo *struct {
			Field string `json:"field"`
			Lost  bool   `json:"lost"`
		} `json:"anchor_info"`
	}
	commentOf := func(w *httptest.ResponseRecorder, status int) commentAnswer {
		t.Helper()
		var out commentAnswer
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("want %d, got %d %s", status, w.Code, w.Body)
		}
		return out
	}
	created := commentOf(do(editorial, "POST", "/_camus/api/tasks", `{"text": "Half past six, says the poster.",
		"subject": "/sites/demo/news/a.yaml", "anchor": {"field": "fields.body", "label": "Text",
		"quote": "Tickets at the door", "before": "Doors open at seven. ", "after": " from six."}}`, asEditor), 201)
	if created.Title != "Half past six, says the poster." || created.Anchor == nil || created.Anchor.Label != "Text" ||
		created.AnchorInfo == nil || created.AnchorInfo.Field != "fields.body" || created.AnchorInfo.Lost {
		t.Fatalf("a comment on a passage, found in the text as the editor shows it: %+v", created)
	}
	where := func(who func(*http.Request)) string {
		t.Helper()
		got := commentOf(do(editorial, "GET", "/_camus/api/tasks/"+created.ID, who), 200)
		if got.AnchorInfo == nil {
			t.Fatalf("no place: %+v", got)
		}
		if got.AnchorInfo.Lost {
			return "lost at " + got.AnchorInfo.Field
		}
		return got.AnchorInfo.Field
	}

	// the paragraph moves into the teaser: the comment goes along
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A\nfields:\n"+
		"  teaser: \"Doors open at seven.\\nTickets at the door from six.\"\n  body: See you there.\n")
	if got := where(asEditor); got != "fields.teaser" {
		t.Errorf("the passage moved to the teaser: %s", got)
	}
	// in the draft of the editor, its words are changed; ben sees the page
	draft, _ := json.Marshal(map[string]any{"draft": true, "version": "", "yaml": "type: article\ntitle: Article A\n" +
		"fields:\n  teaser: Doors open at seven. Tickets online only.\n  body: See you there.\n"})
	if w := do(editorial, "PUT", "/_camus/api/models/sites/demo/news/a.yaml", string(draft), asEditor); w.Code != 200 {
		t.Fatalf("draft: %d %s", w.Code, w.Body)
	}
	if got := where(asEditor); got != "lost at fields.body" {
		t.Errorf("in the draft the passage is gone: %s", got)
	}
	if got := where(asBen); got != "fields.teaser" {
		t.Errorf("ben sees the page: %s", got)
	}
	listed := tasksOf(t, editorial, "?subject=/sites/demo/news/a.yaml", asBen)
	if len(listed) != 1 || listed[0].Title != created.Title {
		t.Errorf("the comment is among the tasks of the page: %+v", listed)
	}

	// what a comment may not be
	for body, why := range map[string]string{
		`{"text": "x", "subject": "/sites/demo/news", "anchor": {"field": "fields.body"}}`:                      "on a folder",
		`{"text": "x", "anchor": {"field": "fields.body"}}`:                                                     "on nothing",
		`{"subject": "/sites/demo/news/a.yaml", "anchor": {"field": "fields.body"}}`:                            "without text",
		`{"text": "x", "subject": "/sites/demo/news/a.yaml", "anchor": {"field": "../x"}}`:                      "on no field",
		`{"text": "x", "subject": "/sites/demo/news/a.yaml", "anchor": {"field": "fields.body", "quote": " "}}`: "on no words",
	} {
		if w := do(editorial, "POST", "/_camus/api/tasks", body, asEditor); w.Code != 422 {
			t.Errorf("%s: %d %s", why, w.Code, w.Body)
		}
	}
	// moved to the words of the body
	moved := commentOf(do(editorial, "PATCH", "/_camus/api/tasks/"+created.ID, `{"anchor": {"field": "fields.body",
		"label": "Text", "quote": "See you there"}}`, asBen), 200)
	if moved.Anchor == nil || moved.Anchor.Quote != "See you there" || moved.AnchorInfo == nil ||
		moved.AnchorInfo.Field != "fields.body" || moved.AnchorInfo.Lost {
		t.Errorf("moved to other words: %+v", moved)
	}
	if w := do(editorial, "PATCH", "/_camus/api/tasks/"+created.ID, `{"anchor": {"field": "fields.body"},
		"subject": "/sites/demo/news"}`, asEditor); w.Code != 422 {
		t.Errorf("a place in a folder: %d %s", w.Code, w.Body)
	}
	// resolved, it is done; about the whole of another page, it has no place
	if got := taskOf(t, do(editorial, "PATCH", "/_camus/api/tasks/"+created.ID, `{"state": "done"}`, asBen), 200); got.State != "done" {
		t.Errorf("resolved: %+v", got)
	}
	moved = commentOf(do(editorial, "PATCH", "/_camus/api/tasks/"+created.ID, `{"subject": "/sites/demo/index.yaml"}`,
		asBen), 200)
	if moved.Anchor != nil || moved.AnchorInfo != nil {
		t.Errorf("about another page, the comment is about the whole of it: %+v", moved)
	}
}

func TestWhoWroteACommentChangesItAndTheyOrAnAdministratorDeleteIt(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	created := taskOf(t, do(editorial, "POST", "/_camus/api/tasks", `{"title": "Order chairs"}`, asEditor), 201)
	for _, words := range []string{"Forty will do.", "Fifty, the hall says."} {
		taskOf(t, do(editorial, "POST", "/_camus/api/tasks/"+created.ID+"/comments", `{"text": "`+words+`"}`,
			asBen), 200)
	}
	got := taskOf(t, do(editorial, "GET", "/_camus/api/tasks/"+created.ID, asBen), 200)
	first, second := got.Log[1], got.Log[2]
	if first.ID == "" || second.ID == "" || got.MayDeleteComments {
		t.Fatalf("comments with ids; ben deletes his own only: %+v", got)
	}
	comment := func(id string) string { return "/_camus/api/tasks/" + created.ID + "/comments/" + id }

	if w := do(editorial, "PATCH", comment(first.ID), `{"text": "Forty-five."}`, asEditor); w.Code != 403 {
		t.Errorf("another changes ben's comment: %d %s", w.Code, w.Body)
	}
	got = taskOf(t, do(editorial, "PATCH", comment(first.ID), `{"text": "Forty-five."}`, asBen), 200)
	if got.Log[1].Text != "Forty-five." || len(got.Log) != 3 {
		t.Errorf("changed in its place: %+v", got.Log)
	}
	if w := do(editorial, "DELETE", comment(first.ID), asEditor); w.Code != 403 {
		t.Errorf("another deletes ben's comment: %d %s", w.Code, w.Body)
	}
	got = taskOf(t, do(editorial, "DELETE", comment(first.ID), asBen), 200)
	if !got.Log[1].Deleted || got.Log[1].Text != "" || len(got.Log) != 3 {
		t.Errorf("deleted, its entry stays: %+v", got.Log)
	}
	if got = taskOf(t, do(editorial, "DELETE", comment(second.ID), asAdmin), 200); !got.Log[2].Deleted ||
		!got.MayDeleteComments {
		t.Errorf("an administrator deletes any comment: %+v", got)
	}
	for _, missing := range []string{first.ID, "nothing"} {
		if w := do(editorial, "PATCH", comment(missing), `{"text": "x"}`, asBen); w.Code != 404 {
			t.Errorf("changing the comment %s: %d %s", missing, w.Code, w.Body)
		}
	}
	if w := do(editorial, "PATCH", comment(second.ID), `{"text": " "}`, asBen); w.Code != 422 {
		t.Errorf("a comment changed to nothing: %d %s", w.Code, w.Body)
	}
}

func TestACommentOnTheTitleOrAnEntryOfAListStaysWithIt(t *testing.T) {
	env := newEnv(t)
	page := func(team string) string {
		return "type: article\ntitle: Concert in the park\nfields:\n  teaser: Teaser A\n  team:\n" + team
	}
	env.write("sites/demo/news/a.yaml", page("    - {id: anna1, role: Host, name: Anna}\n"+
		"    - {id: benb2, role: Guest, name: Ben}\n"))
	editorial := env.handler("editorial")
	type commentAnswer struct {
		ID     string `json:"id"`
		Anchor *struct {
			Field string `json:"field"`
			Entry string `json:"entry"`
		} `json:"anchor"`
		AnchorInfo *struct {
			Field string `json:"field"`
			Lost  bool   `json:"lost"`
		} `json:"anchor_info"`
	}
	comment := func(w *httptest.ResponseRecorder, status int) commentAnswer {
		t.Helper()
		var out commentAnswer
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.AnchorInfo == nil {
			t.Fatalf("want %d, got %d %s", status, w.Code, w.Body)
		}
		return out
	}
	where := func(id string) string {
		t.Helper()
		got := comment(do(editorial, "GET", "/_camus/api/tasks/"+id, asEditor), 200)
		if got.AnchorInfo.Lost {
			return "lost at " + got.AnchorInfo.Field
		}
		return got.AnchorInfo.Field
	}

	title := comment(do(editorial, "POST", "/_camus/api/tasks", `{"text": "In the park, or in the garden?",
		"subject": "/sites/demo/news/a.yaml", "anchor": {"field": "title", "label": "Title", "quote": "park"}}`,
		asEditor), 201)
	if title.AnchorInfo.Field != "title" || title.AnchorInfo.Lost {
		t.Errorf("a comment on words of the title: %+v", title.AnchorInfo)
	}
	// the entry is taken from the page, whatever the request says
	guest := comment(do(editorial, "POST", "/_camus/api/tasks", `{"text": "A guest, or the second host?",
		"subject": "/sites/demo/news/a.yaml", "anchor": {"field": "fields.team.1.role", "entry": "anna1"}}`,
		asEditor), 201)
	if guest.Anchor.Entry != "benb2" || guest.AnchorInfo.Field != "fields.team.1.role" {
		t.Fatalf("a comment on a field of the second entry: %+v %+v", guest.Anchor, guest.AnchorInfo)
	}
	named := comment(do(editorial, "POST", "/_camus/api/tasks", `{"text": "Ben who?",
		"subject": "/sites/demo/news/a.yaml", "anchor": {"field": "fields.team.1.name", "quote": "Ben"}}`,
		asEditor), 201)

	// a new entry comes first: the comments go along with theirs
	env.write("sites/demo/news/a.yaml", page("    - {id: cara3, role: Hostess, name: Cara}\n"+
		"    - {id: anna1, role: Host, name: Anna}\n    - {id: benb2, role: Guest, name: Ben}\n"))
	if got := where(guest.ID); got != "fields.team.2.role" {
		t.Errorf("the comment follows its entry: %s", got)
	}
	if got := where(named.ID); got != "fields.team.2.name" {
		t.Errorf("the words follow their entry: %s", got)
	}
	if got := where(title.ID); got != "title" {
		t.Errorf("the title keeps its comment: %s", got)
	}
	// the entry deleted: the comment is lost, at the list
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Concert in the garden\nfields:\n  team:\n"+
		"    - {id: anna1, role: Host, name: Anna}\n")
	if got := where(guest.ID); got != "lost at fields.team" {
		t.Errorf("the entry is gone: %s", got)
	}
	if got := where(named.ID); got != "lost at fields.team" {
		t.Errorf("the entry and the words are gone: %s", got)
	}
	if got := where(title.ID); got != "lost at title" {
		t.Errorf("the words of the title changed: %s", got)
	}
	// moved onto the remaining entry, it takes its id
	moved := comment(do(editorial, "PATCH", "/_camus/api/tasks/"+guest.ID, `{"anchor": {"field": "fields.team.0.name",
		"quote": "Anna"}}`, asEditor), 200)
	if moved.Anchor.Entry != "anna1" || moved.AnchorInfo.Field != "fields.team.0.name" || moved.AnchorInfo.Lost {
		t.Errorf("moved to another entry: %+v %+v", moved.Anchor, moved.AnchorInfo)
	}
}
