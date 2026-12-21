package workspace

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
)

// What the Switch hides from a request is not there for it: not to read, write, delete or list.
func TestTheSwitchHidesWhatARequestMayNotSee(t *testing.T) {
	type key struct{}
	mem := resource.NewMem(map[string][]byte{
		"/sites/open/index.yaml":   []byte("title: open"),
		"/sites/closed/index.yaml": []byte("title: closed"),
	})
	sw := &Switch{Default: mem, Hides: func(ctx context.Context, p string) bool {
		return ctx.Value(key{}) != nil && (p == "/sites/closed" || strings.HasPrefix(p, "/sites/closed/"))
	}}
	ctx := context.Background()
	stranger := context.WithValue(ctx, key{}, true)

	if _, err := sw.Get(stranger, "/sites/closed/index.yaml"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if ok, err := sw.Exists(stranger, "/sites/closed/index.yaml"); ok || err != nil {
		t.Errorf("exists: %v %v", ok, err)
	}
	if _, err := sw.Stat(stranger, "/sites/closed/index.yaml"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("stat: %v", err)
	}
	if _, err := sw.Open(stranger, "/sites/closed/index.yaml"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("open: %v", err)
	}
	if err := sw.Put(stranger, "/sites/closed/new.yaml", []byte("title: new")); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("put: %v", err)
	}
	if err := sw.Delete(stranger, "/sites/closed/index.yaml"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("delete: %v", err)
	}
	if err := sw.MakeDir(stranger, "/sites/closed/new"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("make a folder: %v", err)
	}
	if _, err := sw.List(stranger, "/sites/closed"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("list the hidden folder: %v", err)
	}
	entries, err := sw.List(stranger, "/sites")
	if err != nil || len(entries) != 1 || entries[0].Name != "open" {
		t.Errorf("the list leaves it out: %v %v", entries, err)
	}
	if got, err := sw.Get(stranger, "/sites/open/index.yaml"); err != nil || string(got.Data) != "title: open" {
		t.Errorf("what it does not hide: %v", err)
	}

	// another request sees all of it, and nothing was changed
	if entries, _ := sw.List(ctx, "/sites"); len(entries) != 2 {
		t.Errorf("a request that may see it: %v", entries)
	}
	if got, err := sw.Get(ctx, "/sites/closed/index.yaml"); err != nil || string(got.Data) != "title: closed" {
		t.Errorf("the hidden file is unchanged: %v", err)
	}
	if ok, _ := sw.Exists(ctx, "/sites/closed/new.yaml"); ok {
		t.Error("the refused write went through")
	}
}

// What the Switch bars a request from it reads, and does not write.
func TestTheSwitchBarsARequestFromWriting(t *testing.T) {
	type key struct{}
	mem := resource.NewMem(map[string][]byte{"/library/logo.svg": []byte("<svg/>")})
	sw := &Switch{Default: mem, Bars: func(ctx context.Context, p string) error {
		if ctx.Value(key{}) != nil && strings.HasPrefix(p, "/library/") {
			return authz.ErrOutsideSites
		}
		return nil
	}}
	limited := context.WithValue(context.Background(), key{}, true)
	if got, err := sw.Get(limited, "/library/logo.svg"); err != nil || string(got.Data) != "<svg/>" {
		t.Errorf("get: %v", err)
	}
	for what, err := range map[string]error{
		"put":    sw.Put(limited, "/library/new.svg", []byte("<svg/>")),
		"stream": sw.PutStream(limited, "/library/new.svg", strings.NewReader("<svg/>"), ""),
		"delete": sw.Delete(limited, "/library/logo.svg"),
		"folder": sw.MakeDir(limited, "/library/new"),
	} {
		if !errors.Is(err, authz.ErrOutsideSites) || !errors.Is(err, authz.ErrForbidden) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := sw.Put(context.Background(), "/library/new.svg", []byte("<svg/>")); err != nil {
		t.Errorf("a request without a limit: %v", err)
	}
	if ok, _ := mem.Exists(context.Background(), "/library/logo.svg"); !ok {
		t.Error("the barred delete deleted")
	}
}
