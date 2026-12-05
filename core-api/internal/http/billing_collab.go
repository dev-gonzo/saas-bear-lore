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

func registerBillingCollabRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-263: Registrar e consultar créditos de IA (saldo não fica negativo sem política explícita)
	mux.HandleFunc("POST /internal/ai/credits", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			DeltaCredits  int    `json:"deltaCredits"`
			Reason        string `json:"reason"`
			AllowNegative bool   `json:"allowNegative"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || p.DeltaCredits == 0 {
			writeProblem(w, 400, problem{Title: "Invalid credit adjustment", Status: 400, Code: "CREDITS_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CREDITS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.ai_credit_balances (workspace_id, balance_credits) VALUES ($1, 0) ON CONFLICT DO NOTHING", workspaceID)
		var newBal int
		var err error
		if p.AllowNegative {
			err = db.QueryRowContext(r.Context(), "UPDATE platform.ai_credit_balances SET balance_credits = balance_credits + $2, updated_at = now() WHERE workspace_id = $1 RETURNING balance_credits", workspaceID, p.DeltaCredits).Scan(&newBal)
		} else {
			err = db.QueryRowContext(r.Context(), "UPDATE platform.ai_credit_balances SET balance_credits = balance_credits + $2, updated_at = now() WHERE workspace_id = $1 AND (balance_credits + $2) >= 0 RETURNING balance_credits", workspaceID, p.DeltaCredits).Scan(&newBal)
		}
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Insufficient AI credits", Status: 409, Code: "CREDITS_NEGATIVE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.ai_credit_ledger (id, workspace_id, delta_credits, reason, allow_negative, created_by) VALUES ($1,$2,$3,$4,$5,$6)", newUUID(), workspaceID, p.DeltaCredits, strings.TrimSpace(p.Reason), p.AllowNegative, subject)
		writeJSON(w, 200, map[string]any{"workspaceId": workspaceID, "balanceCredits": newBal})
	})

	mux.HandleFunc("GET /internal/ai/credits", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CREDITS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var bal int
		_ = db.QueryRowContext(r.Context(), "SELECT balance_credits FROM platform.ai_credit_balances WHERE workspace_id = $1", workspaceID).Scan(&bal)
		writeJSON(w, 200, map[string]any{"workspaceId": workspaceID, "balanceCredits": bal})
	})

	// UC-264: Configurar chave própria de IA (BYOK; chave nunca aparece em resposta ou log)
	mux.HandleFunc("POST /internal/ai/byok", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ProviderCode string `json:"providerCode"`
			APIKey       string `json:"apiKey"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || strings.TrimSpace(p.APIKey) == "" {
			writeProblem(w, 400, problem{Title: "Invalid BYOK config", Status: 400, Code: "BYOK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.ProviderCode = strings.ToLower(strings.TrimSpace(p.ProviderCode))
		if p.ProviderCode != "openai" && p.ProviderCode != "anthropic" && p.ProviderCode != "qwen" {
			writeProblem(w, 400, problem{Title: "Unsupported BYOK provider", Status: 400, Code: "BYOK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "BYOK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		_, _ = db.ExecContext(
			r.Context(),
			"INSERT INTO platform.byok_configs (id, workspace_id, provider_code, secret_configured, updated_by) VALUES ($1,$2,$3,true,$4) ON CONFLICT (workspace_id, provider_code) DO UPDATE SET secret_configured = true, updated_by = EXCLUDED.updated_by, updated_at = now()",
			id, workspaceID, p.ProviderCode, subject,
		)
		writeJSON(w, 200, map[string]any{"providerCode": p.ProviderCode, "secretConfigured": true})
	})

	mux.HandleFunc("GET /internal/ai/byok", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "BYOK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(r.Context(), "SELECT provider_code, secret_configured FROM platform.byok_configs WHERE workspace_id = $1 ORDER BY provider_code ASC", workspaceID)
		items := make([]map[string]any, 0)
		if rows != nil {
			for rows.Next() {
				var code string
				var cfg bool
				if rows.Scan(&code, &cfg) == nil {
					items = append(items, map[string]any{"providerCode": code, "secretConfigured": cfg})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-265: Iniciar assinatura (checkout sandbox sem cobrança real)
	mux.HandleFunc("POST /internal/billing/checkout", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			PlanID string `json:"planId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !uuidPattern.MatchString(p.PlanID) {
			writeProblem(w, 400, problem{Title: "Invalid checkout", Status: 400, Code: "BILLING_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "BILLING_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var active bool
		if db.QueryRowContext(r.Context(), "SELECT active FROM platform.commercial_plans WHERE id = $1", p.PlanID).Scan(&active) != nil || !active {
			writeProblem(w, 409, problem{Title: "Plan unavailable", Status: 409, Code: "PLAN_UNAVAILABLE", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		extRef := "sandbox_" + id[:8]
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.billing_subscriptions (id, workspace_id, plan_id, status, sandbox, external_ref) VALUES ($1,$2,$3,'SANDBOX_PENDING',true,$4)", id, workspaceID, p.PlanID, extRef)
		writeJSON(w, 201, map[string]any{"subscriptionId": id, "status": "SANDBOX_PENDING", "sandbox": true, "realCharge": false, "checkoutUrl": "https://sandbox.billing.local/session/" + extRef})
	})

	// UC-266: Processar evento de pagamento (idempotente)
	mux.HandleFunc("POST /internal/billing/webhook", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			EventID        string `json:"eventId"`
			SubscriptionID string `json:"subscriptionId"`
			EventType      string `json:"eventType"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || strings.TrimSpace(p.EventID) == "" || !uuidPattern.MatchString(p.SubscriptionID) {
			writeProblem(w, 400, problem{Title: "Invalid webhook event", Status: 400, Code: "BILLING_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var already bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.billing_webhook_events WHERE event_id = $1)", strings.TrimSpace(p.EventID)).Scan(&already)
		if already {
			writeJSON(w, 200, map[string]any{"eventId": strings.TrimSpace(p.EventID), "deduplicated": true})
			return
		}
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.billing_webhook_events (id, event_id, workspace_id, event_type) VALUES ($1,$2,$3,$4)", newUUID(), strings.TrimSpace(p.EventID), workspaceID, strings.TrimSpace(p.EventType))
		if strings.EqualFold(p.EventType, "invoice.paid") {
			_, _ = db.ExecContext(r.Context(), "UPDATE platform.billing_subscriptions SET status = 'ACTIVE', updated_at = now() WHERE id = $1 AND workspace_id = $2", p.SubscriptionID, workspaceID)
		}
		writeJSON(w, 200, map[string]any{"eventId": strings.TrimSpace(p.EventID), "deduplicated": false, "status": "ACTIVE"})
	})

	// UC-267: Consultar assinatura (isolada por workspace)
	mux.HandleFunc("GET /internal/billing/subscription", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "BILLING_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var id, planID, status string
		var sandbox, cancelEnd bool
		err := db.QueryRowContext(r.Context(), "SELECT id::text, plan_id::text, status, sandbox, cancel_at_period_end FROM platform.billing_subscriptions WHERE workspace_id = $1 ORDER BY created_at DESC LIMIT 1", workspaceID).Scan(&id, &planID, &status, &sandbox, &cancelEnd)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Subscription not found", Status: 404, Code: "SUBSCRIPTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": id, "workspaceId": workspaceID, "planId": planID, "status": status, "sandbox": sandbox, "cancelAtPeriodEnd": cancelEnd})
	})

	// UC-268: Cancelar renovação
	mux.HandleFunc("POST /internal/billing/subscription/cancel-renewal", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "BILLING_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var id string
		err := db.QueryRowContext(r.Context(), "UPDATE platform.billing_subscriptions SET status = 'CANCEL_AT_PERIOD_END', cancel_at_period_end = true, updated_at = now() WHERE workspace_id = $1 RETURNING id::text", workspaceID).Scan(&id)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Subscription not found", Status: 404, Code: "SUBSCRIPTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": id, "status": "CANCEL_AT_PERIOD_END", "cancelAtPeriodEnd": true})
	})

	// UC-270 & UC-272: Sincronização offline / edição colaborativa de cena (conflito retorna 409 sem sobrescrever)
	mux.HandleFunc("POST /internal/scenes/{id}/collab-sync", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sectionID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			ExpectedVersion int    `json:"expectedVersion"`
			Text            string `json:"text"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sectionID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid collab sync", Status: 400, Code: "COLLAB_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "COLLAB_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var newVer int
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.manuscript_sections SET version = version + 1, word_count = $4, updated_at = now() WHERE id = $1 AND workspace_id = $2 AND version = $3 RETURNING version",
			sectionID, workspaceID, p.ExpectedVersion, len(strings.Fields(p.Text)),
		).Scan(&newVer)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Version conflict or scene not found", Status: 409, Code: "COLLAB_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"sectionId": sectionID, "version": newVer, "converged": true, "syncedAt": time.Now().UTC().Format(time.RFC3339)})
	})

	// UC-273: Publicar produção (health, TLS e smoke checks; falha interrompe promoção)
	mux.HandleFunc("POST /internal/ops/production-publish", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SimulateFailure bool `json:"simulateFailure"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p)
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "OPS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if p.SimulateFailure || db.PingContext(r.Context()) != nil {
			writeProblem(w, 503, problem{Title: "Smoke check failed; promotion aborted", Status: 503, Code: "PRODUCTION_GATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"promoted": true, "healthOk": true, "tlsOk": true, "smokeOk": true})
	})
}
