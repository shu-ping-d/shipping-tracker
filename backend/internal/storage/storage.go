package storage

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/google/uuid"
)

type Storage struct {
	client  *s3.Client
	presign *s3.PresignClient
	bucket  string
}

func New(ctx context.Context) (*Storage, error) {
	cfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion(os.Getenv("S3_REGION")),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			os.Getenv("S3_ACCESS_KEY"), os.Getenv("S3_SECRET_KEY"), "")),
	)
	if err != nil {
		return nil, err
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if endpoint := os.Getenv("S3_ENDPOINT"); endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
		o.UsePathStyle = true // 本地 RustFS 需要；R2/S3 也相容
	})
	store := &Storage{
		client:  client,
		presign: s3.NewPresignClient(client),
		bucket:  os.Getenv("S3_BUCKET"),
	}

	// 瀏覽器直接 PUT 照片到物件儲存是跨來源請求，bucket 要有 CORS 規則，
	// 不然前端上傳會被瀏覽器擋下（curl 不受 CORS 管，所以 curl 通不代表瀏覽器通）。
	// 只允許我們自己的前端來源；presigned URL 才是授權，CORS 只是放行瀏覽器。
	if origin := os.Getenv("S3_CORS_ORIGIN"); origin != "" {
		if _, err := client.PutBucketCors(ctx, &s3.PutBucketCorsInput{
			Bucket: aws.String(store.bucket),
			CORSConfiguration: &types.CORSConfiguration{
				CORSRules: []types.CORSRule{{
					AllowedOrigins: []string{origin},
					AllowedMethods: []string{"PUT", "GET"},
					AllowedHeaders: []string{"*"},
					ExposeHeaders:  []string{"ETag"},
					MaxAgeSeconds:  aws.Int32(3000),
				}},
			},
		}); err != nil {
			return nil, err
		}
	}

	// bucket 不存在就建立，本地第一次啟動不用手動操作主控台。
	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{
		Bucket: aws.String(store.bucket),
	}); err != nil {
		if _, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
			Bucket: aws.String(store.bucket),
		}); err != nil {
			return nil, err
		}
	}

	return store, nil
}

// NewKey 產生不重複的 object key，路徑裡帶工作區 id，方便日後清理與稽核。
func NewKey(workspaceID, kind, ext string) string {
	return fmt.Sprintf("workspaces/%s/%s/%s%s", workspaceID, kind, uuid.NewString(), ext)
}

func (s *Storage) PresignPut(ctx context.Context, key, contentType string) (string, error) {
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(key),
		ContentType: aws.String(contentType),
	}, s3.WithPresignExpires(10*time.Minute))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}

func (s *Storage) PresignGet(ctx context.Context, key string) (string, error) {
	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(1*time.Hour))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}