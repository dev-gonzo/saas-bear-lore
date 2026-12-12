package http

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
)

type tiptapNode struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Marks   []tiptapMark   `json:"marks,omitempty"`
	Text    string         `json:"text,omitempty"`
	Content []tiptapNode   `json:"content,omitempty"`
}

type tiptapMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

func registerManuscriptRevisionRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-083: Restaurar seção
	mux.HandleFunc("POST /internal/sections/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid section", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND archived_at IS NOT NULL", id, workspaceID).Scan(&manuscriptID) != nil {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Section forbidden", Status: 403, Code: "SECTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		res, err := db.ExecContext(r.Context(), "UPDATE platform.manuscript_sections SET archived_at=NULL,version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND archived_at IS NOT NULL", id, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SECTION_RESTORE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		w.WriteHeader(204)
	})

	// UC-084: Consultar conteúdo atual de capítulo ou cena
	getSectionContent := func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid section", Status: 400, Code: "SCENE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID, title string
		var version int
		var rawContent []byte
		err := db.QueryRowContext(
			r.Context(),
			"SELECT manuscript_id::text,title,version,content_json FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND section_type IN ('CHAPTER', 'SCENE') AND archived_at IS NULL",
			id, workspaceID,
		).Scan(&manuscriptID, &title, &version, &rawContent)
		if err != nil {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SCENE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Section forbidden", Status: 403, Code: "SCENE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"sectionId":    id,
			"manuscriptId": manuscriptID,
			"title":        title,
			"version":      version,
			"content":      json.RawMessage(rawContent),
		})
	}
	mux.HandleFunc("GET /internal/scenes/{id}/content", getSectionContent)
	mux.HandleFunc("GET /internal/sections/{id}/content", getSectionContent)

	// UC-084 / UC-085 / UC-086: Editar texto de capítulo ou cena, derivar texto puro e registrar revisão imutável
	persistSectionContent := func(w http.ResponseWriter, r *http.Request, subject, workspaceID, id string, expectedVersion int, rawContent json.RawMessage) {
		var doc tiptapNode
		if json.Unmarshal(rawContent, &doc) != nil || doc.Type != "doc" {
			writeProblem(w, 400, problem{Title: "Invalid Tiptap document", Status: 400, Code: "SCENE_CONTENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID, workID, manuscriptName, sectionName string
		var previousWordCount int
		if db.QueryRowContext(r.Context(), `SELECT s.manuscript_id::text,s.work_id::text,w.title,s.title,s.word_count
			FROM platform.manuscript_sections s JOIN platform.works w ON w.id=s.work_id
			WHERE s.id=$1 AND s.workspace_id=$2 AND s.section_type IN ('CHAPTER', 'SCENE') AND s.archived_at IS NULL`, id, workspaceID).Scan(&manuscriptID, &workID, &manuscriptName, &sectionName, &previousWordCount) != nil {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SCENE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Scene forbidden", Status: 403, Code: "SCENE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}

		canonicalJSON, _ := json.Marshal(doc)
		plainText := tiptapToPlainText(doc)
		wordCount := countWords(plainText)
		sum := sha256.Sum256(canonicalJSON)
		contentHash := hex.EncodeToString(sum[:])

		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SCENE_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer tx.Rollback()

		var currentRev int
		var lastHash string
		err = tx.QueryRowContext(r.Context(), "SELECT revision_number, content_hash FROM platform.manuscript_revisions WHERE section_id=$1 ORDER BY revision_number DESC LIMIT 1", id).Scan(&currentRev, &lastHash)
		if err == sql.ErrNoRows {
			currentRev = 0
			lastHash = ""
		} else if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SCENE_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}

		newRevNum := currentRev
		revisionCreated := false
		if contentHash != lastHash || currentRev == 0 {
			newRevNum = currentRev + 1
			revisionCreated = true
		}

		var newVersion int
		err = tx.QueryRowContext(
			r.Context(),
			"UPDATE platform.manuscript_sections SET content_json=$1,plain_text=$2,word_count=$3,current_revision_number=$4,version=version+1,updated_at=now() WHERE id=$5 AND workspace_id=$6 AND archived_at IS NULL AND version=$7 RETURNING version",
			canonicalJSON, plainText, wordCount, newRevNum, id, workspaceID, expectedVersion,
		).Scan(&newVersion)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Scene changed", Status: 409, Code: "SCENE_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SCENE_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}

		if revisionCreated {
			if _, err := tx.ExecContext(
				r.Context(),
				"INSERT INTO platform.manuscript_revisions (id, workspace_id, manuscript_id, section_id, revision_number, content_json, plain_text, content_hash, word_count, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)",
				newUUID(), workspaceID, manuscriptID, id, newRevNum, canonicalJSON, plainText, contentHash, wordCount, subject,
			); err != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "REVISION_INSERT_FAILED", CorrelationID: correlationID(r)})
				return
			}
			wordDelta := 0
			// Revisões existentes fornecem o baseline; uma seção nova e vazia conta
			// seu primeiro texto como escrita. Conteúdo importado já tem revisão inicial.
			if currentRev > 0 || previousWordCount == 0 {
				wordDelta = wordCount - previousWordCount
			}
			wordsAdded, wordsRemoved := 0, 0
			if wordDelta > 0 {
				wordsAdded = wordDelta
			} else if wordDelta < 0 {
				wordsRemoved = -wordDelta
			}
			if _, err := tx.ExecContext(r.Context(), `INSERT INTO platform.manuscript_activity_log
				(id,workspace_id,event_type,manuscript_id,manuscript_name,work_id,section_id,section_name,word_count,word_delta,words_added,words_removed,character_count,actor_id)
				VALUES ($1,$2,'SAVE',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
				newUUID(), workspaceID, manuscriptID, manuscriptName, workID, id, sectionName, wordCount, wordDelta, wordsAdded, wordsRemoved, len([]rune(plainText)), subject,
			); err != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "ACTIVITY_LOG_FAILED", CorrelationID: correlationID(r)})
				return
			}
		}

		if err := tx.Commit(); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SCENE_UPDATE_FAILED", CorrelationID: correlationID(r)})
			return
		}

		writeJSON(w, 200, map[string]any{
			"id":              id,
			"version":         newVersion,
			"revisionNumber":  newRevNum,
			"revisionCreated": revisionCreated,
			"plainText":       plainText,
			"wordCount":       wordCount,
			"content":         json.RawMessage(canonicalJSON),
		})
	}

	putSectionContent := func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Content         json.RawMessage `json:"content"`
			ExpectedVersion int             `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024*1024)).Decode(&p) != nil || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid section content", Status: 400, Code: "SCENE_CONTENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		persistSectionContent(w, r, subject, workspaceID, id, p.ExpectedVersion, p.Content)
	}
	mux.HandleFunc("PUT /internal/scenes/{id}/content", putSectionContent)
	mux.HandleFunc("PUT /internal/sections/{id}/content", putSectionContent)

	type chunkSession struct {
		Total     int
		Chunks    map[int]string
		UpdatedAt time.Time
	}
	var chunkMu sync.Mutex
	chunkSessions := make(map[string]*chunkSession)

	mux.HandleFunc("POST /internal/sections/{id}/content/chunk", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			UploadID    string `json:"uploadId"`
			ChunkIndex  int    `json:"chunkIndex"`
			TotalChunks int    `json:"totalChunks"`
			Data        string `json:"data"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) ||
			json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*1024*1024)).Decode(&p) != nil ||
			strings.TrimSpace(p.UploadID) == "" || p.TotalChunks < 1 || p.ChunkIndex < 0 || p.ChunkIndex >= p.TotalChunks {
			writeProblem(w, 400, problem{Title: "Invalid chunk", Status: 400, Code: "SCENE_CHUNK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		key := workspaceID + ":" + id + ":" + p.UploadID
		now := time.Now()
		chunkMu.Lock()
		for k, v := range chunkSessions {
			if now.Sub(v.UpdatedAt) > 10*time.Minute {
				delete(chunkSessions, k)
			}
		}
		sess, ok := chunkSessions[key]
		if !ok {
			sess = &chunkSession{Total: p.TotalChunks, Chunks: make(map[int]string, p.TotalChunks)}
			chunkSessions[key] = sess
		}
		sess.Chunks[p.ChunkIndex] = p.Data
		sess.UpdatedAt = now
		received := len(sess.Chunks)
		chunkMu.Unlock()
		writeJSON(w, 200, map[string]any{"uploadId": p.UploadID, "received": received, "totalChunks": p.TotalChunks})
	})

	mux.HandleFunc("POST /internal/sections/{id}/content/commit", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			UploadID        string `json:"uploadId"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) ||
			json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil ||
			strings.TrimSpace(p.UploadID) == "" || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid chunk commit", Status: 400, Code: "SCENE_CHUNK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		key := workspaceID + ":" + id + ":" + p.UploadID
		chunkMu.Lock()
		sess, ok := chunkSessions[key]
		if ok {
			delete(chunkSessions, key)
		}
		chunkMu.Unlock()
		if !ok || len(sess.Chunks) != sess.Total {
			writeProblem(w, 400, problem{Title: "Missing content chunks", Status: 400, Code: "SCENE_CHUNK_INCOMPLETE", CorrelationID: correlationID(r)})
			return
		}
		var assembled strings.Builder
		for i := 0; i < sess.Total; i++ {
			part, exists := sess.Chunks[i]
			if !exists {
				writeProblem(w, 400, problem{Title: "Missing content chunk", Status: 400, Code: "SCENE_CHUNK_INCOMPLETE", CorrelationID: correlationID(r)})
				return
			}
			assembled.WriteString(part)
		}
		persistSectionContent(w, r, subject, workspaceID, id, p.ExpectedVersion, json.RawMessage(assembled.String()))
	})

	// UC-089: Consultar histórico de revisões
	mux.HandleFunc("GET /internal/scenes/{id}/revisions", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid scene", Status: 400, Code: "SCENE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND section_type='SCENE'", id, workspaceID).Scan(&manuscriptID) != nil {
			writeProblem(w, 404, problem{Title: "Scene not found", Status: 404, Code: "SCENE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Scene forbidden", Status: 403, Code: "SCENE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text,revision_number,plain_text,content_hash,word_count,created_by,created_at FROM platform.manuscript_revisions WHERE section_id=$1 AND workspace_id=$2 ORDER BY revision_number DESC", id, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "REVISIONS_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var revID, plainText, hash, createdBy string
			var revNum, wordCount int
			var createdAt time.Time
			if rows.Scan(&revID, &revNum, &plainText, &hash, &wordCount, &createdBy, &createdAt) == nil {
				items = append(items, map[string]any{
					"id":             revID,
					"revisionNumber": revNum,
					"plainText":      plainText,
					"contentHash":    hash,
					"wordCount":      wordCount,
					"createdBy":      createdBy,
					"createdAt":      createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-090: Comparar revisões sem modificar conteúdo
	mux.HandleFunc("GET /internal/scenes/{id}/diff", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		fromRev, err1 := strconv.Atoi(r.URL.Query().Get("from"))
		toRev, err2 := strconv.Atoi(r.URL.Query().Get("to"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || err1 != nil || err2 != nil || fromRev < 1 || toRev < 1 {
			writeProblem(w, 400, problem{Title: "Invalid diff parameters", Status: 400, Code: "DIFF_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND section_type='SCENE'", id, workspaceID).Scan(&manuscriptID) != nil {
			writeProblem(w, 404, problem{Title: "Scene not found", Status: 404, Code: "SCENE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Scene forbidden", Status: 403, Code: "SCENE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var fromText, toText string
		if db.QueryRowContext(r.Context(), "SELECT plain_text FROM platform.manuscript_revisions WHERE section_id=$1 AND workspace_id=$2 AND revision_number=$3", id, workspaceID, fromRev).Scan(&fromText) != nil ||
			db.QueryRowContext(r.Context(), "SELECT plain_text FROM platform.manuscript_revisions WHERE section_id=$1 AND workspace_id=$2 AND revision_number=$3", id, workspaceID, toRev).Scan(&toText) != nil {
			writeProblem(w, 404, problem{Title: "Revision not found", Status: 404, Code: "REVISION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		ops := computeLineDiff(fromText, toText)
		writeJSON(w, 200, map[string]any{"sceneId": id, "from": fromRev, "to": toRev, "changes": ops})
	})

	// UC-091: Restaurar revisão preservando histórico anterior
	mux.HandleFunc("POST /internal/scenes/{id}/restore", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			RevisionNumber  int `json:"revisionNumber"`
			ExpectedVersion int `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&p) != nil || p.RevisionNumber < 1 || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid restore request", Status: 400, Code: "REVISION_RESTORE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND section_type='SCENE' AND archived_at IS NULL", id, workspaceID).Scan(&manuscriptID) != nil {
			writeProblem(w, 404, problem{Title: "Scene not found", Status: 404, Code: "SCENE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Scene forbidden", Status: 403, Code: "SCENE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var contentJSON []byte
		var plainText, hash string
		var wordCount int
		if db.QueryRowContext(r.Context(), "SELECT content_json, plain_text, content_hash, word_count FROM platform.manuscript_revisions WHERE section_id=$1 AND workspace_id=$2 AND revision_number=$3", id, workspaceID, p.RevisionNumber).Scan(&contentJSON, &plainText, &hash, &wordCount) != nil {
			writeProblem(w, 404, problem{Title: "Revision not found", Status: 404, Code: "REVISION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "REVISION_RESTORE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer tx.Rollback()
		var maxRev int
		_ = tx.QueryRowContext(r.Context(), "SELECT COALESCE(MAX(revision_number),0) FROM platform.manuscript_revisions WHERE section_id=$1", id).Scan(&maxRev)
		nextRev := maxRev + 1
		var newVersion int
		err = tx.QueryRowContext(
			r.Context(),
			"UPDATE platform.manuscript_sections SET content_json=$1,plain_text=$2,word_count=$3,current_revision_number=$4,version=version+1,updated_at=now() WHERE id=$5 AND workspace_id=$6 AND archived_at IS NULL AND version=$7 RETURNING version",
			contentJSON, plainText, wordCount, nextRev, id, workspaceID, p.ExpectedVersion,
		).Scan(&newVersion)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Scene changed", Status: 409, Code: "SCENE_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "REVISION_RESTORE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if _, err := tx.ExecContext(
			r.Context(),
			"INSERT INTO platform.manuscript_revisions (id, workspace_id, manuscript_id, section_id, revision_number, content_json, plain_text, content_hash, word_count, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)",
			newUUID(), workspaceID, manuscriptID, id, nextRev, contentJSON, plainText, hash, wordCount, subject,
		); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "REVISION_RESTORE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if err := tx.Commit(); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "REVISION_RESTORE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": id, "version": newVersion, "revisionNumber": nextRev, "restoredFrom": p.RevisionNumber, "plainText": plainText, "wordCount": wordCount})
	})

	// UC-093: Contar palavras das cenas ativas
	mux.HandleFunc("GET /internal/manuscripts/{id}/word-count", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) {
			writeProblem(w, 400, problem{Title: "Invalid manuscript", Status: 400, Code: "WORD_COUNT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, id, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var totalWords, sceneCount int
		err := db.QueryRowContext(
			r.Context(),
			"SELECT COALESCE(SUM(word_count),0), COUNT(*) FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND section_type='SCENE' AND archived_at IS NULL",
			id, workspaceID,
		).Scan(&totalWords, &sceneCount)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "WORD_COUNT_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"manuscriptId": id, "totalWords": totalWords, "activeScenes": sceneCount})
	})

	// UC-094: Criar e listar snapshots imutáveis
	mux.HandleFunc("POST /internal/manuscripts/{id}/snapshots", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Label string `json:"label"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid snapshot", Status: 400, Code: "SNAPSHOT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Label = strings.TrimSpace(p.Label)
		if p.Label == "" || len([]rune(p.Label)) > 120 {
			writeProblem(w, 400, problem{Title: "Invalid snapshot label", Status: 400, Code: "SNAPSHOT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, id, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text,section_type,title,plain_text,word_count,current_revision_number FROM platform.manuscript_sections WHERE manuscript_id=$1 AND workspace_id=$2 AND archived_at IS NULL ORDER BY position ASC, created_at ASC", id, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SNAPSHOT_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		var sections []map[string]any
		var fullText strings.Builder
		totalWords := 0
		for rows.Next() {
			var secID, secType, title, plain string
			var wc, rev int
			if rows.Scan(&secID, &secType, &title, &plain, &wc, &rev) == nil {
				sections = append(sections, map[string]any{"id": secID, "sectionType": secType, "title": title, "plainText": plain, "wordCount": wc, "revisionNumber": rev})
				totalWords += wc
				if secType == "CHAPTER" || secType == "PART" {
					fullText.WriteString("# " + title + "\n\n")
				} else if plain != "" {
					fullText.WriteString(plain + "\n\n")
				}
			}
		}
		secJSON, _ := json.Marshal(sections)
		snapID := newUUID()
		plainSnapshot := strings.TrimSpace(fullText.String())
		if _, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.manuscript_snapshots (id, workspace_id, manuscript_id, label, sections_json, plain_text, word_count, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)",
			snapID, workspaceID, id, p.Label, secJSON, plainSnapshot, totalWords, subject,
		); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SNAPSHOT_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": snapID, "manuscriptId": id, "label": p.Label, "wordCount": totalWords, "plainText": plainSnapshot})
	})

	mux.HandleFunc("GET /internal/manuscripts/{id}/snapshots", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		if _, ok := authorizeManuscriptAccess(r, db, id, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Manuscript forbidden", Status: 403, Code: "MANUSCRIPT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text,label,plain_text,word_count,created_at FROM platform.manuscript_snapshots WHERE manuscript_id=$1 AND workspace_id=$2 ORDER BY created_at DESC", id, workspaceID)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "SNAPSHOTS_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var snapID, label, plain string
			var wc int
			var createdAt time.Time
			if rows.Scan(&snapID, &label, &plain, &wc, &createdAt) == nil {
				items = append(items, map[string]any{"id": snapID, "label": label, "plainText": plain, "wordCount": wc, "createdAt": createdAt.UTC().Format(time.RFC3339)})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-095 / UC-096 / UC-097: Comentários ancorados e resolução
	mux.HandleFunc("POST /internal/scenes/{id}/comments", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			RevisionNumber int    `json:"revisionNumber"`
			AnchorFrom     int    `json:"anchorFrom"`
			AnchorTo       int    `json:"anchorTo"`
			Body           string `json:"body"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid comment", Status: 400, Code: "COMMENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Body = strings.TrimSpace(p.Body)
		if p.Body == "" || len([]rune(p.Body)) > 2000 || p.RevisionNumber < 1 || p.AnchorFrom < 0 || p.AnchorTo < p.AnchorFrom {
			writeProblem(w, 400, problem{Title: "Invalid comment anchor", Status: 400, Code: "COMMENT_ANCHOR_INVALID", CorrelationID: correlationID(r)})
			return
		}
		var manuscriptID string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND section_type='SCENE'", id, workspaceID).Scan(&manuscriptID) != nil {
			writeProblem(w, 404, problem{Title: "Scene not found", Status: 404, Code: "SCENE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Scene forbidden", Status: 403, Code: "SCENE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var plainText string
		if db.QueryRowContext(r.Context(), "SELECT plain_text FROM platform.manuscript_revisions WHERE section_id=$1 AND workspace_id=$2 AND revision_number=$3", id, workspaceID, p.RevisionNumber).Scan(&plainText) != nil {
			writeProblem(w, 404, problem{Title: "Revision not found", Status: 404, Code: "REVISION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if p.AnchorTo > len([]rune(plainText)) {
			writeProblem(w, 400, problem{Title: "Anchor out of bounds", Status: 400, Code: "COMMENT_ANCHOR_INVALID", CorrelationID: correlationID(r)})
			return
		}
		commentID := newUUID()
		if _, err := db.ExecContext(
			r.Context(),
			"INSERT INTO platform.manuscript_comments (id, workspace_id, manuscript_id, section_id, revision_number, anchor_from, anchor_to, body, status, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'OPEN',$9)",
			commentID, workspaceID, manuscriptID, id, p.RevisionNumber, p.AnchorFrom, p.AnchorTo, p.Body, subject,
		); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "COMMENT_CREATE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"id": commentID, "sectionId": id, "revisionNumber": p.RevisionNumber, "anchorFrom": p.AnchorFrom, "anchorTo": p.AnchorTo, "body": p.Body, "status": "OPEN"})
	})

	mux.HandleFunc("GET /internal/scenes/{id}/comments", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var manuscriptID string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text FROM platform.manuscript_sections WHERE id=$1 AND workspace_id=$2 AND section_type='SCENE'", id, workspaceID).Scan(&manuscriptID) != nil {
			writeProblem(w, 404, problem{Title: "Scene not found", Status: 404, Code: "SCENE_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, false); !ok {
			writeProblem(w, 403, problem{Title: "Scene forbidden", Status: 403, Code: "SCENE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
		query := "SELECT id::text,revision_number,anchor_from,anchor_to,body,status,created_by,created_at FROM platform.manuscript_comments WHERE section_id=$1 AND workspace_id=$2"
		args := []any{id, workspaceID}
		if statusFilter == "OPEN" || statusFilter == "RESOLVED" {
			args = append(args, statusFilter)
			query += " AND status=$3"
		}
		query += " ORDER BY created_at ASC"
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "COMMENTS_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var cID, body, status, createdBy string
			var revNum, aFrom, aTo int
			var createdAt time.Time
			if rows.Scan(&cID, &revNum, &aFrom, &aTo, &body, &status, &createdBy, &createdAt) == nil {
				items = append(items, map[string]any{
					"id":             cID,
					"revisionNumber": revNum,
					"anchorFrom":     aFrom,
					"anchorTo":       aTo,
					"body":           body,
					"status":         status,
					"createdBy":      createdBy,
					"createdAt":      createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	mux.HandleFunc("POST /internal/comments/{id}/resolve", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var manuscriptID string
		if db.QueryRowContext(r.Context(), "SELECT manuscript_id::text FROM platform.manuscript_comments WHERE id=$1 AND workspace_id=$2", id, workspaceID).Scan(&manuscriptID) != nil {
			writeProblem(w, 404, problem{Title: "Comment not found", Status: 404, Code: "COMMENT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if _, ok := authorizeManuscriptAccess(r, db, manuscriptID, workspaceID, subject, true); !ok {
			writeProblem(w, 403, problem{Title: "Comment forbidden", Status: 403, Code: "COMMENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if _, err := db.ExecContext(r.Context(), "UPDATE platform.manuscript_comments SET status='RESOLVED',resolved_by=$1,resolved_at=now() WHERE id=$2 AND workspace_id=$3", subject, id, workspaceID); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "COMMENT_RESOLVE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": id, "status": "RESOLVED"})
	})
}

func tiptapToPlainText(node tiptapNode) string {
	if node.Type == "text" {
		return node.Text
	}
	var parts []string
	for _, child := range node.Content {
		if txt := tiptapToPlainText(child); txt != "" {
			parts = append(parts, txt)
		}
	}
	joiner := ""
	if node.Type == "doc" {
		joiner = "\n"
	}
	return strings.TrimSpace(strings.Join(parts, joiner))
}

func countWords(text string) int {
	return len(strings.Fields(text))
}

func computeLineDiff(fromText, toText string) []map[string]string {
	fromLines := strings.Split(fromText, "\n")
	toLines := strings.Split(toText, "\n")
	var changes []map[string]string
	maxLen := len(fromLines)
	if len(toLines) > maxLen {
		maxLen = len(toLines)
	}
	for i := 0; i < maxLen; i++ {
		var a, b string
		if i < len(fromLines) {
			a = fromLines[i]
		}
		if i < len(toLines) {
			b = toLines[i]
		}
		if a == b {
			if a != "" {
				changes = append(changes, map[string]string{"op": "equal", "text": a})
			}
			continue
		}
		if a != "" {
			changes = append(changes, map[string]string{"op": "remove", "text": a})
		}
		if b != "" {
			changes = append(changes, map[string]string{"op": "add", "text": b})
		}
	}
	return changes
}
