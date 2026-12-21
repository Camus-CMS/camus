// Package gcstest is a Google Cloud Storage service in memory for the tests: the requests of the JSON API Camus makes
// (multipart and resumable uploads with the conditions of generations, downloads of ranges and of a generation, the
// metadata of an object and its changes, lists with and without a delimiter, the bucket), with a bearer token but
// without checking it, or without one as an emulator (Anonymous). It keeps the retentions of objects in buckets that
// allow them, of which a locked one can only be lengthened, and their temporary holds, and counts the requests.
package gcstest

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/camus-cms/camus/internal/objectstore"
)

// Server is the service of a test.
type Server struct {
	*httptest.Server
	// Now is the clock of the server (the time an object was updated, the end of a retention); tests move it to age
	// the objects.
	Now func() time.Time
	// PageSize is how many entries a list returns at most (default 1000).
	PageSize int
	// Anonymous: requests without a bearer token are answered, as an emulator does (STORAGE_EMULATOR_HOST).
	Anonymous bool

	mu         sync.Mutex
	objects    map[string]*object  // bucket/name → object
	sessions   map[string]*session // the resumable uploads by their ID
	retention  map[string]bool     // the buckets with object retention
	requests   map[string]int      // method (and method?uploadType=…) → count
	generation int64
}

type object struct {
	data       []byte
	generation int64
	updated    time.Time
	metadata   map[string]string
	until      time.Time // the end of its retention; zero: none
	mode       string    // the mode of the retention (Locked, Unlocked)
	held       bool      // it has a temporary hold
}

// session is a resumable upload: what goes up, under which conditions, and what came so far.
type session struct {
	bucket, name string
	query        url.Values
	data         []byte
}

// New starts a server that ends with the test.
func New(tb testing.TB) *Server {
	server := &Server{
		Now: time.Now, PageSize: 1000, objects: map[string]*object{}, sessions: map[string]*session{},
		retention: map[string]bool{}, requests: map[string]int{},
	}
	server.Server = httptest.NewServer(http.HandlerFunc(server.serve))
	tb.Cleanup(server.Close)
	return server
}

// Options are the options of a client of the server.
func (s *Server) Options() objectstore.GCSOptions {
	return objectstore.GCSOptions{
		Endpoint: s.URL, TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test"}),
	}
}

// Client connects to the server; partSize > 0 sets the size of the chunks of a large object.
func (s *Server) Client(tb testing.TB, partSize int64) *objectstore.GCSClient {
	options := s.Options()
	options.PartSize = partSize
	client, err := objectstore.NewGCSClient(tb.Context(), options)
	if err != nil {
		tb.Fatal(err)
	}
	return client
}

// Requests is how many requests of the method (GET, POST, PUT, PATCH, DELETE) the server answered;
// "POST?uploadType=resumable" counts those of a kind (the sessions of large objects), "GET?alt=media" the downloads
// and "GET?metadata" the other reads.
func (s *Server) Requests(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[method]
}

// Names are the names of the objects of the bucket, sorted.
func (s *Server) Names(bucket string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var names []string
	for full := range s.objects {
		if name, ok := strings.CutPrefix(full, bucket+"/"); ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// Object is the content of an object (nil: none).
func (s *Server) Object(bucket, name string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.objects[bucket+"/"+name]; found != nil {
		return found.data
	}
	return nil
}

// SetObject writes an object anew behind the back of its clients (by whoever else can write the bucket, say): with a
// new generation, as every write.
func (s *Server) SetObject(bucket, name string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.objects[bucket+"/"+name]; found != nil {
		s.generation++
		found.data, found.generation = data, s.generation
	}
}

// SetModTime changes when an object was updated.
func (s *Server) SetModTime(bucket, name string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.objects[bucket+"/"+name]; found != nil {
		found.updated = at.UTC()
	}
}

// EnableObjectRetention gives the bucket object retention, so that its objects may carry a retention of their own.
func (s *Server) EnableObjectRetention(bucket string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retention[bucket] = true
}

// RetainedUntil is the end of the retention of an object and its mode (zero and "": none).
func (s *Server) RetainedUntil(bucket, name string) (time.Time, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.objects[bucket+"/"+name]; found != nil {
		return found.until, found.mode
	}
	return time.Time{}, ""
}

// Held reports whether an object has a temporary hold.
func (s *Server) Held(bucket, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.objects[bucket+"/"+name]
	return found != nil && found.held
}

// route is what a request names: whether it is an upload, the bucket, whether it is about its objects, and the name
// of one.
type route struct {
	upload, objects bool
	bucket, name    string
}

// routeOf reads the path of a request: /storage/v1/b/BUCKET[/o[/NAME]], /upload/storage/v1/b/BUCKET/o.
func routeOf(r *http.Request) (route, bool) {
	path := r.URL.EscapedPath()
	var found route
	path, found.upload = strings.CutPrefix(path, "/upload")
	rest, ok := strings.CutPrefix(path, "/storage/v1/b/")
	if !ok {
		return found, false
	}
	segments := strings.SplitN(rest, "/", 3)
	var err error
	if found.bucket, err = url.PathUnescape(segments[0]); err != nil || found.bucket == "" {
		return found, false
	}
	if len(segments) > 1 {
		found.objects = segments[1] == "o"
		if !found.objects {
			return found, false
		}
	}
	if len(segments) > 2 {
		if found.name, err = url.PathUnescape(segments[2]); err != nil {
			return found, false
		}
	}
	return found, true
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	query := r.URL.Query()
	s.requests[r.Method]++
	switch kind := query.Get("uploadType"); {
	case kind != "":
		s.requests[r.Method+"?uploadType="+kind]++
	case r.Method == http.MethodGet && query.Get("alt") == "media":
		s.requests["GET?alt=media"]++
	case r.Method == http.MethodGet:
		s.requests["GET?metadata"]++
	}
	if !s.Anonymous && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		fail(w, http.StatusUnauthorized, "required", "Anonymous caller does not have access.")
		return
	}
	found, ok := routeOf(r)
	switch {
	case !ok:
		fail(w, http.StatusNotFound, "notFound", "Not Found")
	case found.upload && r.Method == http.MethodPost && query.Get("uploadType") == "multipart":
		s.multipart(w, r, found.bucket)
	case found.upload && r.Method == http.MethodPost && query.Get("uploadType") == "resumable":
		s.begin(w, r, found.bucket)
	case found.upload && r.Method == http.MethodPut && query.Get("upload_id") != "":
		s.chunk(w, r, query.Get("upload_id"))
	case found.upload:
		fail(w, http.StatusBadRequest, "invalid", "Upload type not supported.")
	case !found.objects && r.Method == http.MethodGet:
		s.bucketResource(w, found.bucket)
	case found.objects && found.name == "" && r.Method == http.MethodGet:
		s.list(w, found.bucket, query)
	case found.name == "":
		fail(w, http.StatusNotImplemented, "notImplemented", "Not implemented.")
	case r.Method == http.MethodGet:
		s.get(w, r, found.bucket, found.name)
	case r.Method == http.MethodPatch:
		s.patch(w, r, found.bucket, found.name)
	case r.Method == http.MethodDelete:
		s.delete(w, found.bucket, found.name)
	default:
		fail(w, http.StatusNotImplemented, "notImplemented", "Not implemented.")
	}
}

// retained says whether the retention of the object forbids changing or removing it now.
func (s *Server) retained(there *object) bool {
	return there != nil && there.until.After(s.Now())
}

// heldFails answers when the object has a temporary hold, which forbids replacing or removing it.
func heldFails(w http.ResponseWriter, there *object) bool {
	if there != nil && there.held {
		fail(w, http.StatusForbidden, "forbidden", "Object is under active Temporary hold and cannot be deleted, "+
			"overwritten or archived until hold is removed.")
		return true
	}
	return false
}

// conditionFails answers when the conditions of a write (ifGenerationMatch) do not hold for the object there is (or
// none), or when its retention forbids the write.
func (s *Server) conditionFails(w http.ResponseWriter, query url.Values, there *object) bool {
	if match := query.Get("ifGenerationMatch"); match != "" {
		generation := int64(0)
		if there != nil {
			generation = there.generation
		}
		if match != strconv.FormatInt(generation, 10) {
			fail(w, http.StatusPreconditionFailed, "conditionNotMet", "At least one of the pre-conditions you "+
				"specified did not hold.")
			return true
		}
	}
	if s.retained(there) {
		fail(w, http.StatusForbidden, "retentionPolicyNotMet", "The object is under retention and cannot be replaced "+
			"or deleted until the date and time indicated.")
		return true
	}
	return heldFails(w, there)
}

// metadataOf is the metadata of an upload, as far as the server reads it.
type metadataOf struct {
	Name      string            `json:"name"`
	MD5Hash   string            `json:"md5Hash"`
	Metadata  map[string]string `json:"metadata"`
	Retention *struct {
		Mode            string `json:"mode"`
		RetainUntilTime string `json:"retainUntilTime"`
	} `json:"retention"`
	TemporaryHold bool `json:"temporaryHold"`
}

// multipart takes an object in one request: its metadata, then its content.
func (s *Server) multipart(w http.ResponseWriter, r *http.Request, bucket string) {
	kind, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/related" {
		fail(w, http.StatusBadRequest, "invalid", "Not a multipart upload.")
		return
	}
	parts := multipart.NewReader(r.Body, params["boundary"])
	var metadata metadataOf
	var data []byte
	for i := range 2 {
		part, err := parts.NextPart()
		if err == nil && i == 0 {
			err = json.NewDecoder(part).Decode(&metadata)
		} else if err == nil {
			data, err = io.ReadAll(part)
		}
		if err != nil {
			fail(w, http.StatusBadRequest, "invalid", "The multipart upload cannot be read.")
			return
		}
	}
	if metadata.MD5Hash != "" {
		sum := md5.Sum(data)
		if metadata.MD5Hash != base64.StdEncoding.EncodeToString(sum[:]) {
			fail(w, http.StatusBadRequest, "invalid", "Provided MD5 hash does not match calculated MD5 hash.")
			return
		}
	}
	s.store(w, bucket, metadata, r.URL.Query(), data)
}

// store writes an object in place of any there was, if the conditions of query hold, with the retention of metadata.
func (s *Server) store(w http.ResponseWriter, bucket string, metadata metadataOf, query url.Values, data []byte) {
	if metadata.Name == "" {
		fail(w, http.StatusBadRequest, "required", "Required")
		return
	}
	full := bucket + "/" + metadata.Name
	if s.conditionFails(w, query, s.objects[full]) {
		return
	}
	stored := &object{data: data, updated: s.Now().UTC(), metadata: metadata.Metadata, held: metadata.TemporaryHold}
	if metadata.Retention != nil {
		until, err := time.Parse(time.RFC3339Nano, metadata.Retention.RetainUntilTime)
		switch {
		case !s.retention[bucket]:
			fail(w, http.StatusBadRequest, "invalid", "Object retention is not enabled on the bucket.")
			return
		case err != nil || metadata.Retention.Mode != "Locked" && metadata.Retention.Mode != "Unlocked":
			fail(w, http.StatusBadRequest, "invalid", "Invalid retention.")
			return
		}
		stored.until, stored.mode = until.UTC(), metadata.Retention.Mode
	}
	s.generation++
	stored.generation = s.generation
	s.objects[full] = stored
	writeJSON(w, http.StatusOK, s.resource(metadata.Name, stored))
}

// begin begins a resumable upload, and names its session.
func (s *Server) begin(w http.ResponseWriter, r *http.Request, bucket string) {
	var metadata metadataOf
	if err := json.NewDecoder(r.Body).Decode(&metadata); err != nil || metadata.Name == "" {
		fail(w, http.StatusBadRequest, "invalid", "The metadata cannot be read.")
		return
	}
	id := fmt.Sprintf("upload-%d", len(s.sessions)+1)
	s.sessions[id] = &session{bucket: bucket, name: metadata.Name, query: r.URL.Query()}
	w.Header().Set("Location", s.URL+"/upload/storage/v1/b/"+url.PathEscape(bucket)+
		"/o?uploadType=resumable&upload_id="+id)
	w.WriteHeader(http.StatusOK)
}

// chunk takes a chunk of a resumable upload (Content-Range: bytes first-last/total), and the object with the last.
func (s *Server) chunk(w http.ResponseWriter, r *http.Request, id string) {
	upload := s.sessions[id]
	var first, last, total int64
	_, err := fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &first, &last, &total)
	data, readErr := io.ReadAll(r.Body)
	switch {
	case upload == nil:
		fail(w, http.StatusNotFound, "notFound", "No such upload.")
		return
	case err != nil || readErr != nil || first > int64(len(upload.data)) || last-first+1 != int64(len(data)):
		fail(w, http.StatusBadRequest, "invalid", "Invalid Content-Range.")
		return
	}
	upload.data = append(upload.data, data[int64(len(upload.data))-first:]...)
	if int64(len(upload.data)) < total {
		w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(upload.data)-1))
		w.WriteHeader(http.StatusPermanentRedirect)
		return
	}
	delete(s.sessions, id)
	s.store(w, upload.bucket, metadataOf{Name: upload.name}, upload.query, upload.data)
}

// get answers with the content of an object (alt=media), or its metadata.
func (s *Server) get(w http.ResponseWriter, r *http.Request, bucket, name string) {
	query := r.URL.Query()
	there := s.objects[bucket+"/"+name]
	if generation := query.Get("generation"); there != nil && generation != "" &&
		generation != strconv.FormatInt(there.generation, 10) {
		there = nil
	}
	if there == nil {
		fail(w, http.StatusNotFound, "notFound", "No such object: "+bucket+"/"+name)
		return
	}
	if query.Get("alt") != "media" {
		writeJSON(w, http.StatusOK, s.resource(name, there))
		return
	}
	if query.Get("ifGenerationNotMatch") == strconv.FormatInt(there.generation, 10) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	headers := w.Header()
	headers.Set("X-Goog-Generation", strconv.FormatInt(there.generation, 10))
	headers.Set("Last-Modified", there.updated.Format(http.TimeFormat))
	data, status := there.data, http.StatusOK
	if ranged := r.Header.Get("Range"); ranged != "" {
		var from int64
		if _, err := fmt.Sscanf(ranged, "bytes=%d-", &from); err != nil || from >= int64(len(data)) {
			fail(w, http.StatusRequestedRangeNotSatisfiable, "invalid", "Request range not satisfiable")
			return
		}
		headers.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(data)-1, len(data)))
		data, status = data[from:], http.StatusPartialContent
	}
	headers.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// patch changes the metadata of an object, which updates it, its retention, of which a locked one can only be
// lengthened, as Google does, and its temporary hold.
func (s *Server) patch(w http.ResponseWriter, r *http.Request, bucket, name string) {
	there := s.objects[bucket+"/"+name]
	if there == nil {
		fail(w, http.StatusNotFound, "notFound", "No such object: "+bucket+"/"+name)
		return
	}
	var change struct {
		Metadata  map[string]string `json:"metadata"`
		Retention *struct {
			Mode            string    `json:"mode"`
			RetainUntilTime time.Time `json:"retainUntilTime"`
		} `json:"retention"`
		TemporaryHold *bool `json:"temporaryHold"`
	}
	if err := json.NewDecoder(r.Body).Decode(&change); err != nil {
		fail(w, http.StatusBadRequest, "invalid", "The metadata cannot be read.")
		return
	}
	if retention := change.Retention; retention != nil {
		switch {
		case !s.retention[bucket]:
			fail(w, http.StatusBadRequest, "invalid", "Object retention is not enabled on the bucket.")
			return
		case retention.Mode != "Locked" && retention.Mode != "Unlocked":
			fail(w, http.StatusBadRequest, "invalid", "Invalid retention.")
			return
		case there.mode == "Locked" && s.retained(there) &&
			(retention.Mode != "Locked" || retention.RetainUntilTime.Before(there.until)):
			fail(w, http.StatusForbidden, "forbidden", "The retention of a locked object can only be lengthened.")
			return
		}
		there.until, there.mode = retention.RetainUntilTime.UTC(), retention.Mode
	}
	if change.TemporaryHold != nil {
		there.held = *change.TemporaryHold
	}
	if there.metadata == nil {
		there.metadata = map[string]string{}
	}
	maps.Copy(there.metadata, change.Metadata)
	there.updated = s.Now().UTC()
	writeJSON(w, http.StatusOK, s.resource(name, there))
}

// delete removes an object, unless its retention forbids it.
func (s *Server) delete(w http.ResponseWriter, bucket, name string) {
	full := bucket + "/" + name
	there := s.objects[full]
	if there == nil {
		fail(w, http.StatusNotFound, "notFound", "No such object: "+full)
		return
	}
	if s.conditionFails(w, url.Values{}, there) {
		return
	}
	delete(s.objects, full)
	w.WriteHeader(http.StatusNoContent)
}

// bucketResource answers with the bucket, and its object retention where it has it.
func (s *Server) bucketResource(w http.ResponseWriter, bucket string) {
	resource := map[string]any{"kind": "storage#bucket", "name": bucket}
	if s.retention[bucket] {
		resource["objectRetention"] = map[string]string{"mode": "Enabled"}
	}
	writeJSON(w, http.StatusOK, resource)
}

// list answers with a page of the objects whose names begin with the prefix, and with a delimiter the "directories"
// below it as prefixes; a page ends after the name of pageToken has come.
func (s *Server) list(w http.ResponseWriter, bucket string, query url.Values) {
	prefix, delimiter := query.Get("prefix"), query.Get("delimiter")
	entries := map[string]*object{} // name → object; nil for a prefix
	for full, there := range s.objects {
		name, ok := strings.CutPrefix(full, bucket+"/")
		if !ok || !strings.HasPrefix(name, prefix) {
			continue
		}
		if delimiter != "" {
			if i := strings.Index(name[len(prefix):], delimiter); i >= 0 {
				entries[name[:len(prefix)+i+len(delimiter)]] = nil
				continue
			}
		}
		entries[name] = there
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		if name > query.Get("pageToken") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	page := map[string]any{"kind": "storage#objects"}
	if len(names) > s.PageSize {
		names = names[:s.PageSize]
		page["nextPageToken"] = names[len(names)-1]
	}
	var items []any
	var prefixes []string
	for _, name := range names {
		if there := entries[name]; there != nil {
			items = append(items, s.resource(name, there))
		} else {
			prefixes = append(prefixes, name)
		}
	}
	if items != nil {
		page["items"] = items
	}
	if prefixes != nil {
		page["prefixes"] = prefixes
	}
	writeJSON(w, http.StatusOK, page)
}

// resource is the resource of an object, as the JSON API writes it.
func (s *Server) resource(name string, there *object) map[string]any {
	sum := md5.Sum(there.data)
	resource := map[string]any{
		"kind": "storage#object", "name": name, "generation": strconv.FormatInt(there.generation, 10),
		"size": strconv.Itoa(len(there.data)), "updated": there.updated.Format(time.RFC3339Nano),
		"md5Hash": base64.StdEncoding.EncodeToString(sum[:]),
	}
	if there.metadata != nil {
		resource["metadata"] = there.metadata
	}
	if !there.until.IsZero() {
		resource["retention"] = map[string]string{
			"mode": there.mode, "retainUntilTime": there.until.Format(time.RFC3339Nano),
		}
	}
	if there.held {
		resource["temporaryHold"] = true
	}
	return resource
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// fail answers with an error as the JSON API writes it.
func fail(w http.ResponseWriter, status int, reason, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{
		"code": status, "message": message,
		"errors": []map[string]string{{"domain": "global", "reason": reason, "message": message}},
	}})
}
