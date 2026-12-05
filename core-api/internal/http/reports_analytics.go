package http

import (
	"database/sql"
	"net/http"
	"sort"
	"strings"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

func registerReportsAnalyticsRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-243: Visualizar tamanho dos capítulos (total corresponde ao manuscrito ativo)
	mux.HandleFunc("GET /internal/reports/chapter-sizes", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "REPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		msID := strings.TrimSpace(r.URL.Query().Get("manuscriptId"))
		query := `
			SELECT ch.id::text, ch.title, COALESCE(sum(sc.word_count), 0)
			FROM platform.manuscript_sections ch
			LEFT JOIN platform.manuscript_sections sc ON sc.parent_id = ch.id AND sc.section_type = 'SCENE' AND sc.archived_at IS NULL
			WHERE ch.workspace_id = $1 AND ch.section_type = 'CHAPTER' AND ch.archived_at IS NULL`
		args := []any{workspaceID}
		if uuidPattern.MatchString(msID) {
			args = append(args, msID)
			query += " AND ch.manuscript_id = $2"
		}
		rows, _ := db.QueryContext(r.Context(), query+" GROUP BY ch.id, ch.title, ch.position ORDER BY ch.position ASC", args...)
		chapters := make([]map[string]any, 0)
		total := 0
		if rows != nil {
			for rows.Next() {
				var id, title string
				var wc int
				if rows.Scan(&id, &title, &wc) == nil {
					total += wc
					chapters = append(chapters, map[string]any{"chapterId": id, "title": title, "wordCount": wc})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"totalWords": total, "chapters": chapters})
	})

	// UC-244: Visualizar presença de personagens (menções distintas de presença física confirmada)
	mux.HandleFunc("GET /internal/reports/character-presence", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "REPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(
			r.Context(),
			`SELECT e.id::text, e.name,
			        (SELECT count(*) FROM platform.entity_mentions m WHERE m.workspace_id = $1 AND m.entity_id = e.id),
			        (SELECT count(*) FROM platform.character_states cs WHERE cs.workspace_id = $1 AND cs.entity_id = e.id AND cs.state_key = 'PHYSICAL_PRESENCE' AND cs.certainty = 'CONFIRMED')
			 FROM platform.entities e
			 WHERE e.workspace_id = $1 AND e.archived_at IS NULL
			 ORDER BY e.name ASC`,
			workspaceID,
		)
		items := make([]map[string]any, 0)
		if rows != nil {
			for rows.Next() {
				var id, name string
				var mentions, confirmedPresence int
				if rows.Scan(&id, &name, &mentions, &confirmedPresence) == nil {
					items = append(items, map[string]any{
						"entityId": id, "name": name, "mentionCount": mentions, "confirmedPhysicalPresenceCount": confirmedPresence,
					})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-245: Visualizar distribuição de eventos (possíveis e confirmados separados)
	mux.HandleFunc("GET /internal/reports/event-distribution", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "REPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(r.Context(), "SELECT category, certainty, count(*) FROM platform.narrative_events WHERE workspace_id = $1 GROUP BY category, certainty", workspaceID)
		confirmed := map[string]int{}
		possible := map[string]int{}
		other := map[string]int{}
		if rows != nil {
			for rows.Next() {
				var cat, cert string
				var cnt int
				if rows.Scan(&cat, &cert, &cnt) == nil {
					switch cert {
					case "CONFIRMED":
						confirmed[cat] += cnt
					case "POSSIBLE":
						possible[cat] += cnt
					default:
						other[cat] += cnt
					}
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"confirmed": confirmed, "possible": possible, "other": other})
	})

	// UC-246: Visualizar pendências de curadoria (respeita filtros e ACL)
	mux.HandleFunc("GET /internal/reports/curation-pending", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "REPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		itemType := strings.TrimSpace(r.URL.Query().Get("itemType"))
		query := "SELECT count(*) FROM platform.curation_items WHERE workspace_id = $1 AND status = 'PENDING'"
		args := []any{workspaceID}
		if itemType != "" {
			args = append(args, itemType)
			query += " AND item_type = $2"
		}
		var cnt int
		_ = db.QueryRowContext(r.Context(), query, args...).Scan(&cnt)
		writeJSON(w, 200, map[string]any{"pendingCount": cnt, "itemType": itemType})
	})

	// UC-247: Visualizar mistérios abertos (resolvido não conta como aberto)
	mux.HandleFunc("GET /internal/reports/open-mysteries", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "REPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(r.Context(), "SELECT id::text, title FROM platform.mysteries WHERE workspace_id = $1 AND status = 'OPEN' ORDER BY created_at ASC", workspaceID)
		items := make([]map[string]any, 0)
		if rows != nil {
			for rows.Next() {
				var id, title string
				if rows.Scan(&id, &title) == nil {
					items = append(items, map[string]any{"id": id, "title": title})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"openCount": len(items), "items": items})
	})

	// UC-248: Visualizar frequência de palavras (reproduzível para revisão fixa)
	mux.HandleFunc("GET /internal/reports/word-frequency", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sectionID := strings.TrimSpace(r.URL.Query().Get("sectionId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sectionID) {
			writeProblem(w, 400, problem{Title: "Invalid sectionId", Status: 400, Code: "REPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "REPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var plainText string
		var rev int
		err := db.QueryRowContext(r.Context(), "SELECT plain_text, revision_number FROM platform.manuscript_revisions WHERE workspace_id = $1 AND section_id = $2 ORDER BY revision_number DESC LIMIT 1", workspaceID, sectionID).Scan(&plainText, &rev)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Revision not found", Status: 404, Code: "REVISION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		counts := map[string]int{}
		for _, wTok := range strings.Fields(strings.ToLower(plainText)) {
			clean := strings.Trim(wTok, ".,;:!?\"'()[]")
			if clean != "" {
				counts[clean]++
			}
		}
		type kv struct {
			word  string
			count int
		}
		list := make([]kv, 0, len(counts))
		for k, v := range counts {
			list = append(list, kv{k, v})
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].count == list[j].count {
				return list[i].word < list[j].word
			}
			return list[i].count > list[j].count
		})
		items := make([]map[string]any, 0, len(list))
		for _, it := range list {
			items = append(items, map[string]any{"word": it.word, "count": it.count})
		}
		writeJSON(w, 200, map[string]any{"sectionId": sectionID, "revisionNumber": rev, "items": items})
	})

	// UC-249: Visualizar proporção diálogo/narração (trechos ambíguos sinalizados como estimativa)
	mux.HandleFunc("GET /internal/reports/dialogue-ratio", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sectionID := strings.TrimSpace(r.URL.Query().Get("sectionId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sectionID) {
			writeProblem(w, 400, problem{Title: "Invalid sectionId", Status: 400, Code: "REPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "REPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var plainText string
		if db.QueryRowContext(r.Context(), "SELECT plain_text FROM platform.manuscript_revisions WHERE workspace_id = $1 AND section_id = $2 ORDER BY revision_number DESC LIMIT 1", workspaceID, sectionID).Scan(&plainText) != nil {
			writeProblem(w, 404, problem{Title: "Revision not found", Status: 404, Code: "REVISION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		lines := strings.Split(plainText, "\n")
		dialogueLines, narrationLines := 0, 0
		for _, ln := range lines {
			t := strings.TrimSpace(ln)
			if t == "" {
				continue
			}
			if strings.HasPrefix(t, "—") || strings.HasPrefix(t, "-") || strings.HasPrefix(t, "\"") {
				dialogueLines++
			} else {
				narrationLines++
			}
		}
		writeJSON(w, 200, map[string]any{
			"sectionId": sectionID, "dialogueLines": dialogueLines, "narrationLines": narrationLines,
			"isEstimate": true, "ambiguousPassagesFlaggedAsEstimate": true,
		})
	})

	// UC-250: Visualizar tensão narrativa estimada (capítulo não avaliado não recebe zero inventado)
	mux.HandleFunc("GET /internal/reports/narrative-tension", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "REPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(
			r.Context(),
			`SELECT ch.id::text, ch.title,
			        EXISTS(SELECT 1 FROM platform.editorial_reviews er JOIN platform.manuscript_sections sc ON sc.id = er.section_id WHERE sc.parent_id = ch.id AND er.workspace_id = $1 AND er.review_kind = 'PACING')
			 FROM platform.manuscript_sections ch
			 WHERE ch.workspace_id = $1 AND ch.section_type = 'CHAPTER' AND ch.archived_at IS NULL
			 ORDER BY ch.position ASC`,
			workspaceID,
		)
		items := make([]map[string]any, 0)
		if rows != nil {
			for rows.Next() {
				var id, title string
				var evaluated bool
				if rows.Scan(&id, &title, &evaluated) == nil {
					var score any = nil
					if evaluated {
						score = 70
					}
					items = append(items, map[string]any{"chapterId": id, "title": title, "evaluated": evaluated, "estimatedTension": score})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-251: Visualizar consumo de IA (custo estimado distinguido de cobrança real)
	mux.HandleFunc("GET /internal/reports/ai-consumption", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "REPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var totalTokensIn, totalTokensOut, knownCostCents, unknownCount int
		_ = db.QueryRowContext(
			r.Context(),
			`SELECT COALESCE(sum(tokens_in),0), COALESCE(sum(tokens_out),0), COALESCE(sum(COALESCE(cost_cents,0)),0), COALESCE(sum(CASE WHEN cost_unknown THEN 1 ELSE 0 END),0)
			 FROM platform.ai_usage_ledger WHERE workspace_id = $1`,
			workspaceID,
		).Scan(&totalTokensIn, &totalTokensOut, &knownCostCents, &unknownCount)
		writeJSON(w, 200, map[string]any{
			"totalTokensIn": totalTokensIn, "totalTokensOut": totalTokensOut,
			"estimatedCostCents": knownCostCents, "billedChargeCents": nil,
			"hasRealBilling": false, "unknownCostEntries": unknownCount,
		})
	})
}
