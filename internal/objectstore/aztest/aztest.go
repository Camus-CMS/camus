// Package aztest is an Azure Blob Storage service in memory for the tests: the requests Camus makes (block blobs with
// their conditional writes, ranges, blocks and block lists, metadata, lists with and without a delimiter, the
// properties of a container), in the path style of the emulator Azurite, without checking signatures. It keeps the
// immutability policies of blobs in containers that allow them, of which a locked one can only be lengthened, and their
// legal holds, and counts the requests.
package aztest

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

// The account of the server and its key: those of Azurite, which every emulator of Azure knows.
const (
	Account = "devstoreaccount1"
	Key     = "Eby8vdM02xNOcqFlqUwJPLlmEtlCDXJ1OUzFT50uSRZ6IFsuFq2UVErCz4I6tq/K1SZFPTOtr/KBHBeksoGMGw=="
)

// Server is the Blob service of a test.
type Server struct {
	*httptest.Server
	// Now is the clock of the server (Last-Modified, the end of a retention); tests move it to age the blobs.
	Now func() time.Time
	// PageSize is how many names a list returns at most (default 5000).
	PageSize int

	mu       sync.Mutex
	blobs    map[string]*blob             // container/name → blob
	blocks   map[string]map[string][]byte // container/name → uncommitted blocks by their ID
	worm     map[string]bool              // the containers with immutable storage with versioning
	requests map[string]int               // method (and method?comp=…) → count
	version  int
}

type blob struct {
	data     []byte
	etag     string
	modTime  time.Time
	metadata map[string]string
	until    time.Time // the end of its immutability policy; zero: none
	mode     string    // the mode of the policy (Locked, Unlocked)
	held     bool      // it has a legal hold
}

// New starts a server that ends with the test.
func New(tb testing.TB) *Server {
	server := &Server{
		Now: time.Now, PageSize: 5000, blobs: map[string]*blob{}, blocks: map[string]map[string][]byte{},
		worm: map[string]bool{}, requests: map[string]int{},
	}
	server.Server = httptest.NewServer(http.HandlerFunc(server.serve))
	tb.Cleanup(server.Close)
	return server
}

// Options are the options of a client of the server.
func (s *Server) Options() objectstore.AzureOptions {
	return objectstore.AzureOptions{Account: Account, Endpoint: s.URL + "/" + Account, Key: Key}
}

// Client connects to the server; partSize > 0 sets the size of the blocks of a large blob.
func (s *Server) Client(tb testing.TB, partSize int64) *objectstore.AzureClient {
	options := s.Options()
	options.PartSize = partSize
	client, err := objectstore.NewAzureClient(options)
	if err != nil {
		tb.Fatal(err)
	}
	return client
}

// Requests is how many requests of the method (GET, PUT, HEAD, DELETE) the server answered; "PUT?comp=block" counts
// those of a kind (the blocks of a large blob).
func (s *Server) Requests(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[method]
}

// Names are the names of the blobs of the container, sorted.
func (s *Server) Names(container string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var names []string
	for full := range s.blobs {
		if name, ok := strings.CutPrefix(full, container+"/"); ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// Blob is the content of a blob (nil: none).
func (s *Server) Blob(container, name string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.blobs[container+"/"+name]; found != nil {
		return found.data
	}
	return nil
}

// SetBlob writes a blob anew behind the back of its clients (by whoever else can write the container, say): with a new
// ETag, as every write.
func (s *Server) SetBlob(container, name string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.blobs[container+"/"+name]; found != nil {
		s.version++
		found.data, found.etag = data, fmt.Sprintf(`"0x8DD%011X"`, s.version)
	}
}

// SetModTime changes when a blob was written.
func (s *Server) SetModTime(container, name string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.blobs[container+"/"+name]; found != nil {
		found.modTime = at.UTC()
	}
}

// AllowImmutability gives the container immutable storage with versioning, so that its blobs may carry an
// immutability policy of their own.
func (s *Server) AllowImmutability(container string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.worm[container] = true
}

// Held reports whether a blob has a legal hold.
func (s *Server) Held(container, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.blobs[container+"/"+name]
	return found != nil && found.held
}

// RetainedUntil is the end of the immutability policy of a blob and its mode (zero and "": none).
func (s *Server) RetainedUntil(container, name string) (time.Time, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.blobs[container+"/"+name]; found != nil {
		return found.until, found.mode
	}
	return time.Time{}, ""
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests[r.Method]++
	if comp := r.URL.Query().Get("comp"); comp != "" {
		s.requests[r.Method+"?comp="+comp]++
	}
	account, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if account != Account {
		fail(w, r, http.StatusBadRequest, "InvalidUri")
		return
	}
	container, name, _ := strings.Cut(rest, "/")
	query := r.URL.Query()
	full := container + "/" + name
	switch {
	case query.Get("restype") == "container" && query.Get("comp") == "list":
		s.list(w, container, query)
	case query.Get("restype") == "container" && r.Method == http.MethodPut:
		w.WriteHeader(http.StatusCreated)
	case query.Get("restype") == "container":
		s.containerProperties(w, container)
	case name == "":
		fail(w, r, http.StatusBadRequest, "InvalidUri")
	case r.Method == http.MethodPut && query.Get("comp") == "block":
		s.stageBlock(w, r, full, query.Get("blockid"))
	case r.Method == http.MethodPut && query.Get("comp") == "blocklist":
		s.commitBlocks(w, r, container, full)
	case r.Method == http.MethodPut && query.Get("comp") == "immutabilityPolicies":
		s.setPolicy(w, r, container, full)
	case r.Method == http.MethodPut && query.Get("comp") == "legalhold":
		s.setLegalHold(w, r, container, full)
	case r.Method == http.MethodPut && query.Get("comp") == "metadata":
		s.setMetadata(w, r, full)
	case r.Method == http.MethodPut && query.Get("comp") == "":
		data, err := io.ReadAll(r.Body)
		if err != nil {
			fail(w, r, http.StatusBadRequest, "InvalidInput")
			return
		}
		s.store(w, r, container, full, data)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		s.get(w, r, full)
	case r.Method == http.MethodDelete:
		s.delete(w, r, full)
	default:
		fail(w, r, http.StatusNotImplemented, "NotImplemented")
	}
}

// immutable says whether the immutability policy of the blob forbids changing or removing it now.
func (s *Server) immutable(there *blob) bool {
	return there != nil && there.until.After(s.Now())
}

// heldFails answers when the blob has a legal hold, which forbids changing or removing it.
func heldFails(w http.ResponseWriter, r *http.Request, there *blob) bool {
	if there != nil && there.held {
		fail(w, r, http.StatusConflict, "BlobImmutableDueToLegalHold")
		return true
	}
	return false
}

// conditionFails answers when the conditions of a write do not hold for the blob there is (or none), or when its
// immutability policy forbids the write.
func (s *Server) conditionFails(w http.ResponseWriter, r *http.Request, there *blob) bool {
	if r.Header.Get("If-None-Match") == "*" && there != nil {
		fail(w, r, http.StatusConflict, "BlobAlreadyExists")
		return true
	}
	if match := r.Header.Get("If-Match"); match != "" {
		if there == nil {
			fail(w, r, http.StatusNotFound, "BlobNotFound")
			return true
		}
		if match != there.etag {
			fail(w, r, http.StatusPreconditionFailed, "ConditionNotMet")
			return true
		}
	}
	if s.immutable(there) {
		fail(w, r, http.StatusConflict, "BlobImmutableDueToPolicy")
		return true
	}
	return heldFails(w, r, there)
}

// policy reads the immutability policy a write asks for; false after answering a request the container cannot take.
func (s *Server) policy(w http.ResponseWriter, r *http.Request, container string) (time.Time, string, bool) {
	text := r.Header.Get("X-Ms-Immutability-Policy-Until-Date")
	if text == "" {
		return time.Time{}, "", true
	}
	if !s.worm[container] {
		fail(w, r, http.StatusConflict, "ContainerImmutableStorageWithVersioningNotEnabled")
		return time.Time{}, "", false
	}
	until, err := http.ParseTime(text)
	mode := r.Header.Get("X-Ms-Immutability-Policy-Mode")
	if err != nil || (mode != "Locked" && mode != "Unlocked") {
		fail(w, r, http.StatusBadRequest, "InvalidHeaderValue")
		return time.Time{}, "", false
	}
	return until.UTC(), mode, true
}

// legalHold reads the legal hold a write asks for; false after answering a request the container cannot take.
func (s *Server) legalHold(w http.ResponseWriter, r *http.Request, container string) (held, ok bool) {
	switch text := r.Header.Get("X-Ms-Legal-Hold"); {
	case text == "":
		return false, true
	case !s.worm[container]:
		fail(w, r, http.StatusConflict, "ContainerImmutableStorageWithVersioningNotEnabled")
	case text != "true" && text != "false":
		fail(w, r, http.StatusBadRequest, "InvalidHeaderValue")
	default:
		return text == "true", true
	}
	return false, false
}

// setLegalHold puts a legal hold on a blob, or lifts it.
func (s *Server) setLegalHold(w http.ResponseWriter, r *http.Request, container, full string) {
	found := s.blobs[full]
	if found == nil {
		fail(w, r, http.StatusNotFound, "BlobNotFound")
		return
	}
	if r.Header.Get("X-Ms-Legal-Hold") == "" {
		fail(w, r, http.StatusBadRequest, "MissingRequiredHeader")
		return
	}
	held, ok := s.legalHold(w, r, container)
	if !ok {
		return
	}
	found.held = held
	w.Header().Set("X-Ms-Legal-Hold", strconv.FormatBool(held))
	w.WriteHeader(http.StatusOK)
}

// setPolicy sets the immutability policy of a blob: a locked one can only be lengthened, as Azure does.
func (s *Server) setPolicy(w http.ResponseWriter, r *http.Request, container, full string) {
	found := s.blobs[full]
	if found == nil {
		fail(w, r, http.StatusNotFound, "BlobNotFound")
		return
	}
	until, mode, ok := s.policy(w, r, container)
	switch {
	case !ok:
	case until.IsZero():
		fail(w, r, http.StatusBadRequest, "MissingRequiredHeader")
	case found.mode == "Locked" && s.immutable(found) && (mode != "Locked" || until.Before(found.until)):
		fail(w, r, http.StatusConflict, "ImmutabilityPolicyCannotBeShortened")
	default:
		found.until, found.mode = until, mode
		headers := w.Header()
		headers.Set("X-Ms-Immutability-Policy-Until-Date", until.Format(http.TimeFormat))
		headers.Set("X-Ms-Immutability-Policy-Mode", mode)
		w.WriteHeader(http.StatusOK)
	}
}

// write puts a blob in place of any there was, with the metadata, the immutability policy and the legal hold of the
// request.
func (s *Server) write(w http.ResponseWriter, r *http.Request, full string, data []byte, until time.Time,
	mode string, held bool,
) {
	s.version++
	stored := &blob{
		data: data, etag: fmt.Sprintf(`"0x8DD%011X"`, s.version), modTime: s.Now().UTC(), metadata: metadata(r),
		until: until, mode: mode, held: held,
	}
	s.blobs[full] = stored
	sum := md5.Sum(data)
	headers := w.Header()
	headers.Set("ETag", stored.etag)
	headers.Set("Last-Modified", stored.modTime.Format(http.TimeFormat))
	headers.Set("Content-MD5", base64.StdEncoding.EncodeToString(sum[:]))
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) store(w http.ResponseWriter, r *http.Request, container, full string, data []byte) {
	if s.conditionFails(w, r, s.blobs[full]) {
		return
	}
	if sent := r.Header.Get("Content-MD5"); sent != "" {
		sum := md5.Sum(data)
		if sent != base64.StdEncoding.EncodeToString(sum[:]) {
			fail(w, r, http.StatusBadRequest, "Md5Mismatch")
			return
		}
	}
	until, mode, ok := s.policy(w, r, container)
	if !ok {
		return
	}
	held, ok := s.legalHold(w, r, container)
	if !ok {
		return
	}
	s.write(w, r, full, data, until, mode, held)
}

func (s *Server) stageBlock(w http.ResponseWriter, r *http.Request, full, id string) {
	data, err := io.ReadAll(r.Body)
	if err != nil || id == "" {
		fail(w, r, http.StatusBadRequest, "InvalidInput")
		return
	}
	if s.blocks[full] == nil {
		s.blocks[full] = map[string][]byte{}
	}
	s.blocks[full][id] = data
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) commitBlocks(w http.ResponseWriter, r *http.Request, container, full string) {
	var list struct {
		Blocks []struct {
			ID string `xml:",chardata"`
		} `xml:",any"`
	}
	if err := xml.NewDecoder(r.Body).Decode(&list); err != nil {
		fail(w, r, http.StatusBadRequest, "InvalidXmlDocument")
		return
	}
	if s.conditionFails(w, r, s.blobs[full]) {
		return
	}
	until, mode, ok := s.policy(w, r, container)
	if !ok {
		return
	}
	held, ok := s.legalHold(w, r, container)
	if !ok {
		return
	}
	var data []byte
	for _, block := range list.Blocks {
		part, found := s.blocks[full][block.ID]
		if !found {
			fail(w, r, http.StatusBadRequest, "InvalidBlockList")
			return
		}
		data = append(data, part...)
	}
	delete(s.blocks, full)
	s.write(w, r, full, data, until, mode, held)
}

func (s *Server) setMetadata(w http.ResponseWriter, r *http.Request, full string) {
	found := s.blobs[full]
	if found == nil {
		fail(w, r, http.StatusNotFound, "BlobNotFound")
		return
	}
	if s.conditionFails(w, r, found) {
		return
	}
	s.version++
	found.metadata = metadata(r)
	found.etag = fmt.Sprintf(`"0x8DD%011X"`, s.version)
	found.modTime = s.Now().UTC()
	w.Header().Set("ETag", found.etag)
	w.Header().Set("Last-Modified", found.modTime.Format(http.TimeFormat))
	w.WriteHeader(http.StatusOK)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, full string) {
	found := s.blobs[full]
	if found == nil {
		fail(w, r, http.StatusNotFound, "BlobNotFound")
		return
	}
	if match := r.Header.Get("If-Match"); match != "" && match != found.etag {
		fail(w, r, http.StatusPreconditionFailed, "ConditionNotMet")
		return
	}
	headers := w.Header()
	headers.Set("ETag", found.etag)
	headers.Set("Last-Modified", found.modTime.Format(http.TimeFormat))
	if r.Header.Get("If-None-Match") == found.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	headers.Set("X-Ms-Blob-Type", "BlockBlob")
	headers.Set("Accept-Ranges", "bytes")
	for key, value := range found.metadata {
		headers.Set("X-Ms-Meta-"+key, value)
	}
	if !found.until.IsZero() {
		headers.Set("X-Ms-Immutability-Policy-Until-Date", found.until.Format(http.TimeFormat))
		headers.Set("X-Ms-Immutability-Policy-Mode", found.mode)
	}
	if found.held {
		headers.Set("X-Ms-Legal-Hold", "true")
	}
	data, code := found.data, http.StatusOK
	spec := r.Header.Get("X-Ms-Range")
	if spec == "" {
		spec = r.Header.Get("Range")
	}
	if spec, ok := strings.CutPrefix(spec, "bytes="); ok {
		first, last, _ := strings.Cut(spec, "-")
		start, _ := strconv.Atoi(first)
		end := len(data) - 1
		if last != "" {
			end, _ = strconv.Atoi(last)
		}
		if start >= len(data) {
			fail(w, r, http.StatusRequestedRangeNotSatisfiable, "InvalidRange")
			return
		}
		end = min(end, len(data)-1)
		headers.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		data, code = data[start:end+1], http.StatusPartialContent
	}
	headers.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(code)
	if r.Method == http.MethodGet {
		_, _ = w.Write(data)
	}
}

func (s *Server) delete(w http.ResponseWriter, r *http.Request, full string) {
	found := s.blobs[full]
	if found == nil {
		fail(w, r, http.StatusNotFound, "BlobNotFound")
		return
	}
	if s.immutable(found) {
		fail(w, r, http.StatusConflict, "BlobImmutableDueToPolicy")
		return
	}
	if heldFails(w, r, found) {
		return
	}
	delete(s.blobs, full)
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) containerProperties(w http.ResponseWriter, container string) {
	headers := w.Header()
	headers.Set("ETag", `"0x8DD000000000000"`)
	headers.Set("Last-Modified", time.Unix(0, 0).UTC().Format(http.TimeFormat))
	headers.Set("X-Ms-Immutable-Storage-With-Versioning-Enabled", strconv.FormatBool(s.worm[container]))
	w.WriteHeader(http.StatusOK)
}

type listProperties struct {
	LastModified  string `xml:"Last-Modified"`
	Etag          string
	ContentLength int `xml:"Content-Length"`
	BlobType      string
}

type listBlob struct {
	Name       string
	Properties listProperties
}

type listPrefix struct{ Name string }

// list answers a list of the blobs of a container: those whose names begin with prefix, from the name marker on,
// and with a delimiter the prefixes in place of what lies below them.
func (s *Server) list(w http.ResponseWriter, container string, query map[string][]string) {
	prefix, delimiter, marker := first(query["prefix"]), first(query["delimiter"]), first(query["marker"])
	var names []string
	for full := range s.blobs {
		if name, ok := strings.CutPrefix(full, container+"/"); ok && strings.HasPrefix(name, prefix) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	type entry struct {
		name string
		dir  bool
	}
	var entries []entry // in the order of their names: those below a prefix lie together
	for _, name := range names {
		if rest := strings.TrimPrefix(name, prefix); delimiter != "" && strings.Contains(rest, delimiter) {
			common := prefix + rest[:strings.Index(rest, delimiter)+len(delimiter)]
			if len(entries) == 0 || entries[len(entries)-1].name != common {
				entries = append(entries, entry{name: common, dir: true})
			}
			continue
		}
		entries = append(entries, entry{name: name})
	}
	result := struct {
		XMLName         xml.Name `xml:"EnumerationResults"`
		ServiceEndpoint string   `xml:"ServiceEndpoint,attr"`
		ContainerName   string   `xml:"ContainerName,attr"`
		Prefix          string
		Marker          string
		MaxResults      int
		Delimiter       string `xml:",omitempty"`
		Blobs           struct {
			Blob       []listBlob   `xml:"Blob"`
			BlobPrefix []listPrefix `xml:"BlobPrefix"`
		}
		NextMarker string
	}{
		ServiceEndpoint: s.URL + "/" + Account, ContainerName: container, Prefix: prefix, Marker: marker,
		MaxResults: s.PageSize, Delimiter: delimiter,
	}
	count := 0
	for _, listed := range entries {
		if listed.name < marker {
			continue
		}
		if count == s.PageSize {
			result.NextMarker = listed.name
			break
		}
		count++
		if listed.dir {
			result.Blobs.BlobPrefix = append(result.Blobs.BlobPrefix, listPrefix{Name: listed.name})
			continue
		}
		found := s.blobs[container+"/"+listed.name]
		result.Blobs.Blob = append(result.Blobs.Blob, listBlob{Name: listed.name, Properties: listProperties{
			LastModified: found.modTime.Format(http.TimeFormat), Etag: found.etag, ContentLength: len(found.data),
			BlobType: "BlockBlob",
		}})
	}
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(result)
}

// metadata is the metadata a request sets (x-ms-meta-*).
func metadata(r *http.Request) map[string]string {
	out := map[string]string{}
	for key, values := range r.Header {
		if name, ok := strings.CutPrefix(strings.ToLower(key), "x-ms-meta-"); ok && len(values) > 0 {
			out[name] = values[0]
		}
	}
	return out
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// fail answers an error as Azure does: its code in x-ms-error-code, and for any request but HEAD in an XML body.
func fail(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("X-Ms-Error-Code", code)
	if r.Method == http.MethodHead {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(struct {
		XMLName xml.Name `xml:"Error"`
		Code    string
		Message string
	}{Code: code, Message: code})
}
