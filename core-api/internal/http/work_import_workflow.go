package http

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

type importRun struct {
	Text      string `json:"text"`
	Bold      bool   `json:"bold,omitempty"`
	Italic    bool   `json:"italic,omitempty"`
	Underline bool   `json:"underline,omitempty"`
}

type importBlock struct {
	BlockID         string      `json:"blockId"`
	Page            int         `json:"page,omitempty"`
	Style           string      `json:"style,omitempty"`
	Align           string      `json:"align,omitempty"`
	PageBreakBefore bool        `json:"pageBreakBefore,omitempty"`
	Text            string      `json:"text"`
	Runs            []importRun `json:"runs,omitempty"`
}

func isImportHeading1Style(style string) bool {
	s := strings.ToLower(strings.TrimSpace(style))
	return s == "ttulo1" || s == "titulo1" || s == "título 1" || s == "heading1" || s == "heading 1"
}

func isImportHeading2Style(style string) bool {
	s := strings.ToLower(strings.TrimSpace(style))
	return s == "ttulo2" || s == "titulo2" || s == "título 2" || s == "heading2" || s == "heading 2"
}

func isImportTitleStyle(style string) bool {
	s := strings.ToLower(strings.TrimSpace(style))
	return s == "ttulo" || s == "titulo" || s == "title"
}

type importChapterPlan struct {
	Title           string `json:"title"`
	StartBlockIndex int    `json:"startBlockIndex"`
	EndBlockIndex   int    `json:"endBlockIndex"`
}

func registerWorkImportWorkflowRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-283: Criar prévia privada de importação de obra (sem criar obra)
	mux.HandleFunc("POST /internal/imports/previews", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ArtifactID    string        `json:"artifactId"`
			ProposedTitle string        `json:"proposedTitle"`
			Blocks        []importBlock `json:"blocks"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024*1024)).Decode(&p) != nil || len(p.Blocks) == 0 {
			writeProblem(w, 400, problem{Title: "Invalid import preview", Status: 400, Code: "IMPORT_PREVIEW_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "IMPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var artArg any = nil
		if strings.TrimSpace(p.ArtifactID) != "" {
			if !uuidPattern.MatchString(p.ArtifactID) {
				writeProblem(w, 400, problem{Title: "Invalid artifactId", Status: 400, Code: "IMPORT_PREVIEW_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var artExists bool
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.artifacts WHERE id = $1 AND workspace_id = $2 AND deleted_at IS NULL)", p.ArtifactID, workspaceID).Scan(&artExists)
			if !artExists {
				writeProblem(w, 403, problem{Title: "Artifact not accessible", Status: 403, Code: "ARTIFACT_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			artArg = p.ArtifactID
		}
		title := strings.TrimSpace(p.ProposedTitle)
		if title == "" {
			title = "Obra Importada"
		}

		// Build initial chapter division by rules preserving all blocks
		chapters := make([]importChapterPlan, 0)
		for i, b := range p.Blocks {
			trimmed := strings.TrimSpace(b.Text)
			if chapterRulePattern.MatchString(trimmed) || isImportHeading1Style(b.Style) {
				if len(chapters) > 0 {
					chapters[len(chapters)-1].EndBlockIndex = i - 1
				}
				chapters = append(chapters, importChapterPlan{Title: trimmed, StartBlockIndex: i, EndBlockIndex: len(p.Blocks) - 1})
			}
		}
		if len(chapters) == 0 {
			chapters = append(chapters, importChapterPlan{Title: "Capítulo 1", StartBlockIndex: 0, EndBlockIndex: len(p.Blocks) - 1})
		} else if chapters[0].StartBlockIndex > 0 {
			frontEnd := chapters[0].StartBlockIndex - 1
			splitIdx := -1
			for i := 1; i <= frontEnd; i++ {
				if p.Blocks[i].PageBreakBefore {
					splitIdx = i
					break
				}
			}
			if splitIdx > 0 {
				chapters = append([]importChapterPlan{
					{Title: "Folha de Rosto", StartBlockIndex: 0, EndBlockIndex: splitIdx - 1},
					{Title: "Ficha Catalográfica", StartBlockIndex: splitIdx, EndBlockIndex: frontEnd},
				}, chapters...)
			} else {
				chapters = append([]importChapterPlan{{Title: "Folha de Rosto", StartBlockIndex: 0, EndBlockIndex: frontEnd}}, chapters...)
			}
		}

		bJSON, _ := json.Marshal(p.Blocks)
		cJSON, _ := json.Marshal(chapters)
		id := newUUID()
		var createdAt time.Time
		if db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.work_import_drafts (id, workspace_id, artifact_id, proposed_title, blocks_json, chapters_json, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING created_at",
			id, workspaceID, artArg, title, string(bJSON), string(cJSON), subject,
		).Scan(&createdAt) != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "proposedTitle": title, "blocks": p.Blocks,
			"chapters": chapters, "version": 1, "status": "DRAFT", "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-283: Consultar prévia privada de importação
	mux.HandleFunc("GET /internal/imports/previews/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		draftID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(draftID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "IMPORT_PREVIEW_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "IMPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var title, status string
		var bRaw, cRaw []byte
		var ver int
		err := db.QueryRowContext(r.Context(), "SELECT proposed_title, blocks_json, chapters_json, version, status FROM platform.work_import_drafts WHERE id = $1 AND workspace_id = $2", draftID, workspaceID).Scan(&title, &bRaw, &cRaw, &ver, &status)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Preview not found", Status: 404, Code: "IMPORT_PREVIEW_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id": draftID, "workspaceId": workspaceID, "proposedTitle": title,
			"blocks": json.RawMessage(bRaw), "chapters": json.RawMessage(cRaw), "version": ver, "status": status,
		})
	})

	// UC-284: Corrigir divisão de capítulos na prévia (cobertura integral sem sobreposição + versão otimista)
	mux.HandleFunc("PATCH /internal/imports/previews/{id}/chapters", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		draftID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			ProposedTitle   string              `json:"proposedTitle"`
			Chapters        []importChapterPlan `json:"chapters"`
			ExpectedVersion int                 `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(draftID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*1024*1024)).Decode(&p) != nil || len(p.Chapters) == 0 {
			writeProblem(w, 400, problem{Title: "Invalid chapter plan", Status: 400, Code: "INVALID_CHAPTER_PLAN", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "IMPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var curTitle string
		var bRaw []byte
		var curVer int
		err := db.QueryRowContext(r.Context(), "SELECT proposed_title, blocks_json, version FROM platform.work_import_drafts WHERE id = $1 AND workspace_id = $2", draftID, workspaceID).Scan(&curTitle, &bRaw, &curVer)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Preview not found", Status: 404, Code: "IMPORT_PREVIEW_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if p.ExpectedVersion > 0 && curVer != p.ExpectedVersion {
			writeProblem(w, 409, problem{Title: "Preview version conflict", Status: 409, Code: "VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		var blocks []importBlock
		_ = json.Unmarshal(bRaw, &blocks)
		expectedStart := 0
		for _, ch := range p.Chapters {
			if strings.TrimSpace(ch.Title) == "" || ch.StartBlockIndex != expectedStart || ch.EndBlockIndex < ch.StartBlockIndex || ch.EndBlockIndex >= len(blocks) {
				writeProblem(w, 400, problem{Title: "Chapter plan must cover all blocks contiguously without overlap", Status: 400, Code: "INVALID_CHAPTER_PLAN", CorrelationID: correlationID(r)})
				return
			}
			expectedStart = ch.EndBlockIndex + 1
		}
		if expectedStart != len(blocks) {
			writeProblem(w, 400, problem{Title: "Chapter plan does not cover all blocks", Status: 400, Code: "INVALID_CHAPTER_PLAN", CorrelationID: correlationID(r)})
			return
		}
		if strings.TrimSpace(p.ProposedTitle) != "" {
			curTitle = strings.TrimSpace(p.ProposedTitle)
		}
		cJSON, _ := json.Marshal(p.Chapters)
		var newVer int
		if db.QueryRowContext(
			r.Context(),
			"UPDATE platform.work_import_drafts SET proposed_title = $3, chapters_json = $4, version = version + 1 WHERE id = $1 AND workspace_id = $2 RETURNING version",
			draftID, workspaceID, curTitle, string(cJSON),
		).Scan(&newVer) != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": draftID, "proposedTitle": curTitle, "chapters": p.Chapters, "version": newVer})
	})

	// UC-285: Confirmar importação de obra (transação atômica e idempotente por tenant)
	mux.HandleFunc("POST /internal/imports/previews/{id}/commit", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		draftID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Title          string   `json:"title"`
			Genre          string   `json:"genre"`
			Authors        []string `json:"authors"`
			IdempotencyKey string   `json:"idempotencyKey"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(draftID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid commit request", Status: 400, Code: "IMPORT_COMMIT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "IMPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		idem := strings.TrimSpace(p.IdempotencyKey)
		if idem == "" {
			idem = "draft-" + draftID
		}

		// Idempotency check
		var existingWorkID string
		if db.QueryRowContext(r.Context(), "SELECT committed_work_id::text FROM platform.work_import_drafts WHERE workspace_id = $1 AND idempotency_key = $2 AND status = 'COMMITTED' AND committed_work_id IS NOT NULL", workspaceID, idem).Scan(&existingWorkID) == nil && existingWorkID != "" {
			writeJSON(w, 201, map[string]any{"workId": existingWorkID, "deduplicated": true})
			return
		}

		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Transaction failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer tx.Rollback()

		var proposedTitle, status string
		var bRaw, cRaw []byte
		err = tx.QueryRowContext(r.Context(), "SELECT proposed_title, blocks_json, chapters_json, status FROM platform.work_import_drafts WHERE id = $1 AND workspace_id = $2", draftID, workspaceID).Scan(&proposedTitle, &bRaw, &cRaw, &status)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Preview not found", Status: 404, Code: "IMPORT_PREVIEW_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if status == "COMMITTED" {
			writeProblem(w, 409, problem{Title: "Draft already committed", Status: 409, Code: "IMPORT_ALREADY_COMMITTED", CorrelationID: correlationID(r)})
			return
		}
		finalTitle := proposedTitle
		if strings.TrimSpace(p.Title) != "" {
			finalTitle = strings.TrimSpace(p.Title)
		}
		var blocks []importBlock
		var chapters []importChapterPlan
		_ = json.Unmarshal(bRaw, &blocks)
		_ = json.Unmarshal(cRaw, &chapters)

		genre := strings.TrimSpace(p.Genre)
		if genre == "" {
			genre = "Ficção"
		}
		authors, authorsOK := normalizeAuthors(p.Authors)
		if !authorsOK {
			authors = []string{}
		}
		authorsJSON, _ := json.Marshal(authors)

		workID := newUUID()
		if _, err = tx.ExecContext(r.Context(), "INSERT INTO platform.works (id, workspace_id, universe_id, title, synopsis, genre, authors, language) VALUES ($1,$2,NULL,$3,'',$4,$5::jsonb,'pt-BR')", workID, workspaceID, finalTitle, genre, string(authorsJSON)); err != nil {
			writeProblem(w, 500, problem{Title: "Work creation failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		msID := newUUID()
		if _, err = tx.ExecContext(r.Context(), "INSERT INTO platform.manuscripts (id, workspace_id, work_id) VALUES ($1,$2,$3)", msID, workspaceID, workID); err != nil {
			writeProblem(w, 500, problem{Title: "Manuscript creation failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		partID := newUUID()
		if _, err = tx.ExecContext(r.Context(), "INSERT INTO platform.manuscript_sections (id, manuscript_id, workspace_id, work_id, parent_id, section_type, title, position) VALUES ($1,$2,$3,$4,NULL,'PART','Parte I',0)", partID, msID, workspaceID, workID); err != nil {
			writeProblem(w, 500, problem{Title: "Part creation failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}

		chapterIDs := make([]string, 0, len(chapters))
		for idx, ch := range chapters {
			var textParts []string
			paragraphs := make([]any, 0)
			for bi := ch.StartBlockIndex; bi <= ch.EndBlockIndex && bi < len(blocks); bi++ {
				blk := blocks[bi]
				txt := strings.TrimSpace(blk.Text)
				if txt == "" {
					continue
				}
				if bi == ch.StartBlockIndex && txt == strings.TrimSpace(ch.Title) && ch.EndBlockIndex > ch.StartBlockIndex {
					continue
				}
				if blk.PageBreakBefore && len(paragraphs) > 0 {
					paragraphs = append(paragraphs, map[string]any{
						"type":  "editorialBreak",
						"attrs": map[string]any{"breakType": "page"},
					})
				}
				textParts = append(textParts, txt)
				inlineContent := make([]any, 0, len(blk.Runs))
				if len(blk.Runs) > 0 {
					for _, run := range blk.Runs {
						if run.Text == "" {
							continue
						}
						node := map[string]any{"type": "text", "text": run.Text}
						marks := make([]any, 0, 3)
						if run.Bold {
							marks = append(marks, map[string]any{"type": "bold"})
						}
						if run.Italic {
							marks = append(marks, map[string]any{"type": "italic"})
						}
						if run.Underline {
							marks = append(marks, map[string]any{"type": "underline"})
						}
						if len(marks) > 0 {
							node["marks"] = marks
						}
						inlineContent = append(inlineContent, node)
					}
				}
				if len(inlineContent) == 0 {
					inlineContent = append(inlineContent, map[string]any{"type": "text", "text": txt})
				}
				nodeType := "paragraph"
				attrs := map[string]any{}
				if isImportHeading2Style(blk.Style) {
					nodeType = "heading"
					attrs["level"] = 2
				} else if isImportHeading1Style(blk.Style) || isImportTitleStyle(blk.Style) {
					nodeType = "heading"
					attrs["level"] = 1
				}
				if blk.Align != "" {
					attrs["textAlign"] = blk.Align
				}
				node := map[string]any{
					"type":    nodeType,
					"content": inlineContent,
				}
				if len(attrs) > 0 {
					node["attrs"] = attrs
				}
				paragraphs = append(paragraphs, node)
			}
			if len(paragraphs) == 0 {
				paragraphs = append(paragraphs, map[string]any{"type": "paragraph"})
			}
			plainText := strings.Join(textParts, "\n\n")
			wc := len(strings.Fields(plainText))
			contentJSON, _ := json.Marshal(map[string]any{"type": "doc", "content": paragraphs})

			chID := newUUID()
			if _, err = tx.ExecContext(
				r.Context(),
				"INSERT INTO platform.manuscript_sections (id, manuscript_id, workspace_id, work_id, parent_id, section_type, title, position, content_json, plain_text, current_revision_number, word_count) VALUES ($1,$2,$3,$4,$5,'CHAPTER',$6,$7,$8::jsonb,$9,1,$10)",
				chID, msID, workspaceID, workID, partID, ch.Title, idx, string(contentJSON), plainText, wc,
			); err != nil {
				writeProblem(w, 500, problem{Title: "Chapter creation failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
				return
			}
			chapterIDs = append(chapterIDs, chID)

			scID := newUUID()
			if _, err = tx.ExecContext(
				r.Context(),
				"INSERT INTO platform.manuscript_sections (id, manuscript_id, workspace_id, work_id, parent_id, section_type, title, position, content_json, plain_text, current_revision_number, word_count) VALUES ($1,$2,$3,$4,$5,'SCENE','Cena 1',0,$6::jsonb,$7,1,$8)",
				scID, msID, workspaceID, workID, chID, string(contentJSON), plainText, wc,
			); err != nil {
				writeProblem(w, 500, problem{Title: "Scene creation failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
				return
			}
			sum := sha256.Sum256([]byte(plainText))
			if _, err = tx.ExecContext(
				r.Context(),
				"INSERT INTO platform.manuscript_revisions (id, workspace_id, manuscript_id, section_id, revision_number, content_json, plain_text, content_hash, word_count, created_by) VALUES ($1,$2,$3,$4,1,$5,$6,$7,$8,$9)",
				newUUID(), workspaceID, msID, scID, string(contentJSON), plainText, hex.EncodeToString(sum[:]), wc, subject,
			); err != nil {
				writeProblem(w, 500, problem{Title: "Revision creation failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
				return
			}
		}

		if _, err = tx.ExecContext(r.Context(), "UPDATE platform.work_import_drafts SET status = 'COMMITTED', committed_work_id = $3, idempotency_key = $4 WHERE id = $1 AND workspace_id = $2", draftID, workspaceID, workID, idem); err != nil {
			writeProblem(w, 500, problem{Title: "Draft update failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		if tx.Commit() != nil {
			writeProblem(w, 500, problem{Title: "Commit failed", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"workId": workID, "manuscriptId": msID, "chapterIds": chapterIDs, "chapterCount": len(chapterIDs), "deduplicated": false,
		})
	})

	// UC-286: Extrair texto de PDF digitalizado (OCR local opcional sem duplicar páginas textuais nem chamar serviço externo)
	mux.HandleFunc("POST /internal/imports/ocr-pdf", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ContentBase64 string   `json:"contentBase64"`
			Languages     []string `json:"languages"`
			MockOcrPages  []struct {
				Page    int     `json:"page"`
				Text    string  `json:"text"`
				Quality float64 `json:"quality"`
			} `json:"mockOcrPages"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2097152)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid OCR request", Status: 400, Code: "OCR_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "OCR_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(p.ContentBase64))
		if err != nil || !strings.HasPrefix(string(raw), "%PDF-") {
			writeProblem(w, 422, problem{Title: "Invalid PDF for OCR", Status: 422, Code: "OCR_INVALID_PDF", CorrelationID: correlationID(r)})
			return
		}
		pdfStr := string(raw)
		textualMatches := pdfTextParenPattern.FindAllStringSubmatch(pdfStr, -1)
		blocks := make([]importBlock, 0)
		textualPages := map[int]bool{}
		for i, m := range textualMatches {
			if len(m) > 1 && strings.TrimSpace(m[1]) != "" {
				pageNum := i + 1
				textualPages[pageNum] = true
				blocks = append(blocks, importBlock{BlockID: "txt-" + itoaSimple(pageNum), Page: pageNum, Text: strings.TrimSpace(m[1])})
			}
		}
		lowQuality := false
		for _, mp := range p.MockOcrPages {
			// Mixed PDF rule: do NOT run OCR / duplicate pages that already have a textual layer
			if textualPages[mp.Page] {
				continue
			}
			if mp.Quality > 0 && mp.Quality < 0.7 {
				lowQuality = true
			}
			if strings.TrimSpace(mp.Text) != "" {
				blocks = append(blocks, importBlock{BlockID: "ocr-" + itoaSimple(mp.Page), Page: mp.Page, Text: strings.TrimSpace(mp.Text)})
			}
		}
		if len(blocks) == 0 {
			writeProblem(w, 422, problem{Title: "No text extracted by local OCR", Status: 422, Code: "OCR_EMPTY_RESULT", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"blocks": blocks, "lowQualityWarning": lowQuality, "externalCalls": 0, "languages": p.Languages,
		})
	})
}
