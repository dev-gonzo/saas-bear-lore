package http

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

type authorContentPayload struct {
	Type           string `json:"type"`
	Title          string `json:"title"`
	ContentHTML    string `json:"contentHtml"`
	ContentText    string `json:"contentText"`
	LinkedEntityID string `json:"linkedEntityId"`
}

func registerAuthorContentRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	access := func(w http.ResponseWriter, r *http.Request, write bool) (string, string, bool) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return "", "", false
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("workId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "AUTHOR_CONTENT_REJECTED", CorrelationID: correlationID(r)})
			return "", "", false
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		capability := rbac.CapabilityContentRead
		if write {
			capability = rbac.CapabilityContentWrite
		}
		if !ok || !rbac.Allows(role, capability) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AUTHOR_CONTENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return "", "", false
		}
		return subject, workspaceID, true
	}
	decode := func(w http.ResponseWriter, r *http.Request, payload *authorContentPayload) bool {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 120_000)).Decode(payload) != nil || len(payload.Title) > 200 || len(payload.ContentHTML) > 100_000 || len(payload.ContentText) > 50_000 {
			writeProblem(w, 400, problem{Title: "Invalid author content", Status: 400, Code: "AUTHOR_CONTENT_REJECTED", CorrelationID: correlationID(r)})
			return false
		}
		return true
	}
	validType := func(value string) bool {
		switch value {
		case "CHARACTER", "REAL_PERSON", "PLACE", "OBJECT", "ORGANIZATION", "EVENT", "OTHER":
			return true
		default:
			return false
		}
	}
	validateLinkedEntity := func(r *http.Request, workspaceID, workID, referenceType, entityID string) bool {
		catalogByType := map[string]string{
			"CHARACTER": "personagens", "REAL_PERSON": "pessoas_reais", "PLACE": "lugares",
			"OBJECT": "objetos", "ORGANIZATION": "organizacoes", "EVENT": "eventos", "OTHER": "outros",
		}
		catalogSlug, ok := catalogByType[referenceType]
		if !ok {
			return false
		}
		var valid bool
		queryErr := db.QueryRowContext(r.Context(), `SELECT EXISTS(
			SELECT 1 FROM platform.entities e
			JOIN platform.catalogs c ON c.id=e.catalog_id AND c.workspace_id=e.workspace_id
			WHERE e.id=$1 AND e.workspace_id=$2 AND e.archived_at IS NULL AND c.slug=$4
			AND ((e.scope_type='WORK' AND e.scope_id=$3) OR (e.scope_type='WORKSPACE' AND e.scope_id=$2))
		)`, entityID, workspaceID, workID, catalogSlug).Scan(&valid)
		if queryErr != nil {
			slog.Error("author reference link validation query failed", "error", queryErr, "reference_type", referenceType, "catalog_slug", catalogSlug, "entity_id", entityID, "workspace_id", workspaceID, "work_id", workID, "correlation_id", correlationID(r))
			return false
		}
		if !valid {
			slog.Warn("author reference link rejected by type or scope", "reference_type", referenceType, "catalog_slug", catalogSlug, "entity_id", entityID, "workspace_id", workspaceID, "work_id", workID, "correlation_id", correlationID(r))
		}
		return valid
	}

	mux.HandleFunc("GET /internal/works/{workId}/author-references", func(w http.ResponseWriter, r *http.Request) {
		_, workspaceID, ok := access(w, r, false)
		if !ok {
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT ref.id::text,ref.item_type,ref.title,ref.content_html,ref.content_text,COALESCE(ref.linked_entity_id::text,''),COALESCE(e.name,''),ref.created_at,ref.updated_at
			FROM platform.work_reference_items ref LEFT JOIN platform.entities e ON e.id=ref.linked_entity_id AND e.workspace_id=ref.workspace_id
			WHERE ref.workspace_id=$1 AND ref.work_id=$2 ORDER BY ref.created_at,ref.id`, workspaceID, r.PathValue("workId"))
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, kind, title, html, text, entityID, entityName string
			var createdAt, updatedAt time.Time
			if rows.Scan(&id, &kind, &title, &html, &text, &entityID, &entityName, &createdAt, &updatedAt) == nil {
				items = append(items, map[string]any{"id": id, "type": kind, "title": title, "contentHtml": html, "contentText": text, "linkedEntityId": entityID, "linkedEntityName": entityName, "createdAt": createdAt.UTC().Format(time.RFC3339), "updatedAt": updatedAt.UTC().Format(time.RFC3339)})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	mux.HandleFunc("POST /internal/works/{workId}/author-references", func(w http.ResponseWriter, r *http.Request) {
		subject, workspaceID, ok := access(w, r, true)
		if !ok {
			return
		}
		var p authorContentPayload
		if !decode(w, r, &p) {
			return
		}
		if !validType(p.Type) || (strings.TrimSpace(p.ContentHTML) == "" && strings.TrimSpace(p.ContentText) == "") {
			writeProblem(w, 400, problem{Title: "Invalid reference or empty content", Status: 400, Code: "AUTHOR_CONTENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		workID := r.PathValue("workId")
		var linked any
		if strings.TrimSpace(p.LinkedEntityID) != "" {
			if !validateLinkedEntity(r, workspaceID, workID, p.Type, p.LinkedEntityID) {
				writeProblem(w, 400, problem{Title: "Linked entity type does not match reference type or is outside this work", Status: 400, Code: "AUTHOR_CONTENT_LINK_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			linked = p.LinkedEntityID
		}
		id := newUUID()
		if _, err := db.ExecContext(r.Context(), `INSERT INTO platform.work_reference_items(id,workspace_id,work_id,item_type,title,content_html,content_text,linked_entity_id,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, workspaceID, workID, p.Type, strings.TrimSpace(p.Title), p.ContentHTML, p.ContentText, linked, subject); err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id})
	})

	mux.HandleFunc("PATCH /internal/works/{workId}/author-references/{referenceId}", func(w http.ResponseWriter, r *http.Request) {
		_, workspaceID, ok := access(w, r, true)
		if !ok {
			return
		}
		var p authorContentPayload
		if !decode(w, r, &p) {
			return
		}
		if p.Type != "" && !validType(p.Type) {
			writeProblem(w, 400, problem{Title: "Invalid reference type", Status: 400, Code: "AUTHOR_CONTENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var linked any
		if strings.TrimSpace(p.LinkedEntityID) != "" {
			referenceType := p.Type
			if referenceType == "" {
				_ = db.QueryRowContext(r.Context(), `SELECT item_type FROM platform.work_reference_items WHERE id=$1 AND workspace_id=$2 AND work_id=$3`, r.PathValue("referenceId"), workspaceID, r.PathValue("workId")).Scan(&referenceType)
			}
			if !validateLinkedEntity(r, workspaceID, r.PathValue("workId"), referenceType, p.LinkedEntityID) {
				writeProblem(w, 400, problem{Title: "Linked entity type does not match reference type or is outside this work", Status: 400, Code: "AUTHOR_CONTENT_LINK_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			linked = p.LinkedEntityID
		}
		result, err := db.ExecContext(r.Context(), `UPDATE platform.work_reference_items SET item_type=COALESCE(NULLIF($1,''),item_type),title=$2,content_html=$3,content_text=$4,linked_entity_id=$5,updated_at=now() WHERE id=$6 AND workspace_id=$7 AND work_id=$8`, p.Type, strings.TrimSpace(p.Title), p.ContentHTML, p.ContentText, linked, r.PathValue("referenceId"), workspaceID, r.PathValue("workId"))
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		count, _ := result.RowsAffected()
		if count == 0 {
			writeProblem(w, 404, problem{Title: "Reference not found", Status: 404, Code: "REFERENCE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"status": "updated"})
	})

	mux.HandleFunc("DELETE /internal/works/{workId}/author-references/{referenceId}", func(w http.ResponseWriter, r *http.Request) {
		_, workspaceID, ok := access(w, r, true)
		if !ok {
			return
		}
		result, err := db.ExecContext(r.Context(), `DELETE FROM platform.work_reference_items WHERE id=$1 AND workspace_id=$2 AND work_id=$3`, r.PathValue("referenceId"), workspaceID, r.PathValue("workId"))
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		count, _ := result.RowsAffected()
		if count == 0 {
			writeProblem(w, 404, problem{Title: "Reference not found", Status: 404, Code: "REFERENCE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"status": "deleted"})
	})

	mux.HandleFunc("GET /internal/works/{workId}/chapter-notes", func(w http.ResponseWriter, r *http.Request) {
		_, workspaceID, ok := access(w, r, false)
		if !ok {
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT n.id::text,n.section_id::text,s.title,n.title,n.content_html,n.content_text,n.created_at,n.updated_at
			FROM platform.work_chapter_notes n JOIN platform.manuscript_sections s ON s.id=n.section_id AND s.workspace_id=n.workspace_id AND s.work_id=n.work_id
			LEFT JOIN platform.manuscript_sections p ON p.id=s.parent_id AND p.workspace_id=s.workspace_id AND p.work_id=s.work_id
			WHERE n.workspace_id=$1 AND n.work_id=$2 AND s.archived_at IS NULL ORDER BY COALESCE(p.position,s.position),s.position,n.created_at,n.id`, workspaceID, r.PathValue("workId"))
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, sectionID, sectionTitle, title, html, text string
			var createdAt, updatedAt time.Time
			if rows.Scan(&id, &sectionID, &sectionTitle, &title, &html, &text, &createdAt, &updatedAt) == nil {
				items = append(items, map[string]any{"id": id, "sectionId": sectionID, "sectionTitle": sectionTitle, "title": title, "contentHtml": html, "contentText": text, "createdAt": createdAt.UTC().Format(time.RFC3339), "updatedAt": updatedAt.UTC().Format(time.RFC3339)})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	mux.HandleFunc("POST /internal/works/{workId}/sections/{sectionId}/chapter-notes", func(w http.ResponseWriter, r *http.Request) {
		subject, workspaceID, ok := access(w, r, true)
		if !ok {
			return
		}
		var p authorContentPayload
		if !decode(w, r, &p) || (strings.TrimSpace(p.ContentHTML) == "" && strings.TrimSpace(p.ContentText) == "") {
			return
		}
		var exists bool
		_ = db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND work_id=$3 AND section_type='CHAPTER' AND archived_at IS NULL)`, r.PathValue("sectionId"), workspaceID, r.PathValue("workId")).Scan(&exists)
		if !exists {
			writeProblem(w, 404, problem{Title: "Chapter not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		if _, err := db.ExecContext(r.Context(), `INSERT INTO platform.work_chapter_notes(id,workspace_id,work_id,section_id,title,content_html,content_text,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, workspaceID, r.PathValue("workId"), r.PathValue("sectionId"), strings.TrimSpace(p.Title), p.ContentHTML, p.ContentText, subject); err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id})
	})

	mux.HandleFunc("PATCH /internal/works/{workId}/chapter-notes/{noteId}", func(w http.ResponseWriter, r *http.Request) {
		_, workspaceID, ok := access(w, r, true)
		if !ok {
			return
		}
		var p authorContentPayload
		if !decode(w, r, &p) {
			return
		}
		result, err := db.ExecContext(r.Context(), `UPDATE platform.work_chapter_notes SET title=$1,content_html=$2,content_text=$3,updated_at=now() WHERE id=$4 AND workspace_id=$5 AND work_id=$6`, strings.TrimSpace(p.Title), p.ContentHTML, p.ContentText, r.PathValue("noteId"), workspaceID, r.PathValue("workId"))
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		count, _ := result.RowsAffected()
		if count == 0 {
			writeProblem(w, 404, problem{Title: "Note not found", Status: 404, Code: "NOTE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"status": "updated"})
	})

	mux.HandleFunc("DELETE /internal/works/{workId}/chapter-notes/{noteId}", func(w http.ResponseWriter, r *http.Request) {
		_, workspaceID, ok := access(w, r, true)
		if !ok {
			return
		}
		result, err := db.ExecContext(r.Context(), `DELETE FROM platform.work_chapter_notes WHERE id=$1 AND workspace_id=$2 AND work_id=$3`, r.PathValue("noteId"), workspaceID, r.PathValue("workId"))
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		count, _ := result.RowsAffected()
		if count == 0 {
			writeProblem(w, 404, problem{Title: "Note not found", Status: 404, Code: "NOTE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"status": "deleted"})
	})
}
