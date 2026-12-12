package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
)

type Work struct {
	ID          string   `json:"id"`
	WorkspaceID string   `json:"workspaceId"`
	UniverseID  *string  `json:"universeId"`
	Title       string   `json:"title"`
	Synopsis    string   `json:"synopsis"`
	Genre       string   `json:"genre"`
	Authors     []string `json:"authors"`
	Language    string   `json:"language"`
	Restricted   bool     `json:"restricted"`
	Version      int      `json:"version"`
	ArchivedAt   string   `json:"archivedAt,omitempty"`
	ChapterCount int      `json:"chapterCount"`
}

type WorkPermissionEntry struct {
	Subject     string `json:"subject"`
	AccessLevel string `json:"accessLevel"`
}

type CoreResponseError struct {
	StatusCode int
	Body       []byte
}

func (e *CoreResponseError) Error() string { return "core rejected work request" }

type WorkPermissions struct {
	WorkID     string                `json:"workId"`
	Restricted bool                  `json:"restricted"`
	Members    []WorkPermissionEntry `json:"members"`
}

func (c *CoreClient) doWorkJSON(ctx context.Context, method, path, subject, workspaceID string, bodyPayload any, expectedStatus int, target any) (int, error) {
	return c.doWorkJSONWithClient(c.http, ctx, method, path, subject, workspaceID, bodyPayload, expectedStatus, target)
}

func (c *CoreClient) doWorkJSONWithClient(client *http.Client, ctx context.Context, method, path, subject, workspaceID string, bodyPayload any, expectedStatus int, target any) (int, error) {
	token, err := c.token.Token(ctx)
	if err != nil {
		return 0, err
	}
	var reader *bytes.Reader
	if bodyPayload != nil {
		raw, _ := json.Marshal(bodyPayload)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("X-Bear-Lore-Workspace-Id", workspaceID)
	if bodyPayload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != expectedStatus {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		return resp.StatusCode, &CoreResponseError{StatusCode: resp.StatusCode, Body: body}
	}
	if target != nil {
		return expectedStatus, json.NewDecoder(resp.Body).Decode(target)
	}
	return expectedStatus, nil
}

func (c *CoreClient) CreateWork(ctx context.Context, subject, workspaceID string, payload any) (Work, int, error) {
	var out Work
	status, err := c.doWorkJSON(ctx, http.MethodPost, "/internal/works", subject, workspaceID, payload, http.StatusCreated, &out)
	return out, status, err
}

func (c *CoreClient) ListWorks(ctx context.Context, subject, workspaceID, universeID string, independent, includeArchived bool) ([]Work, int, error) {
	q := url.Values{}
	if universeID != "" {
		q.Set("universeId", universeID)
	}
	if independent {
		q.Set("independent", "true")
	}
	if includeArchived {
		q.Set("includeArchived", "true")
	}
	path := "/internal/works"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var data struct {
		Items []Work `json:"items"`
	}
	status, err := c.doWorkJSON(ctx, http.MethodGet, path, subject, workspaceID, nil, http.StatusOK, &data)
	return data.Items, status, err
}

func (c *CoreClient) GetWork(ctx context.Context, subject, workspaceID, workID string) (Work, int, error) {
	var out Work
	status, err := c.doWorkJSON(ctx, http.MethodGet, "/internal/works/"+url.PathEscape(workID), subject, workspaceID, nil, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) UpdateWork(ctx context.Context, subject, workspaceID, workID string, payload any) (Work, int, error) {
	var out Work
	status, err := c.doWorkJSON(ctx, http.MethodPatch, "/internal/works/"+url.PathEscape(workID), subject, workspaceID, payload, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) LinkWorkUniverse(ctx context.Context, subject, workspaceID, workID string, payload any) (Work, int, error) {
	var out Work
	status, err := c.doWorkJSON(ctx, http.MethodPut, "/internal/works/"+url.PathEscape(workID)+"/universe", subject, workspaceID, payload, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) ArchiveWork(ctx context.Context, subject, workspaceID, workID string) (int, error) {
	return c.doWorkJSON(ctx, http.MethodPost, "/internal/works/"+url.PathEscape(workID)+"/archive", subject, workspaceID, nil, http.StatusNoContent, nil)
}

func (c *CoreClient) RestoreWork(ctx context.Context, subject, workspaceID, workID string) (int, error) {
	return c.doWorkJSON(ctx, http.MethodPost, "/internal/works/"+url.PathEscape(workID)+"/restore", subject, workspaceID, nil, http.StatusNoContent, nil)
}

func (c *CoreClient) SetWorkPermissions(ctx context.Context, subject, workspaceID, workID string, payload any) (WorkPermissions, int, error) {
	var out WorkPermissions
	status, err := c.doWorkJSON(ctx, http.MethodPut, "/internal/works/"+url.PathEscape(workID)+"/permissions", subject, workspaceID, payload, http.StatusOK, &out)
	return out, status, err
}
