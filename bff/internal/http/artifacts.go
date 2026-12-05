package http

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
)

func registerArtifactRoutes(mux *http.ServeMux, sessions *auth.Manager, core *clients.CoreClient) {
	mux.HandleFunc("POST /api/artifacts/uploads", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload map[string]any
		if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&payload) != nil {
			http.Error(w, "invalid upload request", 400)
			return
		}
		res, status, err := core.InitArtifactUpload(r.Context(), session.Subject, session.WorkspaceID, payload)
		if err != nil {
			http.Error(w, "upload rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(res)
	})

	mux.HandleFunc("PUT /api/artifacts/uploads/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 26214401))
		if err != nil {
			http.Error(w, "payload too large", 400)
			return
		}
		q := r.URL.Query()
		status, err := core.UploadArtifactContent(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), q.Get("versionNumber"), q.Get("token"), q.Get("expires"), data, r.Header.Get("Content-Type"))
		if err != nil {
			http.Error(w, "upload failed", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/artifacts/uploads/{id}/complete", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload struct {
			Sha256        string `json:"sha256"`
			VersionNumber int    `json:"versionNumber"`
		}
		if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&payload) != nil {
			http.Error(w, "invalid complete payload", 400)
			return
		}
		artifact, status, err := core.CompleteArtifactUpload(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), payload.Sha256, payload.VersionNumber)
		if err != nil {
			http.Error(w, "complete rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(artifact)
	})

	mux.HandleFunc("POST /api/artifacts/{id}/scan", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		artifact, status, err := core.TriggerArtifactScan(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), r.URL.Query().Get("versionNumber"))
		if err != nil {
			http.Error(w, "scan rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(202)
		_ = json.NewEncoder(w).Encode(artifact)
	})

	mux.HandleFunc("GET /api/artifacts", func(w http.ResponseWriter, r *http.Request) {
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
		limit, _ := strconv.Atoi(q.Get("limit"))
		offset, _ := strconv.Atoi(q.Get("offset"))
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		if offset < 0 {
			offset = 0
		}
		items, status, err := core.ListArtifacts(r.Context(), session.Subject, session.WorkspaceID, q.Get("mimeType"), q.Get("workId"), q.Get("status"), limit, offset)
		if err != nil {
			http.Error(w, "artifacts unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "limit": limit, "offset": offset})
	})

	mux.HandleFunc("GET /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		artifact, status, err := core.GetArtifact(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "artifact unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(artifact)
	})

	mux.HandleFunc("GET /api/artifacts/{id}/content", func(w http.ResponseWriter, r *http.Request) {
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
		data, contentType, status, err := core.DownloadArtifactContent(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), q.Get("versionNumber"), q.Get("token"), q.Get("expires"))
		if err != nil {
			http.Error(w, "artifact unavailable", status)
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(200)
		_, _ = w.Write(data)
	})

	mux.HandleFunc("POST /api/artifacts/{id}/download", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		var payload map[string]any
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&payload)
		res, status, err := core.AuthorizeArtifactDownload(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), payload)
		if err != nil {
			http.Error(w, "download forbidden", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(res)
	})

	mux.HandleFunc("PATCH /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload map[string]any
		if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&payload) != nil {
			http.Error(w, "invalid metadata", 400)
			return
		}
		artifact, status, err := core.UpdateArtifactMetadata(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), payload)
		if err != nil {
			http.Error(w, "artifact rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(artifact)
	})

	mux.HandleFunc("POST /api/artifacts/{id}/versions", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		var payload map[string]any
		if session.WorkspaceID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload) != nil {
			http.Error(w, "invalid version request", 400)
			return
		}
		res, status, err := core.CreateArtifactVersion(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), payload)
		if err != nil {
			http.Error(w, "version rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(res)
	})

	mux.HandleFunc("GET /api/artifacts/{id}/versions", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		raw, status, err := core.ListArtifactVersions(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "versions unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("PUT /api/artifacts/{id}/work", func(w http.ResponseWriter, r *http.Request) {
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
		artifact, status, err := core.LinkArtifactWork(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"), payload)
		if err != nil {
			http.Error(w, "work link rejected", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(artifact)
	})

	mux.HandleFunc("POST /api/artifacts/{id}/trash", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		status, err := core.TrashArtifact(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "trash rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /api/artifacts/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil || r.Header.Get("X-CSRF-Token") != session.CSRF {
			http.Error(w, "forbidden", 403)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		status, err := core.RestoreArtifact(r.Context(), session.Subject, session.WorkspaceID, r.PathValue("id"))
		if err != nil {
			http.Error(w, "restore rejected", status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/usage/storage", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		if session.WorkspaceID == "" {
			http.Error(w, "workspace unavailable", 403)
			return
		}
		usage, status, err := core.GetStorageUsage(r.Context(), session.Subject, session.WorkspaceID)
		if err != nil {
			http.Error(w, "usage unavailable", status)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(usage)
	})
}
