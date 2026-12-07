package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerWorkRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	mux.HandleFunc("POST /api/works", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload map[string]any
		if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&payload) != nil {
			http.Error(w, "invalid work", 400)
			return
		}
		work, status, err := core.CreateWork(r.Context(), session.Subject, session.WorkspaceID, payload)
		if err != nil {
			http.Error(w, "work rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(work)
	})

	mux.HandleFunc("GET /api/works", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		q := r.URL.Query()
		items, status, err := core.ListWorks(
			r.Context(),
			session.Subject,
			session.WorkspaceID,
			q.Get("universeId"),
			q.Get("independent") == "true",
			q.Get("includeArchived") == "true",
		)
		if err != nil {
			http.Error(w, "works unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "limit": 20, "offset": 0})
	})

	mux.HandleFunc("GET /api/works/{id}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		work, status, err := core.GetWork(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "work unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(work)
	})

	mux.HandleFunc("PATCH /api/works/{id}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload map[string]any
		if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&payload) != nil {
			http.Error(w, "invalid work", 400)
			return
		}
		work, status, err := core.UpdateWork(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), payload)
		if err != nil {
			http.Error(w, "work rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(work)
	})

	mux.HandleFunc("PUT /api/works/{id}/universe", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload map[string]any
		if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload) != nil {
			http.Error(w, "invalid work link", 400)
			return
		}
		work, status, err := core.LinkWorkUniverse(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), payload)
		if err != nil {
			http.Error(w, "work link rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(work)
	})

	mux.HandleFunc("POST /api/works/{id}/archive", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		status, err := core.ArchiveWork(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "work rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/works/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		status, err := core.RestoreWork(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "work rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/works/{id}/duplicate", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		raw, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("id")+"/duplicate", session.Subject, session.WorkspaceID, map[string]any{}, http.StatusCreated)
		if err != nil {
			http.Error(w, "duplicate failed", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("PUT /api/works/{id}/permissions", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload map[string]any
		if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&payload) != nil {
			http.Error(w, "invalid permissions", 400)
			return
		}
		perms, status, err := core.SetWorkPermissions(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), payload)
		if err != nil {
			http.Error(w, "permissions rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(perms)
	})
}
