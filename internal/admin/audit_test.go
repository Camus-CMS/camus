package admin

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
	"github.com/camus-cms/camus/internal/authz"
)

// notAudited are the writing routes that do not go through need or needTree, with the reason why they need not be
// recorded as actions of their own.
var notAudited = map[string]string{
	// the choices of a person for the UI (the view to begin with, which e-mails to get): neither content nor rights
	"PATCH /_camus/api/me/settings": "the settings of the UI",
	// the protocol of the MCP server writes nothing: its tools make their requests through the routes of the API, which
	// the audit hears of (see mcp.go)
	"POST /_camus/api/mcp": "the protocol around the tools",
}

// TestEveryWritingRouteIsAudited makes sure no writing route of the API bypasses the audit: each is registered through
// need or needTree, which record its start and end (see audit.go), or a method that returns what they return
// (needAuth, say), or is named in notAudited.
func TestEveryWritingRouteIsAudited(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var parsed []*ast.File
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, file)
	}
	// the methods that return a handler of need or needTree, or of another such method
	audited := map[string]bool{"need": true, "needTree": true}
	callsAudited := func(expr ast.Expr) bool {
		call, ok := expr.(*ast.CallExpr)
		if !ok {
			return false
		}
		fun, ok := call.Fun.(*ast.SelectorExpr)
		return ok && audited[fun.Sel.Name]
	}
	for grown := true; grown; {
		grown = false
		for _, file := range parsed {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv == nil || fn.Body == nil || audited[fn.Name.Name] || len(fn.Body.List) == 0 {
					continue
				}
				// only a method whose every way out returns such a handler
				returns, all := 0, true
				ast.Inspect(fn.Body, func(node ast.Node) bool {
					if _, nested := node.(*ast.FuncLit); nested {
						return false
					}
					if ret, ok := node.(*ast.ReturnStmt); ok {
						returns++
						if len(ret.Results) != 1 || !callsAudited(ret.Results[0]) {
							all = false
						}
					}
					return true
				})
				if returns > 0 && all {
					audited[fn.Name.Name], grown = true, true
				}
			}
		}
	}
	routes := 0
	for _, file := range parsed {
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (selector.Sel.Name != "HandleFunc" && selector.Sel.Name != "Handle") {
				return true
			}
			literal, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				// a pattern of a program (the routes of an Addition): whatever its method, need or needTree hear of it
				if !callsAudited(call.Args[1]) {
					t.Errorf("%s: a route whose pattern is no literal must go through need or needTree",
						fset.Position(call.Pos()))
				}
				return true
			}
			pattern, _ := strconv.Unquote(literal.Value)
			method, _, _ := strings.Cut(pattern, " ")
			if method != "POST" && method != "PUT" && method != "PATCH" && method != "DELETE" {
				return true
			}
			routes++
			if _, excepted := notAudited[pattern]; excepted || callsAudited(call.Args[1]) {
				return true
			}
			t.Errorf("%s: %s bypasses need and needTree, so the audit does not hear of it",
				fset.Position(call.Pos()), pattern)
			return true
		})
	}
	if routes < 60 {
		t.Fatalf("only %d writing routes found: the test no longer sees how routes are registered", routes)
	}
}

func auditedAPI(t *testing.T) (*API, *audittest.Recorder, *http.ServeMux, *bool) {
	t.Helper()
	rec := &audittest.Recorder{}
	api := &API{Policy: &authz.Policy{UserHeader: "X-User", GroupsHeader: "X-Groups"}, Audit: rec}
	ran := false
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /_camus/api/things/{site}/{path...}", api.need(RoleEditor,
		func(w http.ResponseWriter, _ *http.Request, _ *authz.Principal) {
			ran = true
			w.WriteHeader(http.StatusCreated)
		}))
	return api, rec, mux, &ran
}

func put(mux *http.ServeMux, user, groups string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("PUT", "/_camus/api/things/demo/news/a.yaml", strings.NewReader("x"))
	r.RemoteAddr = "192.0.2.7:4000"
	if user != "" {
		r.Header.Set("X-User", user)
		r.Header.Set("X-Groups", groups)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestAWritingRequestIsRecordedBeforeAndAfter(t *testing.T) {
	_, rec, mux, ran := auditedAPI(t)
	if w := put(mux, "anna", "editor"); w.Code != http.StatusCreated || !*ran {
		t.Fatalf("the request runs: %d", w.Code)
	}
	events := rec.Events()
	if len(events) != 2 {
		t.Fatalf("events: %+v", events)
	}
	start, end := events[0], events[1]
	if start.Action != audit.ActionRequestStart || start.Target["route"] != "PUT /_camus/api/things/{site}/{path...}" ||
		start.Target["site"] != "demo" || start.Target["path"] != "news/a.yaml" || start.Actor.User != "anna" ||
		start.Actor.Via != "header" || start.Actor.IP != "192.0.2.7" || start.Result != "" || start.Request == "" {
		t.Fatalf("the start: %+v", start)
	}
	if end.Action != audit.ActionRequestEnd || end.Result != audit.ResultOK || end.Details["status"] != "201" ||
		end.Request != start.Request {
		t.Fatalf("the end: %+v", end)
	}
}

func TestARefusedRequestIsRecordedAsDenied(t *testing.T) {
	_, rec, mux, ran := auditedAPI(t)
	if w := put(mux, "gast", "visitor"); w.Code != http.StatusForbidden || *ran {
		t.Fatalf("a missing role: %d", w.Code)
	}
	events := rec.Events()
	if len(events) != 1 || events[0].Result != audit.ResultDenied || events[0].Details["reason"] != "forbidden" ||
		events[0].Actor.User != "gast" {
		t.Fatalf("events: %+v", events)
	}
}

func TestARequestThatCannotBeRecordedDoesNotRun(t *testing.T) {
	_, rec, mux, ran := auditedAPI(t)
	rec.Fail(func(audit.Event) bool { return true })
	if w := put(mux, "anna", "editor"); w.Code != http.StatusServiceUnavailable || *ran {
		t.Fatalf("no record, no change: %d, ran %v", w.Code, *ran)
	}
}
