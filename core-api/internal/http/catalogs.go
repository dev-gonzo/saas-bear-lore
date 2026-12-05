package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,79}$`)

func registerCatalogRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-105: Criar catálogo personalizado
	mux.HandleFunc("POST /internal/catalogs", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ScopeType   string `json:"scopeType"`
			ScopeID     string `json:"scopeId"`
			Slug        string `json:"slug"`
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid catalog", Status: 400, Code: "CATALOG_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.ScopeType = strings.ToUpper(strings.TrimSpace(p.ScopeType))
		if p.ScopeType == "" {
			p.ScopeType = "WORKSPACE"
			p.ScopeID = workspaceID
		}
		p.Slug = strings.ToLower(strings.TrimSpace(p.Slug))
		p.Name = strings.TrimSpace(p.Name)
		p.Description = strings.TrimSpace(p.Description)
		if !slugPattern.MatchString(p.Slug) || p.Name == "" || len([]rune(p.Name)) > 120 || len([]rune(p.Description)) > 2000 {
			writeProblem(w, 400, problem{Title: "Invalid catalog fields", Status: 400, Code: "CATALOG_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Catalog forbidden", Status: 403, Code: "CATALOG_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if !authorizeScope(r.Context(), db, workspaceID, subject, role, p.ScopeType, p.ScopeID, true) {
			writeProblem(w, 403, problem{Title: "Scope forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var out struct {
			ID          string `json:"id"`
			WorkspaceID string `json:"workspaceId"`
			ScopeType   string `json:"scopeType"`
			ScopeID     string `json:"scopeId"`
			Slug        string `json:"slug"`
			Name        string `json:"name"`
			Description string `json:"description"`
			IsSystem    bool   `json:"isSystem"`
			Version     int    `json:"version"`
		}
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.catalogs (id, workspace_id, scope_type, scope_id, slug, name, description, is_system) VALUES ($1,$2,$3,$4,$5,$6,$7,false) RETURNING id::text,workspace_id::text,scope_type,scope_id::text,slug,name,description,is_system,version",
			id, workspaceID, p.ScopeType, p.ScopeID, p.Slug, p.Name, p.Description,
		).Scan(&out.ID, &out.WorkspaceID, &out.ScopeType, &out.ScopeID, &out.Slug, &out.Name, &out.Description, &out.IsSystem, &out.Version)
		if err != nil {
			writeProblem(w, 409, problem{Title: "Catalog conflict", Status: 409, Code: "CATALOG_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, out)
	})

	// UC-106 / UC-107: Seed idempotente + listar catálogos respeitando ACL de obra restrita
	mux.HandleFunc("GET /internal/catalogs", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid catalog list", Status: 400, Code: "CATALOG_LIST_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Catalog list forbidden", Status: 403, Code: "CATALOG_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		ensureDefaultCatalogs(r.Context(), db, workspaceID)

		rows, err := db.QueryContext(
			r.Context(),
			`SELECT c.id::text,c.workspace_id::text,c.scope_type,c.scope_id::text,c.slug,c.name,c.description,c.is_system,c.version
			FROM platform.catalogs c
			LEFT JOIN platform.works w ON c.scope_type='WORK' AND w.id=c.scope_id
			WHERE c.workspace_id=$1
			AND (c.scope_type <> 'WORK' OR w.restricted=false OR $2=true OR EXISTS (SELECT 1 FROM platform.work_permissions p WHERE p.work_id=w.id AND p.subject=$3))
			ORDER BY c.is_system DESC, c.created_at ASC`,
			workspaceID, role == rbac.RoleOwner, subject,
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "CATALOG_LIST_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, wsID, sType, sID, slug, name, desc string
			var isSys bool
			var ver int
			if rows.Scan(&id, &wsID, &sType, &sID, &slug, &name, &desc, &isSys, &ver) == nil {
				items = append(items, map[string]any{"id": id, "workspaceId": wsID, "scopeType": sType, "scopeId": sID, "slug": slug, "name": name, "description": desc, "isSystem": isSys, "version": ver})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-108: Editar catálogo mantendo entidades vinculadas
	mux.HandleFunc("PATCH /internal/catalogs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Name            string `json:"name"`
			Description     string `json:"description"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid catalog update", Status: 400, Code: "CATALOG_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Name, p.Description = strings.TrimSpace(p.Name), strings.TrimSpace(p.Description)
		if p.Name == "" || len([]rune(p.Name)) > 120 {
			writeProblem(w, 400, problem{Title: "Invalid catalog name", Status: 400, Code: "CATALOG_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Catalog forbidden", Status: 403, Code: "CATALOG_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var out struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Version     int    `json:"version"`
		}
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.catalogs SET name=$1,description=$2,version=version+1,updated_at=now() WHERE id=$3 AND workspace_id=$4 AND version=$5 RETURNING id::text,name,description,version",
			p.Name, p.Description, id, workspaceID, p.ExpectedVersion,
		).Scan(&out.ID, &out.Name, &out.Description, &out.Version)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Catalog conflict", Status: 409, Code: "CATALOG_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 409, problem{Title: "Catalog name conflict", Status: 409, Code: "CATALOG_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, out)
	})

	// UC-109: Definir atributo tipado
	mux.HandleFunc("POST /internal/catalogs/{id}/fields", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, catalogID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			FieldKey  string   `json:"fieldKey"`
			Label     string   `json:"label"`
			FieldType string   `json:"fieldType"`
			Required  bool     `json:"required"`
			Options   []string `json:"options"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(catalogID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid field", Status: 400, Code: "FIELD_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.FieldKey = strings.ToLower(strings.TrimSpace(p.FieldKey))
		p.Label = strings.TrimSpace(p.Label)
		p.FieldType = strings.ToUpper(strings.TrimSpace(p.FieldType))
		if !slugPattern.MatchString(p.FieldKey) || p.Label == "" || (p.FieldType != "TEXT" && p.FieldType != "NUMBER" && p.FieldType != "BOOLEAN" && p.FieldType != "DATE" && p.FieldType != "ENUM") {
			writeProblem(w, 400, problem{Title: "Invalid field definition", Status: 400, Code: "FIELD_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Field forbidden", Status: 403, Code: "FIELD_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists int
		if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.catalogs WHERE id=$1 AND workspace_id=$2", catalogID, workspaceID).Scan(&exists) != nil {
			writeProblem(w, 404, problem{Title: "Catalog not found", Status: 404, Code: "CATALOG_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		optsJSON, _ := json.Marshal(p.Options)
		if p.Options == nil {
			optsJSON = []byte("[]")
		}
		fieldID := newUUID()
		if _, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.catalog_fields (id, catalog_id, workspace_id, field_key, label, field_type, required, options_json) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)",
			fieldID, catalogID, workspaceID, p.FieldKey, p.Label, p.FieldType, p.Required, optsJSON,
		); err != nil {
			writeProblem(w, 409, problem{Title: "Field conflict", Status: 409, Code: "FIELD_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": fieldID, "catalogId": catalogID, "fieldKey": p.FieldKey, "label": p.Label, "fieldType": p.FieldType, "required": p.Required})
	})

	// UC-110: Criar entidade (permite homônimos)
	mux.HandleFunc("POST /internal/entities", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			CatalogID string `json:"catalogId"`
			Name      string `json:"name"`
			Summary   string `json:"summary"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || !uuidPattern.MatchString(p.CatalogID) {
			writeProblem(w, 400, problem{Title: "Invalid entity", Status: 400, Code: "ENTITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Name, p.Summary = strings.TrimSpace(p.Name), strings.TrimSpace(p.Summary)
		if p.Name == "" || len([]rune(p.Name)) > 200 || len([]rune(p.Summary)) > 4000 {
			writeProblem(w, 400, problem{Title: "Invalid entity fields", Status: 400, Code: "ENTITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Entity forbidden", Status: 403, Code: "ENTITY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var scopeType, scopeID string
		if db.QueryRowContext(r.Context(), "SELECT scope_type, scope_id::text FROM platform.catalogs WHERE id=$1 AND workspace_id=$2", p.CatalogID, workspaceID).Scan(&scopeType, &scopeID) != nil {
			writeProblem(w, 404, problem{Title: "Catalog not found", Status: 404, Code: "CATALOG_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if !authorizeScope(r.Context(), db, workspaceID, subject, role, scopeType, scopeID, true) {
			writeProblem(w, 403, problem{Title: "Scope forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var out struct {
			ID          string `json:"id"`
			WorkspaceID string `json:"workspaceId"`
			CatalogID   string `json:"catalogId"`
			ScopeType   string `json:"scopeType"`
			ScopeID     string `json:"scopeId"`
			Name        string `json:"name"`
			Summary     string `json:"summary"`
			Version     int    `json:"version"`
		}
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.entities (id, workspace_id, catalog_id, scope_type, scope_id, name, summary) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id::text,workspace_id::text,catalog_id::text,scope_type,scope_id::text,name,summary,version",
			id, workspaceID, p.CatalogID, scopeType, scopeID, p.Name, p.Summary,
		).Scan(&out.ID, &out.WorkspaceID, &out.CatalogID, &out.ScopeType, &out.ScopeID, &out.Name, &out.Summary, &out.Version)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ENTITY_CREATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, out)
	})

	// UC-111: Listar entidades respeitando ACL
	mux.HandleFunc("GET /internal/entities", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Entities forbidden", Status: 403, Code: "ENTITY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		catalogID := strings.TrimSpace(r.URL.Query().Get("catalogId"))
		includeArchived := r.URL.Query().Get("includeArchived") == "true"
		args := []any{workspaceID, role == rbac.RoleOwner, subject}
		query := `SELECT e.id::text,e.catalog_id::text,e.scope_type,e.scope_id::text,e.name,e.summary,e.version,e.archived_at
			FROM platform.entities e
			LEFT JOIN platform.works w ON e.scope_type='WORK' AND w.id=e.scope_id
			WHERE e.workspace_id=$1
			AND (e.scope_type <> 'WORK' OR w.restricted=false OR $2=true OR EXISTS (SELECT 1 FROM platform.work_permissions p WHERE p.work_id=w.id AND p.subject=$3))`
		if !includeArchived {
			query += " AND e.archived_at IS NULL"
		}
		if catalogID != "" {
			if !uuidPattern.MatchString(catalogID) {
				writeProblem(w, 400, problem{Title: "Invalid catalogId", Status: 400, Code: "ENTITY_LIST_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			args = append(args, catalogID)
			query += " AND e.catalog_id=$" + strconv.Itoa(len(args))
		}
		query += " ORDER BY e.created_at DESC LIMIT 100"
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ENTITY_LIST_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, catID, sType, sID, name, summary string
			var ver int
			var archivedAt sql.NullTime
			if rows.Scan(&id, &catID, &sType, &sID, &name, &summary, &ver, &archivedAt) == nil {
				item := map[string]any{"id": id, "catalogId": catID, "scopeType": sType, "scopeId": sID, "name": name, "summary": summary, "version": ver}
				if archivedAt.Valid {
					item["archivedAt"] = archivedAt.Time.UTC().Format(time.RFC3339)
				}
				items = append(items, item)
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-112: Consultar entidade (ID alheio não revela existência)
	mux.HandleFunc("GET /internal/entities/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Entity forbidden", Status: 403, Code: "ENTITY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var catID, sType, sID, name, summary string
		var ver int
		var archivedAt sql.NullTime
		err := db.QueryRowContext(r.Context(), "SELECT catalog_id::text,scope_type,scope_id::text,name,summary,version,archived_at FROM platform.entities WHERE id=$1 AND workspace_id=$2", id, workspaceID).Scan(&catID, &sType, &sID, &name, &summary, &ver, &archivedAt)
		if err != nil || !authorizeScope(r.Context(), db, workspaceID, subject, role, sType, sID, false) {
			writeProblem(w, 404, problem{Title: "Entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		res := map[string]any{"id": id, "catalogId": catID, "scopeType": sType, "scopeId": sID, "name": name, "summary": summary, "version": ver}
		if archivedAt.Valid {
			res["archivedAt"] = archivedAt.Time.UTC().Format(time.RFC3339)
		}
		writeJSON(w, 200, res)
	})

	// UC-113: Editar identidade de entidade preservando ID e registrando histórico
	mux.HandleFunc("PATCH /internal/entities/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Name            string `json:"name"`
			Summary         string `json:"summary"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid entity", Status: 400, Code: "ENTITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Name, p.Summary = strings.TrimSpace(p.Name), strings.TrimSpace(p.Summary)
		if p.Name == "" || len([]rune(p.Name)) > 200 {
			writeProblem(w, 400, problem{Title: "Invalid entity name", Status: 400, Code: "ENTITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Entity forbidden", Status: 403, Code: "ENTITY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var oldName, oldSummary, sType, sID string
		if db.QueryRowContext(r.Context(), "SELECT name,summary,scope_type,scope_id::text FROM platform.entities WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", id, workspaceID).Scan(&oldName, &oldSummary, &sType, &sID) != nil || !authorizeScope(r.Context(), db, workspaceID, subject, role, sType, sID, true) {
			writeProblem(w, 404, problem{Title: "Entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var newVer int
		err := db.QueryRowContext(r.Context(), "UPDATE platform.entities SET name=$1,summary=$2,version=version+1,updated_at=now() WHERE id=$3 AND workspace_id=$4 AND archived_at IS NULL AND version=$5 RETURNING version", p.Name, p.Summary, id, workspaceID, p.ExpectedVersion).Scan(&newVer)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Entity conflict", Status: 409, Code: "ENTITY_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ENTITY_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.entity_history (id, workspace_id, entity_id, old_name, new_name, old_summary, new_summary, changed_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)", newUUID(), workspaceID, id, oldName, p.Name, oldSummary, p.Summary, subject)
		writeJSON(w, 200, map[string]any{"id": id, "name": p.Name, "summary": p.Summary, "version": newVer})
	})

	// UC-114 / UC-115: Arquivar e restaurar entidade
	for _, act := range []struct {
		path    string
		archive bool
	}{{"POST /internal/entities/{id}/archive", true}, {"POST /internal/entities/{id}/restore", false}} {
		action := act
		mux.HandleFunc(action.path, func(w http.ResponseWriter, r *http.Request) {
			if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
				writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
				return
			}
			subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
			role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
			if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
				writeProblem(w, 403, problem{Title: "Entity forbidden", Status: 403, Code: "ENTITY_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			q := "UPDATE platform.entities SET archived_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL"
			if !action.archive {
				q = "UPDATE platform.entities SET archived_at=NULL,version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND archived_at IS NOT NULL"
			}
			res, err := db.ExecContext(r.Context(), q, id, workspaceID)
			if err != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ENTITY_LIFECYCLE_FAILED", CorrelationID: correlationID(r)})
				return
			}
			if n, _ := res.RowsAffected(); n != 1 {
				writeProblem(w, 404, problem{Title: "Entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			w.WriteHeader(204)
		})
	}
}

func ensureDefaultCatalogs(ctx context.Context, db *sql.DB, workspaceID string) {
	defaults := []struct{ slug, name, desc string }{
		{"personagens", "Personagens", "Personagens e figuras narrativas"},
		{"lugares", "Lugares", "Cenários, cidades e regiões"},
		{"objetos", "Objetos", "Artefatos, itens e relíquias"},
		{"organizacoes", "Organizações", "Facções, casas e instituições"},
		{"eventos", "Eventos", "Marcos e ocorrências da história"},
	}
	for _, d := range defaults {
		_, _ = db.ExecContext(
			ctx,
			"INSERT INTO platform.catalogs (id, workspace_id, scope_type, scope_id, slug, name, description, is_system) VALUES ($1,$2,'WORKSPACE',$2,$3,$4,$5,true) ON CONFLICT DO NOTHING",
			newUUID(), workspaceID, d.slug, d.name, d.desc,
		)
	}
}

func authorizeScope(ctx context.Context, db *sql.DB, workspaceID, subject, role, scopeType, scopeID string, writeRequired bool) bool {
	if !uuidPattern.MatchString(scopeID) {
		return false
	}
	switch scopeType {
	case "WORKSPACE":
		return scopeID == workspaceID
	case "UNIVERSE":
		var exists int
		return db.QueryRowContext(ctx, "SELECT 1 FROM platform.universes WHERE id=$1 AND workspace_id=$2", scopeID, workspaceID).Scan(&exists) == nil
	case "WORK":
		_, allowed, err := loadAuthorizedWork(ctx, db, scopeID, workspaceID, subject, role, writeRequired)
		return err == nil && allowed
	default:
		return false
	}
}
