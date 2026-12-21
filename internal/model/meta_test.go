package model

import (
	"errors"
	"reflect"
	"testing"
)

func TestMetaPaths(t *testing.T) {
	if got := MetaFileOf("/sites/blog/media/fest/buehne.jpg"); got != "/sites/blog/media/fest/_meta/buehne.jpg.yaml" {
		t.Errorf("MetaFileOf = %s", got)
	}
	if got := FolderMetaFileOf("/sites/blog/media/fest"); got != "/sites/blog/media/fest/_meta/_folder.yaml" {
		t.Errorf("FolderMetaFileOf = %s", got)
	}
	for _, tc := range []struct {
		path, subject string
		folder, ok    bool
	}{
		{"/sites/blog/media/_meta/logo.png.yaml", "/sites/blog/media/logo.png", false, true},
		{"/sites/blog/media/_meta/_folder.yaml", "/sites/blog/media", true, true},
		{"/sites/blog/_meta/programm.pdf.yml", "/sites/blog/programm.pdf", false, true},
		{"/sites/blog/media/logo.png", "", false, false},
		{"/sites/blog/_meta/sub/x.yaml", "", false, false}, // only directly inside "_meta"
		{"/sites/blog/posts/a.yaml", "", false, false},
	} {
		subject, folder, ok := MetaSubject(tc.path)
		if subject != tc.subject || folder != tc.folder || ok != tc.ok {
			t.Errorf("MetaSubject(%s) = %q %v %v, want %q %v %v", tc.path, subject, folder, ok, tc.subject, tc.folder, tc.ok)
		}
	}
	// The metadata are no model, everything else in YAML is.
	if IsModelFile("/sites/blog/media/_meta/logo.png.yaml") || !IsMetaFile("/sites/blog/media/_meta/logo.png.yaml") {
		t.Error("a metadata file must not count as a model")
	}
	if !IsModelFile("/sites/blog/_site.yaml") || !IsModelFile("/sites/blog/posts/a.yaml") || IsMetaFile("/sites/blog/posts/a.yaml") {
		t.Error("pages and the site settings stay models")
	}
}

func TestParseMeta(t *testing.T) {
	values, err := ParseMeta("/x/_meta/a.jpg.yaml", []byte("tags: [Party, ' Stage ', party, '', 3]\ncredit: ref:/about\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := Tags(values); !reflect.DeepEqual(got, []string{"Party", "Stage"}) {
		t.Errorf("Tags = %v", got)
	}
	if got := MetaRefs(values); !reflect.DeepEqual(got, []string{"/about"}) {
		t.Errorf("MetaRefs = %v", got)
	}
	if values, err := ParseMeta("/x/_meta/a.jpg.yaml", nil); err != nil || len(values) != 0 {
		t.Errorf("an empty file holds no values: %v %v", values, err)
	}
	if _, err := ParseMeta("/x/_meta/a.jpg.yaml", []byte("- a\n- b\n")); !errors.Is(err, ErrInvalid) {
		t.Errorf("a list is no metadata: %v", err)
	}
	tags := []string{"b", "Ä", "a", "C"}
	SortTags(tags)
	if !reflect.DeepEqual(tags, []string{"a", "b", "C", "Ä"}) {
		t.Errorf("SortTags = %v", tags)
	}
}
