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

func registerContinuityGraphRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-203: Detectar contradições (datas conflitantes sinalizadas; sonho/perspectiva não contradiz realidade)
	mux.HandleFunc("POST /internal/continuity/detect", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CONTINUITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTINUITY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		// Find confirmed narrative events sharing the same title with different chronological dates
		rows, err := db.QueryContext(
			r.Context(),
			`SELECT a.id::text, b.id::text, a.title, a.chronological_date, b.chronological_date
			 FROM platform.narrative_events a
			 JOIN platform.narrative_events b ON b.workspace_id = a.workspace_id AND a.id < b.id AND lower(a.title) = lower(b.title)
			 WHERE a.workspace_id = $1 AND a.certainty = 'CONFIRMED' AND b.certainty = 'CONFIRMED'
			   AND a.chronological_date IS NOT NULL AND b.chronological_date IS NOT NULL
			   AND a.chronological_date <> b.chronological_date`,
			workspaceID,
		)
		created := make([]map[string]any, 0)
		if err == nil {
			for rows.Next() {
				var idA, idB, title, dA, dB string
				if rows.Scan(&idA, &idB, &title, &dA, &dB) == nil {
					alertID := newUUID()
					evJSON, _ := json.Marshal(map[string]any{"title": title, "dateA": dA, "dateB": dB})
					_, _ = db.ExecContext(
						r.Context(),
						"INSERT INTO platform.continuity_alerts (id, workspace_id, alert_type, description, source_a_ref, source_b_ref, evidence_json) VALUES ($1,$2,'DATE_CONFLICT',$3,$4,$5,$6)",
						alertID, workspaceID, "Datas conflitantes para evento: "+title, "event:"+idA, "event:"+idB, string(evJSON),
					)
					created = append(created, map[string]any{"id": alertID, "alertType": "DATE_CONFLICT", "sourceARef": "event:" + idA, "sourceBRef": "event:" + idB})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"detectedCount": len(created), "alerts": created})
	})

	// UC-204: Consultar alertas de continuidade (não altera manuscrito)
	mux.HandleFunc("GET /internal/continuity/alerts", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CONTINUITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTINUITY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, alert_type, description, source_a_ref, source_b_ref, evidence_json, status, resolution_note, created_at FROM platform.continuity_alerts WHERE workspace_id = $1 ORDER BY created_at DESC", workspaceID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, at, desc, sa, sb, st, rnote string
			var evRaw []byte
			var createdAt time.Time
			if rows.Scan(&id, &at, &desc, &sa, &sb, &evRaw, &st, &rnote, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "alertType": at, "description": desc, "sourceARef": sa, "sourceBRef": sb,
					"evidence": json.RawMessage(evRaw), "status": st, "resolutionNote": rnote, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-205: Resolver alerta de continuidade preservando evidências
	mux.HandleFunc("POST /internal/continuity/alerts/{id}/resolve", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		alertID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			ResolutionNote string `json:"resolutionNote"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p)
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(alertID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CONTINUITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTINUITY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var sa, sb string
		var evRaw []byte
		var resolvedAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.continuity_alerts SET status = 'RESOLVED', resolution_note = $3, resolved_by = $4, resolved_at = now() WHERE id = $1 AND workspace_id = $2 RETURNING source_a_ref, source_b_ref, evidence_json, resolved_at",
			alertID, workspaceID, strings.TrimSpace(p.ResolutionNote), subject,
		).Scan(&sa, &sb, &evRaw, &resolvedAt)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Alert not found", Status: 404, Code: "ALERT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id": alertID, "status": "RESOLVED", "sourceARef": sa, "sourceBRef": sb,
			"evidence": json.RawMessage(evRaw), "resolvedAt": resolvedAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-206 & UC-207: Explorar e filtrar grafo de conhecimento (somente leitura)
	mux.HandleFunc("GET /internal/graph", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "GRAPH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "GRAPH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		entityFilter := strings.TrimSpace(r.URL.Query().Get("entityId"))
		typeCodeFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("typeCode")))

		nRows, _ := db.QueryContext(r.Context(), "SELECT id::text, name, catalog_id::text FROM platform.entities WHERE workspace_id = $1 AND archived_at IS NULL", workspaceID)
		nodes := make([]map[string]any, 0)
		if nRows != nil {
			for nRows.Next() {
				var id, name, cid string
				if nRows.Scan(&id, &name, &cid) == nil {
					if entityFilter == "" || entityFilter == id {
						nodes = append(nodes, map[string]any{"id": id, "name": name, "catalogId": cid})
					}
				}
			}
			nRows.Close()
		}

		eRows, _ := db.QueryContext(
			r.Context(),
			`SELECT r.id::text, rt.code, rt.directional, r.from_entity_id::text, r.to_entity_id::text
			 FROM platform.relationships r
			 JOIN platform.relationship_types rt ON rt.id = r.type_id
			 WHERE r.workspace_id = $1 AND r.revoked_at IS NULL`,
			workspaceID,
		)
		edges := make([]map[string]any, 0)
		if eRows != nil {
			for eRows.Next() {
				var id, code, fromID, toID string
				var directional bool
				if eRows.Scan(&id, &code, &directional, &fromID, &toID) == nil {
					if (entityFilter == "" || fromID == entityFilter || toID == entityFilter) && (typeCodeFilter == "" || strings.ToLower(code) == typeCodeFilter) {
						edges = append(edges, map[string]any{"id": id, "typeCode": code, "directional": directional, "fromEntityId": fromID, "toEntityId": toID})
					}
				}
			}
			eRows.Close()
		}
		writeJSON(w, 200, map[string]any{"nodes": nodes, "edges": edges})
	})

	// UC-208: Expandir vizinhança do grafo sem duplicar nós nem expor restritos
	mux.HandleFunc("GET /internal/graph/expand", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		entityID := strings.TrimSpace(r.URL.Query().Get("entityId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(entityID) {
			writeProblem(w, 400, problem{Title: "Invalid entityId", Status: 400, Code: "GRAPH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "GRAPH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		excluded := map[string]bool{}
		for _, part := range strings.Split(r.URL.Query().Get("excludeIds"), ",") {
			if t := strings.TrimSpace(part); t != "" {
				excluded[t] = true
			}
		}
		rows, err := db.QueryContext(
			r.Context(),
			`SELECT r.id::text, rt.code, rt.directional, r.from_entity_id::text, r.to_entity_id::text,
			        ef.name, et.name
			 FROM platform.relationships r
			 JOIN platform.relationship_types rt ON rt.id = r.type_id
			 JOIN platform.entities ef ON ef.id = r.from_entity_id AND ef.workspace_id = $1 AND ef.archived_at IS NULL
			 JOIN platform.entities et ON et.id = r.to_entity_id AND et.workspace_id = $1 AND et.archived_at IS NULL
			 WHERE r.workspace_id = $1 AND r.revoked_at IS NULL AND (r.from_entity_id = $2 OR r.to_entity_id = $2)`,
			workspaceID, entityID,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		nodeMap := map[string]map[string]any{}
		edges := make([]map[string]any, 0)
		for rows.Next() {
			var rid, code, fromID, toID, fromName, toName string
			var directional bool
			if rows.Scan(&rid, &code, &directional, &fromID, &toID, &fromName, &toName) == nil {
				edges = append(edges, map[string]any{"id": rid, "typeCode": code, "directional": directional, "fromEntityId": fromID, "toEntityId": toID})
				if !excluded[fromID] {
					nodeMap[fromID] = map[string]any{"id": fromID, "name": fromName}
				}
				if !excluded[toID] {
					nodeMap[toID] = map[string]any{"id": toID, "name": toName}
				}
			}
		}
		nodes := make([]map[string]any, 0, len(nodeMap))
		for _, n := range nodeMap {
			nodes = append(nodes, n)
		}
		writeJSON(w, 200, map[string]any{"nodes": nodes, "edges": edges})
	})

	// UC-209: Inspecionar evidência no grafo
	mux.HandleFunc("GET /internal/graph/evidence", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		targetID := strings.TrimSpace(r.URL.Query().Get("targetId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(targetID) {
			writeProblem(w, 400, problem{Title: "Invalid targetId", Status: 400, Code: "GRAPH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "GRAPH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, target_type, target_id::text, source_type, source_id, excerpt, created_at FROM platform.evidences WHERE workspace_id = $1 AND target_id = $2 ORDER BY created_at ASC", workspaceID, targetID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, tt, tid, st, sid, ex string
			var createdAt time.Time
			if rows.Scan(&id, &tt, &tid, &st, &sid, &ex, &createdAt) == nil {
				items = append(items, map[string]any{"id": id, "targetType": tt, "targetId": tid, "sourceType": st, "sourceId": sid, "excerpt": ex, "createdAt": createdAt.UTC().Format(time.RFC3339)})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-210: Criar relação pelo grafo (atômico; falha não deixa aresta fantasma)
	mux.HandleFunc("POST /internal/graph/relationships", func(w http.ResponseWriter, r *http.Request) {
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
			writeProblem(w, 400, problem{Title: "Invalid relationship", Status: 400, Code: "GRAPH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if !uuidPattern.MatchString(p.TypeID) || !uuidPattern.MatchString(p.FromEntityID) || !uuidPattern.MatchString(p.ToEntityID) {
			writeProblem(w, 400, problem{Title: "Invalid IDs", Status: 400, Code: "GRAPH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "GRAPH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var typeExists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.relationship_types WHERE id = $1 AND workspace_id = $2)", p.TypeID, workspaceID).Scan(&typeExists)
		var entCount int
		_ = db.QueryRowContext(r.Context(), "SELECT count(DISTINCT id) FROM platform.entities WHERE workspace_id = $1 AND id IN ($2,$3) AND archived_at IS NULL", workspaceID, p.FromEntityID, p.ToEntityID).Scan(&entCount)
		if !typeExists || (p.FromEntityID != p.ToEntityID && entCount != 2) || (p.FromEntityID == p.ToEntityID && entCount != 1) {
			writeProblem(w, 403, problem{Title: "Relationship type or entities forbidden", Status: 403, Code: "GRAPH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var createdAt time.Time
		if db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.relationships (id, workspace_id, type_id, from_entity_id, to_entity_id, note, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING created_at",
			id, workspaceID, p.TypeID, p.FromEntityID, p.ToEntityID, strings.TrimSpace(p.Note), subject,
		).Scan(&createdAt) != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "typeId": p.TypeID, "fromEntityId": p.FromEntityID, "toEntityId": p.ToEntityID, "createdAt": createdAt.UTC().Format(time.RFC3339)})
	})
}
