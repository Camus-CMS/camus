package pipeline

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// phase is a test phase made of a function.
type phase struct {
	name string
	wrap func(next Handler) Handler
}

func (p phase) Name() string              { return p.name }
func (p phase) Wrap(next Handler) Handler { return p.wrap(next) }

func chainOf(phases ...Phase) Handler {
	e := &Engine{Phases: phases}
	e.build()
	return e.chain
}

func TestPhasesWrapTheOnesAfterThem(t *testing.T) {
	var trace []string
	around := func(name string) Phase {
		return phase{name, func(next Handler) Handler {
			return func(reqCtx *Context) error {
				trace = append(trace, name+">")
				err := next(reqCtx)
				trace = append(trace, "<"+name)
				return err
			}
		}}
	}
	answers := phase{"answers", func(Handler) Handler {
		return func(*Context) error { trace = append(trace, "answers"); return nil }
	}}
	never := phase{"never", func(Handler) Handler {
		return func(*Context) error { t.Error("a phase after one that answered must not run"); return nil }
	}}
	if err := chainOf(around("a"), around("b"), answers, never)(&Context{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(trace, " "); got != "a> b> answers <b <a" {
		t.Errorf("trace = %q", got)
	}
}

func TestPassRunsTheRestOnlyAfterSuccess(t *testing.T) {
	ran := false
	rest := func(*Context) error { ran = true; return nil }
	if err := pass(func(*Context) error { return Errorf(http.StatusForbidden, "no") }, rest)(&Context{}); err == nil || ran {
		t.Errorf("a failing check must stop the request: err=%v, rest ran=%v", err, ran)
	}
	if err := pass(func(*Context) error { return nil }, rest)(&Context{}); err != nil || !ran {
		t.Errorf("a passing check must hand on: err=%v, rest ran=%v", err, ran)
	}
}

// The log names the phase an error came from, even if outer phases pass it on (wrapped or not).
func TestErrorKeepsThePhaseItCameFrom(t *testing.T) {
	outer := phase{"outer", func(next Handler) Handler {
		return func(reqCtx *Context) error {
			if err := next(reqCtx); err != nil {
				return fmt.Errorf("outer saw: %w", err)
			}
			return nil
		}
	}}
	inner := phase{"inner", func(Handler) Handler {
		return func(*Context) error { return Errorf(http.StatusTeapot, "no tea") }
	}}
	err := chainOf(outer, inner)(&Context{})
	var pe *phaseError
	if !errors.As(err, &pe) || pe.phase != "inner" {
		t.Errorf("phase = %v, want inner", err)
	}
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusTeapot {
		t.Errorf("the HTTP status must survive the way back: %v", err)
	}
}

// A dispatcher with nothing after it must fail loudly instead of sending an empty 200.
func TestDispatcherNeedsAPhaseThatProducesTheResponse(t *testing.T) {
	c := &Context{
		W: httptest.NewRecorder(), R: httptest.NewRequest(http.MethodGet, "/a", nil), Kind: KindModel,
		Site: &site.Site{Name: "a", Root: "/sites/a"}, Path: "/a", ResourcePath: "/sites/a/a.yaml",
	}
	err := chainOf(&Dispatcher{})(c)
	var pe *phaseError
	if !errors.As(err, &pe) || pe.phase != "dispatch" {
		t.Errorf("err = %v, want an error from the dispatcher", err)
	}
}

type fixedSource struct{ sites *site.Registry }

func (s fixedSource) For(*http.Request) (resource.Driver, *site.Registry, error) {
	return resource.NewMem(nil), s.sites, nil
}

// A request can name its site (the preview of a release): it is the one of that name among the sites of the source,
// whatever the host; a name the source does not define has no site.
func TestASiteChosenByNameComesFromTheSource(t *testing.T) {
	sites := site.Build([]site.Site{
		{Name: "a", Root: "/sites/a", Hosts: []string{"a.test"}, Default: true},
		{Name: "b", Root: "/sites/b", Hosts: []string{"b.test"}},
	}, false)
	served := ""
	engine := &Engine{Sources: fixedSource{sites}, Phases: []Phase{phase{"site", func(Handler) Handler {
		return func(reqCtx *Context) error { served = reqCtx.Site.Name + " " + reqCtx.Site.Root; return nil }
	}}}}
	for name, want := range map[string]struct {
		served string
		status int
	}{
		"b": {"b /sites/b", 200},
		"c": {"", 404},
	} {
		served = ""
		r := httptest.NewRequest("GET", "http://a.test/", nil)
		r = r.WithContext(WithSiteName(r.Context(), name))
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		if served != want.served || w.Code != want.status {
			t.Errorf("%s: served %q, status %d", name, served, w.Code)
		}
	}
}
