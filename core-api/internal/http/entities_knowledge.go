package http

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

func registerEntityKnowledgeRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-116: Registrar atributo/fato de entidade (permite múltiplos valores conflitantes)
	mux.HandleFunc("POST /internal/entities/{id}/facts", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, entityID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			FieldKey  string          `json:"fieldKey"`
			Value     json.RawMessage `json:"value"`
			Certainty string          `json:"certainty"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(entityID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid fact", Status: 400, Code: "FACT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Fact forbidden", Status: 403, Code: "FACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var catalogID string
		if db.QueryRowContext(r.Context(), "SELECT catalog_id::text FROM platform.entities WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", entityID, workspaceID).Scan(&catalogID) != nil {
			writeProblem(w, 404, problem{Title: "Entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		p.FieldKey = strings.ToLower(strings.TrimSpace(p.FieldKey))
		var fieldID, fieldType string
		var optsRaw []byte
		if db.QueryRowContext(r.Context(), "SELECT id::text, field_type, options_json FROM platform.catalog_fields WHERE catalog_id=$1 AND workspace_id=$2 AND field_key=$3", catalogID, workspaceID, p.FieldKey).Scan(&fieldID, &fieldType, &optsRaw) != nil {
			writeProblem(w, 400, problem{Title: "Unknown field", Status: 400, Code: "FIELD_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if !validateTypedFieldValue(fieldType, p.Value, optsRaw) {
			writeProblem(w, 400, problem{Title: "Incompatible field value", Status: 400, Code: "FIELD_TYPE_MISMATCH", CorrelationID: correlationID(r)})
			return
		}
		certainty := strings.ToUpper(strings.TrimSpace(p.Certainty))
		if certainty == "" {
			certainty = "CONFIRMED"
		}
		factID := newUUID()
		if _, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.entity_facts (id, workspace_id, entity_id, field_id, field_key, value_json, certainty, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)",
			factID, workspaceID, entityID, fieldID, p.FieldKey, []byte(p.Value), certainty, subject,
		); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "FACT_CREATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": factID, "entityId": entityID, "fieldKey": p.FieldKey, "value": p.Value, "certainty": certainty, "version": 1})
	})

	// UC-117: Corrigir atributo/fato com histórico e autor
	mux.HandleFunc("PATCH /internal/facts/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, factID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Value           json.RawMessage `json:"value"`
			Reason          string          `json:"reason"`
			ExpectedVersion int             `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(factID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid fact correction", Status: 400, Code: "FACT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Fact forbidden", Status: 403, Code: "FACT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var fieldType string
		var oldVal, optsRaw []byte
		if db.QueryRowContext(r.Context(), "SELECT f.value_json, cf.field_type, cf.options_json FROM platform.entity_facts f JOIN platform.catalog_fields cf ON cf.id=f.field_id WHERE f.id=$1 AND f.workspace_id=$2", factID, workspaceID).Scan(&oldVal, &fieldType, &optsRaw) != nil {
			writeProblem(w, 404, problem{Title: "Fact not found", Status: 404, Code: "FACT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if !validateTypedFieldValue(fieldType, p.Value, optsRaw) {
			writeProblem(w, 400, problem{Title: "Incompatible field value", Status: 400, Code: "FIELD_TYPE_MISMATCH", CorrelationID: correlationID(r)})
			return
		}
		var newVer int
		err := db.QueryRowContext(r.Context(), "UPDATE platform.entity_facts SET value_json=$1,version=version+1 WHERE id=$2 AND workspace_id=$3 AND version=$4 RETURNING version", []byte(p.Value), factID, workspaceID, p.ExpectedVersion).Scan(&newVer)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Fact conflict", Status: 409, Code: "FACT_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "FACT_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.entity_fact_history (id, workspace_id, fact_id, old_value_json, new_value_json, reason, corrected_by) VALUES ($1,$2,$3,$4,$5,$6,$7)", newUUID(), workspaceID, factID, oldVal, []byte(p.Value), strings.TrimSpace(p.Reason), subject)
		writeJSON(w, 200, map[string]any{"id": factID, "value": p.Value, "version": newVer, "correctedBy": subject})
	})

	// UC-118: Adicionar alias contextual
	mux.HandleFunc("POST /internal/entities/{id}/aliases", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, entityID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Alias       string `json:"alias"`
			ContextNote string `json:"contextNote"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(entityID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid alias", Status: 400, Code: "ALIAS_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Alias, p.ContextNote = strings.TrimSpace(p.Alias), strings.TrimSpace(p.ContextNote)
		if p.Alias == "" || len([]rune(p.Alias)) > 200 {
			writeProblem(w, 400, problem{Title: "Invalid alias", Status: 400, Code: "ALIAS_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Alias forbidden", Status: 403, Code: "ALIAS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists int
		if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.entities WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", entityID, workspaceID).Scan(&exists) != nil {
			writeProblem(w, 404, problem{Title: "Entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		aliasID := newUUID()
		if _, err := db.ExecContext(r.Context(), "INSERT INTO platform.entity_aliases (id, workspace_id, entity_id, alias_text, context_note, created_by) VALUES ($1,$2,$3,$4,$5,$6)", aliasID, workspaceID, entityID, p.Alias, p.ContextNote, subject); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ALIAS_CREATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": aliasID, "entityId": entityID, "alias": p.Alias, "contextNote": p.ContextNote})
	})

	// UC-119: Pesquisar entidade por alias ou nome (retorna candidatos sem merge automático)
	mux.HandleFunc("GET /internal/entities/search", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || q == "" {
			writeProblem(w, 400, problem{Title: "Invalid search", Status: 400, Code: "SEARCH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Search forbidden", Status: 403, Code: "SEARCH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		pattern := "%" + strings.ToLower(q) + "%"
		rows, err := db.QueryContext(
			r.Context(),
			`SELECT DISTINCT e.id::text,e.name,e.catalog_id::text,e.scope_type,e.scope_id::text
			FROM platform.entities e
			LEFT JOIN platform.entity_aliases a ON a.entity_id=e.id AND a.workspace_id=e.workspace_id
			LEFT JOIN platform.works w ON e.scope_type='WORK' AND w.id=e.scope_id
			WHERE e.workspace_id=$1 AND e.archived_at IS NULL
			AND (lower(e.name) LIKE $2 OR lower(a.alias_text) LIKE $2)
			AND (e.scope_type <> 'WORK' OR w.restricted=false OR $3=true OR EXISTS (SELECT 1 FROM platform.work_permissions p WHERE p.work_id=w.id AND p.subject=$4))
			ORDER BY e.name ASC LIMIT 50`,
			workspaceID, pattern, role == rbac.RoleOwner, subject,
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SEARCH_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, name, catID, sType, sID string
			if rows.Scan(&id, &name, &catID, &sType, &sID) == nil {
				items = append(items, map[string]any{"id": id, "name": name, "catalogId": catID, "scopeType": sType, "scopeId": sID})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items, "query": q})
	})

	// UC-120: Desvincular alias
	mux.HandleFunc("DELETE /internal/aliases/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Alias forbidden", Status: 403, Code: "ALIAS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		res, err := db.ExecContext(r.Context(), "DELETE FROM platform.entity_aliases WHERE id=$1 AND workspace_id=$2", id, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ALIAS_DELETE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			writeProblem(w, 404, problem{Title: "Alias not found", Status: 404, Code: "ALIAS_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		w.WriteHeader(204)
	})

	// UC-121: Vincular menção a entidade (exige entityId explícito e revisão exata)
	mux.HandleFunc("POST /internal/mentions", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SectionID      string `json:"sectionId"`
			RevisionNumber int    `json:"revisionNumber"`
			AnchorFrom     int    `json:"anchorFrom"`
			AnchorTo       int    `json:"anchorTo"`
			SurfaceText    string `json:"surfaceText"`
			EntityID       string `json:"entityId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.SectionID) || !uuidPattern.MatchString(p.EntityID) || p.RevisionNumber < 1 || p.AnchorFrom < 0 || p.AnchorTo < p.AnchorFrom {
			writeProblem(w, 400, problem{Title: "Invalid mention", Status: 400, Code: "MENTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Mention forbidden", Status: 403, Code: "MENTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID, plainText string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text, plain_text FROM platform.manuscript_revisions WHERE section_id=$1 AND workspace_id=$2 AND revision_number=$3", p.SectionID, workspaceID, p.RevisionNumber).Scan(&manuscriptID, &plainText) != nil {
			writeProblem(w, 404, problem{Title: "Revision not found", Status: 404, Code: "REVISION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if p.AnchorTo > len([]rune(plainText)) {
			writeProblem(w, 400, problem{Title: "Mention anchor out of bounds", Status: 400, Code: "MENTION_ANCHOR_INVALID", CorrelationID: correlationID(r)})
			return
		}
		var entityExists int
		if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.entities WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", p.EntityID, workspaceID).Scan(&entityExists) != nil {
			writeProblem(w, 404, problem{Title: "Entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		mentionID := newUUID()
		if _, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.entity_mentions (id, workspace_id, manuscript_id, section_id, revision_number, anchor_from, anchor_to, surface_text, entity_id, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)",
			mentionID, workspaceID, manuscriptID, p.SectionID, p.RevisionNumber, p.AnchorFrom, p.AnchorTo, strings.TrimSpace(p.SurfaceText), p.EntityID, subject,
		); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "MENTION_CREATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": mentionID, "sectionId": p.SectionID, "revisionNumber": p.RevisionNumber, "entityId": p.EntityID, "anchorFrom": p.AnchorFrom, "anchorTo": p.AnchorTo})
	})

	// UC-122: Corrigir vínculo de menção preservando histórico
	mux.HandleFunc("PATCH /internal/mentions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, mentionID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			EntityID string `json:"entityId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(mentionID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&p) != nil || !uuidPattern.MatchString(p.EntityID) {
			writeProblem(w, 400, problem{Title: "Invalid mention correction", Status: 400, Code: "MENTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Mention forbidden", Status: 403, Code: "MENTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var oldEntityID string
		if db.QueryRowContext(r.Context(), "SELECT entity_id::text FROM platform.entity_mentions WHERE id=$1 AND workspace_id=$2", mentionID, workspaceID).Scan(&oldEntityID) != nil {
			writeProblem(w, 404, problem{Title: "Mention not found", Status: 404, Code: "MENTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var entityExists int
		if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.entities WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", p.EntityID, workspaceID).Scan(&entityExists) != nil {
			writeProblem(w, 404, problem{Title: "Entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, err := db.ExecContext(r.Context(), "UPDATE platform.entity_mentions SET entity_id=$1 WHERE id=$2 AND workspace_id=$3", p.EntityID, mentionID, workspaceID); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "MENTION_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.entity_mention_history (id, workspace_id, mention_id, old_entity_id, new_entity_id, corrected_by) VALUES ($1,$2,$3,$4,$5,$6)", newUUID(), workspaceID, mentionID, oldEntityID, p.EntityID, subject)
		writeJSON(w, 200, map[string]any{"id": mentionID, "entityId": p.EntityID, "previousEntityId": oldEntityID})
	})
}

func validateTypedFieldValue(fieldType string, raw json.RawMessage, optionsRaw []byte) bool {
	if len(raw) == 0 || string(raw) == "null" {
		return false
	}
	switch fieldType {
	case "TEXT":
		var s string
		return json.Unmarshal(raw, &s) == nil
	case "NUMBER":
		var n float64
		return json.Unmarshal(raw, &n) == nil
	case "BOOLEAN":
		var b bool
		return json.Unmarshal(raw, &b) == nil
	case "DATE":
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return false
		}
		_, err := time.Parse("2006-01-02", s)
		return err == nil
	case "ENUM":
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return false
		}
		var opts []string
		if json.Unmarshal(optionsRaw, &opts) != nil || len(opts) == 0 {
			return true
		}
		for _, opt := range opts {
			if opt == s {
				return true
			}
		}
		return false
	default:
		return false
	}
}
