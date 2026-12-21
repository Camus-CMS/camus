package repotest

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// The rules of CONTRIBUTING.md that neither gofmt and lll nor Prettier check: the prose of the documents and the
// comments of the scripts, styles, templates and YAML files keep to 120 characters a line, the documents escape their
// dollar signs, and the handbook site is what the handbooks make.

const maxLineWidth = 120

// trackedFiles are the files with one of the extensions that Git tracks, as they are in the working tree; not the
// copies of other modules (third_party/) and not the content of the sites, which the editorial UI writes.
func trackedFiles(t *testing.T, extensions ...string) []string {
	t.Helper()
	listed, err := exec.Command("git", "ls-files", "-z").Output()
	if err != nil {
		t.Skipf("not a Git checkout: %v", err)
	}
	var files []string
	for _, name := range strings.Split(strings.TrimSuffix(string(listed), "\x00"), "\x00") {
		if strings.HasPrefix(name, "third_party/") || strings.HasPrefix(name, "content/") {
			continue
		}
		if slices.Contains(extensions, path.Ext(name)) {
			files = append(files, name)
		}
	}
	return files
}

// linesOf are the lines of a tracked file; nil when it was deleted and the deletion is not committed yet.
func linesOf(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(data), "\n")
}

// wordCount is the number of words of a text, split at the spaces outside its code spans: a line of one word (a long
// address, a long code span) cannot be wrapped.
func wordCount(text string) int {
	count, inWord := 0, false
	for i := 0; i < len(text); i++ {
		if text[i] == ' ' {
			inWord = false
			continue
		}
		if !inWord {
			count++
			inWord = true
		}
		if text[i] == '`' {
			run := text[i : i+len(text[i:])-len(strings.TrimLeft(text[i:], "`"))]
			if end := strings.Index(text[i+len(run):], run); end >= 0 {
				i += len(run) + end + len(run) - 1
			} else {
				i += len(run) - 1
			}
		}
	}
	return count
}

var (
	markdownFence   = regexp.MustCompile("^(`{3,}|~{3,})")
	markdownLong    = regexp.MustCompile(`^(\||#|<|!\[|\[[^\]]+\]:\s)`)
	markdownMarkers = regexp.MustCompile(`^((>\s?)+|([-*+]|\d+[.)])\s+)`)
)

// The prose of the Markdown documents is wrapped at 120 characters, at a space outside code spans. Tables, headings,
// code blocks, HTML, lone images and the definitions of links may be longer, and so may a line of one word. The notices
// of the other modules stay as their authors wrote them.
func TestTheDocumentsKeepTo120Characters(t *testing.T) {
	for _, name := range trackedFiles(t, ".md") {
		if name == "THIRD_PARTY_NOTICES.md" {
			continue
		}
		fence := ""
		for index, line := range linesOf(t, name) {
			trimmed := strings.TrimSpace(line)
			if fence != "" {
				if closing := markdownFence.FindString(trimmed); closing != "" && closing[0] == fence[0] &&
					len(closing) >= len(fence) && strings.TrimSpace(trimmed[len(closing):]) == "" {
					fence = ""
				}
				continue
			}
			if fence = markdownFence.FindString(trimmed); fence != "" {
				continue
			}
			width := utf8.RuneCountInString(line)
			if width <= maxLineWidth || markdownLong.MatchString(trimmed) {
				continue
			}
			if wordCount(markdownMarkers.ReplaceAllString(trimmed, "")) > 1 {
				t.Errorf("%s:%d has %d characters: wrap the prose at 120, at a space outside code spans",
					name, index+1, width)
			}
		}
	}
}

// A dollar sign in the prose or a table of a Markdown document is escaped (\$): GitHub, GitLab and many previews read
// the text between two of them as a formula, set in one line without its spaces, which breaks the table it stands in
// ("free below $5 million … from $499"). In code spans and code blocks it stays as it is.
func TestTheDocumentsEscapeTheirDollarSigns(t *testing.T) {
	for _, name := range trackedFiles(t, ".md") {
		if name == "THIRD_PARTY_NOTICES.md" {
			continue
		}
		fence := ""
		for index, line := range linesOf(t, name) {
			trimmed := strings.TrimSpace(line)
			if fence != "" {
				if closing := markdownFence.FindString(trimmed); closing != "" && closing[0] == fence[0] &&
					len(closing) >= len(fence) && strings.TrimSpace(trimmed[len(closing):]) == "" {
					fence = ""
				}
				continue
			}
			if fence = markdownFence.FindString(trimmed); fence != "" {
				continue
			}
			if hasBareDollar(line) {
				t.Errorf("%s:%d has a dollar sign that a renderer reads as the start of a formula: write \\$ outside code",
					name, index+1)
			}
		}
	}
}

// hasBareDollar tells whether a line of Markdown has a dollar sign outside its code spans that no backslash escapes.
func hasBareDollar(line string) bool {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			i++
		case '$':
			return true
		case '`':
			run := line[i : i+len(line[i:])-len(strings.TrimLeft(line[i:], "`"))]
			if end := strings.Index(line[i+len(run):], run); end >= 0 {
				i += len(run) + end + len(run) - 1
			} else {
				i += len(run) - 1
			}
		}
	}
	return false
}

// commentSyntax is how a kind of file writes its comments: openers of comments to the end of the line, pairs of
// openers and closers of block comments, and whether a comment after code may make the line longer (a key of YAML
// with its comment in the column of the others).
type commentSyntax struct {
	lineOpeners []string
	blocks      [][2]string
	afterCode   bool
}

var commentSyntaxes = map[string]commentSyntax{
	".js":  {lineOpeners: []string{"//"}, blocks: [][2]string{{"/*", "*/"}}},
	".mjs": {lineOpeners: []string{"//"}, blocks: [][2]string{{"/*", "*/"}}},
	".css": {blocks: [][2]string{{"/*", "*/"}}},
	".html": {lineOpeners: []string{"//"}, blocks: [][2]string{
		{"{{- /*", "*/ -}}"}, {"{{/*", "*/}}"}, {"<!--", "-->"}, {"/*", "*/"},
	}},
	".gohtml": {lineOpeners: []string{"//"}, blocks: [][2]string{
		{"{{- /*", "*/ -}}"}, {"{{/*", "*/}}"}, {"<!--", "-->"}, {"/*", "*/"},
	}},
	".yaml": {lineOpeners: []string{"#"}, afterCode: true},
	".yml":  {lineOpeners: []string{"#"}, afterCode: true},
}

var (
	// yamlCommentedOut is YAML that is commented out, a key or an item with its comment, or the comment of a key that
	// continues in its column.
	yamlCommentedOut = regexp.MustCompile(`^#\s*(#|(-\s+)?([\w.\-/"']+:(\s|$)|\{))`)
	// commentColumns is a comment laid out in columns, as a table is.
	commentColumns = regexp.MustCompile(`\S {3,}\S`)
)

// The comments of the scripts, styles, templates and YAML files are wrapped at 120 characters, which Prettier does
// not do; a comment after code that makes the line longer goes on a line of its own above it. A comment of one word
// (an address), a comment laid out in columns, and in YAML a key with its comment after it or commented out may be
// longer.
func TestTheCommentsKeepTo120Characters(t *testing.T) {
	var extensions []string
	for extension := range commentSyntaxes {
		extensions = append(extensions, extension)
	}
	for _, name := range trackedFiles(t, extensions...) {
		syntax := commentSyntaxes[path.Ext(name)]
		closer := "" // the closer of the block comment the line is in
		for index, line := range linesOf(t, name) {
			trimmed := strings.TrimSpace(line)
			text, after := syntax.comment(trimmed, &closer)
			width := utf8.RuneCountInString(line)
			switch {
			case width <= maxLineWidth || (text == "" && !after):
			case after && !syntax.afterCode:
				t.Errorf("%s:%d has %d characters: put the comment after the code on a line of its own above it",
					name, index+1, width)
			case after, commentColumns.MatchString(text), syntax.afterCode && yamlCommentedOut.MatchString(trimmed):
			case wordCount(text) > 1:
				t.Errorf("%s:%d has %d characters: wrap the comment at 120", name, index+1, width)
			}
		}
	}
}

// comment is the text of the comment in a line (without its indentation), and whether that comment follows code;
// closer is the closer of the block comment the line is in, which a line begins or ends.
func (syntax commentSyntax) comment(trimmed string, closer *string) (text string, after bool) {
	if *closer != "" {
		if strings.Contains(trimmed, *closer) {
			*closer = ""
		}
		return trimmed, false
	}
	for _, opener := range syntax.lineOpeners {
		if strings.HasPrefix(trimmed, opener) {
			return strings.TrimPrefix(trimmed, opener), false
		}
	}
	for _, block := range syntax.blocks {
		if rest, found := strings.CutPrefix(trimmed, block[0]); found {
			if !strings.Contains(rest, block[1]) {
				*closer = block[1]
			}
			return rest, false
		}
	}
	for _, opener := range syntax.lineOpeners {
		if strings.Contains(trimmed, " "+opener+" ") {
			return "", true
		}
	}
	for _, block := range syntax.blocks {
		if _, rest, found := strings.Cut(trimmed, " "+block[0]); found {
			if !strings.Contains(rest, block[1]) {
				*closer = block[1]
			}
			return "", true
		}
	}
	return "", false
}

// translatedDocuments are the documents in the root that have a German version; every document in docs/ has one.
var translatedDocuments = []string{
	"README.md", "CONTRIBUTING.md", "SECURITY.md", "GOVERNANCE.md", "CODE_OF_CONDUCT.md", "CHANGELOG.md",
}

// Every document has its German version beside it (*.de.md), with as many headings: a section added to one and not
// to the other, or a document without its translation, is what the rule "a document and its German version change
// together" of CLAUDE.md is about.
func TestEveryDocumentHasItsGermanVersion(t *testing.T) {
	documents := slices.Clone(translatedDocuments)
	for _, name := range trackedFiles(t, ".md") {
		if path.Dir(name) == "docs" && !strings.HasSuffix(name, ".de.md") {
			documents = append(documents, name)
		}
	}
	for _, name := range documents {
		german := strings.TrimSuffix(name, ".md") + ".de.md"
		english, translated := headingsOf(t, name), headingsOf(t, german)
		switch {
		case translated == nil:
			t.Errorf("%s has no German version %s", name, german)
		case len(english) != len(translated):
			t.Errorf("%s has %d headings, %s %d: the same sections in both", name, len(english), german,
				len(translated))
		}
	}
}

// headingsOf are the headings of a Markdown document, outside its code blocks; nil when it is not there.
func headingsOf(t *testing.T, name string) []string {
	t.Helper()
	lines := linesOf(t, name)
	if lines == nil {
		return nil
	}
	headings, fence := []string{}, ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if fence = markdownFence.FindString(trimmed); fence != "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			headings = append(headings, line)
		}
	}
	return headings
}

// The site content/sites/handbook is what tools/handbook-site makes from docs/HANDBOOK.md and docs/HANDBOOK.de.md:
// a change to a handbook did not leave it behind. It needs Node.js and the history of the handbooks, whose last
// commit dates the pages.
func TestTheHandbookSiteIsMadeFromTheHandbooks(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node.js")
	}
	shallow, err := exec.Command("git", "rev-parse", "--is-shallow-repository").Output()
	if err != nil || strings.TrimSpace(string(shallow)) != "false" {
		t.Skip("no Git checkout with the history of the handbooks")
	}
	made := t.TempDir()
	if output, err := exec.Command(node, "tools/handbook-site/handbook-site.js", made).CombinedOutput(); err != nil {
		t.Fatalf("tools/handbook-site: %v\n%s", err, output)
	}
	want, have := filesOf(t, made), filesOf(t, "content/sites/handbook")
	for name, data := range want {
		if !bytes.Equal(data, have[name]) {
			t.Errorf("content/sites/handbook/%s is not what the handbooks make: "+
				"node tools/handbook-site/handbook-site.js makes the site anew", name)
		}
	}
	for name := range have {
		if _, ok := want[name]; !ok {
			t.Errorf("content/sites/handbook/%s is not made from the handbooks: "+
				"node tools/handbook-site/handbook-site.js makes the site anew", name)
		}
	}
}

// filesOf are the files below a folder, by their path in it.
func filesOf(t *testing.T, folder string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	tree := os.DirFS(folder)
	err := fs.WalkDir(tree, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files[name], err = fs.ReadFile(tree, name)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
