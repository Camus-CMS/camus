package repotest

import (
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// screenshotRef is an image of a document, ![its description](its file), with the two as its groups.
var screenshotRef = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)\)`)

// The handbooks show the screenshots tools/handbook-shots makes, each in its own language: every image a handbook names
// is there, in docs/images/<its language>, with a description for those who do not see it; both handbooks show the
// same ones in the same order; and no screenshot lies there that neither shows, left from a view taken out.
func TestTheHandbooksShowTheirScreenshots(t *testing.T) {
	handbooks := map[string]string{"en": "docs/HANDBOOK.md", "de": "docs/HANDBOOK.de.md"}
	shown := map[string][]string{}
	for lang, file := range handbooks {
		for index, line := range linesOf(t, file) {
			for _, match := range screenshotRef.FindAllStringSubmatch(line, -1) {
				description, image := match[1], match[2]
				if !strings.HasPrefix(image, "images/"+lang+"/") {
					t.Errorf("%s:%d shows %s, which is not in docs/images/%s", file, index+1, image, lang)
				}
				if _, err := os.Stat(path.Join("docs", image)); err != nil {
					t.Errorf("%s:%d shows %s, which is not there: npm run shots in tools/handbook-shots makes it",
						file, index+1, image)
				}
				if len(strings.Fields(description)) < 5 {
					t.Errorf("%s:%d shows %s without a description of what it shows", file, index+1, image)
				}
				shown[lang] = append(shown[lang], path.Base(image))
			}
		}
		entries, err := os.ReadDir(path.Join("docs", "images", lang))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if !slices.Contains(shown[lang], entry.Name()) {
				t.Errorf("docs/images/%s/%s is shown by no handbook: take it out of tools/handbook-shots and delete it",
					lang, entry.Name())
			}
		}
	}
	if !slices.Equal(shown["en"], shown["de"]) {
		t.Errorf("the handbooks show other screenshots:\n  en: %v\n  de: %v", shown["en"], shown["de"])
	}
}

// The READMEs show the screenshots of docs/readme that tools/handbook-shots makes, rather than ones taken by hand,
// which no longer show the UI once it changed: every image a README names is there and is a file of the tool, with a
// description, which may run over two lines; both show the same ones in the same order; and none lies there that
// neither shows.
func TestTheReadmesShowTheirScreenshots(t *testing.T) {
	tool, err := os.ReadFile("tools/handbook-shots/handbook-shots.js")
	if err != nil {
		t.Fatal(err)
	}
	shown := map[string][]string{}
	for _, file := range []string{"README.md", "README.de.md"} {
		text := strings.Join(linesOf(t, file), "\n")
		for _, match := range screenshotRef.FindAllStringSubmatch(text, -1) {
			description, image := match[1], match[2]
			if !strings.HasPrefix(image, "docs/readme/") {
				t.Errorf("%s shows %s, which is not in docs/readme", file, image)
			}
			if _, err := os.Stat(image); err != nil {
				t.Errorf("%s shows %s, which is not there: npm run shots -- readme in tools/handbook-shots makes it",
					file, image)
			}
			if !strings.Contains(string(tool), "'"+image+"'") {
				t.Errorf("%s shows %s, which tools/handbook-shots does not make: add it to its SHOTS", file, image)
			}
			if len(strings.Fields(description)) < 5 {
				t.Errorf("%s shows %s without a description of what it shows", file, image)
			}
			shown[file] = append(shown[file], image)
		}
	}
	if !slices.Equal(shown["README.md"], shown["README.de.md"]) {
		t.Errorf("the READMEs show other screenshots:\n  en: %v\n  de: %v", shown["README.md"], shown["README.de.md"])
	}
	entries, err := os.ReadDir(path.Join("docs", "readme"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !slices.Contains(shown["README.md"], path.Join("docs", "readme", entry.Name())) {
			t.Errorf("docs/readme/%s is shown by no README: take it out of tools/handbook-shots and delete it",
				entry.Name())
		}
	}
}
