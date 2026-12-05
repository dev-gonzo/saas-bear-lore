package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/storage"
)

func registerArtifactLifecycleRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	s3 := storage.NewFromEnv()
	signingSecret := strings.TrimSpace(os.Getenv("CORE_API_S3_SECRET_ACCESS_KEY"))
	if signingSecret == "" {
		signingSecret = "bear-lore-local-artifact-signing"
	}

	mux.HandleFunc("GET /internal/artifacts", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid artifact list", Status: 400, Code: "ARTIFACT_LIST_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Artifact list forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		limit, offset := 20, 0
		if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 100 {
			limit = v
		}
		if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v >= 0 {
			offset = v
		}
		mimeType := strings.TrimSpace(r.URL.Query().Get("mimeType"))
		workID := strings.TrimSpace(r.URL.Query().Get("workId"))
		statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
		if workID != "" && !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid workId", Status: 400, Code: "ARTIFACT_LIST_REJECTED", CorrelationID: correlationID(r)})
			return
		}

		args := []any{workspaceID, role == rbac.RoleOwner, subject}
		query := `SELECT a.id::text,a.workspace_id::text,a.work_id::text,a.name,a.filename,a.description,a.tags,a.mime_type,a.size_bytes,COALESCE(a.sha256,''),a.status,a.version,a.current_version_number
			FROM platform.artifacts a
			LEFT JOIN platform.works w ON w.id=a.work_id
			WHERE a.workspace_id=$1 AND a.trashed_at IS NULL
			AND (a.work_id IS NULL OR w.restricted=false OR $2=true OR EXISTS (SELECT 1 FROM platform.work_permissions p WHERE p.work_id=w.id AND p.subject=$3))`
		if mimeType != "" {
			args = append(args, mimeType)
			query += " AND a.mime_type=$" + strconv.Itoa(len(args))
		}
		if workID != "" {
			args = append(args, workID)
			query += " AND a.work_id=$" + strconv.Itoa(len(args))
		}
		if statusFilter != "" {
			args = append(args, statusFilter)
			query += " AND a.status=$" + strconv.Itoa(len(args))
		}
		args = append(args, limit, offset)
		query += " ORDER BY a.created_at DESC LIMIT $" + strconv.Itoa(len(args)-1) + " OFFSET $" + strconv.Itoa(len(args))

		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_LIST_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]artifactResponse, 0)
		for rows.Next() {
			var item artifactResponse
			var wID sql.NullString
			var tagsRaw []byte
			if rows.Scan(&item.ID, &item.WorkspaceID, &wID, &item.Name, &item.Filename, &item.Description, &tagsRaw, &item.MimeType, &item.SizeBytes, &item.Sha256, &item.Status, &item.Version, &item.CurrentVersionNumber) != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_LIST_FAILED", CorrelationID: correlationID(r)})
				return
			}
			if wID.Valid {
				item.WorkID = &wID.String
			}
			item.Tags = parsePgTextArray(string(tagsRaw))
			// UC-063: never expose physical keys in list response
			item.QuarantineKey = ""
			item.StorageKey = ""
			items = append(items, item)
		}
		writeJSON(w, 200, map[string]any{"items": items, "limit": limit, "offset": offset})
	})

	mux.HandleFunc("POST /internal/artifacts/{id}/download", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid artifact", Status: 400, Code: "ARTIFACT_DOWNLOAD_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var p struct {
			VersionNumber int `json:"versionNumber"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&p)

		var workID sql.NullString
		var trashedAt sql.NullTime
		var currentVer int
		err := db.QueryRowContext(r.Context(), "SELECT work_id::text, trashed_at, current_version_number FROM platform.artifacts WHERE id=$1 AND workspace_id=$2", id, workspaceID).Scan(&workID, &trashedAt, &currentVer)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Artifact not found", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_DOWNLOAD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if trashedAt.Valid {
			writeProblem(w, 409, problem{Title: "Artifact is in trash", Status: 409, Code: "ARTIFACT_TRASHED", CorrelationID: correlationID(r)})
			return
		}
		if workID.Valid {
			if _, allowed, err := loadAuthorizedWork(r.Context(), db, workID.String, workspaceID, subject, role, false); err != nil || !allowed {
				writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
		}
		verNum := p.VersionNumber
		if verNum <= 0 {
			verNum = currentVer
		}
		var verStatus string
		err = db.QueryRowContext(r.Context(), "SELECT status FROM platform.artifact_versions WHERE artifact_id=$1 AND workspace_id=$2 AND version_number=$3", id, workspaceID, verNum).Scan(&verStatus)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Version not found", Status: 404, Code: "ARTIFACT_VERSION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_DOWNLOAD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if verStatus != "AVAILABLE" {
			writeProblem(w, 409, problem{Title: "Artifact version not available", Status: 409, Code: "ARTIFACT_NOT_AVAILABLE", CorrelationID: correlationID(r)})
			return
		}
		expires := time.Now().UTC().Add(5 * time.Minute)
		token := signArtifactToken(signingSecret, "download", id, workspaceID, expires.Unix())
		writeJSON(w, 200, map[string]any{
			"id":            id,
			"versionNumber": verNum,
			"downloadUrl":   fmt.Sprintf("/api/artifacts/%s/content?versionNumber=%d&token=%s&expires=%d", id, verNum, token, expires.Unix()),
			"expiresAt":     expires.Format(time.RFC3339),
		})
	})

	mux.HandleFunc("PATCH /internal/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Name            string   `json:"name"`
			Description     string   `json:"description"`
			Tags            []string `json:"tags"`
			ExpectedVersion int      `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid metadata", Status: 400, Code: "ARTIFACT_UPDATE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Name, p.Description = strings.TrimSpace(p.Name), strings.TrimSpace(p.Description)
		if p.Name == "" || len([]rune(p.Name)) > 255 || len([]rune(p.Description)) > 2000 || p.ExpectedVersion < 1 || len(p.Tags) > 20 {
			writeProblem(w, 400, problem{Title: "Invalid metadata", Status: 400, Code: "ARTIFACT_UPDATE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		cleanTags := make([]string, 0, len(p.Tags))
		for _, t := range p.Tags {
			trimmed := strings.TrimSpace(t)
			if trimmed != "" && len([]rune(trimmed)) <= 40 {
				cleanTags = append(cleanTags, trimmed)
			}
		}
		var out artifactResponse
		var workID sql.NullString
		var sha sql.NullString
		var tagsRaw []byte
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.artifacts SET name=$1,description=$2,tags=$3,version=version+1,updated_at=now() WHERE id=$4 AND workspace_id=$5 AND trashed_at IS NULL AND version=$6 RETURNING id::text,workspace_id::text,work_id::text,name,filename,description,tags,mime_type,size_bytes,sha256,status,version,current_version_number",
			p.Name, p.Description, toPgTextArray(cleanTags), id, workspaceID, p.ExpectedVersion,
		).Scan(&out.ID, &out.WorkspaceID, &workID, &out.Name, &out.Filename, &out.Description, &tagsRaw, &out.MimeType, &out.SizeBytes, &sha, &out.Status, &out.Version, &out.CurrentVersionNumber)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Artifact changed", Status: 409, Code: "ARTIFACT_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if workID.Valid {
			out.WorkID = &workID.String
		}
		if sha.Valid {
			out.Sha256 = sha.String
		}
		out.Tags = parsePgTextArray(string(tagsRaw))
		writeJSON(w, 200, out)
	})

	mux.HandleFunc("POST /internal/artifacts/{id}/versions", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			MimeType  string `json:"mimeType"`
			SizeBytes int64  `json:"sizeBytes"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid version request", Status: 400, Code: "ARTIFACT_VERSION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.MimeType = strings.ToLower(strings.TrimSpace(p.MimeType))
		if !allowedArtifactMIMEs[p.MimeType] || p.SizeBytes < 1 || p.SizeBytes > maxArtifactBytes {
			writeProblem(w, 400, problem{Title: "Invalid version metadata", Status: 400, Code: "ARTIFACT_VERSION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var filename string
		err := db.QueryRowContext(r.Context(), "SELECT filename FROM platform.artifacts WHERE id=$1 AND workspace_id=$2 AND trashed_at IS NULL", id, workspaceID).Scan(&filename)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Artifact not found", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_VERSION_FAILED", CorrelationID: correlationID(r)})
			return
		}
		var nextVer int
		if err := db.QueryRowContext(r.Context(), "SELECT COALESCE(MAX(version_number), 0) + 1 FROM platform.artifact_versions WHERE artifact_id=$1", id).Scan(&nextVer); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_VERSION_FAILED", CorrelationID: correlationID(r)})
			return
		}
		quarantineKey := fmt.Sprintf("quarantine/%s/%s/v%d/%s", workspaceID, id, nextVer, filename)
		_, err = db.ExecContext(
			r.Context(),
			"INSERT INTO platform.artifact_versions (id, artifact_id, workspace_id, version_number, size_bytes, mime_type, quarantine_key, status, is_current, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,'UPLOAD_PENDING',false,$8)",
			newUUID(), id, workspaceID, nextVer, p.SizeBytes, p.MimeType, quarantineKey, subject,
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_VERSION_FAILED", CorrelationID: correlationID(r)})
			return
		}
		expires := time.Now().UTC().Add(5 * time.Minute)
		token := signArtifactToken(signingSecret, "upload", id, workspaceID, expires.Unix())
		writeJSON(w, 201, map[string]any{
			"id":            id,
			"versionNumber": nextVer,
			"quarantineKey": quarantineKey,
			"uploadUrl":     fmt.Sprintf("/api/artifacts/uploads/%s/content?versionNumber=%d&token=%s&expires=%d", id, nextVer, token, expires.Unix()),
			"expiresAt":     expires.Format(time.RFC3339),
			"maxSizeBytes":  p.SizeBytes,
			"status":        "UPLOAD_PENDING",
		})
	})

	mux.HandleFunc("GET /internal/artifacts/{id}/versions", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid artifact", Status: 400, Code: "ARTIFACT_VERSIONS_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists int
		if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.artifacts WHERE id=$1 AND workspace_id=$2", id, workspaceID).Scan(&exists) != nil {
			writeProblem(w, 404, problem{Title: "Artifact not found", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT version_number,size_bytes,mime_type,COALESCE(sha256,''),status,COALESCE(scan_result,''),is_current,created_at FROM platform.artifact_versions WHERE artifact_id=$1 AND workspace_id=$2 ORDER BY version_number DESC", id, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_VERSIONS_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var verNum int
			var sizeBytes int64
			var mimeType, sha, status, scanResult string
			var isCurrent bool
			var createdAt time.Time
			if rows.Scan(&verNum, &sizeBytes, &mimeType, &sha, &status, &scanResult, &isCurrent, &createdAt) != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_VERSIONS_FAILED", CorrelationID: correlationID(r)})
				return
			}
			items = append(items, map[string]any{
				"versionNumber": verNum,
				"sizeBytes":     sizeBytes,
				"mimeType":      mimeType,
				"sha256":        sha,
				"status":        status,
				"scanResult":    scanResult,
				"isCurrent":     isCurrent,
				"createdAt":     createdAt.UTC().Format(time.RFC3339),
			})
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	mux.HandleFunc("PUT /internal/artifacts/{id}/work", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			WorkID          *string `json:"workId"`
			ExpectedVersion int     `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid work link", Status: 400, Code: "ARTIFACT_LINK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var workArg any
		if p.WorkID != nil && strings.TrimSpace(*p.WorkID) != "" {
			wid := strings.TrimSpace(*p.WorkID)
			if !uuidPattern.MatchString(wid) {
				writeProblem(w, 400, problem{Title: "Invalid workId", Status: 400, Code: "ARTIFACT_LINK_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var exists int
			if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.works WHERE id=$1 AND workspace_id=$2", wid, workspaceID).Scan(&exists) != nil {
				writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			workArg = wid
		}
		var out artifactResponse
		var wID sql.NullString
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.artifacts SET work_id=$1,version=version+1,updated_at=now() WHERE id=$2 AND workspace_id=$3 AND trashed_at IS NULL AND version=$4 RETURNING id::text,workspace_id::text,work_id::text,name,filename,mime_type,size_bytes,status,version",
			workArg, id, workspaceID, p.ExpectedVersion,
		).Scan(&out.ID, &out.WorkspaceID, &wID, &out.Name, &out.Filename, &out.MimeType, &out.SizeBytes, &out.Status, &out.Version)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Artifact changed", Status: 409, Code: "ARTIFACT_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_LINK_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if wID.Valid {
			out.WorkID = &wID.String
		}
		writeJSON(w, 200, out)
	})

	mux.HandleFunc("POST /internal/artifacts/derivations", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		var p struct {
			WorkspaceID         string `json:"workspaceId"`
			SourceArtifactID    string `json:"sourceArtifactId"`
			SourceVersionNumber int    `json:"sourceVersionNumber"`
			DerivedArtifactID   string `json:"derivedArtifactId"`
			TransformationType  string `json:"transformationType"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.WorkspaceID) || !uuidPattern.MatchString(p.SourceArtifactID) || !uuidPattern.MatchString(p.DerivedArtifactID) || p.SourceVersionNumber < 1 || strings.TrimSpace(p.TransformationType) == "" {
			writeProblem(w, 400, problem{Title: "Invalid derivation", Status: 400, Code: "DERIVATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if p.SourceArtifactID == p.DerivedArtifactID {
			writeProblem(w, 409, problem{Title: "Cycle rejected", Status: 409, Code: "DERIVATION_CYCLE", CorrelationID: correlationID(r)})
			return
		}
		var verExists, dstExists int
		if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.artifact_versions WHERE artifact_id=$1 AND workspace_id=$2 AND version_number=$3", p.SourceArtifactID, p.WorkspaceID, p.SourceVersionNumber).Scan(&verExists) != nil ||
			db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.artifacts WHERE id=$1 AND workspace_id=$2", p.DerivedArtifactID, p.WorkspaceID).Scan(&dstExists) != nil {
			writeProblem(w, 404, problem{Title: "Artifact or version not found", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		// Cycle check: ensure derivedArtifactID does not already reach sourceArtifactID
		visited := map[string]bool{p.DerivedArtifactID: true}
		queue := []string{p.DerivedArtifactID}
		for len(queue) > 0 {
			curr := queue[0]
			queue = queue[1:]
			rows, err := db.QueryContext(r.Context(), "SELECT derived_artifact_id::text FROM platform.artifact_derivations WHERE workspace_id=$1 AND source_artifact_id=$2", p.WorkspaceID, curr)
			if err != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "DERIVATION_FAILED", CorrelationID: correlationID(r)})
				return
			}
			for rows.Next() {
				var nextID string
				if rows.Scan(&nextID) == nil {
					if nextID == p.SourceArtifactID {
						rows.Close()
						writeProblem(w, 409, problem{Title: "Cycle rejected", Status: 409, Code: "DERIVATION_CYCLE", CorrelationID: correlationID(r)})
						return
					}
					if !visited[nextID] {
						visited[nextID] = true
						queue = append(queue, nextID)
					}
				}
			}
			rows.Close()
		}
		derID := newUUID()
		_, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.artifact_derivations (id, workspace_id, source_artifact_id, source_version_number, derived_artifact_id, transformation_type) VALUES ($1,$2,$3,$4,$5,$6)",
			derID, p.WorkspaceID, p.SourceArtifactID, p.SourceVersionNumber, p.DerivedArtifactID, strings.TrimSpace(p.TransformationType),
		)
		if err != nil {
			writeProblem(w, 409, problem{Title: "Derivation conflict", Status: 409, Code: "DERIVATION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": derID, "sourceArtifactId": p.SourceArtifactID, "sourceVersionNumber": p.SourceVersionNumber, "derivedArtifactId": p.DerivedArtifactID, "transformationType": strings.TrimSpace(p.TransformationType)})
	})

	mux.HandleFunc("POST /internal/artifacts/{id}/trash", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid artifact", Status: 400, Code: "ARTIFACT_TRASH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		res, err := db.ExecContext(r.Context(), "UPDATE platform.artifacts SET trashed_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND trashed_at IS NULL", id, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_TRASH_FAILED", CorrelationID: correlationID(r)})
			return
		}
		n, _ := res.RowsAffected()
		if n != 1 {
			writeProblem(w, 404, problem{Title: "Artifact unavailable", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(r.Context(), "UPDATE platform.artifact_derivations SET invalidated_at=now() WHERE workspace_id=$1 AND source_artifact_id=$2 AND invalidated_at IS NULL", workspaceID, id)
		w.WriteHeader(204)
	})

	mux.HandleFunc("POST /internal/artifacts/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid artifact", Status: 400, Code: "ARTIFACT_RESTORE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Artifact forbidden", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var status string
		var storageKey sql.NullString
		err := db.QueryRowContext(r.Context(), "SELECT status, storage_key FROM platform.artifacts WHERE id=$1 AND workspace_id=$2 AND trashed_at IS NOT NULL", id, workspaceID).Scan(&status, &storageKey)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Artifact unavailable", Status: 404, Code: "ARTIFACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_RESTORE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if status == "AVAILABLE" {
			if !storageKey.Valid || !s3.ObjectExists(r.Context(), "artifacts", strings.TrimPrefix(storageKey.String, "artifacts/")) {
				writeProblem(w, 409, problem{Title: "Object missing from storage", Status: 409, Code: "ARTIFACT_OBJECT_MISSING", CorrelationID: correlationID(r)})
				return
			}
		}
		if _, err := db.ExecContext(r.Context(), "UPDATE platform.artifacts SET trashed_at=NULL,version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND trashed_at IS NOT NULL", id, workspaceID); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ARTIFACT_RESTORE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		w.WriteHeader(204)
	})

	mux.HandleFunc("GET /internal/usage/storage", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid usage request", Status: 400, Code: "USAGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Usage forbidden", Status: 403, Code: "USAGE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var totalBytes, quotaBytes int64
		var versionCount, artifactCount int
		err := db.QueryRowContext(
			r.Context(),
			"SELECT storage_quota_bytes FROM platform.workspaces WHERE id=$1",
			workspaceID,
		).Scan(&quotaBytes)
		if err == nil {
			err = db.QueryRowContext(
				r.Context(),
				"SELECT COALESCE(SUM(size_bytes),0), COUNT(*), COUNT(DISTINCT artifact_id) FROM platform.artifact_versions WHERE workspace_id=$1 AND status <> 'REJECTED' AND purged_at IS NULL",
				workspaceID,
			).Scan(&totalBytes, &versionCount, &artifactCount)
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "USAGE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"workspaceId":   workspaceID,
			"totalBytes":    totalBytes,
			"quotaBytes":    quotaBytes,
			"versionCount":  versionCount,
			"artifactCount": artifactCount,
		})
	})

	mux.HandleFunc("POST /internal/artifacts/purge", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		var p struct {
			TenantID       string `json:"tenantId"`
			RetentionHours int    `json:"retentionHours"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil || !uuidPattern.MatchString(p.TenantID) || p.RetentionHours < 0 {
			writeProblem(w, 400, problem{Title: "Invalid purge request", Status: 400, Code: "PURGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		cutoff := time.Now().UTC().Add(-time.Duration(p.RetentionHours) * time.Hour)
		rows, err := db.QueryContext(
			r.Context(),
			"SELECT id::text, quarantine_key, storage_key FROM platform.artifacts WHERE workspace_id=$1 AND trashed_at IS NOT NULL AND trashed_at <= $2 AND purged_at IS NULL",
			p.TenantID, cutoff,
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "PURGE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		type purgeTarget struct {
			id, qKey string
			sKey     sql.NullString
		}
		var targets []purgeTarget
		for rows.Next() {
			var t purgeTarget
			if rows.Scan(&t.id, &t.qKey, &t.sKey) == nil {
				targets = append(targets, t)
			}
		}
		rows.Close()
		purged := 0
		for _, t := range targets {
			if err := s3.DeleteObject(r.Context(), "quarantine", strings.TrimPrefix(t.qKey, "quarantine/")); err != nil {
				continue
			}
			if t.sKey.Valid {
				if err := s3.DeleteObject(r.Context(), "artifacts", strings.TrimPrefix(t.sKey.String, "artifacts/")); err != nil {
					continue
				}
			}
			_, _ = db.ExecContext(r.Context(), "UPDATE platform.artifact_versions SET purged_at=now(), storage_key=NULL WHERE artifact_id=$1 AND workspace_id=$2", t.id, p.TenantID)
			_, _ = db.ExecContext(r.Context(), "UPDATE platform.artifacts SET purged_at=now(), storage_key=NULL, updated_at=now() WHERE id=$1 AND workspace_id=$2", t.id, p.TenantID)
			purged++
		}
		writeJSON(w, 200, map[string]any{"tenantId": p.TenantID, "purgedCount": purged})
	})
}

func reserveWorkspaceQuotaTx(ctx context.Context, tx *sql.Tx, workspaceID string, requestedBytes int64) (bool, error) {
	var quotaBytes int64
	if err := tx.QueryRowContext(ctx, "SELECT storage_quota_bytes FROM platform.workspaces WHERE id=$1 FOR UPDATE", workspaceID).Scan(&quotaBytes); err != nil {
		return false, err
	}
	_, _ = tx.ExecContext(ctx, "UPDATE platform.artifact_versions SET status='REJECTED', scan_result='RESERVATION_EXPIRED' WHERE workspace_id=$1 AND status='UPLOAD_PENDING' AND reservation_expires_at IS NOT NULL AND reservation_expires_at < now()", workspaceID)
	var usedBytes int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(size_bytes),0) FROM platform.artifact_versions WHERE workspace_id=$1 AND status <> 'REJECTED' AND purged_at IS NULL", workspaceID).Scan(&usedBytes); err != nil {
		return false, err
	}
	return usedBytes+requestedBytes <= quotaBytes, nil
}

func toPgTextArray(items []string) string {
	if len(items) == 0 {
		return "{}"
	}
	escaped := make([]string, len(items))
	for i, s := range items {
		escaped[i] = `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
	}
	return "{" + strings.Join(escaped, ",") + "}"
}

func parsePgTextArray(raw string) []string {
	trimmed := strings.Trim(strings.TrimSpace(raw), "{}")
	if trimmed == "" {
		return []string{}
	}
	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		out = append(out, strings.Trim(part, `"`))
	}
	return out
}
