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

func registerAIGovernanceRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-172: Configurar provedores permitidos (chave nunca retorna à interface)
	mux.HandleFunc("POST /internal/ai/providers", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ProviderCode  string   `json:"providerCode"`
			Enabled       bool     `json:"enabled"`
			APIKey        string   `json:"apiKey"`
			AllowedModels []string `json:"allowedModels"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid provider config", Status: 400, Code: "AI_PROVIDER_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.ProviderCode = strings.ToLower(strings.TrimSpace(p.ProviderCode))
		if p.ProviderCode != "mock" && p.ProviderCode != "openai" && p.ProviderCode != "anthropic" && p.ProviderCode != "qwen" {
			writeProblem(w, 400, problem{Title: "Unsupported provider", Status: 400, Code: "AI_PROVIDER_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_PROVIDER_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if p.AllowedModels == nil {
			p.AllowedModels = []string{}
		}
		modelsJSON, _ := json.Marshal(p.AllowedModels)
		secretConfigured := strings.TrimSpace(p.APIKey) != ""
		id := newUUID()
		err := db.QueryRowContext(
			r.Context(),
			`INSERT INTO platform.ai_provider_configs (id, workspace_id, provider_code, enabled, secret_configured, allowed_models, updated_by)
			 VALUES ($1,$2,$3,$4,$5,$6,$7)
			 ON CONFLICT (workspace_id, provider_code)
			 DO UPDATE SET enabled = EXCLUDED.enabled, secret_configured = (platform.ai_provider_configs.secret_configured OR EXCLUDED.secret_configured), allowed_models = EXCLUDED.allowed_models, updated_by = EXCLUDED.updated_by, updated_at = now()
			 RETURNING id::text`,
			id, workspaceID, p.ProviderCode, p.Enabled, secretConfigured, string(modelsJSON), subject,
		).Scan(&id)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id": id, "providerCode": p.ProviderCode, "enabled": p.Enabled,
			"hasSecret": secretConfigured, "allowedModels": p.AllowedModels,
		})
	})

	// UC-172: Listar provedores sem retornar chaves
	mux.HandleFunc("GET /internal/ai/providers", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "AI_PROVIDER_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_PROVIDER_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, provider_code, enabled, secret_configured, allowed_models FROM platform.ai_provider_configs WHERE workspace_id = $1 ORDER BY provider_code ASC", workspaceID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, code string
			var enabled, hasSecret bool
			var modelsRaw []byte
			if rows.Scan(&id, &code, &enabled, &hasSecret, &modelsRaw) == nil {
				items = append(items, map[string]any{"id": id, "providerCode": code, "enabled": enabled, "hasSecret": hasSecret, "allowedModels": json.RawMessage(modelsRaw)})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-173: Selecionar modelo por habilidade (rejeita modelo/provedor não autorizado)
	mux.HandleFunc("POST /internal/ai/skills/model-selection", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SkillName    string `json:"skillName"`
			ProviderCode string `json:"providerCode"`
			ModelName    string `json:"modelName"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid model selection", Status: 400, Code: "AI_MODEL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.SkillName = strings.TrimSpace(p.SkillName)
		p.ProviderCode = strings.ToLower(strings.TrimSpace(p.ProviderCode))
		p.ModelName = strings.TrimSpace(p.ModelName)
		if p.SkillName == "" || p.ProviderCode == "" || p.ModelName == "" {
			writeProblem(w, 400, problem{Title: "Invalid model selection fields", Status: 400, Code: "AI_MODEL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_MODEL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var enabled bool
		var modelsRaw []byte
		err := db.QueryRowContext(r.Context(), "SELECT enabled, allowed_models FROM platform.ai_provider_configs WHERE workspace_id = $1 AND provider_code = $2", workspaceID, p.ProviderCode).Scan(&enabled, &modelsRaw)
		if err != nil || !enabled {
			writeProblem(w, 403, problem{Title: "Provider not enabled", Status: 403, Code: "AI_MODEL_NOT_AUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		var allowed []string
		_ = json.Unmarshal(modelsRaw, &allowed)
		modelOK := false
		for _, m := range allowed {
			if m == p.ModelName {
				modelOK = true
				break
			}
		}
		if !modelOK {
			writeProblem(w, 403, problem{Title: "Model not in allowed list", Status: 403, Code: "AI_MODEL_NOT_AUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		_, _ = db.ExecContext(
			r.Context(),
			`INSERT INTO platform.ai_skill_policies (id, workspace_id, skill_name, provider_code, model_name, updated_by)
			 VALUES ($1,$2,$3,$4,$5,$6)
			 ON CONFLICT (workspace_id, skill_name) DO UPDATE SET provider_code = EXCLUDED.provider_code, model_name = EXCLUDED.model_name, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			id, workspaceID, p.SkillName, p.ProviderCode, p.ModelName, subject,
		)
		writeJSON(w, 200, map[string]any{"skillName": p.SkillName, "providerCode": p.ProviderCode, "modelName": p.ModelName})
	})

	// UC-174: Versionar prompts de skills
	mux.HandleFunc("POST /internal/ai/prompts", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SkillName    string `json:"skillName"`
			VersionTag   string `json:"versionTag"`
			TemplateText string `json:"templateText"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid prompt version", Status: 400, Code: "AI_PROMPT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_PROMPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.ai_prompt_versions (id, workspace_id, skill_name, version_tag, template_text, created_by) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text",
			id, workspaceID, strings.TrimSpace(p.SkillName), strings.TrimSpace(p.VersionTag), strings.TrimSpace(p.TemplateText), subject,
		).Scan(&id)
		if err != nil {
			writeProblem(w, 409, problem{Title: "Prompt version conflict", Status: 409, Code: "AI_PROMPT_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "skillName": strings.TrimSpace(p.SkillName), "versionTag": strings.TrimSpace(p.VersionTag)})
	})

	// UC-175: Configurar e reservar orçamento de IA atomicamente
	mux.HandleFunc("POST /internal/ai/budget/config", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			LimitCents int64 `json:"limitCents"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || p.LimitCents < 0 {
			writeProblem(w, 400, problem{Title: "Invalid budget config", Status: 400, Code: "AI_BUDGET_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_BUDGET_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(
			r.Context(),
			"INSERT INTO platform.ai_budgets (workspace_id, limit_cents) VALUES ($1,$2) ON CONFLICT (workspace_id) DO UPDATE SET limit_cents = EXCLUDED.limit_cents, updated_at = now()",
			workspaceID, p.LimitCents,
		)
		writeJSON(w, 200, map[string]any{"workspaceId": workspaceID, "limitCents": p.LimitCents})
	})

	mux.HandleFunc("POST /internal/ai/budget/reserve", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			AmountCents int64 `json:"amountCents"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || p.AmountCents <= 0 {
			writeProblem(w, 400, problem{Title: "Invalid reservation amount", Status: 400, Code: "AI_BUDGET_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_BUDGET_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var limitCents, reservedCents, spentCents int64
		err := db.QueryRowContext(
			r.Context(),
			`UPDATE platform.ai_budgets
			 SET reserved_cents = reserved_cents + $2, updated_at = now()
			 WHERE workspace_id = $1 AND (reserved_cents + spent_cents + $2) <= limit_cents
			 RETURNING limit_cents, reserved_cents, spent_cents`,
			workspaceID, p.AmountCents,
		).Scan(&limitCents, &reservedCents, &spentCents)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "AI budget exceeded", Status: 409, Code: "AI_BUDGET_EXCEEDED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"reserved": true, "limitCents": limitCents, "reservedCents": reservedCents, "spentCents": spentCents})
	})

	// UC-176: Registrar consumo de IA (idempotente; sinaliza custo desconhecido)
	mux.HandleFunc("POST /internal/ai/usage/record", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			IdempotencyKey string `json:"idempotencyKey"`
			JobID          string `json:"jobId"`
			ProviderCode   string `json:"providerCode"`
			ModelName      string `json:"modelName"`
			PromptVersion  string `json:"promptVersion"`
			TokensIn       int    `json:"tokensIn"`
			TokensOut      int    `json:"tokensOut"`
			CostCents      *int   `json:"costCents"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || strings.TrimSpace(p.IdempotencyKey) == "" {
			writeProblem(w, 400, problem{Title: "Invalid usage record", Status: 400, Code: "AI_USAGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_USAGE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var existingID string
		var existingUnknown bool
		if db.QueryRowContext(r.Context(), "SELECT id::text, cost_unknown FROM platform.ai_usage_ledger WHERE workspace_id = $1 AND idempotency_key = $2", workspaceID, strings.TrimSpace(p.IdempotencyKey)).Scan(&existingID, &existingUnknown) == nil {
			writeJSON(w, 201, map[string]any{"id": existingID, "deduplicated": true, "costUnknown": existingUnknown})
			return
		}
		costUnknown := p.CostCents == nil
		var costArg any = nil
		if p.CostCents != nil {
			costArg = *p.CostCents
		}
		var jobArg any = nil
		if uuidPattern.MatchString(strings.TrimSpace(p.JobID)) {
			jobArg = strings.TrimSpace(p.JobID)
		}
		id := newUUID()
		_, err := db.ExecContext(
			r.Context(),
			`INSERT INTO platform.ai_usage_ledger (id, workspace_id, idempotency_key, job_id, provider_code, model_name, prompt_version, tokens_in, tokens_out, cost_cents, cost_unknown)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			id, workspaceID, strings.TrimSpace(p.IdempotencyKey), jobArg, strings.TrimSpace(p.ProviderCode), strings.TrimSpace(p.ModelName), strings.TrimSpace(p.PromptVersion), p.TokensIn, p.TokensOut, costArg, costUnknown,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		if p.CostCents != nil && *p.CostCents > 0 {
			_, _ = db.ExecContext(r.Context(), "UPDATE platform.ai_budgets SET spent_cents = spent_cents + $2 WHERE workspace_id = $1", workspaceID, *p.CostCents)
		}
		writeJSON(w, 201, map[string]any{"id": id, "deduplicated": false, "costUnknown": costUnknown})
	})

	// UC-177: Executar fallback autorizado (provedor proibido nunca recebe texto)
	mux.HandleFunc("POST /internal/ai/execute-fallback", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Candidates []string `json:"candidates"`
			PromptText string   `json:"promptText"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || len(p.Candidates) == 0 {
			writeProblem(w, 400, problem{Title: "Invalid fallback request", Status: 400, Code: "AI_FALLBACK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_FALLBACK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(r.Context(), "SELECT provider_code, enabled FROM platform.ai_provider_configs WHERE workspace_id = $1", workspaceID)
		enabledMap := map[string]bool{"mock": true}
		if rows != nil {
			for rows.Next() {
				var code string
				var en bool
				if rows.Scan(&code, &en) == nil {
					enabledMap[code] = en
				}
			}
			rows.Close()
		}
		blocked := make([]string, 0)
		chosen := ""
		for _, c := range p.Candidates {
			code := strings.ToLower(strings.TrimSpace(c))
			if enabledMap[code] {
				chosen = code
				break
			}
			blocked = append(blocked, code)
		}
		if chosen == "" {
			writeProblem(w, 403, problem{Title: "No authorized provider available", Status: 403, Code: "AI_PROVIDER_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"executedProvider": chosen, "blockedProviders": blocked, "output": "[mock] executed via " + chosen})
	})

	// UC-178 & UC-179: Criar/listar/cancelar/completar jobs de IA
	mux.HandleFunc("POST /internal/ai/jobs", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SkillName         string `json:"skillName"`
			PromptVersion     string `json:"promptVersion"`
			IncurredCostCents int    `json:"incurredCostCents"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || strings.TrimSpace(p.SkillName) == "" {
			writeProblem(w, 400, problem{Title: "Invalid AI job", Status: 400, Code: "AI_JOB_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_JOB_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.ai_jobs (id, workspace_id, created_by, skill_name, prompt_version, status, incurred_cost_cents) VALUES ($1,$2,$3,$4,$5,'RUNNING',$6) RETURNING created_at",
			id, workspaceID, subject, strings.TrimSpace(p.SkillName), strings.TrimSpace(p.PromptVersion), p.IncurredCostCents,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "skillName": strings.TrimSpace(p.SkillName), "promptVersion": strings.TrimSpace(p.PromptVersion),
			"status": "RUNNING", "incurredCostCents": p.IncurredCostCents, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	mux.HandleFunc("GET /internal/ai/jobs", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "AI_JOB_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_JOB_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, skill_name, prompt_version, status, incurred_cost_cents, created_at FROM platform.ai_jobs WHERE workspace_id = $1 AND created_by = $2 ORDER BY created_at DESC", workspaceID, subject)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, sk, pv, st string
			var cost int
			var createdAt time.Time
			if rows.Scan(&id, &sk, &pv, &st, &cost, &createdAt) == nil {
				items = append(items, map[string]any{"id": id, "skillName": sk, "promptVersion": pv, "status": st, "incurredCostCents": cost, "createdAt": createdAt.UTC().Format(time.RFC3339)})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	mux.HandleFunc("POST /internal/ai/jobs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		jobID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(jobID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "AI_JOB_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_JOB_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var cost int
		var cancelledAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.ai_jobs SET status = 'CANCELLED', cancelled_at = now() WHERE id = $1 AND workspace_id = $2 RETURNING incurred_cost_cents, cancelled_at",
			jobID, workspaceID,
		).Scan(&cost, &cancelledAt)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Job not found", Status: 404, Code: "AI_JOB_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": jobID, "status": "CANCELLED", "incurredCostCents": cost, "cancelledAt": cancelledAt.UTC().Format(time.RFC3339)})
	})

	mux.HandleFunc("POST /internal/ai/jobs/{id}/complete", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		jobID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Result json.RawMessage `json:"result"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p)
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(jobID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "AI_JOB_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_JOB_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var status string
		err := db.QueryRowContext(r.Context(), "SELECT status FROM platform.ai_jobs WHERE id = $1 AND workspace_id = $2", jobID, workspaceID).Scan(&status)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Job not found", Status: 404, Code: "AI_JOB_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if status == "CANCELLED" {
			writeProblem(w, 409, problem{Title: "Cancelled job cannot apply late result", Status: 409, Code: "AI_JOB_CANCELLED", CorrelationID: correlationID(r)})
			return
		}
		if len(p.Result) == 0 {
			p.Result = json.RawMessage(`{}`)
		}
		_, _ = db.ExecContext(r.Context(), "UPDATE platform.ai_jobs SET status = 'COMPLETED', result_json = $3 WHERE id = $1 AND workspace_id = $2", jobID, workspaceID, string(p.Result))
		writeJSON(w, 200, map[string]any{"id": jobID, "status": "COMPLETED"})
	})

	// UC-180: Interpretar intenção literária (entrada ambígua pede esclarecimento)
	mux.HandleFunc("POST /internal/ai/intent/interpret", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Query string `json:"query"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || strings.TrimSpace(p.Query) == "" {
			writeProblem(w, 400, problem{Title: "Invalid intent query", Status: 400, Code: "INTENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "INTENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		words := strings.Fields(strings.ToLower(strings.TrimSpace(p.Query)))
		if len(words) < 4 {
			writeJSON(w, 200, map[string]any{"intent": "AMBIGUOUS", "needsClarification": true, "clarificationQuestion": "Qual personagem, obra ou capítulo você deseja consultar?"})
			return
		}
		writeJSON(w, 200, map[string]any{"intent": "KNOWLEDGE_LOOKUP", "needsClarification": false})
	})

	// UC-181: Planejar consulta de conhecimento (plano inválido é rejeitado antes de executar)
	mux.HandleFunc("POST /internal/ai/query-plan", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Intent   string   `json:"intent"`
			Branches []string `json:"branches"`
			WorkID   string   `json:"workId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid query plan", Status: 400, Code: "QUERY_PLAN_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "QUERY_PLAN_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if len(p.Branches) == 0 || strings.TrimSpace(p.Intent) == "" {
			writeProblem(w, 400, problem{Title: "Empty plan or intent", Status: 400, Code: "QUERY_PLAN_INVALID", CorrelationID: correlationID(r)})
			return
		}
		for _, b := range p.Branches {
			ub := strings.ToUpper(strings.TrimSpace(b))
			if ub != "FTS" && ub != "SIMILARITY" && ub != "STRUCTURED" && ub != "RELATIONS" {
				writeProblem(w, 400, problem{Title: "Unsupported query plan branch", Status: 400, Code: "QUERY_PLAN_INVALID", CorrelationID: correlationID(r)})
				return
			}
		}
		if strings.TrimSpace(p.WorkID) != "" && (!uuidPattern.MatchString(p.WorkID) || !authorizeScope(r.Context(), db, workspaceID, subject, role, "WORK", p.WorkID, false)) {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"valid": true, "intent": p.Intent, "branches": p.Branches})
	})

	// UC-182: Criar conversa de assistência (privada por usuário e workspace)
	mux.HandleFunc("POST /internal/ai/conversations", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Title  string `json:"title"`
			WorkID string `json:"workId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || strings.TrimSpace(p.Title) == "" {
			writeProblem(w, 400, problem{Title: "Invalid conversation", Status: 400, Code: "CONVERSATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONVERSATION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var workArg any = nil
		if strings.TrimSpace(p.WorkID) != "" {
			if !uuidPattern.MatchString(p.WorkID) || !authorizeScope(r.Context(), db, workspaceID, subject, role, "WORK", p.WorkID, false) {
				writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			workArg = p.WorkID
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.ai_conversations (id, workspace_id, owner_subject, work_id, title) VALUES ($1,$2,$3,$4,$5) RETURNING created_at",
			id, workspaceID, subject, workArg, strings.TrimSpace(p.Title),
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "workspaceId": workspaceID, "ownerSubject": subject, "title": strings.TrimSpace(p.Title), "createdAt": createdAt.UTC().Format(time.RFC3339)})
	})

	mux.HandleFunc("GET /internal/ai/conversations", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CONVERSATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, title, created_at FROM platform.ai_conversations WHERE workspace_id = $1 AND owner_subject = $2 AND deleted_at IS NULL ORDER BY created_at DESC", workspaceID, subject)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, title string
			var createdAt time.Time
			if rows.Scan(&id, &title, &createdAt) == nil {
				items = append(items, map[string]any{"id": id, "title": title, "createdAt": createdAt.UTC().Format(time.RFC3339)})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	mux.HandleFunc("GET /internal/ai/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		convID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(convID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CONVERSATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var title, owner string
		var createdAt time.Time
		err := db.QueryRowContext(r.Context(), "SELECT title, owner_subject, created_at FROM platform.ai_conversations WHERE id = $1 AND workspace_id = $2 AND deleted_at IS NULL", convID, workspaceID).Scan(&title, &owner, &createdAt)
		if err == sql.ErrNoRows || owner != subject {
			writeProblem(w, 404, problem{Title: "Conversation not found", Status: 404, Code: "CONVERSATION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": convID, "workspaceId": workspaceID, "ownerSubject": owner, "title": title, "createdAt": createdAt.UTC().Format(time.RFC3339)})
	})

	// UC-185: Excluir conversa
	mux.HandleFunc("DELETE /internal/ai/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		convID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(convID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CONVERSATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		res, err := db.ExecContext(r.Context(), "UPDATE platform.ai_conversations SET deleted_at = now() WHERE id = $1 AND workspace_id = $2 AND owner_subject = $3 AND deleted_at IS NULL", convID, workspaceID, subject)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			writeProblem(w, 404, problem{Title: "Conversation not found", Status: 404, Code: "CONVERSATION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": convID, "deleted": true})
	})

	// UC-183: Responder consulta literária (mock com evidência; ausência de fonte é indicada)
	mux.HandleFunc("POST /internal/ai/conversations/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		convID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Content string `json:"content"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(convID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || strings.TrimSpace(p.Content) == "" {
			writeProblem(w, 400, problem{Title: "Invalid message", Status: 400, Code: "MESSAGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var owner string
		if db.QueryRowContext(r.Context(), "SELECT owner_subject FROM platform.ai_conversations WHERE id = $1 AND workspace_id = $2 AND deleted_at IS NULL", convID, workspaceID).Scan(&owner) != nil || owner != subject {
			writeProblem(w, 404, problem{Title: "Conversation not found", Status: 404, Code: "CONVERSATION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.ai_conversation_messages (id, workspace_id, conversation_id, role, content, citations_json, has_source) VALUES ($1,$2,$3,'USER',$4,'[]'::jsonb,false)", newUUID(), workspaceID, convID, strings.TrimSpace(p.Content))

		rows, err := db.QueryContext(
			r.Context(),
			`SELECT id::text, source_kind, source_id::text, chunk_text
			 FROM platform.content_chunks
			 WHERE workspace_id = $1 AND invalidated_at IS NULL AND chunk_text ILIKE '%' || $2 || '%'
			 LIMIT 3`,
			workspaceID, strings.TrimSpace(p.Content),
		)
		citations := make([]map[string]any, 0)
		if err == nil {
			for rows.Next() {
				var cid, sk, sid, txt string
				if rows.Scan(&cid, &sk, &sid, &txt) == nil {
					citations = append(citations, map[string]any{"chunkId": cid, "sourceKind": sk, "sourceId": sid, "excerpt": txt})
				}
			}
			rows.Close()
		}
		hasSource := len(citations) > 0
		reply := "Nenhuma fonte autorizada encontrada para esta consulta."
		if hasSource {
			reply = "[mock] Evidência encontrada na fonte indexada."
		}
		citJSON, _ := json.Marshal(citations)
		replyID := newUUID()
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.ai_conversation_messages (id, workspace_id, conversation_id, role, content, citations_json, has_source) VALUES ($1,$2,$3,'ASSISTANT',$4,$5,$6)", replyID, workspaceID, convID, reply, string(citJSON), hasSource)
		writeJSON(w, 201, map[string]any{"id": replyID, "role": "ASSISTANT", "content": reply, "hasSource": hasSource, "citations": citations})
	})

	// UC-184: Consultar histórico de conversa (fonte revogada/invalidada não é reexposta)
	mux.HandleFunc("GET /internal/ai/conversations/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		convID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(convID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "MESSAGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var owner string
		if db.QueryRowContext(r.Context(), "SELECT owner_subject FROM platform.ai_conversations WHERE id = $1 AND workspace_id = $2 AND deleted_at IS NULL", convID, workspaceID).Scan(&owner) != nil || owner != subject {
			writeProblem(w, 404, problem{Title: "Conversation not found", Status: 404, Code: "CONVERSATION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, role, content, citations_json, has_source, created_at FROM platform.ai_conversation_messages WHERE workspace_id = $1 AND conversation_id = $2 ORDER BY created_at ASC", workspaceID, convID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, roleName, content string
			var citRaw []byte
			var hasSource bool
			var createdAt time.Time
			if rows.Scan(&id, &roleName, &content, &citRaw, &hasSource, &createdAt) == nil {
				var cits []map[string]any
				_ = json.Unmarshal(citRaw, &cits)
				activeCits := make([]map[string]any, 0, len(cits))
				for _, c := range cits {
					cid, _ := c["chunkId"].(string)
					if uuidPattern.MatchString(cid) {
						var active bool
						_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.content_chunks WHERE id = $1 AND workspace_id = $2 AND invalidated_at IS NULL)", cid, workspaceID).Scan(&active)
						if active {
							activeCits = append(activeCits, c)
						}
					}
				}
				items = append(items, map[string]any{
					"id": id, "role": roleName, "content": content,
					"hasSource": len(activeCits) > 0, "citations": activeCits, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})
}
