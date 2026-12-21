// Package typo3 takes a site from TYPO3 into Camus. It reads what the module Import/Export of TYPO3 exports (the
// system extension impexp, in its format XML: ReadExport), with the files in it or in a folder beside it, and plans
// the pages, files, navigation and redirects of a site from it (Convert): the tree of pages becomes folders and pages
// at the addresses they had (their slugs), the content elements of a page its running text and content elements, the
// news of the extension news articles, the translations pages in the folders of their languages, and the files their
// files with their descriptions. What it cannot take, it names (Plan.Notes).
//
// The package writes nothing: the editorial API carries a plan out (internal/admin, typo3_api.go), and the HTML of the
// texts is converted by package siteimport, which the import from WordPress shares.
package typo3

import (
	"bufio"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"golang.org/x/net/html/charset"

	"github.com/camus-cms/camus/internal/siteimport"
)

// Export is what an export of TYPO3 holds.
type Export struct {
	Version string                     // of the TYPO3 that made it ("13.4.2"), as its header says
	Sites   []SiteConfig               // the configurations of the sites whose root pages it holds (TYPO3 13 and later)
	Tables  map[string]map[int]*Record // the records by table and uid
	order   map[string][]int           // the uids of each table in the order of the export
	// Held are the files whose content the import holds, by the SHA-1 of their content: those in the export, and those
	// its caller adds from the folder beside it.
	Held map[string]bool
	// Online are the contents of the files that stand for a video on YouTube or Vimeo (.youtube, .vimeo: its ID), by
	// their SHA-1 (see OnlineMedia).
	Online map[string]string
}

// Record is a row of a table of TYPO3: its fields as text, and its relations to other records as the export resolved
// them (the files of a content element, the categories of a news).
type Record struct {
	Table  string
	UID    int
	Fields map[string]string
	Rels   map[string][]Ref // by field
}

// Ref names a record of a table.
type Ref struct {
	Table string
	UID   int
}

// SiteConfig is the configuration of a site of TYPO3: its address and its languages.
type SiteConfig struct {
	Identifier string
	Base       string // "https://example.org/", or a path ("/")
	Root       int    // the uid of its root page
	Languages  []Language
}

// Language is a language of a site of TYPO3.
type Language struct {
	ID    int    // sys_language_uid
	Code  string // as Camus names it ("de")
	Base  string // the beginning of its addresses ("/de/")
	Title string
}

// ErrNotSiteConfig is what ReadSiteConfig answers for a file that is no configuration of a site of TYPO3.
var ErrNotSiteConfig = errors.New("this is no configuration of a site of TYPO3 (config.yaml with rootPageId)")

// ReadSiteConfig reads the configuration of a site of TYPO3 (config/sites/<identifier>/config.yaml), which an export
// of TYPO3 13 and before does not hold: the address of the site and the codes of its languages.
func ReadSiteConfig(identifier string, data []byte) (SiteConfig, error) {
	var raw struct {
		Base       string `yaml:"base"`
		RootPageID int    `yaml:"rootPageId"`
		Languages  []struct {
			ID        int    `yaml:"languageId"`
			Base      string `yaml:"base"`
			Title     string `yaml:"title"`
			Locale    string `yaml:"locale"`
			ISO       string `yaml:"iso-639-1"`
			TwoLetter string `yaml:"twoLetterIsoCode"`
			Hreflang  string `yaml:"hreflang"`
			Enabled   *bool  `yaml:"enabled"`
		} `yaml:"languages"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil || raw.RootPageID == 0 {
		return SiteConfig{}, ErrNotSiteConfig
	}
	config := SiteConfig{Identifier: identifier, Base: raw.Base, Root: raw.RootPageID}
	for _, language := range raw.Languages {
		if language.Enabled != nil && !*language.Enabled {
			continue
		}
		code := ""
		for _, value := range []string{language.Locale, language.ISO, language.TwoLetter, language.Hreflang} {
			if code == "" {
				code = languageCode(value)
			}
		}
		config.Languages = append(config.Languages, Language{
			ID: language.ID, Code: code, Base: language.Base, Title: language.Title,
		})
	}
	return config, nil
}

// ErrNotExport is what ReadExport answers for a file that is no export of TYPO3 in the format XML.
var ErrNotExport = errors.New("this is no export of TYPO3 in the format XML (Import/Export, file format XML)")

// Field is the text of a field of a record, "" where it has none.
func (r *Record) Field(name string) string { return r.Fields[name] }

// Int is a field of a record as a number, 0 where it is none.
func (r *Record) Int(name string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(r.Fields[name]))
	return n
}

// Record is a record of a table by its uid, nil where the export has none.
func (e *Export) Record(table string, uid int) *Record { return e.Tables[table][uid] }

// All are the records of a table in the order of the export.
func (e *Export) All(table string) []*Record {
	out := make([]*Record, 0, len(e.order[table]))
	for _, uid := range e.order[table] {
		out = append(out, e.Tables[table][uid])
	}
	return out
}

// ReadExport reads an export of TYPO3 in the format XML. The content of each file it holds goes to keep, by the SHA-1
// of the content as the export names it, as it is read, so that the files need not stay in memory; keep may be nil.
func ReadExport(r io.Reader, keep func(sha1 string, content []byte) error) (*Export, error) {
	decoder := xml.NewDecoder(siteimport.XMLChars(bufio.NewReader(r)))
	decoder.Strict = false
	decoder.CharsetReader = charset.NewReaderLabel // TYPO3 4 wrote ISO-8859-1 where the site was set so
	export := &Export{
		Tables: map[string]map[int]*Record{}, order: map[string][]int{}, Held: map[string]bool{},
		Online: map[string]string{},
	}
	root, err := firstElement(decoder)
	if err != nil || root.Name.Local != "T3RecordDocument" {
		return nil, ErrNotExport
	}
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return export, nil
		}
		if err != nil {
			return nil, fmt.Errorf("the export cannot be read: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "header":
			header, err := readNode(decoder, start)
			if err != nil {
				return nil, err
			}
			export.readHeader(header)
		case "records":
			if err := export.readRecords(decoder); err != nil {
				return nil, err
			}
		case "files_fal":
			if err := export.readFiles(decoder, keep); err != nil {
				return nil, err
			}
		default:
			if err := decoder.Skip(); err != nil {
				return nil, err
			}
		}
	}
}

func firstElement(decoder *xml.Decoder) (xml.StartElement, error) {
	for {
		token, err := decoder.Token()
		if err != nil {
			return xml.StartElement{}, err
		}
		if start, ok := token.(xml.StartElement); ok {
			return start, nil
		}
	}
}

// node is an element of the XML of an export, read whole: TYPO3 writes arrays as nested elements, their keys in the
// names of the elements or in the attribute index.
type node struct {
	name     string
	index    string
	text     string
	children []*node
}

// maxNesting bounds how deep the elements of a record, of the header or of a file go inside each other: TYPO3 writes
// a dozen levels where it writes the most (a FlexForm as an array). A million levels, 6 MB, took 330 MB to read, and
// with twenty million the stack of the server ran out, which ends the process.
const maxNesting = 64

// errTooDeep refuses an export whose elements go deeper than maxNesting.
var errTooDeep = fmt.Errorf("the export cannot be read: its elements go more than %d deep", maxNesting)

// readNode reads the element that start opened, with all it holds. A text in base64 (base64="1") is decoded.
func readNode(decoder *xml.Decoder, start xml.StartElement) (*node, error) {
	return readNodeAt(decoder, start, 0)
}

// readNodeAt is readNode at a depth inside the element it began with.
func readNodeAt(decoder *xml.Decoder, start xml.StartElement, depth int) (*node, error) {
	if depth >= maxNesting {
		return nil, errTooDeep
	}
	read := &node{name: start.Name.Local}
	encoded := false
	for _, attribute := range start.Attr {
		switch attribute.Name.Local {
		case "index":
			read.index = attribute.Value
		case "base64":
			encoded = attribute.Value == "1"
		}
	}
	var text strings.Builder
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("the export cannot be read: %w", err)
		}
		switch typed := token.(type) {
		case xml.StartElement:
			child, err := readNodeAt(decoder, typed, depth+1)
			if err != nil {
				return nil, err
			}
			read.children = append(read.children, child)
		case xml.CharData:
			text.Write(typed)
		case xml.EndElement:
			read.text = text.String()
			if encoded {
				decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(read.text), ""))
				if err != nil {
					return nil, fmt.Errorf("a file of the export cannot be read: %w", err)
				}
				read.text = string(decoded)
			}
			return read, nil
		}
	}
}

// key is the key of an element in its array: its attribute index, else its name.
func (n *node) key() string {
	if n.index != "" {
		return n.index
	}
	return n.name
}

// child is the element of the array n under key, nil where there is none.
func (n *node) child(key string) *node {
	if n == nil {
		return nil
	}
	for _, child := range n.children {
		if child.key() == key {
			return child
		}
	}
	return nil
}

// items are the elements of the array n, none where n is none.
func (n *node) items() []*node {
	if n == nil {
		return nil
	}
	return n.children
}

// value is the text of the element of the array n under key.
func (n *node) value(key string) string {
	if child := n.child(key); child != nil {
		return strings.TrimSpace(child.text)
	}
	return ""
}

// readHeader takes from the header the version of TYPO3 and the configurations of the sites.
func (e *Export) readHeader(header *node) {
	e.Version = header.child("meta").value("TYPO3_version")
	for _, configured := range header.child("site_configurations").items() {
		config := SiteConfig{Identifier: configured.key(), Base: configured.value("base")}
		config.Root, _ = strconv.Atoi(configured.value("rootPageId"))
		for _, language := range configured.child("languages").items() {
			id, err := strconv.Atoi(language.value("languageId"))
			if enabled := language.value("enabled"); err != nil || enabled == "0" || enabled == "false" {
				continue
			}
			code := languageCode(language.value("locale"))
			for _, name := range []string{"iso-639-1", "twoLetterIsoCode", "hreflang"} {
				if code == "" {
					code = languageCode(language.value(name))
				}
			}
			config.Languages = append(config.Languages, Language{
				ID: id, Code: code, Base: language.value("base"), Title: language.value("title"),
			})
		}
		e.Sites = append(e.Sites, config)
	}
}

// languageCode is the code of a language as Camus names it, from a locale or a tag of TYPO3: "de_DE.UTF-8", "de-DE"
// and "de" are "de"; "" for none.
func languageCode(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if cut := strings.IndexAny(value, "_-."); cut >= 0 {
		value = value[:cut]
	}
	if len(value) < 2 || len(value) > 3 {
		return ""
	}
	for _, r := range value {
		if r < 'a' || r > 'z' {
			return ""
		}
	}
	return value
}

// readRecords reads the rows of the tables: <tablerow index="table:uid"> with the fields in <fieldlist index="data">
// and the relations in <related index="rels">.
func (e *Export) readRecords(decoder *xml.Decoder) error {
	for {
		token, err := decoder.Token()
		if err != nil {
			return fmt.Errorf("the export cannot be read: %w", err)
		}
		switch typed := token.(type) {
		case xml.EndElement:
			return nil
		case xml.StartElement:
			row, err := readNode(decoder, typed)
			if err != nil {
				return err
			}
			e.addRow(row)
		}
	}
}

func (e *Export) addRow(row *node) {
	table, id, ok := strings.Cut(row.index, ":")
	uid, err := strconv.Atoi(id)
	if !ok || err != nil || table == "" {
		return
	}
	record := &Record{Table: table, UID: uid, Fields: map[string]string{}, Rels: map[string][]Ref{}}
	for _, field := range row.child("data").items() {
		record.Fields[field.key()] = field.text
	}
	for _, field := range row.child("rels").items() {
		if field.value("type") != "db" {
			continue
		}
		for _, element := range field.child("itemArray").items() {
			if refID, err := strconv.Atoi(element.value("id")); err == nil {
				ref := Ref{Table: element.value("table"), UID: refID}
				record.Rels[field.key()] = append(record.Rels[field.key()], ref)
			}
		}
	}
	if e.Tables[table] == nil {
		e.Tables[table] = map[int]*Record{}
	}
	if _, there := e.Tables[table][uid]; !there {
		e.order[table] = append(e.order[table], uid)
	}
	e.Tables[table][uid] = record
}

// readFiles reads the files the export holds, giving each content to keep.
func (e *Export) readFiles(decoder *xml.Decoder, keep func(sha1 string, content []byte) error) error {
	for {
		token, err := decoder.Token()
		if err != nil {
			return fmt.Errorf("the export cannot be read: %w", err)
		}
		switch typed := token.(type) {
		case xml.EndElement:
			return nil
		case xml.StartElement:
			file, err := readNode(decoder, typed)
			if err != nil {
				return err
			}
			sha1 := strings.ToLower(file.value("content_sha1"))
			content := file.child("content")
			if sha1 == "" || content == nil {
				continue
			}
			if isOnline(file.value("filename")) {
				e.Online[sha1] = strings.TrimSpace(content.text)
			}
			if keep != nil {
				if err := keep(sha1, []byte(content.text)); err != nil {
					return err
				}
			}
			e.Held[sha1] = true
		}
	}
}

// isOnline says whether a file of TYPO3 stands for a video on YouTube or Vimeo (its content is the ID of the video).
func isOnline(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".youtube", ".vimeo":
		return true
	}
	return false
}

// OnlineMedia are the SHA-1 of the files that stand for a video on YouTube or Vimeo whose content the export does not
// hold: the caller reads them from the folder beside it into Online.
func (e *Export) OnlineMedia() []string {
	var out []string
	for _, file := range e.All("sys_file") {
		if sha1 := strings.ToLower(file.Field("sha1")); isOnline(file.Field("name")) && sha1 != "" {
			if _, there := e.Online[sha1]; !there {
				out = append(out, sha1)
			}
		}
	}
	return out
}
