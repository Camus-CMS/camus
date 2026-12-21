package server_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// noticeOf is what the editorial server tells somebody until they dismiss it (see admin/overwritten.go).
type noticeOf struct {
	ID, Kind, By, Path, Workspace, Title, State, Site string
	ByName                                            string `json:"by_name"`
	Merged                                            bool
	Fields                                            []struct{ Path, Field string }
}

func noticesFor(t *testing.T, h http.Handler, as func(*http.Request)) []noticeOf {
	t.Helper()
	var out []noticeOf
	w := do(h, "GET", "/_camus/api/notices", as)
	if w.Code != http.StatusOK {
		t.Fatalf("notices: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, w, &out)
	return out
}

func fieldsOf(notice noticeOf) string {
	var names []string
	for _, field := range notice.Fields {
		names = append(names, field.Path+"="+field.Field)
	}
	return strings.Join(names, ",")
}

const articleA = "/_camus/api/models/sites/demo/news/a.yaml"

// patchDraft changes fields of the page into the draft of who, from the version given.
func patchDraft(t *testing.T, editorial http.Handler, as func(*http.Request), version string, set map[string]any,
	extra map[string]any,
) string {
	t.Helper()
	body := map[string]any{"version": version, "draft": true}
	var entries []map[string]any
	for path, value := range set {
		entries = append(entries, map[string]any{"path": path, "value": value})
	}
	body["set"] = entries
	for key, value := range extra {
		body[key] = value
	}
	data, _ := json.Marshal(body)
	w := do(editorial, "PATCH", articleA, string(data), as)
	if w.Code != http.StatusOK {
		t.Fatalf("draft of %v: %d %s", set, w.Code, w.Body)
	}
	var res struct{ Version string }
	decodeJSON(t, w, &res)
	return res.Version
}

func savedVersion(t *testing.T, h http.Handler) string {
	t.Helper()
	var doc struct{ Version string }
	decodeJSON(t, do(h, "GET", articleA, asEditor), &doc)
	return doc.Version
}

// Whoever saves a draft anyway over a page somebody saved since it began: that person learns what of their changes is
// lost, in the editor of the page and in the list of what they are told, until they dismiss it.
func TestWhoseChangesASaveOverwritesIsTold(t *testing.T) {
	env := newEnv(t)
	env.keepSaves()
	editorial := env.handler("editorial")
	opened := savedVersion(t, editorial)

	// Anna changes the title and the teaser into her draft; Ben changes the title, and saves
	patchDraft(t, editorial, asEditor, opened, map[string]any{"title": "Title by Anna", "fields.teaser": "Teaser by Anna"}, nil)
	patchDraft(t, editorial, asBen, opened, map[string]any{"title": "Title by Ben"}, nil)
	if code, res := draftCallAs(t, editorial, asBen, "save", map[string]any{"path": "/sites/demo/news/a.yaml"}); code != 200 {
		t.Fatalf("Ben saves: %d %v", code, res)
	}
	if got := noticesFor(t, editorial, asEditor); len(got) != 0 {
		t.Fatalf("nothing of Anna is lost: %+v", got)
	}

	// Anna saves her draft anyway: Ben's title is lost, and he is told so
	if code, res := draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/news/a.yaml"}); code != http.StatusConflict {
		t.Fatalf("Anna is asked first: %d %v", code, res)
	}
	if code, res := draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/news/a.yaml", "force": true}); code != 200 {
		t.Fatalf("Anna saves anyway: %d %v", code, res)
	}
	told := noticesFor(t, editorial, asBen)
	if len(told) != 1 {
		t.Fatalf("Ben is told: %+v", told)
	}
	notice := told[0]
	if notice.Kind != "overwritten" || notice.By != editor || notice.ByName == "" || notice.Path != "/sites/demo/news/a.yaml" ||
		notice.Title != "Title by Ben" || notice.Site != "demo" || notice.Merged || fieldsOf(notice) != "/title=title" {
		t.Errorf("the notice: %+v", notice)
	}
	if notice.State == "" {
		t.Errorf("the history keeps Ben's version: %+v", notice)
	}
	if got := noticesFor(t, editorial, asEditor); len(got) != 0 {
		t.Errorf("Anna saved over nobody of hers: %+v", got)
	}

	// Ben's editor of the page hears it with its heartbeat
	var ben struct{ Notices []noticeOf }
	w := do(editorial, "GET", presencePage+"?"+url.Values{"window": {"b1"}, "version": {savedVersion(t, editorial)}}.Encode(), asBen)
	decodeJSON(t, w, &ben)
	if len(ben.Notices) != 1 || ben.Notices[0].ID != notice.ID {
		t.Errorf("the heartbeat of Ben's editor: %s", w.Body)
	}
	// seen: gone
	if w := do(editorial, "POST", "/_camus/api/notices/dismiss", `{"ids": ["`+notice.ID+`"]}`, asBen); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"dismissed":1`) {
		t.Fatalf("dismiss: %d %s", w.Code, w.Body)
	}
	if got := noticesFor(t, editorial, asBen); len(got) != 0 {
		t.Errorf("dismissed: %+v", got)
	}
	if w := do(editorial, "POST", "/_camus/api/notices/dismiss", `{}`, asBen); w.Code != http.StatusBadRequest {
		t.Errorf("nothing named: %d %s", w.Code, w.Body)
	}
}

// A merge tells whoever saved what it keeps the other version of; one that takes their version tells nobody.
func TestAMergeThatKeepsOurVersionOfTheirFieldTellsThem(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	opened := savedVersion(t, editorial)
	merge := func(choice string) {
		t.Helper()
		patchDraft(t, editorial, asBen, savedVersion(t, editorial), map[string]any{"title": "Title by Ben " + choice}, nil)
		if code, res := draftCallAs(t, editorial, asBen, "save", map[string]any{"path": "/sites/demo/news/a.yaml"}); code != 200 {
			t.Fatalf("Ben saves: %d %v", code, res)
		}
		var proposal struct{ State string }
		decodeJSON(t, do(editorial, "GET", "/_camus/api/drafts/merge?path=/sites/demo/news/a.yaml", asEditor), &proposal)
		code, res := draftCall(t, editorial, "merge", map[string]any{
			"path": "/sites/demo/news/a.yaml", "state": proposal.State, "choices": map[string]string{"/title": choice},
		})
		if code != 200 {
			t.Fatalf("Anna merges (%s): %d %v", choice, code, res)
		}
	}
	patchDraft(t, editorial, asEditor, opened, map[string]any{"title": "Title by Anna", "fields.teaser": "Teaser by Anna"}, nil)
	merge("theirs")
	if got := noticesFor(t, editorial, asBen); len(got) != 0 {
		t.Fatalf("Ben's title was taken: %+v", got)
	}
	patchDraft(t, editorial, asEditor, savedVersion(t, editorial), map[string]any{"title": "Title by Anna"}, nil)
	merge("ours")
	told := noticesFor(t, editorial, asBen)
	if len(told) != 1 || !told[0].Merged || fieldsOf(told[0]) != "/title=title" ||
		told[0].Title != "Title by Ben ours" {
		t.Errorf("Anna kept her title: %+v", told)
	}
}

// A draft that begins over a version of the page its editor had not seen ("Keep my version") says what it began from;
// saving it tells whoever saved that version.
func TestADraftKeptOverANewerVersionTellsWhoSavedIt(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	opened := savedVersion(t, editorial)
	var page struct{ YAML string }
	decodeJSON(t, do(editorial, "GET", articleA, asEditor), &page)
	save, _ := json.Marshal(map[string]any{
		"yaml":    strings.Replace(page.YAML, "Teaser A", "Bens Teaser", 1),
		"version": opened,
	})
	if w := do(editorial, "PUT", articleA, string(save), asBen); w.Code != 200 {
		t.Fatalf("Ben saves: %d %s", w.Code, w.Body)
	}

	// the form: the whole page, and what it began from
	mine := strings.NewReplacer("Article A", "Title by Anna").Replace(page.YAML)
	body, _ := json.Marshal(map[string]any{"yaml": mine, "draft": true, "origin": page.YAML})
	if w := do(editorial, "PUT", articleA, string(body), asEditor); w.Code != 200 {
		t.Fatalf("Anna keeps her version: %d %s", w.Code, w.Body)
	}
	if code, res := draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/news/a.yaml"}); code != 200 {
		t.Fatalf("her draft stands on the page as saved: %d %v", code, res)
	}
	told := noticesFor(t, editorial, asBen)
	if len(told) != 1 || fieldsOf(told[0]) != "/fields/teaser=teaser" {
		t.Fatalf("Ben's teaser is lost: %+v", told)
	}

	// in the page: the fields typed, and what they were
	saved := savedVersion(t, editorial)
	patchDraft(t, editorial, asBen, saved, map[string]any{"title": "New title by Ben"}, nil)
	if code, res := draftCallAs(t, editorial, asBen, "save", map[string]any{"path": "/sites/demo/news/a.yaml"}); code != 200 {
		t.Fatalf("Ben saves again: %d %v", code, res)
	}
	patchDraft(t, editorial, asEditor, "", map[string]any{"title": "Second title by Anna"},
		map[string]any{"was": []map[string]any{{"path": "title", "value": "Title by Anna"}}})
	if code, res := draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/news/a.yaml"}); code != 200 {
		t.Fatalf("Anna saves: %d %v", code, res)
	}
	if told = noticesFor(t, editorial, asBen); len(told) != 2 || fieldsOf(told[0]) != "/title=title" {
		t.Errorf("Ben's new title is lost, the newest first: %+v", told)
	}

	// an origin that is no page is refused
	body, _ = json.Marshal(map[string]any{"yaml": mine, "draft": true, "origin": "title: [unclosed"})
	if w := do(editorial, "PUT", articleA, string(body), asEditor); w.Code != http.StatusBadRequest {
		t.Errorf("no page: %d %s", w.Code, w.Body)
	}
}

// Whoever leaves the e-mails of it on hears of it by e-mail too, in their language, with the way to the page.
func TestWhoseChangesWereSavedOverHearsOfItByEMail(t *testing.T) {
	editorial, logs, as := notifyEnv(t)
	var page struct{ YAML, Version string }
	decodeJSON(t, do(editorial, "GET", articleA, withSession(as["nina"])), &page)
	save, _ := json.Marshal(map[string]any{
		"yaml":    strings.Replace(page.YAML, "title: Article A", "title: Title by Nina", 1),
		"version": page.Version,
	})
	if w := do(editorial, "PUT", articleA, string(save), withSession(as["nina"])); w.Code != 200 {
		t.Fatalf("nina saves: %d %s", w.Code, w.Body)
	}
	body, _ := json.Marshal(map[string]any{
		"yaml":  strings.Replace(page.YAML, "title: Article A", "title: Title by Karin", 1),
		"draft": true, "origin": page.YAML,
	})
	if w := do(editorial, "PUT", articleA, string(body), withSession(as["karin"])); w.Code != 200 {
		t.Fatalf("karin keeps her version: %d %s", w.Code, w.Body)
	}
	data, _ := json.Marshal(map[string]any{"path": "/sites/demo/news/a.yaml"})
	if w := do(editorial, "POST", "/_camus/api/drafts/save", string(data), withSession(as["karin"])); w.Code != 200 {
		t.Fatalf("karin saves: %d %s", w.Code, w.Body)
	}
	eventually(t, "nina hears of it", func() bool { return len(mailsTo(mailsOf(logs), "nina@example.org")) >= 1 })
	got := mailsTo(mailsOf(logs), "nina@example.org")
	if len(got) != 1 || got[0].subject != "Your changes were saved over: Title by Nina" ||
		!strings.Contains(got[0].text, "karin saved the page “Title by Nina” (/sites/demo/news/a.yaml) on ") ||
		!strings.Contains(got[0].text, "Of your changes, these are lost: title") ||
		!strings.Contains(got[0].text, "https://editorial.example.org/_camus/ui/#/edit/sites/demo/news/a.yaml") {
		t.Fatalf("the e-mail: %+v", got)
	}
	if others := mailsTo(mailsOf(logs), "karin@example.org"); len(others) != 0 {
		t.Errorf("karin did it: %+v", others)
	}

	// switched off: no e-mail, but the notice
	if w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"mail_off": {"overwritten": true}}`,
		withSession(as["nina"])); w.Code != 200 {
		t.Fatalf("switch off: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, do(editorial, "GET", articleA, withSession(as["nina"])), &page)
	save, _ = json.Marshal(map[string]any{
		"yaml":    strings.Replace(page.YAML, "Title by Karin", "Second title by Nina", 1),
		"version": page.Version,
	})
	if w := do(editorial, "PUT", articleA, string(save), withSession(as["nina"])); w.Code != 200 {
		t.Fatalf("nina saves again: %d %s", w.Code, w.Body)
	}
	body, _ = json.Marshal(map[string]any{
		"yaml":  strings.Replace(page.YAML, "Title by Karin", "Second title by Karin", 1),
		"draft": true, "origin": page.YAML,
	})
	do(editorial, "PUT", articleA, string(body), withSession(as["karin"]))
	if w := do(editorial, "POST", "/_camus/api/drafts/save", string(data), withSession(as["karin"])); w.Code != 200 {
		t.Fatalf("karin saves again: %d %s", w.Code, w.Body)
	}
	if told := noticesFor(t, editorial, withSession(as["nina"])); len(told) != 2 {
		t.Fatalf("nina is told: %+v", told)
	}
	if got := mailsTo(mailsOf(logs), "nina@example.org"); len(got) != 1 {
		t.Errorf("but gets no e-mail: %+v", got)
	}
}
