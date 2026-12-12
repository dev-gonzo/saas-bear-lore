package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerManuscriptRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	mux.HandleFunc("POST /api/works/{id}/manuscript", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		raw, status, err := core.CreateWorkManuscript(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "manuscript rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("POST /api/manuscripts/{id}/parts", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.CreateManuscriptPart(r.Context(), subject, workspaceID, r.PathValue("id"), payload)
		})
	})

	mux.HandleFunc("POST /api/manuscripts/{id}/chapters", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.CreateManuscriptChapter(r.Context(), subject, workspaceID, r.PathValue("id"), payload)
		})
	})

	mux.HandleFunc("POST /api/chapters/{id}/scenes", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.CreateChapterScene(r.Context(), subject, workspaceID, r.PathValue("id"), payload)
		})
	})

	mux.HandleFunc("GET /api/manuscripts/{id}/outline", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		raw, status, err := core.GetManuscriptOutline(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "outline unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("PATCH /api/sections/{id}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.RenameSection(r.Context(), subject, workspaceID, r.PathValue("id"), payload)
		})
	})

	mux.HandleFunc("PUT /api/sections/{id}/position", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ReorderSection(r.Context(), subject, workspaceID, r.PathValue("id"), payload)
		})
	})

	mux.HandleFunc("POST /api/sections/{id}/archive", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		status, err := core.ArchiveSection(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "archive rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/sections/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		status, err := core.RestoreSection(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "restore rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/sections/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/sections/"+r.PathValue("id")+"/content", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("PUT /api/sections/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPut, "/internal/sections/"+r.PathValue("id")+"/content", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/sections/{id}/content/chunk", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/sections/"+r.PathValue("id")+"/content/chunk", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/sections/{id}/content/commit", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/sections/"+r.PathValue("id")+"/content/commit", subject, workspaceID, payload, http.StatusOK)
		})
	})

	mux.HandleFunc("GET /api/scenes/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/scenes/"+r.PathValue("id")+"/content", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("PUT /api/scenes/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPut, "/internal/scenes/"+r.PathValue("id")+"/content", subject, workspaceID, payload, http.StatusOK)
		})
	})

	mux.HandleFunc("GET /api/scenes/{id}/revisions", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/scenes/"+r.PathValue("id")+"/revisions", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("GET /api/scenes/{id}/diff", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/scenes/"+r.PathValue("id")+"/diff?"+r.URL.RawQuery, subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/scenes/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/scenes/"+r.PathValue("id")+"/restore", subject, workspaceID, payload, http.StatusOK)
		})
	})

	mux.HandleFunc("GET /api/manuscripts/{id}/word-count", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/manuscripts/"+r.PathValue("id")+"/word-count", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("GET /api/manuscripts/{id}/snapshots", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/manuscripts/"+r.PathValue("id")+"/snapshots", subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/manuscripts/{id}/snapshots", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/manuscripts/"+r.PathValue("id")+"/snapshots", subject, workspaceID, payload, http.StatusCreated)
		})
	})

	mux.HandleFunc("GET /api/scenes/{id}/comments", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			path := "/internal/scenes/" + r.PathValue("id") + "/comments"
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, path, subject, workspaceID, nil, http.StatusOK)
		})
	})

	mux.HandleFunc("POST /api/scenes/{id}/comments", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/scenes/"+r.PathValue("id")+"/comments", subject, workspaceID, payload, http.StatusCreated)
		})
	})

	mux.HandleFunc("POST /api/comments/{id}/resolve", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		raw, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/comments/"+r.PathValue("id")+"/resolve", session.Subject, session.WorkspaceID, nil, http.StatusOK)
		if err != nil {
			http.Error(w, "comment rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(raw)
	})

	for _, pair := range []struct {
		pub, internal string
		status        int
	}{
		{"POST /api/imports/txt", "/internal/imports/txt", http.StatusCreated},
		{"POST /api/imports/markdown", "/internal/imports/markdown", http.StatusCreated},
		{"POST /api/imports/docx", "/internal/imports/docx", http.StatusCreated},
		{"POST /api/exports/markdown", "/internal/exports/markdown", http.StatusOK},
		{"POST /api/exports/docx", "/internal/exports/docx", http.StatusOK},
		{"POST /api/exports/pdf", "/internal/exports/pdf", http.StatusOK},
		{"POST /api/exports/epub", "/internal/exports/epub", http.StatusOK},
	} {
		route := pair
		mux.HandleFunc(route.pub, func(w http.ResponseWriter, r *http.Request) {
			handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
				return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, route.internal, subject, workspaceID, payload, route.status)
			})
		})
	}

	mux.HandleFunc("GET /api/manuscripts/{id}/layout", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/manuscripts/"+r.PathValue("id")+"/layout", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("PUT /api/manuscripts/{id}/layout", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPut, "/internal/manuscripts/"+r.PathValue("id")+"/layout", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("PATCH /api/sections/{id}/opening", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/sections/"+r.PathValue("id")+"/opening", subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("GET /api/editorial-templates", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptQuery(w, r, sessions, func(subject, workspaceID string) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodGet, "/internal/editorial-templates", subject, workspaceID, nil, http.StatusOK)
		})
	})
	mux.HandleFunc("POST /api/editorial-templates", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPost, "/internal/editorial-templates", subject, workspaceID, payload, http.StatusCreated)
		})
	})
	mux.HandleFunc("PATCH /api/editorial-templates/{templateId}", func(w http.ResponseWriter, r *http.Request) {
		handleManuscriptMutation(w, r, sessions, func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error) {
			return core.ProxyManuscriptJSON(r.Context(), http.MethodPatch, "/internal/editorial-templates/"+r.PathValue("templateId"), subject, workspaceID, payload, http.StatusOK)
		})
	})
	mux.HandleFunc("DELETE /api/editorial-templates/{templateId}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		if r.Header.Get("X-CSRF-Token") == "" || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "csrf", 403)
			return
		}
		_, status, err := core.ProxyManuscriptJSON(r.Context(), http.MethodDelete, "/internal/editorial-templates/"+r.PathValue("templateId"), session.Subject, session.WorkspaceID, nil, http.StatusNoContent)
		if err != nil && status != http.StatusNoContent {
			http.Error(w, "delete failed", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func handleManuscriptQuery(
	w http.ResponseWriter,
	r *http.Request,
	sessions *auth.Manager,
	call func(subject, workspaceID string) (json.RawMessage, int, error),
) {
	session, _, err := sessions.Session(r)
	if err != nil {
		http.Error(w, "unauthorized", 401)
		return
	}
	if session.WorkspaceID == "" {
		http.Error(w, "workspace unavailable", 403)
		return
	}
	raw, status, err := call(session.Subject, session.WorkspaceID)
	if err != nil {
		http.Error(w, "manuscript unavailable", status)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(raw)
}

func handleManuscriptMutation(
	w http.ResponseWriter,
	r *http.Request,
	sessions *auth.Manager,
	call func(subject, workspaceID string, payload map[string]any) (json.RawMessage, int, error),
) {
	session, _, err := sessions.Session(r)
	if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
		http.Error(w, "forbidden", 403)
		return
	}
	var payload map[string]any
	if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024*1024)).Decode(&payload) != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	raw, status, err := call(session.Subject, session.WorkspaceID, payload)
	if err != nil {
		var coreErr *clients.CoreResponseError
		if errors.As(err, &coreErr) && json.Valid(coreErr.Body) {
			w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
			w.WriteHeader(coreErr.StatusCode)
			_, _ = w.Write(coreErr.Body)
			return
		}
		http.Error(w, "manuscript rejected", status)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}
