package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

type S3Client struct {
	endpoint  string
	accessKey string
	secretKey string
	region    string
	http      *http.Client
}

func NewFromEnv() *S3Client {
	endpoint := strings.TrimRight(strings.TrimSpace(os.Getenv("CORE_API_S3_ENDPOINT")), "/")
	if endpoint == "" {
		endpoint = "http://seaweedfs:8333"
	}
	return &S3Client{
		endpoint:  endpoint,
		accessKey: strings.TrimSpace(os.Getenv("CORE_API_S3_ACCESS_KEY_ID")),
		secretKey: strings.TrimSpace(os.Getenv("CORE_API_S3_SECRET_ACCESS_KEY")),
		region:    "us-east-1",
		http:      &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *S3Client) EnsureBucket(ctx context.Context, bucket string) error {
	resp, err := c.doSigned(ctx, http.MethodHead, "/"+bucket, nil, nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	createResp, err := c.doSigned(ctx, http.MethodPut, "/"+bucket, nil, nil)
	if err != nil {
		return err
	}
	createResp.Body.Close()
	if createResp.StatusCode != http.StatusOK && createResp.StatusCode != http.StatusCreated && createResp.StatusCode != http.StatusConflict {
		return fmt.Errorf("s3 create bucket %s status %d", bucket, createResp.StatusCode)
	}
	return nil
}

func (c *S3Client) PutObject(ctx context.Context, bucket, key, contentType string, data []byte) error {
	if err := c.EnsureBucket(ctx, bucket); err != nil {
		return err
	}
	headers := map[string]string{"Content-Type": contentType}
	resp, err := c.doSigned(ctx, http.MethodPut, "/"+bucket+"/"+strings.TrimLeft(key, "/"), data, headers)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("s3 put object status %d", resp.StatusCode)
	}
	return nil
}

func (c *S3Client) GetObject(ctx context.Context, bucket, key string) ([]byte, string, error) {
	resp, err := c.doSigned(ctx, http.MethodGet, "/"+bucket+"/"+strings.TrimLeft(key, "/"), nil, nil)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("s3 get object status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	return body, resp.Header.Get("Content-Type"), err
}

func (c *S3Client) CopyObject(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey, contentType string) error {
	data, _, err := c.GetObject(ctx, srcBucket, srcKey)
	if err != nil {
		return err
	}
	return c.PutObject(ctx, dstBucket, dstKey, contentType, data)
}

func (c *S3Client) ObjectExists(ctx context.Context, bucket, key string) bool {
	resp, err := c.doSigned(ctx, http.MethodHead, "/"+bucket+"/"+strings.TrimLeft(key, "/"), nil, nil)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (c *S3Client) DeleteObject(ctx context.Context, bucket, key string) error {
	resp, err := c.doSigned(ctx, http.MethodDelete, "/"+bucket+"/"+strings.TrimLeft(key, "/"), nil, nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("s3 delete object status %d", resp.StatusCode)
	}
	return nil
}

func (c *S3Client) doSigned(ctx context.Context, method, rawPath string, body []byte, extraHeaders map[string]string) (*http.Response, error) {
	targetURL := c.endpoint + rawPath
	parsed, err := url.Parse(targetURL)
	if err != nil {
		return nil, err
	}
	payloadHash := sha256Hex(body)
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, reader)
	if err != nil {
		return nil, err
	}
	req.Host = parsed.Host
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	if c.accessKey != "" && c.secretKey != "" {
		signedHeaders := []string{"host", "x-amz-content-sha256", "x-amz-date"}
		canonicalMap := map[string]string{
			"host":                 parsed.Host,
			"x-amz-content-sha256": payloadHash,
			"x-amz-date":           amzDate,
		}
		sort.Strings(signedHeaders)
		var canonicalHeaders strings.Builder
		for _, h := range signedHeaders {
			canonicalHeaders.WriteString(h)
			canonicalHeaders.WriteByte(':')
			canonicalHeaders.WriteString(canonicalMap[h])
			canonicalHeaders.WriteByte('\n')
		}
		signedList := strings.Join(signedHeaders, ";")
		canonicalRequest := strings.Join([]string{
			method,
			parsed.EscapedPath(),
			parsed.RawQuery,
			canonicalHeaders.String(),
			signedList,
			payloadHash,
		}, "\n")
		scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, c.region)
		stringToSign := strings.Join([]string{
			"AWS4-HMAC-SHA256",
			amzDate,
			scope,
			sha256Hex([]byte(canonicalRequest)),
		}, "\n")
		kDate := hmacSHA256([]byte("AWS4"+c.secretKey), dateStamp)
		kRegion := hmacSHA256(kDate, c.region)
		kService := hmacSHA256(kRegion, "s3")
		kSigning := hmacSHA256(kService, "aws4_request")
		signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))
		req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", c.accessKey, scope, signedList, signature))
	}

	return c.http.Do(req)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}
