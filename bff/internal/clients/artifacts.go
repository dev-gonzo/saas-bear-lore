package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

type ArtifactUploadReservation struct {
	ID            string `json:"id"`
	VersionNumber int    `json:"versionNumber,omitempty"`
	QuarantineKey string `json:"quarantineKey"`
	UploadURL     string `json:"uploadUrl"`
	ExpiresAt     string `json:"expiresAt"`
	MaxSizeBytes  int64  `json:"maxSizeBytes"`
	Status        string `json:"status"`
}

type Artifact struct {
	ID                   string   `json:"id"`
	WorkspaceID          string   `json:"workspaceId"`
	WorkID               *string  `json:"workId"`
	Name                 string   `json:"name,omitempty"`
	Filename             string   `json:"filename"`
	Description          string   `json:"description,omitempty"`
	Tags                 []string `json:"tags,omitempty"`
	MimeType             string   `json:"mimeType"`
	SizeBytes            int64    `json:"sizeBytes"`
	Sha256               string   `json:"sha256,omitempty"`
	QuarantineKey        string   `json:"quarantineKey,omitempty"`
	StorageKey           string   `json:"storageKey,omitempty"`
	Status               string   `json:"status"`
	ScanResult           string   `json:"scanResult,omitempty"`
	DownloadURL          string   `json:"downloadUrl,omitempty"`
	Version              int      `json:"version"`
	CurrentVersionNumber int      `json:"currentVersionNumber,omitempty"`
}

func (c *CoreClient) InitArtifactUpload(ctx context.Context, subject, workspaceID string, payload any) (ArtifactUploadReservation, int, error) {
	var out ArtifactUploadReservation
	status, err := c.doWorkJSON(ctx, http.MethodPost, "/internal/artifacts/uploads", subject, workspaceID, payload, http.StatusCreated, &out)
	return out, status, err
}

func (c *CoreClient) UploadArtifactContent(ctx context.Context, subject, workspaceID, artifactID, versionNumber, token, expires string, body []byte, contentType string) (int, error) {
	svcToken, err := c.token.Token(ctx)
	if err != nil {
		return 0, err
	}
	q := url.Values{}
	q.Set("token", token)
	q.Set("expires", expires)
	if versionNumber != "" {
		q.Set("versionNumber", versionNumber)
	}
	target := fmt.Sprintf("%s/internal/artifacts/uploads/%s/content?%s", c.baseURL, url.PathEscape(artifactID), q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+svcToken.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("X-Bear-Lore-Workspace-Id", workspaceID)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return resp.StatusCode, fmt.Errorf("core rejected artifact upload content")
	}
	return http.StatusNoContent, nil
}

func (c *CoreClient) CompleteArtifactUpload(ctx context.Context, subject, workspaceID, artifactID, sha256 string, versionNumber int) (Artifact, int, error) {
	var out Artifact
	payload := map[string]any{"sha256": sha256}
	if versionNumber > 0 {
		payload["versionNumber"] = versionNumber
	}
	status, err := c.doWorkJSON(ctx, http.MethodPost, "/internal/artifacts/uploads/"+url.PathEscape(artifactID)+"/complete", subject, workspaceID, payload, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) TriggerArtifactScan(ctx context.Context, subject, workspaceID, artifactID, versionNumber string) (Artifact, int, error) {
	var out Artifact
	path := "/internal/artifacts/" + url.PathEscape(artifactID) + "/scan"
	if versionNumber != "" {
		path += "?versionNumber=" + url.QueryEscape(versionNumber)
	}
	status, err := c.doWorkJSON(ctx, http.MethodPost, path, subject, workspaceID, nil, http.StatusAccepted, &out)
	return out, status, err
}

func (c *CoreClient) GetArtifact(ctx context.Context, subject, workspaceID, artifactID string) (Artifact, int, error) {
	var out Artifact
	status, err := c.doWorkJSON(ctx, http.MethodGet, "/internal/artifacts/"+url.PathEscape(artifactID), subject, workspaceID, nil, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) DownloadArtifactContent(ctx context.Context, subject, workspaceID, artifactID, versionNumber, token, expires string) ([]byte, string, int, error) {
	svcToken, err := c.token.Token(ctx)
	if err != nil {
		return nil, "", 0, err
	}
	q := url.Values{}
	q.Set("token", token)
	q.Set("expires", expires)
	if versionNumber != "" {
		q.Set("versionNumber", versionNumber)
	}
	target := fmt.Sprintf("%s/internal/artifacts/%s/content?%s", c.baseURL, url.PathEscape(artifactID), q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, "", 0, err
	}
	req.Header.Set("Authorization", "Bearer "+svcToken.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("X-Bear-Lore-Workspace-Id", workspaceID)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", resp.StatusCode, fmt.Errorf("core rejected artifact download")
	}
	data, err := io.ReadAll(resp.Body)
	return data, resp.Header.Get("Content-Type"), http.StatusOK, err
}

func (c *CoreClient) ListArtifacts(ctx context.Context, subject, workspaceID, mimeType, workID, statusFilter string, limit, offset int) ([]Artifact, int, error) {
	q := url.Values{}
	if mimeType != "" {
		q.Set("mimeType", mimeType)
	}
	if workID != "" {
		q.Set("workId", workID)
	}
	if statusFilter != "" {
		q.Set("status", statusFilter)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	path := "/internal/artifacts"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var data struct {
		Items []Artifact `json:"items"`
	}
	status, err := c.doWorkJSON(ctx, http.MethodGet, path, subject, workspaceID, nil, http.StatusOK, &data)
	return data.Items, status, err
}

func (c *CoreClient) AuthorizeArtifactDownload(ctx context.Context, subject, workspaceID, artifactID string, payload any) (map[string]any, int, error) {
	var out map[string]any
	status, err := c.doWorkJSON(ctx, http.MethodPost, "/internal/artifacts/"+url.PathEscape(artifactID)+"/download", subject, workspaceID, payload, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) UpdateArtifactMetadata(ctx context.Context, subject, workspaceID, artifactID string, payload any) (Artifact, int, error) {
	var out Artifact
	status, err := c.doWorkJSON(ctx, http.MethodPatch, "/internal/artifacts/"+url.PathEscape(artifactID), subject, workspaceID, payload, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) CreateArtifactVersion(ctx context.Context, subject, workspaceID, artifactID string, payload any) (ArtifactUploadReservation, int, error) {
	var out ArtifactUploadReservation
	status, err := c.doWorkJSON(ctx, http.MethodPost, "/internal/artifacts/"+url.PathEscape(artifactID)+"/versions", subject, workspaceID, payload, http.StatusCreated, &out)
	return out, status, err
}

func (c *CoreClient) ListArtifactVersions(ctx context.Context, subject, workspaceID, artifactID string) (json.RawMessage, int, error) {
	var out json.RawMessage
	status, err := c.doWorkJSON(ctx, http.MethodGet, "/internal/artifacts/"+url.PathEscape(artifactID)+"/versions", subject, workspaceID, nil, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) LinkArtifactWork(ctx context.Context, subject, workspaceID, artifactID string, payload any) (Artifact, int, error) {
	var out Artifact
	status, err := c.doWorkJSON(ctx, http.MethodPut, "/internal/artifacts/"+url.PathEscape(artifactID)+"/work", subject, workspaceID, payload, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) TrashArtifact(ctx context.Context, subject, workspaceID, artifactID string) (int, error) {
	return c.doWorkJSON(ctx, http.MethodPost, "/internal/artifacts/"+url.PathEscape(artifactID)+"/trash", subject, workspaceID, nil, http.StatusNoContent, nil)
}

func (c *CoreClient) RestoreArtifact(ctx context.Context, subject, workspaceID, artifactID string) (int, error) {
	return c.doWorkJSON(ctx, http.MethodPost, "/internal/artifacts/"+url.PathEscape(artifactID)+"/restore", subject, workspaceID, nil, http.StatusNoContent, nil)
}

func (c *CoreClient) GetStorageUsage(ctx context.Context, subject, workspaceID string) (map[string]any, int, error) {
	var out map[string]any
	status, err := c.doWorkJSON(ctx, http.MethodGet, "/internal/usage/storage", subject, workspaceID, nil, http.StatusOK, &out)
	return out, status, err
}
