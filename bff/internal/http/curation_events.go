package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func handleOptionalBodyMutation(w http.ResponseWriter, r *http.Request, sessions *auth.Manager, fn func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error)) {
	session, _, err := sessions.Session(r)
	if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if session.WorkspaceID == "" {
		http.Error(w, "workspace unavailable", http.StatusForbidden)
		return
	}
	payload := map[string]any{}
	if r.Body != nil && r.ContentLength != 0 {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&payload)
	}
	raw, status, err := fn(session.Subject, session.WorkspaceID, payload)
	if err != nil {
		if len(raw) > 0 {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(status)
			_, _ = w.Write(raw)
			return
		}
		http.Error(w, "request rejected", status)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func registerCurationEventRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	// UC-123: Tipos de relação
	mux.HandleFunc("POST /api/relationship-types", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/relationship-types", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/relationship-types", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/relationship-types", subject, workspaceID, nil, http.StatusOK)
		})
	})

	// UC-124..126: Relações
	mux.HandleFunc("POST /api/relationships", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/relationships", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/relationships", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/relationships"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("DELETE /api/relationships/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodDelete, "/internal/relationships/"+r.PathValue("id"), subject, workspaceID, nil, http.StatusOK)
		})
	})

	// UC-127: Evidências
	mux.HandleFunc("POST /api/evidence", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/evidence", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/evidence", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/evidence"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})

	// UC-128..131: Fila de curadoria
	mux.HandleFunc("POST /api/curation/items", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/curation/items", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/curation/items", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/curation/items"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/curation/{id}/approve", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/curation/"+r.PathValue("id")+"/approve", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/curation/{id}/reject", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/curation/"+r.PathValue("id")+"/reject", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("PATCH /api/curation/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/curation/"+r.PathValue("id"), subject, workspaceID, payload, http.StatusOK)
		})
	})

	// UC-132..134: Mesclagem de entidades e undo
	mux.HandleFunc("POST /api/entities/merge-preview", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/entities/merge-preview", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/entities/merge", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/entities/merge", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("POST /api/entity-merges/{id}/undo", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/entity-merges/"+r.PathValue("id")+"/undo", subject, workspaceID, nil, http.StatusOK)
		})
	})

	// UC-135: Regras autorais de resolução de homônimos
	mux.HandleFunc("POST /api/resolution-rules", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/resolution-rules", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/resolution-rules", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/resolution-rules"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})

	// UC-136..142: Eventos narrativos, certeza, inferências, cronologia e perspectivas
	mux.HandleFunc("POST /api/events", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/events", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/events/search", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/events/search"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("PATCH /api/events/{id}/certainty", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/events/"+r.PathValue("id")+"/certainty", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/events/{id}/inferences", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/events/"+r.PathValue("id")+"/inferences", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("PUT /api/events/{id}/narrative-position", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPut, "/internal/events/"+r.PathValue("id")+"/narrative-position", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("PUT /api/events/{id}/chronology", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPut, "/internal/events/"+r.PathValue("id")+"/chronology", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/events/{id}/perspectives", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/events/"+r.PathValue("id")+"/perspectives", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/events/{id}/perspectives", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/events/"+r.PathValue("id")+"/perspectives", subject, workspaceID, nil, http.StatusOK)
		})
	})
}
