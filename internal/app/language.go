package app

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/camus-cms/camus/internal/langpack"
)

const languageUsage = `Language packs: Camus in another language (see internal/langpack)

  camus language template [-o <file>] <code>
  camus language check <folder>

template writes a pack to translate Camus into the language <code> ("fr", "pt-BR") as a ZIP to -o (default:
         <code>.zip in the current folder): the folder <code> with language.yaml to complete, a file for each part of
         the texts with every text of Camus, the English and the German one above each, and formats.yaml as English
         writes dates and times, to adapt. For a language Camus has, the translations it has are filled in. An existing
         file is not overwritten.
check    reads the pack in <folder> (language.yaml at its top) as Camus reads it: it names what is wrong (a text that
         loses a placeholder, forms without "other", formats that are incomplete) and says how much of each part the
         pack translates. The exit code is 1 where something is wrong.
`

// runLanguage runs "camus language …" and returns the exit code (0 ok, 1 error, 2 wrong usage).
func runLanguage(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "-help" || args[0] == "help" {
		fmt.Fprint(stdout, languageUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	flags := flag.NewFlagSet("language "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, languageUsage) }
	out := flags.String("o", "", "the file of the template (default: <code>.zip)")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return 2
	}
	var err error
	switch args[0] {
	case "template":
		err = languageTemplate(flags.Arg(0), *out, stdout)
	case "check":
		var ok bool
		if ok, err = languageCheck(flags.Arg(0), stdout); err == nil && !ok {
			return 1
		}
	default:
		flags.Usage()
		return 2
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// languageTemplate writes the template of a pack for code to out.
func languageTemplate(code, out string, stdout io.Writer) error {
	data, err := langpack.Builtin().Template(code)
	if err != nil {
		return err
	}
	if out == "" {
		out = code + ".zip"
	}
	//nolint:gosec // G302, G703: a template to hand on; the file the command line names
	file, err := os.OpenFile(filepath.Clean(out), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: the template of a pack for %s\n", out, code)
	return nil
}

// languageCheck reads the pack in dir and says what is wrong with it and how much it translates; false: something is
// wrong.
func languageCheck(dir string, stdout io.Writer) (bool, error) {
	pack, err := langpack.Load(os.DirFS(dir))
	if err != nil {
		return false, err
	}
	fmt.Fprintf(stdout, "%s (%s)\n", pack.Info.Name, pack.Info.Code)
	coverage := langpack.CoverageOf(pack)
	for _, part := range langpack.Parts {
		fmt.Fprintf(stdout, "  %-15s %4d of %4d texts\n", part.File(), coverage[part][0], coverage[part][1])
	}
	formats := "its own"
	if pack.Formats == nil {
		formats = "none: those of its base language, or English"
	}
	fmt.Fprintf(stdout, "  %-15s %s\n", langpack.FormatsFile, formats)
	for _, problem := range pack.Problems {
		fmt.Fprintln(stdout, "problem:", problem)
	}
	return len(pack.Problems) == 0, nil
}
