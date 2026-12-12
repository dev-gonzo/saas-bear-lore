package http

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

func registerCurationRelationshipRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-123: Criar tipo de relação
	mux.HandleFunc("POST /internal/relationship-types", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Code        string `json:"code"`
			Label       string `json:"label"`
			Directional *bool  `json:"directional"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid relationship type", Status: 400, Code: "RELATIONSHIP_TYPE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Code = strings.ToLower(strings.TrimSpace(p.Code))
		p.Label = strings.TrimSpace(p.Label)
		if !slugPattern.MatchString(p.Code) || len([]rune(p.Code)) > 64 || p.Label == "" || len([]rune(p.Label)) > 120 {
			writeProblem(w, 400, problem{Title: "Invalid relationship type fields", Status: 400, Code: "RELATIONSHIP_TYPE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		directional := true
		if p.Directional != nil {
			directional = *p.Directional
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "RELATIONSHIP_TYPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.relationship_types (id, workspace_id, code, label, directional) VALUES ($1,$2,$3,$4,$5) RETURNING created_at",
			id, workspaceID, p.Code, p.Label, directional,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 409, problem{Title: "Relationship type conflict", Status: 409, Code: "RELATIONSHIP_TYPE_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id":          id,
			"workspaceId": workspaceID,
			"code":        p.Code,
			"label":       p.Label,
			"directional": directional,
			"createdAt":   createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-123: Listar tipos de relação
	mux.HandleFunc("GET /internal/relationship-types", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "RELATIONSHIP_TYPE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "RELATIONSHIP_TYPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, workspace_id::text, code, label, directional, created_at FROM platform.relationship_types WHERE workspace_id = $1 ORDER BY created_at ASC", workspaceID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, wsID, code, label string
			var directional bool
			var createdAt time.Time
			if rows.Scan(&id, &wsID, &code, &label, &directional, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "workspaceId": wsID, "code": code, "label": label, "directional": directional, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-124: Criar relação entre entidades
	mux.HandleFunc("POST /internal/relationships", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			TypeID       string `json:"typeId"`
			FromEntityID string `json:"fromEntityId"`
			ToEntityID   string `json:"toEntityId"`
			Note         string `json:"note"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid relationship", Status: 400, Code: "RELATIONSHIP_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.TypeID = strings.TrimSpace(p.TypeID)
		p.FromEntityID = strings.TrimSpace(p.FromEntityID)
		p.ToEntityID = strings.TrimSpace(p.ToEntityID)
		p.Note = strings.TrimSpace(p.Note)
		if !uuidPattern.MatchString(p.TypeID) || !uuidPattern.MatchString(p.FromEntityID) || !uuidPattern.MatchString(p.ToEntityID) {
			writeProblem(w, 400, problem{Title: "Invalid relationship IDs", Status: 400, Code: "RELATIONSHIP_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "RELATIONSHIP_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var typeCode, typeLabel string
		var directional bool
		if db.QueryRowContext(r.Context(), "SELECT code, label, directional FROM platform.relationship_types WHERE id = $1 AND workspace_id = $2", p.TypeID, workspaceID).Scan(&typeCode, &typeLabel, &directional) != nil {
			writeProblem(w, 404, problem{Title: "Relationship type not found", Status: 404, Code: "RELATIONSHIP_TYPE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var entityCount int
		if db.QueryRowContext(r.Context(), "SELECT count(DISTINCT id) FROM platform.entities WHERE workspace_id = $1 AND id IN ($2, $3)", workspaceID, p.FromEntityID, p.ToEntityID).Scan(&entityCount) != nil ||
			(p.FromEntityID != p.ToEntityID && entityCount != 2) || (p.FromEntityID == p.ToEntityID && entityCount != 1) {
			writeProblem(w, 403, problem{Title: "Entity not in workspace", Status: 403, Code: "RELATIONSHIP_ENTITY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var version int
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.relationships (id, workspace_id, type_id, from_entity_id, to_entity_id, note, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING version, created_at",
			id, workspaceID, p.TypeID, p.FromEntityID, p.ToEntityID, p.Note, subject,
		).Scan(&version, &createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "typeId": p.TypeID, "typeCode": typeCode, "typeLabel": typeLabel,
			"directional": directional, "fromEntityId": p.FromEntityID, "toEntityId": p.ToEntityID,
			"note": p.Note, "version": version, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-125: Consultar relações ativas
	mux.HandleFunc("GET /internal/relationships", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "RELATIONSHIP_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "RELATIONSHIP_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		entityID := strings.TrimSpace(r.URL.Query().Get("entityId"))
		typeID := strings.TrimSpace(r.URL.Query().Get("typeId"))
		query := `SELECT r.id::text, r.workspace_id::text, r.type_id::text, rt.code, rt.label, rt.directional, r.from_entity_id::text, r.to_entity_id::text, r.note, r.version, r.created_at
			FROM platform.relationships r
			JOIN platform.relationship_types rt ON rt.id = r.type_id
			WHERE r.workspace_id = $1 AND r.revoked_at IS NULL`
		args := []any{workspaceID}
		if uuidPattern.MatchString(entityID) {
			args = append(args, entityID)
			query += " AND (r.from_entity_id = $" + strconv.Itoa(len(args)) + " OR r.to_entity_id = $" + strconv.Itoa(len(args)) + ")"
		}
		if uuidPattern.MatchString(typeID) {
			args = append(args, typeID)
			query += " AND r.type_id = $" + strconv.Itoa(len(args))
		}
		query += " ORDER BY r.created_at ASC"
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, wsID, tID, tCode, tLabel, fromID, toID, note string
			var directional bool
			var version int
			var createdAt time.Time
			if rows.Scan(&id, &wsID, &tID, &tCode, &tLabel, &directional, &fromID, &toID, &note, &version, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "workspaceId": wsID, "typeId": tID, "typeCode": tCode, "typeLabel": tLabel,
					"directional": directional, "fromEntityId": fromID, "toEntityId": toID,
					"note": note, "version": version, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-126: Revogar relação (soft delete preservando histórico)
	mux.HandleFunc("DELETE /internal/relationships/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		relID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(relID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "RELATIONSHIP_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "RELATIONSHIP_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var revokedAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.relationships SET revoked_at = now(), version = version + 1 WHERE id = $1 AND workspace_id = $2 AND revoked_at IS NULL RETURNING revoked_at",
			relID, workspaceID,
		).Scan(&revokedAt)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Relationship not found", Status: 404, Code: "RELATIONSHIP_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": relID, "revoked": true, "revokedAt": revokedAt.UTC().Format(time.RFC3339)})
	})

	// UC-127: Vincular evidência a fato, relação, menção ou evento
	mux.HandleFunc("POST /internal/evidence", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			TargetType string `json:"targetType"`
			TargetID   string `json:"targetId"`
			SourceType string `json:"sourceType"`
			SourceID   string `json:"sourceId"`
			Excerpt    string `json:"excerpt"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid evidence", Status: 400, Code: "EVIDENCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.TargetType = strings.ToUpper(strings.TrimSpace(p.TargetType))
		p.TargetID = strings.TrimSpace(p.TargetID)
		p.SourceType = strings.ToUpper(strings.TrimSpace(p.SourceType))
		p.SourceID = strings.TrimSpace(p.SourceID)
		p.Excerpt = strings.TrimSpace(p.Excerpt)
		if !uuidPattern.MatchString(p.TargetID) || p.SourceID == "" {
			writeProblem(w, 400, problem{Title: "Invalid evidence IDs", Status: 400, Code: "EVIDENCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EVIDENCE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var targetExists bool
		switch p.TargetType {
		case "FACT":
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.entity_facts WHERE id = $1 AND workspace_id = $2)", p.TargetID, workspaceID).Scan(&targetExists)
		case "RELATIONSHIP":
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.relationships WHERE id = $1 AND workspace_id = $2)", p.TargetID, workspaceID).Scan(&targetExists)
		case "MENTION":
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.entity_mentions WHERE id = $1 AND workspace_id = $2)", p.TargetID, workspaceID).Scan(&targetExists)
		case "EVENT":
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.narrative_events WHERE id = $1 AND workspace_id = $2)", p.TargetID, workspaceID).Scan(&targetExists)
		default:
			writeProblem(w, 400, problem{Title: "Unsupported targetType", Status: 400, Code: "EVIDENCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if !targetExists {
			writeProblem(w, 403, problem{Title: "Target not accessible in workspace", Status: 403, Code: "EVIDENCE_TARGET_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var sourceOK bool
		switch p.SourceType {
		case "SCENE":
			if uuidPattern.MatchString(p.SourceID) {
				_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.manuscript_sections WHERE id = $1 AND workspace_id = $2)", p.SourceID, workspaceID).Scan(&sourceOK)
			}
		case "ARTIFACT":
			if uuidPattern.MatchString(p.SourceID) {
				_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.artifacts WHERE id = $1 AND workspace_id = $2)", p.SourceID, workspaceID).Scan(&sourceOK)
			}
		case "EXTERNAL":
			sourceOK = true
		default:
			writeProblem(w, 400, problem{Title: "Unsupported sourceType", Status: 400, Code: "EVIDENCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if !sourceOK {
			writeProblem(w, 403, problem{Title: "Source not accessible in workspace", Status: 403, Code: "EVIDENCE_SOURCE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.evidences (id, workspace_id, target_type, target_id, source_type, source_id, excerpt, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at",
			id, workspaceID, p.TargetType, p.TargetID, p.SourceType, p.SourceID, p.Excerpt, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "targetType": p.TargetType, "targetId": p.TargetID,
			"sourceType": p.SourceType, "sourceId": p.SourceID, "excerpt": p.Excerpt, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-127: Listar evidências
	mux.HandleFunc("GET /internal/evidence", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EVIDENCE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EVIDENCE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		targetType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("targetType")))
		targetID := strings.TrimSpace(r.URL.Query().Get("targetId"))
		query := "SELECT id::text, workspace_id::text, target_type, target_id::text, source_type, source_id, excerpt, created_at FROM platform.evidences WHERE workspace_id = $1"
		args := []any{workspaceID}
		if targetType != "" {
			args = append(args, targetType)
			query += " AND target_type = $" + strconv.Itoa(len(args))
		}
		if uuidPattern.MatchString(targetID) {
			args = append(args, targetID)
			query += " AND target_id = $" + strconv.Itoa(len(args))
		}
		query += " ORDER BY created_at ASC"
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, wsID, tt, tid, st, sid, excerpt string
			var createdAt time.Time
			if rows.Scan(&id, &wsID, &tt, &tid, &st, &sid, &excerpt, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "workspaceId": wsID, "targetType": tt, "targetId": tid,
					"sourceType": st, "sourceId": sid, "excerpt": excerpt, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-128: Registrar item na fila de curadoria
	mux.HandleFunc("POST /internal/curation/items", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ItemType    string          `json:"itemType"`
			Payload     json.RawMessage `json:"payload"`
			HasConflict bool            `json:"hasConflict"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid curation item", Status: 400, Code: "CURATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.ItemType = strings.TrimSpace(p.ItemType)
		if p.ItemType == "" || len(p.Payload) == 0 {
			writeProblem(w, 400, problem{Title: "Invalid curation item fields", Status: 400, Code: "CURATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CURATION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.curation_items (id, workspace_id, item_type, original_payload_json, proposed_payload_json, has_conflict, created_by) VALUES ($1,$2,$3,$4,$4,$5,$6) RETURNING created_at",
			id, workspaceID, p.ItemType, string(p.Payload), p.HasConflict, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "itemType": p.ItemType,
			"originalPayload": json.RawMessage(p.Payload), "proposedPayload": json.RawMessage(p.Payload),
			"hasConflict": p.HasConflict, "status": "PENDING", "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-128: Listar fila de curadoria
	mux.HandleFunc("GET /internal/curation/items", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CURATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CURATION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		statusFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))
		query := "SELECT id::text, workspace_id::text, item_type, original_payload_json, proposed_payload_json, has_conflict, status, COALESCE(reviewed_by,''), reviewed_at, created_at FROM platform.curation_items WHERE workspace_id = $1"
		args := []any{workspaceID}
		if statusFilter != "" {
			args = append(args, statusFilter)
			query += " AND status = $" + strconv.Itoa(len(args))
		}
		query += " ORDER BY created_at DESC"
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, wsID, itemType, status, reviewedBy string
			var origRaw, propRaw []byte
			var hasConflict bool
			var reviewedAt sql.NullTime
			var createdAt time.Time
			if rows.Scan(&id, &wsID, &itemType, &origRaw, &propRaw, &hasConflict, &status, &reviewedBy, &reviewedAt, &createdAt) == nil {
				row := map[string]any{
					"id": id, "workspaceId": wsID, "itemType": itemType,
					"originalPayload": json.RawMessage(origRaw), "proposedPayload": json.RawMessage(propRaw),
					"hasConflict": hasConflict, "status": status, "reviewedBy": reviewedBy,
					"createdAt": createdAt.UTC().Format(time.RFC3339),
				}
				if reviewedAt.Valid {
					row["reviewedAt"] = reviewedAt.Time.UTC().Format(time.RFC3339)
				}
				items = append(items, row)
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-129: Aprovar sugestão (idempotente; exige resolutionConfirmed se hasConflict)
	mux.HandleFunc("POST /internal/curation/{id}/approve", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		itemID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(itemID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CURATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var p struct {
			ResolutionConfirmed bool `json:"resolutionConfirmed"`
			StaleReviewed       bool `json:"staleReviewed"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p)
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || (!rbac.Allows(role, rbac.CapabilityReviewWrite) && !rbac.Allows(role, rbac.CapabilityContentWrite)) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CURATION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var itemType, status string
		var origRaw, propRaw []byte
		var hasConflict, isStale bool
		err := db.QueryRowContext(
			r.Context(),
			"SELECT item_type, original_payload_json, proposed_payload_json, has_conflict, stale, status FROM platform.curation_items WHERE id = $1 AND workspace_id = $2",
			itemID, workspaceID,
		).Scan(&itemType, &origRaw, &propRaw, &hasConflict, &isStale, &status)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Curation item not found", Status: 404, Code: "CURATION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		if status == "APPROVED" {
			writeJSON(w, 200, map[string]any{
				"id": itemID, "workspaceId": workspaceID, "itemType": itemType,
				"originalPayload": json.RawMessage(origRaw), "proposedPayload": json.RawMessage(propRaw),
				"hasConflict": hasConflict, "status": "APPROVED", "idempotent": true,
			})
			return
		}
		if status == "REJECTED" {
			writeProblem(w, 409, problem{Title: "Item already rejected", Status: 409, Code: "CURATION_ALREADY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if isStale && !p.StaleReviewed {
			writeProblem(w, 409, problem{Title: "Stale proposal requires explicit review", Status: 409, Code: "CURATION_STALE", CorrelationID: correlationID(r)})
			return
		}
		if hasConflict && !p.ResolutionConfirmed {
			writeProblem(w, 409, problem{Title: "Conflict resolution confirmation required", Status: 409, Code: "CURATION_CONFLICT_UNRESOLVED", CorrelationID: correlationID(r)})
			return
		}
		var reviewedAt time.Time
		err = db.QueryRowContext(
			r.Context(),
			"UPDATE platform.curation_items SET status = 'APPROVED', reviewed_by = $3, reviewed_at = now() WHERE id = $1 AND workspace_id = $2 RETURNING reviewed_at",
			itemID, workspaceID, subject,
		).Scan(&reviewedAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id": itemID, "workspaceId": workspaceID, "itemType": itemType,
			"originalPayload": json.RawMessage(origRaw), "proposedPayload": json.RawMessage(propRaw),
			"hasConflict": hasConflict, "status": "APPROVED", "reviewedBy": subject, "reviewedAt": reviewedAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-130: Rejeitar sugestão
	mux.HandleFunc("POST /internal/curation/{id}/reject", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		itemID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(itemID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CURATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || (!rbac.Allows(role, rbac.CapabilityReviewWrite) && !rbac.Allows(role, rbac.CapabilityContentWrite)) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CURATION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var status string
		err := db.QueryRowContext(r.Context(), "SELECT status FROM platform.curation_items WHERE id = $1 AND workspace_id = $2", itemID, workspaceID).Scan(&status)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Curation item not found", Status: 404, Code: "CURATION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		if status == "APPROVED" {
			writeProblem(w, 409, problem{Title: "Item already approved", Status: 409, Code: "CURATION_ALREADY_APPROVED", CorrelationID: correlationID(r)})
			return
		}
		var reviewedAt time.Time
		err = db.QueryRowContext(
			r.Context(),
			"UPDATE platform.curation_items SET status = 'REJECTED', reviewed_by = $3, reviewed_at = now() WHERE id = $1 AND workspace_id = $2 RETURNING reviewed_at",
			itemID, workspaceID, subject,
		).Scan(&reviewedAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": itemID, "workspaceId": workspaceID, "status": "REJECTED", "reviewedBy": subject, "reviewedAt": reviewedAt.UTC().Format(time.RFC3339)})
	})

	// UC-131: Editar proposta antes de aprovar (preserva originalPayload)
	mux.HandleFunc("PATCH /internal/curation/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		itemID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			ProposedPayload json.RawMessage `json:"proposedPayload"`
			HasConflict     *bool           `json:"hasConflict"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(itemID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil || len(p.ProposedPayload) == 0 {
			writeProblem(w, 400, problem{Title: "Invalid curation update", Status: 400, Code: "CURATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CURATION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var origRaw, propRaw []byte
		var hasConflict bool
		var status string
		var err error
		if p.HasConflict != nil {
			err = db.QueryRowContext(
				r.Context(),
				"UPDATE platform.curation_items SET proposed_payload_json = $3, has_conflict = $4 WHERE id = $1 AND workspace_id = $2 RETURNING original_payload_json, proposed_payload_json, has_conflict, status",
				itemID, workspaceID, string(p.ProposedPayload), *p.HasConflict,
			).Scan(&origRaw, &propRaw, &hasConflict, &status)
		} else {
			err = db.QueryRowContext(
				r.Context(),
				"UPDATE platform.curation_items SET proposed_payload_json = $3 WHERE id = $1 AND workspace_id = $2 RETURNING original_payload_json, proposed_payload_json, has_conflict, status",
				itemID, workspaceID, string(p.ProposedPayload),
			).Scan(&origRaw, &propRaw, &hasConflict, &status)
		}
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Curation item not found", Status: 404, Code: "CURATION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id": itemID, "workspaceId": workspaceID,
			"originalPayload": json.RawMessage(origRaw), "proposedPayload": json.RawMessage(propRaw),
			"hasConflict": hasConflict, "status": status,
		})
	})

	// UC-132: Pré-visualizar mesclagem de entidades (sem mutação)
	mux.HandleFunc("POST /internal/entities/merge-preview", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SourceEntityID string `json:"sourceEntityId"`
			TargetEntityID string `json:"targetEntityId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid merge preview", Status: 400, Code: "MERGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if !uuidPattern.MatchString(p.SourceEntityID) || !uuidPattern.MatchString(p.TargetEntityID) || p.SourceEntityID == p.TargetEntityID {
			writeProblem(w, 400, problem{Title: "Invalid source or target entity", Status: 400, Code: "MERGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MERGE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var count int
		if db.QueryRowContext(r.Context(), `SELECT count(*) FROM platform.entities s
			JOIN platform.entities t ON t.workspace_id=s.workspace_id AND t.catalog_id=s.catalog_id AND t.scope_type=s.scope_type AND t.scope_id=s.scope_id
			WHERE s.workspace_id=$1 AND s.id=$2 AND t.id=$3 AND s.archived_at IS NULL AND t.archived_at IS NULL`,
			workspaceID, p.SourceEntityID, p.TargetEntityID).Scan(&count) != nil || count != 1 {
			writeProblem(w, 404, problem{Title: "Source or target entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var aliasCount, mentionCount, relCount, chunkRefCount, eventParticipantCount int
		_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.entity_aliases WHERE workspace_id = $1 AND entity_id = $2", workspaceID, p.SourceEntityID).Scan(&aliasCount)
		_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.entity_mentions WHERE workspace_id = $1 AND entity_id = $2", workspaceID, p.SourceEntityID).Scan(&mentionCount)
		_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.chapter_chunk_entity_refs WHERE workspace_id = $1 AND entity_id = $2", workspaceID, p.SourceEntityID).Scan(&chunkRefCount)
		_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.narrative_event_participants WHERE workspace_id = $1 AND entity_id = $2", workspaceID, p.SourceEntityID).Scan(&eventParticipantCount)
		_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.relationships WHERE workspace_id = $1 AND revoked_at IS NULL AND (from_entity_id = $2 OR to_entity_id = $2)", workspaceID, p.SourceEntityID).Scan(&relCount)
		var sourceName, targetName string
		if db.QueryRowContext(r.Context(), "SELECT s.name,t.name FROM platform.entities s JOIN platform.entities t ON t.workspace_id=s.workspace_id WHERE s.workspace_id=$1 AND s.id=$2 AND t.id=$3", workspaceID, p.SourceEntityID, p.TargetEntityID).Scan(&sourceName, &targetName) == nil && !strings.EqualFold(sourceName, targetName) {
			var existingAlias bool
			if db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.entity_aliases WHERE workspace_id=$1 AND entity_id=$2 AND lower(alias_text)=lower($3))", workspaceID, p.TargetEntityID, sourceName).Scan(&existingAlias) == nil && !existingAlias {
				aliasCount++
			}
		}

		rows, err := db.QueryContext(r.Context(), `
			SELECT s.field_key, s.value_json, t.value_json
			FROM platform.entity_facts s
			JOIN platform.entity_facts t ON t.workspace_id = s.workspace_id AND t.field_key = s.field_key
			WHERE s.workspace_id = $1 AND s.entity_id = $2 AND t.entity_id = $3 AND s.value_json IS DISTINCT FROM t.value_json`,
			workspaceID, p.SourceEntityID, p.TargetEntityID)
		conflicts := make([]map[string]any, 0)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var fk string
				var sv, tv []byte
				if rows.Scan(&fk, &sv, &tv) == nil {
					conflicts = append(conflicts, map[string]any{
						"fieldKey": fk, "sourceValue": json.RawMessage(sv), "targetValue": json.RawMessage(tv),
					})
				}
			}
		}
		writeJSON(w, 200, map[string]any{
			"sourceEntityId":        p.SourceEntityID,
			"targetEntityId":        p.TargetEntityID,
			"aliasCount":            aliasCount,
			"mentionCount":          mentionCount,
			"chunkReferenceCount":   chunkRefCount,
			"eventParticipantCount": eventParticipantCount,
			"relationshipCount":     relCount,
			"conflicts":             conflicts,
		})
	})

	// UC-133: Mesclar entidades
	mux.HandleFunc("POST /internal/entities/merge", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SourceEntityID string `json:"sourceEntityId"`
			TargetEntityID string `json:"targetEntityId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid merge", Status: 400, Code: "MERGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if !uuidPattern.MatchString(p.SourceEntityID) || !uuidPattern.MatchString(p.TargetEntityID) || p.SourceEntityID == p.TargetEntityID {
			writeProblem(w, 400, problem{Title: "Invalid source or target entity", Status: 400, Code: "MERGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MERGE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Transaction failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer tx.Rollback()

		var count int
		if tx.QueryRowContext(r.Context(), `SELECT count(*) FROM platform.entities s
			JOIN platform.entities t ON t.workspace_id=s.workspace_id AND t.catalog_id=s.catalog_id AND t.scope_type=s.scope_type AND t.scope_id=s.scope_id
			WHERE s.workspace_id=$1 AND s.id=$2 AND t.id=$3 AND s.archived_at IS NULL AND t.archived_at IS NULL`,
			workspaceID, p.SourceEntityID, p.TargetEntityID).Scan(&count) != nil || count != 1 {
			writeProblem(w, 404, problem{Title: "Source or target entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var sourceName, targetName string
		if tx.QueryRowContext(r.Context(), `SELECT s.name,t.name FROM platform.entities s JOIN platform.entities t ON t.workspace_id=s.workspace_id WHERE s.workspace_id=$1 AND s.id=$2 AND t.id=$3`, workspaceID, p.SourceEntityID, p.TargetEntityID).Scan(&sourceName, &targetName) != nil {
			writeProblem(w, 404, problem{Title: "Source or target entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		createdAliasIDs := make([]string, 0, 1)
		if !strings.EqualFold(strings.TrimSpace(sourceName), strings.TrimSpace(targetName)) {
			var aliasExists bool
			if tx.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.entity_aliases WHERE workspace_id=$1 AND entity_id=$2 AND lower(alias_text)=lower($3))", workspaceID, p.TargetEntityID, sourceName).Scan(&aliasExists) == nil && !aliasExists {
				aliasID := newUUID()
				if _, err := tx.ExecContext(r.Context(), `INSERT INTO platform.entity_aliases (id,workspace_id,entity_id,alias_text,context_note,created_by)
					VALUES ($1,$2,$3,$4,'Nome canônico incorporado por unificação autoral.',$5)`, aliasID, workspaceID, p.TargetEntityID, sourceName, subject); err != nil {
					writeProblem(w, 500, problem{Title: "Alias could not be preserved", Status: 500, Code: "MERGE_FAILED", CorrelationID: correlationID(r)})
					return
				}
				createdAliasIDs = append(createdAliasIDs, aliasID)
			}
		}

		movedAliasIDs := make([]string, 0)
		aRows, err := tx.QueryContext(r.Context(), "UPDATE platform.entity_aliases SET entity_id = $3 WHERE workspace_id = $1 AND entity_id = $2 RETURNING id::text", workspaceID, p.SourceEntityID, p.TargetEntityID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		for aRows.Next() {
			var aid string
			if aRows.Scan(&aid) == nil {
				movedAliasIDs = append(movedAliasIDs, aid)
			}
		}
		aRows.Close()

		movedMentionIDs := make([]string, 0)
		mRows, err := tx.QueryContext(r.Context(), "UPDATE platform.entity_mentions SET entity_id = $3 WHERE workspace_id = $1 AND entity_id = $2 RETURNING id::text", workspaceID, p.SourceEntityID, p.TargetEntityID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		for mRows.Next() {
			var mid string
			if mRows.Scan(&mid) == nil {
				movedMentionIDs = append(movedMentionIDs, mid)
			}
		}
		mRows.Close()

		movedChunkRefIDs := make([]string, 0)
		cRows, err := tx.QueryContext(r.Context(), "UPDATE platform.chapter_chunk_entity_refs SET entity_id = $3 WHERE workspace_id = $1 AND entity_id = $2 RETURNING id::text", workspaceID, p.SourceEntityID, p.TargetEntityID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		for cRows.Next() {
			var id string
			if cRows.Scan(&id) == nil {
				movedChunkRefIDs = append(movedChunkRefIDs, id)
			}
		}
		cRows.Close()

		movedEventParticipantIDs := make([]string, 0)
		epRows, err := tx.QueryContext(r.Context(), "UPDATE platform.narrative_event_participants SET entity_id = $3 WHERE workspace_id = $1 AND entity_id = $2 RETURNING id::text", workspaceID, p.SourceEntityID, p.TargetEntityID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		for epRows.Next() {
			var id string
			if epRows.Scan(&id) == nil {
				movedEventParticipantIDs = append(movedEventParticipantIDs, id)
			}
		}
		epRows.Close()

		movedRelationshipFromIDs := make([]string, 0)
		fromRows, err := tx.QueryContext(r.Context(), "UPDATE platform.relationships SET from_entity_id = $3 WHERE workspace_id = $1 AND from_entity_id = $2 RETURNING id::text", workspaceID, p.SourceEntityID, p.TargetEntityID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		for fromRows.Next() {
			var id string
			if fromRows.Scan(&id) == nil {
				movedRelationshipFromIDs = append(movedRelationshipFromIDs, id)
			}
		}
		fromRows.Close()
		movedRelationshipToIDs := make([]string, 0)
		toRows, err := tx.QueryContext(r.Context(), "UPDATE platform.relationships SET to_entity_id = $3 WHERE workspace_id = $1 AND to_entity_id = $2 RETURNING id::text", workspaceID, p.SourceEntityID, p.TargetEntityID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		for toRows.Next() {
			var id string
			if toRows.Scan(&id) == nil {
				movedRelationshipToIDs = append(movedRelationshipToIDs, id)
			}
		}
		toRows.Close()
		_, _ = tx.ExecContext(r.Context(), "UPDATE platform.entities SET archived_at = now(), updated_at = now() WHERE id = $1 AND workspace_id = $2", p.SourceEntityID, workspaceID)

		var targetVersion int
		if tx.QueryRowContext(r.Context(), "UPDATE platform.entities SET version = version + 1, updated_at = now() WHERE id = $1 AND workspace_id = $2 RETURNING version", p.TargetEntityID, workspaceID).Scan(&targetVersion) != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}

		aliasJSON, _ := json.Marshal(movedAliasIDs)
		mentionJSON, _ := json.Marshal(movedMentionIDs)
		chunkRefJSON, _ := json.Marshal(movedChunkRefIDs)
		eventParticipantJSON, _ := json.Marshal(movedEventParticipantIDs)
		relationshipFromJSON, _ := json.Marshal(movedRelationshipFromIDs)
		relationshipToJSON, _ := json.Marshal(movedRelationshipToIDs)
		createdAliasJSON, _ := json.Marshal(createdAliasIDs)
		mergeID := newUUID()
		if _, err = tx.ExecContext(
			r.Context(),
			"INSERT INTO platform.entity_merges (id, workspace_id, source_entity_id, target_entity_id, target_version_at_merge, moved_alias_ids, moved_mention_ids, moved_chunk_ref_ids, moved_event_participant_ids, moved_relationship_from_ids, moved_relationship_to_ids, created_alias_ids, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)",
			mergeID, workspaceID, p.SourceEntityID, p.TargetEntityID, targetVersion, string(aliasJSON), string(mentionJSON), string(chunkRefJSON), string(eventParticipantJSON), string(relationshipFromJSON), string(relationshipToJSON), string(createdAliasJSON), subject,
		); err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		if tx.Commit() != nil {
			writeProblem(w, 500, problem{Title: "Commit failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": mergeID, "workspaceId": workspaceID,
			"sourceEntityId": p.SourceEntityID, "targetEntityId": p.TargetEntityID,
			"targetVersionAtMerge": targetVersion, "movedAliasIds": movedAliasIDs, "movedMentionIds": movedMentionIDs,
		})
	})

	// UC-134: Desfazer mesclagem de entidades
	mux.HandleFunc("POST /internal/entity-merges/{id}/undo", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		mergeID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(mergeID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "MERGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MERGE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Transaction failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer tx.Rollback()

		var sourceID, targetID string
		var targetVersionAtMerge int
		var aliasRaw, mentionRaw, chunkRefRaw, eventParticipantRaw, relationshipFromRaw, relationshipToRaw, createdAliasRaw []byte
		var undoneAt sql.NullTime
		err = tx.QueryRowContext(
			r.Context(),
			"SELECT source_entity_id::text, target_entity_id::text, target_version_at_merge, moved_alias_ids, moved_mention_ids, moved_chunk_ref_ids, moved_event_participant_ids, moved_relationship_from_ids, moved_relationship_to_ids, created_alias_ids, undone_at FROM platform.entity_merges WHERE id = $1 AND workspace_id = $2",
			mergeID, workspaceID,
		).Scan(&sourceID, &targetID, &targetVersionAtMerge, &aliasRaw, &mentionRaw, &chunkRefRaw, &eventParticipantRaw, &relationshipFromRaw, &relationshipToRaw, &createdAliasRaw, &undoneAt)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Merge record not found", Status: 404, Code: "MERGE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		if undoneAt.Valid {
			writeProblem(w, 409, problem{Title: "Merge already undone", Status: 409, Code: "MERGE_ALREADY_UNDONE", CorrelationID: correlationID(r)})
			return
		}
		var currentTargetVersion int
		_ = tx.QueryRowContext(r.Context(), "SELECT version FROM platform.entities WHERE id = $1 AND workspace_id = $2", targetID, workspaceID).Scan(&currentTargetVersion)
		postMergeChanges := currentTargetVersion > targetVersionAtMerge

		_, _ = tx.ExecContext(r.Context(), "UPDATE platform.entities SET archived_at = NULL, updated_at = now() WHERE id = $1 AND workspace_id = $2", sourceID, workspaceID)

		var aliasIDs, mentionIDs []string
		_ = json.Unmarshal(aliasRaw, &aliasIDs)
		_ = json.Unmarshal(mentionRaw, &mentionIDs)
		for _, aid := range aliasIDs {
			_, _ = tx.ExecContext(r.Context(), "UPDATE platform.entity_aliases SET entity_id = $3 WHERE id = $1 AND workspace_id = $2", aid, workspaceID, sourceID)
		}
		for _, mid := range mentionIDs {
			_, _ = tx.ExecContext(r.Context(), "UPDATE platform.entity_mentions SET entity_id = $3 WHERE id = $1 AND workspace_id = $2", mid, workspaceID, sourceID)
		}
		var chunkRefIDs []string
		_ = json.Unmarshal(chunkRefRaw, &chunkRefIDs)
		for _, refID := range chunkRefIDs {
			_, _ = tx.ExecContext(r.Context(), "UPDATE platform.chapter_chunk_entity_refs SET entity_id = $3 WHERE id = $1 AND workspace_id = $2", refID, workspaceID, sourceID)
		}
		var eventParticipantIDs []string
		_ = json.Unmarshal(eventParticipantRaw, &eventParticipantIDs)
		for _, participantID := range eventParticipantIDs {
			_, _ = tx.ExecContext(r.Context(), "UPDATE platform.narrative_event_participants SET entity_id = $3 WHERE id = $1 AND workspace_id = $2", participantID, workspaceID, sourceID)
		}
		var relationshipFromIDs, relationshipToIDs []string
		_ = json.Unmarshal(relationshipFromRaw, &relationshipFromIDs)
		_ = json.Unmarshal(relationshipToRaw, &relationshipToIDs)
		for _, relationshipID := range relationshipFromIDs {
			_, _ = tx.ExecContext(r.Context(), "UPDATE platform.relationships SET from_entity_id = $3 WHERE id = $1 AND workspace_id = $2", relationshipID, workspaceID, sourceID)
		}
		for _, relationshipID := range relationshipToIDs {
			_, _ = tx.ExecContext(r.Context(), "UPDATE platform.relationships SET to_entity_id = $3 WHERE id = $1 AND workspace_id = $2", relationshipID, workspaceID, sourceID)
		}
		var createdAliasIDs []string
		_ = json.Unmarshal(createdAliasRaw, &createdAliasIDs)
		for _, aliasID := range createdAliasIDs {
			_, _ = tx.ExecContext(r.Context(), "DELETE FROM platform.entity_aliases WHERE id=$1 AND workspace_id=$2 AND entity_id=$3", aliasID, workspaceID, targetID)
		}
		_, _ = tx.ExecContext(r.Context(), "UPDATE platform.entity_merges SET undone_at = now() WHERE id = $1 AND workspace_id = $2", mergeID, workspaceID)
		if tx.Commit() != nil {
			writeProblem(w, 500, problem{Title: "Commit failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id": mergeID, "undone": true, "sourceEntityId": sourceID, "targetEntityId": targetID,
			"postMergeChangesDetected": postMergeChanges,
		})
	})

	// UC-135: Registrar regra autoral de resolução de homônimos por escopo
	mux.HandleFunc("POST /internal/resolution-rules", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ScopeType string `json:"scopeType"`
			ScopeID   string `json:"scopeId"`
			AliasText string `json:"aliasText"`
			EntityID  string `json:"entityId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid resolution rule", Status: 400, Code: "RESOLUTION_RULE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.ScopeType = strings.ToUpper(strings.TrimSpace(p.ScopeType))
		p.ScopeID = strings.TrimSpace(p.ScopeID)
		p.AliasText = strings.TrimSpace(p.AliasText)
		p.EntityID = strings.TrimSpace(p.EntityID)
		if p.AliasText == "" || len([]rune(p.AliasText)) > 200 || !uuidPattern.MatchString(p.EntityID) {
			writeProblem(w, 400, problem{Title: "Invalid resolution rule fields", Status: 400, Code: "RESOLUTION_RULE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "RESOLUTION_RULE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if !authorizeScope(r.Context(), db, workspaceID, subject, role, p.ScopeType, p.ScopeID, true) {
			writeProblem(w, 403, problem{Title: "Scope forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var entityExists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.entities WHERE id = $1 AND workspace_id = $2)", p.EntityID, workspaceID).Scan(&entityExists)
		if !entityExists {
			writeProblem(w, 404, problem{Title: "Entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		err := db.QueryRowContext(
			r.Context(),
			`INSERT INTO platform.resolution_rules (id, workspace_id, scope_type, scope_id, alias_text, entity_id, created_by)
			 VALUES ($1,$2,$3,$4,$5,$6,$7)
			 ON CONFLICT (workspace_id, scope_type, scope_id, lower(alias_text))
			 DO UPDATE SET entity_id = EXCLUDED.entity_id
			 RETURNING id::text`,
			id, workspaceID, p.ScopeType, p.ScopeID, p.AliasText, p.EntityID, subject,
		).Scan(&id)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "scopeType": p.ScopeType, "scopeId": p.ScopeID,
			"aliasText": p.AliasText, "entityId": p.EntityID,
		})
	})

	// UC-135: Consultar regras autorais de resolução por escopo
	mux.HandleFunc("GET /internal/resolution-rules", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "RESOLUTION_RULE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "RESOLUTION_RULE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		scopeType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("scopeType")))
		scopeID := strings.TrimSpace(r.URL.Query().Get("scopeId"))
		aliasText := strings.TrimSpace(r.URL.Query().Get("aliasText"))
		query := "SELECT id::text, workspace_id::text, scope_type, scope_id::text, alias_text, entity_id::text, created_at FROM platform.resolution_rules WHERE workspace_id = $1"
		args := []any{workspaceID}
		if scopeType != "" {
			args = append(args, scopeType)
			query += " AND scope_type = $" + strconv.Itoa(len(args))
		}
		if uuidPattern.MatchString(scopeID) {
			args = append(args, scopeID)
			query += " AND scope_id = $" + strconv.Itoa(len(args))
		}
		if aliasText != "" {
			args = append(args, aliasText)
			query += " AND lower(alias_text) = lower($" + strconv.Itoa(len(args)) + ")"
		}
		query += " ORDER BY created_at ASC"
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, wsID, st, sid, alias, eid string
			var createdAt time.Time
			if rows.Scan(&id, &wsID, &st, &sid, &alias, &eid, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "workspaceId": wsID, "scopeType": st, "scopeId": sid,
					"aliasText": alias, "entityId": eid, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})
}
