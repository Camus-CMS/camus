package objectstore

import (
	"context"
	"fmt"
	"sync"
)

// Services open the buckets of the services Camus knows (S3, Azure Blob Storage, Google Cloud Storage), each through
// one connection that is made when the first bucket of its service is opened, and shared by every bucket of it; in
// Azure one for each storage account.
type Services struct {
	S3    S3Options
	Azure AzureOptions
	GCS   GCSOptions

	s3Once sync.Once
	s3     *S3Client
	s3Err  error

	azureMu sync.Mutex
	azure   map[string]*AzureClient // by the account

	gcsOnce sync.Once
	gcs     *GCSClient
	gcsErr  error
}

// Open opens the bucket of location.
func (s *Services) Open(ctx context.Context, location Location) (Remote, error) {
	switch location.Service {
	case ServiceS3:
		s.s3Once.Do(func() { s.s3, s.s3Err = NewS3Client(ctx, s.S3) })
		if s.s3Err != nil {
			return nil, s.s3Err
		}
		return s.s3.Bucket(location.Bucket, location.Prefix), nil
	case ServiceAzure:
		client, err := s.azureClient(location.Account)
		if err != nil {
			return nil, err
		}
		bucket := client.Bucket(location.Bucket, location.Prefix)
		bucket.account = location.Account
		return bucket, nil
	case ServiceGCS:
		s.gcsOnce.Do(func() { s.gcs, s.gcsErr = NewGCSClient(ctx, s.GCS) })
		if s.gcsErr != nil {
			return nil, s.gcsErr
		}
		return s.gcs.Bucket(location.Bucket, location.Prefix), nil
	}
	return nil, fmt.Errorf("%s is no bucket", location)
}

// azureClient is the connection to a storage account of Azure ("" for that of the options), made at its first bucket.
func (s *Services) azureClient(account string) (*AzureClient, error) {
	s.azureMu.Lock()
	defer s.azureMu.Unlock()
	options, err := s.Azure.ForAccount(account)
	if err != nil {
		return nil, err
	}
	if client := s.azure[options.Account]; client != nil {
		return client, nil
	}
	client, err := NewAzureClient(options)
	if err != nil {
		return nil, err
	}
	if s.azure == nil {
		s.azure = map[string]*AzureClient{}
	}
	s.azure[options.Account] = client
	return client, nil
}
