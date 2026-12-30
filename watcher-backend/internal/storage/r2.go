package storage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type R2Client struct {
	bucket        string
	publicBaseURL string
	s3            *s3.Client
	presign       *s3.PresignClient
}

func NewR2Client(ctx context.Context, endpoint, bucket, accessKey, secretKey, publicBaseURL string) (*R2Client, error) {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	bucket = strings.TrimSpace(bucket)
	accessKey = strings.TrimSpace(accessKey)
	secretKey = strings.TrimSpace(secretKey)
	publicBaseURL = strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")

	if endpoint == "" || bucket == "" || accessKey == "" || secretKey == "" {
		return nil, nil
	}

	awsCfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion("auto"),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")),
	)
	if err != nil {
		return nil, fmt.Errorf("configurando cliente R2: %w", err)
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
	})

	return &R2Client{
		bucket:        bucket,
		publicBaseURL: publicBaseURL,
		s3:            client,
		presign:       s3.NewPresignClient(client),
	}, nil
}

func (c *R2Client) Enabled() bool {
	return c != nil && c.s3 != nil
}

func (c *R2Client) PresignPut(ctx context.Context, objectKey, contentType string, ttl time.Duration) (uploadURL string, publicURL string, err error) {
	if !c.Enabled() {
		return "", "", fmt.Errorf("Almacenamiento R2 no configurado")
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	out, err := c.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(c.bucket),
		Key:         aws.String(objectKey),
		ContentType: aws.String(contentType),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", "", fmt.Errorf("firmando subida R2: %w", err)
	}
	if c.publicBaseURL != "" {
		publicURL = c.publicBaseURL + "/" + strings.TrimLeft(objectKey, "/")
	}
	return out.URL, publicURL, nil
}

func (c *R2Client) PresignGet(ctx context.Context, objectKey string, ttl time.Duration) (string, error) {
	if !c.Enabled() {
		return "", fmt.Errorf("Almacenamiento R2 no configurado")
	}
	if c.publicBaseURL != "" {
		return c.publicBaseURL + "/" + strings.TrimLeft(objectKey, "/"), nil
	}
	if ttl <= 0 {
		ttl = time.Hour
	}
	out, err := c.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(objectKey),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("firmando descarga R2: %w", err)
	}
	return out.URL, nil
}

func (c *R2Client) DeleteObject(ctx context.Context, objectKey string) error {
	if !c.Enabled() || strings.TrimSpace(objectKey) == "" {
		return nil
	}
	_, err := c.s3.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(objectKey),
	})
	if err != nil {
		return fmt.Errorf("eliminando objeto R2 %s: %w", objectKey, err)
	}
	return nil
}
