package http

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
)

type pageSizeSpec struct {
	WidthMm  float64 `json:"widthMm"`
	HeightMm float64 `json:"heightMm"`
}

type pageMarginsSpec struct {
	Top      float64 `json:"top"`
	Bottom   float64 `json:"bottom"`
	Left     float64 `json:"left"`
	Right    float64 `json:"right"`
	Mirrored bool    `json:"mirrored"`
}

type headerFooterSpec struct {
	DifferentFirstPage        bool   `json:"differentFirstPage"`
	DifferentOddEven          bool   `json:"differentOddEven"`
	ShowPageNumberOnFirstPage bool   `json:"showPageNumberOnFirstPage"`
	FirstPageHeader           string  `json:"firstPageHeader,omitempty"`
	FirstPageHeaderCustom     string  `json:"firstPageHeaderCustom,omitempty"`
	OddHeader                 string  `json:"oddHeader,omitempty"`
	OddHeaderCustom           string  `json:"oddHeaderCustom,omitempty"`
	EvenHeader                string  `json:"evenHeader,omitempty"`
	EvenHeaderCustom          string  `json:"evenHeaderCustom,omitempty"`
	HeaderAlign               string  `json:"headerAlign,omitempty"`
	HeaderFontFamily          string  `json:"headerFontFamily,omitempty"`
	HeaderFontSizePt          float64 `json:"headerFontSizePt,omitempty"`
	HeaderColor               string  `json:"headerColor,omitempty"`
	HeaderBold                bool    `json:"headerBold,omitempty"`
	HeaderItalic              bool    `json:"headerItalic,omitempty"`
	HeaderUnderline           bool    `json:"headerUnderline,omitempty"`
	HeaderUppercase           bool    `json:"headerUppercase,omitempty"`
	FooterContent             string  `json:"footerContent,omitempty"`
	FooterCustom              string  `json:"footerCustom,omitempty"`
	FirstPageFooter           string  `json:"firstPageFooter,omitempty"`
	FirstPageFooterCustom     string  `json:"firstPageFooterCustom,omitempty"`
	EvenFooter                string  `json:"evenFooter,omitempty"`
	EvenFooterCustom          string  `json:"evenFooterCustom,omitempty"`
	FooterAlign               string  `json:"footerAlign,omitempty"`
	FooterFontFamily          string  `json:"footerFontFamily,omitempty"`
	FooterFontSizePt          float64 `json:"footerFontSizePt,omitempty"`
	FooterColor               string  `json:"footerColor,omitempty"`
	FooterBold                bool    `json:"footerBold,omitempty"`
	FooterItalic              bool    `json:"footerItalic,omitempty"`
	FooterUnderline           bool    `json:"footerUnderline,omitempty"`
	FooterUppercase           bool    `json:"footerUppercase,omitempty"`
	PageNumberPosition        string  `json:"pageNumberPosition,omitempty"`
	PageNumberPrefix          string `json:"pageNumberPrefix,omitempty"`
	PageNumberSuffix          string `json:"pageNumberSuffix,omitempty"`
}

type pageLayoutSpec struct {
	VerticalAlignment    string            `json:"verticalAlignment"`
	Orientation          string            `json:"orientation"`
	PageSize             pageSizeSpec      `json:"pageSize"`
	Margins              pageMarginsSpec   `json:"margins"`
	HeaderVisible        bool              `json:"headerVisible"`
	FooterVisible        bool              `json:"footerVisible"`
	PageNumberVisible    bool              `json:"pageNumberVisible"`
	RestartPageNumbering bool              `json:"restartPageNumbering"`
	StartPageNumber      int               `json:"startPageNumber,omitempty"`
	HeaderFooter         *headerFooterSpec `json:"headerFooter,omitempty"`
}

type chapterOpeningSpec struct {
	Mode           string `json:"mode"`
	ShowNumber     bool   `json:"showNumber"`
	ShowTitle      bool   `json:"showTitle"`
	ShowOrnament   bool   `json:"showOrnament"`
	StartOnOddPage bool   `json:"startOnOddPage"`
	TemplateID     string `json:"templateId,omitempty"`
}

type editorialTemplateDTO struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Category         string         `json:"category"`
	Layout           pageLayoutSpec `json:"layout"`
	DefaultAlignment string         `json:"defaultAlignment"`
	IsSystem         bool           `json:"isSystem"`
}

func defaultPageLayout() pageLayoutSpec {
	return pageLayoutSpec{
		VerticalAlignment: "top",
		Orientation:       "portrait",
		PageSize:          pageSizeSpec{WidthMm: 140, HeightMm: 210},
		Margins:           pageMarginsSpec{Top: 20, Bottom: 20, Left: 20, Right: 18, Mirrored: false},
		HeaderVisible:     true,
		FooterVisible:     true,
		PageNumberVisible: true,
		StartPageNumber:   1,
	}
}

func defaultChapterOpening() chapterOpeningSpec {
	return chapterOpeningSpec{
		Mode:           "same-page",
		ShowNumber:     true,
		ShowTitle:      true,
		ShowOrnament:   false,
		StartOnOddPage: false,
		TemplateID:     "sys-chapter-title",
	}
}

func systemEditorialTemplates() []editorialTemplateDTO {
	base := defaultPageLayout()
	makeLayout := func(vAlign string, numVis, hdrVis, ftrVis bool) pageLayoutSpec {
		l := base
		l.VerticalAlignment = vAlign
		l.PageNumberVisible = numVis
		l.HeaderVisible = hdrVis
		l.FooterVisible = ftrVis
		return l
	}
	return []editorialTemplateDTO{
		{ID: "sys-normal", Name: "Página normal", Category: "system", Layout: makeLayout("top", true, true, true), DefaultAlignment: "justify", IsSystem: true},
		{ID: "sys-chapter-title", Name: "Título de capítulo", Category: "system", Layout: makeLayout("center", false, false, false), DefaultAlignment: "center", IsSystem: true},
		{ID: "sys-part-opening", Name: "Abertura de parte", Category: "system", Layout: makeLayout("center", false, false, false), DefaultAlignment: "center", IsSystem: true},
		{ID: "sys-dedication", Name: "Dedicatória", Category: "system", Layout: makeLayout("center", false, false, false), DefaultAlignment: "center", IsSystem: true},
		{ID: "sys-epigraph", Name: "Epígrafe", Category: "system", Layout: makeLayout("top", false, false, false), DefaultAlignment: "right", IsSystem: true},
		{ID: "sys-title-page", Name: "Folha de rosto", Category: "system", Layout: makeLayout("center", false, false, false), DefaultAlignment: "center", IsSystem: true},
		{ID: "sys-blank", Name: "Página em branco", Category: "system", Layout: makeLayout("top", false, false, false), DefaultAlignment: "left", IsSystem: true},
		{ID: "sys-acknowledgments", Name: "Agradecimentos", Category: "system", Layout: makeLayout("top", true, true, true), DefaultAlignment: "justify", IsSystem: true},
		{ID: "sys-copyright", Name: "Direitos autorais", Category: "system", Layout: makeLayout("bottom", false, false, false), DefaultAlignment: "left", IsSystem: true},
	}
}

func validatePageLayout(l pageLayoutSpec) bool {
	switch l.VerticalAlignment {
	case "top", "center", "bottom", "justify":
	default:
		return false
	}
	if l.Orientation != "portrait" && l.Orientation != "landscape" {
		return false
	}
	w, h := l.PageSize.WidthMm, l.PageSize.HeightMm
	if l.Orientation == "landscape" {
		w, h = h, w
	}
	if w < 80 || h < 80 || w > 500 || h > 500 {
		return false
	}
	if l.Margins.Top < 0 || l.Margins.Bottom < 0 || l.Margins.Left < 0 || l.Margins.Right < 0 {
		return false
	}
	// RN15: impedir margens que inviabilizem a área útil (mínimo 25mm úteis)
	if l.Margins.Top+l.Margins.Bottom >= h-25 {
		return false
	}
	if l.Margins.Left+l.Margins.Right >= w-25 {
		return false
	}
	return true
}

func registerLayoutRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	mux.HandleFunc("GET /internal/manuscripts/{id}/layout", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, manuscriptID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(manuscriptID) {
			writeProblem(w, 400, problem{Title: "Invalid layout request", Status: 400, Code: "LAYOUT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		layout := defaultPageLayout()
		opening := defaultChapterOpening()
		var rawLayout, rawOpening []byte
		if db.QueryRowContext(
			r.Context(),
			"SELECT default_layout, chapter_opening FROM platform.manuscript_layout_settings WHERE manuscript_id=$1 AND workspace_id=$2",
			manuscriptID, workspaceID,
		).Scan(&rawLayout, &rawOpening) == nil {
			_ = json.Unmarshal(rawLayout, &layout)
			_ = json.Unmarshal(rawOpening, &opening)
		}
		writeJSON(w, 200, map[string]any{
			"manuscriptId":   manuscriptID,
			"defaultLayout":  layout,
			"chapterOpening": opening,
		})
	})

	mux.HandleFunc("PUT /internal/manuscripts/{id}/layout", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, manuscriptID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			DefaultLayout  *pageLayoutSpec     `json:"defaultLayout"`
			ChapterOpening *chapterOpeningSpec `json:"chapterOpening"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(manuscriptID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid layout payload", Status: 400, Code: "LAYOUT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		layout := defaultPageLayout()
		opening := defaultChapterOpening()
		var rawLayout, rawOpening []byte
		if db.QueryRowContext(
			r.Context(),
			"SELECT default_layout, chapter_opening FROM platform.manuscript_layout_settings WHERE manuscript_id=$1 AND workspace_id=$2",
			manuscriptID, workspaceID,
		).Scan(&rawLayout, &rawOpening) == nil {
			_ = json.Unmarshal(rawLayout, &layout)
			_ = json.Unmarshal(rawOpening, &opening)
		}
		if p.DefaultLayout != nil {
			if !validatePageLayout(*p.DefaultLayout) {
				writeProblem(w, 400, problem{Title: "Margens ou dimensões inválidas para área útil da página", Status: 400, Code: "LAYOUT_INVALID_MARGINS", CorrelationID: correlationID(r)})
				return
			}
			layout = *p.DefaultLayout
		}
		if p.ChapterOpening != nil {
			opening = *p.ChapterOpening
		}
		lBytes, _ := json.Marshal(layout)
		oBytes, _ := json.Marshal(opening)
		_, err := db.ExecContext(
			r.Context(),
			`INSERT INTO platform.manuscript_layout_settings (manuscript_id, workspace_id, default_layout, chapter_opening, updated_at)
			 VALUES ($1,$2,$3,$4,now())
			 ON CONFLICT (manuscript_id) DO UPDATE SET default_layout=EXCLUDED.default_layout, chapter_opening=EXCLUDED.chapter_opening, updated_at=now()`,
			manuscriptID, workspaceID, string(lBytes), string(oBytes),
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Layout save failed", Status: 503, Code: "LAYOUT_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"manuscriptId":   manuscriptID,
			"defaultLayout":  layout,
			"chapterOpening": opening,
		})
	})

	mux.HandleFunc("PATCH /internal/sections/{id}/opening", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, sectionID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p chapterOpeningSpec
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sectionID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid chapter opening", Status: 400, Code: "OPENING_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", sectionID, workspaceID).Scan(&manuscriptID) != nil {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Section forbidden", Status: 403, Code: "SECTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		b, _ := json.Marshal(p)
		if _, err := db.ExecContext(r.Context(), "UPDATE platform.manuscript_sections SET chapter_opening=$1, updated_at=now() WHERE id=$2 AND workspace_id=$3", string(b), sectionID, workspaceID); err != nil {
			writeProblem(w, 503, problem{Title: "Update failed", Status: 503, Code: "OPENING_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"sectionId": sectionID, "chapterOpening": p})
	})

	mux.HandleFunc("GET /internal/editorial-templates", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "TEMPLATES_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		items := systemEditorialTemplates()
		rows, err := db.QueryContext(
			r.Context(),
			"SELECT id::text, name, category, layout, default_alignment FROM platform.editorial_templates WHERE workspace_id=$1 ORDER BY created_at DESC",
			workspaceID,
		)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var dto editorialTemplateDTO
				var rawLayout []byte
				if rows.Scan(&dto.ID, &dto.Name, &dto.Category, &rawLayout, &dto.DefaultAlignment) == nil {
					dto.Layout = defaultPageLayout()
					_ = json.Unmarshal(rawLayout, &dto.Layout)
					dto.IsSystem = false
					items = append(items, dto)
				}
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	mux.HandleFunc("POST /internal/editorial-templates", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Name             string         `json:"name"`
			Category         string         `json:"category"`
			WorkID           string         `json:"workId"`
			Layout           pageLayoutSpec `json:"layout"`
			DefaultAlignment string         `json:"defaultAlignment"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid template", Status: 400, Code: "TEMPLATE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		name := strings.TrimSpace(p.Name)
		if name == "" || len([]rune(name)) > 120 || !validatePageLayout(p.Layout) {
			writeProblem(w, 400, problem{Title: "Invalid template data", Status: 400, Code: "TEMPLATE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if p.DefaultAlignment == "" {
			p.DefaultAlignment = "justify"
		}
		if p.Category == "" {
			p.Category = "custom"
		}
		id := newUUID()
		lBytes, _ := json.Marshal(p.Layout)
		var workArg any = nil
		if uuidPattern.MatchString(p.WorkID) {
			workArg = p.WorkID
		}
		_, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.editorial_templates (id, workspace_id, work_id, name, category, layout, default_alignment, is_system, created_by, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,false,$8,$9,$9)",
			id, workspaceID, workArg, name, p.Category, string(lBytes), p.DefaultAlignment, subject, time.Now().UTC(),
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Create template failed", Status: 503, Code: "TEMPLATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, editorialTemplateDTO{
			ID:               id,
			Name:             name,
			Category:         p.Category,
			Layout:           p.Layout,
			DefaultAlignment: p.DefaultAlignment,
			IsSystem:         false,
		})
	})

	mux.HandleFunc("PATCH /internal/editorial-templates/{templateId}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, templateID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("templateId")
		var p struct {
			Name             string          `json:"name"`
			Layout           *pageLayoutSpec `json:"layout"`
			DefaultAlignment string          `json:"defaultAlignment"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(templateID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid template", Status: 400, Code: "TEMPLATE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var curName, curAlign, curCat string
		var rawLayout []byte
		if db.QueryRowContext(
			r.Context(),
			"SELECT name, category, layout, default_alignment FROM platform.editorial_templates WHERE id=$1 AND workspace_id=$2 AND is_system=false",
			templateID, workspaceID,
		).Scan(&curName, &curCat, &rawLayout, &curAlign) != nil {
			writeProblem(w, 404, problem{Title: "Template not found", Status: 404, Code: "TEMPLATE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		layout := defaultPageLayout()
		_ = json.Unmarshal(rawLayout, &layout)
		if strings.TrimSpace(p.Name) != "" {
			curName = strings.TrimSpace(p.Name)
		}
		if p.Layout != nil {
			if !validatePageLayout(*p.Layout) {
				writeProblem(w, 400, problem{Title: "Invalid template layout", Status: 400, Code: "TEMPLATE_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			layout = *p.Layout
		}
		if p.DefaultAlignment != "" {
			curAlign = p.DefaultAlignment
		}
		lBytes, _ := json.Marshal(layout)
		if _, err := db.ExecContext(
			r.Context(),
			"UPDATE platform.editorial_templates SET name=$1, layout=$2, default_alignment=$3, updated_at=now() WHERE id=$4 AND workspace_id=$5",
			curName, string(lBytes), curAlign, templateID, workspaceID,
		); err != nil {
			writeProblem(w, 503, problem{Title: "Template update failed", Status: 503, Code: "TEMPLATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, editorialTemplateDTO{
			ID:               templateID,
			Name:             curName,
			Category:         curCat,
			Layout:           layout,
			DefaultAlignment: curAlign,
			IsSystem:         false,
		})
	})

	mux.HandleFunc("DELETE /internal/editorial-templates/{templateId}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, templateID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("templateId")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(templateID) {
			writeProblem(w, 400, problem{Title: "Invalid template", Status: 400, Code: "TEMPLATE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		res, err := db.ExecContext(r.Context(), "DELETE FROM platform.editorial_templates WHERE id=$1 AND workspace_id=$2 AND is_system=false", templateID, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Delete failed", Status: 503, Code: "TEMPLATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			writeProblem(w, 404, problem{Title: "Template not found", Status: 404, Code: "TEMPLATE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		w.WriteHeader(204)
	})
}
