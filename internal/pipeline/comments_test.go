package pipeline

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/site"
)

// listing stands in for the comments of the live server: it says what it was asked for.
type listing struct{ asked []string }

func (l *listing) CommentList(_ context.Context, contentSite *site.Site, publicPath, lang string, number int) []byte {
	l.asked = append(l.asked, contentSite.Name+" "+publicPath+" "+lang)
	return []byte(`<ol class="comment-list"><li>` + publicPath + ` ` + lang + ` ` + string(rune('0'+number)) +
		`</li></ol>`)
}

// The live server puts the comments that show into the place the block of the comments keeps for them, for the page
// and the language the place names and the page of the list the request asks for, before the ETag is made of the
// page; the output, which a cache keeps, stays as it is, and a page without such a place is sent as it is.
func TestTheCommentsGoIntoThePlaceTheBlockKeeps(t *testing.T) {
	page := `<html><body><section class="comments">` + render.CommentsMarker + `%2Fnews%2Fhello de--></section>` +
		`</body></html>`
	serve := func(comments Comments, body, query string) (*httptest.ResponseRecorder, *render.Output) {
		reqCtx := pageRequest(release{revision: "r1"}, noon)
		reqCtx.R = httptest.NewRequest(http.MethodGet, "/news/hello"+query, nil)
		reqCtx.W = httptest.NewRecorder()
		reqCtx.Public, reqCtx.comments = true, comments
		reqCtx.Out = &render.Output{Status: http.StatusOK, ContentType: "text/html; charset=utf-8", Body: []byte(body)}
		if err := (&Dispatcher{}).write(reqCtx); err != nil {
			t.Fatal(err)
		}
		return reqCtx.W.(*httptest.ResponseRecorder), reqCtx.Out
	}

	lists := &listing{}
	w, out := serve(lists, page, "?comments=2")
	want := `<section class="comments"><ol class="comment-list"><li>/news/hello de 2</li></ol></section>`
	if !strings.Contains(w.Body.String(), want) || strings.Contains(w.Body.String(), "camus:comments") {
		t.Errorf("the page sent:\n%s", w.Body)
	}
	if string(out.Body) != page {
		t.Errorf("the output was changed:\n%s", out.Body)
	}
	if len(lists.asked) != 1 || lists.asked[0] != "demo /news/hello de" {
		t.Errorf("asked for %v", lists.asked)
	}
	first, _ := serve(lists, page, "")
	if first.Header().Get("ETag") == w.Header().Get("ETag") {
		t.Error("another page of the list has the same ETag")
	}

	if plain, _ := serve(lists, "<p>no comments here</p>", ""); plain.Body.String() != "<p>no comments here</p>" ||
		len(lists.asked) != 2 {
		t.Errorf("a page without the place: %s, asked %v", plain.Body, lists.asked)
	}
	if editorial, _ := serve(nil, page, ""); editorial.Body.String() != page {
		t.Errorf("a server without comments changed the page:\n%s", editorial.Body)
	}
}
