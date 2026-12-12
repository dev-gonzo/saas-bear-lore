package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerAuthorContentRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	mux.HandleFunc("GET /api/works/{workId}/author-references", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/works/"+r.PathValue("workId")+"/author-references", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/works/{workId}/author-references", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("workId")+"/author-references", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("PATCH /api/works/{workId}/author-references/{referenceId}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			path := "/internal/works/" + r.PathValue("workId") + "/author-references/" + r.PathValue("referenceId")
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, path, subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("DELETE /api/works/{workId}/author-references/{referenceId}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			path := "/internal/works/" + r.PathValue("workId") + "/author-references/" + r.PathValue("referenceId")
			return core.ProxyManuscriptJSON(r.Context(), http.MethodDelete, path, subject, workspaceID, map[string]any{}, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/works/{workId}/chapter-notes", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/works/"+r.PathValue("workId")+"/chapter-notes", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/works/{workId}/sections/{sectionId}/chapter-notes", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			path := "/internal/works/" + r.PathValue("workId") + "/sections/" + r.PathValue("sectionId") + "/chapter-notes"
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, path, subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("PATCH /api/works/{workId}/chapter-notes/{noteId}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			path := "/internal/works/" + r.PathValue("workId") + "/chapter-notes/" + r.PathValue("noteId")
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, path, subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("DELETE /api/works/{workId}/chapter-notes/{noteId}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			path := "/internal/works/" + r.PathValue("workId") + "/chapter-notes/" + r.PathValue("noteId")
			return core.ProxyManuscriptJSON(r.Context(), http.MethodDelete, path, subject, workspaceID, map[string]any{}, http.StatusOK)
		})
	})
}
