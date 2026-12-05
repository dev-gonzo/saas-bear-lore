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

func registerPlanningBoardsMapsRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-211: Criar plano narrativo (não cria evento confirmado)
	mux.HandleFunc("POST /internal/plans", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			WorkID      string `json:"workId"`
			Title       string `json:"title"`
			Description string `json:"description"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || strings.TrimSpace(p.Title) == "" {
			writeProblem(w, 400, problem{Title: "Invalid plan", Status: 400, Code: "PLAN_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PLAN_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var workArg any = nil
		if strings.TrimSpace(p.WorkID) != "" {
			if !uuidPattern.MatchString(p.WorkID) || !authorizeScope(r.Context(), db, workspaceID, subject, role, "WORK", p.WorkID, true) {
				writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			workArg = p.WorkID
		}
		id := newUUID()
		var createdAt time.Time
		if db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.narrative_plans (id, workspace_id, work_id, title, description, created_by) VALUES ($1,$2,$3,$4,$5,$6) RETURNING created_at",
			id, workspaceID, workArg, strings.TrimSpace(p.Title), strings.TrimSpace(p.Description), subject,
		).Scan(&createdAt) != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "workspaceId": workspaceID, "workId": p.WorkID, "title": strings.TrimSpace(p.Title), "isCanon": false, "createdAt": createdAt.UTC().Format(time.RFC3339)})
	})

	mux.HandleFunc("GET /internal/plans", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "PLAN_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PLAN_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(r.Context(), "SELECT id::text, COALESCE(work_id::text,''), title, description, created_at FROM platform.narrative_plans WHERE workspace_id = $1 ORDER BY created_at DESC", workspaceID)
		items := make([]map[string]any, 0)
		if rows != nil {
			for rows.Next() {
				var id, wid, title, desc string
				var createdAt time.Time
				if rows.Scan(&id, &wid, &title, &desc, &createdAt) == nil {
					items = append(items, map[string]any{"id": id, "workId": wid, "title": title, "description": desc, "createdAt": createdAt.UTC().Format(time.RFC3339)})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-212: Adicionar item planejado (não aparece como fato ocorrido)
	mux.HandleFunc("POST /internal/plans/{id}/items", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		planID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			Status      string `json:"status"`
			Position    int    `json:"position"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(planID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || strings.TrimSpace(p.Title) == "" {
			writeProblem(w, 400, problem{Title: "Invalid planned item", Status: 400, Code: "PLAN_ITEM_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Status = strings.ToUpper(strings.TrimSpace(p.Status))
		if p.Status == "" {
			p.Status = "IDEA"
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PLAN_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.narrative_plans WHERE id = $1 AND workspace_id = $2)", planID, workspaceID).Scan(&exists)
		if !exists {
			writeProblem(w, 404, problem{Title: "Plan not found", Status: 404, Code: "PLAN_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var createdAt time.Time
		if db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.planned_items (id, workspace_id, plan_id, title, description, status, position, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at",
			id, workspaceID, planID, strings.TrimSpace(p.Title), strings.TrimSpace(p.Description), p.Status, p.Position, subject,
		).Scan(&createdAt) != nil {
			writeProblem(w, 400, problem{Title: "Invalid status or fields", Status: 400, Code: "PLAN_ITEM_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "planId": planID, "title": strings.TrimSpace(p.Title), "status": p.Status,
			"position": p.Position, "version": 1, "isCanon": false, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-213: Editar ou descartar item planejado preservando histórico
	mux.HandleFunc("PATCH /internal/plan-items/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		itemID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Title           string `json:"title"`
			Description     string `json:"description"`
			Status          string `json:"status"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(itemID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid update", Status: 400, Code: "PLAN_ITEM_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PLAN_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var oldTitle, oldDesc, oldStatus string
		var curVer int
		err := db.QueryRowContext(r.Context(), "SELECT title, description, status, version FROM platform.planned_items WHERE id = $1 AND workspace_id = $2", itemID, workspaceID).Scan(&oldTitle, &oldDesc, &oldStatus, &curVer)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Item not found", Status: 404, Code: "PLAN_ITEM_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if p.ExpectedVersion > 0 && curVer != p.ExpectedVersion {
			writeProblem(w, 409, problem{Title: "Version conflict", Status: 409, Code: "VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		newTitle := oldTitle
		if strings.TrimSpace(p.Title) != "" {
			newTitle = strings.TrimSpace(p.Title)
		}
		newDesc := oldDesc
		if p.Description != "" {
			newDesc = strings.TrimSpace(p.Description)
		}
		newStatus := oldStatus
		if strings.TrimSpace(p.Status) != "" {
			newStatus = strings.ToUpper(strings.TrimSpace(p.Status))
		}
		var newVer int
		if db.QueryRowContext(
			r.Context(),
			"UPDATE platform.planned_items SET title = $3, description = $4, status = $5, version = version + 1, updated_at = now() WHERE id = $1 AND workspace_id = $2 RETURNING version",
			itemID, workspaceID, newTitle, newDesc, newStatus,
		).Scan(&newVer) != nil {
			writeProblem(w, 400, problem{Title: "Update failed", Status: 400, Code: "PLAN_ITEM_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(
			r.Context(),
			"INSERT INTO platform.planned_item_history (id, workspace_id, item_id, old_status, new_status, old_title, new_title, changed_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)",
			newUUID(), workspaceID, itemID, oldStatus, newStatus, oldTitle, newTitle, subject,
		)
		writeJSON(w, 200, map[string]any{"id": itemID, "title": newTitle, "status": newStatus, "version": newVer, "historyRecorded": true})
	})

	// UC-214: Visualizar quadro Kanban (somente plano autorizado)
	mux.HandleFunc("GET /internal/plans/{id}/kanban", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		planID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(planID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "PLAN_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PLAN_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.narrative_plans WHERE id = $1 AND workspace_id = $2)", planID, workspaceID).Scan(&exists)
		if !exists {
			writeProblem(w, 404, problem{Title: "Plan not found", Status: 404, Code: "PLAN_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(r.Context(), "SELECT id::text, title, status, position, version FROM platform.planned_items WHERE workspace_id = $1 AND plan_id = $2 ORDER BY position ASC, created_at ASC", workspaceID, planID)
		cols := map[string][]map[string]any{
			"IDEA": {}, "PLANNED": {}, "DRAFTING": {}, "DONE": {}, "DISCARDED": {},
		}
		if rows != nil {
			for rows.Next() {
				var id, title, st string
				var pos, ver int
				if rows.Scan(&id, &title, &st, &pos, &ver) == nil {
					cols[st] = append(cols[st], map[string]any{"id": id, "title": title, "status": st, "position": pos, "version": ver})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"planId": planID, "columns": cols})
	})

	// UC-215: Mover item no Kanban (conflito de versão retorna 409 sem perder item)
	mux.HandleFunc("PATCH /internal/plan-items/{id}/move", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		itemID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Status          string `json:"status"`
			Position        int    `json:"position"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(itemID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid move", Status: 400, Code: "PLAN_ITEM_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Status = strings.ToUpper(strings.TrimSpace(p.Status))
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PLAN_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var newVer int
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.planned_items SET status = $3, position = $4, version = version + 1, updated_at = now() WHERE id = $1 AND workspace_id = $2 AND version = $5 RETURNING version",
			itemID, workspaceID, p.Status, p.Position, p.ExpectedVersion,
		).Scan(&newVer)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Version conflict or item not found", Status: 409, Code: "VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": itemID, "status": p.Status, "position": p.Position, "version": newVer})
	})

	// UC-216 & UC-222: Criar mapa mental ou fluxo narrativo
	createMapHandler := func(kind string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
				writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
				return
			}
			subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
			var p struct {
				PlanID string `json:"planId"`
				Title  string `json:"title"`
			}
			if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.PlanID) || strings.TrimSpace(p.Title) == "" {
				writeProblem(w, 400, problem{Title: "Invalid map", Status: 400, Code: "MIND_MAP_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
			if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
				writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MIND_MAP_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			var planExists bool
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.narrative_plans WHERE id = $1 AND workspace_id = $2)", p.PlanID, workspaceID).Scan(&planExists)
			if !planExists {
				writeProblem(w, 404, problem{Title: "Plan not found", Status: 404, Code: "PLAN_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			id := newUUID()
			var createdAt time.Time
			if db.QueryRowContext(
				r.Context(),
				"INSERT INTO platform.mind_maps (id, workspace_id, plan_id, title, map_kind, created_by) VALUES ($1,$2,$3,$4,$5,$6) RETURNING created_at",
				id, workspaceID, p.PlanID, strings.TrimSpace(p.Title), kind, subject,
			).Scan(&createdAt) != nil {
				writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
				return
			}
			writeJSON(w, 201, map[string]any{
				"id": id, "planId": p.PlanID, "title": strings.TrimSpace(p.Title),
				"mapKind": kind, "isCanon": false, "nodes": []any{}, "edges": []any{}, "createdAt": createdAt.UTC().Format(time.RFC3339),
			})
		}
	}
	mux.HandleFunc("POST /internal/mind-maps", createMapHandler("MIND_MAP"))
	mux.HandleFunc("POST /internal/narrative-flows", createMapHandler("NARRATIVE_FLOW"))

	// UC-216..221: Obter mapa mental com nós (refletindo renomeação de entidade vinculada) e arestas
	mux.HandleFunc("GET /internal/mind-maps/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		mapID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(mapID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "MIND_MAP_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MIND_MAP_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var planID, title, mapKind string
		if db.QueryRowContext(r.Context(), "SELECT plan_id::text, title, map_kind FROM platform.mind_maps WHERE id = $1 AND workspace_id = $2", mapID, workspaceID).Scan(&planID, &title, &mapKind) != nil {
			writeProblem(w, 404, problem{Title: "Mind map not found", Status: 404, Code: "MIND_MAP_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		nRows, _ := db.QueryContext(
			r.Context(),
			`SELECT n.id::text, n.label, COALESCE(e.name, n.label), n.x, n.y, COALESCE(n.entity_id::text,'')
			 FROM platform.mind_map_nodes n
			 LEFT JOIN platform.entities e ON e.id = n.entity_id AND e.workspace_id = n.workspace_id
			 WHERE n.workspace_id = $1 AND n.map_id = $2 ORDER BY n.created_at ASC`,
			workspaceID, mapID,
		)
		nodes := make([]map[string]any, 0)
		if nRows != nil {
			for nRows.Next() {
				var nid, lbl, disp, eid string
				var x, y float64
				if nRows.Scan(&nid, &lbl, &disp, &x, &y, &eid) == nil {
					nodes = append(nodes, map[string]any{"id": nid, "label": lbl, "displayLabel": disp, "x": x, "y": y, "entityId": eid})
				}
			}
			nRows.Close()
		}
		eRows, _ := db.QueryContext(r.Context(), "SELECT id::text, from_node_id::text, to_node_id::text, label, branch_condition FROM platform.mind_map_edges WHERE workspace_id = $1 AND map_id = $2 ORDER BY created_at ASC", workspaceID, mapID)
		edges := make([]map[string]any, 0)
		if eRows != nil {
			for eRows.Next() {
				var eid, fn, tn, lbl, bc string
				if eRows.Scan(&eid, &fn, &tn, &lbl, &bc) == nil {
					edges = append(edges, map[string]any{"id": eid, "fromNodeId": fn, "toNodeId": tn, "label": lbl, "branchCondition": bc})
				}
			}
			eRows.Close()
		}
		writeJSON(w, 200, map[string]any{"id": mapID, "planId": planID, "title": title, "mapKind": mapKind, "nodes": nodes, "edges": edges})
	})

	// UC-217: Adicionar nó ao mapa
	mux.HandleFunc("POST /internal/mind-maps/{id}/nodes", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		mapID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Label string  `json:"label"`
			X     float64 `json:"x"`
			Y     float64 `json:"y"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(mapID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || strings.TrimSpace(p.Label) == "" {
			writeProblem(w, 400, problem{Title: "Invalid node", Status: 400, Code: "MIND_MAP_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MIND_MAP_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.mind_maps WHERE id = $1 AND workspace_id = $2)", mapID, workspaceID).Scan(&exists)
		if !exists {
			writeProblem(w, 404, problem{Title: "Mind map not found", Status: 404, Code: "MIND_MAP_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		if _, err := db.ExecContext(r.Context(), "INSERT INTO platform.mind_map_nodes (id, workspace_id, map_id, label, x, y) VALUES ($1,$2,$3,$4,$5,$6)", id, workspaceID, mapID, strings.TrimSpace(p.Label), p.X, p.Y); err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "mapId": mapID, "label": strings.TrimSpace(p.Label), "x": p.X, "y": p.Y})
	})

	// UC-218: Reposicionar nó
	mux.HandleFunc("PATCH /internal/mind-map-nodes/{id}/position", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		nodeID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(nodeID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid position", Status: 400, Code: "MIND_MAP_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MIND_MAP_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		res, _ := db.ExecContext(r.Context(), "UPDATE platform.mind_map_nodes SET x = $3, y = $4 WHERE id = $1 AND workspace_id = $2", nodeID, workspaceID, p.X, p.Y)
		if n, _ := res.RowsAffected(); n == 0 {
			writeProblem(w, 404, problem{Title: "Node not found", Status: 404, Code: "NODE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": nodeID, "x": p.X, "y": p.Y})
	})

	// UC-219: Conectar nós do mapa (conexão entre mapas diferentes é negada)
	mux.HandleFunc("POST /internal/mind-maps/{id}/edges", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		mapID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			FromNodeID      string `json:"fromNodeId"`
			ToNodeID        string `json:"toNodeId"`
			Label           string `json:"label"`
			BranchCondition string `json:"branchCondition"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(mapID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.FromNodeID) || !uuidPattern.MatchString(p.ToNodeID) {
			writeProblem(w, 400, problem{Title: "Invalid edge", Status: 400, Code: "MIND_MAP_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MIND_MAP_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var count int
		_ = db.QueryRowContext(r.Context(), "SELECT count(DISTINCT id) FROM platform.mind_map_nodes WHERE workspace_id = $1 AND map_id = $2 AND id IN ($3,$4)", workspaceID, mapID, p.FromNodeID, p.ToNodeID).Scan(&count)
		if (p.FromNodeID != p.ToNodeID && count != 2) || (p.FromNodeID == p.ToNodeID && count != 1) {
			writeProblem(w, 403, problem{Title: "Nodes must belong to the same mind map", Status: 403, Code: "MIND_MAP_CROSS_LINK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		if _, err := db.ExecContext(r.Context(), "INSERT INTO platform.mind_map_edges (id, workspace_id, map_id, from_node_id, to_node_id, label, branch_condition) VALUES ($1,$2,$3,$4,$5,$6,$7)", id, workspaceID, mapID, p.FromNodeID, p.ToNodeID, strings.TrimSpace(p.Label), strings.TrimSpace(p.BranchCondition)); err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "mapId": mapID, "fromNodeId": p.FromNodeID, "toNodeId": p.ToNodeID, "label": strings.TrimSpace(p.Label)})
	})

	// UC-220: Remover nó do mapa sem deixar aresta órfã
	mux.HandleFunc("DELETE /internal/mind-map-nodes/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		nodeID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(nodeID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "MIND_MAP_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MIND_MAP_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(r.Context(), "DELETE FROM platform.mind_map_edges WHERE workspace_id = $1 AND (from_node_id = $2 OR to_node_id = $2)", workspaceID, nodeID)
		res, _ := db.ExecContext(r.Context(), "DELETE FROM platform.mind_map_nodes WHERE id = $1 AND workspace_id = $2", nodeID, workspaceID)
		if n, _ := res.RowsAffected(); n == 0 {
			writeProblem(w, 404, problem{Title: "Node not found", Status: 404, Code: "NODE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": nodeID, "deleted": true})
	})

	// UC-221: Vincular nó a entidade
	mux.HandleFunc("PATCH /internal/mind-map-nodes/{id}/link-entity", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		nodeID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			EntityID string `json:"entityId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(nodeID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.EntityID) {
			writeProblem(w, 400, problem{Title: "Invalid link", Status: 400, Code: "MIND_MAP_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MIND_MAP_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var entName string
		if db.QueryRowContext(r.Context(), "SELECT name FROM platform.entities WHERE id = $1 AND workspace_id = $2 AND archived_at IS NULL", p.EntityID, workspaceID).Scan(&entName) != nil {
			writeProblem(w, 404, problem{Title: "Entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		res, _ := db.ExecContext(r.Context(), "UPDATE platform.mind_map_nodes SET entity_id = $3 WHERE id = $1 AND workspace_id = $2", nodeID, workspaceID, p.EntityID)
		if n, _ := res.RowsAffected(); n == 0 {
			writeProblem(w, 404, problem{Title: "Node not found", Status: 404, Code: "NODE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": nodeID, "entityId": p.EntityID, "displayLabel": entName})
	})
}
