// Package repotest holds the tests of the repository as a whole rather than of one of its packages: the rules of
// CONTRIBUTING.md that neither the linters nor Prettier check (the width of documents and comments, the colors and
// grids of the styles, the screenshots of the handbooks, the skills for agents), the files for the platforms Camus is
// deployed on (the Dockerfile, Azure, Cloud Run, Fly), the catalog and the themes.
package repotest

import (
	"fmt"
	"os"
	"testing"
)

// TestMain runs the tests in the root of the repository, two folders up: they name its files as from there, as git
// ls-files and the scripts they call do.
func TestMain(m *testing.M) {
	if err := os.Chdir("../.."); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
