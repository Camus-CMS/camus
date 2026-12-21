package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/catalog"
	"github.com/camus-cms/camus/internal/theme"
)

const packageUsage = `Packages of extensions and themes for a catalog (see docs/CATALOG.md)

  camus package keygen [-dir <folder>] <id>
  camus package pack [-o <folder>] [-name <name>] <directory>
  camus package sign -key <id>.key -catalog <name> [-published <time>] <name>-<version>.zip
  camus package attest -key <id>.key -from <folder> [-repository <address>] [-revision <commit>] [-run <address>]
                       [-built <time>] <name>-<version>.zip
  camus package verify -key <id>.pub [-key <id>.pub …] [-builder <id>.pub …] [-from <folder>] <name>-<version>.zip
  camus package withdraw -key <id>.key -reason <text> [-time <time>] [-switch-off] <name>-<version>.zip
  camus package index [-key <id>.pub …] [-builder <id>.pub …] [-o <file>] <folder>

keygen   makes a key of a catalog in -dir (default: the current folder): <id>.key, which signs (keep it secret; only
         its owner may read it), and <id>.pub, which verifies. It prints the public key as a configuration names it.
         An existing key is never overwritten.
pack     packs the extension, theme or language pack in the directory (with extension.yaml, theme.yaml or
         language.yaml at its top) into <name>-<version>.zip in -o (default: the current folder, made if it is not
         there), named like the directory unless -name gives another name (a language pack by the code of its
         language). The package is checked by itself as an upload checks it (not with the sites that would use it),
         its version must be semantic (1.2.0), and hidden files stay out. The same
         files make the same bytes; a ZIP of that name with other content is not overwritten, since other content
         needs another version.
sign     signs a statement about the ZIP for the catalog (its name, such as catalog.camus.io): the name, kind and
         version of the package, the versions of Camus it is for, the size and hash of the ZIP, and when it is
         published (-published, RFC 3339; default now). It writes it with its signature to <zip>.sig. The ID of the
         key is the name of its file.
attest   says where the ZIP was built, signed with the key of a builder (a pipeline): it packs the folder -from, the
         package in a checkout of its repository, again, and only where that gives the ZIP byte for byte does it sign
         the address of the repository (-repository), the commit (-revision, in full), the folder below the top of the
         checkout (where .git is) and the address of the run of the pipeline (-run), built at -built (RFC 3339; default
         now), into <zip>.build. In GitHub Actions and GitLab CI the repository, the commit and the run come from the
         pipeline where the options do not give them.
verify   checks <zip>.sig with the keys given, and that its statement is about the ZIP; and <zip>.build where it is
         there, with the keys of -builder (else with those of -key), which then require it. With -from, it packs that
         folder (the package in a checkout of the commit <zip>.build names) again and compares it with the ZIP.
withdraw withdraws the version of the ZIP (a vulnerability, a broken release) for the reason, at -time (RFC 3339;
         default now): it signs a withdrawal for the catalog its <zip>.sig names, and writes it to <zip>.withdrawn.
         Camus no longer installs that version, and marks it where it is installed. With -switch-off, for code that
         does harm where it runs, Camus also switches the version off where it is installed; a withdrawal without
         it may be made one that switches off (it is replaced), not the other way.
index    makes the index of a catalog (packages.json) from a folder of ZIPs, each with its <zip>.sig and, where
         there is one, its <zip>.build, and the withdrawals (<zip>.withdrawn): every signature must name the same
         catalog and be about its ZIP, and, with -key, check with one of those keys; every build must be about its ZIP,
         and check with a key of -builder (which then requires one for every ZIP), else with one of -key. It writes
         the index to -o (default: packages.json in the folder) and the icon of each package beside the ZIPs; its
         addresses are relative, so any web server can serve the folder.
`

// runPackage runs "camus package …" and returns the exit code (0 ok, 1 error, 2 wrong usage).
func runPackage(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "-help" || args[0] == "help" {
		fmt.Fprint(stdout, packageUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	run, known := map[string]func(*packageCommand) error{
		"keygen":   packageKeygen,
		"pack":     packagePack,
		"sign":     packageSign,
		"attest":   packageAttest,
		"verify":   packageVerify,
		"withdraw": packageWithdraw,
		"index":    packageIndex,
	}[args[0]]
	if !known {
		fmt.Fprintf(stderr, "Unknown command %q.\n\n%s", args[0], packageUsage)
		return 2
	}
	cmd := &packageCommand{flags: flag.NewFlagSet("package "+args[0], flag.ContinueOnError), stdout: stdout}
	cmd.flags.SetOutput(stderr)
	cmd.flags.StringVar(&cmd.dir, "dir", ".", "the folder of the new key (keygen)")
	cmd.flags.StringVar(&cmd.out, "o", "",
		"the folder of the ZIP (pack; default: the current folder), the file of the index (index; default: "+
			"packages.json in the folder)")
	cmd.flags.StringVar(&cmd.name, "name", "", "the name of the package (pack; default: that of the directory)")
	cmd.flags.Var(&cmd.keys, "key", "a key file: <id>.key to sign, <id>.pub to verify (again for more keys)")
	cmd.flags.StringVar(&cmd.catalog, "catalog", "", "the name of the catalog, such as catalog.camus.io (sign)")
	cmd.flags.StringVar(&cmd.published, "published", "", "when the version is published, RFC 3339 (sign; default now)")
	cmd.flags.StringVar(&cmd.reason, "reason", "", "why the version is withdrawn (withdraw)")
	cmd.flags.StringVar(&cmd.at, "time", "", "when the version is withdrawn, RFC 3339 (withdraw; default now)")
	cmd.flags.BoolVar(&cmd.switchOff, "switch-off", false,
		"switch the version off where it is installed, too (withdraw)")
	cmd.flags.StringVar(&cmd.from, "from", "",
		"the folder of the package in a checkout of its repository, packed again (attest, verify)")
	cmd.flags.StringVar(&cmd.repository, "repository", "", "the address of the repository (attest)")
	cmd.flags.StringVar(&cmd.revision, "revision", "", "the commit it was built from, in full (attest)")
	cmd.flags.StringVar(&cmd.run, "run", "", "the address of the run of the pipeline that built it (attest)")
	cmd.flags.StringVar(&cmd.built, "built", "", "when it was built, RFC 3339 (attest; default now)")
	cmd.flags.Var(&cmd.builders, "builder", "a key file <id>.pub of a builder (verify, index; again for more keys)")
	if err := cmd.flags.Parse(args[1:]); err != nil {
		return 2
	}
	if cmd.flags.NArg() != 1 {
		fmt.Fprintf(stderr, "camus package %s needs one argument after its options.\n\n%s", args[0], packageUsage)
		return 2
	}
	cmd.arg = cmd.flags.Arg(0)
	if err := run(cmd); err != nil {
		fmt.Fprintf(stderr, "camus package %s: %v\n", args[0], err)
		return 1
	}
	return 0
}

type packageCommand struct {
	flags                              *flag.FlagSet
	stdout                             io.Writer
	arg                                string // the one argument after the options
	dir, out, name, catalog, published string
	reason, at                         string
	from, repository, revision, run    string
	built                              string
	switchOff                          bool
	keys, builders                     keyFiles
}

// keyFiles are the files the option -key names, as often as it is given.
type keyFiles []string

func (k *keyFiles) String() string     { return strings.Join(*k, ",") }
func (k *keyFiles) Set(v string) error { *k = append(*k, v); return nil }

func packageKeygen(cmd *packageCommand) error {
	key, err := catalog.GenerateKey(cmd.dir, cmd.arg)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.stdout, "Wrote %s (it signs: keep it secret) and %s.\n"+
		"The public key, as a configuration names it:\n  %s: %s\n",
		filepath.Join(cmd.dir, key.ID+".key"), filepath.Join(cmd.dir, key.ID+".pub"), key.ID, key.Encoded())
	return nil
}

func packagePack(cmd *packageCommand) error {
	source, err := filepath.Abs(cmd.arg)
	if err != nil {
		return err
	}
	name := cmd.name
	if name == "" {
		name = filepath.Base(source)
	}
	pkg, data, err := catalog.Pack(context.Background(), os.DirFS(source), name)
	if err != nil {
		return err
	}
	folder := cmd.out
	if folder == "" {
		folder = "."
	}
	out, err := filepath.Abs(filepath.Join(folder, catalog.FileName(pkg.Name, pkg.Version)))
	if err != nil {
		return err
	}
	if strings.HasPrefix(out, source+string(filepath.Separator)) {
		return fmt.Errorf("the ZIP would land in the package itself; give a folder outside it with -o")
	}
	switch existing, err := os.ReadFile(out); {
	case err == nil && bytes.Equal(existing, data):
		fmt.Fprintf(cmd.stdout, "%s is packed already, with the same content.\n", out)
		return nil
	case err == nil:
		return fmt.Errorf("%s exists with other content; other content needs another version", out)
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil { // the folder of the packages, which are published
		return err
	}
	//nolint:gosec // G306: a package, its signature and the index are published
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(cmd.stdout, "Packed the %s %s %s (%d files) into %s: %d bytes.\n",
		pkg.Kind, pkg.Name, pkg.Version, len(pkg.Files), out, len(data))
	return nil
}

func packageSign(cmd *packageCommand) error {
	if len(cmd.keys) != 1 || cmd.catalog == "" {
		return errors.New("sign needs one -key (the file <id>.key) and -catalog")
	}
	if !catalog.ValidCatalog(cmd.catalog) {
		return fmt.Errorf("-catalog %q is no host name in lowercase, such as catalog.camus.io", cmd.catalog)
	}
	published, err := timeOption("-published", cmd.published)
	if err != nil {
		return err
	}
	key, err := catalog.ReadPrivateKey(cmd.keys[0])
	if err != nil {
		return err
	}
	data, err := os.ReadFile(cmd.arg)
	if err != nil {
		return err
	}
	pkg, err := catalog.ReadPackage(context.Background(), cmd.arg, data)
	if err != nil {
		return err
	}
	signature, err := catalog.Sign(catalog.NewStatement(cmd.catalog, pkg, data, published), key)
	if err != nil {
		return err
	}
	out, err := json.MarshalIndent(signature, "", "  ")
	if err != nil {
		return err
	}
	//nolint:gosec // G306, G703: a package, its signature and the index are published; the file the command line names
	if err := os.WriteFile(cmd.arg+".sig", append(out, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(cmd.stdout, "Signed the %s %s %s for %s with the key %s: %s.\n",
		pkg.Kind, pkg.Name, pkg.Version, cmd.catalog, key.ID, cmd.arg+".sig")
	return nil
}

func packageVerify(cmd *packageCommand) error {
	if len(cmd.keys) == 0 {
		return errors.New("verify needs at least one -key (a file <id>.pub)")
	}
	keys, err := publicKeys(cmd.keys)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(cmd.arg)
	if err != nil {
		return err
	}
	var signature catalog.Signature
	if err := readJSONFile(cmd.arg+".sig", &signature); err != nil {
		return err
	}
	if err := signature.Verify(keys); err != nil {
		return err
	}
	pkg, err := catalog.ReadPackage(context.Background(), cmd.arg, data)
	if err != nil {
		return err
	}
	if err := signature.Statement.Matches(pkg, data); err != nil {
		return err
	}
	statement := signature.Statement
	camus := "every version of Camus"
	if statement.Camus != "" {
		camus = "Camus " + statement.Camus
	}
	fmt.Fprintf(cmd.stdout, "Verified: the %s %s %s for %s, of %s, published %s, signed with the key %s.\n",
		statement.Kind, statement.Name, statement.Version, camus, statement.Catalog, statement.Published, signature.Key)
	if err := cmd.verifyBuild(keys, pkg, data); err != nil {
		return err
	}
	if cmd.from != "" {
		if err := samePack(cmd.from, pkg.Name, cmd.arg, data); err != nil {
			return err
		}
		fmt.Fprintf(cmd.stdout, "The ZIP is what %s packs into, byte for byte.\n", cmd.from)
	}
	return nil
}

// verifyBuild checks <zip>.build where it is there, with the keys of -builder, which require it, or else with keys,
// and says where the package was built.
func (cmd *packageCommand) verifyBuild(keys []*catalog.PublicKey, pkg *theme.Package, data []byte) error {
	builders, err := publicKeys(cmd.builders)
	if err != nil {
		return err
	}
	var signed catalog.SignedBuild
	switch err := readJSONFile(cmd.arg+".build", &signed); {
	case errors.Is(err, fs.ErrNotExist) && len(builders) > 0:
		return fmt.Errorf("%s: %w", cmd.arg, catalog.ErrNoBuild)
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	}
	if len(builders) > 0 {
		keys = builders
	}
	if err := signed.Verify(keys); err != nil && len(builders) == 0 {
		return fmt.Errorf("%s.build: %w (the key of its builder goes with -builder)", cmd.arg, err)
	} else if err != nil {
		return fmt.Errorf("%s.build: %w", cmd.arg, err)
	}
	if err := signed.Statement.Matches(pkg, data); err != nil {
		return fmt.Errorf("%s.build: %w", cmd.arg, err)
	}
	fmt.Fprintf(cmd.stdout, "Built %s, attested with the key %s.\n", describeBuild(&signed.Statement), signed.Key)
	return nil
}

// describeBuild says where and when the build was made.
func describeBuild(build *catalog.Build) string {
	out := "from " + build.Repository + " at " + build.Revision
	if build.Path != "" {
		out += ", in " + build.Path
	}
	if build.Run != "" {
		out += ", by " + build.Run
	}
	return out + ", " + build.Built
}

func packageAttest(cmd *packageCommand) error {
	if len(cmd.keys) != 1 || cmd.from == "" {
		return errors.New("attest needs one -key (the file <id>.key of the builder) and -from (the folder of the " +
			"package in a checkout of its repository)")
	}
	built, err := timeOption("-built", cmd.built)
	if err != nil {
		return err
	}
	key, err := catalog.ReadPrivateKey(cmd.keys[0])
	if err != nil {
		return err
	}
	data, err := os.ReadFile(cmd.arg)
	if err != nil {
		return err
	}
	pkg, err := catalog.ReadPackage(context.Background(), cmd.arg, data)
	if err != nil {
		return err
	}
	from, err := filepath.Abs(cmd.from)
	if err != nil {
		return err
	}
	if err := samePack(from, pkg.Name, cmd.arg, data); err != nil {
		return err
	}
	top, err := checkoutTop(from)
	if err != nil {
		return err
	}
	folder, err := filepath.Rel(top, from)
	if err != nil {
		return err
	}
	if folder = filepath.ToSlash(folder); folder == "." {
		folder = ""
	}
	repository, revision, run := pipelineBuild()
	for _, given := range []struct{ option, target *string }{
		{&cmd.repository, &repository}, {&cmd.revision, &revision}, {&cmd.run, &run},
	} {
		if *given.option != "" {
			*given.target = *given.option
		}
	}
	if repository == "" || revision == "" {
		return errors.New("attest needs -repository and -revision outside of GitHub Actions and GitLab CI, " +
			"which give them")
	}
	signed, err := catalog.Attest(catalog.NewBuild(pkg, data, repository, revision, folder, run, built), key)
	if err != nil {
		return err
	}
	out, err := json.MarshalIndent(signed, "", "  ")
	if err != nil {
		return err
	}
	//nolint:gosec // G306, G703: a package, its signature and the index are published; the file the command line names
	if err := os.WriteFile(cmd.arg+".build", append(out, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(cmd.stdout, "Attested that the %s %s %s was built %s, with the key %s: %s.\n",
		pkg.Kind, pkg.Name, pkg.Version, describeBuild(&signed.Statement), key.ID, cmd.arg+".build")
	return nil
}

// samePack says whether packing the folder dir as the package name gives the ZIP of the file, byte for byte: whether
// the ZIP is what the folder holds.
func samePack(dir, name, file string, data []byte) error {
	_, packed, err := catalog.Pack(context.Background(), os.DirFS(dir), name)
	if err != nil {
		return fmt.Errorf("-from: %w", err)
	}
	if !bytes.Equal(packed, data) {
		return fmt.Errorf("packing %s gives another ZIP than %s: the ZIP is not what the folder holds (other files, "+
			"or another version of them)", dir, file)
	}
	return nil
}

// checkoutTop is the top of the checkout of a repository that dir lies in: dir or the nearest folder above it that
// holds .git.
func checkoutTop(dir string) (string, error) {
	for at := dir; ; {
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil {
			return at, nil
		}
		parent := filepath.Dir(at)
		if parent == at {
			return "", fmt.Errorf("-from: %s lies in no checkout of a repository (no .git in it or above it)", dir)
		}
		at = parent
	}
}

// pipelineBuild is what the pipeline the command runs in says of the build: the address of the repository, the commit
// and the address of the run, in GitHub Actions and GitLab CI; empty elsewhere.
func pipelineBuild() (repository, revision, run string) {
	switch {
	case os.Getenv("GITHUB_ACTIONS") == "true":
		server, name := strings.TrimSuffix(os.Getenv("GITHUB_SERVER_URL"), "/"), os.Getenv("GITHUB_REPOSITORY")
		if server != "" && name != "" {
			repository = server + "/" + name
			if id := os.Getenv("GITHUB_RUN_ID"); id != "" {
				run = repository + "/actions/runs/" + id
			}
		}
		return repository, os.Getenv("GITHUB_SHA"), run
	case os.Getenv("GITLAB_CI") == "true":
		return os.Getenv("CI_PROJECT_URL"), os.Getenv("CI_COMMIT_SHA"), os.Getenv("CI_JOB_URL")
	}
	return "", "", ""
}

func packageWithdraw(cmd *packageCommand) error {
	if len(cmd.keys) != 1 || strings.TrimSpace(cmd.reason) == "" {
		return errors.New("withdraw needs one -key (the file <id>.key) and -reason")
	}
	at, err := timeOption("-time", cmd.at)
	if err != nil {
		return err
	}
	key, err := catalog.ReadPrivateKey(cmd.keys[0])
	if err != nil {
		return err
	}
	var signature catalog.Signature
	if err := readJSONFile(cmd.arg+".sig", &signature); err != nil {
		return fmt.Errorf("the withdrawal names the catalog, the name and the version of the signature: %w", err)
	}
	statement := signature.Statement
	if cmd.switchOff && statement.Kind == theme.KindLanguage {
		return errors.New("a language pack holds no code to switch off: withdraw it without -switch-off")
	}
	out := cmd.arg + ".withdrawn"
	var existing catalog.SignedWithdrawal
	if err := readJSONFile(out, &existing); err == nil {
		if !cmd.switchOff || existing.Statement.SwitchOff {
			return fmt.Errorf("%s exists already: the version is withdrawn", out)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	withdrawal, err := catalog.Withdraw(
		catalog.NewWithdrawal(statement.Catalog, statement.Name, statement.Version, cmd.reason, at, cmd.switchOff), key)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(withdrawal, "", "  ")
	if err != nil {
		return err
	}
	//nolint:gosec // G306: a package, its signature and the index are published
	if err := os.WriteFile(out, append(data, '\n'), 0o644); err != nil {
		return err
	}
	switchedOff := ""
	if cmd.switchOff {
		switchedOff = ", switched off where it is installed"
	}
	fmt.Fprintf(cmd.stdout, "Withdrew the %s %s %s of %s%s with the key %s: %s.\n",
		statement.Kind, statement.Name, statement.Version, statement.Catalog, switchedOff, key.ID, out)
	return nil
}

func packageIndex(cmd *packageCommand) error {
	keys, err := publicKeys(cmd.keys)
	if err != nil {
		return err
	}
	builders, err := publicKeys(cmd.builders)
	if err != nil {
		return err
	}
	ix, icons, _, err := catalog.BuildIndex(context.Background(), os.DirFS(cmd.arg),
		catalog.Folder{Keys: keys, Builders: builders})
	if err != nil {
		return err
	}
	out := cmd.out
	if out == "" {
		out = filepath.Join(cmd.arg, "packages.json")
	}
	for name, data := range icons {
		//nolint:gosec // G306: a package, its signature and the index are published
		if err := os.WriteFile(filepath.Join(cmd.arg, name), data, 0o644); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(ix, "", "  ")
	if err != nil {
		return err
	}
	//nolint:gosec // G306: a package, its signature and the index are published
	if err := os.WriteFile(out, append(data, '\n'), 0o644); err != nil {
		return err
	}
	versions, withdrawn, built := 0, 0, 0
	for _, p := range ix.Packages {
		versions, withdrawn = versions+len(p.Versions), withdrawn+len(p.Withdrawn)
		for _, version := range p.Versions {
			if version.Build != nil {
				built++
			}
		}
	}
	checked := "not checked against a key"
	if len(keys) > 0 {
		checked = "checked"
	}
	if built > 0 {
		checked += fmt.Sprintf("; %d versions with their build", built)
	}
	fmt.Fprintf(cmd.stdout, "Wrote the index of %s to %s: %d packages, %d versions, %d withdrawn; the signatures %s.\n",
		ix.Catalog, out, len(ix.Packages), versions, withdrawn, checked)
	return nil
}

// timeOption reads the time of an option (RFC 3339); now when it is not given.
func timeOption(name, value string) (time.Time, error) {
	if value == "" {
		return time.Now(), nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", name, err)
	}
	return t, nil
}

// publicKeys reads the keys that verify from their files (<id>.pub).
func publicKeys(files []string) ([]*catalog.PublicKey, error) {
	var keys []*catalog.PublicKey
	for _, p := range files {
		key, err := catalog.ReadPublicKey(p)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// readJSONFile reads the JSON of the file at path into value, refusing members value does not have.
func readJSONFile(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(value); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
