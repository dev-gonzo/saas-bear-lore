package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerContinuityPlanningRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	// UC-203..205: Continuidade e alertas
	mux.HandleFunc("POST /api/continuity/detect", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/continuity/detect", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/continuity/alerts", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/continuity/alerts", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/continuity/alerts/{id}/resolve", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/continuity/alerts/"+r.PathValue("id")+"/resolve", subject, workspaceID, payload, http.StatusOK)
		})
	})

	// UC-206..210: Grafo de conhecimento
	mux.HandleFunc("GET /api/graph", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/graph"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/graph/expand", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/graph/expand"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/graph/evidence", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/graph/evidence"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/graph/relationships", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/graph/relationships", subject, workspaceID, payload, http.StatusCreated)
		})
	})

	// UC-211..215: Planos narrativos, itens e Kanban
	mux.HandleFunc("POST /api/plans", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/plans", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/plans", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/plans", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/plans/{id}/items", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/plans/"+r.PathValue("id")+"/items", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("PATCH /api/plan-items/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/plan-items/"+r.PathValue("id"), subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/plans/{id}/kanban", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/plans/"+r.PathValue("id")+"/kanban", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("PATCH /api/plan-items/{id}/move", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/plan-items/"+r.PathValue("id")+"/move", subject, workspaceID, payload, http.StatusOK)
		})
	})

	// UC-216..222: Mapas mentais e fluxos narrativos
	mux.HandleFunc("POST /api/mind-maps", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/mind-maps", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("POST /api/narrative-flows", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/narrative-flows", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/mind-maps/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/mind-maps/"+r.PathValue("id"), subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/mind-maps/{id}/nodes", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/mind-maps/"+r.PathValue("id")+"/nodes", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("PATCH /api/mind-map-nodes/{id}/position", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/mind-map-nodes/"+r.PathValue("id")+"/position", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/mind-maps/{id}/edges", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/mind-maps/"+r.PathValue("id")+"/edges", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("DELETE /api/mind-map-nodes/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodDelete, "/internal/mind-map-nodes/"+r.PathValue("id"), subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("PATCH /api/mind-map-nodes/{id}/link-entity", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/mind-map-nodes/"+r.PathValue("id")+"/link-entity", subject, workspaceID, payload, http.StatusOK)
		})
	})
}
