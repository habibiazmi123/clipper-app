package minio

import (
	"context"
	"fmt"
	"io"
	"log"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type Client struct {
	MC *minio.Client
}

// NewClient creates a new MinIO client
func NewClient(endpoint, accessKeyID, secretAccessKey string, useSSL bool) (*Client, error) {
	minioClient, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKeyID, secretAccessKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to initialize minio client: %w", err)
	}

	log.Println("MinIO client initialized successfully")
	return &Client{MC: minioClient}, nil
}

// EnsureBucket exists, create if not
func (c *Client) EnsureBucket(ctx context.Context, bucketName string) error {
	exists, err := c.MC.BucketExists(ctx, bucketName)
	if err != nil {
		return fmt.Errorf("error checking if bucket exists: %w", err)
	}
	if !exists {
		err = c.MC.MakeBucket(ctx, bucketName, minio.MakeBucketOptions{})
		if err != nil {
			return fmt.Errorf("error creating bucket %s: %w", bucketName, err)
		}
		log.Printf("Successfully created bucket %s", bucketName)
	}
	return nil
}

// UploadObject uploads data via a reader
func (c *Client) UploadObject(ctx context.Context, bucketName, objectName string, reader io.Reader, objectSize int64, contentType string) error {
	_, err := c.MC.PutObject(ctx, bucketName, objectName, reader, objectSize, minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return fmt.Errorf("failed to upload object: %w", err)
	}
	return nil
}

// FUploadObject uploads a file from the file system
func (c *Client) FUploadObject(ctx context.Context, bucketName, objectName, filePath, contentType string) error {
	_, err := c.MC.FPutObject(ctx, bucketName, objectName, filePath, minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return fmt.Errorf("failed to f-upload object: %w", err)
	}
	return nil
}

// FDownloadObject downloads an object to the file system
func (c *Client) FDownloadObject(ctx context.Context, bucketName, objectName, filePath string) error {
	err := c.MC.FGetObject(ctx, bucketName, objectName, filePath, minio.GetObjectOptions{})
	if err != nil {
		return fmt.Errorf("failed to f-download object: %w", err)
	}
	return nil
}
