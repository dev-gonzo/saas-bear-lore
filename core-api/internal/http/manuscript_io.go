package http

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

var htmlTagPattern = regexp.MustCompile(`<[^>]*>`)

func registerManuscriptIORoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-098: Importar TXT
	mux.HandleFunc("POST /internal/imports/txt", func(w http.ResponseWriter, r *http.Request) {
		handleImport(w, r, db, services, func(raw []byte) ([]tiptapNode, error) {
			if len(raw) == 0 || !utf8.Valid(raw) {
				return nil, fmt.Errorf("invalid utf8 text")
			}
			text := strings.TrimSpace(string(raw))
			if text == "" {
				return nil, fmt.Errorf("empty text")
			}
			var nodes []tiptapNode
			for _, para := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
				if trimmed := strings.TrimSpace(para); trimmed != "" {
					nodes = append(nodes, tiptapNode{Type: "paragraph", Content: []tiptapNode{{Type: "text", Text: trimmed}}})
				}
			}
			return nodes, nil
		})
	})

	// UC-099: Importar Markdown (preserva cabeçalhos e ênfase; remove HTML perigoso)
	mux.HandleFunc("POST /internal/imports/markdown", func(w http.ResponseWriter, r *http.Request) {
		handleImport(w, r, db, services, func(raw []byte) ([]tiptapNode, error) {
			if len(raw) == 0 || !utf8.Valid(raw) {
				return nil, fmt.Errorf("invalid markdown")
			}
			text := strings.TrimSpace(string(raw))
			if text == "" {
				return nil, fmt.Errorf("empty markdown")
			}
			var nodes []tiptapNode
			for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" {
					continue
				}
				// Strip any dangerous HTML tags safely
				sanitized := strings.TrimSpace(htmlTagPattern.ReplaceAllString(trimmed, ""))
				if sanitized == "" {
					continue
				}
				if strings.HasPrefix(sanitized, "## ") {
					nodes = append(nodes, tiptapNode{Type: "heading", Attrs: map[string]any{"level": 2}, Content: parseInlineMarkdown(strings.TrimSpace(sanitized[3:]))})
				} else if strings.HasPrefix(sanitized, "# ") {
					nodes = append(nodes, tiptapNode{Type: "heading", Attrs: map[string]any{"level": 1}, Content: parseInlineMarkdown(strings.TrimSpace(sanitized[2:]))})
				} else {
					nodes = append(nodes, tiptapNode{Type: "paragraph", Content: parseInlineMarkdown(sanitized)})
				}
			}
			if len(nodes) == 0 {
				return nil, fmt.Errorf("empty sanitized markdown")
			}
			return nodes, nil
		})
	})

	// UC-100: Importar DOCX (lê word/document.xml e ignora macros)
	mux.HandleFunc("POST /internal/imports/docx", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			WorkID        string `json:"workId"`
			Title         string `json:"title"`
			ContentBase64 string `json:"contentBase64"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 10*1024*1024)).Decode(&p) != nil || !uuidPattern.MatchString(p.WorkID) {
			writeProblem(w, 400, problem{Title: "Invalid DOCX import", Status: 400, Code: "IMPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		raw, err := base64.StdEncoding.DecodeString(p.ContentBase64)
		if err != nil || len(raw) < 4 {
			writeProblem(w, 400, problem{Title: "Invalid DOCX base64", Status: 400, Code: "IMPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		nodes, err := parseDocxParagraphs(raw)
		if err != nil || len(nodes) == 0 {
			writeProblem(w, 400, problem{Title: "Invalid DOCX structure", Status: 400, Code: "IMPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		commitImport(w, r, db, subject, workspaceID, p.WorkID, p.Title, nodes)
	})

	type exportRequest struct {
		ManuscriptID string   `json:"manuscriptId"`
		SnapshotID   string   `json:"snapshotId"`
		SectionIDs   []string `json:"sectionIds"`
		ExportScope  string   `json:"exportScope"`
	}
	logExport := func(r *http.Request, subject, workspaceID string, p exportRequest, format, extension string, content string, sizeBytes int) error {
		var workID, manuscriptName string
		if err := db.QueryRowContext(r.Context(), `SELECT m.work_id::text,w.title FROM platform.manuscripts m JOIN platform.works w ON w.id=m.work_id
			WHERE m.id=$1 AND m.workspace_id=$2`, p.ManuscriptID, workspaceID).Scan(&workID, &manuscriptName); err != nil {
			return err
		}
		var sectionCount int
		if p.SnapshotID == "" {
			if len(p.SectionIDs) == 0 {
				if err := db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND section_type IN ('CHAPTER','SCENE') AND archived_at IS NULL`, p.ManuscriptID, workspaceID).Scan(&sectionCount); err != nil {
					return err
				}
			} else {
				placeholders := make([]string, 0, len(p.SectionIDs))
				args := []any{p.ManuscriptID, workspaceID}
				for _, sectionID := range p.SectionIDs {
					args = append(args, sectionID)
					placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
				}
				query := `SELECT COUNT(*) FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND id IN (` + strings.Join(placeholders, ",") + `) AND section_type IN ('CHAPTER','SCENE') AND archived_at IS NULL`
				if err := db.QueryRowContext(r.Context(), query, args...).Scan(&sectionCount); err != nil {
					return err
				}
			}
		} else {
			sectionCount = 1
		}
		scope := strings.TrimSpace(p.ExportScope)
		if scope == "" {
			switch {
			case p.SnapshotID != "":
				scope = "snapshot"
			case len(p.SectionIDs) > 0:
				scope = "selection"
			default:
				scope = "all"
			}
		}
		words := countWords(content)
		_, err := db.ExecContext(r.Context(), `INSERT INTO platform.manuscript_activity_log
			(id,workspace_id,event_type,manuscript_id,manuscript_name,work_id,word_count,character_count,export_format,export_extension,export_scope,section_count,file_size_bytes,actor_id)
			VALUES ($1,$2,'EXPORT',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
			newUUID(), workspaceID, p.ManuscriptID, manuscriptName, workID, words, len([]rune(content)), format, extension, scope, sectionCount, sizeBytes, subject,
		)
		return err
	}
	validSectionIDs := func(ids []string) bool {
		for _, id := range ids {
			if !uuidPattern.MatchString(id) {
				return false
			}
		}
		return true
	}

	// UC-101: Exportar Markdown
	mux.HandleFunc("POST /internal/exports/markdown", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p exportRequest
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&p) != nil || !uuidPattern.MatchString(p.ManuscriptID) || !validSectionIDs(p.SectionIDs) {
			writeProblem(w, 400, problem{Title: "Invalid export", Status: 400, Code: "EXPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, p.ManuscriptID, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		md, err := buildExportMarkdown(r, db, p.ManuscriptID, workspaceID, p.SnapshotID, p.SectionIDs)
		if err != nil {
			writeProblem(w, 404, problem{Title: "Export source unavailable", Status: 404, Code: "EXPORT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err := logExport(r, subject, workspaceID, p, "markdown", "md", md, len([]byte(md))); err != nil {
			writeProblem(w, 503, problem{Title: "Activity log unavailable", Status: 503, Code: "ACTIVITY_LOG_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"format": "markdown", "content": md})
	})

	// UC-102: Exportar DOCX (sem comentários privados)
	mux.HandleFunc("POST /internal/exports/docx", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p exportRequest
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&p) != nil || !uuidPattern.MatchString(p.ManuscriptID) || !validSectionIDs(p.SectionIDs) {
			writeProblem(w, 400, problem{Title: "Invalid export", Status: 400, Code: "EXPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, p.ManuscriptID, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var docxBytes []byte
		if p.SnapshotID == "" {
			docxBytes, _ = buildStructuredDocxBytes(r, db, p.ManuscriptID, workspaceID, p.SectionIDs)
		}
		if len(docxBytes) == 0 {
			md, err := buildExportMarkdown(r, db, p.ManuscriptID, workspaceID, p.SnapshotID, p.SectionIDs)
			if err != nil {
				writeProblem(w, 404, problem{Title: "Export source unavailable", Status: 404, Code: "EXPORT_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			docxBytes, err = buildDocxBytes(md)
			if err != nil {
				writeProblem(w, 503, problem{Title: "Export failed", Status: 503, Code: "EXPORT_FAILED", CorrelationID: correlationID(r)})
				return
			}
		}
		mdForLog, _ := buildExportMarkdown(r, db, p.ManuscriptID, workspaceID, p.SnapshotID, p.SectionIDs)
		if err := logExport(r, subject, workspaceID, p, "docx", "docx", mdForLog, len(docxBytes)); err != nil {
			writeProblem(w, 503, problem{Title: "Activity log unavailable", Status: 503, Code: "ACTIVITY_LOG_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"format": "docx", "contentBase64": base64.StdEncoding.EncodeToString(docxBytes), "sizeBytes": len(docxBytes)})
	})

	// UC-103: Exportar PDF
	mux.HandleFunc("POST /internal/exports/pdf", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p exportRequest
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&p) != nil || !uuidPattern.MatchString(p.ManuscriptID) || !validSectionIDs(p.SectionIDs) {
			writeProblem(w, 400, problem{Title: "Invalid export", Status: 400, Code: "EXPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, p.ManuscriptID, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var pdfBytes []byte
		if p.SnapshotID == "" {
			pdfBytes, _ = buildStructuredPdfBytes(r, db, p.ManuscriptID, workspaceID, p.SectionIDs)
		}
		if len(pdfBytes) == 0 {
			md, err := buildExportMarkdown(r, db, p.ManuscriptID, workspaceID, p.SnapshotID, p.SectionIDs)
			if err != nil {
				writeProblem(w, 404, problem{Title: "Export source unavailable", Status: 404, Code: "EXPORT_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			pdfBytes = buildPdfBytes(md)
		}
		mdForLog, _ := buildExportMarkdown(r, db, p.ManuscriptID, workspaceID, p.SnapshotID, p.SectionIDs)
		if err := logExport(r, subject, workspaceID, p, "pdf", "pdf", mdForLog, len(pdfBytes)); err != nil {
			writeProblem(w, 503, problem{Title: "Activity log unavailable", Status: 503, Code: "ACTIVITY_LOG_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"format": "pdf", "contentBase64": base64.StdEncoding.EncodeToString(pdfBytes), "sizeBytes": len(pdfBytes)})
	})

	// UC-104: Exportar EPUB
	mux.HandleFunc("POST /internal/exports/epub", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p exportRequest
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&p) != nil || !uuidPattern.MatchString(p.ManuscriptID) || !validSectionIDs(p.SectionIDs) {
			writeProblem(w, 400, problem{Title: "Invalid export", Status: 400, Code: "EXPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, p.ManuscriptID, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		md, err := buildExportMarkdown(r, db, p.ManuscriptID, workspaceID, p.SnapshotID, p.SectionIDs)
		if err != nil {
			writeProblem(w, 404, problem{Title: "Export source unavailable", Status: 404, Code: "EXPORT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		epubBytes, err := buildEpubBytes(md)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Export failed", Status: 503, Code: "EXPORT_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if err := logExport(r, subject, workspaceID, p, "epub", "epub", md, len(epubBytes)); err != nil {
			writeProblem(w, 503, problem{Title: "Activity log unavailable", Status: 503, Code: "ACTIVITY_LOG_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"format": "epub", "contentBase64": base64.StdEncoding.EncodeToString(epubBytes), "sizeBytes": len(epubBytes)})
	})
}

func handleImport(w http.ResponseWriter, r *http.Request, db *sql.DB, services *auth.ServiceVerifier, parser func([]byte) ([]tiptapNode, error)) {
	if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
		writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
		return
	}
	subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
	var p struct {
		WorkID  string `json:"workId"`
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024*1024)).Decode(&p) != nil || !uuidPattern.MatchString(p.WorkID) {
		writeProblem(w, 400, problem{Title: "Invalid import", Status: 400, Code: "IMPORT_REJECTED", CorrelationID: correlationID(r)})
		return
	}
	nodes, err := parser([]byte(p.Content))
	if err != nil || len(nodes) == 0 {
		writeProblem(w, 400, problem{Title: "Invalid import content", Status: 400, Code: "IMPORT_REJECTED", CorrelationID: correlationID(r)})
		return
	}
	commitImport(w, r, db, subject, workspaceID, p.WorkID, p.Title, nodes)
}

func commitImport(w http.ResponseWriter, r *http.Request, db *sql.DB, subject, workspaceID, workID, title string, nodes []tiptapNode) {
	role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
	if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
		writeProblem(w, 403, problem{Title: "Import forbidden", Status: 403, Code: "IMPORT_FORBIDDEN", CorrelationID: correlationID(r)})
		return
	}
	if _, allowed, err := loadAuthorizedWork(r.Context(), db, workID, workspaceID, subject, role, true); err != nil || !allowed {
		writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
		return
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Cena importada"
	}
	doc := tiptapNode{Type: "doc", Content: nodes}
	canonicalJSON, _ := json.Marshal(doc)
	plainText := tiptapToPlainText(doc)
	wordCount := countWords(plainText)
	sum := sha256.Sum256(canonicalJSON)
	contentHash := hex.EncodeToString(sum[:])

	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "IMPORT_FAILED", CorrelationID: correlationID(r)})
		return
	}
	defer tx.Rollback()

	var manuscriptID string
	err = tx.QueryRowContext(r.Context(), "SELECT id::text FROM platform.manuscripts WHERE work_id=$1 AND workspace_id=$2", workID, workspaceID).Scan(&manuscriptID)
	if err == sql.ErrNoRows {
		manuscriptID = newUUID()
		if _, err := tx.ExecContext(r.Context(), "INSERT INTO platform.manuscripts (id, workspace_id, work_id) VALUES ($1,$2,$3)", manuscriptID, workspaceID, workID); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "IMPORT_FAILED", CorrelationID: correlationID(r)})
			return
		}
	} else if err != nil {
		writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "IMPORT_FAILED", CorrelationID: correlationID(r)})
		return
	}

	var pos int
	_ = tx.QueryRowContext(r.Context(), "SELECT COALESCE(MAX(position),0)+1 FROM platform.manuscript_sections WHERE manuscript_id=$1", manuscriptID).Scan(&pos)
	chapterID := newUUID()
	sceneID := newUUID()
	if _, err := tx.ExecContext(
		r.Context(),
		"INSERT INTO platform.manuscript_sections (id, manuscript_id, workspace_id, work_id, parent_id, section_type, title, position) VALUES ($1,$2,$3,$4,NULL,'CHAPTER',$5,$6)",
		chapterID, manuscriptID, workspaceID, workID, title, pos,
	); err != nil {
		writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "IMPORT_FAILED", CorrelationID: correlationID(r)})
		return
	}
	if _, err := tx.ExecContext(
		r.Context(),
		"INSERT INTO platform.manuscript_sections (id, manuscript_id, workspace_id, work_id, parent_id, section_type, title, position, content_json, plain_text, word_count, current_revision_number) VALUES ($1,$2,$3,$4,$5,'SCENE',$6,$7,$8,$9,$10,1)",
		sceneID, manuscriptID, workspaceID, workID, chapterID, title, pos+1, canonicalJSON, plainText, wordCount,
	); err != nil {
		writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "IMPORT_FAILED", CorrelationID: correlationID(r)})
		return
	}
	if _, err := tx.ExecContext(
		r.Context(),
		"INSERT INTO platform.manuscript_revisions (id, workspace_id, manuscript_id, section_id, revision_number, content_json, plain_text, content_hash, word_count, created_by) VALUES ($1,$2,$3,$4,1,$5,$6,$7,$8,$9)",
		newUUID(), workspaceID, manuscriptID, sceneID, canonicalJSON, plainText, contentHash, wordCount, subject,
	); err != nil {
		writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "IMPORT_FAILED", CorrelationID: correlationID(r)})
		return
	}
	if err := tx.Commit(); err != nil {
		writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "IMPORT_FAILED", CorrelationID: correlationID(r)})
		return
	}
	writeJSON(w, 201, map[string]any{
		"manuscriptId": manuscriptID,
		"chapterId":    chapterID,
		"sceneId":      sceneID,
		"wordCount":    wordCount,
		"content":      doc,
	})
}

func parseInlineMarkdown(text string) []tiptapNode {
	if strings.HasPrefix(text, "**") && strings.HasSuffix(text, "**") && len(text) > 4 {
		return []tiptapNode{{Type: "text", Text: text[2 : len(text)-2], Marks: []tiptapMark{{Type: "bold"}}}}
	}
	if strings.HasPrefix(text, "*") && strings.HasSuffix(text, "*") && len(text) > 2 {
		return []tiptapNode{{Type: "text", Text: text[1 : len(text)-1], Marks: []tiptapMark{{Type: "italic"}}}}
	}
	return []tiptapNode{{Type: "text", Text: text}}
}

func parseDocxParagraphs(raw []byte) ([]tiptapNode, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			xmlBytes, err := io.ReadAll(io.LimitReader(rc, 4*1024*1024))
			if err != nil {
				return nil, err
			}
			dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
			var nodes []tiptapNode
			var inP, inT bool
			var cur strings.Builder
			for {
				tok, err := dec.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					return nil, err
				}
				switch t := tok.(type) {
				case xml.StartElement:
					if t.Name.Local == "p" {
						inP = true
						cur.Reset()
					} else if t.Name.Local == "t" && inP {
						inT = true
					}
				case xml.CharData:
					if inT {
						cur.Write(t)
					}
				case xml.EndElement:
					if t.Name.Local == "t" {
						inT = false
					} else if t.Name.Local == "p" {
						inP = false
						if txt := strings.TrimSpace(cur.String()); txt != "" {
							nodes = append(nodes, tiptapNode{Type: "paragraph", Content: []tiptapNode{{Type: "text", Text: txt}}})
						}
					}
				}
			}
			return nodes, nil
		}
	}
	return nil, fmt.Errorf("word/document.xml missing")
}

func buildExportMarkdown(r *http.Request, db *sql.DB, manuscriptID, workspaceID, snapshotID string, sectionIDs []string) (string, error) {
	if snapshotID != "" {
		if !uuidPattern.MatchString(snapshotID) {
			return "", fmt.Errorf("invalid snapshotId")
		}
		var plain string
		if err := db.QueryRowContext(r.Context(), "SELECT plain_text FROM platform.manuscript_snapshots WHERE id=$1 AND manuscript_id=$2 AND workspace_id=$3", snapshotID, manuscriptID, workspaceID).Scan(&plain); err != nil {
			return "", err
		}
		return plain, nil
	}
	var allowed map[string]bool
	if len(sectionIDs) > 0 {
		allowed = make(map[string]bool, len(sectionIDs))
		for _, id := range sectionIDs {
			allowed[id] = true
		}
	}
	rows, err := db.QueryContext(r.Context(), "SELECT id::text,section_type,title,plain_text,content_json FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND archived_at IS NULL ORDER BY position ASC, created_at ASC", manuscriptID, workspaceID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var out strings.Builder
	for rows.Next() {
		var secID, secType, title, plain string
		var rawJSON []byte
		if rows.Scan(&secID, &secType, &title, &plain, &rawJSON) == nil {
			if allowed != nil && !allowed[secID] {
				continue
			}
			if secType == "PART" {
				out.WriteString("# " + title + "\n\n")
			} else if secType == "CHAPTER" {
				out.WriteString("## " + title + "\n\n")
				if mdBody := tiptapJSONToMarkdown(rawJSON); mdBody != "" {
					out.WriteString(mdBody + "\n\n")
				} else if strings.TrimSpace(plain) != "" {
					out.WriteString(strings.TrimSpace(plain) + "\n\n")
				}
			} else if strings.TrimSpace(plain) != "" {
				out.WriteString(strings.TrimSpace(plain) + "\n\n")
			}
		}
	}
	return strings.TrimSpace(out.String()), nil
}

func tiptapJSONToMarkdown(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var doc struct {
		Content []tiptapNode `json:"content"`
	}
	if json.Unmarshal(raw, &doc) != nil || len(doc.Content) == 0 {
		return ""
	}
	var out strings.Builder
	for _, n := range doc.Content {
		switch n.Type {
		case "editorialBreak":
			continue
		case "horizontalRule":
			out.WriteString("---\n\n")
		case "heading":
			lvl := 1
			if v, ok := n.Attrs["level"].(float64); ok && v >= 1 && v <= 6 {
				lvl = int(v)
			}
			txt := strings.TrimSpace(tiptapInlineToMarkdown(n.Content))
			if txt != "" {
				out.WriteString(strings.Repeat("#", lvl) + " " + txt + "\n\n")
			}
		default:
			txt := strings.TrimSpace(tiptapInlineToMarkdown(n.Content))
			if txt != "" {
				out.WriteString(txt + "\n\n")
			}
		}
	}
	return strings.TrimSpace(out.String())
}

func tiptapInlineToMarkdown(nodes []tiptapNode) string {
	var b strings.Builder
	for _, n := range nodes {
		if n.Type == "hardBreak" {
			b.WriteString("\n")
			continue
		}
		if n.Type != "text" {
			b.WriteString(tiptapInlineToMarkdown(n.Content))
			continue
		}
		txt := n.Text
		hasBold, hasItalic := false, false
		for _, m := range n.Marks {
			if m.Type == "bold" {
				hasBold = true
			} else if m.Type == "italic" {
				hasItalic = true
			}
		}
		if hasBold && hasItalic {
			txt = "***" + txt + "***"
		} else if hasBold {
			txt = "**" + txt + "**"
		} else if hasItalic {
			txt = "*" + txt + "*"
		}
		b.WriteString(txt)
	}
	return b.String()
}

func buildDocxBytes(content string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
	}
	var bodyXML strings.Builder
	bodyXML.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, line := range strings.Split(content, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			bodyXML.WriteString(`<w:p><w:r><w:t xml:space="preserve">`)
			bodyXML.WriteString(html.EscapeString(trimmed))
			bodyXML.WriteString(`</w:t></w:r></w:p>`)
		}
	}
	bodyXML.WriteString(`</w:body></w:document>`)
	files["word/document.xml"] = bodyXML.String()
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(body)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildPdfBytes(content string) []byte {
	var stream strings.Builder
	stream.WriteString("BT\n/F1 12 Tf\n50 760 Td\n")
	for _, line := range strings.Split(content, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			escaped := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(trimmed)
			stream.WriteString("(" + escaped + ") Tj\n0 -16 Td\n")
		}
	}
	stream.WriteString("ET\n")
	streamData := stream.String()

	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n",
		fmt.Sprintf("4 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", len(streamData), streamData),
		"5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, obj := range objs {
		offsets[i] = out.Len()
		out.WriteString(obj)
	}
	xrefOffset := out.Len()
	out.WriteString(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(objs)+1))
	for _, off := range offsets {
		out.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}
	out.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xrefOffset))
	return out.Bytes()
}

func buildEpubBytes(content string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mimeHdr := &zip.FileHeader{Name: "mimetype", Method: zip.Store}
	mw, err := zw.CreateHeader(mimeHdr)
	if err != nil {
		return nil, err
	}
	if _, err := mw.Write([]byte("application/epub+zip")); err != nil {
		return nil, err
	}
	var body strings.Builder
	for _, line := range strings.Split(content, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			body.WriteString("<p>" + html.EscapeString(trimmed) + "</p>")
		}
	}
	files := map[string]string{
		"META-INF/container.xml": `<?xml version="1.0" encoding="UTF-8"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OEBPS/content.opf":      `<?xml version="1.0" encoding="UTF-8"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">bear-lore-export</dc:identifier><dc:title>Bear Lore</dc:title><dc:language>pt-BR</dc:language></metadata><manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="chap1" href="chapter.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="chap1"/></spine></package>`,
		"OEBPS/nav.xhtml":        `<?xml version="1.0" encoding="UTF-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>Sumário</title></head><body><nav epub:type="toc"><ol><li><a href="chapter.xhtml">Manuscrito</a></li></ol></nav></body></html>`,
		"OEBPS/chapter.xhtml":    `<?xml version="1.0" encoding="UTF-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>Manuscrito</title></head><body>` + body.String() + `</body></html>`,
	}
	for name, bodyText := range files {
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(bodyText)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
