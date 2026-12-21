package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

// unsignedZip packs the package as it lies in an unsigned folder: its ZIP alone.
func unsignedZip(t *testing.T, fsys fstest.MapFS, name string) (string, []byte) {
	t.Helper()
	pkg, data, err := Pack(context.Background(), fsys, name)
	if err != nil {
		t.Fatal(err)
	}
	return FileName(pkg.Name, pkg.Version), data
}

// A folder of ZIPs without signatures is a catalog for the development of packages: Camus makes the statements from
// the ZIPs, for the catalog localhost, and ignores signatures and withdrawals. The page of a package gives its
// pictures, tags, page and changes; what cannot be read is left out of a lenient folder, with the reason.
func TestAnUnsignedFolderIsACatalogForDevelopment(t *testing.T) {
	ctx := context.Background()
	private, _ := testKey(t, "camus-2026")
	signed := &folder{t: t, key: private, catalog: "catalog.example.org", files: fstest.MapFS{}}
	signed.add(clubVersion("1.1.0"), "club")
	signed.withdraw("club", "1.1.0", "broken")
	files := signed.files
	name, zip := unsignedZip(t, clubVersion("1.2.0"), "club")
	files[name] = &fstest.MapFile{Data: zip, ModTime: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)}
	name, zip = unsignedZip(t, paper(), "paper")
	files[name] = &fstest.MapFile{Data: zip}
	files["club.yaml"] = &fstest.MapFile{Data: []byte("pictures: [club-jobs.webp, club-map.png]\n" +
		"tags: [association, \" events \"]\npage: https://example.org/club\nchanges:\n  1.2.0: Jobs by place.\n")}
	files["club-jobs.webp"] = &fstest.MapFile{Data: []byte("RIFF")}
	files["club-map.png"] = &fstest.MapFile{Data: []byte("PNG")}

	ix, icons, problems, err := BuildIndex(ctx, files, Folder{Unsigned: true})
	if err != nil || len(problems) != 0 {
		t.Fatal(err, problems)
	}
	if ix.Catalog != UnsignedCatalog || len(ix.Packages) != 2 {
		t.Fatalf("the index: %+v", ix)
	}
	club := ix.Packages[0]
	if len(club.Versions) != 2 || club.Versions[0].Version != "1.2.0" || club.Versions[0].Key != "" ||
		club.Versions[0].Signature != "" || club.Versions[0].Published != "2026-12-04T09:30:00Z" ||
		len(club.Withdrawn) != 0 {
		t.Errorf("the versions without signatures, none withdrawn: %+v %+v", club.Versions, club.Withdrawn)
	}
	if strings.Join(club.Pictures, ",") != "club-jobs.webp,club-map.png" || strings.Join(club.Tags, ",") != "association,events" ||
		club.Page != "https://example.org/club" || club.Versions[0].Changes != "Jobs by place." || club.Versions[1].Changes != "" {
		t.Errorf("the page of club: %+v", club)
	}
	if club.Icon != "club-1.2.0-icon.svg" || string(icons[club.Icon]) != "<svg/>" {
		t.Errorf("the icon: %q", club.Icon)
	}
	statement := club.Signed(ix.Catalog, &club.Versions[0]).Statement
	if err := statement.Check(); err != nil {
		t.Errorf("the statement Camus makes is one: %v", err)
	}

	// A folder that is not lenient fails on what cannot be read; a lenient one leaves it out and says why.
	broken := fstest.MapFS{}
	for name, file := range files {
		broken[name] = file
	}
	broken["tickets-1.0.0.zip"] = &fstest.MapFile{Data: []byte("no ZIP")}
	broken["notes.yaml"] = &fstest.MapFile{Data: []byte("tags: [x]\n")}
	broken["paper.yaml"] = &fstest.MapFile{Data: []byte("pictures: [../secret.png, shot.exe]\npage: ftp://x\n")}
	if _, _, _, err := BuildIndex(ctx, broken, Folder{Unsigned: true}); err == nil {
		t.Error("a folder that is not lenient: the index was made")
	}
	ix, _, problems, err = BuildIndex(ctx, broken, Folder{Unsigned: true, Lenient: true})
	if err != nil || len(ix.Packages) != 2 || len(problems) != 3 ||
		!strings.Contains(strings.Join(problems, "\n"), "notes.yaml is the page of notes") ||
		!strings.Contains(strings.Join(problems, "\n"), `the picture "../secret.png"`) {
		t.Errorf("a lenient folder: %v %v", problems, err)
	}
	if paperPkg := ix.Package("paper"); len(paperPkg.Pictures) != 0 {
		t.Errorf("a page that cannot be read gives nothing: %+v", paperPkg)
	}
	missing := fstest.MapFS{"club.yaml": files["club.yaml"]}
	for name, file := range files {
		if name != "club-map.png" {
			missing[name] = file
		}
	}
	if _, _, _, err := BuildIndex(ctx, missing, Folder{Unsigned: true}); err == nil ||
		!strings.Contains(err.Error(), "club-map.png is not in the folder") {
		t.Errorf("a picture that is missing: %v", err)
	}
	if ix, _, _, err := BuildIndex(ctx, fstest.MapFS{}, Folder{Lenient: true}); err != nil || len(ix.Packages) != 0 {
		t.Errorf("an empty folder is an empty catalog: %v", err)
	}
}

// writeFolder writes the files into a new folder on the disk.
func writeFolder(t *testing.T, files fstest.MapFS) string {
	t.Helper()
	dir := t.TempDir()
	for name, file := range files {
		if err := os.WriteFile(filepath.Join(dir, name), file.Data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A folder of this machine is a source: its index is made anew whenever its files change, its ZIPs are read from it
// and checked like those of a catalog on the internet, and its pictures and icons come from it.
func TestAFolderIsASourceOfItsOwn(t *testing.T) {
	ctx := context.Background()
	name, zip := unsignedZip(t, clubVersion("1.2.0"), "club")
	dir := writeFolder(t, fstest.MapFS{
		name:             {Data: zip},
		"club.yaml":      {Data: []byte("pictures: [club-jobs.webp]\n")},
		"club-jobs.webp": {Data: []byte("RIFF-jobs")},
		"secret.webp":    {Data: []byte("not offered")},
	})
	client := NewClient([]Source{{Dir: dir, Unsigned: true}})
	source := client.Source(dir)
	if source == nil || source.Address() != dir {
		t.Fatal("the source by its folder")
	}
	offer := client.Offer(ctx, source, time.Minute)
	if offer.Err != nil || offer.Index.Catalog != UnsignedCatalog || len(offer.Index.Packages) != 1 {
		t.Fatalf("the offer: %+v", offer)
	}
	if again := client.Offer(ctx, source, 0); again != offer {
		t.Error("an unchanged folder: the index was made again")
	}
	name2, zip2 := unsignedZip(t, clubVersion("1.3.0"), "club")
	if err := os.WriteFile(filepath.Join(dir, name2), zip2, 0o644); err != nil {
		t.Fatal(err)
	}
	offer = client.Offer(ctx, source, time.Minute)
	if club := offer.Index.Package("club"); len(club.Versions) != 2 || club.Versions[0].Version != "1.3.0" {
		t.Fatalf("a new ZIP is offered at once: %+v", offer.Index)
	}

	club := offer.Index.Package("club")
	if data, err := client.Download(ctx, source, &club.Versions[0]); err != nil || string(data) != string(zip2) {
		t.Errorf("the ZIP from the folder: %v", err)
	}
	changed := club.Versions[1]
	changed.SHA256 = strings.Repeat("0", 64)
	if _, err := client.Download(ctx, source, &changed); !errors.Is(err, ErrUntrusted) {
		t.Errorf("a ZIP other than the one in the index: %v", err)
	}
	escape := club.Versions[1]
	escape.URL = "../" + filepath.Base(dir) + "/" + name
	if _, err := client.Download(ctx, source, &escape); err == nil {
		t.Error("a file outside the folder")
	}

	if data, contentType, err := client.Image(ctx, source, "club-1.3.0-icon.svg"); err != nil ||
		string(data) != "<svg/>" || contentType != "image/svg+xml" {
		t.Errorf("the icon: %q %s %v", data, contentType, err)
	}
	if data, contentType, err := client.Image(ctx, source, "club-jobs.webp"); err != nil ||
		string(data) != "RIFF-jobs" || contentType != "image/webp" {
		t.Errorf("a picture: %q %s %v", data, contentType, err)
	}
	for _, address := range []string{"secret.webp", name, "../x.webp"} {
		if _, _, err := client.Image(ctx, source, address); !errors.Is(err, ErrNotOffered) {
			t.Errorf("%s: %v", address, err)
		}
	}

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if gone := client.Offer(ctx, source, 0); gone.Err == nil || gone.Index == nil || len(gone.Index.Packages) != 1 {
		t.Errorf("a folder that is gone keeps what it offered, and says why: %+v", gone)
	}
}

// The pictures and icons of a catalog on the internet are fetched by the server, only where its index names them,
// only pictures, and kept for a while.
func TestThePicturesOfACatalogAreFetchedAndKept(t *testing.T) {
	ctx := context.Background()
	private, public := testKey(t, "camus-2026")
	f := &folder{t: t, key: private, catalog: "catalog.example.org", files: fstest.MapFS{}}
	f.add(clubVersion("1.2.0"), "club")
	ix, _, _, err := BuildIndex(ctx, f.files, Folder{})
	if err != nil {
		t.Fatal(err)
	}
	ix.Packages[0].Pictures = []string{"shots/jobs", "shots/page.html", "shots/big.png"}
	index := marshal(t, ix)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/packages.json":
			_, _ = w.Write(index)
		case "/shots/jobs":
			requests.Add(1)
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write([]byte("RIFF"))
		case "/shots/page.html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<script>"))
		case "/shots/big.png":
			_, _ = w.Write(make([]byte, maxImageSize+1))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client := NewClient([]Source{{URL: srv.URL + "/packages.json", Keys: []*PublicKey{public}}})
	source := &client.Sources[0]
	for range 2 {
		if data, contentType, err := client.Image(ctx, source, srv.URL+"/shots/jobs"); err != nil ||
			string(data) != "RIFF" || contentType != "image/webp" {
			t.Errorf("a picture: %q %s %v", data, contentType, err)
		}
	}
	if requests.Load() != 1 {
		t.Errorf("the picture is kept: %d requests", requests.Load())
	}
	if _, _, err := client.Image(ctx, source, srv.URL+"/shots/page.html"); err == nil {
		t.Error("a page that is no picture")
	}
	if _, _, err := client.Image(ctx, source, srv.URL+"/shots/big.png"); err == nil {
		t.Error("a picture too large")
	}
	if _, _, err := client.Image(ctx, source, srv.URL+"/packages.json"); !errors.Is(err, ErrNotOffered) {
		t.Errorf("an address the index does not name as a picture: %v", err)
	}
}

// A catalog reaches a private address only at the host of its index, which the administrator named: a picture or a
// package that its index places at another host of a private network is not fetched, nor one it redirects to there.
func TestACatalogReachesNoPrivateHostButItsOwn(t *testing.T) {
	ctx := context.Background()
	private, public := testKey(t, "camus-2026")
	var reached atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("PNG"))
	}))
	defer elsewhere.Close()
	f := &folder{t: t, key: private, catalog: "catalog.example.org", files: fstest.MapFS{}}
	f.add(clubVersion("1.2.0"), "club")
	ix, _, _, err := BuildIndex(ctx, f.files, Folder{})
	if err != nil {
		t.Fatal(err)
	}
	ix.Packages[0].Pictures = []string{"shots/own.png", elsewhere.URL + "/shot.png", "shots/away.png"}
	index := marshal(t, ix)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/packages.json":
			_, _ = w.Write(index)
		case "/shots/own.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("PNG"))
		case "/shots/away.png":
			http.Redirect(w, r, elsewhere.URL+"/shot.png", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client := NewClient([]Source{{URL: srv.URL + "/packages.json", Keys: []*PublicKey{public}}})
	source := &client.Sources[0]
	if data, _, err := client.Image(ctx, source, srv.URL+"/shots/own.png"); err != nil || string(data) != "PNG" {
		t.Errorf("a picture at the host of the index: %q %v", data, err)
	}
	for _, address := range []string{elsewhere.URL + "/shot.png", srv.URL + "/shots/away.png"} {
		if _, _, err := client.Image(ctx, source, address); err == nil {
			t.Errorf("%s was fetched", address)
		}
	}
	sum := sha256.Sum256([]byte("PNG"))
	version := &IndexVersion{URL: elsewhere.URL + "/club.zip", Size: 3, SHA256: hex.EncodeToString(sum[:])}
	if _, err := client.Download(ctx, source, version); err == nil {
		t.Error("a package at another host of a private network was fetched")
	}
	if reached.Load() != 0 {
		t.Errorf("the other host was reached %d times", reached.Load())
	}
}
