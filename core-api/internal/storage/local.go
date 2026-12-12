package storage

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type LocalClient struct {
	rootDir string
}

func NewFromEnv() *LocalClient {
	rootDir := strings.TrimSpace(os.Getenv("CORE_API_LOCAL_STORAGE_DIR"))
	if rootDir == "" {
		rootDir = filepath.Join(".", "data", "artifacts")
	}
	_ = os.MkdirAll(rootDir, 0o755)
	return &LocalClient{rootDir: rootDir}
}

func (c *LocalClient) objectPath(bucket, key string) (string, error) {
	cleanBucket := filepath.Clean(strings.TrimSpace(bucket))
	cleanKey := filepath.Clean(strings.TrimLeft(strings.ReplaceAll(key, "\\", "/"), "/"))
	if cleanBucket == "." || cleanBucket == "" || strings.Contains(cleanBucket, "..") {
		return "", fmt.Errorf("invalid bucket %q", bucket)
	}
	if cleanKey == "." || cleanKey == "" || strings.HasPrefix(cleanKey, "..") {
		return "", fmt.Errorf("invalid key %q", key)
	}
	full := filepath.Join(c.rootDir, cleanBucket, cleanKey)
	rel, err := filepath.Rel(c.rootDir, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("path escapes storage root")
	}
	return full, nil
}

func (c *LocalClient) EnsureBucket(_ context.Context, bucket string) error {
	cleanBucket := filepath.Clean(strings.TrimSpace(bucket))
	if cleanBucket == "." || cleanBucket == "" || strings.Contains(cleanBucket, "..") {
		return fmt.Errorf("invalid bucket %q", bucket)
	}
	return os.MkdirAll(filepath.Join(c.rootDir, cleanBucket), 0o755)
}

func (c *LocalClient) PutObject(ctx context.Context, bucket, key, contentType string, data []byte) error {
	if err := c.EnsureBucket(ctx, bucket); err != nil {
		return err
	}
	target, err := c.objectPath(bucket, key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return err
	}
	if strings.TrimSpace(contentType) != "" {
		_ = os.WriteFile(target+".ctype", []byte(contentType), 0o644)
	}
	return nil
}

func (c *LocalClient) GetObject(_ context.Context, bucket, key string) ([]byte, string, error) {
	target, err := c.objectPath(bucket, key)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, "", err
	}
	contentType := ""
	if rawType, err := os.ReadFile(target + ".ctype"); err == nil {
		contentType = strings.TrimSpace(string(rawType))
	}
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	return data, contentType, nil
}

func (c *LocalClient) CopyObject(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey, contentType string) error {
	data, detectedType, err := c.GetObject(ctx, srcBucket, srcKey)
	if err != nil {
		return err
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = detectedType
	}
	return c.PutObject(ctx, dstBucket, dstKey, contentType, data)
}

func (c *LocalClient) ObjectExists(_ context.Context, bucket, key string) bool {
	target, err := c.objectPath(bucket, key)
	if err != nil {
		return false
	}
	info, err := os.Stat(target)
	return err == nil && !info.IsDir()
}

func (c *LocalClient) DeleteObject(_ context.Context, bucket, key string) error {
	target, err := c.objectPath(bucket, key)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = os.Remove(target + ".ctype")
	return nil
}
