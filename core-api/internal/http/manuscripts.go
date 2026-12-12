package http

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

type sectionNode struct {
	ID           string        `json:"id"`
	ManuscriptID string        `json:"manuscriptId"`
	ParentID     *string       `json:"parentId"`
	SectionType  string        `json:"sectionType"`
	Title        string        `json:"title"`
	Position     int           `json:"position"`
	Version      int           `json:"version"`
	Children     []sectionNode `json:"children"`
}

func registerManuscriptRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	mux.HandleFunc("POST /internal/works/{id}/manuscript", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, workID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid manuscript request", Status: 400, Code: "MANUSCRIPT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if _, allowed, err := loadAuthorizedWork(r.Context(), db, workID, workspaceID, subject, role, true); err != nil || !allowed {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var existing struct {
			ID          string          `json:"id"`
			WorkspaceID string          `json:"workspaceId"`
			WorkID      string          `json:"workId"`
			Content     json.RawMessage `json:"content"`
			Version     int             `json:"version"`
		}
		var rawContent []byte
		err := db.QueryRowContext(
			r.Context(),
			"SELECT id::text,workspace_id::text,work_id::text,content_json,version FROM platform.manuscripts WHERE work_id=$1 AND workspace_id=$2",
			workID, workspaceID,
		).Scan(&existing.ID, &existing.WorkspaceID, &existing.WorkID, &rawContent, &existing.Version)
		if err == nil {
			existing.Content = rawContent
			writeJSON(w, 200, existing)
			return
		}
		if err != sql.ErrNoRows {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "MANUSCRIPT_FAILED", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		err = db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.manuscripts (id, workspace_id, work_id) VALUES ($1,$2,$3) ON CONFLICT (work_id) DO UPDATE SET updated_at=platform.manuscripts.updated_at RETURNING id::text,workspace_id::text,work_id::text,content_json,version",
			id, workspaceID, workID,
		).Scan(&existing.ID, &existing.WorkspaceID, &existing.WorkID, &rawContent, &existing.Version)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "MANUSCRIPT_CREATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		existing.Content = rawContent
		writeJSON(w, 201, existing)
	})

	mux.HandleFunc("POST /internal/manuscripts/{id}/parts", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, manuscriptID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Title string `json:"title"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(manuscriptID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid part", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Title = strings.TrimSpace(p.Title)
		if p.Title == "" || len([]rune(p.Title)) > 200 {
			writeProblem(w, 400, problem{Title: "Invalid part title", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		workID, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true)
		if !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		node, err := insertSection(r, db, manuscriptID, workspaceID, workID, nil, "PART", p.Title)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_CREATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, node)
	})

	mux.HandleFunc("POST /internal/manuscripts/{id}/chapters", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, manuscriptID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Title  string  `json:"title"`
			PartID *string `json:"partId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(manuscriptID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid chapter", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Title = strings.TrimSpace(p.Title)
		if p.Title == "" || len([]rune(p.Title)) > 200 {
			writeProblem(w, 400, problem{Title: "Invalid chapter title", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		workID, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true)
		if !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var parentArg *string
		if p.PartID != nil && strings.TrimSpace(*p.PartID) != "" {
			pid := strings.TrimSpace(*p.PartID)
			if !uuidPattern.MatchString(pid) {
				writeProblem(w, 400, problem{Title: "Invalid partId", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var exists int
			if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.manuscript_sections WHERE id=$1 AND manuscript_id=$2 AND workspace_id=$3 AND section_type='PART' AND archived_at IS NULL", pid, manuscriptID, workspaceID).Scan(&exists) != nil {
				writeProblem(w, 403, problem{Title: "Part forbidden", Status: 403, Code: "SECTION_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			parentArg = &pid
		}
		node, err := insertSection(r, db, manuscriptID, workspaceID, workID, parentArg, "CHAPTER", p.Title)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_CREATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, node)
	})

	mux.HandleFunc("POST /internal/chapters/{id}/scenes", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, chapterID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Title string `json:"title"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(chapterID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid scene", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Title = strings.TrimSpace(p.Title)
		if p.Title == "" || len([]rune(p.Title)) > 200 {
			writeProblem(w, 400, problem{Title: "Invalid scene title", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID, workID string
		err := db.QueryRowContext(r.Context(), "SELECT manuscript_id::text, work_id::text FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND section_type='CHAPTER' AND archived_at IS NULL", chapterID, workspaceID).Scan(&manuscriptID, &workID)
		if err != nil {
			writeProblem(w, 404, problem{Title: "Chapter not found", Status: 404, Code: "CHAPTER_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		node, err := insertSection(r, db, manuscriptID, workspaceID, workID, &chapterID, "SCENE", p.Title)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_CREATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, node)
	})

	mux.HandleFunc("GET /internal/manuscripts/{id}/outline", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, manuscriptID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(manuscriptID) {
			writeProblem(w, 400, problem{Title: "Invalid outline request", Status: 400, Code: "OUTLINE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		workID, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, false)
		if !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(
			r.Context(),
			"SELECT id::text,manuscript_id::text,parent_id::text,section_type,title,position,version FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND archived_at IS NULL ORDER BY position ASC, created_at ASC",
			manuscriptID, workspaceID,
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "OUTLINE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		var parts []sectionNode
		var rootChapters []sectionNode
		chaptersByPart := map[string][]sectionNode{}
		scenesByChapter := map[string][]sectionNode{}
		for rows.Next() {
			var n sectionNode
			var pID sql.NullString
			if rows.Scan(&n.ID, &n.ManuscriptID, &pID, &n.SectionType, &n.Title, &n.Position, &n.Version) != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "OUTLINE_FAILED", CorrelationID: correlationID(r)})
				return
			}
			if pID.Valid {
				val := pID.String
				n.ParentID = &val
			}
			switch n.SectionType {
			case "PART":
				parts = append(parts, n)
			case "CHAPTER":
				if n.ParentID != nil {
					chaptersByPart[*n.ParentID] = append(chaptersByPart[*n.ParentID], n)
				} else {
					rootChapters = append(rootChapters, n)
				}
			case "SCENE":
				if n.ParentID != nil {
					scenesByChapter[*n.ParentID] = append(scenesByChapter[*n.ParentID], n)
				}
			}
		}
		for i := range rootChapters {
			rootChapters[i].Children = scenesByChapter[rootChapters[i].ID]
			if rootChapters[i].Children == nil {
				rootChapters[i].Children = []sectionNode{}
			}
		}
		for i := range parts {
			ch := chaptersByPart[parts[i].ID]
			if ch == nil {
				ch = []sectionNode{}
			}
			for j := range ch {
				ch[j].Children = scenesByChapter[ch[j].ID]
				if ch[j].Children == nil {
					ch[j].Children = []sectionNode{}
				}
			}
			parts[i].Children = ch
		}
		if parts == nil {
			parts = []sectionNode{}
		}
		if rootChapters == nil {
			rootChapters = []sectionNode{}
		}
		writeJSON(w, 200, map[string]any{"manuscriptId": manuscriptID, "workId": workID, "parts": parts, "chapters": rootChapters})
	})

	mux.HandleFunc("PATCH /internal/sections/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Title           string `json:"title"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid section", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Title = strings.TrimSpace(p.Title)
		if p.Title == "" || len([]rune(p.Title)) > 200 || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid section", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", id, workspaceID).Scan(&manuscriptID) != nil {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Section forbidden", Status: 403, Code: "SECTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var out sectionNode
		var pID sql.NullString
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.manuscript_sections SET title=$1,version=version+1,updated_at=now() WHERE id=$2 AND workspace_id=$3 AND archived_at IS NULL AND version=$4 RETURNING id::text,manuscript_id::text,parent_id::text,section_type,title,position,version",
			p.Title, id, workspaceID, p.ExpectedVersion,
		).Scan(&out.ID, &out.ManuscriptID, &pID, &out.SectionType, &out.Title, &out.Position, &out.Version)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Section changed", Status: 409, Code: "SECTION_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if pID.Valid {
			val := pID.String
			out.ParentID = &val
		}
		writeJSON(w, 200, out)
	})

	mux.HandleFunc("PUT /internal/sections/{id}/position", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			ParentID        *string `json:"parentId"`
			Position        int     `json:"position"`
			ExpectedVersion int     `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil || p.Position < 0 || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid reorder", Status: 400, Code: "SECTION_REORDER_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID, secType string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text, section_type FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", id, workspaceID).Scan(&manuscriptID, &secType) != nil {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Section forbidden", Status: 403, Code: "SECTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var parentArg any
		if p.ParentID != nil && strings.TrimSpace(*p.ParentID) != "" {
			pid := strings.TrimSpace(*p.ParentID)
			if pid == id || !uuidPattern.MatchString(pid) {
				writeProblem(w, 409, problem{Title: "Invalid hierarchy or cycle", Status: 409, Code: "SECTION_HIERARCHY_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var parentType string
			if db.QueryRowContext(r.Context(), "SELECT section_type FROM platform.manuscript_sections WHERE id=$1 AND manuscript_id=$2 AND workspace_id=$3 AND archived_at IS NULL", pid, manuscriptID, workspaceID).Scan(&parentType) != nil {
				writeProblem(w, 400, problem{Title: "Parent not found", Status: 400, Code: "SECTION_REORDER_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			if (secType == "PART") || (secType == "CHAPTER" && parentType != "PART") || (secType == "SCENE" && parentType != "CHAPTER") {
				writeProblem(w, 400, problem{Title: "Invalid section hierarchy", Status: 400, Code: "SECTION_HIERARCHY_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			parentArg = pid
		} else if secType == "SCENE" {
			writeProblem(w, 400, problem{Title: "Scene requires parent chapter", Status: 400, Code: "SECTION_HIERARCHY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_REORDER_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer func() { _ = tx.Rollback() }()

		var out sectionNode
		var pID sql.NullString
		err = tx.QueryRowContext(
			r.Context(),
			"UPDATE platform.manuscript_sections SET parent_id=$1,position=$2,version=version+1,updated_at=now() WHERE id=$3 AND workspace_id=$4 AND archived_at IS NULL AND version=$5 RETURNING id::text,manuscript_id::text,parent_id::text,section_type,title,position,version",
			parentArg, p.Position, id, workspaceID, p.ExpectedVersion,
		).Scan(&out.ID, &out.ManuscriptID, &pID, &out.SectionType, &out.Title, &out.Position, &out.Version)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Section changed", Status: 409, Code: "SECTION_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_REORDER_FAILED", CorrelationID: correlationID(r)})
			return
		}

		siblingRows, err := tx.QueryContext(
			r.Context(),
			"SELECT id::text FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND section_type=$3 AND parent_id IS NOT DISTINCT FROM $4 AND archived_at IS NULL AND id<>$5 ORDER BY position ASC, created_at ASC",
			manuscriptID, workspaceID, secType, parentArg, id,
		)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_REORDER_FAILED", CorrelationID: correlationID(r)})
			return
		}
		var siblings []string
		for siblingRows.Next() {
			var sid string
			if siblingRows.Scan(&sid) == nil {
				siblings = append(siblings, sid)
			}
		}
		_ = siblingRows.Close()

		targetPos := p.Position
		if targetPos < 0 {
			targetPos = 0
		}
		if targetPos > len(siblings) {
			targetPos = len(siblings)
		}
		ordered := make([]string, 0, len(siblings)+1)
		ordered = append(ordered, siblings[:targetPos]...)
		ordered = append(ordered, id)
		ordered = append(ordered, siblings[targetPos:]...)
		for idx, sid := range ordered {
			if _, err := tx.ExecContext(r.Context(), "UPDATE platform.manuscript_sections SET position=$1,updated_at=now() WHERE id=$2 AND workspace_id=$3", idx, sid, workspaceID); err != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_REORDER_FAILED", CorrelationID: correlationID(r)})
				return
			}
		}
		if err := tx.Commit(); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_REORDER_FAILED", CorrelationID: correlationID(r)})
			return
		}
		out.Position = targetPos
		if pID.Valid {
			val := pID.String
			out.ParentID = &val
		}
		writeJSON(w, 200, out)
	})

	mux.HandleFunc("POST /internal/sections/{id}/archive", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid section", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID, secType string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text, section_type FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", id, workspaceID).Scan(&manuscriptID, &secType) != nil {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Section forbidden", Status: 403, Code: "SECTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_ARCHIVE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer func() { _ = tx.Rollback() }()
		if secType == "PART" {
			var nextPos int
			_ = tx.QueryRowContext(
				r.Context(),
				"SELECT COALESCE(MAX(position), -1) + 1 FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND section_type='CHAPTER' AND parent_id IS NULL AND archived_at IS NULL",
				manuscriptID, workspaceID,
			).Scan(&nextPos)
			childRows, err := tx.QueryContext(
				r.Context(),
				"SELECT id::text FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND section_type='CHAPTER' AND parent_id=$3 AND archived_at IS NULL ORDER BY position ASC, created_at ASC",
				manuscriptID, workspaceID, id,
			)
			if err != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_ARCHIVE_FAILED", CorrelationID: correlationID(r)})
				return
			}
			var childIDs []string
			for childRows.Next() {
				var cid string
				if childRows.Scan(&cid) == nil {
					childIDs = append(childIDs, cid)
				}
			}
			_ = childRows.Close()
			for idx, cid := range childIDs {
				if _, err := tx.ExecContext(
					r.Context(),
					"UPDATE platform.manuscript_sections SET parent_id=NULL,position=$1,version=version+1,updated_at=now() WHERE id=$2 AND workspace_id=$3 AND archived_at IS NULL",
					nextPos+idx, cid, workspaceID,
				); err != nil {
					writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_ARCHIVE_FAILED", CorrelationID: correlationID(r)})
					return
				}
			}
		}
		res, err := tx.ExecContext(r.Context(), "UPDATE platform.manuscript_sections SET archived_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", id, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_ARCHIVE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		n, _ := res.RowsAffected()
		if n != 1 {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err := tx.Commit(); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_ARCHIVE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		w.WriteHeader(204)
	})
}

func authorizeManuscriptAccess(r *http.Request, db *sql.DB, manuscriptID, workspaceID, subject string, writeRequired bool) (string, bool) {
	role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
	if !ok {
		return "", false
	}
	if writeRequired && !rbac.Allows(role, rbac.CapabilityContentWrite) {
		return "", false
	}
	if !writeRequired && !rbac.Allows(role, rbac.CapabilityContentRead) {
		return "", false
	}
	var workID string
	if db.QueryRowContext(r.Context(), "SELECT work_id::text FROM platform.manuscripts WHERE id=$1 AND workspace_id=$2", manuscriptID, workspaceID).Scan(&workID) != nil {
		return "", false
	}
	if _, allowed, err := loadAuthorizedWork(r.Context(), db, workID, workspaceID, subject, role, writeRequired); err != nil || !allowed {
		return "", false
	}
	return workID, true
}

func insertSection(r *http.Request, db *sql.DB, manuscriptID, workspaceID, workID string, parentID *string, sectionType, title string) (sectionNode, error) {
	var pos int
	_ = db.QueryRowContext(r.Context(), "SELECT COALESCE(MAX(position), 0) + 1 FROM platform.manuscript_sections WHERE manuscript_id=$1 AND archived_at IS NULL", manuscriptID).Scan(&pos)
	id := newUUID()
	var parentArg any
	if parentID != nil {
		parentArg = *parentID
	}
	var out sectionNode
	var pID sql.NullString
	err := db.QueryRowContext(
		r.Context(),
		"INSERT INTO platform.manuscript_sections (id, manuscript_id, workspace_id, work_id, parent_id, section_type, title, position) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id::text,manuscript_id::text,parent_id::text,section_type,title,position,version",
		id, manuscriptID, workspaceID, workID, parentArg, sectionType, title, pos,
	).Scan(&out.ID, &out.ManuscriptID, &pID, &out.SectionType, &out.Title, &out.Position, &out.Version)
	if pID.Valid {
		val := pID.String
		out.ParentID = &val
	}
	return out, err
}
