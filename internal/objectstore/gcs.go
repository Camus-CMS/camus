package objectstore

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/camus-cms/camus/internal/transport"
)

// GCSOptions say how to reach Google Cloud Storage.
type GCSOptions struct {
	// Endpoint of the JSON API; empty: https://storage.googleapis.com, or with STORAGE_EMULATOR_HOST (host:port) the
	// emulator there, which is reached without credentials.
	Endpoint string
	// PartSize: an object larger than this goes up in chunks of this size (a resumable upload); a multiple of 256 KiB
	// (default 32 MiB).
	PartSize int64
	// TokenSource gives the access tokens; nil: the credentials Google gives the program (Application Default
	// Credentials: GOOGLE_APPLICATION_CREDENTIALS, workload identity, the metadata server, the gcloud CLI).
	TokenSource oauth2.TokenSource
}

const (
	gcsEndpoint = "https://storage.googleapis.com"
	gcsScope    = "https://www.googleapis.com/auth/devstorage.read_write"
	gcsAttempts = 4                      // tries of a request the service could not answer
	gcsBackoff  = 100 * time.Millisecond // the pause before the second, four times longer before each further one
)

// GCSClient is a connection to Google Cloud Storage, which every bucket of the server shares. It speaks the JSON API
// over HTTP itself: the client library of Google would bring two dozen modules for it.
type GCSClient struct {
	http     *http.Client
	endpoint string
	partSize int64
}

// NewGCSClient connects to Google Cloud Storage with the credentials of options.
func NewGCSClient(ctx context.Context, options GCSOptions) (*GCSClient, error) {
	ctx = context.WithoutCancel(ctx) // the tokens are renewed as long as the server runs
	// The requests of the objects and those of the tokens, over the TLS of package transport.
	ctx = context.WithValue(ctx, oauth2.HTTPClient, transport.HTTPClient(0))
	endpoint := options.Endpoint
	var client *http.Client
	switch emulator := os.Getenv("STORAGE_EMULATOR_HOST"); {
	case options.TokenSource != nil:
		client = oauth2.NewClient(ctx, options.TokenSource)
	case endpoint == "" && emulator != "":
		endpoint = emulator
		if !strings.Contains(endpoint, "://") {
			endpoint = "http://" + endpoint
		}
		client = transport.HTTPClient(0)
	default:
		var err error
		if client, err = google.DefaultClient(ctx, gcsScope); err != nil {
			return nil, fmt.Errorf("gcs: no credentials (Application Default Credentials): %w", err)
		}
	}
	if endpoint == "" {
		endpoint = gcsEndpoint
	}
	partSize := options.PartSize
	if partSize <= 0 {
		partSize = defaultPartSize
	}
	return &GCSClient{http: client, endpoint: strings.TrimSuffix(endpoint, "/"), partSize: partSize}, nil
}

// Bucket is the bucket name with the objects below prefix ("" for the whole bucket).
func (c *GCSClient) Bucket(name, prefix string) *GCS {
	return &GCS{client: c, name: name, prefix: strings.Trim(prefix, "/")}
}

// GCSError is an answer of Google Cloud Storage that is no success.
type GCSError struct {
	Status  int
	Reason  string // of the first error, such as "conditionNotMet"
	Message string
}

func (e *GCSError) Error() string {
	return fmt.Sprintf("%d %s: %s", e.Status, e.Reason, e.Message)
}

// readGCSError reads the error of an answer, and closes its body.
func readGCSError(response *http.Response) error {
	defer response.Body.Close()
	var answer struct {
		Error struct {
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	text, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	failure := &GCSError{Status: response.StatusCode, Message: strings.TrimSpace(string(text))}
	if json.Unmarshal(text, &answer) == nil && answer.Error.Message != "" {
		failure.Message = answer.Error.Message
		if len(answer.Error.Errors) > 0 {
			failure.Reason = answer.Error.Errors[0].Reason
		}
	}
	return failure
}

func gcsStatus(err error) int {
	var failure *GCSError
	if errors.As(err, &failure) {
		return failure.Status
	}
	return 0
}

// gcsMissing: the object is not there (but the bucket is).
func gcsMissing(err error) bool {
	var failure *GCSError
	return errors.As(err, &failure) && failure.Status == http.StatusNotFound &&
		!strings.HasPrefix(failure.Message, "The specified bucket does not exist")
}

// body makes the body of each attempt of a request: its content and its length.
type body func() (io.Reader, int64)

func bytesBody(data []byte) body {
	return func() (io.Reader, int64) { return bytes.NewReader(data), int64(len(data)) }
}

// do sends a request, again after a pause where the service is busy or no answer came (gcsAttempts in all). An answer
// of 2xx, 304 or 308 is returned, for the caller to close its body; any other is a *GCSError.
func (c *GCSClient) do(ctx context.Context, method, address string, header http.Header, content body) (
	*http.Response, error,
) {
	for attempt := 1; ; attempt++ {
		var reader io.Reader
		var length int64
		if content != nil {
			reader, length = content()
		}
		request, err := http.NewRequestWithContext(ctx, method, address, reader)
		if err != nil {
			return nil, err
		}
		maps.Copy(request.Header, header)
		request.ContentLength = length
		response, err := c.http.Do(request)
		retry := err != nil && ctx.Err() == nil
		if err == nil {
			code := response.StatusCode
			if code < http.StatusMultipleChoices || code == http.StatusNotModified ||
				code == http.StatusPermanentRedirect {
				return response, nil
			}
			retry = code == http.StatusTooManyRequests || code >= http.StatusInternalServerError
			err = readGCSError(response)
		}
		if !retry || attempt == gcsAttempts {
			return nil, err
		}
		if err := sleep(ctx, gcsBackoff<<(2*(attempt-1))); err != nil {
			return nil, err
		}
	}
}

// finish reads the rest of an answer and closes it, so that its connection serves again.
func finish(response *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	response.Body.Close()
}

// decode reads the JSON of an answer into value, and closes it.
func decode(response *http.Response, value any) error {
	defer response.Body.Close()
	err := json.NewDecoder(response.Body).Decode(value)
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	return err
}

// GCS keeps the objects in a bucket of Google Cloud Storage, below a prefix (see Bucket); it is a Remote. The version
// of an object is its generation.
type GCS struct {
	client       *GCSClient
	name, prefix string
}

var _ Remote = (*GCS)(nil)

func (b *GCS) String() string {
	return Location{Service: ServiceGCS, Bucket: b.name, Prefix: b.prefix}.String()
}

// key is the name in the bucket of a key of the store.
func (b *GCS) key(key string) (string, error) { return joinKey(b.prefix, key) }

// bucketURL is the address of the bucket, and with upload the one the objects go up to, with the query given.
func (b *GCS) bucketURL(path string, upload bool, query url.Values) string {
	address := b.client.endpoint
	if upload {
		address += "/upload"
	}
	address += "/storage/v1/b/" + url.PathEscape(b.name) + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	return address
}

// objectURL is the address of the object named full, with the query given.
func (b *GCS) objectURL(full string, query url.Values) string {
	return b.bucketURL("/o/"+url.PathEscape(full), false, query)
}

// gcsObject is the resource of an object, as far as Camus reads it.
type gcsObject struct {
	Name       string    `json:"name"`
	Generation string    `json:"generation"`
	Size       int64     `json:"size,string"`
	Updated    time.Time `json:"updated"`
	Retention  *struct {
		RetainUntilTime time.Time `json:"retainUntilTime"`
	} `json:"retention"`
	TemporaryHold bool `json:"temporaryHold"`
}

// generationOf is the generation of an object an answer carries.
func generationOf(response *http.Response) (string, error) {
	if generation := response.Header.Get("X-Goog-Generation"); generation != "" {
		return generation, nil
	}
	return "", errors.New("the answer names no generation of the object")
}

// lastModified is when an answer says the object was written.
func lastModified(response *http.Response) time.Time {
	at, _ := http.ParseTime(response.Header.Get("Last-Modified"))
	return at.UTC()
}

// Get reads an object.
func (b *GCS) Get(ctx context.Context, key string) (*Object, error) { return b.get(ctx, key, "") }

// GetChanged reads an object unless its generation is still version (ifGenerationNotMatch), and then returns nil.
func (b *GCS) GetChanged(ctx context.Context, key, version string) (*Object, error) {
	return b.get(ctx, key, version)
}

func (b *GCS) get(ctx context.Context, key, unless string) (*Object, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	query := url.Values{"alt": {"media"}}
	if unless != "" {
		query.Set("ifGenerationNotMatch", unless)
	}
	response, err := b.client.do(ctx, http.MethodGet, b.objectURL(full, query), nil, nil)
	if gcsMissing(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("gcs get %s/%s: %w", b.name, full, err)
	}
	defer finish(response)
	if response.StatusCode == http.StatusNotModified {
		return nil, nil // still the version given
	}
	generation, err := generationOf(response)
	if err != nil {
		return nil, fmt.Errorf("gcs get %s/%s: %w", b.name, full, err)
	}
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("gcs get %s/%s: %w", b.name, full, err)
	}
	return &Object{Data: data, Version: generation, ModTime: lastModified(response)}, nil
}

// upload writes an object in one request, its metadata and its content in a multipart upload: under the conditions
// of query, with the checksum of its content (which the service checks) and the fields of metadata beyond those. It
// returns the resource of the object written.
func (b *GCS) upload(
	ctx context.Context, full string, data []byte, query url.Values, fields map[string]any,
) (*gcsObject, error) {
	metadata := map[string]any{"name": full, "md5Hash": base64.StdEncoding.EncodeToString(md5Of(data))}
	maps.Copy(metadata, fields)
	head, err := json.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	var content bytes.Buffer
	parts := multipart.NewWriter(&content)
	for _, part := range []struct {
		kind string
		data []byte
	}{{"application/json; charset=UTF-8", head}, {"application/octet-stream", data}} {
		writer, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {part.kind}})
		if err != nil {
			return nil, err
		}
		if _, err := writer.Write(part.data); err != nil {
			return nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, err
	}
	if query == nil {
		query = url.Values{}
	}
	query.Set("uploadType", "multipart")
	header := http.Header{"Content-Type": {"multipart/related; boundary=" + parts.Boundary()}}
	address := b.bucketURL("/o", true, query)
	response, err := b.client.do(ctx, http.MethodPost, address, header, bytesBody(content.Bytes()))
	if err != nil {
		return nil, err
	}
	var object gcsObject
	if err := decode(response, &object); err != nil {
		return nil, err
	}
	return &object, nil
}

// Put writes an object.
func (b *GCS) Put(ctx context.Context, key string, data []byte) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	if _, err := b.upload(ctx, full, data, nil, nil); err != nil {
		return fmt.Errorf("gcs put %s/%s: %w", b.name, full, err)
	}
	return nil
}

// Create writes an object only where there is none (ifGenerationMatch=0).
func (b *GCS) Create(ctx context.Context, key string, data []byte) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	_, err = b.upload(ctx, full, data, url.Values{"ifGenerationMatch": {"0"}}, nil)
	if gcsStatus(err) == http.StatusPreconditionFailed {
		return ErrExists
	}
	if err != nil {
		return fmt.Errorf("gcs create %s/%s: %w", b.name, full, err)
	}
	return nil
}

// Replace writes an object only if its generation is still version (ifGenerationMatch).
func (b *GCS) Replace(ctx context.Context, key string, data []byte, version string) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	_, err = b.upload(ctx, full, data, url.Values{"ifGenerationMatch": {version}}, nil)
	if status := gcsStatus(err); status == http.StatusPreconditionFailed || status == http.StatusNotFound {
		return ErrChanged
	}
	if err != nil {
		return fmt.Errorf("gcs replace %s/%s: %w", b.name, full, err)
	}
	return nil
}

// Delete removes an object.
func (b *GCS) Delete(ctx context.Context, key string) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	response, err := b.client.do(ctx, http.MethodDelete, b.objectURL(full, nil), nil, nil)
	if err != nil && !gcsMissing(err) {
		return fmt.Errorf("gcs delete %s/%s: %w", b.name, full, err)
	}
	if response != nil {
		finish(response)
	}
	return nil
}

// DeleteAll removes every object below dir.
func (b *GCS) DeleteAll(ctx context.Context, dir string) error {
	var keys []string
	err := b.Walk(ctx, dir, func(key string, _ Info) error {
		keys = append(keys, key)
		return nil
	})
	if err != nil {
		return err
	}
	for _, key := range keys {
		if err := b.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// gcsList is a page of a listing.
type gcsList struct {
	Items         []gcsObject `json:"items"`
	Prefixes      []string    `json:"prefixes"`
	NextPageToken string      `json:"nextPageToken"`
}

// list reads the listing of the objects whose names begin with prefix, page by page; with delimiter "/" the
// "directories" below it come as prefixes.
func (b *GCS) list(ctx context.Context, prefix, delimiter string, fn func(page *gcsList) error) error {
	for token := ""; ; {
		query := url.Values{}
		if prefix != "" {
			query.Set("prefix", prefix)
		}
		if delimiter != "" {
			query.Set("delimiter", delimiter)
		}
		if token != "" {
			query.Set("pageToken", token)
		}
		response, err := b.client.do(ctx, http.MethodGet, b.bucketURL("/o", false, query), nil, nil)
		if err != nil {
			return fmt.Errorf("gcs list %s/%s: %w", b.name, prefix, err)
		}
		var page gcsList
		if err := decode(response, &page); err != nil {
			return fmt.Errorf("gcs list %s/%s: %w", b.name, prefix, err)
		}
		if err := fn(&page); err != nil {
			return err
		}
		if page.NextPageToken == "" {
			return nil
		}
		token = page.NextPageToken
	}
}

// List names the objects and the prefixes that lie directly in dir.
func (b *GCS) List(ctx context.Context, dir string) ([]Entry, error) {
	prefix, err := joinDir(b.prefix, dir)
	if err != nil {
		return nil, err
	}
	var out []Entry
	err = b.list(ctx, prefix, "/", func(page *gcsList) error {
		for _, common := range page.Prefixes {
			if name := strings.TrimSuffix(strings.TrimPrefix(common, prefix), "/"); name != "" {
				out = append(out, Entry{Name: name, Dir: true})
			}
		}
		for _, item := range page.Items {
			if name := strings.TrimPrefix(item.Name, prefix); name != "" && !strings.Contains(name, "/") {
				out = append(out, Entry{Name: name, Size: item.Size, ModTime: item.Updated.UTC()})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Walk calls fn for every object below dir, in the order of the keys; the version of an object is its generation.
func (b *GCS) Walk(ctx context.Context, dir string, fn func(key string, info Info) error) error {
	prefix, err := joinDir(b.prefix, dir)
	if err != nil {
		return err
	}
	return b.list(ctx, prefix, "", func(page *gcsList) error {
		for _, item := range page.Items {
			key := item.Name
			if b.prefix != "" {
				key = strings.TrimPrefix(key, b.prefix+"/")
			}
			info := Info{Size: item.Size, ModTime: item.Updated.UTC(), Version: item.Generation}
			if err := fn(key, info); err != nil {
				return err
			}
		}
		return nil
	})
}

// Lock takes the lock object of the key (<key>.lock), made with Create (see lockRemote).
func (b *GCS) Lock(ctx context.Context, key string) (func(), error) { return lockRemote(ctx, b, key) }

// Head tells the size, the age and the version of an object without reading it.
func (b *GCS) Head(ctx context.Context, key string) (*Info, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	response, err := b.client.do(ctx, http.MethodGet, b.objectURL(full, nil), nil, nil)
	if gcsMissing(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("gcs head %s/%s: %w", b.name, full, err)
	}
	var object gcsObject
	if err := decode(response, &object); err != nil {
		return nil, fmt.Errorf("gcs head %s/%s: %w", b.name, full, err)
	}
	info := &Info{
		Size: object.Size, ModTime: object.Updated.UTC(), Version: object.Generation, Held: object.TemporaryHold,
	}
	if object.Retention != nil {
		info.RetainedUntil = object.Retention.RetainUntilTime.UTC()
	}
	return info, nil
}

// Touch makes an object new again: a change of its metadata changes the time it was updated. ErrNotFound: it is not
// there.
func (b *GCS) Touch(ctx context.Context, key string, _ int64) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	patch, err := json.Marshal(map[string]any{"metadata": map[string]string{
		"touched": time.Now().UTC().Format(time.RFC3339Nano),
	}})
	if err != nil {
		return err
	}
	header := http.Header{"Content-Type": {"application/json"}}
	response, err := b.client.do(ctx, http.MethodPatch, b.objectURL(full, nil), header, bytesBody(patch))
	if gcsMissing(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("gcs touch %s/%s: %w", b.name, full, err)
	}
	finish(response)
	return nil
}

// Write writes the content of file (size bytes) to the key if match holds (ifGenerationMatch, 0 for none): in one
// request up to the part size, beyond it in a resumable upload of chunks (see Remote.Write). A session that broke off
// is never completed, and the service forgets it after a week.
func (b *GCS) Write(ctx context.Context, key string, file io.ReaderAt, size int64, match string) (*Info, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	switch match {
	case Always:
	case Absent:
		query.Set("ifGenerationMatch", "0")
	default:
		query.Set("ifGenerationMatch", match)
	}
	var object *gcsObject
	if size <= b.client.partSize {
		data := make([]byte, size)
		if _, err := file.ReadAt(data, 0); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("gcs put %s/%s: %w", b.name, full, err)
		}
		object, err = b.upload(ctx, full, data, query, nil)
	} else {
		object, err = b.resumable(ctx, full, file, size, query)
	}
	status := gcsStatus(err)
	switch {
	case err == nil:
		return &Info{Size: size, ModTime: object.Updated.UTC(), Version: object.Generation}, nil
	case match == Absent && status == http.StatusPreconditionFailed:
		return nil, ErrExists
	case match != Always && (status == http.StatusPreconditionFailed || status == http.StatusNotFound):
		return nil, ErrChanged
	}
	return nil, fmt.Errorf("gcs put %s/%s: %w", b.name, full, err)
}

// resumable writes the content of file in a resumable upload under the conditions of query: a session, then the chunks
// from where the service says it has the content up to. It returns the resource of the object written.
func (b *GCS) resumable(
	ctx context.Context, full string, file io.ReaderAt, size int64, query url.Values,
) (*gcsObject, error) {
	metadata, err := json.Marshal(map[string]string{"name": full})
	if err != nil {
		return nil, err
	}
	header := http.Header{
		"Content-Type": {"application/json; charset=UTF-8"}, "X-Upload-Content-Length": {strconv.FormatInt(size, 10)},
	}
	query = maps.Clone(query)
	query.Set("uploadType", "resumable")
	response, err := b.client.do(ctx, http.MethodPost, b.bucketURL("/o", true, query), header, bytesBody(metadata))
	if err != nil {
		return nil, err
	}
	finish(response)
	session := response.Header.Get("Location")
	if session == "" {
		return nil, errors.New("the service named no session of the upload")
	}
	for offset, stalled := int64(0), 0; ; {
		length := min(b.client.partSize, size-offset)
		chunk := func() (io.Reader, int64) { return io.NewSectionReader(file, offset, length), length }
		header := http.Header{"Content-Range": {fmt.Sprintf("bytes %d-%d/%d", offset, offset+length-1, size)}}
		response, err := b.client.do(ctx, http.MethodPut, session, header, chunk)
		if err != nil {
			return nil, err
		}
		if response.StatusCode != http.StatusPermanentRedirect { // 308: resume incomplete
			var object gcsObject
			if err := decode(response, &object); err != nil {
				return nil, err
			}
			return &object, nil
		}
		finish(response)
		next := int64(0) // the service has nothing without a Range
		if have := response.Header.Get("Range"); have != "" {
			_, last, _ := strings.Cut(strings.TrimPrefix(have, "bytes="), "-")
			end, err := strconv.ParseInt(last, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("the service has the range %q", have)
			}
			next = end + 1
		}
		if next <= offset {
			if stalled++; stalled == gcsAttempts {
				return nil, fmt.Errorf("the service takes no content from byte %d on", offset)
			}
		}
		offset = next
	}
}

// Open opens an object for reading, with seeking.
func (b *GCS) Open(ctx context.Context, key string) (Reader, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	response, err := b.client.do(ctx, http.MethodGet, b.objectURL(full, url.Values{"alt": {"media"}}), nil, nil)
	if gcsMissing(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("gcs get %s/%s: %w", b.name, full, err)
	}
	generation, err := generationOf(response)
	if err != nil {
		finish(response)
		return nil, fmt.Errorf("gcs get %s/%s: %w", b.name, full, err)
	}
	return &gcsReader{
		ctx: ctx, bucket: b, full: full, size: response.ContentLength, version: generation,
		modTime: lastModified(response), body: response.Body,
	}, nil
}

// gcsReader reads an object (see GCS.Open).
type gcsReader struct {
	ctx     context.Context
	bucket  *GCS
	full    string
	size    int64
	version string
	modTime time.Time
	pos     int64
	body    io.ReadCloser // open at pos; nil after a seek
}

func (r *gcsReader) Size() int64        { return r.size }
func (r *gcsReader) Version() string    { return r.version }
func (r *gcsReader) ModTime() time.Time { return r.modTime }

// Read reads on, asking for the rest of the object from the position after a seek, of the same generation.
func (r *gcsReader) Read(buf []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	if r.body == nil {
		query := url.Values{"alt": {"media"}, "generation": {r.version}}
		header := http.Header{"Range": {fmt.Sprintf("bytes=%d-", r.pos)}}
		address := r.bucket.objectURL(r.full, query)
		response, err := r.bucket.client.do(r.ctx, http.MethodGet, address, header, nil) //nolint:bodyclose // Close
		if err != nil {
			return 0, fmt.Errorf("gcs get %s/%s: %w", r.bucket.name, r.full, err)
		}
		r.body = response.Body
	}
	n, err := r.body.Read(buf)
	r.pos += int64(n)
	if errors.Is(err, io.EOF) && r.pos < r.size {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// Seek moves the position; the next Read asks for the range from there.
func (r *gcsReader) Seek(offset int64, whence int) (int64, error) {
	pos := offset
	switch whence {
	case io.SeekCurrent:
		pos += r.pos
	case io.SeekEnd:
		pos += r.size
	}
	if pos < 0 {
		return 0, errors.New("gcs: seek before the start")
	}
	if pos != r.pos && r.body != nil {
		r.body.Close()
		r.body = nil
	}
	r.pos = pos
	return pos, nil
}

// Close ends the reading.
func (r *gcsReader) Close() error {
	if r.body == nil {
		return nil
	}
	err := r.body.Close()
	r.body = nil
	return err
}
