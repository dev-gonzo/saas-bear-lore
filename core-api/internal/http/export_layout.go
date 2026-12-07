package http

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"net/http"
	"strconv"
	"strings"
)

type exportChapter struct {
	ID             string
	Title          string
	ContentJSON    []byte
	ChapterOpening *chapterOpeningSpec
}

type exportSection struct {
	BreakType string
	Layout    pageLayoutSpec
	Nodes     []tiptapNode
}

func loadExportChapters(r *http.Request, db *sql.DB, manuscriptID, workspaceID string, sectionIDs []string) (pageLayoutSpec, chapterOpeningSpec, []exportChapter, error) {
	defLayout := defaultPageLayout()
	defOpening := defaultChapterOpening()
	var rawL, rawO []byte
	if db.QueryRowContext(
		r.Context(),
		"SELECT default_layout, chapter_opening FROM platform.manuscript_layout_settings WHERE manuscript_id=$1 AND workspace_id=$2",
		manuscriptID, workspaceID,
	).Scan(&rawL, &rawO) == nil {
		_ = json.Unmarshal(rawL, &defLayout)
		_ = json.Unmarshal(rawO, &defOpening)
	}

	rows, err := db.QueryContext(
		r.Context(),
		`SELECT id::text, title, content_json, chapter_opening
		 FROM platform.manuscript_sections
		 WHERE manuscript_id=$1 AND workspace_id=$2 AND archived_at IS NULL AND section_type='CHAPTER'
		 ORDER BY position ASC, created_at ASC`,
		manuscriptID, workspaceID,
	)
	if err != nil {
		return defLayout, defOpening, nil, err
	}
	defer rows.Close()

	var allowed map[string]bool
	if len(sectionIDs) > 0 {
		allowed = make(map[string]bool, len(sectionIDs))
		for _, id := range sectionIDs {
			allowed[id] = true
		}
	}

	var chapters []exportChapter
	for rows.Next() {
		var ch exportChapter
		var rawChOpen []byte
		if rows.Scan(&ch.ID, &ch.Title, &ch.ContentJSON, &rawChOpen) == nil {
			if allowed != nil && !allowed[ch.ID] {
				continue
			}
			if len(rawChOpen) > 0 {
				var op chapterOpeningSpec
				if json.Unmarshal(rawChOpen, &op) == nil {
					ch.ChapterOpening = &op
				}
			}
			chapters = append(chapters, ch)
		}
	}
	return defLayout, defOpening, chapters, nil
}

func mergePageLayout(base pageLayoutSpec, raw map[string]any) pageLayoutSpec {
	if raw == nil {
		return base
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return base
	}
	var over pageLayoutSpec
	if json.Unmarshal(b, &over) != nil {
		return base
	}
	if over.VerticalAlignment != "" {
		base.VerticalAlignment = over.VerticalAlignment
	}
	if over.Orientation != "" {
		base.Orientation = over.Orientation
	}
	if over.PageSize.WidthMm >= 80 && over.PageSize.HeightMm >= 80 {
		base.PageSize = over.PageSize
	}
	if _, ok := raw["margins"]; ok {
		base.Margins = over.Margins
	}
	if v, ok := raw["headerVisible"].(bool); ok {
		base.HeaderVisible = v
	}
	if v, ok := raw["footerVisible"].(bool); ok {
		base.FooterVisible = v
	}
	if v, ok := raw["pageNumberVisible"].(bool); ok {
		base.PageNumberVisible = v
	}
	if v, ok := raw["restartPageNumbering"].(bool); ok {
		base.RestartPageNumbering = v
	}
	if _, ok := raw["headerFooter"]; ok && over.HeaderFooter != nil {
		base.HeaderFooter = over.HeaderFooter
	}
	if over.StartPageNumber > 0 {
		base.StartPageNumber = over.StartPageNumber
	}
	return base
}

func collectChapterSections(ch exportChapter, defLayout pageLayoutSpec, defOpening chapterOpeningSpec) []exportSection {
	opening := defOpening
	if ch.ChapterOpening != nil {
		opening = *ch.ChapterOpening
	}

	var doc struct {
		Type    string         `json:"type"`
		Attrs   map[string]any `json:"attrs"`
		Content []tiptapNode   `json:"content"`
	}
	_ = json.Unmarshal(ch.ContentJSON, &doc)

	initialLayout := defLayout
	if doc.Attrs != nil {
		if sl, ok := doc.Attrs["sectionLayout"].(map[string]any); ok {
			initialLayout = mergePageLayout(defLayout, sl)
		}
	}

	var sections []exportSection
	firstBreak := "next-page"
	if opening.StartOnOddPage {
		firstBreak = "odd-page"
	}

	if opening.Mode == "title-page" {
		titleLayout := initialLayout
		titleLayout.VerticalAlignment = "center"
		titleLayout.PageNumberVisible = false
		titleLayout.HeaderVisible = false
		titleLayout.FooterVisible = false
		var titleNodes []tiptapNode
		if opening.ShowTitle && ch.Title != "" {
			titleNodes = append(titleNodes, tiptapNode{
				Type:    "heading",
				Attrs:   map[string]any{"level": float64(1), "textAlign": "center"},
				Content: []tiptapNode{{Type: "text", Text: ch.Title}},
			})
		}
		if opening.ShowOrnament {
			titleNodes = append(titleNodes, tiptapNode{
				Type:    "paragraph",
				Attrs:   map[string]any{"textAlign": "center", "indent": false},
				Content: []tiptapNode{{Type: "text", Text: "*   *   *"}},
			})
		}
		sections = append(sections, exportSection{BreakType: firstBreak, Layout: titleLayout, Nodes: titleNodes})
		firstBreak = "next-page"
	}

	cur := exportSection{BreakType: firstBreak, Layout: initialLayout}
	for _, n := range doc.Content {
		if n.Type == "editorialBreak" {
			bt, _ := n.Attrs["breakType"].(string)
			if bt == "" || bt == "page" {
				cur.Nodes = append(cur.Nodes, n)
				continue
			}
			sections = append(sections, cur)
			nextLayout := defLayout
			if lm, ok := n.Attrs["layout"].(map[string]any); ok {
				nextLayout = mergePageLayout(defLayout, lm)
			}
			cur = exportSection{BreakType: bt, Layout: nextLayout}
			continue
		}
		cur.Nodes = append(cur.Nodes, n)
	}
	sections = append(sections, cur)
	return sections
}

func mmToTwips(mm float64) int {
	return int(math.Round(mm * 56.6929133858))
}

func writeDocxSectPr(buf *strings.Builder, s exportSection, includeHeaderFooter bool) {
	wMm, hMm := s.Layout.PageSize.WidthMm, s.Layout.PageSize.HeightMm
	if wMm < 80 {
		wMm = 140
	}
	if hMm < 80 {
		hMm = 210
	}
	orientAttr := ""
	if s.Layout.Orientation == "landscape" {
		if wMm < hMm {
			wMm, hMm = hMm, wMm
		}
		orientAttr = ` w:orient="landscape"`
	}

	buf.WriteString(`<w:sectPr>`)
	if includeHeaderFooter && (s.Layout.HeaderVisible || s.Layout.FooterVisible || s.Layout.PageNumberVisible) {
		if s.Layout.HeaderVisible {
			buf.WriteString(`<w:headerReference w:type="default" r:id="rIdHdr"/>`)
		}
		if s.Layout.FooterVisible || s.Layout.PageNumberVisible {
			buf.WriteString(`<w:footerReference w:type="default" r:id="rIdFtr"/>`)
		}
	}
	switch s.BreakType {
	case "continuous":
		buf.WriteString(`<w:type w:val="continuous"/>`)
	case "odd-page":
		buf.WriteString(`<w:type w:val="oddPage"/>`)
	case "even-page":
		buf.WriteString(`<w:type w:val="evenPage"/>`)
	default:
		buf.WriteString(`<w:type w:val="nextPage"/>`)
	}
	fmt.Fprintf(buf, `<w:pgSz w:w="%d" w:h="%d"%s/>`, mmToTwips(wMm), mmToTwips(hMm), orientAttr)
	fmt.Fprintf(buf, `<w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="708" w:footer="708" w:gutter="0"/>`,
		mmToTwips(s.Layout.Margins.Top), mmToTwips(s.Layout.Margins.Right), mmToTwips(s.Layout.Margins.Bottom), mmToTwips(s.Layout.Margins.Left))
	if s.Layout.RestartPageNumbering {
		start := s.Layout.StartPageNumber
		if start < 1 {
			start = 1
		}
		fmt.Fprintf(buf, `<w:pgNumType w:start="%d"/>`, start)
	}
	switch s.Layout.VerticalAlignment {
	case "center":
		buf.WriteString(`<w:vAlign w:val="center"/>`)
	case "bottom":
		buf.WriteString(`<w:vAlign w:val="bottom"/>`)
	case "justify":
		buf.WriteString(`<w:vAlign w:val="both"/>`)
	default:
		buf.WriteString(`<w:vAlign w:val="top"/>`)
	}
	if s.Layout.HeaderFooter == nil || (s.Layout.HeaderFooter.DifferentFirstPage && !s.Layout.HeaderFooter.ShowPageNumberOnFirstPage) {
		buf.WriteString(`<w:titlePg/>`)
	}
	buf.WriteString(`</w:sectPr>`)
}

func primaryFontName(fontFamily string) string {
	first := strings.TrimSpace(strings.Split(fontFamily, ",")[0])
	first = strings.Trim(first, `"' `)
	return first
}

func normalizeHexColor(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "#") {
		h := strings.TrimPrefix(s, "#")
		if len(h) == 3 {
			return strings.ToUpper(fmt.Sprintf("%c%c%c%c%c%c", h[0], h[0], h[1], h[1], h[2], h[2]))
		}
		if len(h) == 6 {
			return strings.ToUpper(h)
		}
	}
	if strings.HasPrefix(strings.ToLower(s), "rgb(") && strings.HasSuffix(s, ")") {
		inner := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(s), "rgb("), ")")
		parts := strings.Split(inner, ",")
		if len(parts) == 3 {
			r, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			g, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			b, err3 := strconv.Atoi(strings.TrimSpace(parts[2]))
			if err1 == nil && err2 == nil && err3 == nil {
				return fmt.Sprintf("%02X%02X%02X", r, g, b)
			}
		}
	}
	return ""
}

func parseColorRGB(raw string) (float64, float64, float64, bool) {
	hex := normalizeHexColor(raw)
	if len(hex) != 6 {
		return 0, 0, 0, false
	}
	r, err1 := strconv.ParseInt(hex[0:2], 16, 64)
	g, err2 := strconv.ParseInt(hex[2:4], 16, 64)
	b, err3 := strconv.ParseInt(hex[4:6], 16, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return float64(r) / 255.0, float64(g) / 255.0, float64(b) / 255.0, true
}

func pdfFontKeyFor(fontFamily string, bold, italic bool) string {
	lower := strings.ToLower(fontFamily)
	if strings.Contains(lower, "mono") || strings.Contains(lower, "courier") {
		return "/F7"
	}
	isSans := strings.Contains(lower, "sans") || strings.Contains(lower, "inter") ||
		strings.Contains(lower, "roboto") || strings.Contains(lower, "arial") ||
		strings.Contains(lower, "helvetica") || strings.Contains(lower, "calibri") ||
		strings.Contains(lower, "system-ui")
	if isSans {
		if bold {
			return "/F2"
		}
		if italic {
			return "/F6"
		}
		return "/F5"
	}
	if bold {
		return "/F4"
	}
	if italic {
		return "/F3"
	}
	return "/F1"
}

type runStyleDefaults struct {
	FontFamily string
	FontSizePt float64
	ColorHex   string
}

func writeDocxRuns(buf *strings.Builder, nodes []tiptapNode, defaults runStyleDefaults) {
	for _, n := range nodes {
		if n.Type == "hardBreak" {
			buf.WriteString(`<w:r><w:br/></w:r>`)
			continue
		}
		if n.Type != "text" {
			writeDocxRuns(buf, n.Content, defaults)
			continue
		}
		buf.WriteString(`<w:r>`)
		bold, italic, underline := false, false, false
		fontFamily := defaults.FontFamily
		fontSizePt := defaults.FontSizePt
		colorHex := defaults.ColorHex
		for _, m := range n.Marks {
			switch m.Type {
			case "bold":
				bold = true
			case "italic":
				italic = true
			case "underline":
				underline = true
			case "inlineTextStyle":
				if ff, ok := m.Attrs["fontFamily"].(string); ok && ff != "" {
					if name := primaryFontName(ff); name != "" {
						fontFamily = name
					}
				}
				if sz, ok := m.Attrs["fontSizePt"].(float64); ok && sz > 0 {
					fontSizePt = sz
				}
				if c, ok := m.Attrs["color"].(string); ok && c != "" {
					if hx := normalizeHexColor(c); hx != "" {
						colorHex = hx
					}
				}
			}
		}
		if bold || italic || underline || fontFamily != "" || fontSizePt > 0 || colorHex != "" {
			buf.WriteString(`<w:rPr>`)
			if fontFamily != "" {
				escFont := html.EscapeString(fontFamily)
				fmt.Fprintf(buf, `<w:rFonts w:ascii="%s" w:hAnsi="%s"/>`, escFont, escFont)
			}
			if bold {
				buf.WriteString(`<w:b/>`)
			}
			if italic {
				buf.WriteString(`<w:i/>`)
			}
			if underline {
				buf.WriteString(`<w:u w:val="single"/>`)
			}
			if fontSizePt > 0 {
				halfPt := int(math.Round(fontSizePt * 2))
				fmt.Fprintf(buf, `<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, halfPt, halfPt)
			}
			if colorHex != "" {
				fmt.Fprintf(buf, `<w:color w:val="%s"/>`, colorHex)
			}
			buf.WriteString(`</w:rPr>`)
		}
		buf.WriteString(`<w:t xml:space="preserve">`)
		buf.WriteString(html.EscapeString(n.Text))
		buf.WriteString(`</w:t></w:r>`)
	}
}

func loadWorkMeta(r *http.Request, db *sql.DB, manuscriptID, workspaceID string) (string, string) {
	var title, authors string
	_ = db.QueryRowContext(
		r.Context(),
		`SELECT COALESCE(w.title, ''), COALESCE(array_to_string(w.authors, ', '), '')
		 FROM platform.manuscripts m
		 JOIN platform.works w ON w.id = m.work_id
		 WHERE m.id=$1 AND m.workspace_id=$2`,
		manuscriptID, workspaceID,
	).Scan(&title, &authors)
	return strings.TrimSpace(title), strings.TrimSpace(authors)
}

func resolveExportHeaderText(layout pageLayoutSpec, workTitle, workAuthors, chapterTitle string, logicalNum int, isFirstChapterPage bool) string {
	if !layout.HeaderVisible {
		return ""
	}
	hf := layout.HeaderFooter
	diffFirst := true
	diffOddEven := true
	showFirstNum := false
	firstSlot := "none"
	oddSlot := "workTitle"
	evenSlot := "chapterTitle"
	numPos := "footer"
	prefix := ""
	suffix := ""
	if hf != nil {
		diffFirst = hf.DifferentFirstPage
		diffOddEven = hf.DifferentOddEven
		showFirstNum = hf.ShowPageNumberOnFirstPage
		if hf.FirstPageHeader != "" {
			firstSlot = hf.FirstPageHeader
		}
		if hf.OddHeader != "" {
			oddSlot = hf.OddHeader
		}
		if hf.EvenHeader != "" {
			evenSlot = hf.EvenHeader
		}
		if hf.PageNumberPosition != "" {
			numPos = hf.PageNumberPosition
		}
		prefix = hf.PageNumberPrefix
		suffix = hf.PageNumberSuffix
	}
	slot := oddSlot
	customText := ""
	if hf != nil {
		customText = hf.OddHeaderCustom
	}
	if isFirstChapterPage && diffFirst {
		slot = firstSlot
		if hf != nil {
			customText = hf.FirstPageHeaderCustom
		}
	} else if diffOddEven && logicalNum%2 == 0 {
		slot = evenSlot
		if hf != nil {
			customText = hf.EvenHeaderCustom
		}
	}
	numLabel := fmt.Sprintf("%s%d%s", prefix, logicalNum, suffix)
	base := resolveExportSlotText(slot, customText, workTitle, workAuthors, chapterTitle, logicalNum)
	if slot == "pageNumber" {
		base = numLabel
	}
	hideFirstNum := isFirstChapterPage && diffFirst && !showFirstNum
	showNum := layout.PageNumberVisible && !hideFirstNum
	if numPos == "header" && slot != "pageNumber" && showNum {
		if base != "" {
			return base + " - " + numLabel
		}
		return numLabel
	}
	return base
}

func resolveExportSlotText(slot, customText, workTitle, workAuthors, chapterTitle string, logicalNum int) string {
	switch slot {
	case "workTitle":
		return strings.TrimSpace(workTitle)
	case "author":
		return strings.TrimSpace(workAuthors)
	case "chapterTitle":
		return strings.TrimSpace(chapterTitle)
	case "pageNumber":
		return strconv.Itoa(logicalNum)
	case "custom":
		out := strings.TrimSpace(customText)
		out = strings.ReplaceAll(out, "{obra}", strings.TrimSpace(workTitle))
		out = strings.ReplaceAll(out, "{autor}", strings.TrimSpace(workAuthors))
		out = strings.ReplaceAll(out, "{capitulo}", strings.TrimSpace(chapterTitle))
		out = strings.ReplaceAll(out, "{pagina}", strconv.Itoa(logicalNum))
		return out
	default:
		return ""
	}
}

func resolveExportFooterAlign(layout pageLayoutSpec, logicalNum int) string {
	if layout.HeaderFooter == nil || layout.HeaderFooter.FooterAlign == "" {
		return "center"
	}
	return resolveAlignString(layout.HeaderFooter.FooterAlign, logicalNum)
}

func resolveAlignString(align string, logicalNum int) string {
	switch align {
	case "left", "center", "right":
		return align
	case "mirrored":
		if logicalNum%2 == 0 {
			return "left"
		}
		return "right"
	default:
		return "center"
	}
}

func resolveExportFooterText(layout pageLayoutSpec, workTitle, workAuthors, chapterTitle string, logicalNum int, isFirstChapterPage bool) string {
	if !layout.FooterVisible && !layout.PageNumberVisible {
		return ""
	}
	if layout.HeaderFooter == nil {
		if layout.PageNumberVisible {
			return strconv.Itoa(logicalNum)
		}
		return ""
	}
	hf := layout.HeaderFooter
	slot := hf.FooterContent
	custom := hf.FooterCustom
	if isFirstChapterPage && hf.DifferentFirstPage && hf.FirstPageFooter != "" {
		slot = hf.FirstPageFooter
		custom = hf.FirstPageFooterCustom
	} else if hf.DifferentOddEven && logicalNum%2 == 0 && hf.EvenFooter != "" {
		slot = hf.EvenFooter
		custom = hf.EvenFooterCustom
	}
	base := ""
	if layout.FooterVisible {
		base = resolveExportSlotText(slot, custom, workTitle, workAuthors, chapterTitle, logicalNum)
	}
	hideFirstNum := isFirstChapterPage && hf.DifferentFirstPage && !hf.ShowPageNumberOnFirstPage
	showNum := layout.PageNumberVisible && !hideFirstNum && hf.PageNumberPosition == "footer" && slot != "pageNumber"
	if showNum {
		numStr := hf.PageNumberPrefix + strconv.Itoa(logicalNum) + hf.PageNumberSuffix
		if base != "" {
			return base + " · " + numStr
		}
		return numStr
	}
	return base
}

func resolveExportHeaderAlign(layout pageLayoutSpec, logicalNum int) string {
	if layout.HeaderFooter == nil || layout.HeaderFooter.HeaderAlign == "" {
		return "center"
	}
	switch layout.HeaderFooter.HeaderAlign {
	case "left", "center", "right":
		return layout.HeaderFooter.HeaderAlign
	case "mirrored":
		if logicalNum%2 == 0 {
			return "left"
		}
		return "right"
	default:
		return "center"
	}
}

func buildStructuredDocxBytes(r *http.Request, db *sql.DB, manuscriptID, workspaceID string, sectionIDs []string) ([]byte, error) {
	defLayout, defOpening, chapters, err := loadExportChapters(r, db, manuscriptID, workspaceID, sectionIDs)
	if err != nil || len(chapters) == 0 {
		return nil, sql.ErrNoRows
	}
	workTitle, workAuthors := loadWorkMeta(r, db, manuscriptID, workspaceID)

	var allSections []exportSection
	anyMirrored := defLayout.Margins.Mirrored
	for _, ch := range chapters {
		secs := collectChapterSections(ch, defLayout, defOpening)
		for _, s := range secs {
			if s.Layout.Margins.Mirrored {
				anyMirrored = true
			}
			allSections = append(allSections, s)
		}
	}
	if len(allSections) == 0 {
		allSections = append(allSections, exportSection{BreakType: "next-page", Layout: defLayout})
	}

	var bodyXML strings.Builder
	bodyXML.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><w:body>`)

	for sIdx, sec := range allSections {
		for _, n := range sec.Nodes {
			if n.Type == "editorialBreak" {
				bodyXML.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
				continue
			}
			if n.Type == "horizontalRule" {
				bodyXML.WriteString(`<w:p><w:pPr><w:jc w:val="center"/><w:spacing w:before="240" w:after="240"/></w:pPr><w:r><w:t>⁕   ⁕   ⁕</w:t></w:r></w:p>`)
				continue
			}

			bodyXML.WriteString(`<w:p><w:pPr>`)
			if n.Type == "heading" {
				lvl := 1
				if v, ok := n.Attrs["level"].(float64); ok && v >= 1 && v <= 3 {
					lvl = int(v)
				}
				fmt.Fprintf(&bodyXML, `<w:pStyle w:val="Heading%d"/>`, lvl)
			} else {
				litStyle, _ := n.Attrs["literaryStyle"].(string)
				switch litStyle {
				case "subtitle":
					bodyXML.WriteString(`<w:pStyle w:val="Subtitle"/>`)
				case "quote", "epigraph":
					bodyXML.WriteString(`<w:pStyle w:val="Quote"/>`)
				default:
					bodyXML.WriteString(`<w:pStyle w:val="Normal"/>`)
				}
				if ind, ok := n.Attrs["indent"].(bool); ok && !ind {
					bodyXML.WriteString(`<w:ind w:firstLine="0"/>`)
				} else if litStyle == "" || litStyle == "body" {
					bodyXML.WriteString(`<w:ind w:firstLine="425"/>`)
				}
			}

			align, _ := n.Attrs["textAlign"].(string)
			if align == "" && n.Type != "heading" {
				litStyle, _ := n.Attrs["literaryStyle"].(string)
				if litStyle == "" || litStyle == "body" || litStyle == "first-paragraph" || litStyle == "quote" || litStyle == "letter" {
					align = "justify"
				}
			}
			switch align {
			case "center":
				bodyXML.WriteString(`<w:jc w:val="center"/>`)
			case "right":
				bodyXML.WriteString(`<w:jc w:val="right"/>`)
			case "justify":
				bodyXML.WriteString(`<w:jc w:val="both"/>`)
			case "left":
				bodyXML.WriteString(`<w:jc w:val="left"/>`)
			}

			lh, hasLH := n.Attrs["lineHeight"].(float64)
			gapPt, hasGapPt := n.Attrs["spaceAfterPt"].(float64)
			gapRem, hasGapRem := n.Attrs["spaceAfterRem"].(float64)
			if (hasLH && lh > 0) || hasGapPt || hasGapRem {
				bodyXML.WriteString(`<w:spacing`)
				if hasLH && lh > 0 {
					fmt.Fprintf(&bodyXML, ` w:line="%d" w:lineRule="auto"`, int(math.Round(lh*240)))
				}
				if hasGapPt {
					fmt.Fprintf(&bodyXML, ` w:after="%d"`, int(math.Round(gapPt*20)))
				} else if hasGapRem {
					fmt.Fprintf(&bodyXML, ` w:after="%d"`, int(math.Round(gapRem*240)))
				}
				bodyXML.WriteString(`/>`)
			}

			var runDef runStyleDefaults
			if ff, ok := n.Attrs["fontFamily"].(string); ok && ff != "" {
				runDef.FontFamily = primaryFontName(ff)
			}
			if sz, ok := n.Attrs["fontSizePt"].(float64); ok && sz > 0 {
				runDef.FontSizePt = sz
			}
			if tc, ok := n.Attrs["textColor"].(string); ok && tc != "" {
				runDef.ColorHex = normalizeHexColor(tc)
			}

			bodyXML.WriteString(`</w:pPr>`)
			writeDocxRuns(&bodyXML, n.Content, runDef)
			bodyXML.WriteString(`</w:p>`)
		}
		if sIdx < len(allSections)-1 {
			bodyXML.WriteString(`<w:p><w:pPr>`)
			writeDocxSectPr(&bodyXML, sec, true)
			bodyXML.WriteString(`</w:pPr></w:p>`)
		} else {
			writeDocxSectPr(&bodyXML, sec, true)
		}
	}
	bodyXML.WriteString(`</w:body></w:document>`)

	stylesXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:style w:type="paragraph" w:default="1" w:styleId="Normal">
    <w:name w:val="Normal"/>
    <w:pPr><w:spacing w:after="160" w:line="360" w:lineRule="auto"/></w:pPr>
    <w:rPr><w:rFonts w:ascii="Georgia" w:hAnsi="Georgia"/><w:sz w:val="24"/></w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Heading1">
    <w:name w:val="heading 1"/>
    <w:basedOn w:val="Normal"/>
    <w:next w:val="Normal"/>
    <w:pPr><w:keepNext/><w:spacing w:before="320" w:after="180"/><w:jc w:val="center"/></w:pPr>
    <w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri"/><w:b/><w:sz w:val="36"/></w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Heading2">
    <w:name w:val="heading 2"/>
    <w:basedOn w:val="Normal"/>
    <w:next w:val="Normal"/>
    <w:pPr><w:keepNext/><w:spacing w:before="280" w:after="140"/></w:pPr>
    <w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri"/><w:b/><w:sz w:val="28"/></w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Heading3">
    <w:name w:val="heading 3"/>
    <w:basedOn w:val="Normal"/>
    <w:next w:val="Normal"/>
    <w:pPr><w:keepNext/><w:spacing w:before="220" w:after="100"/></w:pPr>
    <w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri"/><w:b/><w:sz w:val="24"/></w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Subtitle">
    <w:name w:val="Subtitle"/>
    <w:basedOn w:val="Normal"/>
    <w:pPr><w:jc w:val="center"/><w:spacing w:after="200"/></w:pPr>
    <w:rPr><w:i/><w:sz w:val="26"/></w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Quote">
    <w:name w:val="Quote"/>
    <w:basedOn w:val="Normal"/>
    <w:pPr><w:ind w:left="720" w:right="720"/><w:spacing w:before="120" w:after="160"/></w:pPr>
    <w:rPr><w:i/></w:rPr>
  </w:style>
</w:styles>`

	settingsXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:settings xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`
	if anyMirrored {
		settingsXML += `<w:mirrorMargins/>`
	}
	settingsXML += `</w:settings>`

	hdrText := ""
	if defLayout.HeaderVisible {
		if defLayout.HeaderFooter != nil && defLayout.HeaderFooter.OddHeader == "custom" {
			hdrText = html.EscapeString(resolveExportSlotText("custom", defLayout.HeaderFooter.OddHeaderCustom, workTitle, workAuthors, "", 1))
		} else {
			hdrText = html.EscapeString(workTitle)
		}
	}
	hdrAlign := resolveExportHeaderAlign(defLayout, 1)
	if defLayout.HeaderFooter != nil && defLayout.HeaderFooter.HeaderAlign == "mirrored" {
		hdrAlign = "right"
	}
	hdrColor := "666666"
	hdrSz := 18
	var hdrRPr strings.Builder
	if defLayout.HeaderFooter != nil {
		hf := defLayout.HeaderFooter
		if c := strings.TrimPrefix(strings.TrimSpace(hf.HeaderColor), "#"); len(c) == 6 {
			hdrColor = strings.ToUpper(c)
		}
		if hf.HeaderFontSizePt >= 6 && hf.HeaderFontSizePt <= 24 {
			hdrSz = int(math.Round(hf.HeaderFontSizePt * 2))
		}
		if fontName := primaryFontName(hf.HeaderFontFamily); fontName != "" {
			hdrRPr.WriteString(fmt.Sprintf(`<w:rFonts w:ascii="%s" w:hAnsi="%s"/>`, html.EscapeString(fontName), html.EscapeString(fontName)))
		}
		if hf.HeaderBold {
			hdrRPr.WriteString(`<w:b/>`)
		}
		if hf.HeaderItalic {
			hdrRPr.WriteString(`<w:i/>`)
		}
		if hf.HeaderUnderline {
			hdrRPr.WriteString(`<w:u w:val="single"/>`)
		}
		if hf.HeaderUppercase {
			hdrRPr.WriteString(`<w:caps/>`)
			hdrText = html.EscapeString(strings.ToUpper(workTitle))
		}
	}
	hdrRPr.WriteString(fmt.Sprintf(`<w:color w:val="%s"/><w:sz w:val="%d"/>`, hdrColor, hdrSz))
	headerXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:hdr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:p><w:pPr><w:jc w:val="%s"/></w:pPr><w:r><w:rPr>%s</w:rPr><w:t xml:space="preserve">%s</w:t></w:r></w:p></w:hdr>`, hdrAlign, hdrRPr.String(), hdrText)
	ftrAlign := resolveExportFooterAlign(defLayout, 1)
	if defLayout.HeaderFooter != nil && defLayout.HeaderFooter.FooterAlign == "mirrored" {
		ftrAlign = "right"
	}
	ftrColor := "666666"
	ftrSz := 18
	var ftrRPr strings.Builder
	ftrCustomText := ""
	ftrShowPageField := true
	if defLayout.HeaderFooter != nil {
		hf := defLayout.HeaderFooter
		if c := strings.TrimPrefix(strings.TrimSpace(hf.FooterColor), "#"); len(c) == 6 {
			ftrColor = strings.ToUpper(c)
		}
		if hf.FooterFontSizePt >= 6 && hf.FooterFontSizePt <= 24 {
			ftrSz = int(math.Round(hf.FooterFontSizePt * 2))
		}
		if fontName := primaryFontName(hf.FooterFontFamily); fontName != "" {
			ftrRPr.WriteString(fmt.Sprintf(`<w:rFonts w:ascii="%s" w:hAnsi="%s"/>`, html.EscapeString(fontName), html.EscapeString(fontName)))
		}
		if hf.FooterBold {
			ftrRPr.WriteString(`<w:b/>`)
		}
		if hf.FooterItalic {
			ftrRPr.WriteString(`<w:i/>`)
		}
		if hf.FooterUnderline {
			ftrRPr.WriteString(`<w:u w:val="single"/>`)
		}
		if hf.FooterUppercase {
			ftrRPr.WriteString(`<w:caps/>`)
		}
		if hf.FooterContent != "" && hf.FooterContent != "none" && hf.FooterContent != "pageNumber" {
			txt := resolveExportSlotText(hf.FooterContent, hf.FooterCustom, workTitle, workAuthors, "", 1)
			if hf.FooterUppercase {
				txt = strings.ToUpper(txt)
			}
			ftrCustomText = html.EscapeString(txt)
		}
		if hf.PageNumberPosition != "footer" && hf.FooterContent != "pageNumber" {
			ftrShowPageField = false
		}
	}
	ftrRPr.WriteString(fmt.Sprintf(`<w:color w:val="%s"/><w:sz w:val="%d"/>`, ftrColor, ftrSz))
	var ftrRuns strings.Builder
	if ftrCustomText != "" {
		prefix := ftrCustomText
		if ftrShowPageField {
			prefix += " · "
		}
		ftrRuns.WriteString(fmt.Sprintf(`<w:r><w:rPr>%s</w:rPr><w:t xml:space="preserve">%s</w:t></w:r>`, ftrRPr.String(), prefix))
	}
	if ftrShowPageField {
		ftrRuns.WriteString(fmt.Sprintf(`<w:r><w:rPr>%s</w:rPr><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:rPr>%s</w:rPr><w:instrText xml:space="preserve"> PAGE </w:instrText></w:r><w:r><w:rPr>%s</w:rPr><w:fldChar w:fldCharType="end"/></w:r>`, ftrRPr.String(), ftrRPr.String(), ftrRPr.String()))
	}
	footerXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:p><w:pPr><w:jc w:val="%s"/></w:pPr>%s</w:p></w:ftr>`, ftrAlign, ftrRuns.String())

	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/><Override PartName="/word/settings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"/><Override PartName="/word/header1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"/><Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/></Types>`,
		"_rels/.rels":                  `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/_rels/document.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdSty" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/><Relationship Id="rIdSet" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/settings" Target="settings.xml"/><Relationship Id="rIdHdr" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/header" Target="header1.xml"/><Relationship Id="rIdFtr" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/></Relationships>`,
		"word/document.xml":            bodyXML.String(),
		"word/styles.xml":              stylesXML,
		"word/settings.xml":            settingsXML,
		"word/header1.xml":             headerXML,
		"word/footer1.xml":             footerXML,
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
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

func mmToPt(mm float64) float64 {
	return mm * 2.8346456693
}

func extractNodePlainText(n tiptapNode) string {
	if n.Type == "text" {
		return n.Text
	}
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(extractNodePlainText(c))
	}
	return b.String()
}

func utf8ToWinAnsi(s string) string {
	var out bytes.Buffer
	for _, r := range s {
		switch {
		case r >= 0x20 && r <= 0x7E:
			b := byte(r)
			if b == '\\' || b == '(' || b == ')' {
				out.WriteByte('\\')
			}
			out.WriteByte(b)
		case r >= 0xA0 && r <= 0xFF:
			out.WriteByte(byte(r))
		case r == 0x2014: // em-dash —
			out.WriteByte(0x97)
		case r == 0x2013: // en-dash –
			out.WriteByte(0x96)
		case r == 0x2018: // ‘
			out.WriteByte(0x91)
		case r == 0x2019: // ’
			out.WriteByte(0x92)
		case r == 0x201C: // “
			out.WriteByte(0x93)
		case r == 0x201D: // ”
			out.WriteByte(0x94)
		case r == 0x2026: // …
			out.WriteByte(0x85)
		case r == 0x2022 || r == 0x2055: // • / ⁕
			out.WriteByte(0x95)
		default:
			out.WriteByte('?')
		}
	}
	return out.String()
}

// Standard Adobe Type1 character widths (1/1000 em) for Times-Roman & Helvetica
var timesWidthTable = map[byte]int{
	' ': 250, '!': 333, '"': 408, '#': 500, '$': 500, '%': 833, '&': 778, '\'': 180,
	'(': 333, ')': 333, '*': 500, '+': 564, ',': 250, '-': 333, '.': 250, '/': 278,
	'0': 500, '1': 500, '2': 500, '3': 500, '4': 500, '5': 500, '6': 500, '7': 500,
	'8': 500, '9': 500, ':': 278, ';': 278, '<': 564, '=': 564, '>': 564, '?': 444,
	'@': 921, 'A': 722, 'B': 667, 'C': 667, 'D': 722, 'E': 611, 'F': 556, 'G': 722,
	'H': 722, 'I': 333, 'J': 389, 'K': 722, 'L': 611, 'M': 889, 'N': 722, 'O': 722,
	'P': 556, 'Q': 722, 'R': 667, 'S': 556, 'T': 611, 'U': 722, 'V': 722, 'W': 944,
	'X': 722, 'Y': 722, 'Z': 611, '[': 333, '\\': 278, ']': 333, '^': 469, '_': 500,
	'`': 333, 'a': 444, 'b': 500, 'c': 444, 'd': 500, 'e': 444, 'f': 333, 'g': 500,
	'h': 500, 'i': 278, 'j': 278, 'k': 500, 'l': 278, 'm': 778, 'n': 500, 'o': 500,
	'p': 500, 'q': 500, 'r': 333, 's': 389, 't': 278, 'u': 500, 'v': 500, 'w': 722,
	'x': 500, 'y': 500, 'z': 444, '{': 480, '|': 200, '}': 480, '~': 541,
	0x93: 444, 0x94: 444, 0x96: 500, 0x97: 1000, // curly quotes, en-dash, em-dash in WinAnsi
	0xE1: 444, 0xE0: 444, 0xE2: 444, 0xE3: 444, 0xE9: 444, 0xEA: 444, 0xED: 278,
	0xF3: 500, 0xF4: 500, 0xF5: 500, 0xFA: 500, 0xE7: 444,
	0xC1: 722, 0xC0: 722, 0xC2: 722, 0xC3: 722, 0xC9: 611, 0xCA: 611, 0xCD: 333,
	0xD3: 722, 0xD4: 722, 0xD5: 722, 0xDA: 722, 0xC7: 667,
}

func measurePdfTextWidthPt(text, fontKey string, fontSize float64) float64 {
	if fontKey == "/F7" {
		return float64(len([]rune(text))) * fontSize * 0.600
	}
	scale := 1.0
	if fontKey == "/F4" || fontKey == "/F2" {
		scale = 1.05
	}
	if fontKey == "/F5" || fontKey == "/F2" || fontKey == "/F6" {
		scale *= 1.04
	}
	total := 0
	for _, r := range text {
		b := byte(r)
		if r == '“' || r == '”' {
			b = 0x93
		} else if r == '–' {
			b = 0x96
		} else if r == '—' {
			b = 0x97
		} else if r > 255 {
			b = 'a'
		}
		if w, ok := timesWidthTable[b]; ok {
			total += w
		} else if r >= 'A' && r <= 'Z' {
			total += 667
		} else {
			total += 480
		}
	}
	return (float64(total) / 1000.0) * fontSize * scale
}

func approxTextWidthPt(text string, fontSize float64, bold bool) float64 {
	fk := "/F1"
	if bold {
		fk = "/F4"
	}
	return measurePdfTextWidthPt(text, fk, fontSize)
}

func wrapParagraphWords(text string, maxWidthPt, firstIndentPt, fontSize float64, bold bool) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := ""
	avail := math.Max(40, maxWidthPt-firstIndentPt)
	for _, w := range words {
		candidate := w
		if cur != "" {
			candidate = cur + " " + w
		}
		if cur != "" && approxTextWidthPt(candidate, fontSize, bold) > avail {
			lines = append(lines, cur)
			cur = w
			avail = math.Max(40, maxWidthPt)
		} else {
			cur = candidate
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func buildStructuredPdfBytes(r *http.Request, db *sql.DB, manuscriptID, workspaceID string, sectionIDs []string) ([]byte, error) {
	defLayout, defOpening, chapters, err := loadExportChapters(r, db, manuscriptID, workspaceID, sectionIDs)
	if err != nil || len(chapters) == 0 {
		return nil, sql.ErrNoRows
	}
	workTitle, workAuthors := loadWorkMeta(r, db, manuscriptID, workspaceID)

	type pdfRun struct {
		Text     string
		FontKey  string
		FontSize float64
		Bold     bool
		ColorRGB string
	}

	type pdfLine struct {
		Runs       []pdfRun
		Align      string
		LineH      float64
		IndentPt   float64
		GapAfter   float64
		IsLastLine bool
	}

	type pdfPage struct {
		WidthPt     float64
		HeightPt    float64
		MarginTop   float64
		MarginBot   float64
		MarginLeft  float64
		MarginRight float64
		VAlign      string
		ShowNumber  bool
		PageNumber      int
		HeaderText      string
		HeaderAlign     string
		HeaderFontKey   string
		HeaderFontSize  float64
		HeaderColor     string
		HeaderUnderline bool
		FooterText      string
		FooterAlign     string
		FooterFontKey   string
		FooterFontSize  float64
		FooterColor     string
		FooterUnderline bool
		Lines           []pdfLine
	}

	var pages []pdfPage
	logicalNum := 1

	newPageFromSec := func(sec exportSection, physIdx int, logNum int) pdfPage {
		wMm, hMm := sec.Layout.PageSize.WidthMm, sec.Layout.PageSize.HeightMm
		if wMm < 80 {
			wMm = 140
		}
		if hMm < 80 {
			hMm = 210
		}
		if sec.Layout.Orientation == "landscape" && wMm < hMm {
			wMm, hMm = hMm, wMm
		}
		wPt, hPt := mmToPt(wMm), mmToPt(hMm)
		mTop, mBot := mmToPt(sec.Layout.Margins.Top), mmToPt(sec.Layout.Margins.Bottom)
		mLeft := mmToPt(sec.Layout.Margins.Left)
		mRight := mmToPt(sec.Layout.Margins.Right)
		if sec.Layout.Margins.Mirrored && physIdx%2 == 0 {
			mLeft, mRight = mRight, mLeft
		}
		return pdfPage{
			WidthPt:     wPt,
			HeightPt:    hPt,
			MarginTop:   mTop,
			MarginBot:   mBot,
			MarginLeft:  mLeft,
			MarginRight: mRight,
			VAlign:      sec.Layout.VerticalAlignment,
			ShowNumber:  sec.Layout.PageNumberVisible,
			PageNumber:  logNum,
		}
	}

	for _, ch := range chapters {
		isFirstChapterPage := true
		secs := collectChapterSections(ch, defLayout, defOpening)
		for _, sec := range secs {
			if sec.Layout.RestartPageNumbering {
				logicalNum = sec.Layout.StartPageNumber
				if logicalNum < 1 {
					logicalNum = 1
				}
			}
			hideFirst := sec.Layout.HeaderFooter == nil || (sec.Layout.HeaderFooter.DifferentFirstPage && !sec.Layout.HeaderFooter.ShowPageNumberOnFirstPage)
			nextPhysical := len(pages) + 1
			if (sec.BreakType == "odd-page" && nextPhysical%2 == 0) || (sec.BreakType == "even-page" && nextPhysical%2 == 1) {
				blank := newPageFromSec(sec, nextPhysical, logicalNum)
				blank.ShowNumber = false
				pages = append(pages, blank)
				logicalNum++
			}

			curPage := newPageFromSec(sec, len(pages)+1, logicalNum)
			if isFirstChapterPage && hideFirst {
				curPage.ShowNumber = false
			}
			curPage.HeaderText = resolveExportHeaderText(sec.Layout, workTitle, workAuthors, ch.Title, logicalNum, isFirstChapterPage)
			curPage.HeaderAlign = resolveExportHeaderAlign(sec.Layout, logicalNum)
			curPage.HeaderFontKey = "/F1"
			curPage.HeaderFontSize = 9.0
			curPage.HeaderColor = "#666666"
			if sec.Layout.HeaderFooter != nil {
				hf := sec.Layout.HeaderFooter
				curPage.HeaderFontKey = pdfFontKeyFor(hf.HeaderFontFamily, hf.HeaderBold, hf.HeaderItalic)
				if hf.HeaderFontSizePt >= 6 && hf.HeaderFontSizePt <= 24 {
					curPage.HeaderFontSize = hf.HeaderFontSizePt
				}
				if strings.TrimSpace(hf.HeaderColor) != "" {
					curPage.HeaderColor = hf.HeaderColor
				}
				curPage.HeaderUnderline = hf.HeaderUnderline
				if hf.HeaderUppercase && curPage.HeaderText != "" {
					curPage.HeaderText = strings.ToUpper(curPage.HeaderText)
				}
			}
			curPage.FooterText = resolveExportFooterText(sec.Layout, workTitle, workAuthors, ch.Title, logicalNum, isFirstChapterPage)
			curPage.FooterAlign = resolveExportFooterAlign(sec.Layout, logicalNum)
			curPage.FooterFontKey = "/F1"
			curPage.FooterFontSize = 9.0
			curPage.FooterColor = "#666666"
			if sec.Layout.HeaderFooter != nil {
				hf := sec.Layout.HeaderFooter
				curPage.FooterFontKey = pdfFontKeyFor(hf.FooterFontFamily, hf.FooterBold, hf.FooterItalic)
				if hf.FooterFontSizePt >= 6 && hf.FooterFontSizePt <= 24 {
					curPage.FooterFontSize = hf.FooterFontSizePt
				}
				if strings.TrimSpace(hf.FooterColor) != "" {
					curPage.FooterColor = hf.FooterColor
				}
				curPage.FooterUnderline = hf.FooterUnderline
				if hf.FooterUppercase && curPage.FooterText != "" {
					curPage.FooterText = strings.ToUpper(curPage.FooterText)
				}
			}
			isFirstChapterPage = false
			usableH := math.Max(30, curPage.HeightPt-curPage.MarginTop-curPage.MarginBot)
			usedH := 0.0

			pushLine := func(ln pdfLine) {
				if usedH+ln.LineH > usableH && len(curPage.Lines) > 0 {
					pages = append(pages, curPage)
					logicalNum++
					curPage = newPageFromSec(sec, len(pages)+1, logicalNum)
					curPage.HeaderText = resolveExportHeaderText(sec.Layout, workTitle, workAuthors, ch.Title, logicalNum, false)
					curPage.HeaderAlign = resolveExportHeaderAlign(sec.Layout, logicalNum)
					curPage.HeaderFontKey = "/F1"
					curPage.HeaderFontSize = 9.0
					curPage.HeaderColor = "#666666"
					if sec.Layout.HeaderFooter != nil {
						hf := sec.Layout.HeaderFooter
						curPage.HeaderFontKey = pdfFontKeyFor(hf.HeaderFontFamily, hf.HeaderBold, hf.HeaderItalic)
						if hf.HeaderFontSizePt >= 6 && hf.HeaderFontSizePt <= 24 {
							curPage.HeaderFontSize = hf.HeaderFontSizePt
						}
						if strings.TrimSpace(hf.HeaderColor) != "" {
							curPage.HeaderColor = hf.HeaderColor
						}
						curPage.HeaderUnderline = hf.HeaderUnderline
						if hf.HeaderUppercase && curPage.HeaderText != "" {
							curPage.HeaderText = strings.ToUpper(curPage.HeaderText)
						}
					}
					curPage.FooterText = resolveExportFooterText(sec.Layout, workTitle, workAuthors, ch.Title, logicalNum, false)
					curPage.FooterAlign = resolveExportFooterAlign(sec.Layout, logicalNum)
					curPage.FooterFontKey = "/F1"
					curPage.FooterFontSize = 9.0
					curPage.FooterColor = "#666666"
					if sec.Layout.HeaderFooter != nil {
						hf := sec.Layout.HeaderFooter
						curPage.FooterFontKey = pdfFontKeyFor(hf.FooterFontFamily, hf.FooterBold, hf.FooterItalic)
						if hf.FooterFontSizePt >= 6 && hf.FooterFontSizePt <= 24 {
							curPage.FooterFontSize = hf.FooterFontSizePt
						}
						if strings.TrimSpace(hf.FooterColor) != "" {
							curPage.FooterColor = hf.FooterColor
						}
						curPage.FooterUnderline = hf.FooterUnderline
						if hf.FooterUppercase && curPage.FooterText != "" {
							curPage.FooterText = strings.ToUpper(curPage.FooterText)
						}
					}
					usableH = math.Max(30, curPage.HeightPt-curPage.MarginTop-curPage.MarginBot)
					usedH = 0
				}
				curPage.Lines = append(curPage.Lines, ln)
				usedH += ln.LineH + ln.GapAfter
			}

			for _, n := range sec.Nodes {
				if n.Type == "editorialBreak" {
					pages = append(pages, curPage)
					logicalNum++
					curPage = newPageFromSec(sec, len(pages)+1, logicalNum)
					usableH = math.Max(30, curPage.HeightPt-curPage.MarginTop-curPage.MarginBot)
					usedH = 0
					continue
				}
				if n.Type == "horizontalRule" {
					pushLine(pdfLine{
						Runs:     []pdfRun{{Text: "*   *   *", FontKey: "/F1", FontSize: 11, ColorRGB: "0 0 0"}},
						Align:    "center",
						LineH:    18,
						GapAfter: 10,
					})
					continue
				}
				txt := strings.TrimSpace(extractNodePlainText(n))
				if txt == "" {
					continue
				}
				align, _ := n.Attrs["textAlign"].(string)
				baseFontFamily, _ := n.Attrs["fontFamily"].(string)
				baseSize := 11.5
				if sz, ok := n.Attrs["fontSizePt"].(float64); ok && sz > 0 {
					baseSize = sz
				}
				baseColor, _ := n.Attrs["textColor"].(string)
				baseBold := false
				indentPt := 18.0
				gapAfter := 7.0

				if n.Type == "heading" {
					baseBold = true
					if baseFontFamily == "" {
						baseFontFamily = "sans-serif"
					}
					indentPt = 0
					lvl := 1
					if v, ok := n.Attrs["level"].(float64); ok {
						lvl = int(v)
					}
					switch lvl {
					case 1:
						if _, ok := n.Attrs["fontSizePt"].(float64); !ok {
							baseSize = 17
						}
						gapAfter = 10
						if align == "" {
							align = "center"
						}
					case 2:
						if _, ok := n.Attrs["fontSizePt"].(float64); !ok {
							baseSize = 14
						}
						gapAfter = 8
					default:
						if _, ok := n.Attrs["fontSizePt"].(float64); !ok {
							baseSize = 12
						}
						gapAfter = 6
					}
				} else if ind, ok := n.Attrs["indent"].(bool); ok && !ind {
					indentPt = 0
				}

				if align == "" && n.Type != "heading" {
					litStyle, _ := n.Attrs["literaryStyle"].(string)
					if litStyle == "" || litStyle == "body" || litStyle == "first-paragraph" || litStyle == "quote" || litStyle == "letter" {
						align = "justify"
					}
				}

				if align == "center" || align == "right" {
					indentPt = 0
				}

				lineMult := 1.5
				if lh, ok := n.Attrs["lineHeight"].(float64); ok && lh > 0 {
					lineMult = lh
				}
				if gapPt, ok := n.Attrs["spaceAfterPt"].(float64); ok && gapPt >= 0 {
					gapAfter = gapPt
				} else if gapRem, ok := n.Attrs["spaceAfterRem"].(float64); ok && gapRem >= 0 {
					gapAfter = gapRem * 12.0
				}

				// Flatten inline text nodes into styled word tokens without splitting words across adjacent text nodes
				type wordSeg struct {
					Text     string
					FontKey  string
					FontSize float64
					Bold     bool
					ColorRGB string
				}
				type wordToken struct {
					Segs            []wordSeg
					FollowedBySpace bool
					IsHardBreak     bool
				}
				var tokens []wordToken
				curWord := wordToken{}
				flushWord := func(withSpace bool) {
					if len(curWord.Segs) > 0 {
						curWord.FollowedBySpace = withSpace
						tokens = append(tokens, curWord)
						curWord = wordToken{}
					} else if withSpace && len(tokens) > 0 {
						tokens[len(tokens)-1].FollowedBySpace = true
					}
				}
				var collectTokens func(nodes []tiptapNode)
				collectTokens = func(nodes []tiptapNode) {
					for _, ch := range nodes {
						if ch.Type == "hardBreak" {
							flushWord(false)
							tokens = append(tokens, wordToken{IsHardBreak: true})
							continue
						}
						if ch.Type != "text" {
							collectTokens(ch.Content)
							continue
						}
						rBold := baseBold
						rItalic := false
						rFF := baseFontFamily
						rSize := baseSize
						rColor := baseColor
						for _, m := range ch.Marks {
							switch m.Type {
							case "bold":
								rBold = true
							case "italic":
								rItalic = true
							case "inlineTextStyle":
								if ff, ok := m.Attrs["fontFamily"].(string); ok && ff != "" {
									rFF = ff
								}
								if sz, ok := m.Attrs["fontSizePt"].(float64); ok && sz > 0 {
									rSize = sz
								}
								if c, ok := m.Attrs["color"].(string); ok && c != "" {
									rColor = c
								}
							}
						}
						rgbStr := "0 0 0"
						if r, g, b, ok := parseColorRGB(rColor); ok {
							rgbStr = fmt.Sprintf("%.3f %.3f %.3f", r, g, b)
						}
						fk := pdfFontKeyFor(rFF, rBold, rItalic)

						var part strings.Builder
						for _, r := range ch.Text {
							if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\u00a0' {
								if part.Len() > 0 {
									curWord.Segs = append(curWord.Segs, wordSeg{
										Text:     part.String(),
										FontKey:  fk,
										FontSize: rSize,
										Bold:     rBold,
										ColorRGB: rgbStr,
									})
									part.Reset()
								}
								flushWord(true)
							} else {
								part.WriteRune(r)
							}
						}
						if part.Len() > 0 {
							curWord.Segs = append(curWord.Segs, wordSeg{
								Text:     part.String(),
								FontKey:  fk,
								FontSize: rSize,
								Bold:     rBold,
								ColorRGB: rgbStr,
							})
						}
					}
				}
				collectTokens(n.Content)
				flushWord(false)
				if len(tokens) == 0 {
					continue
				}

				type wrappedLine struct {
					Tokens    []wordToken
					NoJustify bool
				}
				maxW := math.Max(60, curPage.WidthPt-curPage.MarginLeft-curPage.MarginRight)
				avail := math.Max(40, maxW-indentPt)
				var wrappedLines []wrappedLine
				var curTokens []wordToken
				curW := 0.0
				for _, tok := range tokens {
					if tok.IsHardBreak {
						wrappedLines = append(wrappedLines, wrappedLine{Tokens: curTokens, NoJustify: true})
						curTokens = nil
						curW = 0
						avail = math.Max(40, maxW)
						continue
					}
					wPt := 0.0
					for _, seg := range tok.Segs {
						wPt += measurePdfTextWidthPt(seg.Text, seg.FontKey, seg.FontSize)
					}
					spacePt := 0.0
					if len(curTokens) > 0 && curTokens[len(curTokens)-1].FollowedBySpace {
						lastSeg := tok.Segs[0]
						spacePt = measurePdfTextWidthPt(" ", lastSeg.FontKey, lastSeg.FontSize)
					}
					if len(curTokens) > 0 && curW+spacePt+wPt > avail {
						wrappedLines = append(wrappedLines, wrappedLine{Tokens: curTokens, NoJustify: false})
						curTokens = []wordToken{tok}
						curW = wPt
						avail = math.Max(40, maxW)
					} else {
						curTokens = append(curTokens, tok)
						curW += spacePt + wPt
					}
				}
				if len(curTokens) > 0 {
					wrappedLines = append(wrappedLines, wrappedLine{Tokens: curTokens, NoJustify: true})
				}

				for idx, wl := range wrappedLines {
					lineToks := wl.Tokens
					lnIndent := 0.0
					if idx == 0 {
						lnIndent = indentPt
					}
					lnGap := 0.0
					if idx == len(wrappedLines)-1 {
						lnGap = gapAfter
					}
					maxSz := baseSize
					var runs []pdfRun
					for tIdx, tok := range lineToks {
						for sIdx, seg := range tok.Segs {
							if seg.FontSize > maxSz {
								maxSz = seg.FontSize
							}
							txtPiece := seg.Text
							if sIdx == len(tok.Segs)-1 && tIdx < len(lineToks)-1 && tok.FollowedBySpace {
								txtPiece += " "
							}
							if len(runs) > 0 {
								last := &runs[len(runs)-1]
								if last.FontKey == seg.FontKey && last.FontSize == seg.FontSize && last.ColorRGB == seg.ColorRGB {
									last.Text += txtPiece
									continue
								}
							}
							runs = append(runs, pdfRun{
								Text:     txtPiece,
								FontKey:  seg.FontKey,
								FontSize: seg.FontSize,
								Bold:     seg.Bold,
								ColorRGB: seg.ColorRGB,
							})
						}
					}
					lineH := math.Max(14, maxSz*lineMult)
					pushLine(pdfLine{
						Runs:       runs,
						Align:      align,
						LineH:      lineH,
						IndentPt:   lnIndent,
						GapAfter:   lnGap,
						IsLastLine: wl.NoJustify || idx == len(wrappedLines)-1,
					})
				}
			}
			pages = append(pages, curPage)
			logicalNum++
		}
	}

	if len(pages) == 0 {
		pages = append(pages, pdfPage{WidthPt: 396.85, HeightPt: 595.28, MarginTop: 56.7, MarginBot: 56.7, MarginLeft: 56.7, MarginRight: 51.0, VAlign: "top", ShowNumber: true, PageNumber: 1})
	}

	// 1=Catalog, 2=Pages, 3..9=Type1 Fonts (/F1..F7)
	var pageRefs []string
	nextObj := 10
	var pageAndStreamObjs []string

	for _, pg := range pages {
		pageObjNum := nextObj
		streamObjNum := nextObj + 1
		nextObj += 2
		pageRefs = append(pageRefs, fmt.Sprintf("%d 0 R", pageObjNum))

		var st strings.Builder
		st.WriteString("BT\n")

		totalH := 0.0
		for _, ln := range pg.Lines {
			totalH += ln.LineH + ln.GapAfter
		}
		usableH := math.Max(20, pg.HeightPt-pg.MarginTop-pg.MarginBot)
		y := pg.HeightPt - pg.MarginTop - 14
		switch pg.VAlign {
		case "center":
			if totalH < usableH {
				y -= (usableH - totalH) / 2
			}
		case "bottom":
			if totalH < usableH {
				y -= (usableH - totalH)
			}
		}

		extraGap := 0.0
		if pg.VAlign == "justify" && len(pg.Lines) > 1 && totalH < usableH {
			extraGap = (usableH - totalH) / float64(len(pg.Lines)-1)
		}

		for _, ln := range pg.Lines {
			if y < pg.MarginBot {
				break
			}
			x := pg.MarginLeft + ln.IndentPt
			maxW := math.Max(40, pg.WidthPt-pg.MarginLeft-pg.MarginRight)
			wEst := 0.0
			for _, rn := range ln.Runs {
				wEst += measurePdfTextWidthPt(rn.Text, rn.FontKey, rn.FontSize)
			}
			if ln.Align == "center" {
				x = math.Max(pg.MarginLeft, pg.MarginLeft+(maxW-wEst)/2)
			} else if ln.Align == "right" {
				x = math.Max(pg.MarginLeft, pg.WidthPt-pg.MarginRight-wEst)
			}
			tw := 0.0
			if ln.Align == "justify" && !ln.IsLastLine {
				spaces := 0
				for _, rn := range ln.Runs {
					spaces += strings.Count(rn.Text, " ")
				}
				availW := maxW - ln.IndentPt
				if spaces > 0 && availW > wEst {
					tw = math.Min(18.0, (availW-wEst)/float64(spaces))
				}
			}
			if tw > 0 {
				st.WriteString(fmt.Sprintf("%.3f Tw\n", tw))
			}
			for _, rn := range ln.Runs {
				st.WriteString(fmt.Sprintf("%s rg\n%s %.1f Tf\n", rn.ColorRGB, rn.FontKey, rn.FontSize))
				st.WriteString(fmt.Sprintf("1 0 0 1 %.2f %.2f Tm (%s) Tj\n", x, y, utf8ToWinAnsi(rn.Text)))
				x += measurePdfTextWidthPt(rn.Text, rn.FontKey, rn.FontSize) + float64(strings.Count(rn.Text, " "))*tw
			}
			if tw > 0 {
				st.WriteString("0 Tw\n")
			}
			y -= (ln.LineH + ln.GapAfter + extraGap)
		}

		if pg.HeaderText != "" {
			hFont := pg.HeaderFontKey
			if hFont == "" {
				hFont = "/F1"
			}
			hSize := pg.HeaderFontSize
			if hSize <= 0 {
				hSize = 9.0
			}
			hr, hg, hb, ok := parseColorRGB(pg.HeaderColor)
			if !ok {
				hr, hg, hb = 0.40, 0.40, 0.40
			}
			hw := measurePdfTextWidthPt(pg.HeaderText, hFont, hSize)
			hx := math.Max(pg.MarginLeft, (pg.WidthPt-hw)/2)
			switch pg.HeaderAlign {
			case "left":
				hx = pg.MarginLeft
			case "right":
				hx = math.Max(pg.MarginLeft, pg.WidthPt-pg.MarginRight-hw)
			}
			hy := pg.HeightPt - math.Max(18, pg.MarginTop/2)
			st.WriteString(fmt.Sprintf("%.3f %.3f %.3f rg\n%s %.1f Tf\n1 0 0 1 %.2f %.2f Tm (%s) Tj\n", hr, hg, hb, hFont, hSize, hx, hy, utf8ToWinAnsi(pg.HeaderText)))
			if pg.HeaderUnderline {
				st.WriteString(fmt.Sprintf("ET\n%.3f %.3f %.3f RG\n0.6 w\n%.2f %.2f m %.2f %.2f l S\nBT\n", hr, hg, hb, hx, hy-1.8, hx+hw, hy-1.8))
			}
		}
		if pg.FooterText != "" {
			fFont := pg.FooterFontKey
			if fFont == "" {
				fFont = "/F1"
			}
			fSize := pg.FooterFontSize
			if fSize <= 0 {
				fSize = 9.0
			}
			fr, fg, fb, ok := parseColorRGB(pg.FooterColor)
			if !ok {
				fr, fg, fb = 0.40, 0.40, 0.40
			}
			fw := measurePdfTextWidthPt(pg.FooterText, fFont, fSize)
			fx := math.Max(pg.MarginLeft, (pg.WidthPt-fw)/2)
			switch pg.FooterAlign {
			case "left":
				fx = pg.MarginLeft
			case "right":
				fx = math.Max(pg.MarginLeft, pg.WidthPt-pg.MarginRight-fw)
			}
			fy := math.Max(18, pg.MarginBot/2)
			st.WriteString(fmt.Sprintf("%.3f %.3f %.3f rg\n%s %.1f Tf\n1 0 0 1 %.2f %.2f Tm (%s) Tj\n", fr, fg, fb, fFont, fSize, fx, fy, utf8ToWinAnsi(pg.FooterText)))
			if pg.FooterUnderline {
				st.WriteString(fmt.Sprintf("ET\n%.3f %.3f %.3f RG\n0.6 w\n%.2f %.2f m %.2f %.2f l S\nBT\n", fr, fg, fb, fx, fy-1.8, fx+fw, fy-1.8))
			}
		} else if pg.ShowNumber {
			st.WriteString(fmt.Sprintf("0 0 0 rg\n/F1 10 Tf\n1 0 0 1 %.2f %.2f Tm (%d) Tj\n", pg.WidthPt/2-4, math.Max(18, pg.MarginBot/2), pg.PageNumber))
		}
		st.WriteString("ET\n")
		streamData := st.String()

		pageAndStreamObjs = append(pageAndStreamObjs,
			fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Contents %d 0 R /Resources << /Font << /F1 3 0 R /F2 4 0 R /F3 5 0 R /F4 6 0 R /F5 7 0 R /F6 8 0 R /F7 9 0 R >> >> >>\nendobj\n",
				pageObjNum, pg.WidthPt, pg.HeightPt, streamObjNum),
			fmt.Sprintf("%d 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", streamObjNum, len(streamData), streamData),
		)
	}

	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		fmt.Sprintf("2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", strings.Join(pageRefs, " "), len(pageRefs)),
		"3 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Times-Roman /Encoding /WinAnsiEncoding >>\nendobj\n",
		"4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>\nendobj\n",
		"5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Times-Italic /Encoding /WinAnsiEncoding >>\nendobj\n",
		"6 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Times-Bold /Encoding /WinAnsiEncoding >>\nendobj\n",
		"7 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>\nendobj\n",
		"8 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Oblique /Encoding /WinAnsiEncoding >>\nendobj\n",
		"9 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>\nendobj\n",
	}
	objs = append(objs, pageAndStreamObjs...)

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
	return out.Bytes(), nil
}
