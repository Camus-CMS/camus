package render

import (
	"strings"
	"testing"
	"time"
)

// The metadata of a medium in templates: its description, caption and credit where the page says nothing, nothing at
// all once its rights expired, and a page with it is valid only until then.
func TestTheMetadataOfAMedium(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/media/a.png":                  {1},
		"/sites/demo/media/_meta/a.png.yaml":       []byte("alt: A picture\ncaption: Caption\ncredit: 'Photo: Anna'\nexpires: 2026-10-31\n"),
		"/sites/demo/media/decor.png":              {1},
		"/sites/demo/media/_meta/decor.png.yaml":   []byte("alt: Ornament\ndecorative: true\n"),
		"/sites/demo/media/expired.png":            {1},
		"/sites/demo/media/_meta/expired.png.yaml": []byte("alt: Expired\nexpires: 2026-01-01\n"),
		"/sites/demo/media/empty.png":              {1},
	}
	berlin, _ := time.LoadLocation("Europe/Berlin")
	env := testEnv(t, files, time.Date(2026, 10, 20, 12, 0, 0, 0, berlin), 1)
	env.r = New(nil, nil, nil)
	env.mediaMemo = &mediaMemo{}

	for _, tc := range []struct {
		ref, own, alt string
	}{
		{"ref:/media/a.png", "", "A picture"},
		{"ref:/media/a.png", " Own ", "Own"},
		{"ref:/media/decor.png", "", ""},
		{"ref:/media/decor.png", "Described after all", "Described after all"},
		{"ref:/media/expired.png", "", ""},
		{"ref:/media/empty.png", "", ""},
		{"ref:/media/missing.png", "", ""},
	} {
		if got := env.AltText(tc.ref, tc.own); got != tc.alt {
			t.Errorf("AltText(%s, %q) = %q, want %q", tc.ref, tc.own, got, tc.alt)
		}
	}
	if env.Caption("ref:/media/a.png", nil) != "Caption" || env.Caption("ref:/media/a.png", "Own") != "Own" {
		t.Error("caption")
	}
	if env.Credit("ref:/media/a.png") != "Photo: Anna" || env.Credit("ref:/media/empty.png") != "" {
		t.Error("credit")
	}
	if env.MediaURL("ref:/media/expired.png") != "" || len(env.MediaMeta("ref:/media/expired.png")) != 0 {
		t.Error("an expired file is not there for the page")
	}
	if env.MediaURL("ref:/media/a.png") == "" {
		t.Error("a file that is still usable")
	}
	if until := env.ValidUntil(); !until.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, berlin)) {
		t.Errorf("the page is valid until the rights end: %v", until)
	}
	if got := string(env.Picture("ref:/media/decor.png", map[string]any{"alt": ""})); !strings.Contains(got, `alt=""`) {
		t.Errorf("decoration: %s", got)
	}
	if got := string(env.Picture("ref:/media/a.png", map[string]any{"decorative": true})); !strings.Contains(got, `alt=""`) {
		t.Errorf("a card: %s", got)
	}
	if got := string(env.Picture("ref:/media/a.png", nil)); !strings.Contains(got, `alt="A picture"`) {
		t.Errorf("the medium's description: %s", got)
	}
}
