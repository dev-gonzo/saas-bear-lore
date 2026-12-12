package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerReviewRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient, ai *clients.AIClient) {
	mux.HandleFunc("POST /api/works/{id}/review/check", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("id")+"/review/check", subject, workspaceID, payload, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/works/{id}/review/style-check", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyLongManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("id")+"/review/style-check", subject, workspaceID, payload, http.StatusOK)
		})
	})

	mux.HandleFunc("GET /api/review/dictionaries/personal", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		raw, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/review/dictionaries/personal", session.Subject, session.WorkspaceID, nil, http.StatusOK)
		if err != nil {
			http.Error(w, "dictionary unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("POST /api/review/dictionaries/personal", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload map[string]any
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&payload) != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		raw, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/review/dictionaries/personal", session.Subject, session.WorkspaceID, payload, http.StatusCreated)
		if err != nil {
			http.Error(w, "dictionary rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("DELETE /api/review/dictionaries/personal/{termId}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		_, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodDelete, "/internal/review/dictionaries/personal/"+r.PathValue("termId"), session.Subject, session.WorkspaceID, nil, http.StatusNoContent)
		if err != nil {
			http.Error(w, "delete rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/works/{id}/review/dictionary", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/works/"+r.PathValue("id")+"/review/dictionary", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/works/{id}/review/dictionary", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("id")+"/review/dictionary", subject, workspaceID, payload, http.StatusCreated)
		})
	})

	mux.HandleFunc("DELETE /api/works/{id}/review/dictionary/{termId}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		_, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodDelete, "/internal/works/"+r.PathValue("id")+"/review/dictionary/"+r.PathValue("termId"), session.Subject, session.WorkspaceID, nil, http.StatusNoContent)
		if err != nil {
			http.Error(w, "delete rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/works/{id}/review/preferences", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/works/"+r.PathValue("id")+"/review/preferences", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("PUT /api/works/{id}/review/preferences", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPut, "/internal/works/"+r.PathValue("id")+"/review/preferences", subject, workspaceID, payload, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/works/{id}/review/jobs", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload map[string]any
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload)
		if payload == nil {
			payload = map[string]any{}
		}
		raw, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("id")+"/review/jobs", session.Subject, session.WorkspaceID, payload, http.StatusCreated)
		if err != nil {
			http.Error(w, "review job rejected", status)
			return
		}
		var created struct {
			ID       string `json:"id"`
			Language string `json:"language"`
		}
		if json.Unmarshal(raw, &created) == nil && created.ID != "" {
			_ = ai.EnqueueManuscriptReview(r.Context(), created.ID, r.PathValue("id"), session.WorkspaceID, session.Subject, created.Language)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("GET /api/works/{id}/review/jobs/{jobId}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/works/"+r.PathValue("id")+"/review/jobs/"+r.PathValue("jobId"), subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/works/{id}/review/jobs/{jobId}/cancel", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		raw, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("id")+"/review/jobs/"+r.PathValue("jobId")+"/cancel", session.Subject, session.WorkspaceID, map[string]any{}, http.StatusOK)
		if err != nil {
			http.Error(w, "cancel rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(raw)
	})
}
