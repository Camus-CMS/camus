package model

import (
	"reflect"
	"testing"
	"time"
)

func TestExpiry(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at, ok := Expiry(map[string]any{"expires": "2026-12-31"}, berlin)
	if !ok || !at.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, berlin)) {
		t.Errorf("a date counts to the end of the day: %v %v", at, ok)
	}
	at, ok = Expiry(map[string]any{"expires": "2026-12-31T12:00"}, berlin)
	if !ok || !at.Equal(time.Date(2026, 12, 31, 12, 0, 0, 0, berlin)) {
		t.Errorf("a point in time counts as it is: %v %v", at, ok)
	}
	for _, values := range []map[string]any{{}, {"expires": ""}, {"expires": nil}, {"expires": "soon"}, nil} {
		if _, ok := Expiry(values, berlin); ok {
			t.Errorf("no expiry in %v", values)
		}
	}
}

func TestMediaUses(t *testing.T) {
	page := &Model{Fields: map[string]any{
		"image":     "ref:/media/cover.jpg",
		"image_alt": "  The cover  ",
		"photo":     "ref:/media/me.png",
		"body":      "See ref:/media/inline.jpg in the text.",
		"link":      "https://example.org/x.jpg",
		"gallery":   []any{"ref:/media/a.jpg", "ref:/media/b.jpg"},
		"logo":      "lib:/media/logo.svg",
		"logo_alt":  "Das Logo",
		"sponsors":  []any{"lib:/media/partner.png"},
		"elements": []any{
			map[string]any{"type": "image", "image": "ref:/media/el.jpg", "alt": "Element"},
			map[string]any{"type": "image", "image": "ref:/media/bare.jpg", "alt": " "},
			map[any]any{"type": "download", "file": "ref:/media/flyer.pdf#page=2"},
		},
	}}
	want := []MediaUse{
		{Ref: "/media/a.jpg", Field: "fields.gallery.0"},
		{Ref: "/media/b.jpg", Field: "fields.gallery.1"},
		{Ref: "/media/bare.jpg", Field: "fields.elements.1.image"},
		{Ref: "/media/cover.jpg", Alt: "The cover", Field: "fields.image"},
		{Ref: "/media/el.jpg", Alt: "Element", Field: "fields.elements.0.image"},
		{Ref: "/media/flyer.pdf", Field: "fields.elements.2.file"},
		{Ref: "/media/me.png", Field: "fields.photo"},
		{Ref: "/media/logo.svg", Library: true, Alt: "Das Logo", Field: "fields.logo"},
		{Ref: "/media/partner.png", Library: true, Field: "fields.sponsors.0"},
	}
	if got := page.MediaUses(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestLibraryReferences(t *testing.T) {
	page := &Model{Title: "x", Fields: map[string]any{
		"logo": "lib:/media/logo.svg",
		"body": "See [the statutes](lib:/media/statutes.pdf). And ref:/news/a, not mylib:/x.",
	}}
	if got := page.LibRefs(); !reflect.DeepEqual(got, []string{"/media/logo.svg", "/media/statutes.pdf"}) {
		t.Errorf("lib refs: %v", got)
	}
	if got := page.Refs(); !reflect.DeepEqual(got, []string{"/news/a"}) {
		t.Errorf("refs stay those of the site: %v", got)
	}
	text, n := ReplaceLibRefs("logo: lib:/media/logo.svg\nbody: lib:/media/logo.svg. ref:/media/logo.svg", func(p string) (string, bool) {
		return "/media/marke/logo.svg", p == "/media/logo.svg"
	})
	if n != 2 || text != "logo: lib:/media/marke/logo.svg\nbody: lib:/media/marke/logo.svg. ref:/media/logo.svg" {
		t.Errorf("replace: %d %q", n, text)
	}
	if p, ok := ParseLibRef(" lib:/media/a.png "); !ok || p != "/media/a.png" {
		t.Errorf("parse: %q %v", p, ok)
	}
	if _, ok := ParseLibRef("ref:/media/a.png"); ok {
		t.Error("a reference of the site is none into the library")
	}
}
