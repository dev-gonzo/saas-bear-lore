package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/config"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Workspace struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Version int    `json:"version"`
	Created bool   `json:"created"`
}
type Invitation struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	Token     string `json:"token"`
	ExpiresAt string `json:"expiresAt"`
}
type Member struct {
	Subject string `json:"subject"`
	Role    string `json:"role"`
}
type Universe struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     int    `json:"version"`
	ArchivedAt  string `json:"archivedAt,omitempty"`
}

func (c *CoreClient) ListWorkspaces(ctx context.Context, subject string) ([]Workspace, error) {
	token, err := c.token.Token(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/internal/workspaces", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("core rejected workspaces")
	}
	var v struct {
		Items []Workspace `json:"items"`
	}
	err = json.NewDecoder(resp.Body).Decode(&v)
	return v.Items, err
}

func (c *CoreClient) SelectWorkspace(ctx context.Context, subject, workspaceID string) (Workspace, int, error) {
	var result Workspace
	token, err := c.token.Token(ctx)
	if err != nil {
		return result, 0, err
	}
	body, err := json.Marshal(map[string]string{"workspaceId": workspaceID})
	if err != nil {
		return result, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.baseURL+"/internal/session/workspace", bytes.NewReader(body))
	if err != nil {
		return result, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return result, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, resp.StatusCode, fmt.Errorf("core rejected workspace selection")
	}
	return result, http.StatusOK, json.NewDecoder(resp.Body).Decode(&result)
}

func (c *CoreClient) RenameWorkspace(ctx context.Context, subject, workspaceID, name string, expectedVersion int) (Workspace, int, error) {
	var result Workspace
	token, err := c.token.Token(ctx)
	if err != nil {
		return result, 0, err
	}
	body, err := json.Marshal(map[string]any{"name": name, "expectedVersion": expectedVersion})
	if err != nil {
		return result, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, c.baseURL+"/internal/workspaces/"+workspaceID, bytes.NewReader(body))
	if err != nil {
		return result, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return result, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, resp.StatusCode, fmt.Errorf("core rejected workspace rename")
	}
	return result, http.StatusOK, json.NewDecoder(resp.Body).Decode(&result)
}

type staticToken struct {
	AccessToken string
}

type staticTokenSource struct{}

func (s *staticTokenSource) Token(_ context.Context) (staticToken, error) {
	return staticToken{AccessToken: "desktop-local"}, nil
}

type CoreClient struct {
	http              *http.Client
	longHTTP          *http.Client
	token             *staticTokenSource
	baseURL, tenantID string
}

func NewCoreClient(cfg config.Config) *CoreClient {
	return &CoreClient{
		http:     NewHTTPClient(cfg.RequestTimeout),
		longHTTP: NewHTTPClient(600 * time.Second),
		token:    &staticTokenSource{},
		baseURL:  strings.TrimRight(cfg.CoreAPIURL, "/"),
		tenantID: cfg.TechnicalTenantID,
	}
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
func (c *CoreClient) CreatePersonalWorkspace(ctx context.Context, subject, name string) (Workspace, error) {
	var result Workspace
	token, err := c.token.Token(ctx)
	if err != nil {
		return result, fmt.Errorf("service token: %w", err)
	}
	body, _ := json.Marshal(map[string]string{"name": name})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/workspaces/personal", bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("core rejected workspace")
	}
	return result, json.NewDecoder(resp.Body).Decode(&result)
}

func (c *CoreClient) CreateInvitation(ctx context.Context, subject, workspaceID, email, role string) (Invitation, int, error) {
	var result Invitation
	token, err := c.token.Token(ctx)
	if err != nil {
		return result, 0, err
	}
	body, _ := json.Marshal(map[string]string{"email": email, "role": role})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/workspaces/"+workspaceID+"/invitations", bytes.NewReader(body))
	if err != nil {
		return result, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return result, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return result, resp.StatusCode, fmt.Errorf("core rejected invitation")
	}
	return result, resp.StatusCode, json.NewDecoder(resp.Body).Decode(&result)
}
func (c *CoreClient) AcceptInvitation(ctx context.Context, subject, email, invitationToken string) (Workspace, int, error) {
	var result struct {
		WorkspaceID string `json:"workspaceId"`
		Role        string `json:"role"`
	}
	token, err := c.token.Token(ctx)
	if err != nil {
		return Workspace{}, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/invitations/"+url.PathEscape(invitationToken)+"/accept", nil)
	if err != nil {
		return Workspace{}, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("X-Bear-Lore-Email", email)
	resp, err := c.http.Do(req)
	if err != nil {
		return Workspace{}, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Workspace{}, resp.StatusCode, fmt.Errorf("core rejected invitation acceptance")
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return Workspace{}, http.StatusBadGateway, err
	}
	return c.SelectWorkspace(ctx, subject, result.WorkspaceID)
}
func (c *CoreClient) Members(ctx context.Context, subject, workspaceID string) ([]Member, int, error) {
	token, err := c.token.Token(ctx)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/internal/workspaces/"+workspaceID+"/members", nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, resp.StatusCode, fmt.Errorf("core rejected members")
	}
	var data struct {
		Items []Member `json:"items"`
	}
	err = json.NewDecoder(resp.Body).Decode(&data)
	return data.Items, 200, err
}
func (c *CoreClient) UpdateMemberRole(ctx context.Context, subject, workspaceID, member, role string) (Member, int, error) {
	var result Member
	token, err := c.token.Token(ctx)
	if err != nil {
		return result, 0, err
	}
	body, _ := json.Marshal(map[string]string{"role": role})
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, c.baseURL+"/internal/workspaces/"+workspaceID+"/members/"+url.PathEscape(member), bytes.NewReader(body))
	if err != nil {
		return result, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return result, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return result, resp.StatusCode, fmt.Errorf("core rejected role")
	}
	return result, 200, json.NewDecoder(resp.Body).Decode(&result)
}
func (c *CoreClient) RevokeMember(ctx context.Context, subject, workspaceID, member string) (int, error) {
	token, err := c.token.Token(ctx)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+"/internal/workspaces/"+workspaceID+"/members/"+url.PathEscape(member), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return resp.StatusCode, fmt.Errorf("core rejected revoke")
	}
	return resp.StatusCode, nil
}

func (c *CoreClient) CreateUniverse(ctx context.Context, subject, workspaceID, name, description string) (Universe, int, error) {
	var result Universe
	token, err := c.token.Token(ctx)
	if err != nil {
		return result, 0, err
	}
	body, _ := json.Marshal(map[string]string{"name": name, "description": description})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/universes", bytes.NewReader(body))
	if err != nil {
		return result, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("X-Bear-Lore-Workspace-Id", workspaceID)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return result, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 201 {
		return result, resp.StatusCode, fmt.Errorf("core rejected universe")
	}
	return result, 201, json.NewDecoder(resp.Body).Decode(&result)
}
func (c *CoreClient) ListUniverses(ctx context.Context, subject, workspaceID string, limit, offset int, includeArchived bool) ([]Universe, int, error) {
	token, err := c.token.Token(ctx)
	if err != nil {
		return nil, 0, err
	}
	target := fmt.Sprintf("%s/internal/universes?limit=%d&offset=%d", c.baseURL, limit, offset)
	if includeArchived {
		target += "&includeArchived=true"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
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
	if resp.StatusCode != 200 {
		return nil, resp.StatusCode, fmt.Errorf("core rejected universe list")
	}
	var data struct {
		Items []Universe `json:"items"`
	}
	err = json.NewDecoder(resp.Body).Decode(&data)
	return data.Items, 200, err
}

func (c *CoreClient) UpdateUniverse(ctx context.Context, subject, workspaceID, universeID, name, description string, expectedVersion int) (Universe, int, error) {
	var result Universe
	token, err := c.token.Token(ctx)
	if err != nil {
		return result, 0, err
	}
	body, _ := json.Marshal(map[string]any{"name": name, "description": description, "expectedVersion": expectedVersion})
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, c.baseURL+"/internal/universes/"+url.PathEscape(universeID), bytes.NewReader(body))
	if err != nil {
		return result, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("X-Bear-Lore-Workspace-Id", workspaceID)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return result, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, resp.StatusCode, fmt.Errorf("core rejected universe update")
	}
	return result, http.StatusOK, json.NewDecoder(resp.Body).Decode(&result)
}

func (c *CoreClient) ArchiveUniverse(ctx context.Context, subject, workspaceID, universeID string) (int, error) {
	return c.postUniverseAction(ctx, subject, workspaceID, universeID, "archive")
}

func (c *CoreClient) RestoreUniverse(ctx context.Context, subject, workspaceID, universeID string) (int, error) {
	return c.postUniverseAction(ctx, subject, workspaceID, universeID, "restore")
}

func (c *CoreClient) postUniverseAction(ctx context.Context, subject, workspaceID, universeID, action string) (int, error) {
	token, err := c.token.Token(ctx)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/universes/"+url.PathEscape(universeID)+"/"+action, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("X-Bear-Lore-Subject", subject)
	req.Header.Set("X-Bear-Lore-Workspace-Id", workspaceID)
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return resp.StatusCode, fmt.Errorf("core rejected universe %s", action)
	}
	return http.StatusNoContent, nil
}
