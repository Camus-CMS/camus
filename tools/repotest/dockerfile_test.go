package repotest

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Every file of the checkout in an image is one that everybody may read, or belongs to the user of Camus (--chown): a
// copy keeps the modes of the checkout, and a umask of 027 or 077 leaves them to root alone, so that Camus, which runs
// as 65532, could not read its configuration and stopped at its start. So the stage build sets the modes (RUN chmod -R
// u=rwX,go=rX), and the images copy from there. A copy that sets them itself (--chmod) needs an octal mode that lets
// everybody read the files and enter the folders, also those the copy makes (644 made an /etc/camus that only root
// could enter): an older Docker, such as that of Cloud Build, knows no others and made 000 of u=rwX,go=rX, without a
// word. What the build stages make in /out (the programs) has the modes of the build, which runs as root with the
// umask of the image.
func TestTheImagesReadTheirFilesHoweverTheyWereBuilt(t *testing.T) {
	dockerfile, err := os.ReadFile("Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	building := map[string]bool{}
	var opened []string // the paths of the checkout that the stage build lets everybody read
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
		case "RUN":
			if built && len(words) > 4 && slices.Equal(words[1:4], []string{"chmod", "-R", "u=rwX,go=rX"}) {
				for _, path := range words[4:] {
					opened = append(opened, "/src/"+path)
				}
			}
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
						t.Errorf("Dockerfile, stage %q: %s: the mode %s is not octal, or keeps others out of the "+
							"files or the folders; set the modes in the stage build", stage, strings.TrimSpace(line), mode)
					}
				case strings.HasPrefix(word, "--chown="):
					set = true
				case strings.HasPrefix(word, "--from="):
					from = strings.TrimPrefix(word, "--from=")
				case !strings.HasPrefix(word, "--"):
					sources = append(sources, word)
				}
			}
			readableThere := building[from] && !slices.ContainsFunc(sources, func(source string) bool {
				return !strings.HasPrefix(source, "/out/") && !slices.ContainsFunc(opened, func(path string) bool {
					return source == path || strings.HasPrefix(source, path+"/")
				})
			})
			if !set && !readableThere {
				t.Errorf("Dockerfile, stage %q: %s keeps the modes of the checkout; set them in the stage build "+
					"(RUN chmod -R u=rwX,go=rX) and copy from there", stage, strings.TrimSpace(line))
			}
		}
	}
	if len(building) < 3 {
		t.Fatalf("the Dockerfile has %d stages: the test does not read it right", len(building))
	}
}

// readable says whether a mode of --chmod is octal and lets everybody read the files and enter the folders (755).
func readable(mode string) bool {
	octal, err := strconv.ParseUint(mode, 8, 32)
	return err == nil && octal&0o5 == 0o5
}
