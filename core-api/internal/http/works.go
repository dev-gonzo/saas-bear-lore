package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

type workResponse struct {
	ID          string   `json:"id"`
	WorkspaceID string   `json:"workspaceId"`
	UniverseID  *string  `json:"universeId"`
	Title       string   `json:"title"`
	Synopsis    string   `json:"synopsis"`
	Genre       string   `json:"genre"`
	Authors     []string `json:"authors"`
	Language    string   `json:"language"`
	Restricted   bool     `json:"restricted"`
	Version      int      `json:"version"`
	ArchivedAt   string   `json:"archivedAt,omitempty"`
	ChapterCount int      `json:"chapterCount"`
}

func normalizeAuthors(raw []string) ([]string, bool) {
	if len(raw) > 20 {
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || len([]rune(trimmed)) > 120 {
			return nil, false
		}
		out = append(out, trimmed)
	}
	return out, true
}

func decodeAuthors(raw []byte) []string {
	var authors []string
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &authors)
	}
	if authors == nil {
		return []string{}
	}
	return authors
}

func registerWorkRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	mux.HandleFunc("POST /internal/works", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			Title      string   `json:"title"`
			UniverseID *string  `json:"universeId"`
			Synopsis   string   `json:"synopsis"`
			Genre      string   `json:"genre"`
			Authors    []string `json:"authors"`
			Language   string   `json:"language"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid work", Status: 400, Code: "WORK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Title, p.Synopsis, p.Genre, p.Language = strings.TrimSpace(p.Title), strings.TrimSpace(p.Synopsis), strings.TrimSpace(p.Genre), strings.TrimSpace(p.Language)
		authors, authorsOK := normalizeAuthors(p.Authors)
		if p.Language == "" {
			p.Language = "pt-BR"
		}
		if !authorsOK || p.Title == "" || len([]rune(p.Title)) > 200 || len([]rune(p.Synopsis)) > 8000 || len([]rune(p.Genre)) > 120 || len([]rune(p.Language)) < 2 || len([]rune(p.Language)) > 20 {
			writeProblem(w, 400, problem{Title: "Invalid work", Status: 400, Code: "WORK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var universeArg any
		if p.UniverseID != nil && strings.TrimSpace(*p.UniverseID) != "" {
			uid := strings.TrimSpace(*p.UniverseID)
			if !uuidPattern.MatchString(uid) {
				writeProblem(w, 400, problem{Title: "Invalid universe", Status: 400, Code: "WORK_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var exists int
			if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.universes WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", uid, workspaceID).Scan(&exists) != nil {
				writeProblem(w, 403, problem{Title: "Universe forbidden", Status: 403, Code: "UNIVERSE_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			universeArg = uid
		}
		id := newUUID()
		authorsJSON, _ := json.Marshal(authors)
		var out workResponse
		var uID sql.NullString
		var rawAuthors []byte
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.works (id, workspace_id, universe_id, title, synopsis, genre, authors, language) VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8) RETURNING id::text,workspace_id::text,universe_id::text,title,synopsis,genre,authors,language,restricted,version",
			id, workspaceID, universeArg, p.Title, p.Synopsis, p.Genre, string(authorsJSON), p.Language,
		).Scan(&out.ID, &out.WorkspaceID, &uID, &out.Title, &out.Synopsis, &out.Genre, &rawAuthors, &out.Language, &out.Restricted, &out.Version)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_CREATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		out.Authors = decodeAuthors(rawAuthors)
		if uID.Valid {
			out.UniverseID = &uID.String
		}
		writeJSON(w, 201, out)
	})

	mux.HandleFunc("GET /internal/works", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid work list", Status: 400, Code: "WORK_LIST_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Work list forbidden", Status: 403, Code: "WORK_LIST_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		limit, offset := 20, 0
		if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 100 {
			limit = v
		}
		if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v >= 0 {
			offset = v
		}
		universeID := strings.TrimSpace(r.URL.Query().Get("universeId"))
		independent := r.URL.Query().Get("independent") == "true"
		includeArchived := r.URL.Query().Get("includeArchived") == "true"
		if universeID != "" && !uuidPattern.MatchString(universeID) {
			writeProblem(w, 400, problem{Title: "Invalid universe filter", Status: 400, Code: "WORK_LIST_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		args := []any{workspaceID, role == rbac.RoleOwner, subject}
		query := "SELECT w.id::text,w.workspace_id::text,w.universe_id::text,w.title,w.synopsis,w.genre,w.authors,w.language,w.restricted,w.version,w.archived_at,(SELECT COUNT(*) FROM platform.manuscript_sections ms JOIN platform.manuscripts m ON m.id=ms.manuscript_id WHERE m.work_id=w.id AND ms.section_type='CHAPTER' AND ms.archived_at IS NULL) FROM platform.works w WHERE w.workspace_id=$1 AND (w.restricted=false OR $2=true OR EXISTS (SELECT 1 FROM platform.work_permissions p WHERE p.work_id=w.id AND p.subject=$3))"
		if !includeArchived {
			query += " AND w.archived_at IS NULL"
		}
		if universeID != "" {
			args = append(args, universeID)
			query += " AND w.universe_id=$" + strconv.Itoa(len(args))
		} else if independent {
			query += " AND w.universe_id IS NULL"
		}
		args = append(args, limit, offset)
		query += " ORDER BY w.created_at DESC LIMIT $" + strconv.Itoa(len(args)-1) + " OFFSET $" + strconv.Itoa(len(args))
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_LIST_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]workResponse, 0)
		for rows.Next() {
			var item workResponse
			var uID sql.NullString
			var rawAuthors []byte
			var archivedAt sql.NullTime
			if rows.Scan(&item.ID, &item.WorkspaceID, &uID, &item.Title, &item.Synopsis, &item.Genre, &rawAuthors, &item.Language, &item.Restricted, &item.Version, &archivedAt, &item.ChapterCount) != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_LIST_FAILED", CorrelationID: correlationID(r)})
				return
			}
			item.Authors = decodeAuthors(rawAuthors)
			if uID.Valid {
				item.UniverseID = &uID.String
			}
			if archivedAt.Valid {
				item.ArchivedAt = archivedAt.Time.UTC().Format(time.RFC3339)
			}
			items = append(items, item)
		}
		writeJSON(w, 200, map[string]any{"items": items, "limit": limit, "offset": offset})
	})

	mux.HandleFunc("GET /internal/works/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid work", Status: 400, Code: "WORK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		item, allowed, err := loadAuthorizedWork(r.Context(), db, id, workspaceID, subject, role, false)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_READ_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if !allowed {
			writeProblem(w, 404, problem{Title: "Work unavailable", Status: 404, Code: "WORK_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, item)
	})

	mux.HandleFunc("PATCH /internal/works/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Title           string   `json:"title"`
			Synopsis        string   `json:"synopsis"`
			Genre           string   `json:"genre"`
			Authors         []string `json:"authors"`
			Language        string   `json:"language"`
			ExpectedVersion int      `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid work", Status: 400, Code: "WORK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Title, p.Synopsis, p.Genre, p.Language = strings.TrimSpace(p.Title), strings.TrimSpace(p.Synopsis), strings.TrimSpace(p.Genre), strings.TrimSpace(p.Language)
		authors, authorsOK := normalizeAuthors(p.Authors)
		if p.Language == "" {
			p.Language = "pt-BR"
		}
		if !authorsOK || p.Title == "" || len([]rune(p.Title)) > 200 || len([]rune(p.Synopsis)) > 8000 || len([]rune(p.Genre)) > 120 || len([]rune(p.Language)) < 2 || len([]rune(p.Language)) > 20 || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid work", Status: 400, Code: "WORK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		current, allowed, err := loadAuthorizedWork(r.Context(), db, id, workspaceID, subject, role, true)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if !allowed {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if current.ArchivedAt != "" {
			writeProblem(w, 409, problem{Title: "Work archived", Status: 409, Code: "WORK_ARCHIVED", CorrelationID: correlationID(r)})
			return
		}
		if p.Authors == nil {
			authors = current.Authors
		}
		authorsJSON, _ := json.Marshal(authors)
		var out workResponse
		var uID sql.NullString
		var rawAuthors []byte
		err = db.QueryRowContext(
			r.Context(),
			"UPDATE platform.works SET title=$1,synopsis=$2,genre=$3,authors=$4::jsonb,language=$5,version=version+1,updated_at=now() WHERE id=$6 AND workspace_id=$7 AND archived_at IS NULL AND version=$8 RETURNING id::text,workspace_id::text,universe_id::text,title,synopsis,genre,authors,language,restricted,version",
			p.Title, p.Synopsis, p.Genre, string(authorsJSON), p.Language, id, workspaceID, p.ExpectedVersion,
		).Scan(&out.ID, &out.WorkspaceID, &uID, &out.Title, &out.Synopsis, &out.Genre, &rawAuthors, &out.Language, &out.Restricted, &out.Version)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Work changed", Status: 409, Code: "WORK_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		out.Authors = decodeAuthors(rawAuthors)
		if uID.Valid {
			out.UniverseID = &uID.String
		}
		writeJSON(w, 200, out)
	})

	mux.HandleFunc("PUT /internal/works/{id}/universe", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			UniverseID      *string `json:"universeId"`
			ExpectedVersion int     `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid work link", Status: 400, Code: "WORK_LINK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		current, allowed, err := loadAuthorizedWork(r.Context(), db, id, workspaceID, subject, role, true)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_LINK_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if !allowed {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if current.ArchivedAt != "" {
			writeProblem(w, 409, problem{Title: "Work archived", Status: 409, Code: "WORK_ARCHIVED", CorrelationID: correlationID(r)})
			return
		}
		var universeArg any
		if p.UniverseID != nil && strings.TrimSpace(*p.UniverseID) != "" {
			uid := strings.TrimSpace(*p.UniverseID)
			if !uuidPattern.MatchString(uid) {
				writeProblem(w, 400, problem{Title: "Invalid universe", Status: 400, Code: "WORK_LINK_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var exists int
			if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.universes WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL", uid, workspaceID).Scan(&exists) != nil {
				writeProblem(w, 403, problem{Title: "Universe forbidden", Status: 403, Code: "UNIVERSE_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			universeArg = uid
		}
		var out workResponse
		var uID sql.NullString
		err = db.QueryRowContext(
			r.Context(),
			"UPDATE platform.works SET universe_id=$1,version=version+1,updated_at=now() WHERE id=$2 AND workspace_id=$3 AND archived_at IS NULL AND version=$4 RETURNING id::text,workspace_id::text,universe_id::text,title,synopsis,genre,language,restricted,version",
			universeArg, id, workspaceID, p.ExpectedVersion,
		).Scan(&out.ID, &out.WorkspaceID, &uID, &out.Title, &out.Synopsis, &out.Genre, &out.Language, &out.Restricted, &out.Version)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Work changed", Status: 409, Code: "WORK_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_LINK_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if uID.Valid {
			out.UniverseID = &uID.String
		}
		writeJSON(w, 200, out)
	})

	for _, action := range []struct {
		path    string
		archive bool
	}{{"POST /internal/works/{id}/archive", true}, {"POST /internal/works/{id}/restore", false}} {
		act := action
		mux.HandleFunc(act.path, func(w http.ResponseWriter, r *http.Request) {
			if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
				http.Error(w, "unauthorized", 401)
				return
			}
			subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
			if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
				writeProblem(w, 400, problem{Title: "Invalid work", Status: 400, Code: "WORK_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
			if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
				writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			_, allowed, err := loadAuthorizedWork(r.Context(), db, id, workspaceID, subject, role, true)
			if err != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_LIFECYCLE_FAILED", CorrelationID: correlationID(r)})
				return
			}
			if !allowed {
				writeProblem(w, 404, problem{Title: "Work unavailable", Status: 404, Code: "WORK_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			q := "UPDATE platform.works SET archived_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL"
			if !act.archive {
				q = "UPDATE platform.works SET archived_at=NULL,version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND archived_at IS NOT NULL"
			}
			res, err := db.ExecContext(r.Context(), q, id, workspaceID)
			if err != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_LIFECYCLE_FAILED", CorrelationID: correlationID(r)})
				return
			}
			n, _ := res.RowsAffected()
			if n != 1 {
				writeProblem(w, 404, problem{Title: "Work unavailable", Status: 404, Code: "WORK_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			w.WriteHeader(204)
		})
	}

	mux.HandleFunc("POST /internal/works/{id}/duplicate", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid work", Status: 400, Code: "WORK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "WORK_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		srcWork, allowed, err := loadAuthorizedWork(r.Context(), db, id, workspaceID, subject, role, true)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_DUPLICATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if !allowed {
			writeProblem(w, 404, problem{Title: "Work not found", Status: 404, Code: "WORK_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_DUPLICATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer tx.Rollback()

		copyTitle := strings.TrimSpace(srcWork.Title) + " (cópia)"
		if len([]rune(copyTitle)) > 160 {
			rTitle := []rune(copyTitle)
			copyTitle = string(rTitle[:160])
		}
		newWorkID := newUUID()
		authorsJSON, _ := json.Marshal(srcWork.Authors)
		var universeArg any
		if srcWork.UniverseID != nil && strings.TrimSpace(*srcWork.UniverseID) != "" {
			universeArg = strings.TrimSpace(*srcWork.UniverseID)
		}
		var newWork workResponse
		var uID sql.NullString
		var rawAuthors []byte
		err = tx.QueryRowContext(
			r.Context(),
			`INSERT INTO platform.works (id, workspace_id, universe_id, title, synopsis, genre, authors, language, restricted)
			 VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9)
			 RETURNING id::text, workspace_id::text, universe_id::text, title, synopsis, genre, authors, language, restricted, version`,
			newWorkID, workspaceID, universeArg, copyTitle, srcWork.Synopsis, srcWork.Genre, string(authorsJSON), srcWork.Language, srcWork.Restricted,
		).Scan(&newWork.ID, &newWork.WorkspaceID, &uID, &newWork.Title, &newWork.Synopsis, &newWork.Genre, &rawAuthors, &newWork.Language, &newWork.Restricted, &newWork.Version)
		if uID.Valid {
			newWork.UniverseID = &uID.String
		}
		if len(rawAuthors) > 0 {
			_ = json.Unmarshal(rawAuthors, &newWork.Authors)
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable: " + err.Error(), Status: 503, Code: "WORK_DUPLICATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		var oldMsID string
		var msContent []byte
		if tx.QueryRowContext(r.Context(), "SELECT id::text, content_json::text FROM platform.manuscripts WHERE work_id=$1 AND workspace_id=$2", id, workspaceID).Scan(&oldMsID, &msContent) == nil {
			newMsID := newUUID()
			if _, err := tx.ExecContext(r.Context(), "INSERT INTO platform.manuscripts (id, workspace_id, work_id, content_json, version) VALUES ($1, $2, $3, $4::jsonb, 1)", newMsID, workspaceID, newWork.ID, string(msContent)); err != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_DUPLICATE_FAILED", CorrelationID: correlationID(r)})
				return
			}
			if _, err := tx.ExecContext(
				r.Context(),
				`INSERT INTO platform.manuscript_layout_settings (manuscript_id, workspace_id, default_layout, chapter_opening)
				 SELECT $1, workspace_id, default_layout, chapter_opening FROM platform.manuscript_layout_settings WHERE manuscript_id=$2 AND workspace_id=$3
				 ON CONFLICT (manuscript_id) DO NOTHING`,
				newMsID, oldMsID, workspaceID,
			); err != nil {
				writeProblem(w, 503, problem{Title: "Layout copy failed: " + err.Error(), Status: 503, Code: "WORK_DUPLICATE_FAILED", CorrelationID: correlationID(r)})
				return
			}
			secRows, err := tx.QueryContext(
				r.Context(),
				`SELECT id::text, parent_id::text, section_type, title, position, content_json::text, plain_text, word_count, COALESCE(chapter_opening::text, '')
				 FROM platform.manuscript_sections
				 WHERE manuscript_id=$1 AND workspace_id=$2 AND archived_at IS NULL
				 ORDER BY CASE WHEN parent_id IS NULL THEN 0 ELSE 1 END, position ASC, created_at ASC`,
				oldMsID, workspaceID,
			)
			if err != nil {
				writeProblem(w, 503, problem{Title: "Sections query failed: " + err.Error(), Status: 503, Code: "WORK_DUPLICATE_FAILED", CorrelationID: correlationID(r)})
				return
			}
			type secRow struct {
				oldID, parentID, secType, title, plain, content, opening string
				pos, words                                               int
			}
			var list []secRow
			for secRows.Next() {
				var s secRow
				var pID sql.NullString
				if secRows.Scan(&s.oldID, &pID, &s.secType, &s.title, &s.pos, &s.content, &s.plain, &s.words, &s.opening) == nil {
					if pID.Valid {
						s.parentID = pID.String
					}
					list = append(list, s)
				}
			}
			secRows.Close()
			idMap := make(map[string]string, len(list))
			for _, s := range list {
				var newParent *string
				if s.parentID != "" {
					if mapped, ok := idMap[s.parentID]; ok {
						newParent = &mapped
					}
				}
				var openingArg any
				if s.opening != "" {
					openingArg = s.opening
				}
				newSecID := newUUID()
				if _, err := tx.ExecContext(
					r.Context(),
					`INSERT INTO platform.manuscript_sections (id, manuscript_id, workspace_id, work_id, parent_id, section_type, title, position, content_json, plain_text, word_count, chapter_opening, version)
					 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10, $11, $12::jsonb, 1)`,
					newSecID, newMsID, workspaceID, newWork.ID, newParent, s.secType, s.title, s.pos, s.content, s.plain, s.words, openingArg,
				); err != nil {
					writeProblem(w, 503, problem{Title: "Section copy failed: " + err.Error(), Status: 503, Code: "WORK_DUPLICATE_FAILED", CorrelationID: correlationID(r)})
					return
				}
				idMap[s.oldID] = newSecID
				if s.secType == "CHAPTER" {
					newWork.ChapterCount++
				}
			}
		}
		if err := tx.Commit(); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_DUPLICATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, newWork)
	})

	mux.HandleFunc("PUT /internal/works/{id}/permissions", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Restricted bool `json:"restricted"`
			Members    []struct {
				Subject     string `json:"subject"`
				AccessLevel string `json:"accessLevel"`
			} `json:"members"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid permissions", Status: 400, Code: "WORK_PERMISSIONS_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Permissions forbidden", Status: 403, Code: "WORK_PERMISSIONS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists int
		if err := db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.works WHERE id=$1 AND workspace_id=$2", id, workspaceID).Scan(&exists); err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Work unavailable", Status: 404, Code: "WORK_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		} else if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_PERMISSIONS_FAILED", CorrelationID: correlationID(r)})
			return
		}
		for _, m := range p.Members {
			if strings.TrimSpace(m.Subject) == "" || (m.AccessLevel != "READ" && m.AccessLevel != "WRITE" && m.AccessLevel != "ADMIN") {
				writeProblem(w, 400, problem{Title: "Invalid permission entry", Status: 400, Code: "WORK_PERMISSIONS_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var memberExists int
			if db.QueryRowContext(r.Context(), "SELECT 1 FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, strings.TrimSpace(m.Subject)).Scan(&memberExists) != nil {
				writeProblem(w, 400, problem{Title: "Subject is not a workspace member", Status: 400, Code: "WORK_PERMISSIONS_REJECTED", CorrelationID: correlationID(r)})
				return
			}
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_PERMISSIONS_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(r.Context(), "UPDATE platform.works SET restricted=$1,updated_at=now() WHERE id=$2 AND workspace_id=$3", p.Restricted, id, workspaceID); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_PERMISSIONS_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM platform.work_permissions WHERE work_id=$1", id); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_PERMISSIONS_FAILED", CorrelationID: correlationID(r)})
			return
		}
		for _, m := range p.Members {
			if _, err := tx.ExecContext(r.Context(), "INSERT INTO platform.work_permissions (work_id, subject, access_level) VALUES ($1,$2,$3)", id, strings.TrimSpace(m.Subject), m.AccessLevel); err != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_PERMISSIONS_FAILED", CorrelationID: correlationID(r)})
				return
			}
		}
		if err := tx.Commit(); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORK_PERMISSIONS_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"workId": id, "restricted": p.Restricted, "members": p.Members})
	})
}

func workspaceMemberRole(ctx context.Context, db *sql.DB, workspaceID, subject string) (string, bool) {
	var role string
	if err := db.QueryRowContext(ctx, "SELECT role FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, subject).Scan(&role); err != nil {
		return "", false
	}
	return role, true
}

func loadAuthorizedWork(ctx context.Context, db *sql.DB, id, workspaceID, subject, role string, writeRequired bool) (workResponse, bool, error) {
	var out workResponse
	var uID sql.NullString
	var rawAuthors []byte
	var archivedAt sql.NullTime
	err := db.QueryRowContext(
		ctx,
		"SELECT id::text,workspace_id::text,universe_id::text,title,synopsis,genre,authors,language,restricted,version,archived_at FROM platform.works WHERE id=$1 AND workspace_id=$2",
		id, workspaceID,
	).Scan(&out.ID, &out.WorkspaceID, &uID, &out.Title, &out.Synopsis, &out.Genre, &rawAuthors, &out.Language, &out.Restricted, &out.Version, &archivedAt)
	if err == sql.ErrNoRows {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	out.Authors = decodeAuthors(rawAuthors)
	if uID.Valid {
		out.UniverseID = &uID.String
	}
	if archivedAt.Valid {
		out.ArchivedAt = archivedAt.Time.UTC().Format(time.RFC3339)
	}
	if !out.Restricted || role == rbac.RoleOwner {
		return out, true, nil
	}
	var level string
	err = db.QueryRowContext(ctx, "SELECT access_level FROM platform.work_permissions WHERE work_id=$1 AND subject=$2", id, subject).Scan(&level)
	if err == sql.ErrNoRows {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if writeRequired && level != "WRITE" && level != "ADMIN" {
		return out, false, nil
	}
	return out, true, nil
}
