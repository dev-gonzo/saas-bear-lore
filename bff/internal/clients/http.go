package clients

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// NewHTTPClient centralizes conservative outbound timeouts for future Core and AI clients.
func NewHTTPClient(timeout time.Duration) *http.Client { return &http.Client{Timeout: timeout} }
func Resolve(baseURL, path string) (*url.URL, error) {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	return base.Parse(path)
}
func NewRequest(ctx context.Context, method string, target *url.URL) (*http.Request, error) {
	return http.NewRequestWithContext(ctx, method, target.String(), nil)
}
