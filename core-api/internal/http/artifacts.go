package http

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/storage"
)

const maxArtifactBytes int64 = 26214400

var allowedArtifactMIMEs = map[string]bool{
	"text/plain":               true,
	"text/markdown":            true,
	"application/pdf":          true,
	"application/octet-stream": true,
	"image/png":                true,
	"image/jpeg":               true,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document": true,
}

var safeFilenamePattern = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

type artifactResponse struct {
	ID                   string   `json:"id"`
	WorkspaceID          string   `json:"workspaceId"`
	WorkID               *string  `json:"workId"`
	Name                 string   `json:"name,omitempty"`
	Filename             string   `json:"filename"`
	Description          string   `json:"description,omitempty"`
	Tags                 []string `json:"tags,omitempty"`
	MimeType             string   `json:"mimeType"`
	SizeBytes            int64    `json:"sizeBytes"`
	Sha256               string   `json:"sha256,omitempty"`
	QuarantineKey        string   `json:"quarantineKey,omitempty"`
	StorageKey           string   `json:"storageKey,omitempty"`
	Status               string   `json:"status"`
	ScanResult           string   `json:"scanResult,omitempty"`
	DownloadUrl          string   `json:"downloadUrl,omitempty"`
	Version              int      `json:"version"`
	CurrentVersionNumber int      `json:"currentVersionNumber,omitempty"`
}

func registerArtifactRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	s3 := storage.NewFromEnv()
	signingSecret := strings.TrimSpace(os.Getenv("CORE_API_S3_SECRET_ACCESS_KEY"))
	if signingSecret == "" {
		signingSecret = "bear-lore-local-artifact-signing"
	}
	aiEngineURL := strings.TrimRight(strings.TrimSpace(os.Getenv("CORE_API_AI_ENGINE_URL")), "/")
	if aiEngineURL == "" {
		aiEngineURL = "http://ai-engine:8000"
	}

	mux.HandleFunc("POST /internal/artifacts/uploads", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Filename      string  `json:"filename"`
			MimeType      string  `json:"mimeType"`
			SizeBytes     int64   `json:"sizeBytes"`
			WorkID        *string `json:"workId"`
			QuarantineKey string  `json:"quarantineKey"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid upload request", Status: 400, Code: "ARTIFACT_UPLOAD_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if strings.TrimSpace(p.QuarantineKey) != "" {
			writeProblem(w, 400, problem{Title: "Client key not allowed", Status: 400, Code: "ARTIFACT_KEY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		p.Filename = sanitizeFilename(p.Filename)
		p.MimeType = strings.ToLower(strings.TrimSpace(p.MimeType))
		if p.Filename == "" || !allowedArtifactMIMEs[p.MimeType] || p.SizeBytes < 1 || p.SizeBytes > maxArtifactBytes {
			writeProblem(w, 400, problem{Title: "Invalid artifact metadata", Status: 400, Code: "ARTIFACT_UPLOAD_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Artifact upload forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var workArg any
		if p.WorkID != nil && strings.TrimSpace(*p.WorkID) != "" {
			wid := strings.TrimSpace(*p.WorkID)
			if !uuidPattern.MatchString(wid) {
				writeProblem(w, 400, problem{Title: "Invalid workId", Status: 400, Code: "ARTIFACT_UPLOAD_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var exists int
			if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.works WHERE id=$1 AND workspace_id=$2", wid, workspaceID).Scan(&exists) != nil {
				writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			workArg = wid
		}
		id := newUUID()
		quarantineKey := fmt.Sprintf("quarantine/%s/%s/%s", workspaceID, id, p.Filename)
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_UPLOAD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer tx.Rollback()
		okQuota, err := reserveWorkspaceQuotaTx(r.Context(), tx, workspaceID, p.SizeBytes)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_UPLOAD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if !okQuota {
			writeProblem(w, 409, problem{Title: "Storage quota exceeded", Status: 409, Code: "STORAGE_QUOTA_EXCEEDED", CorrelationID: correlationID(r)})
			return
		}
		expires := time.Now().UTC().Add(5 * time.Minute)
		_, err = tx.ExecContext(
			r.Context(),
			"INSERT INTO platform.artifacts (id, workspace_id, work_id, name, filename, mime_type, size_bytes, quarantine_key, status, current_version_number, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'UPLOAD_PENDING',1,$9)",
			id, workspaceID, workArg, p.Filename, p.Filename, p.MimeType, p.SizeBytes, quarantineKey, subject,
		)
		if err == nil {
			_, err = tx.ExecContext(
				r.Context(),
				"INSERT INTO platform.artifact_versions (id, artifact_id, workspace_id, version_number, size_bytes, mime_type, quarantine_key, status, is_current, reservation_expires_at, created_by) VALUES ($1,$2,$3,1,$4,$5,$6,'UPLOAD_PENDING',true,$7,$8)",
				newUUID(), id, workspaceID, p.SizeBytes, p.MimeType, quarantineKey, expires, subject,
			)
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_UPLOAD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		token := signArtifactToken(signingSecret, "upload", id, workspaceID, expires.Unix())
		writeJSON(w, 201, map[string]any{
			"id":            id,
			"quarantineKey": quarantineKey,
			"uploadUrl":     fmt.Sprintf("/api/artifacts/uploads/%s/content?token=%s&expires=%d", id, token, expires.Unix()),
			"expiresAt":     expires.Format(time.RFC3339),
			"maxSizeBytes":  p.SizeBytes,
			"status":        "UPLOAD_PENDING",
		})
	})

	mux.HandleFunc("PUT /internal/artifacts/uploads/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		token, expStr := r.URL.Query().Get("token"), r.URL.Query().Get("expires")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || !verifyArtifactToken(signingSecret, "upload", id, workspaceID, token, expStr) {
			writeProblem(w, 403, problem{Title: "Upload token invalid", Status: 403, Code: "ARTIFACT_UPLOAD_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Artifact upload forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		verNum := 0
		if v, err := strconv.Atoi(r.URL.Query().Get("versionNumber")); err == nil && v >= 1 {
			verNum = v
		}
		var mimeType, quarantineKey, status string
		var expectedSize int64
		var err error
		if verNum > 0 {
			err = db.QueryRowContext(r.Context(), "SELECT mime_type, size_bytes, quarantine_key, status FROM platform.artifact_versions WHERE artifact_id=$1 AND workspace_id=$2 AND version_number=$3", id, workspaceID, verNum).Scan(&mimeType, &expectedSize, &quarantineKey, &status)
		} else {
			err = db.QueryRowContext(r.Context(), "SELECT mime_type, size_bytes, quarantine_key, status FROM platform.artifacts WHERE id=$1 AND workspace_id=$2 AND trashed_at IS NULL", id, workspaceID).Scan(&mimeType, &expectedSize, &quarantineKey, &status)
		}
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Artifact not found", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_UPLOAD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if status != "UPLOAD_PENDING" {
			writeProblem(w, 409, problem{Title: "Upload already completed", Status: 409, Code: "ARTIFACT_UPLOAD_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, expectedSize+1))
		if err != nil || int64(len(data)) != expectedSize {
			writeProblem(w, 400, problem{Title: "Size mismatch", Status: 400, Code: "ARTIFACT_SIZE_MISMATCH", CorrelationID: correlationID(r)})
			return
		}
		sum := sha256.Sum256(data)
		actualSHA := hex.EncodeToString(sum[:])
		if err := s3.PutObject(r.Context(), "quarantine", strings.TrimPrefix(quarantineKey, "quarantine/"), mimeType, data); err != nil {
			writeProblem(w, 503, problem{Title: "Storage unavailable", Status: 503, Code: "ARTIFACT_STORAGE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if verNum > 0 {
			_, err = db.ExecContext(r.Context(), "UPDATE platform.artifact_versions SET uploaded_size_bytes=$1, uploaded_sha256=$2 WHERE artifact_id=$3 AND workspace_id=$4 AND version_number=$5", int64(len(data)), actualSHA, id, workspaceID, verNum)
		} else {
			_, err = db.ExecContext(r.Context(), "UPDATE platform.artifacts SET uploaded_size_bytes=$1, uploaded_sha256=$2, updated_at=now() WHERE id=$3 AND workspace_id=$4", int64(len(data)), actualSHA, id, workspaceID)
			if err == nil {
				_, _ = db.ExecContext(r.Context(), "UPDATE platform.artifact_versions SET uploaded_size_bytes=$1, uploaded_sha256=$2 WHERE artifact_id=$3 AND workspace_id=$4 AND version_number=1", int64(len(data)), actualSHA, id, workspaceID)
			}
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_UPLOAD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		w.WriteHeader(204)
	})

	mux.HandleFunc("POST /internal/artifacts/uploads/{id}/complete", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Sha256        string `json:"sha256"`
			VersionNumber int    `json:"versionNumber"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid complete payload", Status: 400, Code: "ARTIFACT_COMPLETE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Sha256 = strings.ToLower(strings.TrimSpace(p.Sha256))
		if len(p.Sha256) != 64 {
			writeProblem(w, 400, problem{Title: "Invalid sha256", Status: 400, Code: "ARTIFACT_COMPLETE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		verNum := p.VersionNumber
		if verNum <= 0 {
			verNum = 1
		}
		var out artifactResponse
		var workID sql.NullString
		var uploadedSize sql.NullInt64
		var uploadedSHA sql.NullString
		err := db.QueryRowContext(
			r.Context(),
			"SELECT a.id::text,a.workspace_id::text,a.work_id::text,a.filename,v.mime_type,v.size_bytes,v.quarantine_key,v.status,a.version,v.uploaded_size_bytes,v.uploaded_sha256 FROM platform.artifact_versions v JOIN platform.artifacts a ON a.id=v.artifact_id WHERE v.artifact_id=$1 AND v.workspace_id=$2 AND v.version_number=$3 AND a.trashed_at IS NULL",
			id, workspaceID, verNum,
		).Scan(&out.ID, &out.WorkspaceID, &workID, &out.Filename, &out.MimeType, &out.SizeBytes, &out.QuarantineKey, &out.Status, &out.Version, &uploadedSize, &uploadedSHA)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Artifact not found", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_COMPLETE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if out.Status != "UPLOAD_PENDING" {
			writeProblem(w, 409, problem{Title: "Invalid artifact state", Status: 409, Code: "ARTIFACT_STATE_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if !uploadedSize.Valid || uploadedSize.Int64 != out.SizeBytes || !uploadedSHA.Valid || uploadedSHA.String != p.Sha256 {
			writeProblem(w, 400, problem{Title: "Checksum or object mismatch", Status: 400, Code: "ARTIFACT_CHECKSUM_MISMATCH", CorrelationID: correlationID(r)})
			return
		}
		_, err = db.ExecContext(r.Context(), "UPDATE platform.artifact_versions SET sha256=$1,status='QUARANTINED' WHERE artifact_id=$2 AND workspace_id=$3 AND version_number=$4 AND status='UPLOAD_PENDING'", p.Sha256, id, workspaceID, verNum)
		if err == nil && verNum == 1 {
			err = db.QueryRowContext(
				r.Context(),
				"UPDATE platform.artifacts SET sha256=$1,status='QUARANTINED',version=version+1,updated_at=now() WHERE id=$2 AND workspace_id=$3 AND status='UPLOAD_PENDING' RETURNING status,version",
				p.Sha256, id, workspaceID,
			).Scan(&out.Status, &out.Version)
		} else if err == nil {
			out.Status = "QUARANTINED"
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_COMPLETE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		out.Sha256 = p.Sha256
		if workID.Valid {
			out.WorkID = &workID.String
		}
		writeJSON(w, 200, out)
	})

	mux.HandleFunc("POST /internal/artifacts/{id}/scan", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid artifact", Status: 400, Code: "ARTIFACT_SCAN_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		verNum := 1
		if v, err := strconv.Atoi(r.URL.Query().Get("versionNumber")); err == nil && v >= 1 {
			verNum = v
		}
		var out artifactResponse
		var workID sql.NullString
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.artifact_versions v SET status='SCANNING' FROM platform.artifacts a WHERE v.artifact_id=a.id AND v.artifact_id=$1 AND v.workspace_id=$2 AND v.version_number=$3 AND v.status='QUARANTINED' AND a.trashed_at IS NULL RETURNING a.id::text,a.workspace_id::text,a.work_id::text,a.filename,v.mime_type,v.size_bytes,COALESCE(v.sha256,''),v.quarantine_key,v.status,a.version",
			id, workspaceID, verNum,
		).Scan(&out.ID, &out.WorkspaceID, &workID, &out.Filename, &out.MimeType, &out.SizeBytes, &out.Sha256, &out.QuarantineKey, &out.Status, &out.Version)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Artifact unavailable for scan", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_SCAN_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if verNum == 1 {
			_, _ = db.ExecContext(r.Context(), "UPDATE platform.artifacts SET status='SCANNING',version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2", id, workspaceID)
			out.Version++
		}
		if workID.Valid {
			out.WorkID = &workID.String
		}
		expires := time.Now().UTC().Add(5 * time.Minute)
		qToken := signArtifactToken(signingSecret, "quarantine-read", id, workspaceID, expires.Unix())
		jobPayload, _ := json.Marshal(map[string]any{
			"artifactId":     id,
			"tenantId":       workspaceID,
			"version":        verNum,
			"idempotencyKey": fmt.Sprintf("artifact-scan-%s-v%d", id, verNum),
			"downloadPath":   fmt.Sprintf("/internal/artifacts/%s/quarantine-content?versionNumber=%d&token=%s&expires=%d", id, verNum, qToken, expires.Unix()),
		})
		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, aiEngineURL+"/internal/jobs/artifact-scan", bytes.NewReader(jobPayload))
		if err != nil {
			_, _ = db.ExecContext(r.Context(), "UPDATE platform.artifact_versions SET status='QUARANTINED' WHERE artifact_id=$1 AND workspace_id=$2 AND version_number=$3", id, workspaceID, verNum)
			writeProblem(w, 503, problem{Title: "Scanner dispatch failed", Status: 503, Code: "ARTIFACT_SCAN_DISPATCH_FAILED", CorrelationID: correlationID(r)})
			return
		}
		req.Header.Set("Content-Type", "application/json")
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err != nil || resp.StatusCode != http.StatusAccepted {
			if resp != nil {
				resp.Body.Close()
			}
			_, _ = db.ExecContext(r.Context(), "UPDATE platform.artifact_versions SET status='QUARANTINED' WHERE artifact_id=$1 AND workspace_id=$2 AND version_number=$3", id, workspaceID, verNum)
			writeProblem(w, 503, problem{Title: "Scanner dispatch failed", Status: 503, Code: "ARTIFACT_SCAN_DISPATCH_FAILED", CorrelationID: correlationID(r)})
			return
		}
		resp.Body.Close()
		writeJSON(w, 202, out)
	})

	mux.HandleFunc("GET /internal/artifacts/{id}/quarantine-content", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		id := r.PathValue("id")
		token, expStr := r.URL.Query().Get("token"), r.URL.Query().Get("expires")
		verNum := 1
		if v, err := strconv.Atoi(r.URL.Query().Get("versionNumber")); err == nil && v >= 1 {
			verNum = v
		}
		var workspaceID, quarantineKey string
		err := db.QueryRowContext(r.Context(), "SELECT workspace_id::text, quarantine_key FROM platform.artifact_versions WHERE artifact_id=$1 AND version_number=$2", id, verNum).Scan(&workspaceID, &quarantineKey)
		if err != nil || !verifyArtifactToken(signingSecret, "quarantine-read", id, workspaceID, token, expStr) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		data, contentType, err := s3.GetObject(r.Context(), "quarantine", strings.TrimPrefix(quarantineKey, "quarantine/"))
		if err != nil {
			writeProblem(w, 404, problem{Title: "Object not found", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(200)
		_, _ = w.Write(data)
	})

	mux.HandleFunc("POST /internal/artifacts/{id}/scan-result", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		id := r.PathValue("id")
		var p struct {
			TenantID       string `json:"tenantId"`
			Version        int    `json:"version"`
			IdempotencyKey string `json:"idempotencyKey"`
			Result         string `json:"result"`
		}
		if !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil || !uuidPattern.MatchString(p.TenantID) || p.Version < 1 {
			writeProblem(w, 400, problem{Title: "Invalid scan result", Status: 400, Code: "SCAN_RESULT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var filename, mimeType, quarantineKey, status, sha string
		var sizeBytes int64
		err := db.QueryRowContext(r.Context(), "SELECT a.filename, v.mime_type, v.quarantine_key, v.status, COALESCE(v.sha256,''), v.size_bytes FROM platform.artifact_versions v JOIN platform.artifacts a ON a.id=v.artifact_id WHERE v.artifact_id=$1 AND v.workspace_id=$2 AND v.version_number=$3", id, p.TenantID, p.Version).Scan(&filename, &mimeType, &quarantineKey, &status, &sha, &sizeBytes)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Artifact not found", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SCAN_RESULT_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if status != "SCANNING" {
			writeProblem(w, 409, problem{Title: "Artifact state mismatch", Status: 409, Code: "ARTIFACT_STATE_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if p.Result == "CLEAN" {
			storageKey := fmt.Sprintf("artifacts/%s/%s/v%d/%s", p.TenantID, id, p.Version, filename)
			if err := s3.CopyObject(r.Context(), "quarantine", strings.TrimPrefix(quarantineKey, "quarantine/"), "artifacts", strings.TrimPrefix(storageKey, "artifacts/"), mimeType); err != nil {
				writeProblem(w, 503, problem{Title: "Promotion failed", Status: 503, Code: "ARTIFACT_PROMOTE_FAILED", CorrelationID: correlationID(r)})
				return
			}
			_, _ = db.ExecContext(r.Context(), "UPDATE platform.artifact_versions SET is_current=false WHERE artifact_id=$1 AND workspace_id=$2", id, p.TenantID)
			_, err = db.ExecContext(r.Context(), "UPDATE platform.artifact_versions SET status='AVAILABLE',storage_key=$1,scan_result='CLEAN',is_current=true WHERE artifact_id=$2 AND workspace_id=$3 AND version_number=$4", storageKey, id, p.TenantID, p.Version)
			if err == nil {
				_, err = db.ExecContext(r.Context(), "UPDATE platform.artifacts SET status='AVAILABLE',storage_key=$1,scan_result='CLEAN',sha256=$2,size_bytes=$3,mime_type=$4,current_version_number=$5,version=version+1,updated_at=now() WHERE id=$6 AND workspace_id=$7", storageKey, sha, sizeBytes, mimeType, p.Version, id, p.TenantID)
			}
		} else if strings.HasPrefix(p.Result, "INFECTED") {
			_, err = db.ExecContext(r.Context(), "UPDATE platform.artifact_versions SET status='REJECTED',scan_result=$1 WHERE artifact_id=$2 AND workspace_id=$3 AND version_number=$4", p.Result, id, p.TenantID, p.Version)
			if err == nil && p.Version == 1 {
				_, err = db.ExecContext(r.Context(), "UPDATE platform.artifacts SET status='REJECTED',scan_result=$1,version=version+1,updated_at=now() WHERE id=$2 AND workspace_id=$3", p.Result, id, p.TenantID)
			}
		} else {
			_, err = db.ExecContext(r.Context(), "UPDATE platform.artifact_versions SET status='QUARANTINED',scan_result='SCANNER_UNAVAILABLE' WHERE artifact_id=$1 AND workspace_id=$2 AND version_number=$3", id, p.TenantID, p.Version)
			if err == nil && p.Version == 1 {
				_, err = db.ExecContext(r.Context(), "UPDATE platform.artifacts SET status='QUARANTINED',scan_result='SCANNER_UNAVAILABLE',version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2", id, p.TenantID)
			}
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SCAN_RESULT_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": id, "result": p.Result})
	})

	mux.HandleFunc("GET /internal/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid artifact", Status: 400, Code: "ARTIFACT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var out artifactResponse
		var workID sql.NullString
		var sha, storageKey, scanResult sql.NullString
		err := db.QueryRowContext(
			r.Context(),
			"SELECT id::text,workspace_id::text,work_id::text,filename,mime_type,size_bytes,sha256,quarantine_key,storage_key,status,scan_result,version FROM platform.artifacts WHERE id=$1 AND workspace_id=$2",
			id, workspaceID,
		).Scan(&out.ID, &out.WorkspaceID, &workID, &out.Filename, &out.MimeType, &out.SizeBytes, &sha, &out.QuarantineKey, &storageKey, &out.Status, &scanResult, &out.Version)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Artifact not found", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_READ_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if workID.Valid {
			out.WorkID = &workID.String
		}
		if sha.Valid {
			out.Sha256 = sha.String
		}
		if storageKey.Valid {
			out.StorageKey = storageKey.String
		}
		if scanResult.Valid {
			out.ScanResult = scanResult.String
		}
		if out.Status == "AVAILABLE" {
			expires := time.Now().UTC().Add(5 * time.Minute)
			token := signArtifactToken(signingSecret, "download", id, workspaceID, expires.Unix())
			out.DownloadUrl = fmt.Sprintf("/api/artifacts/%s/content?token=%s&expires=%d", id, token, expires.Unix())
		}
		writeJSON(w, 200, out)
	})

	mux.HandleFunc("GET /internal/artifacts/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		token, expStr := r.URL.Query().Get("token"), r.URL.Query().Get("expires")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || !verifyArtifactToken(signingSecret, "download", id, workspaceID, token, expStr) {
			writeProblem(w, 403, problem{Title: "Download token invalid", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var mimeType, status string
		var storageKey sql.NullString
		var trashedAt sql.NullTime
		verParam := r.URL.Query().Get("versionNumber")
		var err error
		if verNum, convErr := strconv.Atoi(verParam); convErr == nil && verNum >= 1 {
			err = db.QueryRowContext(r.Context(), "SELECT v.mime_type, v.storage_key, v.status, a.trashed_at FROM platform.artifact_versions v JOIN platform.artifacts a ON a.id=v.artifact_id WHERE v.artifact_id=$1 AND v.workspace_id=$2 AND v.version_number=$3", id, workspaceID, verNum).Scan(&mimeType, &storageKey, &status, &trashedAt)
		} else {
			err = db.QueryRowContext(r.Context(), "SELECT mime_type, storage_key, status, trashed_at FROM platform.artifacts WHERE id=$1 AND workspace_id=$2", id, workspaceID).Scan(&mimeType, &storageKey, &status, &trashedAt)
		}
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Artifact not found", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_DOWNLOAD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if trashedAt.Valid || status != "AVAILABLE" || !storageKey.Valid {
			writeProblem(w, 409, problem{Title: "Artifact not available", Status: 409, Code: "ARTIFACT_NOT_AVAILABLE", CorrelationID: correlationID(r)})
			return
		}
		data, _, err := s3.GetObject(r.Context(), "artifacts", strings.TrimPrefix(storageKey.String, "artifacts/"))
		if err != nil {
			writeProblem(w, 503, problem{Title: "Storage unavailable", Status: 503, Code: "ARTIFACT_STORAGE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		w.Header().Set("Content-Type", mimeType)
		w.WriteHeader(200)
		_, _ = w.Write(data)
	})
}

func sanitizeFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "." || base == "/" || base == "\\" {
		return ""
	}
	return safeFilenamePattern.ReplaceAllString(base, "_")
}

func signArtifactToken(secret, purpose, artifactID, workspaceID string, expires int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%s|%s|%s|%d", purpose, artifactID, workspaceID, expires)
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyArtifactToken(secret, purpose, artifactID, workspaceID, token, expStr string) bool {
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || time.Now().UTC().Unix() > exp {
		return false
	}
	expected := signArtifactToken(secret, purpose, artifactID, workspaceID, exp)
	return hmac.Equal([]byte(expected), []byte(token))
}
