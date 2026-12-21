// Package s3test is an S3 server in memory for the tests: the requests Camus makes (objects with their conditional
// writes, ranges, copies onto themselves, multipart uploads, lists with and without a delimiter, Object Lock), in path
// style, without checking signatures. It counts the requests, so that a test sees what a cache saves. It keeps no
// versions: an object under a retention can be neither written again nor deleted before it ends, nor one under a legal
// hold before it is lifted, and a retention in the mode COMPLIANCE can only be lengthened.
package s3test

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/credentials"

	"github.com/camus-cms/camus/internal/objectstore"
)

// Server is the S3 server of a test.
type Server struct {
	*httptest.Server
	// Now is the clock of the server (LastModified); tests move it to age the objects.
	Now func() time.Time
	// PageSize is how many keys a list returns at most (default 1000).
	PageSize int

	mu       sync.Mutex
	locked   map[string]bool    // the buckets with Object Lock
	objects  map[string]*object // bucket/key → object
	uploads  map[string]*upload
	requests map[string]int // method → count
	nextID   int
	failing  int // the status every request is answered with; 0: none
}

type object struct {
	data    []byte
	etag    string
	modTime time.Time
	until   time.Time // the end of its retention; zero: none
	mode    string    // the mode of the retention (COMPLIANCE, GOVERNANCE)
	held    bool      // it has a legal hold
}

type upload struct {
	key   string
	parts map[int][]byte
}

// New starts a server that ends with the test.
func New(tb testing.TB) *Server {
	server := &Server{
		Now: time.Now, PageSize: 1000, locked: map[string]bool{},
		objects: map[string]*object{}, uploads: map[string]*upload{}, requests: map[string]int{},
	}
	server.Server = httptest.NewServer(http.HandlerFunc(server.serve))
	tb.Cleanup(server.Close)
	return server
}

// Options are the options of a client of the server.
func (s *Server) Options() objectstore.S3Options {
	return objectstore.S3Options{
		Region: "us-east-1", Endpoint: s.URL, PathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""),
	}
}

// Client connects to the server; partSize > 0 sets the size of the parts of a multipart upload.
func (s *Server) Client(tb testing.TB, partSize int64) *objectstore.S3Client {
	options := s.Options()
	options.PartSize = partSize
	client, err := objectstore.NewS3Client(tb.Context(), options)
	if err != nil {
		tb.Fatal(err)
	}
	return client
}

// Fail answers every request with the status from now on, as a service that cannot be used, until Fail(0). A status the
// SDK does not retry (403, say) fails at once.
func (s *Server) Fail(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failing = status
}

// Requests is how many requests of the method (GET, PUT, HEAD, DELETE, POST) the server answered.
func (s *Server) Requests(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[method]
}

// Keys are the keys of the bucket, sorted.
func (s *Server) Keys(bucket string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for full := range s.objects {
		if key, ok := strings.CutPrefix(full, bucket+"/"); ok {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// Object is the content of an object (nil: none).
func (s *Server) Object(bucket, key string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.objects[bucket+"/"+key]; found != nil {
		return found.data
	}
	return nil
}

// SetObject writes an object anew behind the back of its clients (by whoever else can write the bucket, say): with the
// ETag of its content, as every write.
func (s *Server) SetObject(bucket, key string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.objects[bucket+"/"+key]; found != nil {
		sum := md5.Sum(data)
		found.data, found.etag = data, `"`+hex.EncodeToString(sum[:])+`"`
	}
}

// EnableObjectLock gives the bucket Object Lock, so that its objects may carry a retention.
func (s *Server) EnableObjectLock(bucket string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.locked[bucket] = true
}

// RetainedUntil is the end of the retention of an object and its mode (zero and "": none).
func (s *Server) RetainedUntil(bucket, key string) (time.Time, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.objects[bucket+"/"+key]; found != nil {
		return found.until, found.mode
	}
	return time.Time{}, ""
}

// Held reports whether an object has a legal hold.
func (s *Server) Held(bucket, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.objects[bucket+"/"+key]
	return found != nil && found.held
}

// SetModTime changes when an object was written.
func (s *Server) SetModTime(bucket, key string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.objects[bucket+"/"+key]; found != nil {
		found.modTime = at.UTC()
	}
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests[r.Method]++
	if s.failing != 0 {
		fail(w, s.failing, "Unavailable")
		return
	}
	bucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	query := r.URL.Query()
	switch {
	case r.Method == http.MethodGet && key == "" && query.Get("list-type") == "2":
		s.list(w, bucket, query)
	case r.Method == http.MethodGet && key == "" && query.Has("object-lock"):
		if !s.locked[bucket] {
			fail(w, http.StatusNotFound, "ObjectLockConfigurationNotFoundError")
			return
		}
		writeXML(w, http.StatusOK, struct {
			XMLName           xml.Name `xml:"ObjectLockConfiguration"`
			ObjectLockEnabled string
		}{ObjectLockEnabled: "Enabled"})
	case r.Method == http.MethodPost && query.Has("uploads"):
		s.nextID++
		id := strconv.Itoa(s.nextID)
		s.uploads[id] = &upload{key: bucket + "/" + key, parts: map[int][]byte{}}
		writeXML(w, http.StatusOK, struct {
			XMLName  xml.Name `xml:"InitiateMultipartUploadResult"`
			Bucket   string
			Key      string
			UploadID string `xml:"UploadId"`
		}{Bucket: bucket, Key: key, UploadID: id})
	case r.Method == http.MethodPut && query.Has("uploadId"):
		s.uploadPart(w, r, query)
	case r.Method == http.MethodPost && query.Has("uploadId"):
		s.complete(w, r, bucket+"/"+key, query.Get("uploadId"))
	case r.Method == http.MethodDelete && query.Has("uploadId"):
		delete(s.uploads, query.Get("uploadId"))
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPut && query.Has("retention"):
		s.putRetention(w, r, bucket, key)
	case r.Method == http.MethodPut && query.Has("legal-hold"):
		s.putLegalHold(w, r, bucket, key)
	case r.Method == http.MethodPut && r.Header.Get("X-Amz-Copy-Source") != "":
		s.copy(w, r, bucket+"/"+key)
	case r.Method == http.MethodPut:
		data, err := io.ReadAll(r.Body)
		if err != nil {
			fail(w, http.StatusBadRequest, "IncompleteBody")
			return
		}
		s.store(w, r, bucket, key, data)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		s.get(w, r, bucket+"/"+key)
	case r.Method == http.MethodDelete:
		if found := s.objects[bucket+"/"+key]; found != nil && (found.until.After(s.Now()) || found.held) {
			fail(w, http.StatusForbidden, "AccessDenied")
			return
		}
		delete(s.objects, bucket+"/"+key)
		w.WriteHeader(http.StatusNoContent)
	default:
		fail(w, http.StatusNotImplemented, "NotImplemented")
	}
}

// conditionFails answers 412 (or 404) when the conditions of a write do not hold for the object there is (or none),
// and 403 when its retention forbids the write.
func (s *Server) conditionFails(w http.ResponseWriter, r *http.Request, there *object) bool {
	if r.Header.Get("If-None-Match") == "*" && there != nil {
		fail(w, http.StatusPreconditionFailed, "PreconditionFailed")
		return true
	}
	if match := r.Header.Get("If-Match"); match != "" {
		if there == nil {
			fail(w, http.StatusNotFound, "NoSuchKey")
			return true
		}
		if match != there.etag {
			fail(w, http.StatusPreconditionFailed, "PreconditionFailed")
			return true
		}
	}
	if there != nil && (there.until.After(s.Now()) || there.held) {
		fail(w, http.StatusForbidden, "AccessDenied")
		return true
	}
	return false
}

// lockOf is the Object Lock a write asks for.
type lockOf struct {
	until time.Time
	mode  string
	held  bool
}

// retention reads the retention and the legal hold a write asks for; false after answering a request the bucket cannot
// take: one without Object Lock, or without the checksum S3 asks for with them.
func (s *Server) retention(w http.ResponseWriter, r *http.Request, bucket string, data []byte) (lockOf, bool) {
	mode, text := r.Header.Get("X-Amz-Object-Lock-Mode"), r.Header.Get("X-Amz-Object-Lock-Retain-Until-Date")
	hold := r.Header.Get("X-Amz-Object-Lock-Legal-Hold")
	if mode == "" && text == "" && hold == "" {
		return lockOf{}, true
	}
	sum := md5.Sum(data)
	until, err := time.Parse(time.RFC3339Nano, text)
	retained := mode != "" || text != ""
	switch {
	case !s.locked[bucket]:
		fail(w, http.StatusBadRequest, "InvalidRequest") // Bucket is missing Object Lock Configuration
	case r.Header.Get("Content-MD5") == "":
		fail(w, http.StatusBadRequest, "InvalidRequest") // Content-MD5 is required with Object Lock parameters
	case r.Header.Get("Content-MD5") != base64.StdEncoding.EncodeToString(sum[:]):
		fail(w, http.StatusBadRequest, "BadDigest")
	case retained && (err != nil || (mode != "COMPLIANCE" && mode != "GOVERNANCE") || !until.After(s.Now())),
		hold != "" && hold != "ON" && hold != "OFF":
		fail(w, http.StatusBadRequest, "InvalidArgument")
	case !retained:
		return lockOf{held: hold == "ON"}, true
	default:
		return lockOf{until: until.UTC(), mode: mode, held: hold == "ON"}, true
	}
	return lockOf{}, false
}

// putLegalHold puts a legal hold on an object, or lifts it (PutObjectLegalHold).
func (s *Server) putLegalHold(w http.ResponseWriter, r *http.Request, bucket, key string) {
	found := s.objects[bucket+"/"+key]
	var hold struct{ Status string }
	switch {
	case found == nil:
		fail(w, http.StatusNotFound, "NoSuchKey")
	case !s.locked[bucket]:
		fail(w, http.StatusBadRequest, "InvalidRequest") // Bucket is missing Object Lock Configuration
	case xml.NewDecoder(r.Body).Decode(&hold) != nil || hold.Status != "ON" && hold.Status != "OFF":
		fail(w, http.StatusBadRequest, "MalformedXML")
	default:
		found.held = hold.Status == "ON"
		w.WriteHeader(http.StatusOK)
	}
}

// putRetention sets the retention of an object (PutObjectRetention): one in the mode COMPLIANCE can only be
// lengthened, as S3 does.
func (s *Server) putRetention(w http.ResponseWriter, r *http.Request, bucket, key string) {
	found := s.objects[bucket+"/"+key]
	var retention struct {
		Mode            string
		RetainUntilDate time.Time
	}
	switch {
	case found == nil:
		fail(w, http.StatusNotFound, "NoSuchKey")
	case !s.locked[bucket]:
		fail(w, http.StatusBadRequest, "InvalidRequest") // Bucket is missing Object Lock Configuration
	case xml.NewDecoder(r.Body).Decode(&retention) != nil ||
		retention.Mode != "COMPLIANCE" && retention.Mode != "GOVERNANCE":
		fail(w, http.StatusBadRequest, "MalformedXML")
	case found.mode == "COMPLIANCE" && found.until.After(s.Now()) &&
		(retention.Mode != "COMPLIANCE" || retention.RetainUntilDate.Before(found.until)):
		fail(w, http.StatusForbidden, "AccessDenied")
	default:
		found.until, found.mode = retention.RetainUntilDate.UTC(), retention.Mode
		w.WriteHeader(http.StatusOK)
	}
}

func (s *Server) store(w http.ResponseWriter, r *http.Request, bucket, key string, data []byte) {
	full := bucket + "/" + key
	if s.conditionFails(w, r, s.objects[full]) {
		return
	}
	lock, ok := s.retention(w, r, bucket, data)
	if !ok {
		return
	}
	sum := md5.Sum(data)
	stored := &object{
		data: data, etag: `"` + hex.EncodeToString(sum[:]) + `"`, modTime: s.Now().UTC(), until: lock.until,
		mode: lock.mode, held: lock.held,
	}
	s.objects[full] = stored
	w.Header().Set("ETag", stored.etag)
	w.WriteHeader(http.StatusOK)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, full string) {
	found := s.objects[full]
	if found == nil {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fail(w, http.StatusNotFound, "NoSuchKey")
		return
	}
	if match := r.Header.Get("If-Match"); match != "" && match != found.etag {
		fail(w, http.StatusPreconditionFailed, "PreconditionFailed")
		return
	}
	headers := w.Header()
	headers.Set("ETag", found.etag)
	headers.Set("Last-Modified", found.modTime.Format(http.TimeFormat))
	if !found.until.IsZero() {
		headers.Set("X-Amz-Object-Lock-Mode", found.mode)
		headers.Set("X-Amz-Object-Lock-Retain-Until-Date", found.until.Format(time.RFC3339))
	}
	if found.held {
		headers.Set("X-Amz-Object-Lock-Legal-Hold", "ON")
	}
	if r.Header.Get("If-None-Match") == found.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	data, code := found.data, http.StatusOK
	if spec, ok := strings.CutPrefix(r.Header.Get("Range"), "bytes="); ok {
		first, last, _ := strings.Cut(spec, "-")
		start, _ := strconv.Atoi(first)
		end := len(data) - 1
		if last != "" {
			end, _ = strconv.Atoi(last)
		}
		if start >= len(data) {
			fail(w, http.StatusRequestedRangeNotSatisfiable, "InvalidRange")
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

func (s *Server) copy(w http.ResponseWriter, r *http.Request, full string) {
	source, err := url.PathUnescape(strings.TrimPrefix(r.Header.Get("X-Amz-Copy-Source"), "/"))
	if err != nil {
		fail(w, http.StatusBadRequest, "InvalidArgument")
		return
	}
	found := s.objects[source]
	if found == nil {
		fail(w, http.StatusNotFound, "NoSuchKey")
		return
	}
	if source == full && r.Header.Get("X-Amz-Metadata-Directive") != "REPLACE" {
		fail(w, http.StatusBadRequest, "InvalidRequest")
		return
	}
	copied := &object{data: found.data, etag: found.etag, modTime: s.Now().UTC()}
	s.objects[full] = copied
	writeXML(w, http.StatusOK, struct {
		XMLName      xml.Name `xml:"CopyObjectResult"`
		ETag         string
		LastModified string
	}{ETag: copied.etag, LastModified: copied.modTime.Format("2006-01-02T15:04:05.000Z")})
}

func (s *Server) uploadPart(w http.ResponseWriter, r *http.Request, query map[string][]string) {
	id := first(query["uploadId"])
	pending := s.uploads[id]
	if pending == nil {
		fail(w, http.StatusNotFound, "NoSuchUpload")
		return
	}
	number, _ := strconv.Atoi(first(query["partNumber"]))
	data, err := io.ReadAll(r.Body)
	if err != nil {
		fail(w, http.StatusBadRequest, "IncompleteBody")
		return
	}
	pending.parts[number] = data
	sum := md5.Sum(data)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
	w.WriteHeader(http.StatusOK)
}

func (s *Server) complete(w http.ResponseWriter, r *http.Request, full, id string) {
	pending := s.uploads[id]
	if pending == nil || pending.key != full {
		fail(w, http.StatusNotFound, "NoSuchUpload")
		return
	}
	var body struct {
		Parts []struct{ PartNumber int } `xml:"Part"`
	}
	if err := xml.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "MalformedXML")
		return
	}
	var data []byte
	for _, part := range body.Parts {
		data = append(data, pending.parts[part.PartNumber]...)
	}
	delete(s.uploads, id)
	if s.conditionFails(w, r, s.objects[full]) {
		return
	}
	sum := md5.Sum(data)
	stored := &object{
		data: data, etag: fmt.Sprintf(`"%s-%d"`, hex.EncodeToString(sum[:]), len(body.Parts)), modTime: s.Now().UTC(),
	}
	s.objects[full] = stored
	writeXML(w, http.StatusOK, struct {
		XMLName xml.Name `xml:"CompleteMultipartUploadResult"`
		Key     string
		ETag    string
	}{Key: full, ETag: stored.etag})
}

type listContent struct {
	Key          string
	LastModified string
	ETag         string
	Size         int
}

type listPrefix struct{ Prefix string }

func (s *Server) list(w http.ResponseWriter, bucket string, query map[string][]string) {
	prefix, delimiter, after := first(query["prefix"]), first(query["delimiter"]), first(query["continuation-token"])
	var keys []string
	for full := range s.objects {
		if key, ok := strings.CutPrefix(full, bucket+"/"); ok && strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var contents []listContent
	var prefixes []listPrefix
	next, count, truncated := "", 0, false
	for _, key := range keys {
		if after != "" && (key <= after || delimiter != "" && strings.HasSuffix(after, delimiter) &&
			strings.HasPrefix(key, after)) {
			continue
		}
		if count == s.PageSize {
			truncated = true
			break
		}
		if rest := strings.TrimPrefix(key, prefix); delimiter != "" && strings.Contains(rest, delimiter) {
			common := prefix + rest[:strings.Index(rest, delimiter)+len(delimiter)]
			if len(prefixes) == 0 || prefixes[len(prefixes)-1].Prefix != common {
				prefixes = append(prefixes, listPrefix{Prefix: common})
				next, count = common, count+1
			}
			continue
		}
		found := s.objects[bucket+"/"+key]
		contents = append(contents, listContent{
			Key: key, LastModified: found.modTime.Format("2006-01-02T15:04:05.000Z"), ETag: found.etag,
			Size: len(found.data),
		})
		next, count = key, count+1
	}
	result := struct {
		XMLName               xml.Name `xml:"ListBucketResult"`
		Name                  string
		Prefix                string
		KeyCount              int
		IsTruncated           bool
		NextContinuationToken string        `xml:",omitempty"`
		Contents              []listContent `xml:"Contents"`
		CommonPrefixes        []listPrefix  `xml:"CommonPrefixes"`
	}{
		Name: bucket, Prefix: prefix, KeyCount: count, IsTruncated: truncated,
		Contents: contents, CommonPrefixes: prefixes,
	}
	if truncated {
		result.NextContinuationToken = next
	}
	writeXML(w, http.StatusOK, result)
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func writeXML(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, status int, code string) {
	writeXML(w, status, struct {
		XMLName xml.Name `xml:"Error"`
		Code    string
		Message string
	}{Code: code, Message: code})
}
