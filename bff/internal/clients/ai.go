package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/config"
)

type AIClient struct {
	http    *http.Client
	baseURL string
}
type MockResult struct {
	Output    string `json:"output"`
	Model     string `json:"model"`
	LatencyMS int    `json:"latency_ms"`
	Retries   int    `json:"retries"`
}

func NewAIClient(cfg config.Config) *AIClient {
	return &AIClient{http: NewHTTPClient(cfg.RequestTimeout), baseURL: strings.TrimRight(cfg.AIEngineURL, "/")}
}
func (c *AIClient) Mock(ctx context.Context, subject, tenantID, prompt string) (MockResult, error) {
	body, _ := json.Marshal(map[string]string{"subject": subject, "tenant_id": tenantID, "prompt": prompt})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/technical/authorized-mock", bytes.NewReader(body))
	if err != nil {
		return MockResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("X-Bear-Lore-Tenant-Id", tenantID)
	resp, err := c.http.Do(req)
	if err != nil {
		return MockResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return MockResult{}, fmt.Errorf("ai engine rejected context")
	}
	var result MockResult
	return result, json.NewDecoder(resp.Body).Decode(&result)
}

func (c *AIClient) EnqueueManuscriptReview(ctx context.Context, jobID, workID, workspaceID, subject, language string) error {
	body, _ := json.Marshal(map[string]string{
		"job_id":       jobID,
		"work_id":      workID,
		"workspace_id": workspaceID,
		"subject":      subject,
		"language":     language,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/jobs/manuscript-review", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ai engine rejected review job")
	}
	return nil
}
