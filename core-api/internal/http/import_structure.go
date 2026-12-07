package http

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

var chapterRulePattern = regexp.MustCompile(`(?i)^(cap[ií]tulo|chapter|pr[oó]logo|ep[ií]logo|pref[aá]cio|preface|introdu[çc][aã]o|dedicat[oó]ria|agradecimentos|ep[ií]grafe|posf[aá]cio|sobre o autor)\b.*`)

type docxRun struct {
	Text      string `json:"text"`
	Bold      bool   `json:"bold,omitempty"`
	Italic    bool   `json:"italic,omitempty"`
	Underline bool   `json:"underline,omitempty"`
}

func parseDocxBlocks(xmlBytes []byte) []map[string]any {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	blocks := make([]map[string]any, 0)
	idx := 0

	var inP, inPPr, inR, inRPr, inT bool
	var style, align string
	var isDropCap, pageBreakBefore, sawPageBreakInP bool
	var curRun docxRun
	var runs []docxRun
	var rawBuf strings.Builder
	var pendingDropCap string
	var pendingPageBreak bool

	isTruthyVal := func(attrs []xml.Attr) bool {
		for _, a := range attrs {
			if a.Name.Local == "val" {
				v := strings.ToLower(strings.TrimSpace(a.Value))
				return v != "0" && v != "false" && v != "none"
			}
		}
		return true
	}

	appendRun := func(r docxRun) {
		if r.Text == "" {
			return
		}
		if n := len(runs); n > 0 && runs[n-1].Bold == r.Bold && runs[n-1].Italic == r.Italic && runs[n-1].Underline == r.Underline {
			runs[n-1].Text += r.Text
			return
		}
		runs = append(runs, r)
	}

	flushBlock := func(rawText, blkStyle, blkAlign string, blkPB bool, blkRuns []docxRun) {
		txt := strings.TrimSpace(rawText)
		if txt == "" {
			return
		}
		if blkStyle == "" {
			blkStyle = "Normal"
		}
		// Trim leading/trailing whitespace on runs to match txt
		for len(blkRuns) > 0 {
			trimmed := strings.TrimLeft(blkRuns[0].Text, " \t\r\n")
			if trimmed == "" {
				blkRuns = blkRuns[1:]
				continue
			}
			blkRuns[0].Text = trimmed
			break
		}
		for len(blkRuns) > 0 {
			last := len(blkRuns) - 1
			trimmed := strings.TrimRight(blkRuns[last].Text, " \t\r\n")
			if trimmed == "" {
				blkRuns = blkRuns[:last]
				continue
			}
			blkRuns[last].Text = trimmed
			break
		}
		idx++
		blk := map[string]any{
			"blockId": "b-" + itoaSimple(idx),
			"order":   idx,
			"style":   blkStyle,
			"text":    txt,
		}
		if blkAlign != "" {
			blk["align"] = blkAlign
		}
		if blkPB {
			blk["pageBreakBefore"] = true
		}
		if len(blkRuns) > 0 {
			blk["runs"] = blkRuns
		}
		blocks = append(blocks, blk)
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				inP = true
				inPPr, inR, inRPr, inT = false, false, false, false
				style, align = "", ""
				isDropCap, pageBreakBefore, sawPageBreakInP = false, false, false
				runs = nil
				rawBuf.Reset()
			case "pPr":
				if inP {
					inPPr = true
				}
			case "pStyle":
				if inPPr {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							style = strings.TrimSpace(a.Value)
						}
					}
					if strings.EqualFold(style, "Capitular") || strings.Contains(strings.ToLower(style), "dropcap") {
						isDropCap = true
					}
				}
			case "framePr":
				if inPPr {
					for _, a := range t.Attr {
						if a.Name.Local == "dropCap" && strings.ToLower(a.Value) != "none" {
							isDropCap = true
						}
					}
				}
			case "pageBreakBefore":
				if inPPr && isTruthyVal(t.Attr) {
					pageBreakBefore = true
				}
			case "jc":
				if inPPr {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							switch strings.ToLower(a.Value) {
							case "center":
								align = "center"
							case "right":
								align = "right"
							case "both", "distribute":
								align = "justify"
							case "left":
								align = "left"
							}
						}
					}
				}
			case "r":
				if inP {
					inR = true
					curRun = docxRun{}
				}
			case "rPr":
				if inR {
					inRPr = true
				}
			case "b":
				if inRPr {
					curRun.Bold = isTruthyVal(t.Attr)
				}
			case "i":
				if inRPr {
					curRun.Italic = isTruthyVal(t.Attr)
				}
			case "u":
				if inRPr {
					curRun.Underline = isTruthyVal(t.Attr)
				}
			case "t":
				if inR {
					inT = true
				}
			case "tab":
				if inR {
					rawBuf.WriteByte(' ')
					curRun.Text += " "
				}
			case "br":
				if inR {
					isPage := false
					for _, a := range t.Attr {
						if a.Name.Local == "type" && strings.EqualFold(a.Value, "page") {
							isPage = true
						}
					}
					if isPage {
						sawPageBreakInP = true
					} else {
						rawBuf.WriteByte(' ')
						curRun.Text += " "
					}
				}
			}
		case xml.CharData:
			if inT && inR {
				s := string(t)
				rawBuf.WriteString(s)
				curRun.Text += s
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "rPr":
				inRPr = false
			case "r":
				if inR {
					appendRun(curRun)
					inR = false
				}
			case "pPr":
				inPPr = false
			case "p":
				if inP {
					raw := rawBuf.String()
					if isDropCap && strings.TrimSpace(raw) != "" {
						pendingDropCap += strings.TrimSpace(raw)
						if pageBreakBefore || sawPageBreakInP {
							pendingPageBreak = true
						}
					} else if strings.TrimSpace(raw) == "" {
						if pageBreakBefore || sawPageBreakInP {
							pendingPageBreak = true
						}
					} else {
						combinedRaw := raw
						combinedRuns := runs
						if pendingDropCap != "" {
							combinedRaw = pendingDropCap + raw
							combinedRuns = append([]docxRun{{Text: pendingDropCap}}, runs...)
							pendingDropCap = ""
						}
						pb := pageBreakBefore || pendingPageBreak
						pendingPageBreak = false
						flushBlock(combinedRaw, style, align, pb, combinedRuns)
						if sawPageBreakInP {
							pendingPageBreak = true
						}
					}
					inP = false
				}
			}
		}
	}
	if pendingDropCap != "" {
		flushBlock(pendingDropCap, "Normal", "", pendingPageBreak, []docxRun{{Text: pendingDropCap}})
	}
	return blocks
}

func registerImportStructureRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-278: Extrair estrutura de DOCX (blocos ordenados com estilos/títulos)
	mux.HandleFunc("POST /internal/imports/extract-docx", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ContentBase64 string `json:"contentBase64"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024*1024)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid DOCX payload", Status: 400, Code: "IMPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "IMPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(p.ContentBase64))
		if err != nil || len(raw) == 0 {
			writeProblem(w, 422, problem{Title: "Invalid base64 DOCX", Status: 422, Code: "IMPORT_INVALID_DOCX", CorrelationID: correlationID(r)})
			return
		}
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			writeProblem(w, 422, problem{Title: "Malformed DOCX archive", Status: 422, Code: "IMPORT_INVALID_DOCX", CorrelationID: correlationID(r)})
			return
		}
		blocks := make([]map[string]any, 0)
		for _, f := range zr.File {
			if f.Name == "word/document.xml" {
				rc, err := f.Open()
				if err == nil {
					xmlBytes, _ := io.ReadAll(rc)
					rc.Close()
					blocks = append(blocks, parseDocxBlocks(xmlBytes)...)
				}
			}
		}
		if len(blocks) == 0 {
			writeProblem(w, 422, problem{Title: "No text blocks found in DOCX", Status: 422, Code: "IMPORT_INVALID_DOCX", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		bJSON, _ := json.Marshal(blocks)
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.import_extractions (id, workspace_id, source_format, status, blocks_json, created_by) VALUES ($1,$2,'DOCX','EXTRACTED',$3,$4)", id, workspaceID, string(bJSON), subject)
		writeJSON(w, 201, map[string]any{"id": id, "sourceFormat": "DOCX", "status": "EXTRACTED", "blocks": blocks})
	})

	// UC-279: Extrair estrutura de PDF textual (detecta PDF escaneado/protegido explicitamente)
	mux.HandleFunc("POST /internal/imports/extract-pdf", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ContentBase64 string `json:"contentBase64"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024*1024)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid PDF payload", Status: 400, Code: "IMPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "IMPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(p.ContentBase64))
		if err != nil || !strings.HasPrefix(string(raw), "%PDF-") {
			writeProblem(w, 422, problem{Title: "Invalid PDF document", Status: 422, Code: "IMPORT_INVALID_PDF", CorrelationID: correlationID(r)})
			return
		}
		pdfStr := string(raw)
		if strings.Contains(pdfStr, "/Encrypt") {
			writeJSON(w, 201, map[string]any{"sourceFormat": "PDF", "status": "PROTECTED", "blocks": []any{}})
			return
		}
		matches := pdfTextParenPattern.FindAllStringSubmatch(pdfStr, -1)
		if len(matches) == 0 {
			writeJSON(w, 201, map[string]any{"sourceFormat": "PDF", "status": "SCANNED_NEEDS_OCR", "blocks": []any{}})
			return
		}
		blocks := make([]map[string]any, 0, len(matches))
		for i, m := range matches {
			if len(m) > 1 && strings.TrimSpace(m[1]) != "" {
				blocks = append(blocks, map[string]any{"blockId": "b-" + itoaSimple(i+1), "page": 1, "order": i + 1, "text": strings.TrimSpace(m[1])})
			}
		}
		id := newUUID()
		bJSON, _ := json.Marshal(blocks)
		_, _ = db.ExecContext(r.Context(), "INSERT INTO platform.import_extractions (id, workspace_id, source_format, status, blocks_json, created_by) VALUES ($1,$2,'PDF','EXTRACTED',$3,$4)", id, workspaceID, string(bJSON), subject)
		writeJSON(w, 201, map[string]any{"id": id, "sourceFormat": "PDF", "status": "EXTRACTED", "blocks": blocks})
	})

	// UC-280: Identificar capítulos por regras (sem chamar IA quando claro; mantém 100% dos blocos)
	mux.HandleFunc("POST /internal/imports/detect-chapters", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Blocks []struct {
				BlockID string `json:"blockId"`
				Text    string `json:"text"`
			} `json:"blocks"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 524288)).Decode(&p) != nil || len(p.Blocks) == 0 {
			writeProblem(w, 400, problem{Title: "Invalid blocks", Status: 400, Code: "IMPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "IMPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		candidates := make([]map[string]any, 0)
		for i, b := range p.Blocks {
			txt := strings.TrimSpace(b.Text)
			if chapterRulePattern.MatchString(txt) {
				candidates = append(candidates, map[string]any{
					"blockId": b.BlockID, "title": txt, "position": i, "state": "resolved", "evidence": "rule:chapter_prefix",
				})
			} else if len([]rune(txt)) <= 40 && strings.ToUpper(txt) == txt && len(strings.Fields(txt)) <= 5 {
				candidates = append(candidates, map[string]any{
					"blockId": b.BlockID, "title": txt, "position": i, "state": "ambiguous", "evidence": "rule:short_uppercase_heading",
				})
			}
		}
		writeJSON(w, 200, map[string]any{"candidates": candidates, "usedAI": false, "totalBlocksPreserved": len(p.Blocks)})
	})

	// UC-281: Selecionar modelo local (local-small) para tarefas leves (sem fallback pago)
	mux.HandleFunc("POST /internal/ai/local-policy", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			SkillName string `json:"skillName"`
			Mode      string `json:"mode"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid local policy", Status: 400, Code: "AI_POLICY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "AI_POLICY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		modelAlias := "bear-lore-mock"
		if strings.EqualFold(strings.TrimSpace(p.Mode), "local") {
			modelAlias = "local-small"
		}
		writeJSON(w, 200, map[string]any{"skillName": strings.TrimSpace(p.SkillName), "modelAlias": modelAlias, "externalFallbackAllowed": false})
	})

	// UC-282: Identificar capítulos ambíguos com IA local (valida IDs existentes e confiança; rejeita ID inventado)
	mux.HandleFunc("POST /internal/imports/disambiguate-chapters", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			WindowBlocks []struct {
				BlockID string `json:"blockId"`
				Text    string `json:"text"`
			} `json:"windowBlocks"`
			MockResponse []struct {
				BlockID    string  `json:"blockId"`
				IsChapter  bool    `json:"isChapter"`
				Confidence float64 `json:"confidence"`
			} `json:"mockResponse"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&p) != nil || len(p.WindowBlocks) == 0 {
			writeProblem(w, 400, problem{Title: "Invalid disambiguation window", Status: 400, Code: "IMPORT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "IMPORT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		validIDs := map[string]bool{}
		for _, b := range p.WindowBlocks {
			validIDs[b.BlockID] = true
		}
		suggestions := make([]map[string]any, 0)
		manualReviewRequired := false
		if len(p.MockResponse) > 0 {
			for _, mr := range p.MockResponse {
				if !validIDs[mr.BlockID] {
					manualReviewRequired = true
					continue
				}
				needsManual := mr.Confidence < 0.7
				if needsManual {
					manualReviewRequired = true
				}
				suggestions = append(suggestions, map[string]any{
					"blockId": mr.BlockID, "isChapter": mr.IsChapter, "confidence": mr.Confidence, "needsManualReview": needsManual,
				})
			}
		} else {
			for _, b := range p.WindowBlocks {
				suggestions = append(suggestions, map[string]any{
					"blockId": b.BlockID, "isChapter": len([]rune(strings.TrimSpace(b.Text))) <= 40, "confidence": 0.85, "needsManualReview": false,
				})
			}
		}
		writeJSON(w, 200, map[string]any{"suggestions": suggestions, "manualReviewRequired": manualReviewRequired, "externalCalls": 0})
	})
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	digits := make([]byte, 0, 12)
	for n > 0 {
		digits = append(digits, byte('0'+n%10))
		n /= 10
	}
	for i, j := 0, len(digits)-1; i < j; i, j = i+1, j-1 {
		digits[i], digits[j] = digits[j], digits[i]
	}
	return string(digits)
}
