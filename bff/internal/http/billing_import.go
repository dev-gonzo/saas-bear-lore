package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerBillingImportRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	// UC-263..268, UC-270, UC-272, UC-273: Créditos, BYOK, billing sandbox, collab sync e publicação
	mux.HandleFunc("POST /api/ai/credits", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/credits", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/ai/credits", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/ai/credits", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/byok", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/byok", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/ai/byok", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/ai/byok", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/billing/checkout", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/billing/checkout", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("POST /api/billing/webhook", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/billing/webhook", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/billing/subscription", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/billing/subscription", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/billing/subscription/cancel-renewal", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/billing/subscription/cancel-renewal", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/scenes/{id}/collab-sync", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/scenes/"+r.PathValue("id")+"/collab-sync", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ops/production-publish", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ops/production-publish", subject, workspaceID, payload, http.StatusOK)
		})
	})

	// UC-278..282: Extração estrutural DOCX/PDF, regras de capítulo, política local-small e desambiguação
	mux.HandleFunc("POST /api/imports/extract-docx", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/imports/extract-docx", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("POST /api/imports/extract-pdf", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/imports/extract-pdf", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("POST /api/imports/detect-chapters", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/imports/detect-chapters", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/local-policy", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/local-policy", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/imports/disambiguate-chapters", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/imports/disambiguate-chapters", subject, workspaceID, payload, http.StatusOK)
		})
	})
}
