package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// Folders: creating an empty one (deleting one, with everything in it, is in deletion_api.go).
//
//	POST /_camus/api/folders          {"path": "/sites/blog/guides"}
//	                                  create an empty folder
//
// A folder is not content of its own (publishing leaves empty folders out), so creating one only matters for the
// editor: it is somewhere to put pages and media.

// folderName is what one segment of a new folder may look like: letters, digits, "-" and "_", not starting with a dot;
// one "_" in front makes it a folder of records (see model.IsRecord), but "_meta" is the metadata (validFolderName).
var folderName = regexp.MustCompile(`^_?[A-Za-z0-9][A-Za-z0-9_-]*$`)

// validFolderName says whether a segment may name a new folder (see folderName).
func validFolderName(segment string) bool {
	return folderName.MatchString(segment) && segment != model.MetaDir
}

func (a *API) registerFolders(mux *http.ServeMux) {
	mux.HandleFunc("POST /_camus/api/folders", a.need(RoleEditor, a.createFolder))
}

// folderIn resolves a folder path to the site it lies in, and refuses the site root itself, the metadata and anything
// outside the sites.
func (a *API) folderIn(raw string) (resourcePath string, contentSite *site.Site, err error) {
	resourcePath, err = resource.Clean(raw)
	if err != nil {
		return "", nil, badRequest("invalid path")
	}
	if model.InMeta(resourcePath) {
		return "", nil, errMetadataAlone
	}
	contentSite = a.sites().ForResource(resourcePath)
	if contentSite == nil {
		return "", nil, badRequest("the folder must lie inside a site")
	}
	if resourcePath == contentSite.Root {
		return "", nil, badRequest("the root folder of a site cannot be created or deleted")
	}
	return resourcePath, contentSite, nil
}

func (a *API) createFolder(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	resourcePath, contentSite, err := a.folderIn(in.Path)
	if err == nil {
		if exists, _ := a.Raw.Exists(r.Context(), resourcePath); exists { // a file of that name
			err = resource.ErrExists
		} else if list, listErr := a.Raw.List(r.Context(), resourcePath); listErr == nil && list != nil {
			err = resource.ErrExists // a folder of that name
		}
	}
	if err == nil {
		relative, _ := contentSite.Rel(resourcePath)
		for _, segment := range strings.Split(strings.TrimPrefix(relative, "/"), "/") {
			if !validFolderName(segment) {
				err = badRequest("%q is not a valid folder name: use letters, digits, - and _", segment)
				break
			}
		}
	}
	if err != nil {
		var problem *relocateError
		if errors.As(err, &problem) {
			writeErr(w, problem.Status, problem)
			return
		}
		a.fail(w, r, err)
		return
	}
	if err := a.mayWrite(r.Context(), who, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	maker, ok := a.Raw.(resource.DirMaker)
	if !ok {
		a.fail(w, r, resource.ErrNoEmptyFolders)
		return
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	if err := maker.MakeDir(r.Context(), resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "folder created", "path", resourcePath, "user", who.User)
	relative, _ := contentSite.Rel(resourcePath)
	writeJSON(w, http.StatusCreated, map[string]any{"path": resourcePath, "site": contentSite.Name, "folder": relative})
}
