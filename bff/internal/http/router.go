package http

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/config"
)

type health struct {
	Status    string    `json:"status"`
	Service   string    `json:"service"`
	Timestamp time.Time `json:"timestamp"`
}

func NewRouter(logger *slog.Logger, cfg config.Config, sessions *auth.Manager) http.Handler {
	core := clients.NewCoreClient(cfg)
	ai := clients.NewAIClient(cfg)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, r *http.Request) { writeHealth(w) })
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) { writeHealth(w) })
	mux.HandleFunc("GET /api/technical/session", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]string{"subject": session.Subject, "csrfToken": session.CSRF, "workspaceId": session.WorkspaceID})
	})
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]string{"name": session.Name, "email": session.Email, "workspaceId": session.WorkspaceID})
	})
	mux.HandleFunc("GET /api/workspaces", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		workspaces, err := core.ListWorkspaces(r.Context(), session.Subject)
		if err != nil {
			http.Error(w, "service unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": workspaces})
	})
	mux.HandleFunc("PUT /api/session/workspace", func(w http.ResponseWriter, r *http.Request) {
		session, sessionID, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var payload struct {
			WorkspaceID string `json:"workspaceId"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&payload) != nil {
			http.Error(w, "invalid workspace selection", http.StatusBadRequest)
			return
		}
		workspace, status, err := core.SelectWorkspace(r.Context(), session.Subject, payload.WorkspaceID)
		if err != nil {
			if status == http.StatusForbidden || status == http.StatusBadRequest {
				http.Error(w, "workspace unavailable", status)
				return
			}
			http.Error(w, "service unavailable", http.StatusBadGateway)
			return
		}
		if err := sessions.UpdateWorkspace(r.Context(), sessionID, workspace.ID); err != nil {
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(workspace)
	})
	mux.HandleFunc("PATCH /api/workspaces/{id}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var payload struct {
			Name            string `json:"name"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload) != nil {
			http.Error(w, "invalid workspace rename", http.StatusBadRequest)
			return
		}
		workspace, status, err := core.RenameWorkspace(r.Context(), session.Subject, r.PathValue("id"), payload.Name, payload.ExpectedVersion)
		if err != nil {
			switch status {
			case http.StatusBadRequest, http.StatusForbidden, http.StatusConflict:
				http.Error(w, "workspace rename rejected", status)
			default:
				http.Error(w, "service unavailable", http.StatusBadGateway)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(workspace)
	})
	mux.HandleFunc("POST /api/workspaces/personal", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var payload struct {
			Name string `json:"name"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload) != nil || len(payload.Name) == 0 || len(payload.Name) > 120 {
			http.Error(w, "invalid workspace", http.StatusBadRequest)
			return
		}
		workspace, err := core.CreatePersonalWorkspace(r.Context(), session.Subject, payload.Name)
		if err != nil {
			http.Error(w, "service unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		status := http.StatusOK
		if workspace.Created {
			status = http.StatusCreated
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(workspace)
	})
	mux.HandleFunc("POST /api/universes", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&payload) != nil {
			http.Error(w, "invalid universe", 400)
			return
		}
		universe, status, err := core.CreateUniverse(r.Context(), session.Subject, session.WorkspaceID, payload.Name, payload.Description)
		if err != nil {
			http.Error(w, "universe rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(universe)
	})
	mux.HandleFunc("GET /api/universes", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		includeArchived := r.URL.Query().Get("includeArchived") == "true"
		items, status, err := core.ListUniverses(r.Context(), session.Subject, session.WorkspaceID, 20, 0, includeArchived)
		if err != nil {
			http.Error(w, "universes unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "limit": 20, "offset": 0})
	})
	mux.HandleFunc("PATCH /api/universes/{id}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload struct {
			Name            string `json:"name"`
			Description     string `json:"description"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&payload) != nil {
			http.Error(w, "invalid universe", 400)
			return
		}
		universe, status, err := core.UpdateUniverse(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), payload.Name, payload.Description, payload.ExpectedVersion)
		if err != nil {
			http.Error(w, "universe rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(universe)
	})
	mux.HandleFunc("POST /api/universes/{id}/archive", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		status, err := core.ArchiveUniverse(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "universe rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/universes/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		status, err := core.RestoreUniverse(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "universe rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/workspaces/{id}/invitations", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload struct {
			Email string `json:"email"`
			Role  string `json:"role"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload) != nil {
			http.Error(w, "invalid invitation", 400)
			return
		}
		invitation, status, err := core.CreateInvitation(r.Context(), session.Subject, r.PathValue("id"), payload.Email, payload.Role)
		if err != nil {
			http.Error(w, "invitation rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(invitation)
	})
	mux.HandleFunc("POST /api/invitations/{token}/accept", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		workspace, status, err := core.AcceptInvitation(r.Context(), session.Subject, session.Email, r.PathValue("token"))
		if err != nil {
			http.Error(w, "invitation unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(workspace)
	})
	mux.HandleFunc("GET /api/workspaces/{id}/members", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		members, status, err := core.Members(r.Context(), session.Subject, r.PathValue("id"))
		if err != nil {
			http.Error(w, "members unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": members})
	})
	mux.HandleFunc("PATCH /api/workspaces/{id}/members/{subject}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload struct {
			Role string `json:"role"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&payload) != nil {
			http.Error(w, "invalid member", 400)
			return
		}
		member, status, err := core.UpdateMemberRole(r.Context(), session.Subject, r.PathValue("id"), r.PathValue("subject"), payload.Role)
		if err != nil {
			http.Error(w, "member rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(member)
	})
	mux.HandleFunc("DELETE /api/workspaces/{id}/members/{subject}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		status, err := core.RevokeMember(r.Context(), session.Subject, r.PathValue("id"), r.PathValue("subject"))
		if err != nil {
			http.Error(w, "member rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/technical/core-context", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		result, err := core.Context(r.Context(), session.Subject)
		if err != nil {
			http.Error(w, "service unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(result)
	})
	mux.HandleFunc("POST /api/technical/ai/mock", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		contextData, err := core.Context(r.Context(), session.Subject)
		if err != nil {
			http.Error(w, "service unavailable", http.StatusBadGateway)
			return
		}
		var payload struct {
			Prompt string `json:"prompt"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&payload) != nil || payload.Prompt == "" {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		result, err := ai.Mock(r.Context(), session.Subject, contextData["tenantId"], payload.Prompt)
		if err != nil {
			http.Error(w, "service unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(result)
	})
	mux.HandleFunc("GET /api/technical/ai/mock-events", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		contextData, err := core.Context(r.Context(), session.Subject)
		if err != nil {
			http.Error(w, "service unavailable", http.StatusBadGateway)
			return
		}
		result, err := ai.Mock(r.Context(), session.Subject, contextData["tenantId"], "sse technical fixture")
		if err != nil {
			http.Error(w, "service unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		payload, _ := json.Marshal(result)
		_, _ = fmt.Fprintf(w, "event: completed\ndata: %s\n\n", payload)
		if flush, ok := w.(http.Flusher); ok {
			flush.Flush()
		}
	})
	registerWorkRoutes(mux, sessions, core)
	registerDashboardRoutes(mux, sessions, core)
	registerArtifactRoutes(mux, sessions, core)
	registerManuscriptRoutes(mux, sessions, core)
	registerReviewRoutes(mux, sessions, core, ai)
	registerCatalogRoutes(mux, sessions, core)
	registerCurationEventRoutes(mux, sessions, core)
	registerNarrativeResearchRoutes(mux, sessions, core)
	registerAuthorContentRoutes(mux, sessions, core)
	registerRAGAIRoutes(mux, sessions, core)
	registerContinuityPlanningRoutes(mux, sessions, core)
	registerArcsEditorialGoalsRoutes(mux, sessions, core)
	registerReportsOpsPlansRoutes(mux, sessions, core)
	registerBillingImportRoutes(mux, sessions, core)
	registerWorkImportRoutes(mux, sessions, core)
	if cfg.FrontendDistDir != "" {
		mux.Handle("/", spaHandler(cfg.FrontendDistDir))
	}
	return requestLog(logger, mux)
}

func spaHandler(distDir string) http.Handler {
	fileServer := http.FileServer(http.Dir(distDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/health/") {
			http.NotFound(w, r)
			return
		}
		cleanPath := filepath.Clean(strings.TrimLeft(r.URL.Path, "/"))
		if cleanPath != "." && cleanPath != "" {
			fullPath := filepath.Join(distDir, cleanPath)
			if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		http.ServeFile(w, r, filepath.Join(distDir, "index.html"))
	})
}
func writeHealth(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(health{Status: "ok", Service: "bff", Timestamp: time.Now().UTC()})
}
func requestLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		logger.Info("http request", "method", r.Method, "path", r.URL.Path)
	})
}
