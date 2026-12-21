// Package search is the full-text search of the sites: it finds pages, and the documents a site offers as files (PDF,
// Word, …), by the words in them.
//
// What it knows of a page is a Document: its title, its description, its keywords and its running text, taken from
// the page when a release is prepared (see render.Renderer.Documents) and kept in the release, as its image variants
// are (see publish.Release.Search); of a file its title and the text it holds (see package filetext). A live server
// builds the index of a site from them in memory, the first time a search asks for it (see Catalog); what it finds is
// therefore always what the release holds, also before a scheduled change goes live and after a rollback. The
// editorial server builds the index of its working tree again whenever a page or a file changed.
//
// An Index ranks the pages by BM25 over their fields (a word in the title counts most, one in the running text least),
// finds every form of a word (see analyze.go), the beginnings of words ("Mitglied" finds "Mitgliederversammlung") and
// words with a typo ("Mitgliedsbeitarg" finds "Mitgliedsbeitrag"), and shows a passage of each page with the words it
// found marked. Words in quotes are a phrase: a page holds them one after the other, each as written (in any of its
// forms, but not one that begins with it or has a typo). Who may not see a page never finds it (Query.Shows): no
// title, no passage and no count gives it away.
package search

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"strings"
)

// Document is a page as the search knows it.
type Document struct {
	// Site names the site of the page where an index holds several (the editorial UI); "" in a release, which keeps the
	// documents of each site apart.
	Site string `json:"site,omitempty"`
	Path string `json:"path"`           // where the page lies (its resource path)
	URL  string `json:"url"`            // its address in the site
	Lang string `json:"lang,omitempty"` // its language
	Type string `json:"type"`
	// Title, Description (meta.description, else the short description or the introduction), Keywords (tags, author)
	// and Text (the running text of its fields and content elements, a paragraph per line) are what a search looks
	// through, in this order of weight.
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Keywords    string `json:"keywords,omitempty"`
	Text        string `json:"text,omitempty"`
	Date        string `json:"date,omitempty"` // the day it is about (2026-10-30): its date, the start of an event
	// Unlisted: the search of the site does not show it (a redirect, a page with meta.noindex, the not-found page of
	// the site, a search page); only the editorial UI finds it (Query.All). A release keeps no such documents.
	Unlisted bool `json:"unlisted,omitempty"`
	// Format is the format of a file (see filetext.Format: "pdf", "docx", …); "" for a page. A file has a title (from
	// its metadata, else its name) and its text, nothing else.
	Format string `json:"format,omitempty"`
	// Hash is the SHA-256 of a file (hex): a publish takes over the text of one it read before (see render).
	Hash string `json:"hash,omitempty"`
	// Until is when a file stops being shown (RFC 3339, from the expiry of its rights, see model.Expiry): a search
	// after it does not find it (Query.Now).
	Until string `json:"until,omitempty"`
	// AllLanguages: a file of a site of several languages that lies outside the folders of the others is found by a
	// search in any of them; its words are read in Lang, the first language of the site.
	AllLanguages bool `json:"all_languages,omitempty"`
}

// TypeSearch is the type of a search page: the page of a site that shows what a search finds.
const TypeSearch = "search"

// Encode writes the documents of a site as a release keeps them (gzip'd JSON).
func Encode(docs []Document) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(docs); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decode reads what Encode wrote.
func Decode(data []byte) ([]Document, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("search documents: %w", err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("search documents: %w", err)
	}
	var docs []Document
	if err := json.Unmarshal(raw, &docs); err != nil {
		return nil, fmt.Errorf("search documents: %w", err)
	}
	return docs, nil
}

// Marked is a text with the words a search found in it marked.
type Marked []Part

// Part is a piece of a Marked text: one the search found (Hit), or the text around it.
type Part struct {
	Text string `json:"text"`
	Hit  bool   `json:"hit,omitempty"`
}

// String is the text without its marks.
func (m Marked) String() string {
	var b strings.Builder
	for _, part := range m {
		b.WriteString(part.Text)
	}
	return b.String()
}

// HTML is the text, escaped, with what the search found in <mark>: {{.Snippet.HTML}} in a template.
func (m Marked) HTML() template.HTML {
	var out strings.Builder
	for _, part := range m {
		if part.Hit {
			out.WriteString("<mark>" + template.HTMLEscapeString(part.Text) + "</mark>")
		} else {
			out.WriteString(template.HTMLEscapeString(part.Text))
		}
	}
	return template.HTML(out.String()) //nolint:gosec // G203: every piece is escaped
}
