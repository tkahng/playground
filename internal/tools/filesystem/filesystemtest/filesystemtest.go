// Package filesystemtest gives each test its own bucket in a real MinIO server.
package filesystemtest

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/testcontainers/testcontainers-go"
	tcminio "github.com/testcontainers/testcontainers-go/modules/minio"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/tools/filesystem"
)

const (
	image  = "cgr.dev/chainguard/minio:latest-dev"
	region = "us-east-1"
)

var bucketCount atomic.Int64

// server starts MinIO once per test binary and returns its settings without a bucket.
// The container is removed when the process exits.
var server = sync.OnceValues(func() (conf.StorageConfig, error) {
	ctx := context.Background()
	// The module waits for /minio/health/live, which answers before MinIO accepts requests.
	ctr, err := tcminio.Run(ctx, image, testcontainers.WithWaitStrategy(
		wait.ForHTTP("/minio/health/cluster").WithPort("9000"),
	))
	if err != nil {
		return conf.StorageConfig{}, err
	}
	host, err := ctr.ConnectionString(ctx)
	if err != nil {
		return conf.StorageConfig{}, err
	}
	return conf.StorageConfig{
		ClientId:     ctr.Username,
		ClientSecret: ctr.Password,
		EndpointUrl:  "http://" + host,
		Region:       region,
	}, nil
})

// WithBucket calls fn with a FileSystem that uses a new bucket. Anyone can read its
// files, so tests can fetch a PublicURL.
func WithBucket(t testing.TB, fn func(ctx context.Context, fs filesystem.FileSystem, cfg conf.StorageConfig)) {
	t.Helper()
	ctx := context.Background()

	cfg, err := server()
	if err != nil {
		t.Fatalf("start MinIO container: %v", err)
	}
	cfg.BucketName = fmt.Sprintf("test-bucket-%d", bucketCount.Add(1))
	cfg.PublicBaseURL = cfg.EndpointUrl + "/" + cfg.BucketName

	awsCfg, err := config.LoadDefaultConfig(ctx,
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.ClientId, cfg.ClientSecret, "")),
		config.WithRegion(cfg.Region),
	)
	if err != nil {
		t.Fatalf("build AWS config for MinIO: %v", err)
	}
	client := awss3.NewFromConfig(awsCfg, func(o *awss3.Options) {
		o.BaseEndpoint = aws.String(cfg.EndpointUrl)
		o.UsePathStyle = true
	})
	if _, err := client.CreateBucket(ctx, &awss3.CreateBucketInput{
		Bucket: aws.String(cfg.BucketName),
	}); err != nil {
		t.Fatalf("create test bucket: %v", err)
	}
	policy := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"arn:aws:s3:::` + cfg.BucketName + `/*"}]}`
	if _, err := client.PutBucketPolicy(ctx, &awss3.PutBucketPolicyInput{
		Bucket: aws.String(cfg.BucketName),
		Policy: aws.String(policy),
	}); err != nil {
		t.Fatalf("allow public reads: %v", err)
	}

	fs, err := filesystem.NewFileSystem(ctx, cfg)
	if err != nil {
		t.Fatalf("build filesystem: %v", err)
	}
	fn(ctx, fs, cfg)
}
