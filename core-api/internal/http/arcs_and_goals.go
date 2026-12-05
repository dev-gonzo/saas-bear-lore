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

func registerArcsAndGoalsRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-223: Adicionar ramificação narrativa (alternativas coexistem sem confirmar ocorrência)
	mux.HandleFunc("POST /internal/narrative-flows/{id}/branches", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		flowID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			FromNodeID string   `json:"fromNodeId"`
			Options    []string `json:"options"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(flowID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || !uuidPattern.MatchString(p.FromNodeID) || len(p.Options) < 2 {
			writeProblem(w, 400, problem{Title: "Invalid branch request", Status: 400, Code: "FLOW_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "FLOW_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.mind_map_nodes WHERE id = $1 AND map_id = $2 AND workspace_id = $3)", p.FromNodeID, flowID, workspaceID).Scan(&exists)
		if !exists {
			writeProblem(w, 404, problem{Title: "Flow node not found", Status: 404, Code: "NODE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		branchNodes := make([]map[string]any, 0, len(p.Options))
		for i, opt := range p.Options {
			lbl := strings.TrimSpace(opt)
			if lbl == "" {
				continue
			}
			nid := newUUID()
			_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.mind_map_nodes (id, workspace_id, map_id, label, x, y) VALUES ($1,$2,$3,$4,$5,$6)", nid, workspaceID, flowID, lbl, float64(i*150), 100.0)
			eid := newUUID()
			_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.mind_map_edges (id, workspace_id, map_id, from_node_id, to_node_id, label, branch_condition) VALUES ($1,$2,$3,$4,$5,'ALTERNATIVE',$6)", eid, workspaceID, flowID, p.FromNodeID, nid, lbl)
			branchNodes = append(branchNodes, map[string]any{"nodeId": nid, "edgeId": eid, "label": lbl, "confirmedOccurrence": false})
		}
		writeJSON(w, 201, map[string]any{"flowId": flowID, "fromNodeId": p.FromNodeID, "branches": branchNodes, "isCanon": false})
	})

	// UC-224: Criar arco narrativo (possui escopo de obra)
	mux.HandleFunc("POST /internal/arcs", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			PlanID      string `json:"planId"`
			WorkID      string `json:"workId"`
			EntityID    string `json:"entityId"`
			Title       string `json:"title"`
			Description string `json:"description"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || !uuidPattern.MatchString(p.PlanID) || !uuidPattern.MatchString(p.WorkID) || strings.TrimSpace(p.Title) == "" {
			writeProblem(w, 400, problem{Title: "Invalid arc", Status: 400, Code: "ARC_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "ARC_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if !authorizeScope(r.Context(), db, workspaceID, subject, role, "WORK", p.WorkID, true) {
			writeProblem(w, 403, problem{Title: "Work scope forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var planExists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.narrative_plans WHERE id = $1 AND workspace_id = $2)", p.PlanID, workspaceID).Scan(&planExists)
		if !planExists {
			writeProblem(w, 404, problem{Title: "Plan not found", Status: 404, Code: "PLAN_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var entArg any = nil
		if uuidPattern.MatchString(strings.TrimSpace(p.EntityID)) {
			entArg = strings.TrimSpace(p.EntityID)
		}
		id := newUUID()
		var createdAt time.Time
		if db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.narrative_arcs (id, workspace_id, plan_id, work_id, entity_id, title, description, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at",
			id, workspaceID, p.PlanID, p.WorkID, entArg, strings.TrimSpace(p.Title), strings.TrimSpace(p.Description), subject,
		).Scan(&createdAt) != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "planId": p.PlanID, "workId": p.WorkID, "entityId": p.EntityID, "title": strings.TrimSpace(p.Title), "createdAt": createdAt.UTC().Format(time.RFC3339)})
	})

	// UC-225: Vincular etapa ao arco (etapa planejada não altera evento real)
	mux.HandleFunc("POST /internal/arcs/{id}/stages", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		arcID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			PlannedItemID string `json:"plannedItemId"`
			Title         string `json:"title"`
			StageOrder    int    `json:"stageOrder"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(arcID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || strings.TrimSpace(p.Title) == "" {
			writeProblem(w, 400, problem{Title: "Invalid stage", Status: 400, Code: "ARC_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "ARC_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var arcExists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.narrative_arcs WHERE id = $1 AND workspace_id = $2)", arcID, workspaceID).Scan(&arcExists)
		if !arcExists {
			writeProblem(w, 404, problem{Title: "Arc not found", Status: 404, Code: "ARC_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var itemArg any = nil
		if uuidPattern.MatchString(strings.TrimSpace(p.PlannedItemID)) {
			itemArg = strings.TrimSpace(p.PlannedItemID)
		}
		if p.StageOrder <= 0 {
			p.StageOrder = 1
		}
		id := newUUID()
		if _, err := db.ExecContext(r.Context(), "INSERT INTO platform.arc_stages (id, workspace_id, arc_id, planned_item_id, title, stage_order) VALUES ($1,$2,$3,$4,$5,$6)", id, workspaceID, arcID, itemArg, strings.TrimSpace(p.Title), p.StageOrder); err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "arcId": arcID, "plannedItemId": p.PlannedItemID, "title": strings.TrimSpace(p.Title), "stageOrder": p.StageOrder, "isCanon": false})
	})

	// UC-226: Vincular planejamento a acontecimento escrito (planejado e realizado permanecem distinguíveis)
	mux.HandleFunc("POST /internal/plan-items/{id}/link-event", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		itemID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			EventID string `json:"eventId"`
			Status  string `json:"status"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(itemID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.EventID) {
			writeProblem(w, 400, problem{Title: "Invalid link", Status: 400, Code: "PLAN_LINK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Status = strings.ToUpper(strings.TrimSpace(p.Status))
		if p.Status == "" {
			p.Status = "ALIGNED"
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PLAN_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var itemTitle, evTitle string
		if db.QueryRowContext(r.Context(), "SELECT title FROM platform.planned_items WHERE id = $1 AND workspace_id = $2", itemID, workspaceID).Scan(&itemTitle) != nil ||
			db.QueryRowContext(r.Context(), "SELECT title FROM platform.narrative_events WHERE id = $1 AND workspace_id = $2", p.EventID, workspaceID).Scan(&evTitle) != nil {
			writeProblem(w, 404, problem{Title: "Planned item or event not found", Status: 404, Code: "NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		if _, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.planned_event_links (id, workspace_id, planned_item_id, event_id, status, created_by) VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (workspace_id, planned_item_id, event_id) DO UPDATE SET status = EXCLUDED.status",
			id, workspaceID, itemID, p.EventID, p.Status, subject,
		); err != nil {
			writeProblem(w, 400, problem{Title: "Link failed", Status: 400, Code: "PLAN_LINK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "plannedItemId": itemID, "plannedTitle": itemTitle, "plannedIsCanon": false,
			"eventId": p.EventID, "writtenTitle": evTitle, "writtenIsCanon": true, "status": p.Status,
		})
	})

	// UC-241: Definir meta de escrita (rejeita meta inválida)
	mux.HandleFunc("POST /internal/writing-goals", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			WorkID      string `json:"workId"`
			TargetWords int    `json:"targetWords"`
			Deadline    string `json:"deadline"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.WorkID) || p.TargetWords <= 0 {
			writeProblem(w, 400, problem{Title: "Invalid writing goal", Status: 400, Code: "GOAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "GOAL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if !authorizeScope(r.Context(), db, workspaceID, subject, role, "WORK", p.WorkID, true) {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		err := db.QueryRowContext(
			r.Context(),
			`INSERT INTO platform.writing_goals (id, workspace_id, work_id, target_words, deadline, created_by)
			 VALUES ($1,$2,$3,$4,$5,$6)
			 ON CONFLICT (workspace_id, work_id) DO UPDATE SET target_words = EXCLUDED.target_words, deadline = EXCLUDED.deadline
			 RETURNING id::text`,
			id, workspaceID, p.WorkID, p.TargetWords, strings.TrimSpace(p.Deadline), subject,
		).Scan(&id)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "workId": p.WorkID, "targetWords": p.TargetWords, "deadline": strings.TrimSpace(p.Deadline)})
	})

	// UC-242: Visualizar evolução de escrita (redução de texto aparece como delta negativo)
	mux.HandleFunc("GET /internal/works/{id}/writing-evolution", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EVOLUTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EVOLUTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(
			r.Context(),
			`SELECT mr.section_id::text, mr.revision_number, mr.word_count, mr.created_at
			 FROM platform.manuscript_revisions mr
			 JOIN platform.manuscripts m ON m.id = mr.manuscript_id
			 WHERE mr.workspace_id = $1 AND m.work_id = $2
			 ORDER BY mr.section_id, mr.revision_number ASC`,
			workspaceID, workID,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		prevBySec := map[string]int{}
		points := make([]map[string]any, 0)
		netDelta := 0
		for rows.Next() {
			var secID string
			var rev, wc int
			var createdAt time.Time
			if rows.Scan(&secID, &rev, &wc, &createdAt) == nil {
				prev := prevBySec[secID]
				delta := wc - prev
				prevBySec[secID] = wc
				netDelta += delta
				points = append(points, map[string]any{
					"sectionId": secID, "revisionNumber": rev, "wordCount": wc, "deltaWords": delta, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		var targetWords int
		_ = db.QueryRowContext(r.Context(), "SELECT target_words FROM platform.writing_goals WHERE workspace_id = $1 AND work_id = $2", workspaceID, workID).Scan(&targetWords)
		writeJSON(w, 200, map[string]any{"workId": workID, "targetWords": targetWords, "currentWords": netDelta, "points": points})
	})
}
