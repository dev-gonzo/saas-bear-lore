package http

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

var pdfTextParenPattern = regexp.MustCompile(`\(([^()]{1,500})\)`)

func isBlockedCaptureURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return true
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return true
		}
	}
	return false
}

func registerResearchIndexingRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-154: Cadastrar fonte bibliográfica
	mux.HandleFunc("POST /internal/sources", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Title      string          `json:"title"`
			Author     string          `json:"author"`
			SourceType string          `json:"sourceType"`
			URL        string          `json:"url"`
			Metadata   json.RawMessage `json:"metadata"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid source", Status: 400, Code: "SOURCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Title = strings.TrimSpace(p.Title)
		p.SourceType = strings.ToUpper(strings.TrimSpace(p.SourceType))
		if p.SourceType == "" {
			p.SourceType = "BOOK"
		}
		if p.Title == "" || len([]rune(p.Title)) > 240 {
			writeProblem(w, 400, problem{Title: "Invalid source title", Status: 400, Code: "SOURCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if len(p.Metadata) == 0 {
			p.Metadata = json.RawMessage(`{}`)
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SOURCE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.research_sources (id, workspace_id, title, author, source_type, url, metadata_json, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at",
			id, workspaceID, p.Title, strings.TrimSpace(p.Author), p.SourceType, strings.TrimSpace(p.URL), string(p.Metadata), subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 400, problem{Title: "Invalid source fields", Status: 400, Code: "SOURCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "title": p.Title, "author": strings.TrimSpace(p.Author),
			"sourceType": p.SourceType, "url": strings.TrimSpace(p.URL), "metadata": json.RawMessage(p.Metadata),
			"version": 1, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-154: Listar fontes bibliográficas
	mux.HandleFunc("GET /internal/sources", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "SOURCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SOURCE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, title, author, source_type, url, metadata_json, version, created_at FROM platform.research_sources WHERE workspace_id = $1 ORDER BY created_at DESC", workspaceID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, title, author, st, u string
			var metaRaw []byte
			var version int
			var createdAt time.Time
			if rows.Scan(&id, &title, &author, &st, &u, &metaRaw, &version, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "title": title, "author": author, "sourceType": st, "url": u,
					"metadata": json.RawMessage(metaRaw), "version": version, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-154: Obter fonte por ID
	mux.HandleFunc("GET /internal/sources/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sourceID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sourceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "SOURCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SOURCE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var title, author, st, u string
		var metaRaw []byte
		var version int
		var createdAt time.Time
		err := db.QueryRowContext(r.Context(), "SELECT title, author, source_type, url, metadata_json, version, created_at FROM platform.research_sources WHERE id = $1 AND workspace_id = $2", sourceID, workspaceID).
			Scan(&title, &author, &st, &u, &metaRaw, &version, &createdAt)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Source not found", Status: 404, Code: "SOURCE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id": sourceID, "workspaceId": workspaceID, "title": title, "author": author, "sourceType": st,
			"url": u, "metadata": json.RawMessage(metaRaw), "version": version, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-154: Editar metadados da fonte preservando ID
	mux.HandleFunc("PATCH /internal/sources/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sourceID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Title    string          `json:"title"`
			Author   string          `json:"author"`
			URL      string          `json:"url"`
			Metadata json.RawMessage `json:"metadata"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sourceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid source update", Status: 400, Code: "SOURCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SOURCE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var curTitle, curAuthor, curURL string
		var curMeta []byte
		if db.QueryRowContext(r.Context(), "SELECT title, author, url, metadata_json FROM platform.research_sources WHERE id = $1 AND workspace_id = $2", sourceID, workspaceID).
			Scan(&curTitle, &curAuthor, &curURL, &curMeta) != nil {
			writeProblem(w, 404, problem{Title: "Source not found", Status: 404, Code: "SOURCE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if strings.TrimSpace(p.Title) != "" {
			curTitle = strings.TrimSpace(p.Title)
		}
		if p.Author != "" {
			curAuthor = strings.TrimSpace(p.Author)
		}
		if p.URL != "" {
			curURL = strings.TrimSpace(p.URL)
		}
		if len(p.Metadata) > 0 {
			curMeta = p.Metadata
		}
		var version int
		if db.QueryRowContext(
			r.Context(),
			"UPDATE platform.research_sources SET title = $3, author = $4, url = $5, metadata_json = $6, version = version + 1, updated_at = now() WHERE id = $1 AND workspace_id = $2 RETURNING version",
			sourceID, workspaceID, curTitle, curAuthor, curURL, string(curMeta),
		).Scan(&version) != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id": sourceID, "title": curTitle, "author": curAuthor, "url": curURL,
			"metadata": json.RawMessage(curMeta), "version": version,
		})
	})

	// UC-155: Vincular documento/artefato autorizado à fonte
	mux.HandleFunc("POST /internal/sources/{id}/artifacts", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sourceID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			ArtifactID string `json:"artifactId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sourceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.ArtifactID) {
			writeProblem(w, 400, problem{Title: "Invalid source artifact link", Status: 400, Code: "SOURCE_ARTIFACT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SOURCE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var srcExists, artExists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.research_sources WHERE id = $1 AND workspace_id = $2)", sourceID, workspaceID).Scan(&srcExists)
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.artifacts WHERE id = $1 AND workspace_id = $2 AND deleted_at IS NULL)", p.ArtifactID, workspaceID).Scan(&artExists)
		if !srcExists || !artExists {
			writeProblem(w, 403, problem{Title: "Source or artifact not accessible in workspace", Status: 403, Code: "SOURCE_ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		_, err := db.ExecContext(r.Context(), "INSERT INTO platform.source_artifacts (id, workspace_id, source_id, artifact_id, created_by) VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", id, workspaceID, sourceID, p.ArtifactID, subject)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "sourceId": sourceID, "artifactId": p.ArtifactID})
	})

	// UC-156: Extrair texto rastreável de documento (PDF fictício ou texto; rejeita inválido sem inventar conteúdo)
	mux.HandleFunc("POST /internal/sources/{id}/extract-text", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sourceID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			ArtifactID    string `json:"artifactId"`
			MimeType      string `json:"mimeType"`
			ContentBase64 string `json:"contentBase64"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sourceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1048576)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid extraction request", Status: 400, Code: "EXTRACTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "SOURCE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var srcExists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.research_sources WHERE id = $1 AND workspace_id = $2)", sourceID, workspaceID).Scan(&srcExists)
		if !srcExists {
			writeProblem(w, 404, problem{Title: "Source not found", Status: 404, Code: "SOURCE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		rawBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(p.ContentBase64))
		if err != nil || len(rawBytes) == 0 {
			writeProblem(w, 422, problem{Title: "Invalid or empty document", Status: 422, Code: "EXTRACTION_INVALID_DOCUMENT", CorrelationID: correlationID(r)})
			return
		}
		mime := strings.ToLower(strings.TrimSpace(p.MimeType))
		var extracted string
		switch mime {
		case "application/pdf":
			text := string(rawBytes)
			if !strings.HasPrefix(text, "%PDF-") {
				writeProblem(w, 422, problem{Title: "Malformed PDF header", Status: 422, Code: "EXTRACTION_INVALID_DOCUMENT", CorrelationID: correlationID(r)})
				return
			}
			matches := pdfTextParenPattern.FindAllStringSubmatch(text, -1)
			parts := make([]string, 0, len(matches))
			for _, m := range matches {
				if len(m) > 1 && strings.TrimSpace(m[1]) != "" {
					parts = append(parts, strings.TrimSpace(m[1]))
				}
			}
			extracted = strings.Join(parts, " ")
			if extracted == "" {
				writeProblem(w, 422, problem{Title: "No extractable text in PDF", Status: 422, Code: "EXTRACTION_INVALID_DOCUMENT", CorrelationID: correlationID(r)})
				return
			}
		case "text/plain", "text/markdown":
			extracted = strings.TrimSpace(string(rawBytes))
			if extracted == "" {
				writeProblem(w, 422, problem{Title: "Empty text document", Status: 422, Code: "EXTRACTION_INVALID_DOCUMENT", CorrelationID: correlationID(r)})
				return
			}
		default:
			writeProblem(w, 422, problem{Title: "Unsupported document type", Status: 422, Code: "EXTRACTION_INVALID_DOCUMENT", CorrelationID: correlationID(r)})
			return
		}
		sum := sha256.Sum256([]byte(extracted))
		shaHex := hex.EncodeToString(sum[:])
		var artArg any = nil
		if uuidPattern.MatchString(strings.TrimSpace(p.ArtifactID)) {
			artArg = strings.TrimSpace(p.ArtifactID)
		}
		id := newUUID()
		var createdAt time.Time
		err = db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.source_extracts (id, workspace_id, source_id, artifact_id, extracted_text, content_sha256, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING created_at",
			id, workspaceID, sourceID, artArg, extracted, shaHex, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "sourceId": sourceID, "extractedText": extracted, "contentSha256": shaHex, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-157: Registrar nota de pesquisa
	mux.HandleFunc("POST /internal/research/notes", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SourceID       string `json:"sourceId"`
			NoteType       string `json:"noteType"`
			Title          string `json:"title"`
			Body           string `json:"body"`
			ReferenceLabel string `json:"referenceLabel"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid research note", Status: 400, Code: "NOTE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.NoteType = strings.ToUpper(strings.TrimSpace(p.NoteType))
		if p.NoteType == "" {
			p.NoteType = "FACT"
		}
		p.Title = strings.TrimSpace(p.Title)
		if p.Title == "" || (p.NoteType != "FACT" && p.NoteType != "HYPOTHESIS" && p.NoteType != "QUOTE" && p.NoteType != "SUMMARY") {
			writeProblem(w, 400, problem{Title: "Invalid note fields", Status: 400, Code: "NOTE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "NOTE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var srcArg any = nil
		if strings.TrimSpace(p.SourceID) != "" {
			if !uuidPattern.MatchString(p.SourceID) {
				writeProblem(w, 400, problem{Title: "Invalid sourceId", Status: 400, Code: "NOTE_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var srcExists bool
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.research_sources WHERE id = $1 AND workspace_id = $2)", p.SourceID, workspaceID).Scan(&srcExists)
			if !srcExists {
				writeProblem(w, 404, problem{Title: "Source not found", Status: 404, Code: "SOURCE_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			srcArg = p.SourceID
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.research_notes (id, workspace_id, source_id, note_type, title, body, reference_label, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at",
			id, workspaceID, srcArg, p.NoteType, p.Title, strings.TrimSpace(p.Body), strings.TrimSpace(p.ReferenceLabel), subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "sourceId": p.SourceID, "noteType": p.NoteType,
			"title": p.Title, "body": strings.TrimSpace(p.Body), "referenceLabel": strings.TrimSpace(p.ReferenceLabel),
			"createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-157: Listar notas de pesquisa
	mux.HandleFunc("GET /internal/research/notes", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "NOTE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "NOTE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, COALESCE(source_id::text,''), note_type, title, body, reference_label, created_at FROM platform.research_notes WHERE workspace_id = $1 ORDER BY created_at DESC", workspaceID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, srcID, nt, title, body, refLabel string
			var createdAt time.Time
			if rows.Scan(&id, &srcID, &nt, &title, &body, &refLabel, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "sourceId": srcID, "noteType": nt, "title": title, "body": body,
					"referenceLabel": refLabel, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-158: Vincular pesquisa a cena
	mux.HandleFunc("POST /internal/scenes/{id}/research-links", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sectionID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			NoteID   string `json:"noteId"`
			SourceID string `json:"sourceId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sectionID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid research link", Status: 400, Code: "LINK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "LINK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var secExists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.manuscript_sections WHERE id = $1 AND workspace_id = $2)", sectionID, workspaceID).Scan(&secExists)
		if !secExists {
			writeProblem(w, 404, problem{Title: "Scene not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var noteArg, srcArg any
		if uuidPattern.MatchString(p.NoteID) {
			var noteExists bool
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.research_notes WHERE id = $1 AND workspace_id = $2)", p.NoteID, workspaceID).Scan(&noteExists)
			if !noteExists {
				writeProblem(w, 403, problem{Title: "Note not accessible", Status: 403, Code: "LINK_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			noteArg = p.NoteID
		}
		if uuidPattern.MatchString(p.SourceID) {
			var srcExists bool
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.research_sources WHERE id = $1 AND workspace_id = $2)", p.SourceID, workspaceID).Scan(&srcExists)
			if !srcExists {
				writeProblem(w, 403, problem{Title: "Source not accessible", Status: 403, Code: "LINK_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			srcArg = p.SourceID
		}
		if noteArg == nil && srcArg == nil {
			writeProblem(w, 400, problem{Title: "noteId or sourceId required", Status: 400, Code: "LINK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.scene_research_links (id, workspace_id, section_id, note_id, source_id, created_by) VALUES ($1,$2,$3,$4,$5,$6) RETURNING created_at",
			id, workspaceID, sectionID, noteArg, srcArg, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "sectionId": sectionID, "noteId": p.NoteID, "sourceId": p.SourceID, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-158: Listar vínculos de pesquisa de uma cena
	mux.HandleFunc("GET /internal/scenes/{id}/research-links", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sectionID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sectionID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "LINK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "LINK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, COALESCE(note_id::text,''), COALESCE(source_id::text,''), created_at FROM platform.scene_research_links WHERE workspace_id = $1 AND section_id = $2 ORDER BY created_at ASC", workspaceID, sectionID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, nid, sid string
			var createdAt time.Time
			if rows.Scan(&id, &nid, &sid, &createdAt) == nil {
				items = append(items, map[string]any{"id": id, "sectionId": sectionID, "noteId": nid, "sourceId": sid, "createdAt": createdAt.UTC().Format(time.RFC3339)})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-159: Pesquisar fontes externas (mock offline padrão; live exige autorização explícita e limite)
	mux.HandleFunc("POST /internal/research/external-search", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Query          string `json:"query"`
			Mode           string `json:"mode"`
			MaxResults     int    `json:"maxResults"`
			LiveAuthorized bool   `json:"liveAuthorized"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid search request", Status: 400, Code: "EXTERNAL_SEARCH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EXTERNAL_SEARCH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		p.Query = strings.TrimSpace(p.Query)
		p.Mode = strings.ToLower(strings.TrimSpace(p.Mode))
		if p.Mode == "" {
			p.Mode = "mock"
		}
		if p.Query == "" {
			writeProblem(w, 400, problem{Title: "Query required", Status: 400, Code: "EXTERNAL_SEARCH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if p.Mode == "live" {
			if !p.LiveAuthorized {
				writeProblem(w, 403, problem{Title: "Live external search requires explicit authorization", Status: 403, Code: "EXTERNAL_SEARCH_LIVE_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			if p.MaxResults <= 0 || p.MaxResults > 10 {
				writeProblem(w, 400, problem{Title: "Live search requires bounded maxResults (1..10)", Status: 400, Code: "EXTERNAL_SEARCH_LIMIT_EXCEEDED", CorrelationID: correlationID(r)})
				return
			}
		}
		writeJSON(w, 200, map[string]any{
			"mode":     "mock",
			"provider": "bear-lore-mock",
			"results": []map[string]any{
				{
					"title":   "Referência sintética: " + p.Query,
					"url":     "https://example.org/research/" + url.PathEscape(p.Query),
					"snippet": "Resultado offline determinístico para " + p.Query,
				},
			},
		})
	})

	// UC-160: Capturar fonte web (bloqueia URLs internas/SSRF e mantém origem)
	mux.HandleFunc("POST /internal/research/web-capture", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			URL      string `json:"url"`
			Title    string `json:"title"`
			MockText string `json:"mockText"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid web capture", Status: 400, Code: "WEB_CAPTURE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "WEB_CAPTURE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if isBlockedCaptureURL(p.URL) {
			writeProblem(w, 403, problem{Title: "Internal or unsafe URL blocked", Status: 403, Code: "WEB_CAPTURE_URL_BLOCKED", CorrelationID: correlationID(r)})
			return
		}
		title := strings.TrimSpace(p.Title)
		if title == "" {
			title = "Web Capture: " + strings.TrimSpace(p.URL)
		}
		capturedText := strings.TrimSpace(p.MockText)
		if capturedText == "" {
			capturedText = "Conteúdo capturado offline de " + strings.TrimSpace(p.URL)
		}
		sourceID := newUUID()
		var createdAt time.Time
		if db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.research_sources (id, workspace_id, title, author, source_type, url, metadata_json, created_by) VALUES ($1,$2,$3,'','WEB',$4,'{}'::jsonb,$5) RETURNING created_at",
			sourceID, workspaceID, title, strings.TrimSpace(p.URL), subject,
		).Scan(&createdAt) != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		sum := sha256.Sum256([]byte(capturedText))
		extractID := newUUID()
		_, _ = db.ExecContext(
			r.Context(),
			"INSERT INTO platform.source_extracts (id, workspace_id, source_id, extracted_text, content_sha256, created_by) VALUES ($1,$2,$3,$4,$5,$6)",
			extractID, workspaceID, sourceID, capturedText, hex.EncodeToString(sum[:]), subject,
		)
		writeJSON(w, 201, map[string]any{
			"id": sourceID, "extractId": extractID, "url": strings.TrimSpace(p.URL),
			"title": title, "sourceType": "WEB", "capturedText": capturedText, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-161: Inserir/abrir referência de pesquisa autorizada
	mux.HandleFunc("GET /internal/research/references/{sourceId}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sourceID := strings.TrimSpace(r.PathValue("sourceId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sourceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REFERENCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "REFERENCE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var title, author, st, u string
		err := db.QueryRowContext(r.Context(), "SELECT title, author, source_type, url FROM platform.research_sources WHERE id = $1 AND workspace_id = $2", sourceID, workspaceID).
			Scan(&title, &author, &st, &u)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Reference not found", Status: 404, Code: "SOURCE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"sourceId": sourceID, "title": title, "author": author, "sourceType": st, "url": u, "authorized": true})
	})

	// UC-162: Segmentar conteúdo indexável (reprocessamento idêntico não duplica chunks)
	mux.HandleFunc("POST /internal/indexing/chunk", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SourceKind string `json:"sourceKind"`
			SourceID   string `json:"sourceId"`
			Text       string `json:"text"`
			ChunkSize  int    `json:"chunkSize"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 262144)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid chunk request", Status: 400, Code: "CHUNK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.SourceKind = strings.ToUpper(strings.TrimSpace(p.SourceKind))
		p.SourceID = strings.TrimSpace(p.SourceID)
		p.Text = strings.TrimSpace(p.Text)
		if (p.SourceKind != "SCENE" && p.SourceKind != "SOURCE_EXTRACT" && p.SourceKind != "NOTE") || !uuidPattern.MatchString(p.SourceID) || p.Text == "" {
			writeProblem(w, 400, problem{Title: "Invalid chunk fields", Status: 400, Code: "CHUNK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CHUNK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if p.ChunkSize <= 0 || p.ChunkSize > 2000 {
			p.ChunkSize = 200
		}
		sum := sha256.Sum256([]byte(p.Text))
		shaHex := hex.EncodeToString(sum[:])

		var existingCount int
		_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.content_chunks WHERE workspace_id = $1 AND source_kind = $2 AND source_id = $3 AND content_sha256 = $4", workspaceID, p.SourceKind, p.SourceID, shaHex).Scan(&existingCount)
		if existingCount > 0 {
			writeJSON(w, 201, map[string]any{"sourceKind": p.SourceKind, "sourceId": p.SourceID, "contentSha256": shaHex, "chunkCount": existingCount, "deduplicated": true})
			return
		}

		runes := []rune(p.Text)
		chunkCount := 0
		for i := 0; i < len(runes); i += p.ChunkSize {
			end := i + p.ChunkSize
			if end > len(runes) {
				end = len(runes)
			}
			_, err := db.ExecContext(
				r.Context(),
				"INSERT INTO platform.content_chunks (id, workspace_id, source_kind, source_id, content_sha256, chunk_index, chunk_text) VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING",
				newUUID(), workspaceID, p.SourceKind, p.SourceID, shaHex, chunkCount, string(runes[i:end]),
			)
			if err == nil {
				chunkCount++
			}
		}
		writeJSON(w, 201, map[string]any{"sourceKind": p.SourceKind, "sourceId": p.SourceID, "contentSha256": shaHex, "chunkCount": chunkCount, "deduplicated": false})
	})

	// UC-162: Listar chunks
	mux.HandleFunc("GET /internal/indexing/chunks", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CHUNK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CHUNK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		sourceID := strings.TrimSpace(r.URL.Query().Get("sourceId"))
		query := "SELECT id::text, source_kind, source_id::text, content_sha256, chunk_index, chunk_text FROM platform.content_chunks WHERE workspace_id = $1"
		args := []any{workspaceID}
		if uuidPattern.MatchString(sourceID) {
			args = append(args, sourceID)
			query += " AND source_id = $" + strconv.Itoa(len(args))
		}
		rows, err := db.QueryContext(r.Context(), query+" ORDER BY chunk_index ASC", args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, sk, sid, sha, txt string
			var idx int
			if rows.Scan(&id, &sk, &sid, &sha, &idx, &txt) == nil {
				items = append(items, map[string]any{"id": id, "sourceKind": sk, "sourceId": sid, "contentSha256": sha, "chunkIndex": idx, "chunkText": txt})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})
}
