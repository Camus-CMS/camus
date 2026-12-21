package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/camus-cms/camus/internal/buildinfo"
	"github.com/camus-cms/camus/internal/semver"
	"github.com/camus-cms/camus/internal/theme"
)

// testKey makes a key that signs and the key that verifies it.
func testKey(t *testing.T, id string) (*PrivateKey, *PublicKey) {
	t.Helper()
	dir := t.TempDir()
	public, err := GenerateKey(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	private, err := ReadPrivateKey(dir + "/" + id + ".key")
	if err != nil {
		t.Fatal(err)
	}
	return private, public
}

// folder is the folder of a catalog: the ZIPs of the packages with their signatures.
type folder struct {
	t       *testing.T
	key     *PrivateKey
	catalog string
	files   fstest.MapFS
}

// add packs the package, signs it and puts both into the folder; it returns the ZIP.
func (f *folder) add(fsys fstest.MapFS, name string) []byte {
	f.t.Helper()
	pkg, data, err := Pack(context.Background(), fsys, name)
	if err != nil {
		f.t.Fatal(err)
	}
	signature, err := Sign(NewStatement(f.catalog, pkg, data, time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)), f.key)
	if err != nil {
		f.t.Fatal(err)
	}
	file := FileName(pkg.Name, pkg.Version)
	f.files[file] = &fstest.MapFile{Data: data}
	f.files[file+".sig"] = &fstest.MapFile{Data: marshal(f.t, signature)}
	return data
}

// withdraw withdraws a version in the folder.
func (f *folder) withdraw(name, version, reason string) {
	f.t.Helper()
	f.withdrawAs(name, version, reason, false)
}

// withdrawAs withdraws a version in the folder, switching it off where it is installed with switchOff.
func (f *folder) withdrawAs(name, version, reason string, switchOff bool) {
	f.t.Helper()
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	signed, err := Withdraw(NewWithdrawal(f.catalog, name, version, reason, at, switchOff), f.key)
	if err != nil {
		f.t.Fatal(err)
	}
	f.files[FileName(name, version)+".withdrawn"] = &fstest.MapFile{Data: marshal(f.t, signed)}
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// clubVersion is the extension club in a version.
func clubVersion(version string) fstest.MapFS {
	files := club()
	files["extension.yaml"] = &fstest.MapFile{Data: []byte("title: Club\nversion: " + version +
		"\ndescription: For a club.\nlicense: MIT\ncamus: \">=1.4, <2\"\nicon: icon.svg\n")}
	files["types.yaml"] = &fstest.MapFile{Data: []byte("types:\n  job:\n    title: Job offer\n    fields:\n" +
		"      - {name: location, label: Place, type: text}\ntranslations:\n  de:\n    Club: Verein\n" +
		"    For a club.: Für einen Verein.\n    Place: Ort\n")}
	return files
}

// paper is a theme alone.
func paper() fstest.MapFS {
	return fstest.MapFS{
		"theme.yaml":                         {Data: []byte("title: Paper\nversion: 2.0.0\n")},
		"templates/default.full.gohtml":      {Data: []byte("{{ .Model.Title }}")},
		"assets/css/paper.css":               {Data: []byte("body{}")},
		"templates/partials/footer.gohtml":   {Data: []byte("<footer></footer>")},
		"templates/partials/.hidden.gohtml":  {Data: []byte("x")},
		"templates/partials/unused.gohtml.x": {Data: []byte("x")},
	}
}

func TestAWithdrawalIsSignedLikeAStatement(t *testing.T) {
	private, public := testKey(t, "camus-2026")
	withdrawal := NewWithdrawal("catalog.camus.io", "club", "1.1.0", ` A naïve check of the "sign-in" \ CVE-2026-1 `,
		time.Date(2026, 12, 2, 10, 0, 0, 7, time.FixedZone("CET", 3600)), false)
	got, err := withdrawal.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"catalog":"catalog.camus.io","name":"club","reason":"A naïve check of the \"sign-in\" \\ CVE-2026-1",` +
		`"time":"2026-12-02T09:00:00Z","type":"camus.package.withdrawn/v1","version":"1.1.0"}`
	if string(got) != want {
		t.Errorf("canonical:\n%s\nwant\n%s", got, want)
	}
	signed, err := Withdraw(withdrawal, private)
	if err != nil {
		t.Fatal(err)
	}
	if err := signed.Verify([]*PublicKey{public}); err != nil {
		t.Errorf("verify: %v", err)
	}
	forged := *signed
	forged.Statement.Version = "1.2.0"
	if err := forged.Verify([]*PublicKey{public}); !errors.Is(err, ErrUntrusted) {
		t.Errorf("another version: %v", err)
	}
	// a withdrawal that switches the version off signs that too, and a plain one cannot be made one
	switchOff := withdrawal
	switchOff.SwitchOff = true
	if got, _ := switchOff.Canonical(); !strings.Contains(string(got), `"switch_off":true`) {
		t.Errorf("a switch-off, canonical: %s", got)
	}
	escalated := *signed
	escalated.Statement.SwitchOff = true
	if err := escalated.Verify([]*PublicKey{public}); !errors.Is(err, ErrUntrusted) {
		t.Errorf("a plain withdrawal made one that switches off: %v", err)
	}
	for problem, change := range map[string]func(*Withdrawal){
		"no reason":          func(w *Withdrawal) { w.Reason = " " },
		"a control in it":    func(w *Withdrawal) { w.Reason = "a\nb" },
		"a line separator":   func(w *Withdrawal) { w.Reason = "a b" },
		"a reason too long":  func(w *Withdrawal) { w.Reason = strings.Repeat("x", maxReason+1) },
		"a version":          func(w *Withdrawal) { w.Version = "1.1" },
		"a time with a zone": func(w *Withdrawal) { w.Time = "2026-12-02T10:00:00+01:00" },
	} {
		bad := withdrawal
		change(&bad)
		if _, err := Withdraw(bad, private); err == nil {
			t.Errorf("%s: the withdrawal was signed", problem)
		}
	}
}

// A withdrawal that switches a version off says so in the index, under its signature: an index that drops the switch
// loses the withdrawal.
func TestTheIndexCarriesASwitchOff(t *testing.T) {
	private, public := testKey(t, "camus-2026")
	signed := &folder{t: t, key: private, catalog: "catalog.example.org", files: fstest.MapFS{}}
	signed.add(clubVersion("1.1.0"), "club")
	signed.add(clubVersion("1.2.0"), "club")
	signed.withdrawAs("club", "1.2.0", "steals passwords", true)
	ix, _, _, err := BuildIndex(context.Background(), signed.files, Folder{Keys: []*PublicKey{public}})
	if err != nil {
		t.Fatal(err)
	}
	verified, problems := ix.Verify([]*PublicKey{public}, nil)
	if w := verified.Packages[0].Withdrawal("1.2.0"); len(problems) != 0 || w == nil || !w.SwitchOff {
		t.Fatalf("the switch-off: %v %+v", problems, w)
	}
	ix.Packages[0].Withdrawn[0].SwitchOff = false
	if verified, problems := ix.Verify([]*PublicKey{public}, nil); len(problems) != 1 ||
		verified.Packages[0].Withdrawal("1.2.0") != nil {
		t.Errorf("the switch dropped: %v", problems)
	}
}

func TestAFolderOfPackagesMakesTheIndexOfItsCatalog(t *testing.T) {
	ctx := context.Background()
	private, public := testKey(t, "camus-2026")
	_, stranger := testKey(t, "other")
	signed := &folder{t: t, key: private, catalog: "catalog.example.org", files: fstest.MapFS{}}
	signed.add(clubVersion("1.1.0"), "club")
	signed.add(clubVersion("1.2.0"), "club")
	signed.add(clubVersion("1.10.0"), "club")
	signed.add(paper(), "paper")
	signed.withdraw("club", "1.10.0", "broken")
	signed.files["notes.txt"] = &fstest.MapFile{Data: []byte("not part of it")}

	ix, icons, problems, err := BuildIndex(ctx, signed.files, Folder{Keys: []*PublicKey{public}})
	if err != nil {
		t.Fatal(err)
	}
	if ix.Format != IndexFormat || ix.Catalog != "catalog.example.org" || len(ix.Packages) != 2 || problems != nil {
		t.Fatalf("the index: %+v", ix)
	}
	club, thin := ix.Packages[0], ix.Packages[1]
	if club.Name != "club" || club.Kind != theme.KindExtension || len(club.Versions) != 2 ||
		club.Versions[0].Version != "1.2.0" || club.Versions[1].Version != "1.1.0" || club.Versions[0].URL != "club-1.2.0.zip" {
		t.Errorf("the versions of club, the newest first, without the one withdrawn: %+v", club.Versions)
	}
	if len(club.Withdrawn) != 1 || club.Withdrawn[0].Version != "1.10.0" || club.Withdrawn[0].Reason != "broken" {
		t.Errorf("the withdrawal: %+v", club.Withdrawn)
	}
	if club.Title != "Club" || club.Description != "For a club." || club.License != "MIT" ||
		club.Translations["de"]["Club"] != "Verein" || club.Translations["de"]["For a club."] != "Für einen Verein." ||
		club.Translations["de"]["Place"] != "" {
		t.Errorf("the texts of club come from its newest version offered, with their translations only: %+v", club)
	}
	if club.Icon != "club-1.2.0-icon.svg" || string(icons["club-1.2.0-icon.svg"]) != "<svg/>" || len(icons) != 1 {
		t.Errorf("the icon: %q %v", club.Icon, icons)
	}
	if thin.Kind != theme.KindTheme || thin.Title != "Paper" || len(thin.Versions) != 1 || thin.Withdrawn == nil || len(thin.Withdrawn) != 0 {
		t.Errorf("paper: %+v", thin)
	}

	// What the keys vouch for: everything here, and nothing that another key signed.
	verified, problems := ix.Verify([]*PublicKey{public}, nil)
	if len(problems) != 0 || len(verified.Packages[0].Versions) != 2 || len(verified.Packages[0].Withdrawn) != 1 {
		t.Errorf("verified: %v %+v", problems, verified.Packages[0])
	}
	if verified, problems := ix.Verify([]*PublicKey{stranger}, nil); len(problems) != 4 || len(verified.Packages[0].Versions) != 0 {
		t.Errorf("another key: %v", problems)
	}
	// A version or a withdrawal whose fields were changed after it was signed is left out.
	ix.Packages[0].Versions[0].SHA256 = strings.Repeat("0", 64)
	ix.Packages[0].Withdrawn[0].Reason = "nothing"
	ix.Packages[1].Kind = theme.KindExtension
	verified, problems = ix.Verify([]*PublicKey{public}, nil)
	if len(problems) != 3 || len(verified.Packages[0].Versions) != 1 || len(verified.Packages[0].Withdrawn) != 0 ||
		len(verified.Packages[1].Versions) != 0 {
		t.Errorf("a changed index: %v", problems)
	}

	for problem, change := range map[string]func(fstest.MapFS){
		"a ZIP without a signature": func(m fstest.MapFS) { delete(m, "paper-2.0.0.zip.sig") },
		"another catalog": func(m fstest.MapFS) {
			other := &folder{t: t, key: private, catalog: "other.example.org", files: m}
			other.add(paper(), "paper")
		},
		"a signature of another ZIP": func(m fstest.MapFS) { m["paper-2.0.0.zip.sig"] = m["club-1.2.0.zip.sig"] },
		"a withdrawal under another name": func(m fstest.MapFS) {
			m["club-1.2.0.zip.withdrawn"] = m["club-1.10.0.zip.withdrawn"]
		},
	} {
		m := fstest.MapFS{}
		for name, file := range signed.files {
			m[name] = file
		}
		change(m)
		if _, _, _, err := BuildIndex(ctx, m, Folder{}); err == nil {
			t.Errorf("%s: the index was made", problem)
		}
	}
	if _, _, _, err := BuildIndex(ctx, signed.files, Folder{Keys: []*PublicKey{stranger}}); !errors.Is(err, ErrUntrusted) {
		t.Errorf("signatures another key does not check: %v", err)
	}
}

func TestTheClientTakesWhatTheKeysOfItsCatalogVouchFor(t *testing.T) {
	ctx := context.Background()
	private, public := testKey(t, "camus-2026")
	f := &folder{t: t, key: private, catalog: "catalog.example.org", files: fstest.MapFS{}}
	zip := f.add(clubVersion("1.2.0"), "club")
	f.add(paper(), "paper")
	ix, _, _, err := BuildIndex(ctx, f.files, Folder{})
	if err != nil {
		t.Fatal(err)
	}
	ix.Packages[1].Pictures = []string{"shots/one.webp", "javascript:alert(1)"}
	index := marshal(t, ix)

	var indexRequests, notModified atomic.Int32
	var agent atomic.Value
	served := map[string][]byte{"/files/club-1.2.0.zip": zip}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent.Store(r.Header.Get("User-Agent"))
		if r.URL.Path == "/files/packages.json" {
			indexRequests.Add(1)
			if r.Header.Get("If-None-Match") == `"v1"` {
				notModified.Add(1)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"v1"`)
			_, _ = w.Write(index)
			return
		}
		if data, ok := served[r.URL.Path]; ok {
			_, _ = w.Write(data)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	source := Source{URL: srv.URL + "/files/packages.json", Keys: []*PublicKey{public}}
	client := &Client{Sources: []Source{source}, Camus: "1.5.0"}
	if client.Source(source.URL) == nil || client.Source(srv.URL) != nil {
		t.Error("the sources by their address")
	}
	offer := client.Offer(ctx, &client.Sources[0], time.Minute)
	if offer.Err != nil || offer.Index == nil || len(offer.Index.Packages) != 2 {
		t.Fatalf("the offer: %+v", offer)
	}
	if agent.Load() != "Camus/1.5.0" {
		t.Errorf("the User-Agent: %v", agent.Load())
	}
	clubPkg, paperPkg := offer.Index.Package("club"), offer.Index.Package("paper")
	if clubPkg.Versions[0].URL != srv.URL+"/files/club-1.2.0.zip" || clubPkg.Icon != srv.URL+"/files/club-1.2.0-icon.svg" {
		t.Errorf("the addresses are made absolute: %s %s", clubPkg.Versions[0].URL, clubPkg.Icon)
	}
	if len(paperPkg.Pictures) != 1 || paperPkg.Pictures[0] != srv.URL+"/files/shots/one.webp" {
		t.Errorf("only pictures of http and https: %v", paperPkg.Pictures)
	}

	// Within maxAge the offer is kept; after it, the catalog is asked whether its index changed.
	client.Offer(ctx, &client.Sources[0], time.Minute)
	if indexRequests.Load() != 1 {
		t.Errorf("within maxAge: %d requests", indexRequests.Load())
	}
	if again := client.Offer(ctx, &client.Sources[0], 0); again.Err != nil || again.Index == nil || notModified.Load() != 1 {
		t.Errorf("unchanged: %v %d", again.Err, notModified.Load())
	}

	data, err := client.Download(ctx, &client.Sources[0], &clubPkg.Versions[0])
	if err != nil || string(data) != string(zip) {
		t.Errorf("download: %v", err)
	}
	if _, err := client.Download(ctx, &client.Sources[0], &paperPkg.Versions[0]); err == nil {
		t.Error("a ZIP the catalog does not serve")
	}
	served["/files/paper-2.0.0.zip"] = append(append([]byte{}, zip...), 'x')
	if _, err := client.Download(ctx, &client.Sources[0], &paperPkg.Versions[0]); !errors.Is(err, ErrUntrusted) {
		t.Errorf("another file than the one signed: %v", err)
	}

	// A catalog that cannot be reached keeps what it offered before, and says why it is not fresh.
	srv.Close()
	stale := client.Offer(ctx, &client.Sources[0], 0)
	if stale.Err == nil || stale.Index == nil || len(stale.Index.Packages) != 2 {
		t.Errorf("unreachable: %+v", stale)
	}
}

func TestTheProvenanceOfAPackageSaysWhatWasChangedSince(t *testing.T) {
	ctx := context.Background()
	private, public := testKey(t, "camus-2026")
	pkg, data, err := Pack(ctx, clubVersion("1.2.0"), "club")
	if err != nil {
		t.Fatal(err)
	}
	signed, err := Sign(NewStatement("catalog.example.org", pkg, data, time.Now()), private)
	if err != nil {
		t.Fatal(err)
	}
	p := NewProvenance("https://catalog.example.org/packages.json", signed, nil, pkg.Files, "alice",
		time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	out, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), "# Camus wrote this file") || !strings.Contains(string(out), "installed_by: alice") {
		t.Errorf("package.yaml:\n%s", out)
	}
	read, err := ParseProvenance(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := read.Signed().Verify([]*PublicKey{public}); err != nil {
		t.Errorf("the signature checks again from package.yaml: %v", err)
	}
	if changed := read.Changed(pkg.Files); len(changed) != 0 {
		t.Errorf("nothing changed: %v", changed)
	}
	files := map[string][]byte{}
	for name, content := range pkg.Files {
		files[name] = content
	}
	files["templates/job.full.gohtml"] = []byte("changed")
	files["templates/new.gohtml"] = []byte("added")
	delete(files, "icon.svg")
	if changed := read.Changed(files); strings.Join(changed, ",") != "icon.svg,templates/job.full.gohtml,templates/new.gohtml" {
		t.Errorf("changed: %v", changed)
	}
	if _, err := ParseProvenance([]byte("catalog: catalog.example.org\nname: club\n")); err == nil {
		t.Error("a provenance without version and files")
	}
	if _, err := ParseProvenance(append(out, "extra: 1\n"...)); err == nil {
		t.Error("a member it does not know")
	}
}

func TestWhetherAPackageSuitsThisCamus(t *testing.T) {
	for _, tc := range []struct {
		camus, version string
		suits, checked bool
	}{
		{"", "", true, true},
		{"", "1.0.0", true, true},
		{">=1.4, <2", "1.5.0", true, true},
		{">=1.4, <2", "2.0.0", false, true},
		{">=1.4", "", true, false},
	} {
		if suits, checked := Suits(tc.camus, tc.version); suits != tc.suits || checked != tc.checked {
			t.Errorf("%q for %q: %v %v", tc.camus, tc.version, suits, checked)
		}
	}
	if _, err := semver.Parse(buildinfo.Release); err != nil || NewClient(nil).Camus != buildinfo.Release {
		t.Errorf("the version of Camus is a semantic version, and the client's: %v", err)
	}
}
