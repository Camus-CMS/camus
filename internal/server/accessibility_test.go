package server_test

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// accessibilityAnswer is what the check of a page answers.
type accessibilityAnswer struct {
	Path     string `json:"path"`
	Checked  bool   `json:"checked"`
	Lang     string `json:"lang"`
	Errors   int    `json:"errors"`
	Warnings int    `json:"warnings"`
	Findings []struct {
		Rule    string `json:"rule"`
		Level   string `json:"level"`
		Text    string `json:"text"`
		Field   string `json:"field"`
		Element string `json:"element"`
		Theme   bool   `json:"theme"`
	} `json:"findings"`
}

// contentFindings are the findings in the content of the page as "rule field text".
func (answer accessibilityAnswer) contentFindings() []string {
	out := []string{}
	for _, finding := range answer.Findings {
		if !finding.Theme {
			out = append(out, finding.Rule+" "+finding.Field+" "+finding.Text)
		}
	}
	return out
}

// A page with a heading that skips a level, a link that says "here", a table without a header and an image without a
// description: the editor's check names each in its field, also in the draft the editor works on; the hints name the
// page, and the dry run of a publish names it with what it would publish.
func TestTheCheckOfAccessibilityNamesWhatThePageLacks(t *testing.T) {
	env := newEnv(t)
	png, _ := base64.StdEncoding.DecodeString(
		"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==")
	env.write("sites/demo/media/stage.png", string(png))
	env.write("sites/demo/join.yaml", "type: page\ntitle: Join\n")
	env.write("sites/demo/club.yaml", `type: page
title: Our club
fields:
  body: |
    ### Members

    Sign up [here](ref:/join).

    | Day | Band |
    | Friday | The Lindens |
  elements:
    - {type: image, image: ref:/media/stage.png}
`)
	editorial := env.handler("editorial")
	check := func() accessibilityAnswer {
		t.Helper()
		var answer accessibilityAnswer
		w := do(editorial, "GET", "/_camus/api/accessibility/sites/demo/club.yaml", asEditor)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &answer) != nil {
			t.Fatalf("check: %d %s", w.Code, w.Body)
		}
		return answer
	}
	answer := check()
	want := []string{
		"image-description fields.elements.0.image /media/stage.png",
		"heading-order fields.body Members",
		"link-text fields.body here",
		"table-headers fields.body ",
	}
	if got := answer.contentFindings(); !answer.Checked || answer.Lang != "en" || !reflect.DeepEqual(got, want) {
		t.Fatalf("the findings:\n got %v\nwant %v\n%+v", got, want, answer)
	}
	if answer.Errors != 2 || answer.Warnings != 2 || answer.Findings[0].Element != "fields.elements.0" {
		t.Errorf("the counts and the element: %+v", answer)
	}
	if do(editorial, "GET", "/_camus/api/accessibility/sites/demo/club.yaml").Code != 401 {
		t.Error("the check answers whoever asks")
	}

	// the hints name the page with what the check finds in its content, but the image, which has a hint of its own
	hints, _ := hintsOf(t, editorial, "?site=demo")
	var found []string
	for _, h := range hints {
		found = append(found, h.Key+" "+h.Subject)
	}
	if !strings.Contains(strings.Join(found, "\n"), "accessibility /sites/demo/club.yaml") ||
		!strings.Contains(strings.Join(found, "\n"), "undescribed /sites/demo/media/stage.png") {
		t.Errorf("the hints: %v", found)
	}
	var withCounts struct {
		Hints []struct {
			Kind          string
			Subject       string
			Accessibility struct {
				Errors, Warnings int
				Rules            []string
			}
		}
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/hints?site=demo", asEditor), &withCounts)
	for _, h := range withCounts.Hints {
		if h.Kind == "accessibility" && (h.Accessibility.Errors != 1 || h.Accessibility.Warnings != 2 ||
			!reflect.DeepEqual(h.Accessibility.Rules, []string{"heading-order", "link-text", "table-headers"})) {
			t.Errorf("the hint of the page: %+v", h)
		}
	}

	// the dry run of a publish names the page among those it publishes
	w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, asAdmin)
	var dry struct {
		Accessibility []accessibilityAnswer `json:"accessibility"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &dry) != nil || len(dry.Accessibility) != 1 ||
		dry.Accessibility[0].Path != "/sites/demo/club.yaml" || dry.Accessibility[0].Errors != 2 {
		t.Errorf("the dry run: %d %s", w.Code, w.Body)
	}

	// the editor fixes the text in a draft: the check reads the draft, the hints the saved page
	version := editInfoOf(t, do(editorial, "GET", "/club", asEditor).Body.String()).Version
	patch, _ := json.Marshal(map[string]any{"version": version, "draft": true, "set": []map[string]any{{
		"path": "fields.body", "value": "## Members\n\nSign up [for the summer course](ref:/join).\n\n" +
			"| Day | Band |\n|---|---|\n| Friday | The Lindens |\n",
	}}})
	if w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/club.yaml", string(patch), asEditor); w.Code != 200 {
		t.Fatalf("draft: %d %s", w.Code, w.Body)
	}
	want = []string{"image-description fields.elements.0.image /media/stage.png"}
	if got := check().contentFindings(); !reflect.DeepEqual(got, want) {
		t.Errorf("the draft: %v, want %v", got, want)
	}

	// a page that has no HTML of its own is not checked
	env.write("sites/demo/old.yaml", "type: redirect\ntitle: Old\nfields:\n  target: ref:/club\n")
	var redirect accessibilityAnswer
	decodeJSON(t, do(editorial, "GET", "/_camus/api/accessibility/sites/demo/old.yaml", asEditor), &redirect)
	if redirect.Checked || len(redirect.Findings) != 0 {
		t.Errorf("a redirect is checked: %+v", redirect)
	}
}

// The report of a site names every page in which the check finds something, with its address and title, the errors
// in the content first; as CSV it has a line a finding. A site somebody may not see has no report for them.
func TestTheReportOfAccessibilityListsThePagesOfASite(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/club.yaml", "type: page\ntitle: Our club\nfields:\n  body: |\n    ### Members\n\n"+
		"    | Day | Band |\n    | Friday | The Lindens |\n")
	env.write("sites/demo/join.yaml", "type: page\ntitle: Join\nfields:\n  body: Welcome.\n")
	editorial := env.handler("editorial")
	var report struct {
		Site     string `json:"site"`
		Pages    int    `json:"pages"`
		Errors   int    `json:"errors"`
		Warnings int    `json:"warnings"`
		Found    []struct {
			accessibilityAnswer
			URL   string `json:"url"`
			Title string `json:"title"`
		} `json:"found"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/accessibility", asEditor), &report)
	var club *accessibilityAnswer
	for i, page := range report.Found {
		if page.Path == "/sites/demo/club.yaml" {
			club = &report.Found[i].accessibilityAnswer
			if page.URL != "/club" || page.Title != "Our club" {
				t.Errorf("the address and title: %q %q", page.URL, page.Title)
			}
		}
		if page.Path == "/sites/demo/join.yaml" && page.Errors+page.Warnings > 0 {
			t.Errorf("a page without findings in its content: %+v", page)
		}
	}
	want := []string{"table-headers fields.body ", "heading-order fields.body Members"}
	if club == nil || !reflect.DeepEqual(club.contentFindings(), want) || report.Site != "demo" || report.Pages < 2 ||
		report.Errors < 1 || report.Warnings < 1 {
		t.Fatalf("the report: %+v", report)
	}

	w := do(editorial, "GET", "/_camus/api/sites/demo/accessibility?format=csv", asEditor)
	body := strings.TrimPrefix(w.Body.String(), "\xef\xbb\xbf")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") ||
		!strings.HasPrefix(body, "page,address,title,level,rule,wcag,where,field,text\n") ||
		!strings.Contains(body, "/sites/demo/club.yaml,/club,Our club,error,table-headers,1.3.1,content,fields.body,\n") ||
		!strings.Contains(w.Header().Get("Content-Disposition"), "accessibility-demo-") {
		t.Errorf("the CSV: %d %v\n%s", w.Code, w.Header(), body)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/nowhere/accessibility", asEditor); w.Code != 404 {
		t.Errorf("a site that is not there: %d", w.Code)
	}
}
