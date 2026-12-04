package clients

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/config"
	"golang.org/x/oauth2/clientcredentials"
	"net/http"
	"strings"
)

type CoreClient struct {
	http              *http.Client
	token             *clientcredentials.Config
	baseURL, tenantID string
}

func NewCoreClient(cfg config.Config) *CoreClient {
	return &CoreClient{http: NewHTTPClient(cfg.RequestTimeout), token: &clientcredentials.Config{ClientID: cfg.CoreClientID, ClientSecret: cfg.CoreClientSecret, TokenURL: strings.TrimRight(cfg.OIDCIssuerURL, "/") + "/protocol/openid-connect/token"}, baseURL: strings.TrimRight(cfg.CoreAPIURL, "/"), tenantID: cfg.TechnicalTenantID}
}
func (c *CoreClient) Context(ctx context.Context, subject string) (map[string]string, error) {
	token, err := c.token.Token(ctx)
	if err != nil {
		return nil, fmt.Errorf("service token: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/internal/technical/context", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("X-Bear-Lore-Tenant-Id", c.tenantID)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("core rejected context")
	}
	var result map[string]string
	return result, json.NewDecoder(resp.Body).Decode(&result)
}
