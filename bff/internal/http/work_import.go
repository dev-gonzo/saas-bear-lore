package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerWorkImportRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	// UC-283..286: Prévia, correção de capítulos, commit atômico e OCR local de PDF
	mux.HandleFunc("POST /api/imports/previews", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/imports/previews", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/imports/previews/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/imports/previews/"+r.PathValue("id"), subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("PATCH /api/imports/previews/{id}/chapters", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/imports/previews/"+r.PathValue("id")+"/chapters", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/imports/previews/{id}/commit", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/imports/previews/"+r.PathValue("id")+"/commit", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("POST /api/imports/ocr-pdf", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/imports/ocr-pdf", subject, workspaceID, payload, http.StatusOK)
		})
	})
}
