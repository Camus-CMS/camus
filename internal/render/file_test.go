package render

import (
	"strings"
	"testing"
	"time"
)

// A file to download says what it is: its name, its kind and its size, in megabytes with a decimal comma in German;
// nothing for a file that is not there, that is no medium or whose rights expired.
func TestAFileToDownloadSaysWhatItIs(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/media/forms/registration.pdf": make([]byte, 24_000),
		"/sites/demo/media/plan.pdf":               make([]byte, 1_300_000),
		"/sites/demo/media/tiny.txt":               []byte("tiny"),
		"/sites/demo/media/expired.pdf":            {1},
		"/sites/demo/media/_meta/expired.pdf.yaml": []byte("expires: 2026-01-01\n"),
		"/sites/demo/page.yaml":                    []byte("type: page\ntitle: Page\n"),
	}
	berlin, _ := time.LoadLocation("Europe/Berlin")
	env := testEnv(t, files, time.Date(2026, 10, 20, 12, 0, 0, 0, berlin), 1)
	env.r = New(nil, nil, nil)
	env.Lang = "de"

	describe := func(ref string) string {
		f := env.File(ref)
		if f == nil {
			return "nil"
		}
		return strings.Join([]string{f.Name, f.Kind, f.Size}, " | ")
	}
	for ref, want := range map[string]string{
		"ref:/media/forms/registration.pdf": "registration.pdf | PDF | 24 KB",
		"ref:/media/plan.pdf":               "plan.pdf | PDF | 1,2 MB",
		"ref:/media/tiny.txt":               "tiny.txt | TXT | 4 B",
		"ref:/media/expired.pdf":            "nil",
		"ref:/media/missing.pdf":            "nil",
		"ref:/page.yaml":                    "nil",
	} {
		if got := describe(ref); got != want {
			t.Errorf("File(%s) = %s, want %s", ref, got, want)
		}
	}
	if fileSize(1_300_000) != "1.2 MB" || fileSize(1024) != "1 KB" || fileSize(1025) != "2 KB" {
		t.Errorf("sizes: %s %s %s", fileSize(1_300_000), fileSize(1024), fileSize(1025))
	}
}
