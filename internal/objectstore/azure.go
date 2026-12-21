package objectstore

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/streaming"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/bloberror"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blockblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/container"

	"github.com/camus-cms/camus/internal/transport"
)

// AzureOptions say how to reach Azure Blob Storage.
type AzureOptions struct {
	// Account is the storage account of the locations that name none (azblob://container/prefix).
	Account string
	// Endpoint of the Blob service of Account; empty: https://<account>.blob.core.windows.net. Azurite, the emulator:
	// http://127.0.0.1:10000/devstoreaccount1. Another account is reached at the same endpoint with its name in place
	// of that of Account (see ForAccount).
	Endpoint string
	// PartSize: an object larger than this goes up in blocks of this size (default 32 MiB).
	PartSize int64
	// Key is the key of the account; empty: the one of AZURE_STORAGE_KEY, and without it the identity Azure gives the
	// program (DefaultAzureCredential: a workload or managed identity, AZURE_CLIENT_ID with AZURE_CLIENT_SECRET, the
	// Azure CLI).
	Key string
}

// ForAccount are the options of the storage account a location names (azblob://container@account/prefix): those of
// Account for "" or Account itself. Another account lies at the endpoint of Account with its name in place of that of
// Account, in the host (https://<account>.blob.core.windows.net, a private endpoint, another cloud of Azure) or in the
// path (Azurite); it is reached with the identity Azure gives the program, since the key belongs to Account.
func (o AzureOptions) ForAccount(account string) (AzureOptions, error) {
	if account == "" || account == o.Account {
		return o, nil
	}
	options := o
	options.Account, options.Key = account, ""
	if o.Endpoint == "" {
		return options, nil
	}
	endpoint, err := url.Parse(o.Endpoint)
	if err == nil && o.Account != "" {
		path := strings.Trim(endpoint.Path, "/")
		if first, rest, _ := strings.Cut(endpoint.Host, "."); first == o.Account && rest != "" {
			endpoint.Host = account + "." + rest
			options.Endpoint = endpoint.String()
			return options, nil
		} else if parent, last := pathBase(path); last == o.Account {
			endpoint.Path = "/" + strings.TrimPrefix(parent+"/"+account, "/")
			options.Endpoint = endpoint.String()
			return options, nil
		}
	}
	return AzureOptions{}, fmt.Errorf("azure.endpoint %s does not name the storage account %q in its host or its "+
		"path, so the account %s cannot be found there", o.Endpoint, o.Account, account)
}

// pathBase splits a path at its last "/".
func pathBase(path string) (string, string) {
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[:i], path[i+1:]
	}
	return "", path
}

// AzureClient is a connection to a storage account of Azure, which every container of the server in that account
// shares.
type AzureClient struct {
	api      *azblob.Client
	partSize int64
}

// NewAzureClient connects to the storage account options name.
func NewAzureClient(options AzureOptions) (*AzureClient, error) {
	if options.Account == "" {
		return nil, errors.New("azure: no storage account; set azure.account")
	}
	endpoint := options.Endpoint
	if endpoint == "" {
		endpoint = "https://" + options.Account + ".blob.core.windows.net"
	}
	endpoint = strings.TrimSuffix(endpoint, "/") + "/"
	key := options.Key
	if key == "" {
		key = os.Getenv("AZURE_STORAGE_KEY")
	}
	var api *azblob.Client
	// The requests of the blobs and those of the tokens of the identity, over the TLS of package transport.
	client := azcore.ClientOptions{Transport: transport.HTTPClient(0)}
	if key != "" {
		credential, err := azblob.NewSharedKeyCredential(options.Account, key)
		if err != nil {
			return nil, fmt.Errorf("azure: the key of the account: %w", err)
		}
		api, err = azblob.NewClientWithSharedKeyCredential(
			endpoint, credential, &azblob.ClientOptions{ClientOptions: client})
		if err != nil {
			return nil, fmt.Errorf("azure: %w", err)
		}
	} else {
		credential, err := azidentity.NewDefaultAzureCredential(&azidentity.DefaultAzureCredentialOptions{
			ClientOptions: client,
		})
		if err != nil {
			return nil, fmt.Errorf("azure: no key of the account (AZURE_STORAGE_KEY) and no identity: %w", err)
		}
		if api, err = azblob.NewClient(endpoint, credential, &azblob.ClientOptions{ClientOptions: client}); err != nil {
			return nil, fmt.Errorf("azure: %w", err)
		}
	}
	partSize := options.PartSize
	if partSize <= 0 {
		partSize = defaultPartSize
	}
	return &AzureClient{api: api, partSize: partSize}, nil
}

// Bucket is the container name with the blobs below prefix ("" for the whole container).
func (c *AzureClient) Bucket(name, prefix string) *Azure {
	return &Azure{
		client: c, container: c.api.ServiceClient().NewContainerClient(name), name: name,
		prefix: strings.Trim(prefix, "/"),
	}
}

// Azure keeps the objects as block blobs in a container of Azure Blob Storage, below a prefix (see Bucket); it is a
// Remote.
type Azure struct {
	client       *AzureClient
	container    *container.Client
	name, prefix string
	account      string // the account the location named, for String; "" for that of the options
}

var _ Remote = (*Azure)(nil)

func (b *Azure) String() string {
	return Location{Service: ServiceAzure, Bucket: b.name, Account: b.account, Prefix: b.prefix}.String()
}

// key is the name in the container of a key of the store.
func (b *Azure) key(key string) (string, error) { return joinKey(b.prefix, key) }

// azureStatus is the HTTP status of the answer that failed a request (0 for none).
func azureStatus(err error) int {
	var response *azcore.ResponseError
	if errors.As(err, &response) {
		return response.StatusCode
	}
	return 0
}

// blobMissing: the blob is not there (but the container is).
func blobMissing(err error) bool {
	return bloberror.HasCode(err, bloberror.BlobNotFound) ||
		azureStatus(err) == http.StatusNotFound && !bloberror.HasCode(err, bloberror.ContainerNotFound)
}

// conditionFailed: a condition of the request (If-Match, If-None-Match) did not hold.
func conditionFailed(err error) bool {
	return azureStatus(err) == http.StatusPreconditionFailed || bloberror.HasCode(err, bloberror.ConditionNotMet)
}

// etag is the version of an ETag Azure answered with.
func etag(tag *azcore.ETag) string {
	if tag == nil {
		return ""
	}
	return string(*tag)
}

// listedETag is the version of an ETag of a listing, which Azure gives without the quotes of its header.
func listedETag(tag *azcore.ETag) string {
	version := etag(tag)
	if version != "" && !strings.HasPrefix(version, `"`) {
		return `"` + version + `"`
	}
	return version
}

func timeOf(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return at.UTC()
}

// Get reads an object.
func (b *Azure) Get(ctx context.Context, key string) (*Object, error) {
	return b.get(ctx, key, nil)
}

// GetChanged reads an object unless it is still the version given (If-None-Match), and then returns nil.
func (b *Azure) GetChanged(ctx context.Context, key, version string) (*Object, error) {
	if version == "" {
		return b.get(ctx, key, nil)
	}
	tag := azcore.ETag(version)
	return b.get(ctx, key, &blob.ModifiedAccessConditions{IfNoneMatch: &tag})
}

func (b *Azure) get(ctx context.Context, key string, conditions *blob.ModifiedAccessConditions) (*Object, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	var response *http.Response // the SDK takes 304 for a success, with an empty body
	out, err := b.container.NewBlobClient(full).DownloadStream(policy.WithCaptureResponse(ctx, &response),
		&blob.DownloadStreamOptions{AccessConditions: &blob.AccessConditions{ModifiedAccessConditions: conditions}})
	if blobMissing(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("azure get %s/%s: %w", b.name, full, err)
	}
	if out.Body == nil || response != nil && response.StatusCode == http.StatusNotModified {
		if out.Body != nil {
			out.Body.Close()
		}
		return nil, nil // still the version given
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("azure get %s/%s: %w", b.name, full, err)
	}
	return &Object{Data: data, Version: etag(out.ETag), ModTime: timeOf(out.LastModified)}, nil
}

// upload writes an object in one request, under the conditions given.
func (b *Azure) upload(ctx context.Context, key string, data []byte, conditions *blob.ModifiedAccessConditions) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	_, err = b.container.NewBlockBlobClient(full).Upload(ctx, streaming.NopCloser(bytes.NewReader(data)),
		&blockblob.UploadOptions{AccessConditions: &blob.AccessConditions{ModifiedAccessConditions: conditions}})
	return err
}

// Put writes an object.
func (b *Azure) Put(ctx context.Context, key string, data []byte) error {
	if err := b.upload(ctx, key, data, nil); err != nil {
		return fmt.Errorf("azure put %s: %w", key, err)
	}
	return nil
}

// Create writes an object only where there is none (If-None-Match: *).
func (b *Azure) Create(ctx context.Context, key string, data []byte) error {
	anyTag := azcore.ETagAny
	err := b.upload(ctx, key, data, &blob.ModifiedAccessConditions{IfNoneMatch: &anyTag})
	if conditionFailed(err) || bloberror.HasCode(err, bloberror.BlobAlreadyExists) {
		return ErrExists
	}
	if err != nil {
		return fmt.Errorf("azure create %s: %w", key, err)
	}
	return nil
}

// Replace writes an object only if its ETag is still version (If-Match).
func (b *Azure) Replace(ctx context.Context, key string, data []byte, version string) error {
	tag := azcore.ETag(version)
	err := b.upload(ctx, key, data, &blob.ModifiedAccessConditions{IfMatch: &tag})
	if conditionFailed(err) || blobMissing(err) {
		return ErrChanged
	}
	if err != nil {
		return fmt.Errorf("azure replace %s: %w", key, err)
	}
	return nil
}

// Delete removes an object.
func (b *Azure) Delete(ctx context.Context, key string) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	_, err = b.container.NewBlobClient(full).Delete(ctx, nil)
	if err != nil && !blobMissing(err) {
		return fmt.Errorf("azure delete %s/%s: %w", b.name, full, err)
	}
	return nil
}

// DeleteAll removes every object below dir.
func (b *Azure) DeleteAll(ctx context.Context, dir string) error {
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
func (b *Azure) List(ctx context.Context, dir string) ([]Entry, error) {
	prefix, err := joinDir(b.prefix, dir)
	if err != nil {
		return nil, err
	}
	var out []Entry
	pages := b.container.NewListBlobsHierarchyPager("/", &container.ListBlobsHierarchyOptions{Prefix: &prefix})
	for pages.More() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("azure list %s/%s: %w", b.name, prefix, err)
		}
		if page.Segment == nil {
			continue
		}
		for _, common := range page.Segment.BlobPrefixes {
			if common.Name == nil {
				continue
			}
			if name := strings.TrimSuffix(strings.TrimPrefix(*common.Name, prefix), "/"); name != "" {
				out = append(out, Entry{Name: name, Dir: true})
			}
		}
		for _, item := range page.Segment.BlobItems {
			if item.Name == nil {
				continue
			}
			name := strings.TrimPrefix(*item.Name, prefix)
			if name == "" || strings.Contains(name, "/") {
				continue
			}
			entry := Entry{Name: name}
			if item.Properties != nil {
				entry.ModTime = timeOf(item.Properties.LastModified)
				if item.Properties.ContentLength != nil {
					entry.Size = *item.Properties.ContentLength
				}
			}
			out = append(out, entry)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Walk calls fn for every object below dir, in the order of the keys.
func (b *Azure) Walk(ctx context.Context, dir string, fn func(key string, info Info) error) error {
	prefix, err := joinDir(b.prefix, dir)
	if err != nil {
		return err
	}
	pages := b.container.NewListBlobsFlatPager(&container.ListBlobsFlatOptions{Prefix: &prefix})
	for pages.More() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return fmt.Errorf("azure list %s/%s: %w", b.name, prefix, err)
		}
		if page.Segment == nil {
			continue
		}
		for _, item := range page.Segment.BlobItems {
			if item.Name == nil {
				continue
			}
			key := *item.Name
			if b.prefix != "" {
				key = strings.TrimPrefix(key, b.prefix+"/")
			}
			var info Info
			if item.Properties != nil {
				info.ModTime, info.Version = timeOf(item.Properties.LastModified), listedETag(item.Properties.ETag)
				if item.Properties.ContentLength != nil {
					info.Size = *item.Properties.ContentLength
				}
			}
			if err := fn(key, info); err != nil {
				return err
			}
		}
	}
	return nil
}

// Lock takes the lock object of the key (<key>.lock), made with Create (see lockRemote).
func (b *Azure) Lock(ctx context.Context, key string) (func(), error) { return lockRemote(ctx, b, key) }

// Head tells the size, the age and the version of an object without reading it.
func (b *Azure) Head(ctx context.Context, key string) (*Info, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	out, err := b.container.NewBlobClient(full).GetProperties(ctx, nil)
	if blobMissing(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("azure head %s/%s: %w", b.name, full, err)
	}
	info := &Info{
		ModTime: timeOf(out.LastModified), Version: etag(out.ETag),
		RetainedUntil: timeOf(out.ImmutabilityPolicyExpiresOn), Held: out.LegalHold != nil && *out.LegalHold,
	}
	if out.ContentLength != nil {
		info.Size = *out.ContentLength
	}
	return info, nil
}

// Touch makes an object new again: setting its metadata changes the time it was written. ErrNotFound: it is not
// there.
func (b *Azure) Touch(ctx context.Context, key string, _ int64) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = b.container.NewBlobClient(full).SetMetadata(ctx, map[string]*string{"touched": &now}, nil)
	if blobMissing(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("azure touch %s/%s: %w", b.name, full, err)
	}
	return nil
}

// Write writes the content of file (size bytes) to the key if match holds (If-Match, If-None-Match): in one request up
// to the part size, in blocks beyond it, which the condition holds for when they are committed (see Remote.Write).
// Blocks of an upload that broke off are never committed, and Azure removes them after a week.
func (b *Azure) Write(ctx context.Context, key string, file io.ReaderAt, size int64, match string) (*Info, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	conditions := &blob.AccessConditions{ModifiedAccessConditions: &blob.ModifiedAccessConditions{}}
	switch match {
	case Always:
	case Absent:
		anyTag := azcore.ETagAny
		conditions.ModifiedAccessConditions.IfNoneMatch = &anyTag
	default:
		tag := azcore.ETag(match)
		conditions.ModifiedAccessConditions.IfMatch = &tag
	}
	api := b.container.NewBlockBlobClient(full)
	var tag *azcore.ETag
	var written *time.Time
	if size <= b.client.partSize {
		out, uploadErr := api.Upload(ctx, streaming.NopCloser(io.NewSectionReader(file, 0, size)),
			&blockblob.UploadOptions{AccessConditions: conditions})
		tag, written, err = out.ETag, out.LastModified, uploadErr
	} else {
		var blocks []string
		for offset, number := int64(0), 0; offset < size && err == nil; number++ {
			length := min(b.client.partSize, size-offset)
			id := base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "block-%08d", number)) // all of one length
			_, err = api.StageBlock(ctx, id, streaming.NopCloser(io.NewSectionReader(file, offset, length)), nil)
			blocks = append(blocks, id)
			offset += length
		}
		if err == nil {
			out, commitErr := api.CommitBlockList(ctx, blocks,
				&blockblob.CommitBlockListOptions{AccessConditions: conditions})
			tag, written, err = out.ETag, out.LastModified, commitErr
		}
	}
	switch {
	case err == nil:
		return &Info{Size: size, ModTime: timeOf(written), Version: etag(tag)}, nil
	case match == Absent && (conditionFailed(err) || bloberror.HasCode(err, bloberror.BlobAlreadyExists)):
		return nil, ErrExists
	case match != Always && (conditionFailed(err) || blobMissing(err)):
		return nil, ErrChanged
	}
	return nil, fmt.Errorf("azure put %s/%s: %w", b.name, full, err)
}

// Open opens an object for reading, with seeking.
func (b *Azure) Open(ctx context.Context, key string) (Reader, error) {
	full, err := b.key(key)
	if err != nil {
		return nil, err
	}
	api := b.container.NewBlobClient(full)
	out, err := api.DownloadStream(ctx, nil)
	if blobMissing(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("azure get %s/%s: %w", b.name, full, err)
	}
	reader := &azureReader{
		ctx: ctx, api: api, name: b.name + "/" + full, version: etag(out.ETag), modTime: timeOf(out.LastModified),
		body: out.Body,
	}
	if out.ContentLength != nil {
		reader.size = *out.ContentLength
	}
	return reader, nil
}

// azureReader reads a blob (see Azure.Open).
type azureReader struct {
	ctx     context.Context
	api     *blob.Client
	name    string
	size    int64
	version string
	modTime time.Time
	pos     int64
	body    io.ReadCloser // open at pos; nil after a seek
}

func (r *azureReader) Size() int64        { return r.size }
func (r *azureReader) Version() string    { return r.version }
func (r *azureReader) ModTime() time.Time { return r.modTime }

// Read reads on, asking for the rest of the blob from the position after a seek.
func (r *azureReader) Read(buf []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	if r.body == nil {
		tag := azcore.ETag(r.version) // the same blob as before the seek
		out, err := r.api.DownloadStream(r.ctx, &blob.DownloadStreamOptions{
			Range: blob.HTTPRange{Offset: r.pos},
			AccessConditions: &blob.AccessConditions{
				ModifiedAccessConditions: &blob.ModifiedAccessConditions{IfMatch: &tag},
			},
		})
		if err != nil {
			return 0, fmt.Errorf("azure get %s: %w", r.name, err)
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
func (r *azureReader) Seek(offset int64, whence int) (int64, error) {
	pos := offset
	switch whence {
	case io.SeekCurrent:
		pos += r.pos
	case io.SeekEnd:
		pos += r.size
	}
	if pos < 0 {
		return 0, errors.New("azure: seek before the start")
	}
	if pos != r.pos && r.body != nil {
		r.body.Close()
		r.body = nil
	}
	r.pos = pos
	return pos, nil
}

// Close ends the reading.
func (r *azureReader) Close() error {
	if r.body == nil {
		return nil
	}
	err := r.body.Close()
	r.body = nil
	return err
}
