package service

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awscfg "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3Config holds the credentials needed to build an S3 client.
type S3Config struct {
	Bucket          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	Prefix          string
}

type S3Service struct {
	client *s3.Client
	cfg    S3Config
}

// NewS3Service creates an S3Service from the given config. Returns an error if
// the config is incomplete but does NOT verify connectivity (call TestConnection
// for that).
func NewS3Service(cfg S3Config) (*S3Service, error) {
	if cfg.Bucket == "" || cfg.Region == "" || cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" {
		return nil, fmt.Errorf("bucket, region, access_key_id and secret_access_key are required")
	}

	awsCfg, err := awscfg.LoadDefaultConfig(context.Background(),
		awscfg.WithRegion(cfg.Region),
		awscfg.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("build aws config: %w", err)
	}

	return &S3Service{client: s3.NewFromConfig(awsCfg), cfg: cfg}, nil
}

// TestConnection verifies the credentials by calling HeadBucket.
func (svc *S3Service) TestConnection(ctx context.Context) error {
	_, err := svc.client.HeadBucket(ctx, &s3.HeadBucketInput{
		Bucket: aws.String(svc.cfg.Bucket),
	})
	if err != nil {
		return fmt.Errorf("bucket unreachable: %w", err)
	}
	return nil
}

// PresignPutResult holds the output of a presign operation.
type PresignPutResult struct {
	URL       string
	S3Key     string
	S3Bucket  string
	ExpiresAt time.Time
}

// PresignPut generates a presigned PUT URL for direct browser upload.
func (svc *S3Service) PresignPut(ctx context.Context, filename, contentType string, size int64, ttl time.Duration) (PresignPutResult, error) {
	key := svc.cfg.Prefix + filename
	presigner := s3.NewPresignClient(svc.client)

	req, err := presigner.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(svc.cfg.Bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return PresignPutResult{}, fmt.Errorf("presign: %w", err)
	}

	return PresignPutResult{
		URL:       req.URL,
		S3Key:     key,
		S3Bucket:  svc.cfg.Bucket,
		ExpiresAt: time.Now().Add(ttl),
	}, nil
}

// ListObjects returns all object keys under the configured prefix.
func (svc *S3Service) ListObjects(ctx context.Context) ([]string, error) {
	var keys []string
	paginator := s3.NewListObjectsV2Paginator(svc.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(svc.cfg.Bucket),
		Prefix: aws.String(svc.cfg.Prefix),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list objects: %w", err)
		}
		for _, obj := range page.Contents {
			if obj.Key != nil {
				keys = append(keys, *obj.Key)
			}
		}
	}
	return keys, nil
}
