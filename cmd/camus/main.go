// Command camus is the Camus content management system: the server in its three modes (live, editorial, audit) and the
// subcommands gc, language, package, seed, user and wake (see package app).
package main

import (
	"os"

	"github.com/camus-cms/camus/internal/app"
)

func main() {
	os.Exit(app.Main())
}
