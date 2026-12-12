package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/config"
)

type Session struct {
	Subject     string `json:"subject"`
	CSRF        string `json:"csrf"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	WorkspaceID string `json:"workspaceId,omitempty"`
}

type Manager struct {
	mu          sync.RWMutex
	statePath   string
	workspaceID string
}

type persistedState struct {
	WorkspaceID string `json:"workspaceId"`
}

func New(_ context.Context, cfg config.Config) (*Manager, error) {
	m := &Manager{}
	if cfg.StateDir != "" {
		_ = os.MkdirAll(cfg.StateDir, 0o755)
		m.statePath = filepath.Join(cfg.StateDir, "bff-state.json")
		if raw, err := os.ReadFile(m.statePath); err == nil {
			var st persistedState
			if json.Unmarshal(raw, &st) == nil {
				m.workspaceID = st.WorkspaceID
			}
		}
	}
	return m, nil
}

func (m *Manager) Close() error { return nil }

func (m *Manager) Session(_ *http.Request) (Session, string, error) {
	m.mu.RLock()
	workspaceID := m.workspaceID
	m.mu.RUnlock()

	return Session{
		Subject:     "desktop-author",
		CSRF:        "local",
		Name:        "Autor",
		Email:       "local@bearlore.app",
		WorkspaceID: workspaceID,
	}, "local", nil
}

func (m *Manager) UpdateWorkspace(_ context.Context, _, workspaceID string) error {
	m.mu.Lock()
	m.workspaceID = workspaceID
	statePath := m.statePath
	m.mu.Unlock()

	if statePath != "" {
		raw, err := json.Marshal(persistedState{WorkspaceID: workspaceID})
		if err != nil {
			return err
		}
		return os.WriteFile(statePath, raw, 0o644)
	}
	return nil
}
