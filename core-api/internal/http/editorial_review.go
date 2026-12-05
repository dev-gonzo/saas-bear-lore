package http

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

func registerEditorialReviewRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-227: Cadastrar e consultar diretrizes autorais (escopo isolado)
	mux.HandleFunc("POST /internal/editorial/guidelines", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ScopeType string `json:"scopeType"`
			ScopeID   string `json:"scopeId"`
			Title     string `json:"title"`
			RuleText  string `json:"ruleText"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || strings.TrimSpace(p.Title) == "" {
			writeProblem(w, 400, problem{Title: "Invalid guideline", Status: 400, Code: "EDITORIAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.ScopeType = strings.ToUpper(strings.TrimSpace(p.ScopeType))
		if p.ScopeType == "" {
			p.ScopeType = "WORKSPACE"
			p.ScopeID = workspaceID
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EDITORIAL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if !authorizeScope(r.Context(), db, workspaceID, subject, role, p.ScopeType, p.ScopeID, true) {
			writeProblem(w, 403, problem{Title: "Scope forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		if _, err := db.ExecContext(r.Context(), "INSERT INTO platform.authorial_guidelines (id, workspace_id, scope_type, scope_id, title, rule_text, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7)", id, workspaceID, p.ScopeType, p.ScopeID, strings.TrimSpace(p.Title), strings.TrimSpace(p.RuleText), subject); err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "scopeType": p.ScopeType, "scopeId": p.ScopeID, "title": strings.TrimSpace(p.Title), "ruleText": strings.TrimSpace(p.RuleText)})
	})

	mux.HandleFunc("GET /internal/editorial/guidelines", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EDITORIAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EDITORIAL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		scopeType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("scopeType")))
		scopeID := strings.TrimSpace(r.URL.Query().Get("scopeId"))
		query := "SELECT id::text, scope_type, scope_id::text, title, rule_text FROM platform.authorial_guidelines WHERE workspace_id = $1"
		args := []any{workspaceID}
		if scopeType != "" && uuidPattern.MatchString(scopeID) {
			args = append(args, scopeType, scopeID)
			query += " AND scope_type = $2 AND scope_id = $3"
		}
		rows, _ := db.QueryContext(r.Context(), query+" ORDER BY created_at ASC", args...)
		items := make([]map[string]any, 0)
		if rows != nil {
			for rows.Next() {
				var id, st, sid, title, rt string
				if rows.Scan(&id, &st, &sid, &title, &rt) == nil {
					items = append(items, map[string]any{"id": id, "scopeType": st, "scopeId": sid, "title": title, "ruleText": rt})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-228: Cadastrar e consultar vocabulário autoral por escopo
	mux.HandleFunc("POST /internal/editorial/vocabulary", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ScopeType string `json:"scopeType"`
			ScopeID   string `json:"scopeId"`
			Term      string `json:"term"`
			Note      string `json:"note"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || strings.TrimSpace(p.Term) == "" {
			writeProblem(w, 400, problem{Title: "Invalid vocabulary term", Status: 400, Code: "EDITORIAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.ScopeType = strings.ToUpper(strings.TrimSpace(p.ScopeType))
		if p.ScopeType == "" {
			p.ScopeType = "WORKSPACE"
			p.ScopeID = workspaceID
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EDITORIAL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if !authorizeScope(r.Context(), db, workspaceID, subject, role, p.ScopeType, p.ScopeID, true) {
			writeProblem(w, 403, problem{Title: "Scope forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.authorial_vocabulary (id, workspace_id, scope_type, scope_id, term, note, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7)", id, workspaceID, p.ScopeType, p.ScopeID, strings.TrimSpace(p.Term), strings.TrimSpace(p.Note), subject)
		writeJSON(w, 201, map[string]any{"id": id, "scopeType": p.ScopeType, "scopeId": p.ScopeID, "term": strings.TrimSpace(p.Term)})
	})

	mux.HandleFunc("GET /internal/editorial/vocabulary", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EDITORIAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EDITORIAL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		scopeType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("scopeType")))
		scopeID := strings.TrimSpace(r.URL.Query().Get("scopeId"))
		query := "SELECT id::text, scope_type, scope_id::text, term, note FROM platform.authorial_vocabulary WHERE workspace_id = $1"
		args := []any{workspaceID}
		if scopeType != "" && uuidPattern.MatchString(scopeID) {
			args = append(args, scopeType, scopeID)
			query += " AND scope_type = $2 AND scope_id = $3"
		}
		rows, _ := db.QueryContext(r.Context(), query+" ORDER BY created_at ASC", args...)
		items := make([]map[string]any, 0)
		if rows != nil {
			for rows.Next() {
				var id, st, sid, term, note string
				if rows.Scan(&id, &st, &sid, &term, &note) == nil {
					items = append(items, map[string]any{"id": id, "scopeType": st, "scopeId": sid, "term": term, "note": note})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-229..236: Solicitar revisão/análise editorial (sem alterar o texto original)
	mux.HandleFunc("POST /internal/editorial/reviews", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SectionID  string `json:"sectionId"`
			ReviewKind string `json:"reviewKind"`
			Excerpt    string `json:"excerpt"`
			WorkID     string `json:"workId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil || !uuidPattern.MatchString(p.SectionID) {
			writeProblem(w, 400, problem{Title: "Invalid review request", Status: 400, Code: "EDITORIAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.ReviewKind = strings.ToUpper(strings.TrimSpace(p.ReviewKind))
		if p.ReviewKind == "" {
			p.ReviewKind = "GRAMMAR"
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EDITORIAL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var curRev int
		if db.QueryRowContext(r.Context(), "SELECT current_revision_number FROM platform.manuscript_sections WHERE id = $1 AND workspace_id = $2", p.SectionID, workspaceID).Scan(&curRev) != nil {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if curRev == 0 {
			curRev = 1
		}
		excerpt := strings.TrimSpace(p.Excerpt)
		if excerpt == "" {
			_ = db.QueryRowContext(r.Context(), "SELECT plain_text FROM platform.manuscript_revisions WHERE section_id = $1 AND workspace_id = $2 ORDER BY revision_number DESC LIMIT 1", p.SectionID, workspaceID).Scan(&excerpt)
		}
		if excerpt == "" {
			excerpt = "Trecho sintético da cena."
		}

		// Respect authorial vocabulary for the work/workspace (UC-228, UC-231)
		vocabTerms := make([]string, 0)
		vRows, _ := db.QueryContext(r.Context(), "SELECT term FROM platform.authorial_vocabulary WHERE workspace_id = $1", workspaceID)
		if vRows != nil {
			for vRows.Next() {
				var t string
				if vRows.Scan(&t) == nil {
					vocabTerms = append(vocabTerms, t)
				}
			}
			vRows.Close()
		}

		reviewID := newUUID()
		summary := map[string]any{"reviewKind": p.ReviewKind, "originalModified": false, "respectedVocabulary": vocabTerms}
		sumJSON, _ := json.Marshal(summary)
		if _, err := db.ExecContext(r.Context(), "INSERT INTO platform.editorial_reviews (id, workspace_id, section_id, revision_number, review_kind, summary_json, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7)", reviewID, workspaceID, p.SectionID, curRev, p.ReviewKind, string(sumJSON), subject); err != nil {
			writeProblem(w, 400, problem{Title: "Unsupported review kind", Status: 400, Code: "EDITORIAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}

		// Deterministic mock editorial suggestion (separates observation from suggestion, labels interpretation)
		obs := "Observação sobre trecho citado: " + excerpt
		prop := strings.ReplaceAll(excerpt, "teh", "the")
		if prop == excerpt {
			prop = excerpt + " [ajuste pontual]"
		}
		rat := "Ajuste pontual preservando vocabulário autoral."
		isInterp := p.ReviewKind == "PACING" || p.ReviewKind == "STRUCTURE" || p.ReviewKind == "CRITICAL_READING"
		sugID := newUUID()
		_, _ = db.ExecContext(
			r.Context(),
			"INSERT INTO platform.editorial_suggestions (id, workspace_id, review_id, section_id, base_revision_number, category, observation, original_excerpt, proposed_text, rationale, is_interpretation) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)",
			sugID, workspaceID, reviewID, p.SectionID, curRev, p.ReviewKind, obs, excerpt, prop, rat, isInterp,
		)
		writeJSON(w, 201, map[string]any{
			"id": reviewID, "sectionId": p.SectionID, "revisionNumber": curRev, "reviewKind": p.ReviewKind,
			"originalModified": false, "suggestionId": sugID, "observation": obs, "proposedText": prop,
			"rationale": rat, "isInterpretation": isInterp,
		})
	})

	// UC-237: Consultar sugestões editoriais (sinaliza obsoletas se seção avançou de revisão)
	mux.HandleFunc("GET /internal/editorial/suggestions", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EDITORIAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EDITORIAL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(
			r.Context(),
			`SELECT s.id::text, s.section_id::text, s.base_revision_number, ms.current_revision_number, s.category, s.observation, s.original_excerpt, s.proposed_text, COALESCE(s.edited_text,''), s.rationale, s.is_interpretation, s.status
			 FROM platform.editorial_suggestions s
			 JOIN platform.manuscript_sections ms ON ms.id = s.section_id
			 WHERE s.workspace_id = $1 AND s.status = 'PENDING'
			 ORDER BY s.created_at DESC`,
			workspaceID,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, secID, cat, obs, orig, prop, edited, rat, st string
			var baseRev, curRev int
			var isInterp bool
			if rows.Scan(&id, &secID, &baseRev, &curRev, &cat, &obs, &orig, &prop, &edited, &rat, &isInterp, &st) == nil {
				items = append(items, map[string]any{
					"id": id, "sectionId": secID, "baseRevisionNumber": baseRev, "currentRevisionNumber": curRev,
					"obsolete": curRev > baseRev, "category": cat, "observation": obs,
					"originalExcerpt": orig, "proposedText": prop, "editedText": edited,
					"rationale": rat, "isInterpretation": isInterp, "status": st,
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-238: Aceitar sugestão editorial (conflito retorna 409; cria nova revisão)
	mux.HandleFunc("POST /internal/editorial/suggestions/{id}/accept", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sugID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			ExpectedVersion int `json:"expectedVersion"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p)
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sugID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EDITORIAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EDITORIAL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var secID, propText, status string
		var editedText sql.NullString
		if db.QueryRowContext(r.Context(), "SELECT section_id::text, proposed_text, edited_text, status FROM platform.editorial_suggestions WHERE id = $1 AND workspace_id = $2", sugID, workspaceID).Scan(&secID, &propText, &editedText, &status) != nil {
			writeProblem(w, 404, problem{Title: "Suggestion not found", Status: 404, Code: "SUGGESTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var msID string
		var secVer, curRev int
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text, version, current_revision_number FROM platform.manuscript_sections WHERE id = $1 AND workspace_id = $2", secID, workspaceID).Scan(&msID, &secVer, &curRev) != nil {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if p.ExpectedVersion > 0 && secVer != p.ExpectedVersion {
			writeProblem(w, 409, problem{Title: "Section version conflict", Status: 409, Code: "VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		finalText := propText
		if editedText.Valid && strings.TrimSpace(editedText.String) != "" {
			finalText = editedText.String
		}
		newRev := curRev + 1
		wc := len(strings.Fields(finalText))
		contentJSON, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": finalText}}}}})
		sum := sha256.Sum256([]byte(finalText))
		_, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.manuscript_revisions (id, workspace_id, manuscript_id, section_id, revision_number, content_json, plain_text, content_hash, word_count, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)",
			newUUID(), workspaceID, msID, secID, newRev, string(contentJSON), finalText, hex.EncodeToString(sum[:]), wc, subject,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Revision creation failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(r.Context(), "UPDATE platform.manuscript_sections SET version = version + 1, current_revision_number = $3, word_count = $4, updated_at = now() WHERE id = $1 AND workspace_id = $2", secID, workspaceID, newRev, wc)
		_, _ = db.ExecContext(r.Context(), "UPDATE platform.editorial_suggestions SET status = 'ACCEPTED', applied_revision_number = $3 WHERE id = $1 AND workspace_id = $2", sugID, workspaceID, newRev)
		writeJSON(w, 200, map[string]any{"id": sugID, "status": "ACCEPTED", "appliedRevisionNumber": newRev, "wordCount": wc})
	})

	// UC-239: Editar sugestão antes de aplicar (original e alternativa permanecem rastreáveis)
	mux.HandleFunc("PATCH /internal/editorial/suggestions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sugID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			EditedText string `json:"editedText"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sugID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil || strings.TrimSpace(p.EditedText) == "" {
			writeProblem(w, 400, problem{Title: "Invalid edit", Status: 400, Code: "EDITORIAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EDITORIAL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var origProp string
		err := db.QueryRowContext(r.Context(), "UPDATE platform.editorial_suggestions SET edited_text = $3 WHERE id = $1 AND workspace_id = $2 RETURNING proposed_text", sugID, workspaceID, strings.TrimSpace(p.EditedText)).Scan(&origProp)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Suggestion not found", Status: 404, Code: "SUGGESTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": sugID, "originalProposedText": origProp, "editedText": strings.TrimSpace(p.EditedText)})
	})

	// UC-240: Rejeitar sugestão editorial (sai da fila ativa)
	mux.HandleFunc("POST /internal/editorial/suggestions/{id}/reject", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sugID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sugID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EDITORIAL_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EDITORIAL_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		res, _ := db.ExecContext(r.Context(), "UPDATE platform.editorial_suggestions SET status = 'REJECTED' WHERE id = $1 AND workspace_id = $2", sugID, workspaceID)
		if n, _ := res.RowsAffected(); n == 0 {
			writeProblem(w, 404, problem{Title: "Suggestion not found", Status: 404, Code: "SUGGESTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": sugID, "status": "REJECTED"})
	})
}
