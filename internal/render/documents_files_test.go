package render

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// word makes a Word document of a paragraph.
func word(t *testing.T, text string) []byte {
	t.Helper()
	var file bytes.Buffer
	archive := zip.NewWriter(&file)
	w, err := archive.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(`<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>` + text +
		`</w:t></w:r></w:p></w:body></w:document>`)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

// The search knows the files whose text it reads: by the title of their metadata in their language, else their name;
// a file outside the folders of the languages of a site with several in all of them; with its hash, and when its
// rights expire. Other files, hidden ones and those the server does not deliver it does not know. What a publish hands
// on of a file it read before is not read again.
func TestTheSearchReadsTheTextOfFiles(t *testing.T) {
	statute := word(t, "Der Verein heißt Kulturkreis.")
	files := map[string][]byte{
		"/sites/k/index.yaml":                         []byte("type: page\ntitle: Start\n"),
		"/sites/k/media/satzung.docx":                 statute,
		"/sites/k/media/_meta/satzung.docx.yaml":      []byte("title: Die Satzung\ntranslations:\n  en: {title: The statute}\nexpires: 2026-12-31\n"),
		"/sites/k/en/media/rules.docx":                word(t, "The rules."),
		"/sites/k/media/bild.jpg":                     []byte("not a document"),
		"/sites/k/_intern/plan.docx":                  word(t, "Hidden."),
		"/sites/k/media/kaputt.pdf":                   []byte("%PDF-1.4 broken"),
		"/sites/k/media/_meta/kaputt.pdf.yaml":        []byte("title: \"  \"\n"),
		"/sites/k/media/archiv/alt/programm-2025.odt": []byte("not even a zip"),
	}
	reg, err := site.NewRegistry([]site.Site{{Name: "k", Root: "/sites/k", Default: true, Languages: []string{"de", "en"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	themes, err := theme.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	documents := func(r *Renderer) map[string]search.Document {
		docs, err := r.Documents(context.Background(), resource.NewMem(files), reg.Sites()[0])
		if err != nil {
			t.Fatal(err)
		}
		byURL := map[string]search.Document{}
		for _, doc := range docs {
			byURL[doc.URL] = doc
		}
		return byURL
	}
	byURL := documents(New(themes, nil, nil))
	if len(byURL) != 5 {
		t.Errorf("the page and four documents: %+v", byURL)
	}
	sum := sha256.Sum256(statute)
	hash := hex.EncodeToString(sum[:])
	if doc := byURL["/media/satzung.docx"]; doc.Title != "Die Satzung" || doc.Lang != "de" || !doc.AllLanguages ||
		doc.Format != "docx" || doc.Text != "Der Verein heißt Kulturkreis." || doc.Hash != hash || doc.Until == "" ||
		doc.Path != "/sites/k/media/satzung.docx" {
		t.Errorf("the statute: %+v", doc)
	}
	if doc := byURL["/en/media/rules.docx"]; doc.Title != "rules.docx" || doc.Lang != "en" || doc.AllLanguages ||
		doc.Text != "The rules." {
		t.Errorf("the rules, in the folder of English: %+v", doc)
	}
	for _, unread := range []string{"/media/kaputt.pdf", "/media/archiv/alt/programm-2025.odt"} {
		if doc := byURL[unread]; doc.Title == "" || doc.Text != "" || doc.Format == "" {
			t.Errorf("a file that cannot be read is found by its name: %+v", doc)
		}
	}

	onlyPDFs := documents(New(themes, media.NewPolicy([]string{"pdf"}), nil))
	if _, ok := onlyPDFs["/media/satzung.docx"]; ok || len(onlyPDFs) != 2 {
		t.Errorf("only the files the server delivers: %+v", onlyPDFs)
	}

	known := New(themes, nil, nil)
	known.KnowFiles([]search.Document{{Format: "docx", Hash: hash, Text: "Read before."}})
	if doc := documents(known)["/media/satzung.docx"]; doc.Text != "Read before." {
		t.Errorf("what was read before is not read again: %q", doc.Text)
	}
}
