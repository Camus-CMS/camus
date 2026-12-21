package typo3

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// The exports of these tests are made up (a garden club) and built by exportXML in the format the module Import/Export
// of TYPO3 writes, with the fields the import reads.

// row is a record of an export: its table, its number, its fields ("name", "value", …) and its relations.
type row struct {
	table  string
	uid    int
	fields []string
	rels   map[string][]Ref
}

// heldFile is a file whose content an export holds.
type heldFile struct {
	name    string
	content string
}

// sha1Of is the SHA-1 of a content, as TYPO3 names it.
func sha1Of(content string) string {
	sum := sha1.Sum([]byte(content))
	return hex.EncodeToString(sum[:])
}

// exportXML writes an export of TYPO3 13 with the rows and the files.
func exportXML(files []heldFile, rows ...row) string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="utf-8" standalone="yes" ?>` + "\n<T3RecordDocument>\n")
	out.WriteString("\t<header type=\"array\">\n\t\t<meta type=\"array\"><TYPO3_version>13.4.20</TYPO3_version></meta>\n")
	out.WriteString("\t</header>\n\t<records type=\"array\">\n")
	for _, record := range rows {
		fmt.Fprintf(&out, "\t\t<tablerow index=\"%s:%d\" type=\"array\">\n", record.table, record.uid)
		out.WriteString("\t\t\t<fieldlist index=\"data\" type=\"array\">\n")
		fmt.Fprintf(&out, "\t\t\t\t<field index=\"uid\" type=\"integer\">%d</field>\n", record.uid)
		for i := 0; i+1 < len(record.fields); i += 2 {
			fmt.Fprintf(&out, "\t\t\t\t<field index=\"%s\">%s</field>\n", record.fields[i],
				html.EscapeString(record.fields[i+1]))
		}
		out.WriteString("\t\t\t</fieldlist>\n")
		if len(record.rels) > 0 {
			out.WriteString("\t\t\t<related index=\"rels\" type=\"array\">\n")
			names := make([]string, 0, len(record.rels))
			for name := range record.rels {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				fmt.Fprintf(&out, "\t\t\t\t<field index=\"%s\" type=\"array\"><type>db</type>"+
					"<relations index=\"itemArray\" type=\"array\">", name)
				for i, ref := range record.rels[name] {
					fmt.Fprintf(&out, "<element index=\"%d\" type=\"array\"><id>%d</id><table>%s</table></element>",
						i, ref.UID, ref.Table)
				}
				out.WriteString("</relations></field>\n")
			}
			out.WriteString("\t\t\t</related>\n")
		}
		out.WriteString("\t\t</tablerow>\n")
	}
	out.WriteString("\t</records>\n")
	if len(files) > 0 {
		out.WriteString("\t<files_fal type=\"array\">\n")
		for i, file := range files {
			fmt.Fprintf(&out, "\t\t<file index=\"%032x\" type=\"array\"><filename>%s</filename>"+
				"<content base64=\"1\">%s</content><content_sha1>%s</content_sha1></file>\n", i+1, file.name,
				base64.StdEncoding.EncodeToString([]byte(file.content)), sha1Of(file.content))
		}
		out.WriteString("\t</files_fal>\n")
	}
	out.WriteString("</T3RecordDocument>\n")
	return out.String()
}

// readTest reads an export of a test, with the files it holds by their SHA-1.
func readTest(t *testing.T, xml string) (*Export, map[string]string) {
	t.Helper()
	held := map[string]string{}
	export, err := ReadExport(strings.NewReader(xml), func(sha1 string, content []byte) error {
		held[sha1] = string(content)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return export, held
}

func TestAnExportIsReadWithItsRecordsRelationsAndFiles(t *testing.T) {
	xml := exportXML([]heldFile{{"tomatoes.jpg", "a photo of tomatoes"}},
		row{"pages", 1, []string{"pid", "0", "title", "Garden & Club", "slug", "/"}, nil},
		row{"tt_content", 7, []string{"pid", "1", "CType", "uploads"}, map[string][]Ref{
			"file_collections": {{Table: "sys_file_collection", UID: 2}},
		}},
	)
	export, held := readTest(t, xml)
	if export.Version != "13.4.20" {
		t.Errorf("version %q", export.Version)
	}
	if page := export.Record("pages", 1); page == nil || page.Field("title") != "Garden & Club" || page.Int("pid") != 0 {
		t.Errorf("the page: %+v", page)
	}
	element := export.Record("tt_content", 7)
	if element == nil || len(element.Rels["file_collections"]) != 1 ||
		element.Rels["file_collections"][0] != (Ref{Table: "sys_file_collection", UID: 2}) {
		t.Errorf("the relations of the element: %+v", element)
	}
	sum := sha1Of("a photo of tomatoes")
	if held[sum] != "a photo of tomatoes" || !export.Held[sum] {
		t.Errorf("the file it holds: %v, %v", held, export.Held)
	}
}

func TestAFileThatIsNoExportIsNamed(t *testing.T) {
	for _, content := range []string{"<rss><channel/></rss>", "not XML at all"} {
		if _, err := ReadExport(strings.NewReader(content), nil); !errors.Is(err, ErrNotExport) {
			t.Errorf("%q: %v", content, err)
		}
	}
}

func TestTheConfigurationOfASiteNamesItsAddressAndLanguages(t *testing.T) {
	config, err := ReadSiteConfig("garden", []byte(`base: 'https://garden.example.org/'
rootPageId: 1
languages:
  - title: English
    languageId: 0
    base: /
    locale: en_US.UTF-8
  - title: Deutsch
    languageId: 1
    base: /de/
    locale: de_DE.UTF-8
  - title: Dansk
    languageId: 2
    base: /da/
    hreflang: da-DK
  - title: Français
    languageId: 3
    base: /fr/
    locale: fr_FR.UTF-8
    enabled: false
`))
	if err != nil {
		t.Fatal(err)
	}
	if config.Identifier != "garden" || config.Base != "https://garden.example.org/" || config.Root != 1 {
		t.Errorf("the site: %+v", config)
	}
	var codes []string
	for _, language := range config.Languages {
		codes = append(codes, fmt.Sprintf("%d:%s:%s", language.ID, language.Code, language.Base))
	}
	if got := strings.Join(codes, " "); got != "0:en:/ 1:de:/de/ 2:da:/da/" {
		t.Errorf("the languages (one that is off left out): %s", got)
	}
	if _, err := ReadSiteConfig("other", []byte("imports:\n  - resource: x.yaml\n")); !errors.Is(err, ErrNotSiteConfig) {
		t.Errorf("a config.yaml of something else: %v", err)
	}
}

// An export whose elements go more than 64 deep is refused: a million levels, 6 MB, took 330 MB to read, and with
// twenty million the stack of the server ran out, which ends the process.
func TestAnExportThatGoesTooDeepIsRefused(t *testing.T) {
	deep := `<?xml version="1.0"?><T3RecordDocument><header type="array">` + strings.Repeat("<level>", 1_000_000) +
		strings.Repeat("</level>", 1_000_000) + `</header></T3RecordDocument>`
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err := ReadExport(strings.NewReader(deep), nil)
	runtime.ReadMemStats(&after)
	if !errors.Is(err, errTooDeep) {
		t.Errorf("a million levels: %v", err)
	}
	if megabytes := (after.TotalAlloc - before.TotalAlloc) >> 20; megabytes > 50 {
		t.Errorf("a million levels: %d MB", megabytes)
	}
	nested := strings.Repeat(`<field type="array">`, 60) + strings.Repeat(`</field>`, 60)
	if _, err := ReadExport(strings.NewReader(`<?xml version="1.0"?><T3RecordDocument><header type="array">`+
		nested+`</header></T3RecordDocument>`), nil); err != nil {
		t.Errorf("60 levels: %v", err)
	}
}
