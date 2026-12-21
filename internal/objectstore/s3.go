package objectstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/camus-cms/camus/internal/transport"
)

// S3Options say how to reach S3.
type S3Options struct {
	// Region of the bucket; empty: from the environment (AWS_REGION, ~/.aws/config).
	Region string
	// Endpoint of an S3-compatible server (MinIO, Ceph, R2: "https://minio.example.org:9000"); empty: AWS.
	Endpoint string
	// PathStyle addresses the bucket in the path (endpoint/bucket/key) instead of in the host name, as MinIO wants.
	PathStyle bool
	// PartSize: an object larger than this goes up in parts of this size (default 32 MiB, at least 5 MiB on AWS).
	PartSize int64
	// Credentials: nil takes them as every AWS program does (the environment, the role of the pod or of the machine).
	Credentials aws.CredentialsProvider
}

// defaultPartSize is the size of the parts of a large object.
const defaultPartSize = 32 << 20

// maxCopySize is the largest object a copy takes in one request.
const maxCopySize = 5 << 30

// S3Client is a connection to S3, which every bucket of the server shares.
type S3Client struct {
	api      *s3.Client
	partSize int64
}

// NewS3Client connects to S3 as options say. The checksums of requests and responses are only those S3 requires:
// S3-compatible servers do not all know the newer ones, and every object of a release is checked against its hash
// anyway.
func NewS3Client(ctx context.Context, options S3Options) (*S3Client, error) {
	load := []func(*awsconfig.LoadOptions) error{awsconfig.WithHTTPClient(awshttp.NewBuildableClient().
		WithTransportOptions(func(t *http.Transport) { t.TLSClientConfig = transport.Client(t.TLSClientConfig) }))}
	if options.Region != "" {
		load = append(load, awsconfig.WithRegion(options.Region))
	}
	if options.Credentials != nil {
		load = append(load, awsconfig.WithCredentialsProvider(options.Credentials))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, load...)
	if err != nil {
		return nil, fmt.Errorf("s3: %w", err)
	}
	if cfg.Region == "" {
		return nil, errors.New("s3: no region; set s3.region or AWS_REGION (us-east-1 for most S3-compatible servers)")
	}
	cfg.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	cfg.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
	api := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if options.Endpoint != "" {
			o.BaseEndpoint = aws.String(options.Endpoint)
		}
		o.UsePathStyle = options.PathStyle
		o.DisableLogOutputChecksumValidationSkipped = true
	})
	partSize := options.PartSize
	if partSize <= 0 {
		partSize = defaultPartSize
	}
	return &S3Client{api: api, partSize: partSize}, nil
}

// Bucket is the bucket name with the objects below prefix ("" for the whole bucket).
func (c *S3Client) Bucket(name, prefix string) *S3 {
	return &S3{client: c, bucket: name, prefix: strings.Trim(prefix, "/")}
}

// S3 keeps the objects in a bucket of S3, below a prefix (see Bucket); it is a Remote.
type S3 struct {
	client         *S3Client
	bucket, prefix string
}

var _ Remote = (*S3)(nil)

func (b *S3) String() string {
	return Location{Service: ServiceS3, Bucket: b.bucket, Prefix: b.prefix}.String()
}

// key is the key in the bucket of a key of the store.
func (b *S3) key(key string) (string, error) { return joinKey(b.prefix, key) }

// dirPrefix is the prefix in the bucket of what lies below dir ("" for the top of the store).
func (b *S3) dirPrefix(dir string) (string, error) { return joinDir(b.prefix, dir) }

// status is the HTTP status of the answer that failed a request (0 for none).
func status(err error) int {
	var response *smithyhttp.ResponseError
	if errors.As(err, &response) {
		return response.HTTPStatusCode()
	}
	return 0
}

// code is the error code S3 answered with ("" for none).
func code(err error) string {
	var api smithy.APIError
	if errors.As(err, &api) {
		return api.ErrorCode()
	}
	return ""
}

func notFound(err error) bool {
	return status(err) == http.StatusNotFound || code(err) == "NoSuchKey" || code(err) == "NotFound"
}

// conflict: another conditional write of the key was under way; S3 asks to try again.
func conflict(err error) bool {
	return status(err) == http.StatusConflict || code(err) == "ConditionalRequestConflict"
}

func preconditionFailed(err error) bool {
	return status(err) == http.StatusPreconditionFailed || code(err) == "PreconditionFailed"
}

// retryConflicts runs write again, a few times, while S3 answers that another conditional write was under way.
func retryConflicts(ctx context.Context, write func() error) error {
	var err error
	for attempt := range 5 {
		if err = write(); !conflict(err) {
			return err
		}
		if err := sleep(ctx, time.Duration(attempt+1)*50*time.Millisecond); err != nil {
			return err
		}
	}
	return err
}

// Get reads an object.
func (b *S3) Get(ctx context.Context, key string) (*Object, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	out, err := b.client.api.GetObject(ctx, &s3.GetObjectInput{Bucket: &b.bucket, Key: &full})
	if notFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("s3 get %s: %w", full, err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("s3 get %s: %w", full, err)
	}
	return &Object{Data: data, Version: aws.ToString(out.ETag), ModTime: aws.ToTime(out.LastModified)}, nil
}

// GetChanged reads an object unless it is still the version given (If-None-Match), and then returns nil.
func (b *S3) GetChanged(ctx context.Context, key, version string) (*Object, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	input := &s3.GetObjectInput{Bucket: &b.bucket, Key: &full}
	if version != "" {
		input.IfNoneMatch = aws.String(version)
	}
	out, err := b.client.api.GetObject(ctx, input)
	if status(err) == http.StatusNotModified {
		return nil, nil
	}
	if notFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("s3 get %s: %w", full, err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("s3 get %s: %w", full, err)
	}
	return &Object{Data: data, Version: aws.ToString(out.ETag), ModTime: aws.ToTime(out.LastModified)}, nil
}

// put writes an object with the conditions of the input.
func (b *S3) put(ctx context.Context, key string, data []byte, input s3.PutObjectInput) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	input.Bucket, input.Key, input.ContentLength = &b.bucket, &full, aws.Int64(int64(len(data)))
	return retryConflicts(ctx, func() error {
		input.Body = bytes.NewReader(data)
		_, err := b.client.api.PutObject(ctx, &input)
		return err
	})
}

// Put writes an object.
func (b *S3) Put(ctx context.Context, key string, data []byte) error {
	if err := b.put(ctx, key, data, s3.PutObjectInput{}); err != nil {
		return fmt.Errorf("s3 put %s: %w", key, err)
	}
	return nil
}

// Create writes an object only where there is none (If-None-Match: *).
func (b *S3) Create(ctx context.Context, key string, data []byte) error {
	err := b.put(ctx, key, data, s3.PutObjectInput{IfNoneMatch: aws.String("*")})
	if preconditionFailed(err) || conflict(err) {
		return ErrExists
	}
	if err != nil {
		return fmt.Errorf("s3 create %s: %w", key, err)
	}
	return nil
}

// Replace writes an object only if its ETag is still version (If-Match).
func (b *S3) Replace(ctx context.Context, key string, data []byte, version string) error {
	err := b.put(ctx, key, data, s3.PutObjectInput{IfMatch: aws.String(version)})
	if preconditionFailed(err) || notFound(err) || conflict(err) {
		return ErrChanged
	}
	if err != nil {
		return fmt.Errorf("s3 replace %s: %w", key, err)
	}
	return nil
}

// Delete removes an object.
func (b *S3) Delete(ctx context.Context, key string) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	_, err = b.client.api.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &b.bucket, Key: &full})
	if err != nil && !notFound(err) {
		return fmt.Errorf("s3 delete %s: %w", full, err)
	}
	return nil
}

// DeleteAll removes every object below dir.
func (b *S3) DeleteAll(ctx context.Context, dir string) error {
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

// List names the objects and the prefixes that lie directly in dir.
func (b *S3) List(ctx context.Context, dir string) ([]Entry, error) {
	prefix, err := b.dirPrefix(dir)
	if err != nil {
		return nil, err
	}
	var out []Entry
	pages := s3.NewListObjectsV2Paginator(b.client.api, &s3.ListObjectsV2Input{
		Bucket: &b.bucket, Prefix: &prefix, Delimiter: aws.String("/"),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("s3 list %s: %w", prefix, err)
		}
		for _, common := range page.CommonPrefixes {
			name := strings.TrimSuffix(strings.TrimPrefix(aws.ToString(common.Prefix), prefix), "/")
			if name != "" {
				out = append(out, Entry{Name: name, Dir: true})
			}
		}
		for _, object := range page.Contents {
			name := strings.TrimPrefix(aws.ToString(object.Key), prefix)
			if name == "" || strings.Contains(name, "/") {
				continue
			}
			out = append(out, Entry{
				Name: name, Size: aws.ToInt64(object.Size), ModTime: aws.ToTime(object.LastModified),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Walk calls fn for every object below dir ("" for every object of the store), with its key in the store, its size, the
// time it was written and its ETag, in the order of the keys.
func (b *S3) Walk(ctx context.Context, dir string, fn func(key string, info Info) error) error {
	prefix, err := b.dirPrefix(dir)
	if err != nil {
		return err
	}
	pages := s3.NewListObjectsV2Paginator(b.client.api, &s3.ListObjectsV2Input{Bucket: &b.bucket, Prefix: &prefix})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return fmt.Errorf("s3 list %s: %w", prefix, err)
		}
		for _, object := range page.Contents {
			key := aws.ToString(object.Key)
			if b.prefix != "" {
				key = strings.TrimPrefix(key, b.prefix+"/")
			}
			info := Info{
				Size:    aws.ToInt64(object.Size),
				ModTime: aws.ToTime(object.LastModified),
				Version: aws.ToString(object.ETag),
			}
			if err := fn(key, info); err != nil {
				return err
			}
		}
	}
	return nil
}

// Lock takes the lock object of the key (<key>.lock), made with Create (see lockRemote).
func (b *S3) Lock(ctx context.Context, key string) (func(), error) { return lockRemote(ctx, b, key) }

// Head tells the size, the age and the version of an object without reading it.
func (b *S3) Head(ctx context.Context, key string) (*Info, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	out, err := b.client.api.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &b.bucket, Key: &full})
	if notFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("s3 head %s: %w", full, err)
	}
	return &Info{
		Size: aws.ToInt64(out.ContentLength), ModTime: aws.ToTime(out.LastModified), Version: aws.ToString(out.ETag),
		RetainedUntil: aws.ToTime(out.ObjectLockRetainUntilDate).UTC(),
		Held:          out.ObjectLockLegalHoldStatus == types.ObjectLockLegalHoldStatusOn,
	}, nil
}

// Touch makes an object new again (a copy onto itself), so that its age begins anew. ErrNotFound: it is not there;
// an object too large to copy in one request is reported as an error.
func (b *S3) Touch(ctx context.Context, key string, size int64) error {
	if size > maxCopySize {
		return fmt.Errorf("s3 touch %s: %d bytes are too many to copy in one request", key, size)
	}
	full, err := b.key(key)
	if err != nil {
		return err
	}
	_, err = b.client.api.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket: &b.bucket, Key: &full, CopySource: aws.String(b.bucket + "/" + full),
		MetadataDirective: types.MetadataDirectiveReplace,
	})
	if notFound(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("s3 touch %s: %w", full, err)
	}
	return nil
}

// Write writes the content of file (size bytes) to the key if match holds (If-Match, If-None-Match): in one request up
// to the part size, in parts beyond it (see Remote.Write).
func (b *S3) Write(ctx context.Context, key string, file io.ReaderAt, size int64, match string) (*Info, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	var conditions s3Conditions
	switch match {
	case Always:
	case Absent:
		conditions.ifNoneMatch = aws.String("*")
	default:
		conditions.ifMatch = aws.String(match)
	}
	var tag *string
	if size <= b.client.partSize {
		err = retryConflicts(ctx, func() error {
			out, err := b.client.api.PutObject(ctx, &s3.PutObjectInput{
				Bucket: &b.bucket, Key: &full, Body: io.NewSectionReader(file, 0, size), ContentLength: aws.Int64(size),
				IfMatch: conditions.ifMatch, IfNoneMatch: conditions.ifNoneMatch,
			})
			if err == nil {
				tag = out.ETag
			}
			return err
		})
	} else {
		tag, err = b.putParts(ctx, full, file, size, conditions)
	}
	switch {
	case err == nil:
		return &Info{Size: size, ModTime: time.Now().UTC(), Version: aws.ToString(tag)}, nil
	case match == Absent && (preconditionFailed(err) || conflict(err)):
		return nil, ErrExists
	case match != Always && (preconditionFailed(err) || notFound(err) || conflict(err)):
		return nil, ErrChanged
	}
	return nil, fmt.Errorf("s3 put %s: %w", full, err)
}

// s3Conditions are the conditions of a write (nil: none).
type s3Conditions struct{ ifMatch, ifNoneMatch *string }

// putParts writes a large object in parts (a multipart upload) under the conditions given, which hold when it is
// completed, and gives the upload up when a part fails. It returns the ETag of the object.
func (b *S3) putParts(
	ctx context.Context, full string, file io.ReaderAt, size int64, conditions s3Conditions,
) (*string, error) {
	api := b.client.api
	created, err := api.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: &b.bucket, Key: &full})
	if err != nil {
		return nil, err
	}
	upload := created.UploadId
	abort := func(err error) (*string, error) {
		_, _ = api.AbortMultipartUpload(context.WithoutCancel(ctx), &s3.AbortMultipartUploadInput{
			Bucket: &b.bucket, Key: &full, UploadId: upload,
		})
		return nil, err
	}
	var parts []types.CompletedPart
	for offset, number := int64(0), int32(1); offset < size; offset, number = offset+b.client.partSize, number+1 {
		length := min(b.client.partSize, size-offset)
		part, err := api.UploadPart(ctx, &s3.UploadPartInput{
			Bucket: &b.bucket, Key: &full, UploadId: upload, PartNumber: aws.Int32(number),
			Body: io.NewSectionReader(file, offset, length), ContentLength: aws.Int64(length),
		})
		if err != nil {
			return abort(err)
		}
		parts = append(parts, types.CompletedPart{ETag: part.ETag, PartNumber: aws.Int32(number)})
	}
	done, err := api.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: &b.bucket, Key: &full, UploadId: upload, MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
		IfMatch: conditions.ifMatch, IfNoneMatch: conditions.ifNoneMatch,
	})
	if err != nil {
		return abort(err)
	}
	return done.ETag, nil
}

// Open opens an object for reading, with seeking.
func (b *S3) Open(ctx context.Context, key string) (Reader, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	out, err := b.client.api.GetObject(ctx, &s3.GetObjectInput{Bucket: &b.bucket, Key: &full})
	if notFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("s3 get %s: %w", full, err)
	}
	return &s3Reader{
		ctx: ctx, bucket: b, key: full, size: aws.ToInt64(out.ContentLength), version: aws.ToString(out.ETag),
		modTime: aws.ToTime(out.LastModified), body: out.Body,
	}, nil
}

// s3Reader reads an object of S3 (see S3.Open).
type s3Reader struct {
	ctx     context.Context
	bucket  *S3
	key     string
	size    int64
	version string
	modTime time.Time
	pos     int64
	body    io.ReadCloser // open at pos; nil after a seek
}

// Size is the length of the object.
func (r *s3Reader) Size() int64 { return r.size }

// Version is the version of the object (its ETag).
func (r *s3Reader) Version() string { return r.version }

// ModTime is when the object was written.
func (r *s3Reader) ModTime() time.Time { return r.modTime }

// Read reads on, asking for the rest of the object from the position after a seek.
func (r *s3Reader) Read(buf []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	if r.body == nil {
		out, err := r.bucket.client.api.GetObject(r.ctx, &s3.GetObjectInput{
			Bucket: &r.bucket.bucket, Key: &r.key, Range: aws.String(fmt.Sprintf("bytes=%d-", r.pos)),
			IfMatch: aws.String(r.version), // the same object as before the seek
		})
		if err != nil {
			return 0, fmt.Errorf("s3 get %s: %w", r.key, err)
		}
		r.body = out.Body
	}
	n, err := r.body.Read(buf)
	r.pos += int64(n)
	if errors.Is(err, io.EOF) && r.pos < r.size {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// Seek moves the position; the next Read asks for the range from there.
func (r *s3Reader) Seek(offset int64, whence int) (int64, error) {
	pos := offset
	switch whence {
	case io.SeekCurrent:
		pos += r.pos
	case io.SeekEnd:
		pos += r.size
	}
	if pos < 0 {
		return 0, errors.New("s3: seek before the start")
	}
	if pos != r.pos && r.body != nil {
		r.body.Close()
		r.body = nil
	}
	r.pos = pos
	return pos, nil
}

// Close ends the reading.
func (r *s3Reader) Close() error {
	if r.body == nil {
		return nil
	}
	err := r.body.Close()
	r.body = nil
	return err
}
