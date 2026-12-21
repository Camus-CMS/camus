package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/catalog"
)

// Where a source names the builders of its catalog, Camus offers only a version whose build one of them signed, and
// shows where it was built; installing it keeps the build in package.yaml, which the list of the extensions shows,
// and the audit names the repository, the commit and the key of the builder.
func TestTheBuildOfAVersionFromThePipelineOfItsCatalog(t *testing.T) {
	env := newEnv(t)
	keeper := env.keepSaves()
	keys := t.TempDir()
	signer, err := newKey(keys, "test-2026")
	if err != nil {
		t.Fatal(err)
	}
	builder, err := newKey(keys, "pipeline-2026")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	const (
		repository = "https://git.example.org/packages/tickets"
		revision   = "0123456789abcdef0123456789abcdef01234567"
		run        = "https://git.example.org/packages/tickets/runs/7"
	)
	for _, version := range []string{"1.0.0", "1.1.0"} {
		fsys := fstest.MapFS{}
		for p, content := range tickets(version, nil) {
			fsys[p] = &fstest.MapFile{Data: []byte(content)}
		}
		pkg, data, err := catalog.Pack(context.Background(), fsys, "tickets")
		if err != nil {
			t.Fatal(err)
		}
		signature, err := catalog.Sign(catalog.NewStatement("catalog.example.org", pkg, data, time.Now()), signer.private)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, catalog.FileName(pkg.Name, pkg.Version))
		writeJSON(t, file+".sig", signature)
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if version == "1.0.0" { // built elsewhere: no build
			continue
		}
		build, err := catalog.Attest(catalog.NewBuild(pkg, data, repository, revision, "extensions/tickets", run,
			time.Now()), builder.private)
		if err != nil {
			t.Fatal(err)
		}
		writeJSON(t, file+".build", build)
	}
	env.configure(fmt.Sprintf("catalog:\n  sources:\n    - dir: %s\n      keys: {test-2026: %q}\n"+
		"      builders: {pipeline-2026: %q}\n", dir, signer.public.Encoded(), builder.public.Encoded()))
	editorial := env.handler("editorial")

	var view struct {
		Sources []struct {
			Problems []string `json:"problems"`
			Packages []struct {
				Versions []struct {
					Version string              `json:"version"`
					Build   *catalog.IndexBuild `json:"build"`
				} `json:"versions"`
			} `json:"packages"`
		} `json:"sources"`
	}
	w := do(editorial, "GET", "/_camus/api/catalog", asAdmin)
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || len(view.Sources) != 1 {
		t.Fatalf("the catalog: %d %s", w.Code, w.Body)
	}
	source := view.Sources[0]
	if len(source.Packages) != 1 || len(source.Packages[0].Versions) != 1 {
		t.Fatalf("only the version with its build is offered: %+v", source)
	}
	offered := source.Packages[0].Versions[0]
	if offered.Version != "1.1.0" || offered.Build == nil || offered.Build.Repository != repository ||
		offered.Build.Revision != revision || offered.Build.Path != "extensions/tickets" || offered.Build.Run != run ||
		offered.Build.Key != "pipeline-2026" {
		t.Errorf("the build of 1.1.0: %+v", offered)
	}
	if len(source.Problems) != 1 || !strings.Contains(source.Problems[0], "tickets-1.0.0.zip: no build that a builder") {
		t.Errorf("why 1.0.0 is not offered: %v", source.Problems)
	}
	if w := do(editorial, "POST", "/_camus/api/catalog/install",
		fmt.Sprintf(`{"source":%q,"name":"tickets","version":"1.0.0"}`, dir), asAdmin); w.Code == 201 {
		t.Errorf("a version without its build is not installed: %d %s", w.Code, w.Body)
	}

	if w := do(editorial, "POST", "/_camus/api/catalog/install", fmt.Sprintf(`{"source":%q,"name":"tickets"}`, dir),
		asAdmin); w.Code != 201 {
		t.Fatalf("install: %d %s", w.Code, w.Body)
	}
	provenance := env.read("extensions/tickets/package.yaml")
	read, err := catalog.ParseProvenance([]byte(provenance))
	if err != nil || read.Build == nil {
		t.Fatalf("package.yaml keeps the build: %v\n%s", err, provenance)
	}
	again := read.Build.Signed(read.Name, read.Kind, read.Version, read.SHA256)
	if err := again.Verify([]*catalog.PublicKey{builder.public}); err != nil {
		t.Errorf("the build checks again from package.yaml: %v", err)
	}
	if list := do(editorial, "GET", "/_camus/api/extensions", asEditor).Body.String(); !strings.Contains(list,
		`"repository":"`+repository+`"`) {
		t.Errorf("the list of the extensions shows where it was built: %s", list)
	}
	events := keeper.Find(audit.ActionPackageInstall)
	if len(events) != 1 || events[0].Details["repository"] != repository || events[0].Details["revision"] != revision ||
		events[0].Details["builder"] != "pipeline-2026" {
		t.Errorf("the audit of the installation: %+v", events)
	}
}

// testKey is a key of a catalog or a builder.
type testKey struct {
	private *catalog.PrivateKey
	public  *catalog.PublicKey
}

// newKey makes a key in dir.
func newKey(dir, id string) (*testKey, error) {
	public, err := catalog.GenerateKey(dir, id)
	if err != nil {
		return nil, err
	}
	private, err := catalog.ReadPrivateKey(filepath.Join(dir, id+".key"))
	if err != nil {
		return nil, err
	}
	return &testKey{private: private, public: public}, nil
}

// writeJSON writes value as JSON into the file.
func writeJSON(t *testing.T, file string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
}
