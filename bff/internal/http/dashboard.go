package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerDashboardRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	mux.HandleFunc("GET /api/dashboard/overview", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/dashboard/overview", subject, workspaceID, nil, http.StatusOK)
		})
	})
}
