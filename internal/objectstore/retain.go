package objectstore

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // G501: see md5Of
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/streaming"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/bloberror"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blockblob"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Retaining is a bucket that keeps objects immutable for a time (WORM, write once read many): a bucket of S3 with
// Object Lock, a container of Azure with immutable storage with versioning, a bucket of Google Cloud Storage with
// object retention. An object created with a retention can be neither changed nor removed before it ends, by nobody,
// the owner of the account included: S3 keeps it in the mode COMPLIANCE, Azure under a locked immutability policy of
// its own, Google under a locked retention of its own. What a deletion leaves of it depends on the service: S3 hides it
// behind a delete marker and keeps the version; Azure and Google refuse it. A legal hold keeps an object so beyond its
// retention, until it is lifted: S3 and Azure call it so, Google a temporary hold.
type Retaining interface {
	Remote
	// CheckRetention says whether the bucket can retain objects (nil), or why not.
	CheckRetention(ctx context.Context) error
	// CreateRetained writes an object only where there is none (ErrExists: there is one), immutable until the time
	// given, and beyond as long as it is held (see Hold).
	CreateRetained(ctx context.Context, key string, data []byte, until time.Time, held bool) error
	// ExtendRetention lengthens the retention of an object to the time given, to the second (ErrNotFound: there is
	// none). One retained as long or longer keeps its retention: a retention can only be lengthened.
	ExtendRetention(ctx context.Context, key string, until time.Time) error
	// Hold puts a legal hold on an object, or lifts it (held false): as long as it has one, it can be neither changed
	// nor removed, whenever its retention ends (ErrNotFound: there is none). A hold has no end of its own; whoever may
	// hold objects in the bucket may lift it.
	Hold(ctx context.Context, key string, held bool) error
}

// lengthens tells whether a retention until the time given, rounded up to the second, is longer than that of the
// object, and returns it rounded.
func lengthens(info *Info, until time.Time) (time.Time, bool) {
	rounded := until.UTC().Truncate(time.Second)
	if rounded.Before(until) {
		rounded = rounded.Add(time.Second)
	}
	return rounded, info.RetainedUntil.Before(rounded)
}

var (
	_ Retaining = (*S3)(nil)
	_ Retaining = (*Azure)(nil)
	_ Retaining = (*GCS)(nil)
)

// md5Of is the checksum S3 and Azure ask for with an object they are to retain, and Google checks with every upload (a
// check of the transfer, no protection).
func md5Of(data []byte) []byte {
	sum := md5.Sum(data) //nolint:gosec // G401: the checksum the services ask for, no protection
	return sum[:]
}

// CheckRetention asks whether the bucket has Object Lock.
func (b *S3) CheckRetention(ctx context.Context) error {
	out, err := b.client.api.GetObjectLockConfiguration(ctx, &s3.GetObjectLockConfigurationInput{Bucket: &b.bucket})
	if code(err) == "ObjectLockConfigurationNotFoundError" ||
		err == nil && (out.ObjectLockConfiguration == nil ||
			out.ObjectLockConfiguration.ObjectLockEnabled != types.ObjectLockEnabledEnabled) {
		return fmt.Errorf("%s has no Object Lock: it must be created with it", b)
	}
	if err != nil {
		return fmt.Errorf("%s: the Object Lock of the bucket: %w", b, err)
	}
	return nil
}

// CreateRetained writes an object where there is none (If-None-Match: *), locked in the mode COMPLIANCE until the time
// given, with a legal hold where held.
func (b *S3) CreateRetained(ctx context.Context, key string, data []byte, until time.Time, held bool) error {
	input := s3.PutObjectInput{
		IfNoneMatch: aws.String("*"), ObjectLockMode: types.ObjectLockModeCompliance,
		ObjectLockRetainUntilDate: aws.Time(until.UTC()),
		ContentMD5:                aws.String(base64.StdEncoding.EncodeToString(md5Of(data))),
	}
	if held {
		input.ObjectLockLegalHoldStatus = types.ObjectLockLegalHoldStatusOn
	}
	err := b.put(ctx, key, data, input)
	if preconditionFailed(err) || conflict(err) {
		return ErrExists
	}
	if err != nil {
		return fmt.Errorf("s3 create retained %s: %w", key, err)
	}
	return nil
}

// ExtendRetention lengthens the retention of an object in the mode COMPLIANCE (PutObjectRetention), after reading
// the one it has.
func (b *S3) ExtendRetention(ctx context.Context, key string, until time.Time) error {
	info, err := b.Head(ctx, key)
	if err != nil {
		return err
	}
	until, longer := lengthens(info, until)
	if !longer {
		return nil
	}
	full, err := b.key(key)
	if err != nil {
		return err
	}
	_, err = b.client.api.PutObjectRetention(ctx, &s3.PutObjectRetentionInput{
		Bucket: &b.bucket, Key: &full, Retention: &types.ObjectLockRetention{
			Mode: types.ObjectLockRetentionModeCompliance, RetainUntilDate: aws.Time(until),
		},
	})
	if notFound(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("s3 extend retention %s: %w", full, err)
	}
	return nil
}

// Hold puts a legal hold on an object, or lifts it (PutObjectLegalHold).
func (b *S3) Hold(ctx context.Context, key string, held bool) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	status := types.ObjectLockLegalHoldStatusOff
	if held {
		status = types.ObjectLockLegalHoldStatusOn
	}
	_, err = b.client.api.PutObjectLegalHold(ctx, &s3.PutObjectLegalHoldInput{
		Bucket: &b.bucket, Key: &full, LegalHold: &types.ObjectLockLegalHold{Status: status},
	})
	if notFound(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("s3 hold %s: %w", full, err)
	}
	return nil
}

// CheckRetention asks whether the container has immutable storage with versioning, which lets each blob carry an
// immutability policy of its own.
func (b *Azure) CheckRetention(ctx context.Context) error {
	out, err := b.container.GetProperties(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: the properties of the container: %w", b, err)
	}
	if out.IsImmutableStorageWithVersioningEnabled == nil || !*out.IsImmutableStorageWithVersioningEnabled {
		return fmt.Errorf("%s has no immutable storage with versioning: enable it on the container", b)
	}
	return nil
}

// CreateRetained writes a blob where there is none (If-None-Match: *), under a locked immutability policy until the
// time given, with a legal hold where held.
func (b *Azure) CreateRetained(ctx context.Context, key string, data []byte, until time.Time, held bool) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	anyTag, locked, at := azcore.ETagAny, blob.ImmutabilityPolicySettingLocked, until.UTC()
	var legalHold *bool // asked for only where held
	if held {
		legalHold = &held
	}
	_, err = b.container.NewBlockBlobClient(full).Upload(ctx, streaming.NopCloser(bytes.NewReader(data)),
		&blockblob.UploadOptions{
			AccessConditions: &blob.AccessConditions{
				ModifiedAccessConditions: &blob.ModifiedAccessConditions{IfNoneMatch: &anyTag},
			},
			ImmutabilityPolicyMode: &locked, ImmutabilityPolicyExpiryTime: &at, LegalHold: legalHold,
			TransactionalValidation: blob.TransferValidationTypeMD5(md5Of(data)),
		})
	if conditionFailed(err) || bloberror.HasCode(err, bloberror.BlobAlreadyExists) {
		return ErrExists
	}
	if err != nil {
		return fmt.Errorf("azure create retained %s: %w", key, err)
	}
	return nil
}

// ExtendRetention lengthens the locked immutability policy of a blob, after reading the one it has.
func (b *Azure) ExtendRetention(ctx context.Context, key string, until time.Time) error {
	info, err := b.Head(ctx, key)
	if err != nil {
		return err
	}
	until, longer := lengthens(info, until)
	if !longer {
		return nil
	}
	full, err := b.key(key)
	if err != nil {
		return err
	}
	locked := blob.ImmutabilityPolicySettingLocked
	_, err = b.container.NewBlobClient(full).SetImmutabilityPolicy(ctx, until,
		&blob.SetImmutabilityPolicyOptions{Mode: &locked})
	if blobMissing(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("azure extend retention %s/%s: %w", b.name, full, err)
	}
	return nil
}

// Hold puts a legal hold on a blob, or lifts it.
func (b *Azure) Hold(ctx context.Context, key string, held bool) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	_, err = b.container.NewBlobClient(full).SetLegalHold(ctx, held, nil)
	if blobMissing(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("azure hold %s/%s: %w", b.name, full, err)
	}
	return nil
}

// CheckRetention asks whether the bucket has object retention, which lets each object carry a retention of its own.
// Google turns it on when a bucket is created (--enable-per-object-retention), for an existing one only in its
// console.
func (b *GCS) CheckRetention(ctx context.Context) error {
	query := url.Values{"fields": {"objectRetention"}}
	response, err := b.client.do(ctx, http.MethodGet, b.bucketURL("", false, query), nil, nil)
	if err != nil {
		return fmt.Errorf("%s: the bucket: %w", b, err)
	}
	var bucket struct {
		ObjectRetention *struct {
			Mode string `json:"mode"`
		} `json:"objectRetention"`
	}
	if err := decode(response, &bucket); err != nil {
		return fmt.Errorf("%s: the bucket: %w", b, err)
	}
	if bucket.ObjectRetention == nil || bucket.ObjectRetention.Mode != "Enabled" {
		return fmt.Errorf("%s has no object retention: it must be enabled on the bucket", b)
	}
	return nil
}

// CreateRetained writes an object where there is none (ifGenerationMatch=0), with a locked retention until the time
// given, and a temporary hold where held.
func (b *GCS) CreateRetained(ctx context.Context, key string, data []byte, until time.Time, held bool) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	_, err = b.upload(ctx, full, data, url.Values{"ifGenerationMatch": {"0"}}, map[string]any{
		"retention":     map[string]string{"mode": "Locked", "retainUntilTime": until.UTC().Format(time.RFC3339Nano)},
		"temporaryHold": held,
	})
	if gcsStatus(err) == http.StatusPreconditionFailed {
		return ErrExists
	}
	if err != nil {
		return fmt.Errorf("gcs create retained %s: %w", key, err)
	}
	return nil
}

// ExtendRetention lengthens the locked retention of an object (a change of its metadata), after reading the one it
// has.
func (b *GCS) ExtendRetention(ctx context.Context, key string, until time.Time) error {
	info, err := b.Head(ctx, key)
	if err != nil {
		return err
	}
	until, longer := lengthens(info, until)
	if !longer {
		return nil
	}
	full, err := b.key(key)
	if err != nil {
		return err
	}
	patch, err := json.Marshal(map[string]any{
		"retention": map[string]string{"mode": "Locked", "retainUntilTime": until.Format(time.RFC3339Nano)},
	})
	if err != nil {
		return err
	}
	header := http.Header{"Content-Type": {"application/json"}}
	response, err := b.client.do(ctx, http.MethodPatch, b.objectURL(full, nil), header, bytesBody(patch))
	if gcsMissing(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("gcs extend retention %s/%s: %w", b.name, full, err)
	}
	finish(response)
	return nil
}

// Hold puts a temporary hold on an object, or lifts it (a change of its metadata): Google's legal hold.
func (b *GCS) Hold(ctx context.Context, key string, held bool) error {
	full, err := b.key(key)
	if err != nil {
		return err
	}
	patch, err := json.Marshal(map[string]any{"temporaryHold": held})
	if err != nil {
		return err
	}
	header := http.Header{"Content-Type": {"application/json"}}
	response, err := b.client.do(ctx, http.MethodPatch, b.objectURL(full, nil), header, bytesBody(patch))
	if gcsMissing(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("gcs hold %s/%s: %w", b.name, full, err)
	}
	finish(response)
	return nil
}
