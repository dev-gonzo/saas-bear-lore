package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

type reviewMatch struct {
	ID           string   `json:"id"`
	Message      string   `json:"message"`
	ShortMessage string   `json:"shortMessage"`
	Offset       int      `json:"offset"`
	Length       int      `json:"length"`
	MatchedText  string   `json:"matchedText"`
	Replacements []string `json:"replacements"`
	RuleID       string   `json:"ruleId"`
	RuleCategory string   `json:"ruleCategory"`
	Category     string   `json:"category"`
	Paragraph    int      `json:"paragraph,omitempty"`
}

func registerReviewRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	ltClient := &http.Client{Timeout: 25 * time.Second}

	mux.HandleFunc("POST /internal/works/{id}/review/check", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, workID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Text     string `json:"text"`
			Language string `json:"language"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 131072)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid review request", Status: 400, Code: "REVIEW_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Review forbidden", Status: 403, Code: "REVIEW_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if _, allowed, err := loadAuthorizedWork(r.Context(), db, workID, workspaceID, subject, role, false); err != nil || !allowed {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		lang := strings.TrimSpace(p.Language)
		if lang == "" {
			lang = "pt-BR"
		}
		if strings.TrimSpace(p.Text) == "" {
			writeJSON(w, 200, map[string]any{"available": true, "language": lang, "matches": []reviewMatch{}})
			return
		}

		ltURL := strings.TrimRight(os.Getenv("LANGUAGETOOL_URL"), "/")
		if ltURL == "" {
			writeJSON(w, 200, map[string]any{"available": false, "language": lang, "matches": []reviewMatch{}})
			return
		}
		form := url.Values{}
		form.Set("language", lang)
		form.Set("text", p.Text)
		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, ltURL+"/v2/check", strings.NewReader(form.Encode()))
		if err != nil {
			writeJSON(w, 200, map[string]any{"available": false, "language": lang, "matches": []reviewMatch{}})
			return
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := ltClient.Do(req)
		if err != nil {
			writeJSON(w, 200, map[string]any{"available": false, "language": lang, "matches": []reviewMatch{}})
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			writeJSON(w, 200, map[string]any{"available": false, "language": lang, "matches": []reviewMatch{}})
			return
		}

		var ltResp struct {
			Matches []struct {
				Message      string `json:"message"`
				ShortMessage string `json:"shortMessage"`
				Offset       int    `json:"offset"`
				Length       int    `json:"length"`
				Replacements []struct {
					Value string `json:"value"`
				} `json:"replacements"`
				Rule struct {
					ID        string `json:"id"`
					IssueType string `json:"issueType"`
					Category  struct {
						ID   string `json:"id"`
						Name string `json:"name"`
					} `json:"category"`
				} `json:"rule"`
			} `json:"matches"`
		}
		if json.NewDecoder(resp.Body).Decode(&ltResp) != nil {
			writeJSON(w, 200, map[string]any{"available": false, "language": lang, "matches": []reviewMatch{}})
			return
		}

		knownTerms := loadKnownReviewTerms(r.Context(), db, subject, workspaceID, workID)
		disabledRules := loadDisabledRules(r.Context(), db, subject, workID)
		textUTF16 := utf16.Encode([]rune(p.Text))

		matches := make([]reviewMatch, 0, len(ltResp.Matches))
		for idx, m := range ltResp.Matches {
			if disabledRules[m.Rule.ID] {
				continue
			}
			matchedText := sliceUTF16(textUTF16, m.Offset, m.Length)
			category := classifyIssueType(m.Rule.IssueType, m.Rule.Category.ID)
			if category == "spell" && isKnownTerm(knownTerms, matchedText) {
				continue
			}
			reps := make([]string, 0, min(5, len(m.Replacements)))
			for _, rep := range m.Replacements {
				if len(reps) >= 5 {
					break
				}
				if rep.Value != "" {
					reps = append(reps, rep.Value)
				}
			}
			matches = append(matches, reviewMatch{
				ID:           m.Rule.ID + ":" + url.QueryEscape(matchedText) + ":" + string(rune('0'+idx%10)) + ":" + itoa(m.Offset),
				Message:      m.Message,
				ShortMessage: m.ShortMessage,
				Offset:       m.Offset,
				Length:       m.Length,
				MatchedText:  matchedText,
				Replacements: reps,
				RuleID:       m.Rule.ID,
				RuleCategory: m.Rule.Category.Name,
				Category:     category,
			})
		}
		writeJSON(w, 200, map[string]any{"available": true, "language": lang, "matches": matches})
	})

	mux.HandleFunc("POST /internal/works/{id}/review/style-check", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, workID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Text     string `json:"text"`
			Language string `json:"language"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 300000)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid style review request", Status: 400, Code: "REVIEW_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if len([]rune(p.Text)) > 60000 || strings.TrimSpace(p.Text) == "" {
			writeProblem(w, 400, problem{Title: "Style review text must contain 1 to 60000 characters", Status: 400, Code: "REVIEW_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Review forbidden", Status: 403, Code: "REVIEW_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if _, allowed, err := loadAuthorizedWork(r.Context(), db, workID, workspaceID, subject, role, false); err != nil || !allowed {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		lang := strings.TrimSpace(p.Language)
		if lang == "" {
			lang = "pt-BR"
		}
		var aiResult struct {
			Model    string           `json:"model"`
			Report   map[string]any   `json:"report"`
			Patterns []map[string]any `json:"patterns"`
			Findings []struct {
				Paragraph int    `json:"paragraph"`
				Excerpt   string `json:"excerpt"`
				Problem   string `json:"problem"`
				Diagnosis string `json:"diagnosis"`
				Why       string `json:"why"`
				Priority  string `json:"priority"`
				Kind      string `json:"kind"`
			} `json:"findings"`
			Suggestions []struct {
				Paragraph  int    `json:"paragraph"`
				Excerpt    string `json:"excerpt"`
				Problem    string `json:"problem"`
				Diagnosis  string `json:"diagnosis"`
				Why        string `json:"why"`
				Strategy   string `json:"strategy"`
				ProposalA  string `json:"proposalA"`
				ProposalB  string `json:"proposalB"`
				Priority   string `json:"priority"`
				Confidence string `json:"confidence"`
				Kind       string `json:"kind"`
			} `json:"suggestions"`
		}
		if err := callAIEngineJSONWithTimeout(r.Context(), "/internal/review/style-check", map[string]any{"text": p.Text, "language": lang}, &aiResult, 570*time.Second); err != nil {
			var upstream aiEngineResponseError
			if errors.As(err, &upstream) {
				status := upstream.StatusCode
				if status < 400 || status > 599 {
					status = 503
				}
				var envelope struct {
					Detail string `json:"detail"`
				}
				title := "A análise de estilo não foi concluída. Verifique a configuração de Revisão assistida."
				if json.Unmarshal(upstream.Body, &envelope) == nil && strings.TrimSpace(envelope.Detail) != "" {
					title = strings.TrimSpace(envelope.Detail)
				}
				code := "AI_STYLE_REVIEW_UNAVAILABLE"
				if status == 502 {
					code = "AI_STYLE_REVIEW_INVALID_RESPONSE"
				}
				writeProblem(w, status, problem{Title: title, Status: status, Code: code, CorrelationID: correlationID(r)})
				return
			}
			writeProblem(w, 503, problem{Title: "A análise de estilo não respondeu dentro do limite de tempo. Tente novamente com um capítulo menor ou outro modelo.", Status: 503, Code: "AI_STYLE_REVIEW_TIMEOUT", CorrelationID: correlationID(r)})
			return
		}
		disabledRules := loadDisabledRules(r.Context(), db, subject, workID)
		textUTF16 := utf16.Encode([]rune(p.Text))
		paragraphs := strings.Split(p.Text, "\n\n")
		matches := make([]reviewMatch, 0, len(aiResult.Findings)+len(aiResult.Suggestions))
		suggestionKeys := make(map[string]bool, len(aiResult.Suggestions))
		for _, suggestion := range aiResult.Suggestions {
			excerpt := strings.TrimSpace(suggestion.Excerpt)
			replacement := strings.TrimSpace(suggestion.ProposalA)
			if replacement == "" {
				replacement = strings.TrimSpace(suggestion.ProposalB)
			}
			if excerpt != "" && replacement != "" && suggestion.Paragraph > 0 {
				suggestionKeys[itoa(suggestion.Paragraph)+"\x00"+excerpt] = true
			}
		}
		for index, finding := range aiResult.Findings {
			excerpt := strings.TrimSpace(finding.Excerpt)
			if excerpt == "" || finding.Paragraph < 1 || finding.Paragraph > len(paragraphs) {
				continue
			}
			if suggestionKeys[itoa(finding.Paragraph)+"\x00"+excerpt] {
				continue
			}
			paragraphOffset := strings.Index(paragraphs[finding.Paragraph-1], excerpt)
			if paragraphOffset < 0 {
				continue
			}
			byteOffset := paragraphOffset
			for paragraphIndex := 0; paragraphIndex < finding.Paragraph-1; paragraphIndex++ {
				byteOffset += len(paragraphs[paragraphIndex]) + 2
			}
			offset := len(utf16.Encode([]rune(p.Text[:byteOffset])))
			length := len(utf16.Encode([]rune(excerpt)))
			kind := strings.ToLower(strings.TrimSpace(finding.Kind))
			if kind == "" {
				kind = "finding"
			}
			ruleID := "AI_STYLE:" + kind + "_finding"
			if disabledRules[ruleID] {
				continue
			}
			priority := strings.TrimSpace(finding.Priority)
			message := strings.TrimSpace(finding.Problem)
			if strings.TrimSpace(finding.Diagnosis) != "" {
				message += " — " + strings.TrimSpace(finding.Diagnosis)
			}
			if strings.TrimSpace(finding.Why) != "" {
				message += "\nPor que observar: " + strings.TrimSpace(finding.Why)
			}
			message += "\nPrioridade: " + priority
			matches = append(matches, reviewMatch{
				ID: "AI_STYLE:" + kind + ":finding:" + itoa(index) + ":" + itoa(offset), Message: message,
				ShortMessage: "Achado de estilo", Offset: offset, Length: length,
				MatchedText: sliceUTF16(textUTF16, offset, length), RuleID: ruleID,
				RuleCategory: "Revisão assistida por IA", Category: "style", Paragraph: finding.Paragraph,
			})
		}
		for index, suggestion := range aiResult.Suggestions {
			excerpt := strings.TrimSpace(suggestion.Excerpt)
			replacement := strings.TrimSpace(suggestion.ProposalA)
			if replacement == "" {
				replacement = strings.TrimSpace(suggestion.ProposalB)
			}
			kind := strings.ToLower(strings.TrimSpace(suggestion.Kind))
			if kind == "" {
				kind = "style"
			}
			ruleID := "AI_STYLE:" + kind
			if excerpt == "" || replacement == "" || replacement == excerpt || strings.TrimSpace(suggestion.Diagnosis) == "" || suggestion.Paragraph < 1 || suggestion.Paragraph > len(paragraphs) || disabledRules[ruleID] {
				continue
			}
			byteOffset := 0
			for paragraphIndex := 0; paragraphIndex < suggestion.Paragraph-1; paragraphIndex++ {
				byteOffset += len(paragraphs[paragraphIndex]) + 2
			}
			paragraphOffset := strings.Index(paragraphs[suggestion.Paragraph-1], excerpt)
			if paragraphOffset < 0 {
				continue
			}
			byteOffset += paragraphOffset
			offset := len(utf16.Encode([]rune(p.Text[:byteOffset])))
			length := len(utf16.Encode([]rune(excerpt)))
			matched := sliceUTF16(textUTF16, offset, length)
			matches = append(matches, reviewMatch{
				ID:           "AI_STYLE:" + itoa(index) + ":" + itoa(offset),
				Message:      strings.TrimSpace(suggestion.Problem) + " — " + strings.TrimSpace(suggestion.Diagnosis) + "\nPor que revisar: " + strings.TrimSpace(suggestion.Why) + "\nEstratégia: " + strings.TrimSpace(suggestion.Strategy) + "\nPrioridade: " + strings.TrimSpace(suggestion.Priority) + " · Confiança: " + strings.TrimSpace(suggestion.Confidence),
				ShortMessage: "Sugestão de estilo",
				Offset:       offset,
				Length:       length,
				MatchedText:  matched,
				Replacements: reviewReplacementOptions(suggestion.ProposalA, suggestion.ProposalB),
				RuleID:       ruleID,
				RuleCategory: "Revisão assistida por IA",
				Category:     "style",
				Paragraph:    suggestion.Paragraph,
			})
		}
		writeJSON(w, 200, map[string]any{"available": true, "language": lang, "model": aiResult.Model, "report": aiResult.Report, "patterns": aiResult.Patterns, "matches": matches})
	})

	// Personal dictionary
	mux.HandleFunc("GET /internal/review/dictionaries/personal", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		if subject == "" {
			writeProblem(w, 400, problem{Title: "Invalid dictionary request", Status: 400, Code: "DICTIONARY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text,term,created_at FROM platform.personal_dictionary_terms WHERE subject=$1 ORDER BY created_at DESC", subject)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "DICTIONARY_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, term string
			var createdAt time.Time
			if rows.Scan(&id, &term, &createdAt) == nil {
				items = append(items, map[string]any{"id": id, "term": term, "createdAt": createdAt.UTC().Format(time.RFC3339)})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	mux.HandleFunc("POST /internal/review/dictionaries/personal", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		var p struct {
			Term string `json:"term"`
		}
		if subject == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid term", Status: 400, Code: "DICTIONARY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		term := strings.TrimSpace(p.Term)
		if term == "" || len([]rune(term)) > 120 {
			writeProblem(w, 400, problem{Title: "Invalid term", Status: 400, Code: "DICTIONARY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		norm := strings.ToLower(term)
		var outID, outTerm string
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.personal_dictionary_terms (id, subject, term, normalized_term) VALUES ($1,$2,$3,$4) ON CONFLICT (subject, normalized_term) DO UPDATE SET term=EXCLUDED.term RETURNING id::text,term",
			id, subject, term, norm,
		).Scan(&outID, &outTerm)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "DICTIONARY_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": outID, "term": outTerm})
	})

	mux.HandleFunc("DELETE /internal/review/dictionaries/personal/{termId}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, termID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), r.PathValue("termId")
		if subject == "" || !uuidPattern.MatchString(termID) {
			writeProblem(w, 400, problem{Title: "Invalid term", Status: 400, Code: "DICTIONARY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		res, err := db.ExecContext(r.Context(), "DELETE FROM platform.personal_dictionary_terms WHERE id=$1 AND subject=$2", termID, subject)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "DICTIONARY_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			writeProblem(w, 404, problem{Title: "Not found", Status: 404, Code: "DICTIONARY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		w.WriteHeader(204)
	})

	// Work dictionary
	mux.HandleFunc("GET /internal/works/{id}/review/dictionary", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, workID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "DICTIONARY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if _, allowed, err := loadAuthorizedWork(r.Context(), db, workID, workspaceID, subject, role, false); err != nil || !allowed {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text,term,created_at FROM platform.work_dictionary_terms WHERE work_id=$1 AND workspace_id=$2 ORDER BY created_at DESC", workID, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "DICTIONARY_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, term string
			var createdAt time.Time
			if rows.Scan(&id, &term, &createdAt) == nil {
				items = append(items, map[string]any{"id": id, "term": term, "createdAt": createdAt.UTC().Format(time.RFC3339)})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	mux.HandleFunc("POST /internal/works/{id}/review/dictionary", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, workID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Term string `json:"term"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid term", Status: 400, Code: "DICTIONARY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		term := strings.TrimSpace(p.Term)
		if term == "" || len([]rune(term)) > 120 {
			writeProblem(w, 400, problem{Title: "Invalid term", Status: 400, Code: "DICTIONARY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if _, allowed, err := loadAuthorizedWork(r.Context(), db, workID, workspaceID, subject, role, true); err != nil || !allowed {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		norm := strings.ToLower(term)
		var outID, outTerm string
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.work_dictionary_terms (id, workspace_id, work_id, term, normalized_term, created_by) VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (work_id, normalized_term) DO UPDATE SET term=EXCLUDED.term RETURNING id::text,term",
			id, workspaceID, workID, term, norm, subject,
		).Scan(&outID, &outTerm)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "DICTIONARY_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": outID, "term": outTerm})
	})

	mux.HandleFunc("DELETE /internal/works/{id}/review/dictionary/{termId}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, workID, termID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id"), r.PathValue("termId")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || !uuidPattern.MatchString(termID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "DICTIONARY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if _, allowed, err := loadAuthorizedWork(r.Context(), db, workID, workspaceID, subject, role, true); err != nil || !allowed {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		res, err := db.ExecContext(r.Context(), "DELETE FROM platform.work_dictionary_terms WHERE id=$1 AND work_id=$2 AND workspace_id=$3", termID, workID, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "DICTIONARY_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			writeProblem(w, 404, problem{Title: "Not found", Status: 404, Code: "DICTIONARY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		w.WriteHeader(204)
	})

	// Review preferences
	mux.HandleFunc("GET /internal/works/{id}/review/preferences", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, workID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "PREFERENCES_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var lang string
		var autoReview bool
		var rawRules []byte
		err := db.QueryRowContext(r.Context(), "SELECT language,auto_review,disabled_rules FROM platform.review_preferences WHERE subject=$1 AND work_id=$2", subject, workID).Scan(&lang, &autoReview, &rawRules)
		if err == sql.ErrNoRows {
			writeJSON(w, 200, map[string]any{"language": "pt-BR", "autoReview": true, "disabledRules": []string{}})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "PREFERENCES_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"language": lang, "autoReview": autoReview, "disabledRules": decodeAuthors(rawRules)})
	})

	mux.HandleFunc("PUT /internal/works/{id}/review/preferences", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, workID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Language      string   `json:"language"`
			AutoReview    bool     `json:"autoReview"`
			DisabledRules []string `json:"disabledRules"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid preferences", Status: 400, Code: "PREFERENCES_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		lang := strings.TrimSpace(p.Language)
		if lang == "" {
			lang = "pt-BR"
		}
		rules := make([]string, 0, len(p.DisabledRules))
		for _, rule := range p.DisabledRules {
			if t := strings.TrimSpace(rule); t != "" {
				rules = append(rules, t)
			}
		}
		rulesJSON, _ := json.Marshal(rules)
		_, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.review_preferences (subject, work_id, workspace_id, language, auto_review, disabled_rules) VALUES ($1,$2,$3,$4,$5,$6::jsonb) ON CONFLICT (subject, work_id) DO UPDATE SET language=EXCLUDED.language, auto_review=EXCLUDED.auto_review, disabled_rules=EXCLUDED.disabled_rules, updated_at=now()",
			subject, workID, workspaceID, lang, p.AutoReview, string(rulesJSON),
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "PREFERENCES_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"language": lang, "autoReview": p.AutoReview, "disabledRules": rules})
	})

	// Full manuscript review jobs
	mux.HandleFunc("POST /internal/works/{id}/review/jobs", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, workID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Language string `json:"language"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&p)
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REVIEW_JOB_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if _, allowed, err := loadAuthorizedWork(r.Context(), db, workID, workspaceID, subject, role, false); err != nil || !allowed {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID string
		if db.QueryRowContext(r.Context(), "SELECT id::text FROM platform.manuscripts WHERE work_id=$1 AND workspace_id=$2", workID, workspaceID).Scan(&manuscriptID) != nil {
			writeProblem(w, 404, problem{Title: "Manuscript not found", Status: 404, Code: "MANUSCRIPT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var totalChapters int
		_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND section_type='CHAPTER' AND archived_at IS NULL", manuscriptID, workspaceID).Scan(&totalChapters)
		lang := strings.TrimSpace(p.Language)
		if lang == "" {
			lang = "pt-BR"
		}
		jobID := newUUID()
		_, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.manuscript_review_jobs (id, workspace_id, work_id, manuscript_id, subject, language, status, total_chapters) VALUES ($1,$2,$3,$4,$5,$6,'QUEUED',$7)",
			jobID, workspaceID, workID, manuscriptID, subject, lang, totalChapters,
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "REVIEW_JOB_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id":                jobID,
			"workId":            workID,
			"workspaceId":       workspaceID,
			"language":          lang,
			"status":            "QUEUED",
			"totalChapters":     totalChapters,
			"processedChapters": 0,
			"results":           []any{},
		})
	})

	mux.HandleFunc("GET /internal/works/{id}/review/jobs/{jobId}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, workID, jobID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id"), r.PathValue("jobId")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || !uuidPattern.MatchString(jobID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REVIEW_JOB_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var status, lang, errMsg string
		var total, processed int
		var rawResults []byte
		err := db.QueryRowContext(
			r.Context(),
			"SELECT status,language,total_chapters,processed_chapters,results_json,error_message FROM platform.manuscript_review_jobs WHERE id=$1 AND work_id=$2 AND workspace_id=$3",
			jobID, workID, workspaceID,
		).Scan(&status, &lang, &total, &processed, &rawResults, &errMsg)
		if err != nil {
			writeProblem(w, 404, problem{Title: "Not found", Status: 404, Code: "REVIEW_JOB_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id":                jobID,
			"workId":            workID,
			"language":          lang,
			"status":            status,
			"totalChapters":     total,
			"processedChapters": processed,
			"results":           json.RawMessage(rawResults),
			"errorMessage":      errMsg,
		})
	})

	mux.HandleFunc("POST /internal/works/{id}/review/jobs/{jobId}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		workspaceID, workID, jobID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id"), r.PathValue("jobId")
		if !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || !uuidPattern.MatchString(jobID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "REVIEW_JOB_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		_, err := db.ExecContext(
			r.Context(),
			"UPDATE platform.manuscript_review_jobs SET status='CANCELLED', updated_at=now() WHERE id=$1 AND work_id=$2 AND workspace_id=$3 AND status IN ('QUEUED','RUNNING')",
			jobID, workID, workspaceID,
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "REVIEW_JOB_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": jobID, "status": "CANCELLED"})
	})

	mux.HandleFunc("GET /internal/review/jobs/{jobId}/chapters", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		jobID := r.PathValue("jobId")
		if !uuidPattern.MatchString(jobID) {
			http.Error(w, "bad request", 400)
			return
		}
		var manuscriptID, workspaceID, status string
		err := db.QueryRowContext(r.Context(), "SELECT manuscript_id::text,workspace_id::text,status FROM platform.manuscript_review_jobs WHERE id=$1", jobID).Scan(&manuscriptID, &workspaceID, &status)
		if err != nil {
			http.Error(w, "not found", 404)
			return
		}
		rows, err := db.QueryContext(
			r.Context(),
			"SELECT id::text,title,plain_text FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND section_type='CHAPTER' AND archived_at IS NULL ORDER BY position ASC, created_at ASC",
			manuscriptID, workspaceID,
		)
		if err != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		defer rows.Close()
		chapters := make([]map[string]any, 0)
		for rows.Next() {
			var id, title, plainText string
			if rows.Scan(&id, &title, &plainText) == nil {
				chapters = append(chapters, map[string]any{"id": id, "title": title, "plainText": plainText})
			}
		}
		writeJSON(w, 200, map[string]any{"status": status, "chapters": chapters})
	})

	mux.HandleFunc("POST /internal/review/jobs/{jobId}/progress", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		jobID := r.PathValue("jobId")
		var p struct {
			Status            string          `json:"status"`
			ProcessedChapters int             `json:"processedChapters"`
			Results           json.RawMessage `json:"results"`
			ErrorMessage      string          `json:"errorMessage"`
		}
		if !uuidPattern.MatchString(jobID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024*1024)).Decode(&p) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		if p.Results == nil {
			p.Results = json.RawMessage("[]")
		}
		_, err := db.ExecContext(
			r.Context(),
			"UPDATE platform.manuscript_review_jobs SET status=CASE WHEN status='CANCELLED' THEN 'CANCELLED' ELSE $1 END, processed_chapters=$2, results_json=$3::jsonb, error_message=$4, updated_at=now() WHERE id=$5",
			p.Status, p.ProcessedChapters, string(p.Results), p.ErrorMessage, jobID,
		)
		if err != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
}

func loadKnownReviewTerms(ctx context.Context, db *sql.DB, subject, workspaceID, workID string) map[string]bool {
	terms := make(map[string]bool)
	add := func(s string) {
		for _, word := range strings.Fields(strings.ToLower(strings.TrimSpace(s))) {
			cleaned := strings.Trim(word, ".,;:!?\"'()[]{}—-")
			if cleaned != "" {
				terms[cleaned] = true
			}
		}
		if full := strings.ToLower(strings.TrimSpace(s)); full != "" {
			terms[full] = true
		}
	}

	if rows, err := db.QueryContext(ctx, "SELECT normalized_term FROM platform.personal_dictionary_terms WHERE subject=$1", subject); err == nil {
		defer rows.Close()
		for rows.Next() {
			var t string
			if rows.Scan(&t) == nil {
				add(t)
			}
		}
	}
	if rows, err := db.QueryContext(ctx, "SELECT normalized_term FROM platform.work_dictionary_terms WHERE work_id=$1 AND workspace_id=$2", workID, workspaceID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var t string
			if rows.Scan(&t) == nil {
				add(t)
			}
		}
	}
	if rows, err := db.QueryContext(ctx, "SELECT name FROM platform.entities WHERE workspace_id=$1 AND (scope_type IN ('WORKSPACE', 'UNIVERSE') OR (scope_type='WORK' AND scope_id=$2)) AND archived_at IS NULL", workspaceID, workID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var t string
			if rows.Scan(&t) == nil {
				add(t)
			}
		}
	}
	if rows, err := db.QueryContext(ctx, "SELECT a.alias_text FROM platform.entity_aliases a JOIN platform.entities e ON e.id=a.entity_id WHERE a.workspace_id=$1 AND (e.scope_type IN ('WORKSPACE', 'UNIVERSE') OR (e.scope_type='WORK' AND e.scope_id=$2)) AND e.archived_at IS NULL", workspaceID, workID); err == nil {
		defer rows.Close()
		for rows.Next() {
			var t string
			if rows.Scan(&t) == nil {
				add(t)
			}
		}
	}
	return terms
}

func loadDisabledRules(ctx context.Context, db *sql.DB, subject, workID string) map[string]bool {
	disabled := make(map[string]bool)
	var raw []byte
	if db.QueryRowContext(ctx, "SELECT disabled_rules FROM platform.review_preferences WHERE subject=$1 AND work_id=$2", subject, workID).Scan(&raw) == nil {
		for _, r := range decodeAuthors(raw) {
			disabled[r] = true
		}
	}
	return disabled
}

func isKnownTerm(terms map[string]bool, matched string) bool {
	norm := strings.ToLower(strings.TrimSpace(matched))
	if norm == "" {
		return false
	}
	return terms[norm]
}

func classifyIssueType(issueType, catID string) string {
	it := strings.ToLower(issueType)
	cid := strings.ToLower(catID)
	if it == "misspelling" || strings.Contains(cid, "typo") || strings.Contains(cid, "spell") {
		return "spell"
	}
	if it == "style" || it == "locale-violation" || strings.Contains(cid, "style") || strings.Contains(cid, "redundan") {
		return "style"
	}
	return "grammar"
}

func reviewReplacementOptions(first, second string) []string {
	options := make([]string, 0, 2)
	for _, candidate := range []string{strings.TrimSpace(first), strings.TrimSpace(second)} {
		if candidate == "" || (len(options) > 0 && options[0] == candidate) {
			continue
		}
		options = append(options, candidate)
	}
	return options
}

func sliceUTF16(u []uint16, offset, length int) string {
	if offset < 0 || length <= 0 || offset >= len(u) {
		return ""
	}
	end := offset + length
	if end > len(u) {
		end = len(u)
	}
	return string(utf16.Decode(u[offset:end]))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
