package clients

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

func (c *CoreClient) CreateWorkManuscript(ctx context.Context, subject, workspaceID, workID string) (json.RawMessage, int, error) {
	token, err := c.token.Token(ctx)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/works/"+url.PathEscape(workID)+"/manuscript", nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("X-Bear-Lore-Workspace-Id", workspaceID)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, errUnexpectedStatus(resp.StatusCode)
	}
	var out json.RawMessage
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out, resp.StatusCode, err
}

func (c *CoreClient) CreateManuscriptPart(ctx context.Context, subject, workspaceID, manuscriptID string, payload any) (json.RawMessage, int, error) {
	var out json.RawMessage
	status, err := c.doWorkJSON(ctx, http.MethodPost, "/internal/manuscripts/"+url.PathEscape(manuscriptID)+"/parts", subject, workspaceID, payload, http.StatusCreated, &out)
	return out, status, err
}

func (c *CoreClient) CreateManuscriptChapter(ctx context.Context, subject, workspaceID, manuscriptID string, payload any) (json.RawMessage, int, error) {
	var out json.RawMessage
	status, err := c.doWorkJSON(ctx, http.MethodPost, "/internal/manuscripts/"+url.PathEscape(manuscriptID)+"/chapters", subject, workspaceID, payload, http.StatusCreated, &out)
	return out, status, err
}

func (c *CoreClient) CreateChapterScene(ctx context.Context, subject, workspaceID, chapterID string, payload any) (json.RawMessage, int, error) {
	var out json.RawMessage
	status, err := c.doWorkJSON(ctx, http.MethodPost, "/internal/chapters/"+url.PathEscape(chapterID)+"/scenes", subject, workspaceID, payload, http.StatusCreated, &out)
	return out, status, err
}

func (c *CoreClient) GetManuscriptOutline(ctx context.Context, subject, workspaceID, manuscriptID string) (json.RawMessage, int, error) {
	var out json.RawMessage
	status, err := c.doWorkJSON(ctx, http.MethodGet, "/internal/manuscripts/"+url.PathEscape(manuscriptID)+"/outline", subject, workspaceID, nil, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) RenameSection(ctx context.Context, subject, workspaceID, sectionID string, payload any) (json.RawMessage, int, error) {
	var out json.RawMessage
	status, err := c.doWorkJSON(ctx, http.MethodPatch, "/internal/sections/"+url.PathEscape(sectionID), subject, workspaceID, payload, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) ReorderSection(ctx context.Context, subject, workspaceID, sectionID string, payload any) (json.RawMessage, int, error) {
	var out json.RawMessage
	status, err := c.doWorkJSON(ctx, http.MethodPut, "/internal/sections/"+url.PathEscape(sectionID)+"/position", subject, workspaceID, payload, http.StatusOK, &out)
	return out, status, err
}

func (c *CoreClient) ArchiveSection(ctx context.Context, subject, workspaceID, sectionID string) (int, error) {
	return c.doWorkJSON(ctx, http.MethodPost, "/internal/sections/"+url.PathEscape(sectionID)+"/archive", subject, workspaceID, nil, http.StatusNoContent, nil)
}

func (c *CoreClient) RestoreSection(ctx context.Context, subject, workspaceID, sectionID string) (int, error) {
	return c.doWorkJSON(ctx, http.MethodPost, "/internal/sections/"+url.PathEscape(sectionID)+"/restore", subject, workspaceID, nil, http.StatusNoContent, nil)
}

func (c *CoreClient) ProxyManuscriptJSON(ctx context.Context, method, path, subject, workspaceID string, payload any, expectedStatus int) (json.RawMessage, int, error) {
	if expectedStatus == http.StatusNoContent {
		status, err := c.doWorkJSON(ctx, method, path, subject, workspaceID, payload, expectedStatus, nil)
		return nil, status, err
	}
	var out json.RawMessage
	status, err := c.doWorkJSON(ctx, method, path, subject, workspaceID, payload, expectedStatus, &out)
	return out, status, err
}

func (c *CoreClient) ProxyLongManuscriptJSON(ctx context.Context, method, path, subject, workspaceID string, payload any, expectedStatus int) (json.RawMessage, int, error) {
	client := c.longHTTP
	if client == nil {
		client = c.http
	}
	if expectedStatus == http.StatusNoContent {
		status, err := c.doWorkJSONWithClient(client, ctx, method, path, subject, workspaceID, payload, expectedStatus, nil)
		return nil, status, err
	}
	var out json.RawMessage
	status, err := c.doWorkJSONWithClient(client, ctx, method, path, subject, workspaceID, payload, expectedStatus, &out)
	return out, status, err
}

type unexpectedStatusError int

func (e unexpectedStatusError) Error() string { return "unexpected core status" }
func errUnexpectedStatus(code int) error      { return unexpectedStatusError(code) }
