package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerCatalogRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	mux.HandleFunc("GET /api/catalogs", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/catalogs", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/catalogs", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/catalogs", subject, workspaceID, payload, http.StatusCreated)
		})
	})

	mux.HandleFunc("PATCH /api/catalogs/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/catalogs/"+r.PathValue("id"), subject, workspaceID, payload, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/catalogs/{id}/fields", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/catalogs/"+r.PathValue("id")+"/fields", subject, workspaceID, payload, http.StatusCreated)
		})
	})

	mux.HandleFunc("GET /api/entities", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/entities"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/entities", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/entities", subject, workspaceID, payload, http.StatusCreated)
		})
	})

	mux.HandleFunc("GET /api/entities/search", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/entities/search?"+r.URL.RawQuery, subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("GET /api/entities/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/entities/"+r.PathValue("id"), subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("PATCH /api/entities/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/entities/"+r.PathValue("id"), subject, workspaceID, payload, http.StatusOK)
		})
	})

	for _, act := range []struct{ pub, suffix string }{
		{"POST /api/entities/{id}/archive", "/archive"},
		{"POST /api/entities/{id}/restore", "/restore"},
	} {
		route := act
		mux.HandleFunc(route.pub, func(w http.ResponseWriter, r *http.Request) {
			session, _, err := sessions.Session(r)
			if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
				http.Error(w, "forbidden", 403)
				return
			}
			if session.WorkspaceID == "" {
				http.Error(w, "workspace unavailable", 403)
				return
			}
			_, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/entities/"+r.PathValue("id")+route.suffix, session.Subject, session.WorkspaceID, nil, http.StatusNoContent)
			if err != nil {
				http.Error(w, "entity rejected", status)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}

	mux.HandleFunc("POST /api/entities/{id}/facts", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/entities/"+r.PathValue("id")+"/facts", subject, workspaceID, payload, http.StatusCreated)
		})
	})

	mux.HandleFunc("PATCH /api/facts/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/facts/"+r.PathValue("id"), subject, workspaceID, payload, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/entities/{id}/aliases", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/entities/"+r.PathValue("id")+"/aliases", subject, workspaceID, payload, http.StatusCreated)
		})
	})

	mux.HandleFunc("DELETE /api/aliases/{id}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		_, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodDelete, "/internal/aliases/"+r.PathValue("id"), session.Subject, session.WorkspaceID, nil, http.StatusNoContent)
		if err != nil {
			http.Error(w, "alias rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/mentions", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/mentions", subject, workspaceID, payload, http.StatusCreated)
		})
	})

	mux.HandleFunc("PATCH /api/mentions/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/mentions/"+r.PathValue("id"), subject, workspaceID, payload, http.StatusOK)
		})
	})
}
