package objectstore_test

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/objectstore/aztest"
	"github.com/camus-cms/camus/internal/objectstore/gcstest"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
	"github.com/camus-cms/camus/internal/resource"
)

// filesKinds are the buckets the storage of files is tried on: those of the fake services, with parts of 5 bytes, and
// the real services (see services).
func filesKinds(t *testing.T) (map[string]*objectstore.Files, *s3test.Server, *aztest.Server, *gcstest.Server) {
	s3Server, azureServer, gcsServer := s3test.New(t), aztest.New(t), gcstest.New(t)
	s3Server.PageSize, azureServer.PageSize, gcsServer.PageSize = 2, 2, 2
	kinds := map[string]*objectstore.Files{
		"s3":    objectstore.NewFiles(s3Server.Client(t, 5).Bucket("camus", "editorial/workspaces")),
		"azure": objectstore.NewFiles(azureServer.Client(t, 5).Bucket("camus", "editorial/workspaces")),
		"gcs":   objectstore.NewFiles(gcsServer.Client(t, 5).Bucket("camus", "editorial/workspaces")),
	}
	for kind, service := range services(t, 5<<20) {
		kinds[kind] = objectstore.NewFiles(service)
	}
	return kinds, s3Server, azureServer, gcsServer
}

func names(entries []resource.Entry) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir {
			out = append(out, entry.Name+"/")
		} else {
			out = append(out, entry.Name)
		}
	}
	return out
}

// A storage of files in a bucket is one as package resource has them: files under paths, folders while they hold one.
func TestFilesInABucket(t *testing.T) {
	kinds, s3Server, azureServer, gcsServer := filesKinds(t)
	for kind, files := range kinds {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			var _ resource.ReadWriter = files
			if _, err := files.Get(ctx, "/news/a.yaml"); !errors.Is(err, resource.ErrNotFound) {
				t.Fatalf("missing: %v", err)
			}
			for _, p := range []string{"/news/a.yaml", "/news/objects/ab/abc", "/workspace.yaml"} {
				if err := files.Put(ctx, p, []byte("title: "+p)); err != nil {
					t.Fatal(err)
				}
			}
			got, err := files.Get(ctx, "news/../news/a.yaml")
			if err != nil || string(got.Data) != "title: /news/a.yaml" || got.Path != "/news/a.yaml" || got.Version == "" {
				t.Fatalf("get: %+v %v", got, err)
			}
			if ok, err := files.Exists(ctx, "/news/a.yaml"); !ok || err != nil {
				t.Errorf("exists: %v %v", ok, err)
			}
			if ok, _ := files.Exists(ctx, "/news"); ok {
				t.Error("a folder is no file")
			}
			top, err := files.List(ctx, "/")
			if err != nil || !slices.Equal(names(top), []string{"news/", "workspace.yaml"}) {
				t.Errorf("the top: %v %v", names(top), err)
			}
			news, err := files.List(ctx, "/news")
			if err != nil || !slices.Equal(names(news), []string{"a.yaml", "objects/"}) {
				t.Errorf("a folder: %v %v", names(news), err)
			}
			if _, err := files.List(ctx, "/nothing"); !errors.Is(err, resource.ErrNotFound) {
				t.Errorf("a folder that holds nothing: %v", err)
			}
			if stat, err := files.Stat(ctx, "/news/a.yaml"); err != nil || stat.Size != int64(len("title: /news/a.yaml")) {
				t.Errorf("stat: %+v %v", stat, err)
			}
			if err := files.Put(ctx, "/", []byte("x")); err == nil {
				t.Error("the top is no file")
			}

			if err := files.Delete(ctx, "/news/objects/ab/abc"); err != nil {
				t.Fatal(err)
			}
			if err := files.Delete(ctx, "/news/objects/ab/abc"); !errors.Is(err, resource.ErrNotFound) {
				t.Errorf("deleted twice: %v", err)
			}
			if _, err := files.List(ctx, "/news/objects"); !errors.Is(err, resource.ErrNotFound) {
				t.Errorf("the folder is gone with its last file: %v", err)
			}

			// a large file goes up in parts and is read from any position
			content := strings.Repeat("0123456789", 3) + "abcdef"
			if strings.HasSuffix(kind, "service") {
				content = strings.Repeat(content, 200_000) // beyond the 5 MiB of a part
			}
			if err := files.PutStream(ctx, "/news/video.mp4", strings.NewReader(content), ""); err != nil {
				t.Fatal(err)
			}
			file, err := files.Open(ctx, "/news/video.mp4")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if file.Size != int64(len(content)) || file.Version == "" || file.ModTime.IsZero() {
				t.Errorf("the file: %d %q %v", file.Size, file.Version, file.ModTime)
			}
			if _, err := file.Seek(-6, io.SeekEnd); err != nil {
				t.Fatal(err)
			}
			if tail, err := io.ReadAll(file); err != nil || string(tail) != "abcdef" {
				t.Errorf("the tail: %q %v", tail, err)
			}
		})
	}
	if s3Server.Requests("POST") < 2 {
		t.Errorf("the large file went up to S3 in one piece: %d POSTs", s3Server.Requests("POST"))
	}
	if azureServer.Requests("PUT") < 4+8 { // three small files, and the large one in eight blocks and their list
		t.Errorf("the large file went up to Azure in one piece: %d PUTs", azureServer.Requests("PUT"))
	}
	if gcsServer.Requests("POST?uploadType=resumable") != 1 || gcsServer.Requests("PUT") < 8 {
		t.Errorf("the large file went up to Google in one piece: %d PUTs", gcsServer.Requests("PUT"))
	}
}
