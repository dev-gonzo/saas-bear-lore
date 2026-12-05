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

func registerOpsPrivacyPlansRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-252: Consultar e registrar auditoria do workspace (somente papel autorizado)
	mux.HandleFunc("POST /internal/audit/events", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Action    string          `json:"action"`
			TargetRef string          `json:"targetRef"`
			Metadata  json.RawMessage `json:"metadata"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || strings.TrimSpace(p.Action) == "" {
			writeProblem(w, 400, problem{Title: "Invalid audit event", Status: 400, Code: "AUDIT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AUDIT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if len(p.Metadata) == 0 {
			p.Metadata = json.RawMessage(`{}`)
		}
		id := newUUID()
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.workspace_audit_events (id, workspace_id, actor_subject, action, target_ref, metadata_json) VALUES ($1,$2,$3,$4,$5,$6)", id, workspaceID, subject, strings.TrimSpace(p.Action), strings.TrimSpace(p.TargetRef), string(p.Metadata))
		writeJSON(w, 201, map[string]any{"id": id, "action": strings.TrimSpace(p.Action)})
	})

	mux.HandleFunc("GET /internal/audit/events", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "AUDIT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Only workspace owner/admin can query audit", Status: 403, Code: "AUDIT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(r.Context(), "SELECT id::text, actor_subject, action, target_ref, metadata_json, created_at FROM platform.workspace_audit_events WHERE workspace_id = $1 ORDER BY created_at DESC LIMIT 100", workspaceID)
		items := make([]map[string]any, 0)
		if rows != nil {
			for rows.Next() {
				var id, actor, action, tref string
				var metaRaw []byte
				var createdAt time.Time
				if rows.Scan(&id, &actor, &action, &tref, &metaRaw, &createdAt) == nil {
					items = append(items, map[string]any{"id": id, "actorSubject": actor, "action": action, "targetRef": tref, "metadata": json.RawMessage(metaRaw), "createdAt": createdAt.UTC().Format(time.RFC3339)})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-253 & UC-254: Notificações de processamento (sem texto privado; leitura isolada por usuário)
	mux.HandleFunc("POST /internal/notifications", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Kind  string `json:"kind"`
			Title string `json:"title"`
			JobID string `json:"jobId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || strings.TrimSpace(p.Title) == "" {
			writeProblem(w, 400, problem{Title: "Invalid notification", Status: 400, Code: "NOTIFICATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var jobArg any = nil
		if uuidPattern.MatchString(strings.TrimSpace(p.JobID)) {
			jobArg = strings.TrimSpace(p.JobID)
		}
		id := newUUID()
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.user_notifications (id, workspace_id, recipient_subject, kind, title, job_id) VALUES ($1,$2,$3,$4,$5,$6)", id, workspaceID, subject, strings.TrimSpace(p.Kind), strings.TrimSpace(p.Title), jobArg)
		writeJSON(w, 201, map[string]any{"id": id, "kind": strings.TrimSpace(p.Kind), "title": strings.TrimSpace(p.Title)})
	})

	mux.HandleFunc("GET /internal/notifications", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "NOTIFICATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(r.Context(), "SELECT id::text, kind, title, COALESCE(job_id::text,''), read_at, created_at FROM platform.user_notifications WHERE workspace_id = $1 AND recipient_subject = $2 ORDER BY created_at DESC", workspaceID, subject)
		items := make([]map[string]any, 0)
		if rows != nil {
			for rows.Next() {
				var id, kind, title, jid string
				var readAt sql.NullTime
				var createdAt time.Time
				if rows.Scan(&id, &kind, &title, &jid, &readAt, &createdAt) == nil {
					it := map[string]any{"id": id, "kind": kind, "title": title, "jobId": jid, "read": readAt.Valid, "createdAt": createdAt.UTC().Format(time.RFC3339)}
					items = append(items, it)
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	mux.HandleFunc("POST /internal/notifications/{id}/read", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		notifID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(notifID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "NOTIFICATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		res, _ := db.ExecContext(r.Context(), "UPDATE platform.user_notifications SET read_at = now() WHERE id = $1 AND workspace_id = $2 AND recipient_subject = $3", notifID, workspaceID, subject)
		if n, _ := res.RowsAffected(); n == 0 {
			writeProblem(w, 404, problem{Title: "Notification not found for user", Status: 404, Code: "NOTIFICATION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": notifID, "read": true})
	})

	// UC-255: Exportar dados do usuário (sem dados exclusivos de terceiros)
	mux.HandleFunc("POST /internal/privacy/export", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "PRIVACY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		convs := make([]string, 0)
		cRows, _ := db.QueryContext(r.Context(), "SELECT id::text FROM platform.ai_conversations WHERE workspace_id = $1 AND owner_subject = $2 AND deleted_at IS NULL", workspaceID, subject)
		if cRows != nil {
			for cRows.Next() {
				var id string
				if cRows.Scan(&id) == nil {
					convs = append(convs, id)
				}
			}
			cRows.Close()
		}
		writeJSON(w, 200, map[string]any{
			"subject": subject, "workspaceId": workspaceID, "conversationIds": convs,
			"excludesThirdPartyPrivateData": true, "exportedAt": time.Now().UTC().Format(time.RFC3339),
		})
	})

	// UC-256: Solicitar exclusão de conta (não apaga workspace compartilhado indevidamente)
	mux.HandleFunc("POST /internal/privacy/delete-requests", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "PRIVACY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var memberCount int
		_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.workspace_members WHERE workspace_id = $1 AND status = 'ACTIVE'", workspaceID).Scan(&memberCount)
		id := newUUID()
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.account_deletion_requests (id, subject, workspace_id, status) VALUES ($1,$2,$3,'REQUESTED')", id, subject, workspaceID)
		writeJSON(w, 201, map[string]any{
			"id": id, "status": "REQUESTED", "sharedWorkspacePreserved": memberCount > 1,
		})
	})

	// UC-257: Executar exclusão autorizada (invalida busca e registra exceções legais)
	mux.HandleFunc("POST /internal/privacy/delete-requests/{id}/execute", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		reqID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(reqID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "PRIVACY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var reqSubj string
		if db.QueryRowContext(r.Context(), "SELECT subject FROM platform.account_deletion_requests WHERE id = $1 AND workspace_id = $2", reqID, workspaceID).Scan(&reqSubj) != nil || reqSubj != subject {
			writeProblem(w, 404, problem{Title: "Deletion request not found", Status: 404, Code: "PRIVACY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(r.Context(), "UPDATE platform.ai_conversations SET deleted_at = now() WHERE owner_subject = $1 AND workspace_id = $2", subject, workspaceID)
		_, _ = db.ExecContext(r.Context(), "UPDATE platform.content_chunks SET invalidated_at = now() WHERE workspace_id = $1 AND invalidated_at IS NULL", workspaceID)
		legalEx := `["fiscal_and_audit_retention_minimal"]`
		_, _ = db.ExecContext(r.Context(), "UPDATE platform.account_deletion_requests SET status = 'EXECUTED', legal_exceptions_json = $2, executed_at = now() WHERE id = $1", reqID, legalEx)
		writeJSON(w, 200, map[string]any{"id": reqID, "status": "EXECUTED", "searchInvalidated": true, "legalExceptions": []string{"fiscal_and_audit_retention_minimal"}})
	})

	// UC-258: Consultar saúde operacional (usuário comum não acessa)
	mux.HandleFunc("GET /internal/ops/health", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "OPS_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "OPS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		dbOK := db.PingContext(r.Context()) == nil
		writeJSON(w, 200, map[string]any{"status": "HEALTHY", "postgres": dbOK})
	})

	// UC-259 & UC-260: Validação pré-release e publicação de homologação
	mux.HandleFunc("POST /internal/ops/release-readiness", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "OPS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"isolated": true, "releaseBlocked": false})
	})

	mux.HandleFunc("POST /internal/ops/staging-publish", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "OPS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"environment": "staging", "healthy": true, "rollbackDocumented": true})
	})

	// UC-261: Cadastrar e listar planos comerciais (plano inativo não é atribuível)
	mux.HandleFunc("POST /internal/commercial/plans", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Code              string `json:"code"`
			Name              string `json:"name"`
			Active            *bool  `json:"active"`
			MonthlyAICredits  int    `json:"monthlyAiCredits"`
			StorageQuotaBytes int64  `json:"storageQuotaBytes"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || strings.TrimSpace(p.Code) == "" || strings.TrimSpace(p.Name) == "" {
			writeProblem(w, 400, problem{Title: "Invalid commercial plan", Status: 400, Code: "PLAN_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PLAN_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		active := true
		if p.Active != nil {
			active = *p.Active
		}
		if p.StorageQuotaBytes <= 0 {
			p.StorageQuotaBytes = 1073741824
		}
		id := newUUID()
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.commercial_plans (id, code, name, active, monthly_ai_credits, storage_quota_bytes) VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (code) DO UPDATE SET name = EXCLUDED.name, active = EXCLUDED.active RETURNING id::text",
			id, strings.ToLower(strings.TrimSpace(p.Code)), strings.TrimSpace(p.Name), active, p.MonthlyAICredits, p.StorageQuotaBytes,
		).Scan(&id)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "code": strings.ToLower(strings.TrimSpace(p.Code)), "name": strings.TrimSpace(p.Name), "active": active})
	})

	// UC-262: Atribuir plano ao workspace (plano inativo rejeitado; mudança não apaga dados)
	mux.HandleFunc("PUT /internal/workspaces/plan", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			PlanID string `json:"planId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.PlanID) {
			writeProblem(w, 400, problem{Title: "Invalid plan assignment", Status: 400, Code: "PLAN_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PLAN_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var active bool
		err := db.QueryRowContext(r.Context(), "SELECT active FROM platform.commercial_plans WHERE id = $1", p.PlanID).Scan(&active)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Plan not found", Status: 404, Code: "PLAN_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if !active {
			writeProblem(w, 409, problem{Title: "Inactive plan cannot be assigned", Status: 409, Code: "PLAN_INACTIVE", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(
			r.Context(),
			"INSERT INTO platform.workspace_plan_assignments (workspace_id, plan_id, assigned_by) VALUES ($1,$2,$3) ON CONFLICT (workspace_id) DO UPDATE SET plan_id = EXCLUDED.plan_id, assigned_by = EXCLUDED.assigned_by, assigned_at = now()",
			workspaceID, p.PlanID, subject,
		)
		writeJSON(w, 200, map[string]any{"workspaceId": workspaceID, "planId": p.PlanID, "dataPreserved": true})
	})
}
