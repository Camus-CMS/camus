package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/semver"
)

// PackagePage is what a catalog of files shows of a package beside its manifest: <name>.yaml beside its ZIPs (see
// BuildIndex). The catalog site of stage 3 keeps the same on the page of the package.
type PackagePage struct {
	// Pictures are files of the folder, the first the one its card shows (see ImageType).
	Pictures []string `yaml:"pictures"`
	Tags     []string `yaml:"tags"`
	// Page is the address of its page, of https or http.
	Page string `yaml:"page"`
	// Changes say what changed in a version, by its version.
	Changes map[string]string `yaml:"changes"`
}

// imageTypes are the pictures and icons a catalog may show, by the ending of their file.
var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif",
	".avif": "image/avif", ".svg": "image/svg+xml",
}

// ImageType is the media type of a picture by the ending of its name; "" for none a catalog may show.
func ImageType(name string) string { return imageTypes[strings.ToLower(path.Ext(name))] }

// ImageMediaType says whether the media type is one of a picture a catalog may show.
func ImageMediaType(mediaType string) bool {
	for _, known := range imageTypes {
		if mediaType == known {
			return true
		}
	}
	return false
}

// ParsePackagePage reads a page: its pictures must be files of the folder by their name alone, with the ending of a
// picture; its page an address of https or http; its changes name semantic versions.
func ParsePackagePage(data []byte) (*PackagePage, error) {
	var page PackagePage
	if err := yaml.UnmarshalWithOptions(data, &page, yaml.Strict()); err != nil {
		return nil, err
	}
	var problems []string
	for _, picture := range page.Pictures {
		if picture == "" || strings.ContainsAny(picture, `/\`) || strings.HasPrefix(picture, ".") ||
			ImageType(picture) == "" {
			problems = append(problems, fmt.Sprintf("the picture %q is no file of the folder that is a PNG, JPEG, "+
				"WebP, GIF, AVIF or SVG", picture))
		}
	}
	tags := page.Tags[:0]
	for _, tag := range page.Tags {
		if tag = strings.TrimSpace(tag); tag != "" {
			tags = append(tags, tag)
		}
	}
	page.Tags = tags
	if page.Page != "" {
		u, err := url.Parse(page.Page)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			problems = append(problems, fmt.Sprintf("the page %q is no address of https or http", page.Page))
		}
	}
	for version := range page.Changes {
		if _, err := semver.Parse(version); err != nil {
			problems = append(problems, fmt.Sprintf("the changes name %q, which is no semantic version", version))
		}
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	return &page, nil
}
