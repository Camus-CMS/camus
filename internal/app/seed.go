package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/server"
)

const seedUsage = `Seeding an empty working tree

  camus seed [-config <file>] <folder>

Copies the folders of <folder> into the working tree of the configuration of an editorial server (-config, env
CAMUS_CONFIG): <folder>/sites into the mount /sites, <folder>/themes into the mount /themes and so on, each with what
lies below it, into every mount that holds no file yet, whether it lies in a directory, a database or a bucket. A mount
that holds a file is left as it is, so a second run changes nothing; a file that another run wrote meanwhile stays (two
replicas may seed at once). Hidden files (.name) are no content and stay behind. The Helm chart seeds a working tree in
a bucket so, with the themes and the extensions of the content image.
`

// runSeed runs "camus seed …" and returns the exit code (0 ok, 1 error, 2 wrong usage).
func runSeed(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("seed", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, seedUsage) }
	configPath := os.Getenv("CAMUS_CONFIG")
	if configPath == "" {
		configPath = "camus.yaml"
	}
	flags.StringVar(&configPath, "config", configPath, "the configuration of the editorial server")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return 2
	}
	cfg, err := config.Load(configPath, config.ModeEditorial)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ctx := context.Background()
	tree, err := server.WorkingTree(ctx, cfg)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := seed(ctx, tree, mountPaths(cfg), flags.Arg(0), stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// seedAtStart fills the mounts that hold no file yet from the folder of seed (config.Config.Seed) before the editorial
// server starts, as camus seed does, and logs what it did: an image that brings themes and extensions needs no step of
// its own for them then.
func seedAtStart(ctx context.Context, cfg *config.Config, log *slog.Logger) error {
	//nolint:gosec // G703: the folder the configuration names
	if info, err := os.Stat(cfg.Seed); err != nil || !info.IsDir() {
		return fmt.Errorf("seed: %s is no folder", cfg.Seed)
	}
	ctx, cancel := context.WithCancel(ctx) // what the working tree starts for itself ends with the seeding
	defer cancel()
	tree, err := server.WorkingTree(ctx, cfg)
	if err != nil {
		return err
	}
	var report strings.Builder
	if err := seed(ctx, tree, mountPaths(cfg), cfg.Seed, &report); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	for line := range strings.Lines(report.String()) {
		log.Info("seed: " + strings.TrimSpace(line))
	}
	return nil
}

// mountPaths are the paths of the mounts of cfg, "/themes".
func mountPaths(cfg *config.Config) []string {
	var mounts []string
	for _, mount := range cfg.Mounts {
		mounts = append(mounts, "/"+strings.Trim(mount.Path, "/"))
	}
	return mounts
}

// seed copies the folders of dir into the mounts of tree that hold no file yet (see seedUsage), and says what it did.
func seed(ctx context.Context, tree *resource.VFS, mounts []string, dir string, out io.Writer) error {
	for _, mount := range mounts {
		source := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(mount, "/")))
		//nolint:gosec // G703: below the folder the command line or the configuration names
		if info, err := os.Stat(source); err != nil || !info.IsDir() {
			continue // nothing for it
		}
		// what lies in a mount below it is that mount's
		beside := func(resourcePath string) bool {
			for _, other := range mounts {
				if other != mount && (mount == "/" || strings.HasPrefix(other, mount+"/")) &&
					(resourcePath == other || strings.HasPrefix(resourcePath, other+"/")) {
					return true
				}
			}
			return false
		}
		empty, err := holdsNoFile(ctx, tree, mount, beside)
		if err != nil {
			return fmt.Errorf("%s: %w", mount, err)
		}
		if !empty {
			fmt.Fprintf(out, "%s holds content already: left as it is\n", mount)
			continue
		}
		copied, kept, err := seedMount(ctx, tree, mount, source, beside)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s: %d files copied", mount, copied)
		if kept > 0 {
			fmt.Fprintf(out, ", %d written meanwhile by another", kept)
		}
		fmt.Fprintln(out)
	}
	return nil
}

// seedMount copies what lies below source into the mount at mount, but for hidden names and what beside says lies in
// another mount: copied files, and kept those another run wrote meanwhile.
func seedMount(
	ctx context.Context, tree *resource.VFS, mount, source string, beside func(resourcePath string) bool,
) (copied, kept int, err error) {
	root, err := os.OpenRoot(source)
	if err != nil {
		return 0, 0, err
	}
	defer root.Close()
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := path.Join(mount, name)
		hidden := name != "." && strings.HasPrefix(entry.Name(), ".")
		switch {
		case entry.IsDir() && (hidden || beside(target)):
			return fs.SkipDir
		case entry.IsDir() || hidden || !entry.Type().IsRegular():
			return nil
		}
		file, err := root.Open(name)
		if err != nil {
			return err
		}
		defer file.Close()
		err = resource.PutStream(ctx, tree, target, file, "")
		if errors.Is(err, resource.ErrChanged) { // written meanwhile, by another run
			kept++
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", target, err)
		}
		copied++
		return nil
	})
	return copied, kept, err
}

// errFound stops a walk at the first file.
var errFound = errors.New("a file")

// holdsNoFile says whether the mount at mountPath holds no file, apart from what beside says lies in another mount.
func holdsNoFile(
	ctx context.Context, tree *resource.VFS, mountPath string, beside func(resourcePath string) bool,
) (bool, error) {
	err := resource.WalkFiles(ctx, tree, mountPath, func(resourcePath string) error {
		if beside(resourcePath) {
			return nil
		}
		return errFound
	})
	if errors.Is(err, errFound) {
		return false, nil
	}
	return err == nil, err
}
