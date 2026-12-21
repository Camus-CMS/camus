package visitor

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/camus-cms/camus/internal/site"
)

// counting is the body of a request that counts how much of it was read.
type counting struct {
	body io.Reader
	read atomic.Int64
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.body.Read(p)
	c.read.Add(int64(n))
	return n, err
}

// largeForm is a form of parts with a field next and a file of size bytes.
func largeForm(t *testing.T, size int) (body []byte, contentType string) {
	t.Helper()
	var buf bytes.Buffer
	parts := multipart.NewWriter(&buf)
	_ = parts.WriteField("next", "/news")
	file, err := parts.CreateFormFile("upload", "large.bin")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.Write(bytes.Repeat([]byte("x"), size))
	_ = parts.Close()
	return buf.Bytes(), parts.FormDataContentType()
}

// The functions and the pages of the visitors read no more of a request than a form of theirs can be: a POST at most
// its 16 KB, a GET nothing (its form is in its address), whatever it sends and before anything else looks at it. A form
// page takes files, and reads more (see formRequest).
func TestTheVisitorsReadABoundedBody(t *testing.T) {
	fx := newFixture(t)
	body, contentType := largeForm(t, 4<<20)
	fields := contactForm()
	pages := fx.service.Pages(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// the page renders, and shows a form page (see FormPage)
		view := fx.service.FormPage(r, fx.sites["demo.example"], PageRequest{
			Path: "/contact", Link: "/contact", Action: "/contact", Lang: "en", Title: "Contact", Fields: fields,
		})
		w.WriteHeader(view.Status)
	}), nil)
	for _, sending := range []struct {
		method, address string
		handler         http.Handler
	}{
		{"POST", "/-/account/", fx.mux},
		{"GET", "/-/account/", fx.mux},
		{"GET", "/-/account/info", fx.mux},
		{"POST", "/-/subscribe", fx.mux},
		{"GET", "/-/subscribe?list=/news", fx.mux},
		{"GET", "/contact", pages},
		{"GET", "/contact.json", pages},
	} {
		sent := &counting{body: bytes.NewReader(body)}
		r := httptest.NewRequest(sending.method, "https://demo.example"+sending.address, sent)
		r.Header.Set("Content-Type", contentType)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		sending.handler.ServeHTTP(httptest.NewRecorder(), r)
		if read := sent.read.Load(); read > 17<<10 || sending.method == "GET" && read > 0 {
			t.Errorf("%s %s read %d bytes", sending.method, sending.address, read)
		}
	}
}

// What a site offers its visitors is read from all of its pages (see Config.Offer): a server that lets only its own
// people at the pages (guard, the editorial server) reads it for nobody else. A request that is for no form goes on
// as it is.
func TestTheGuardOfThePagesComesBeforeWhatTheSiteOffers(t *testing.T) {
	fx := newFixture(t)
	var offered atomic.Int32
	offer := fx.cfg.Offer
	fx.cfg.Offer = func(r *http.Request, st *site.Site) Offer {
		offered.Add(1)
		return offer(r, st)
	}
	fx.serve(fx.cfg)
	refuse := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "sign in first", http.StatusUnauthorized)
		})
	}
	var reached atomic.Int32
	pages := fx.service.Pages(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }), refuse)
	for _, r := range []*http.Request{
		httptest.NewRequest("POST", "https://demo.example/news", strings.NewReader("email=ada@example.org")),
		httptest.NewRequest("GET", "https://demo.example/news.json", nil),
	} {
		w := httptest.NewRecorder()
		pages.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized || offered.Load() != 0 || reached.Load() != 0 {
			t.Errorf("%s %s: %d, read the offer %d times, went on %d times", r.Method, r.URL, w.Code,
				offered.Load(), reached.Load())
		}
	}
	pages.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "https://demo.example/news", nil))
	if offered.Load() != 0 || reached.Load() != 1 {
		t.Errorf("a page: read the offer %d times, went on %d times", offered.Load(), reached.Load())
	}
}
