package repotest

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Every copy of the checkout into an image sets the modes of its files (--chmod) or gives them to the user of Camus
// (--chown): a copy keeps the modes of the checkout, and a umask of 027 or 077 leaves them to root alone, so that
// Camus, which runs as 65532, could not read its configuration and stopped at its start. The modes let everybody read
// the files and enter the folders, also those the copy makes: an octal mode goes to them too, and 644 made an
// /etc/camus that only root could enter. What the build stages make in /out (the programs) has the modes of the
// build, which runs as root with the umask of the image.
func TestTheImagesReadTheirFilesHoweverTheyWereBuilt(t *testing.T) {
	dockerfile, err := os.ReadFile("Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	building := map[string]bool{}
	stage, built := "", false
	for line := range strings.Lines(strings.ReplaceAll(string(dockerfile), "\\\n", " ")) {
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		switch strings.ToUpper(words[0]) {
		case "FROM":
			// a stage that builds: the first one, named build, and every stage that goes on from one
			base := words[len(words)-1]
			if index := slices.IndexFunc(words, func(word string) bool { return strings.EqualFold(word, "AS") }); index > 0 {
				base = words[index-1]
				stage = words[index+1]
			} else {
				stage = ""
			}
			built = stage == "build" || building[base]
			building[stage] = built
		case "COPY":
			if built {
				continue
			}
			var from string
			var sources []string
			set := false
			for _, word := range words[1 : len(words)-1] {
				switch {
				case strings.HasPrefix(word, "--chmod="):
					set = true
					if mode := strings.TrimPrefix(word, "--chmod="); !readable(mode) {
						t.Errorf("Dockerfile, stage %q: %s: the mode %s keeps others out of the folders it makes; "+
							"u=rwX,go=rX", stage, strings.TrimSpace(line), mode)
					}
				case strings.HasPrefix(word, "--chown="):
					set = true
				case strings.HasPrefix(word, "--from="):
					from = strings.TrimPrefix(word, "--from=")
				case !strings.HasPrefix(word, "--"):
					sources = append(sources, word)
				}
			}
			made := building[from] && !slices.ContainsFunc(sources, func(source string) bool {
				return !strings.HasPrefix(source, "/out/")
			})
			if !set && !made {
				t.Errorf("Dockerfile, stage %q: %s keeps the modes of the checkout; set them (--chmod)",
					stage, strings.TrimSpace(line))
			}
		}
	}
	if len(building) < 3 {
		t.Fatalf("the Dockerfile has %d stages: the test does not read it right", len(building))
	}
}

// readable says whether a mode of --chmod lets everybody read the files and enter the folders: u=rwX,go=rX, or an
// octal one with read and execute for others (755).
func readable(mode string) bool {
	if mode == "u=rwX,go=rX" {
		return true
	}
	octal, err := strconv.ParseUint(mode, 8, 32)
	return err == nil && octal&0o5 == 0o5
}
