package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerReportsOpsPlansRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	proxyGet := func(internalPath string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
				path := internalPath
				if r.URL.RawQuery != "" {
					path += "?" + r.URL.RawQuery
				}
				return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
			})
		}
	}

	// UC-243..251: Relatórios e produtividade
	mux.HandleFunc("GET /api/reports/chapter-sizes", proxyGet("/internal/reports/chapter-sizes"))
	mux.HandleFunc("GET /api/reports/character-presence", proxyGet("/internal/reports/character-presence"))
	mux.HandleFunc("GET /api/reports/event-distribution", proxyGet("/internal/reports/event-distribution"))
	mux.HandleFunc("GET /api/reports/curation-pending", proxyGet("/internal/reports/curation-pending"))
	mux.HandleFunc("GET /api/reports/open-mysteries", proxyGet("/internal/reports/open-mysteries"))
	mux.HandleFunc("GET /api/reports/word-frequency", proxyGet("/internal/reports/word-frequency"))
	mux.HandleFunc("GET /api/reports/dialogue-ratio", proxyGet("/internal/reports/dialogue-ratio"))
	mux.HandleFunc("GET /api/reports/narrative-tension", proxyGet("/internal/reports/narrative-tension"))
	mux.HandleFunc("GET /api/reports/ai-consumption", proxyGet("/internal/reports/ai-consumption"))

	// UC-252..262: Auditoria, notificações, privacidade, operação e planos comerciais
	mux.HandleFunc("POST /api/audit/events", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/audit/events", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/audit/events", proxyGet("/internal/audit/events"))

	mux.HandleFunc("POST /api/notifications", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/notifications", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/notifications", proxyGet("/internal/notifications"))
	mux.HandleFunc("POST /api/notifications/{id}/read", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/notifications/"+r.PathValue("id")+"/read", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/privacy/export", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/privacy/export", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/privacy/delete-requests", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/privacy/delete-requests", subject, workspaceID, nil, http.StatusCreated)
		})
	})
	mux.HandleFunc("POST /api/privacy/delete-requests/{id}/execute", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/privacy/delete-requests/"+r.PathValue("id")+"/execute", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("GET /api/ops/health", proxyGet("/internal/ops/health"))
	mux.HandleFunc("POST /api/ops/release-readiness", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ops/release-readiness", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ops/staging-publish", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ops/staging-publish", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/commercial/plans", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/commercial/plans", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("PUT /api/workspaces/plan", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPut, "/internal/workspaces/plan", subject, workspaceID, payload, http.StatusOK)
		})
	})
}
