package wordpress

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// The REST API as the source of an import: a made-up site of WordPress answers as WordPress does, once to anybody and
// once to an editor signed in with an application password.

// fakeWordPress answers the routes of the REST API that ReadREST asks. Signed in (user "anna", password "secret")
// it gives the content as written, the menus and the reusable blocks.
type fakeWordPress struct {
	t     *testing.T
	posts int // published posts, beyond the first two: they fill pages of results
	asked []string
}

func (f *fakeWordPress) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.asked = append(f.asked, r.URL.Path+"?"+r.URL.RawQuery)
	user, password, signedIn := r.BasicAuth()
	if signedIn && (user != "anna" || password != "secret") {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"invalid_username","message":"Unknown user name."}`))
		return
	}
	edit := r.URL.Query().Get("context") == "edit"
	if edit && !signedIn {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	site := "https://" + r.Host
	answer := func(value any, total int) {
		w.Header().Set("Content-Type", "application/json")
		if total > 0 {
			w.Header().Set("X-WP-Total", strconv.Itoa(total))
			w.Header().Set("X-WP-TotalPages", strconv.Itoa((total+99)/100))
		}
		_ = json.NewEncoder(w).Encode(value)
	}
	text := func(rendered, raw string) map[string]any {
		if edit {
			return map[string]any{"rendered": rendered, "raw": raw}
		}
		return map[string]any{"rendered": rendered}
	}
	route := strings.TrimPrefix(r.URL.Path, "/wp-json")
	if route == r.URL.Path { // the pages of the site
		w.Header().Set("Link", `<`+site+`/wp-json/>; rel="https://api.w.org/"`)
		_, _ = w.Write([]byte(`<!doctype html><html lang="de-DE"><title>Garden</title></html>`))
		return
	}
	switch route {
	case "/":
		answer(map[string]any{"name": "Garden &amp; Club", "description": "Growing things", "home": site,
			"namespaces": []string{"oembed/1.0", "wp/v2"}}, 0)
	case "/wp/v2/users/me":
		if !signedIn {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		answer(map[string]any{"id": 1, "name": "Anna Berg", "slug": "anna"}, 0)
	case "/wp/v2/users":
		answer([]any{map[string]any{"id": 1, "name": "Anna Berg", "slug": "anna"}}, 1)
	case "/wp/v2/categories":
		answer([]any{map[string]any{"id": 3, "name": "News", "slug": "news"}}, 1)
	case "/wp/v2/tags":
		answer([]any{map[string]any{"id": 5, "name": "Tomatoes", "slug": "tomatoes"}}, 1)
	case "/wp/v2/posts":
		all := []any{
			map[string]any{"id": 1, "date": "2024-05-12T14:30:00", "slug": "hello-world", "status": "publish",
				"type": "post", "link": site + "/2024/05/hello-world/", "author": 1, "featured_media": 10,
				"title":      text("Hello &amp; welcome", "Hello & welcome"),
				"categories": []int{3}, "tags": []int{5},
				"content": text(`<p>We grow <strong>tomatoes</strong>.</p>
<div class="wp-block-buttons"><div class="wp-block-button"><a class="wp-block-button__link" href="`+site+
					`/about/">About us</a></div></div>`,
					`<!-- wp:paragraph --><p>We grow <strong>tomatoes</strong>.</p><!-- /wp:paragraph -->
<!-- wp:block {"ref":30} /-->`),
				"excerpt": text("<p>We grow tomatoes. About us [&hellip;]</p>", "")},
			map[string]any{"id": 2, "date": "2024-05-20T09:00:00", "slug": "%c3%bcber-den-zaun", "status": "publish",
				"type": "post", "link": site + "/2024/05/%c3%bcber-den-zaun/", "author": 7,
				"title":   text("Über den Zaun", "Über den Zaun"),
				"content": text("<p>The neighbors.</p>", "The neighbors."),
				"excerpt": text("<p>A look over the fence.</p>", "A look over the fence.")},
		}
		if edit && r.URL.Query().Get("status") != "" {
			all = append(all, map[string]any{"id": 3, "date": "2024-06-01T09:00:00", "slug": "an-idea",
				"status": "draft", "type": "post", "title": text("An idea", "An idea"),
				"content": text("<p>Later.</p>", "Later.")})
		}
		for i := range f.posts {
			all = append(all, map[string]any{"id": 100 + i, "date": "2023-01-01T09:00:00",
				"slug": fmt.Sprintf("old-%d", i), "status": "publish", "type": "post",
				"link": fmt.Sprintf("%s/old-%d/", site, i), "title": text(fmt.Sprintf("Old %d", i), ""),
				"content": text("<p>Old.</p>", "")})
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 || (page-1)*100 >= len(all) && page > 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		answer(all[(page-1)*100:min(page*100, len(all))], len(all))
	case "/wp/v2/pages":
		answer([]any{map[string]any{"id": 20, "slug": "about", "status": "publish", "type": "page",
			"link": site + "/about/", "title": text("About us", "About us"), "menu_order": 1,
			"content": text("<p>We are a club.</p>", "<!-- wp:paragraph --><p>We are a club.</p><!-- /wp:paragraph -->"),
			"excerpt": text("<p>We are a club.</p>", "")}}, 1)
	case "/wp/v2/media":
		answer([]any{map[string]any{"id": 10, "slug": "tomatoes", "status": "inherit", "type": "attachment",
			"title": text("Ripe tomatoes", "Ripe tomatoes"), "alt_text": "Red tomatoes on the vine", "post": 1,
			"caption":    text("<p>Our first harvest</p>\n", "Our first harvest"),
			"source_url": site + "/wp-content/uploads/2024/05/tomatoes.jpg"}}, 1)
	case "/wp/v2/blocks":
		answer([]any{map[string]any{"id": 30, "slug": "join-us", "status": "publish", "type": "wp_block",
			"title":   text("Join us", "Join us"),
			"content": text("<p>Join us!</p>", "<!-- wp:paragraph --><p>Join us on <em>Saturdays</em>!</p><!-- /wp:paragraph -->")}}, 1)
	case "/wp/v2/menus":
		answer([]any{map[string]any{"id": 8, "name": "Main", "slug": "main"}}, 1)
	case "/wp/v2/menu-items":
		answer([]any{map[string]any{"id": 40, "title": text("About", ""), "status": "publish", "menu_order": 1,
			"type": "post_type", "object": "page", "object_id": 20, "menus": 8}}, 1)
	case "/wp/v2/comments":
		answer([]any{map[string]any{"id": 1}}, 3)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":"rest_no_route","message":"No route was found."}`))
	}
}

// restSite starts a made-up site of WordPress over HTTPS and returns its address and the client that trusts it.
func restSite(t *testing.T, fake *fakeWordPress) (string, *http.Client) {
	t.Helper()
	fake.t = t
	server := httptest.NewTLSServer(fake)
	t.Cleanup(server.Close)
	return server.URL, server.Client()
}

func TestASiteIsReadThroughItsRESTAPI(t *testing.T) {
	fake := &fakeWordPress{posts: 120}
	address, client := restSite(t, fake)
	var progress []string
	export, err := ReadREST(context.Background(), address, RESTOptions{Client: client, Progress: func(kind string, count int) {
		progress = append(progress, fmt.Sprintf("%s %d", kind, count))
	}})
	if err != nil {
		t.Fatal(err)
	}
	if export.Title != "Garden & Club" || export.Language != "de-DE" || export.Link != address || export.Comments != 3 {
		t.Errorf("the site: %q %q %q %d", export.Title, export.Language, export.Link, export.Comments)
	}
	if got := strings.Join(progress, ", "); got != "posts 100, posts 122, pages 1, media 1" {
		t.Errorf("the progress: %s", got)
	}
	imported := Convert(export, Options{Now: now})
	post := pageAt(t, imported, "posts/hello-world.yaml").Model
	if value(post, "title") != "Hello & welcome" || value(post, "meta", "author") != "Anna Berg" ||
		value(post, "fields", "image") != "ref:/media/2024/05/tomatoes.jpg" ||
		!holdsExactly(value(post, "meta", "tags"), "News", "Tomatoes") {
		t.Errorf("the post: %v", post)
	}
	if teaser := value(post, "fields", "teaser"); teaser != nil {
		t.Errorf("an excerpt WordPress made of the text is no teaser: %v", teaser)
	}
	if elements := fmt.Sprint(value(post, "fields", "elements")); !strings.Contains(elements, "button") ||
		!strings.Contains(elements, "ref:/about") {
		t.Errorf("the rendered blocks are taken as well: %s", elements)
	}
	fence := pageAt(t, imported, "posts/ueber-den-zaun.yaml").Model
	if value(fence, "fields", "teaser") != "A look over the fence." || value(fence, "meta", "author") != nil {
		t.Errorf("an excerpt of its own: %v", fence)
	}
	if file := imported.Files[0]; len(imported.Files) != 1 || file.Alt != "Red tomatoes on the vine" ||
		file.Caption != "Our first harvest" || file.Upload != "2024/05/tomatoes.jpg" {
		t.Errorf("the medium: %+v", imported.Files)
	}
	if imported.Navigation != nil {
		t.Errorf("the menus are for editors only: %v", imported.Navigation)
	}
	if imported.Skipped["comments of the REST API"] != 3 {
		t.Errorf("what was not taken: %v", imported.Skipped)
	}
	for _, asked := range fake.asked {
		if strings.Contains(asked, "context=edit") || strings.Contains(asked, "/blocks") {
			t.Errorf("not signed in, nothing of the editors is asked: %s", asked)
		}
	}
}

func TestSignedInTheContentIsReadAsWritten(t *testing.T) {
	address, client := restSite(t, &fakeWordPress{})
	export, err := ReadREST(context.Background(), address, RESTOptions{
		Client: client, SignIn: &SignIn{User: "anna", Password: "secret"}, Drafts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	imported := Convert(export, Options{Now: now, Drafts: true})
	post := pageAt(t, imported, "posts/hello-world.yaml").Model
	if body := fmt.Sprint(value(post, "fields", "body")); !strings.Contains(body, "Join us on _Saturdays_!") {
		t.Errorf("the reusable block, as written: %s", body)
	}
	if value(post, "fields", "teaser") != nil {
		t.Errorf("no excerpt written, no teaser: %v", post)
	}
	if draft := pageAt(t, imported, "posts/an-idea.yaml").Model; value(draft, "meta", "offline_at") == nil {
		t.Errorf("the draft comes offline: %v", draft)
	}
	if navigation := fmt.Sprint(imported.Navigation); !strings.Contains(navigation, "ref:/about") ||
		!strings.Contains(navigation, "About") {
		t.Errorf("the menu: %s", navigation)
	}

	_, err = ReadREST(context.Background(), address, RESTOptions{Client: client, SignIn: &SignIn{User: "anna", Password: "wrong"}})
	if err == nil || !strings.Contains(err.Error(), "does not take the sign-in of anna") {
		t.Errorf("a wrong password: %v", err)
	}
}

func TestAPasswordGoesOverHTTPSAlone(t *testing.T) {
	server := httptest.NewServer(&fakeWordPress{t: t})
	t.Cleanup(server.Close)
	_, err := ReadREST(context.Background(), server.URL, RESTOptions{
		Client: server.Client(), SignIn: &SignIn{User: "anna", Password: "secret"},
	})
	if err == nil || !strings.Contains(err.Error(), "https only") {
		t.Errorf("a password over http: %v", err)
	}
}

func TestWhereNoWordPressAnswers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/wp-json") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("<html><body>A shop</body></html>"))
	}))
	t.Cleanup(server.Close)
	if _, err := ReadREST(context.Background(), server.URL, RESTOptions{Client: server.Client()}); !errors.Is(err, ErrNoREST) {
		t.Errorf("no WordPress: %v", err)
	}
	if _, err := ReadREST(context.Background(), "ftp://example.org", RESTOptions{Client: server.Client()}); err == nil {
		t.Error("an address that is no site")
	}
}

// holdsExactly says whether a list holds exactly these texts.
func holdsExactly(list any, want ...string) bool {
	items, _ := list.([]any)
	if len(items) != len(want) {
		return false
	}
	for i, item := range items {
		if item != want[i] {
			return false
		}
	}
	return true
}
