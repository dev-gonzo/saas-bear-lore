package http

import (
	"encoding/json"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerRAGAIRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	// UC-163..171: RAG híbrido, embeddings, invalidação, reindexação e contexto autorizado
	mux.HandleFunc("GET /api/search/text", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/search/text"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/indexing/embeddings", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/indexing/embeddings", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("POST /api/search/similarity", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/search/similarity", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/search/structured", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/search/structured"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/search/relations", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/search/relations"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/search/hybrid", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/search/hybrid", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/indexing/invalidate", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/indexing/invalidate", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/indexing/reindex", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/indexing/reindex", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/context/build", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/context/build", subject, workspaceID, payload, http.StatusOK)
		})
	})

	// UC-172..182: Governança de IA, orçamento, jobs, intenção, plano e conversas
	mux.HandleFunc("POST /api/ai/providers", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/providers", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/ai/providers", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/ai/providers", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/skills/model-selection", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/skills/model-selection", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/prompts", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/prompts", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("POST /api/ai/budget/config", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/budget/config", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/budget/reserve", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/budget/reserve", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/usage/record", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/usage/record", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("POST /api/ai/execute-fallback", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/execute-fallback", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/jobs", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/jobs", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/ai/jobs", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/ai/jobs", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/jobs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/jobs/"+r.PathValue("id")+"/cancel", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/jobs/{id}/complete", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/jobs/"+r.PathValue("id")+"/complete", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/intent/interpret", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/intent/interpret", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/query-plan", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/query-plan", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/ai/conversations", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/ai/conversations", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/conversations", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/conversations", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("DELETE /api/ai/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodDelete, "/internal/ai/conversations/"+r.PathValue("id"), subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/ai/conversations/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/ai/conversations/"+r.PathValue("id")+"/messages", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/ai/conversations/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/ai/conversations/"+r.PathValue("id")+"/messages", subject, workspaceID, nil, http.StatusOK)
		})
	})

	// UC-186..202: Pipeline de extração narrativa e curadoria
	mux.HandleFunc("POST /api/extractions/scenes/{sectionId}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/extractions/scenes/"+r.PathValue("sectionId"), subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("GET /api/extractions/jobs/{jobId}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/extractions/jobs/"+r.PathValue("jobId"), subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/extractions/jobs/{jobId}/resolve-candidates", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/extractions/jobs/"+r.PathValue("jobId")+"/resolve-candidates", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/extractions/jobs/{jobId}/forward-curation", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/extractions/jobs/"+r.PathValue("jobId")+"/forward-curation", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/extractions/scenes/{sectionId}/mark-stale", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/extractions/scenes/"+r.PathValue("sectionId")+"/mark-stale", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/ai/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/ai/conversations/"+r.PathValue("id"), subject, workspaceID, nil, http.StatusOK)
		})
	})

	// Contextualização sob demanda por capítulo, obra inteira, grafo e chat sobre o manuscrito
	mux.HandleFunc("POST /api/works/{workId}/contextualize-jobs", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			if payload == nil {
				payload = map[string]any{}
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("workId")+"/contextualize-jobs", subject, workspaceID, payload, http.StatusAccepted)
		})
	})
	mux.HandleFunc("GET /api/works/{workId}/contextualize-jobs/{jobId}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/works/"+r.PathValue("workId")+"/contextualize-jobs/"+r.PathValue("jobId"), subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/works/{workId}/contextualize-jobs/{jobId}/cancel", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("workId")+"/contextualize-jobs/"+r.PathValue("jobId")+"/cancel", subject, workspaceID, map[string]any{}, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/works/{workId}/contextualize-all", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			if payload == nil {
				payload = map[string]any{}
			}
			return core.ProxyLongManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("workId")+"/contextualize-all", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/works/{workId}/sections/{sectionId}/contextualize", func(w http.ResponseWriter, r *http.Request) {
		handleOptionalBodyMutation(w, r, sessions, func(subject, workspaceID string, _ map[string]any) (json.RawMessage, int, error) {
			return core.ProxyLongManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("workId")+"/sections/"+r.PathValue("sectionId")+"/contextualize", subject, workspaceID, map[string]any{}, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/works/{workId}/sections/{sectionId}/contextualization", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/works/"+r.PathValue("workId")+"/sections/"+r.PathValue("sectionId")+"/contextualization", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/works/{workId}/contextualization/graph", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/works/"+r.PathValue("workId")+"/contextualization/graph", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/works/{workId}/contextualization/content", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/works/"+r.PathValue("workId")+"/contextualization/content", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/works/{workId}/chat", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyLongManuscriptJSON(r.Context(), http.MethodPost, "/internal/works/"+r.PathValue("workId")+"/chat", subject, workspaceID, payload, http.StatusOK)
		})
	})
}
