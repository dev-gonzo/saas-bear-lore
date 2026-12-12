package http

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

type contextualizeChunkPayload struct {
	ChunkType      string           `json:"chunkType"`
	ChunkIndex     int              `json:"chunkIndex"`
	Content        string           `json:"content"`
	TokenCount     int              `json:"tokenCount"`
	Summary        string           `json:"summary"`
	Entities       []map[string]any `json:"entities"`
	Events         []map[string]any `json:"events"`
	Relations      []map[string]any `json:"relations"`
	Embedding      []float64        `json:"embedding"`
	EmbeddingModel string           `json:"embeddingModel"`
}

type contextualizeAIResponse struct {
	Summary   string                      `json:"summary"`
	Structure []map[string]any            `json:"structure"`
	Chunks    []contextualizeChunkPayload `json:"chunks"`
	Entities  []map[string]any            `json:"entities"`
	Events    []map[string]any            `json:"events"`
	Relations []map[string]any            `json:"relations"`
}

func aiEngineBaseURL() string {
	if v := strings.TrimSpace(os.Getenv("AI_ENGINE_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "http://ai-engine:8000"
}

func extractChapterPlainText(plain string, rawContent []byte) string {
	if strings.TrimSpace(plain) != "" {
		return strings.TrimSpace(plain)
	}
	var doc tiptapNode
	if len(rawContent) > 0 && json.Unmarshal(rawContent, &doc) == nil {
		return strings.TrimSpace(tiptapToPlainText(doc))
	}
	return ""
}

func callAIEngineJSON(ctx context.Context, path string, payload any, target any) error {
	return callAIEngineJSONWithTimeout(ctx, path, payload, target, 90*time.Second)
}

type aiEngineResponseError struct {
	StatusCode int
	Body       []byte
}

func (e aiEngineResponseError) Error() string {
	return fmt.Sprintf("AI engine returned HTTP %d", e.StatusCode)
}

func callAIEngineJSONWithTimeout(ctx context.Context, path string, payload any, target any, timeout time.Duration) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, aiEngineBaseURL()+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return aiEngineResponseError{StatusCode: resp.StatusCode, Body: body}
	}
	return json.NewDecoder(resp.Body).Decode(target)
}

type contextualizeResult struct {
	Payload map[string]any
	AIRes   contextualizeAIResponse
	SHA     string
}

func extractAuthorNames(raw []byte) []string {
	var out []string
	var objs []struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &objs) == nil {
		for _, o := range objs {
			if n := strings.TrimSpace(o.Name); n != "" {
				out = append(out, n)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	var strs []string
	if json.Unmarshal(raw, &strs) == nil {
		for _, s := range strs {
			if n := strings.TrimSpace(s); n != "" {
				out = append(out, n)
			}
		}
	}
	return out
}

func chapterContentHash(text string) string {
	// Bump this version when contextualization semantics change so existing
	// derived data is marked stale and can be safely regenerated on demand.
	sum := sha256.Sum256([]byte("v6:" + text))
	return hex.EncodeToString(sum[:])
}

func logContextualizationDBFailure(operation string, err error) {
	var stateErr interface{ SQLState() string }
	if errors.As(err, &stateErr) {
		slog.Error("contextualization persistence failed", "operation", operation, "sqlstate", stateErr.SQLState())
		return
	}
	slog.Error("contextualization persistence failed", "operation", operation, "error_type", fmt.Sprintf("%T", err))
}

func contextualizeSection(ctx context.Context, db *sql.DB, workspaceID, workID, sectionID, title, text, subject string) (*contextualizeResult, int, string, string) {
	shaHex := chapterContentHash(text)

	var workTitle string
	var authorsRaw []byte
	_ = db.QueryRowContext(ctx, "SELECT coalesce(title, ''), coalesce(authors_json, '[]'::jsonb) FROM platform.works WHERE id = $1 AND workspace_id = $2", workID, workspaceID).Scan(&workTitle, &authorsRaw)
	workAuthors := extractAuthorNames(authorsRaw)

	var aiRes contextualizeAIResponse
	if err := callAIEngineJSON(ctx, "/internal/contextualize/chapter", map[string]any{
		"section_id":    sectionID,
		"chapter_title": title,
		"work_title":    workTitle,
		"work_authors":  workAuthors,
		"text":          text,
	}, &aiRes); err != nil {
		return nil, 503, "AI_ENGINE_UNAVAILABLE", "AI engine unavailable"
	}

	return saveChapterContextualization(ctx, db, workspaceID, workID, sectionID, title, shaHex, subject, aiRes)
}

func saveChapterContextualization(ctx context.Context, db *sql.DB, workspaceID, workID, sectionID, title, shaHex, createdBy string, aiRes contextualizeAIResponse) (*contextualizeResult, int, string, string) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 500, "INTERNAL_ERROR", "Transaction failed"
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "DELETE FROM platform.chapter_chunks WHERE workspace_id = $1 AND section_id = $2", workspaceID, sectionID); err != nil {
		return nil, 500, "INTERNAL_ERROR", "Chunk cleanup failed"
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM platform.entity_mentions WHERE workspace_id = $1 AND section_id = $2 AND origin = 'CONTEXTUALIZATION'", workspaceID, sectionID); err != nil {
		return nil, 500, "INTERNAL_ERROR", "Mention cleanup failed"
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM platform.narrative_events WHERE workspace_id = $1 AND section_id = $2 AND origin = 'CONTEXTUALIZATION'", workspaceID, sectionID); err != nil {
		return nil, 500, "INTERNAL_ERROR", "Event cleanup failed"
	}
	if err := resolveContextualizedEntities(ctx, tx, workspaceID, workID, createdBy, aiRes.Entities); err != nil {
		return nil, 500, "INTERNAL_ERROR", "Entity linking failed"
	}
	entityIDs := make(map[string]string)
	for _, entity := range aiRes.Entities {
		name := strings.ToLower(strings.TrimSpace(fmt.Sprint(entity["name"])))
		entityID := strings.TrimSpace(fmt.Sprint(entity["entityId"]))
		if name == "" || !uuidPattern.MatchString(entityID) {
			continue
		}
		entityIDs[name] = entityID
		for _, alias := range stringSlice(entity["aliases"]) {
			entityIDs[strings.ToLower(alias)] = entityID
		}
	}
	revisionNumber, manuscriptID, revisionText := latestContextualizationRevision(ctx, tx, workspaceID, sectionID)
	eventIDsBySummary := make(map[string][]string)
	for _, event := range aiRes.Events {
		summary := strings.TrimSpace(stringValue(event["summary"]))
		if summary == "" {
			continue
		}
		eventID := newUUID()
		certainty := strings.ToUpper(strings.TrimSpace(stringValue(event["certainty"])))
		switch certainty {
		case "CONFIRMED", "PROBABLE", "POSSIBLE", "ALLEGED", "SUSPECTED", "INDETERMINATE", "REFUTED":
		default:
			certainty = "INDETERMINATE"
		}
		var narrativePosition any
		if revisionNumber > 0 {
			if offset := strings.Index(revisionText, summary); offset >= 0 {
				narrativePosition = len([]rune(revisionText[:offset]))
			} else if evidenceIndexes := intSlice(event["evidenceParagraphIndexes"]); len(evidenceIndexes) > 0 {
				if offset := paragraphOffset(revisionText, evidenceIndexes[0]); offset >= 0 {
					narrativePosition = len([]rune(revisionText[:offset]))
				}
			}
		}
		title := strings.TrimSpace(stringValue(event["title"]))
		if title == "" {
			title = summary
		}
		if len([]rune(title)) > 200 {
			title = string([]rune(title)[:200])
		}
		description := strings.TrimSpace(stringValue(event["description"]))
		if description == "" {
			description = summary
		}
		category := strings.TrimSpace(stringValue(event["eventType"]))
		if category == "" {
			category = "CUSTOM"
		}
		nature := strings.ToLower(strings.TrimSpace(stringValue(event["nature"])))
		switch nature {
		case "fato", "sonho", "visao", "lembranca", "hipotese", "indefinido":
		default:
			nature = "indefinido"
		}
		inferred, _ := event["inferred"].(bool)
		var eventDate any
		if value, ok := event["date"].(string); ok && strings.TrimSpace(value) != "" {
			eventDate = strings.TrimSpace(value)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO platform.narrative_events
			(id,workspace_id,work_id,title,category,description,certainty,approval_status,is_inferred,section_id,narrative_position,chronological_date,chronology_unknown,created_by,origin,nature)
			VALUES ($1,$2,$3,$4,$5,$6,$7,'PENDING',$8,$9,$10,$11,$12,$13,'CONTEXTUALIZATION',$14)`,
			eventID, workspaceID, workID, title, category, description, certainty, inferred, sectionID, narrativePosition, eventDate, eventDate == nil, createdBy, nature); err != nil {
			return nil, 500, "INTERNAL_ERROR", "Narrative event save failed"
		}
		eventIDsBySummary[summary] = append(eventIDsBySummary[summary], eventID)
		for _, participant := range stringSlice(event["participants"]) {
			entityID := entityIDs[strings.ToLower(strings.TrimSpace(participant))]
			if !uuidPattern.MatchString(entityID) {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO platform.narrative_event_participants
				(id,workspace_id,event_id,entity_id,role,surface_text) VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`,
				newUUID(), workspaceID, eventID, entityID, eventParticipantRole(event, participant), participant); err != nil {
				return nil, 500, "INTERNAL_ERROR", "Narrative event participant save failed"
			}
		}
	}
	if revisionNumber > 0 {
		for _, entity := range aiRes.Entities {
			entityID := strings.TrimSpace(fmt.Sprint(entity["entityId"]))
			if !uuidPattern.MatchString(entityID) {
				continue
			}
			for _, occurrence := range mapList(entity["occurrences"]) {
				from, fromOK := occurrence["anchorFrom"].(float64)
				to, toOK := occurrence["anchorTo"].(float64)
				surface := strings.TrimSpace(fmt.Sprint(occurrence["surfaceText"]))
				if !fromOK || !toOK || surface == "" || int(from) < 0 || int(to) <= int(from) || int(to) > len([]rune(revisionText)) || string([]rune(revisionText)[int(from):int(to)]) != surface {
					continue
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO platform.entity_mentions
					(id,workspace_id,manuscript_id,section_id,revision_number,anchor_from,anchor_to,surface_text,entity_id,created_by,origin)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'CONTEXTUALIZATION') ON CONFLICT DO NOTHING`,
					newUUID(), workspaceID, manuscriptID, sectionID, revisionNumber, int(from), int(to), surface, entityID, createdBy); err != nil {
					logContextualizationDBFailure("entity_mention", err)
					return nil, 500, "INTERNAL_ERROR", "Entity mention save failed"
				}
			}
		}
	}

	for _, ch := range aiRes.Chunks {
		if !validContextChunkType(ch.ChunkType) || len(ch.Embedding) == 0 || strings.TrimSpace(ch.EmbeddingModel) == "" {
			return nil, 502, "INVALID_EMBEDDING", "Embedding model returned an incompatible vector"
		}
		for _, entity := range ch.Entities {
			entity["entityId"] = entityIDs[strings.ToLower(strings.TrimSpace(stringValue(entity["name"])))]
		}
		for _, event := range ch.Events {
			summary := strings.TrimSpace(stringValue(event["summary"]))
			if ids := eventIDsBySummary[summary]; len(ids) > 0 {
				event["eventId"] = ids[0]
			}
			participantIDs := make([]string, 0)
			for _, participant := range stringSlice(event["participants"]) {
				if id := entityIDs[strings.ToLower(participant)]; uuidPattern.MatchString(id) {
					participantIDs = append(participantIDs, id)
				}
			}
			event["participantEntityIds"] = participantIDs
		}
		entB, _ := json.Marshal(ch.Entities)
		evB, _ := json.Marshal(ch.Events)
		relB, _ := json.Marshal(ch.Relations)
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO platform.chapter_chunks (id, workspace_id, work_id, section_id, chunk_type, chunk_index, chapter_title, content, token_count, content_sha256, summary, entities_json, events_json, relations_json)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13::jsonb,$14::jsonb)`,
			newUUID(), workspaceID, workID, sectionID, ch.ChunkType, ch.ChunkIndex, title, ch.Content, ch.TokenCount, shaHex, ch.Summary, string(entB), string(evB), string(relB),
		); err != nil {
			return nil, 500, "INTERNAL_ERROR", "Chunk save failed"
		}
		seenEntityRefs := make(map[string]struct{})
		for _, entity := range ch.Entities {
			entityName := strings.ToLower(strings.TrimSpace(stringValue(entity["name"])))
			entityID := entityIDs[entityName]
			if !uuidPattern.MatchString(entityID) {
				continue
			}
			occurrences := mapList(entity["occurrences"])
			if len(occurrences) == 0 {
				refKey := entityID + "\x00MENTION\x00" + stringValue(entity["name"])
				if _, exists := seenEntityRefs[refKey]; exists {
					continue
				}
				seenEntityRefs[refKey] = struct{}{}
				if _, err := tx.ExecContext(ctx, `INSERT INTO platform.chapter_chunk_entity_refs (id,workspace_id,work_id,section_id,chunk_type,chunk_index,entity_id,link_role,surface_text)
					VALUES ($1,$2,$3,$4,$5,$6,$7,'MENTION',$8) ON CONFLICT DO NOTHING`, newUUID(), workspaceID, workID, sectionID, ch.ChunkType, ch.ChunkIndex, entityID, stringValue(entity["name"])); err != nil {
					logContextualizationDBFailure("chunk_entity_ref", err)
					return nil, 500, "INTERNAL_ERROR", "Chunk entity reference save failed"
				}
			}
			for _, occurrence := range occurrences {
				surface := strings.TrimSpace(stringValue(occurrence["surfaceText"]))
				from, fromOK := occurrence["anchorFrom"].(float64)
				to, toOK := occurrence["anchorTo"].(float64)
				if surface == "" || !fromOK || !toOK || int(to) <= int(from) {
					continue
				}
				refKey := entityID + "\x00MENTION\x00" + surface
				if _, exists := seenEntityRefs[refKey]; exists {
					continue
				}
				seenEntityRefs[refKey] = struct{}{}
				if _, err := tx.ExecContext(ctx, `INSERT INTO platform.chapter_chunk_entity_refs (id,workspace_id,work_id,section_id,chunk_type,chunk_index,entity_id,link_role,surface_text,anchor_from,anchor_to)
					VALUES ($1,$2,$3,$4,$5,$6,$7,'MENTION',$8,$9,$10) ON CONFLICT DO NOTHING`, newUUID(), workspaceID, workID, sectionID, ch.ChunkType, ch.ChunkIndex, entityID, surface, int(from), int(to)); err != nil {
					logContextualizationDBFailure("chunk_entity_ref", err)
					return nil, 500, "INTERNAL_ERROR", "Chunk entity reference save failed"
				}
			}
		}
		for _, event := range ch.Events {
			for _, participant := range stringSlice(event["participants"]) {
				entityID := entityIDs[strings.ToLower(strings.TrimSpace(participant))]
				if !uuidPattern.MatchString(entityID) {
					continue
				}
				role := eventParticipantRole(event, participant)
				refKey := entityID + "\x00" + role + "\x00" + participant
				if _, exists := seenEntityRefs[refKey]; exists {
					continue
				}
				seenEntityRefs[refKey] = struct{}{}
				if _, err := tx.ExecContext(ctx, `INSERT INTO platform.chapter_chunk_entity_refs (id,workspace_id,work_id,section_id,chunk_type,chunk_index,entity_id,link_role,surface_text)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`, newUUID(), workspaceID, workID, sectionID, ch.ChunkType, ch.ChunkIndex, entityID, role, participant); err != nil {
					logContextualizationDBFailure("chunk_event_participant_ref", err)
					return nil, 500, "INTERNAL_ERROR", "Chunk event participant save failed"
				}
			}
		}
		vectorBytes, _ := json.Marshal(ch.Embedding)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO platform.chapter_chunk_embeddings (id, workspace_id, work_id, section_id, chunk_type, chunk_index, model_name, dimensions, content_sha256, embedding)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::vector)`,
			newUUID(), workspaceID, workID, sectionID, ch.ChunkType, ch.ChunkIndex, ch.EmbeddingModel, len(ch.Embedding), shaHex, string(vectorBytes),
		); err != nil {
			logContextualizationDBFailure("chunk_embedding", err)
			return nil, 500, "INTERNAL_ERROR", "Chunk embedding save failed"
		}
	}

	entAllB, _ := json.Marshal(aiRes.Entities)
	evAllB, _ := json.Marshal(aiRes.Events)
	relAllB, _ := json.Marshal(aiRes.Relations)
	structureB, _ := json.Marshal(aiRes.Structure)
	var updatedAt time.Time
	if err := tx.QueryRowContext(
		ctx,
		`INSERT INTO platform.chapter_contextualizations (id, workspace_id, work_id, section_id, content_sha256, status, summary, chunk_count, entity_count, event_count, relation_count, structure_json, entities_json, events_json, relations_json, updated_at)
		 VALUES ($1,$2,$3,$4,$5,'READY',$6,$7,$8,$9,$10,$11::jsonb,$12::jsonb,$13::jsonb,$14::jsonb,now())
		 ON CONFLICT (workspace_id, section_id) DO UPDATE SET
		   content_sha256 = EXCLUDED.content_sha256,
		   status = 'READY',
		   summary = EXCLUDED.summary,
		   chunk_count = EXCLUDED.chunk_count,
		   entity_count = EXCLUDED.entity_count,
		   event_count = EXCLUDED.event_count,
		   relation_count = EXCLUDED.relation_count,
		   structure_json = EXCLUDED.structure_json,
		   entities_json = EXCLUDED.entities_json,
		   events_json = EXCLUDED.events_json,
		   relations_json = EXCLUDED.relations_json,
		   updated_at = now()
		 RETURNING updated_at`,
		newUUID(), workspaceID, workID, sectionID, shaHex, aiRes.Summary, len(aiRes.Chunks), len(aiRes.Entities), len(aiRes.Events), len(aiRes.Relations), string(structureB), string(entAllB), string(evAllB), string(relAllB),
	).Scan(&updatedAt); err != nil {
		return nil, 500, "INTERNAL_ERROR", "Contextualization save failed"
	}
	if err := tx.Commit(); err != nil {
		return nil, 500, "INTERNAL_ERROR", "Commit failed"
	}

	return &contextualizeResult{
		AIRes: aiRes,
		SHA:   shaHex,
		Payload: map[string]any{
			"sectionId":     sectionID,
			"workId":        workID,
			"status":        "READY",
			"summary":       aiRes.Summary,
			"chunkCount":    len(aiRes.Chunks),
			"entityCount":   len(aiRes.Entities),
			"eventCount":    len(aiRes.Events),
			"relationCount": len(aiRes.Relations),
			"entities":      aiRes.Entities,
			"events":        aiRes.Events,
			"relations":     aiRes.Relations,
			"structure":     aiRes.Structure,
			"chunks":        aiRes.Chunks,
			"updatedAt":     updatedAt.UTC().Format(time.RFC3339),
		},
	}, 200, "", ""
}

func registerContextualizationRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier, systemKey *auth.SystemKeyVerifier) {
	// Contextualização sob demanda de um capítulo (chunks + entidades + eventos + relações)
	mux.HandleFunc("POST /internal/works/{workId}/sections/{sectionId}/contextualize", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("workId"))
		sectionID := strings.TrimSpace(r.PathValue("sectionId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || !uuidPattern.MatchString(sectionID) {
			writeProblem(w, 400, problem{Title: "Invalid contextualization request", Status: 400, Code: "CONTEXTUALIZE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTEXTUALIZE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}

		var title, plainText string
		var rawContent []byte
		err := db.QueryRowContext(
			r.Context(),
			`SELECT title, coalesce(plain_text, ''), coalesce(content_json, '{}'::jsonb)
			 FROM platform.manuscript_sections
			 WHERE id = $1 AND work_id = $2 AND workspace_id = $3 AND section_type = 'CHAPTER' AND archived_at IS NULL`,
			sectionID, workID, workspaceID,
		).Scan(&title, &plainText, &rawContent)
		if err != nil {
			writeProblem(w, 404, problem{Title: "Chapter not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		text := extractChapterPlainText(plainText, rawContent)
		if text == "" {
			writeProblem(w, 400, problem{Title: "Chapter has no text to contextualize", Status: 400, Code: "EMPTY_CHAPTER_TEXT", CorrelationID: correlationID(r)})
			return
		}

		res, status, code, msg := contextualizeSection(r.Context(), db, workspaceID, workID, sectionID, title, text, subject)
		if res == nil {
			writeProblem(w, status, problem{Title: msg, Status: status, Code: code, CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, res.Payload)
	})

	// Contextualização sob demanda de todos os capítulos da obra
	mux.HandleFunc("POST /internal/works/{workId}/contextualize-all", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("workId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid contextualization request", Status: 400, Code: "CONTEXTUALIZE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTEXTUALIZE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}

		var body struct {
			Force bool `json:"force"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)

		type chapRow struct {
			ID        string
			Title     string
			PlainText string
			Raw       []byte
		}
		rows, err := db.QueryContext(
			r.Context(),
			`SELECT id::text, title, coalesce(plain_text, ''), coalesce(content_json, '{}'::jsonb)
			 FROM platform.manuscript_sections
			 WHERE work_id = $1 AND workspace_id = $2 AND section_type = 'CHAPTER' AND archived_at IS NULL
			 ORDER BY position ASC, created_at ASC`,
			workID, workspaceID,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		var chapters []chapRow
		for rows.Next() {
			var c chapRow
			if rows.Scan(&c.ID, &c.Title, &c.PlainText, &c.Raw) == nil {
				chapters = append(chapters, c)
			}
		}
		rows.Close()

		existingSHA := map[string]string{}
		sRows, sErr := db.QueryContext(
			r.Context(),
			`SELECT section_id::text, content_sha256 FROM platform.chapter_contextualizations WHERE workspace_id = $1 AND work_id = $2 AND status = 'READY'`,
			workspaceID, workID,
		)
		if sErr == nil {
			for sRows.Next() {
				var sid, sha string
				if sRows.Scan(&sid, &sha) == nil {
					existingSHA[sid] = sha
				}
			}
			sRows.Close()
		}

		contextualized := 0
		skippedUpToDate := 0
		emptyChapters := 0
		totalChunks := 0
		totalEntities := 0
		totalEvents := 0
		totalRelations := 0

		for _, ch := range chapters {
			text := extractChapterPlainText(ch.PlainText, ch.Raw)
			if text == "" {
				emptyChapters++
				continue
			}
			shaHex := chapterContentHash(text)
			if !body.Force && existingSHA[ch.ID] == shaHex {
				skippedUpToDate++
				continue
			}
			res, status, code, msg := contextualizeSection(r.Context(), db, workspaceID, workID, ch.ID, ch.Title, text, subject)
			if res == nil {
				writeProblem(w, status, problem{Title: msg, Status: status, Code: code, CorrelationID: correlationID(r)})
				return
			}
			contextualized++
			totalChunks += len(res.AIRes.Chunks)
			totalEntities += len(res.AIRes.Entities)
			totalEvents += len(res.AIRes.Events)
			totalRelations += len(res.AIRes.Relations)
		}

		writeJSON(w, 200, map[string]any{
			"workId":                 workID,
			"totalChapters":          len(chapters),
			"contextualizedChapters": contextualized,
			"skippedUpToDate":        skippedUpToDate,
			"emptyChapters":          emptyChapters,
			"totalChunks":            totalChunks,
			"totalEntities":          totalEntities,
			"totalEvents":            totalEvents,
			"totalRelations":         totalRelations,
		})
	})

	// Consultar estado da contextualização de um capítulo
	mux.HandleFunc("GET /internal/works/{workId}/sections/{sectionId}/contextualization", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("workId"))
		sectionID := strings.TrimSpace(r.PathValue("sectionId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || !uuidPattern.MatchString(sectionID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CONTEXTUALIZE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTEXTUALIZE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}

		var plainText string
		var rawContent []byte
		if err := db.QueryRowContext(
			r.Context(),
			"SELECT coalesce(plain_text, ''), coalesce(content_json, '{}'::jsonb) FROM platform.manuscript_sections WHERE id = $1 AND work_id = $2 AND workspace_id = $3 AND archived_at IS NULL",
			sectionID, workID, workspaceID,
		).Scan(&plainText, &rawContent); err != nil {
			writeProblem(w, 404, problem{Title: "Chapter not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		curText := extractChapterPlainText(plainText, rawContent)
		curHex := chapterContentHash(curText)

		var savedSHA, status, summary string
		var chunkCount, entityCount, eventCount, relationCount int
		var entRaw, evRaw, relRaw []byte
		var updatedAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			`SELECT content_sha256, status, summary, chunk_count, entity_count, event_count, relation_count, entities_json, events_json, relations_json, updated_at
			 FROM platform.chapter_contextualizations
			 WHERE workspace_id = $1 AND work_id = $2 AND section_id = $3`,
			workspaceID, workID, sectionID,
		).Scan(&savedSHA, &status, &summary, &chunkCount, &entityCount, &eventCount, &relationCount, &entRaw, &evRaw, &relRaw, &updatedAt)
		if err == sql.ErrNoRows {
			writeJSON(w, 200, map[string]any{
				"sectionId": sectionID, "workId": workID, "status": "NOT_CONTEXTUALIZED",
				"chunkCount": 0, "entityCount": 0, "eventCount": 0, "relationCount": 0,
				"entities": []any{}, "events": []any{}, "relations": []any{},
			})
			return
		}
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		if curText != "" && savedSHA != curHex {
			status = "STALE"
		}
		refreshedEntities, currentEntityCount := refreshContextualizedEntities(r.Context(), db, workspaceID, workID, entRaw)
		chunkTypes := map[string]int{}
		chunkRows, chunkErr := db.QueryContext(r.Context(), `SELECT chunk_type,count(*) FROM platform.chapter_chunks
			WHERE workspace_id=$1 AND work_id=$2 AND section_id=$3 GROUP BY chunk_type`, workspaceID, workID, sectionID)
		if chunkErr == nil {
			for chunkRows.Next() {
				var kind string
				var count int
				if chunkRows.Scan(&kind, &count) == nil {
					chunkTypes[kind] = count
				}
			}
			chunkRows.Close()
		}
		writeJSON(w, 200, map[string]any{
			"sectionId":     sectionID,
			"workId":        workID,
			"status":        status,
			"summary":       summary,
			"chunkCount":    chunkCount,
			"chunkTypes":    chunkTypes,
			"entityCount":   currentEntityCount,
			"eventCount":    eventCount,
			"relationCount": relationCount,
			"entities":      refreshedEntities,
			"events":        json.RawMessage(evRaw),
			"relations":     json.RawMessage(relRaw),
			"updatedAt":     updatedAt.UTC().Format(time.RFC3339),
		})
	})

	// Conteúdo curado e aparições por capítulo para a aba Conteúdo do manuscrito.
	mux.HandleFunc("GET /internal/works/{workId}/contextualization/content", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("workId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CONTENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		freshSections := make(map[string]bool)
		staleChapterCount := 0
		loadedChapterCount := 0
		contextRows, err := db.QueryContext(r.Context(), `
			SELECT s.id::text,coalesce(s.plain_text,''),coalesce(s.content_json,'{}'::jsonb),c.content_sha256
			FROM platform.manuscript_sections s
			JOIN platform.chapter_contextualizations c ON c.workspace_id=s.workspace_id AND c.work_id=s.work_id AND c.section_id=s.id
			WHERE s.workspace_id=$1 AND s.work_id=$2 AND s.section_type='CHAPTER' AND s.archived_at IS NULL`, workspaceID, workID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		for contextRows.Next() {
			var sectionID, savedHash string
			var plainText string
			var rawContent []byte
			if contextRows.Scan(&sectionID, &plainText, &rawContent, &savedHash) != nil {
				continue
			}
			fresh := savedHash == chapterContentHash(extractChapterPlainText(plainText, rawContent))
			freshSections[sectionID] = fresh
			if fresh {
				loadedChapterCount++
			} else {
				staleChapterCount++
			}
		}
		contextRows.Close()

		type appearance struct {
			SectionID  string           `json:"sectionId"`
			Title      string           `json:"title"`
			ChunkCount int              `json:"chunkCount"`
			Chunks     []map[string]any `json:"chunks"`
		}
		type contentEntity struct {
			ID          string       `json:"id"`
			Name        string       `json:"name"`
			Kind        string       `json:"kind"`
			Aliases     []string     `json:"aliases"`
			Appearances []appearance `json:"appearances"`
		}
		entities := make([]contentEntity, 0)
		rows, err := db.QueryContext(r.Context(), `
			SELECT e.id::text,e.name,c.slug,COALESCE(string_agg(DISTINCT a.alias_text,E'\n'),''),
			       s.id::text,s.title,count(DISTINCT (r.chunk_type,r.chunk_index)),
			       COALESCE(jsonb_agg(DISTINCT jsonb_build_object('id',r.id::text,'chunkIndex',cc.chunk_index,'chunkType',cc.chunk_type,'content',cc.content,'surfaceText',r.surface_text,'sourceOffset',r.anchor_from)) FILTER (WHERE cc.id IS NOT NULL),'[]'::jsonb)
			FROM platform.chapter_chunk_entity_refs r
			JOIN platform.entities e ON e.workspace_id=r.workspace_id AND e.id=r.entity_id AND e.archived_at IS NULL
			JOIN platform.catalogs c ON c.workspace_id=e.workspace_id AND c.id=e.catalog_id
			JOIN platform.manuscript_sections s ON s.workspace_id=r.workspace_id AND s.work_id=r.work_id AND s.id=r.section_id AND s.archived_at IS NULL
			JOIN platform.chapter_chunks cc ON cc.workspace_id=r.workspace_id AND cc.work_id=r.work_id AND cc.section_id=r.section_id AND cc.chunk_type=r.chunk_type AND cc.chunk_index=r.chunk_index
			LEFT JOIN platform.entity_aliases a ON a.workspace_id=e.workspace_id AND a.entity_id=e.id
			WHERE r.workspace_id=$1 AND r.work_id=$2
			GROUP BY e.id,e.name,c.slug,s.id,s.title,s.position
			ORDER BY c.slug,e.name,s.position`, workspaceID, workID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		byEntity := map[string]int{}
		for rows.Next() {
			var id, name, slug, aliasesRaw, sectionID, sectionTitle string
			var chunkCount int
			var chunksRaw []byte
			if rows.Scan(&id, &name, &slug, &aliasesRaw, &sectionID, &sectionTitle, &chunkCount, &chunksRaw) != nil {
				continue
			}
			if !freshSections[sectionID] {
				continue
			}
			kind := strings.ToUpper(strings.TrimSuffix(strings.TrimSuffix(slug, "es"), "s"))
			if slug == "personagens" {
				kind = "PERSONAGEM"
			} else if slug == "pessoas_reais" {
				kind = "PESSOA_REAL"
			} else if slug == "lugares" {
				kind = "LUGAR"
			} else if slug == "criaturas" {
				kind = "CRIATURA"
			} else if slug == "objetos" {
				kind = "OBJETO"
			} else if slug == "organizacoes" {
				kind = "ORGANIZACAO"
			} else if slug == "eventos" {
				kind = "EVENTO"
			} else if slug == "conceitos" {
				kind = "CONCEITO"
			} else if slug == "outros" {
				kind = "OUTRO"
			}
			idx, exists := byEntity[id]
			if !exists {
				aliases := make([]string, 0)
				for _, alias := range strings.Split(aliasesRaw, "\n") {
					if strings.TrimSpace(alias) != "" {
						aliases = append(aliases, alias)
					}
				}
				entities = append(entities, contentEntity{ID: id, Name: name, Kind: kind, Aliases: aliases, Appearances: make([]appearance, 0)})
				idx = len(entities) - 1
				byEntity[id] = idx
			}
			chunks := make([]map[string]any, 0)
			_ = json.Unmarshal(chunksRaw, &chunks)
			entities[idx].Appearances = append(entities[idx].Appearances, appearance{SectionID: sectionID, Title: sectionTitle, ChunkCount: chunkCount, Chunks: chunks})
		}
		rows.Close()

		type contentEvent struct {
			ID             string `json:"id"`
			Title          string `json:"title"`
			Category       string `json:"category"`
			Description    string `json:"description"`
			Certainty      string `json:"certainty"`
			ApprovalStatus string `json:"approvalStatus"`
			SectionID      string `json:"sectionId"`
			SectionTitle   string `json:"sectionTitle"`
			Nature         string `json:"nature,omitempty"`
			Confidence     any    `json:"confidence,omitempty"`
			Evidence       any    `json:"evidence,omitempty"`
		}
		events := make([]contentEvent, 0)
		eventRows, err := db.QueryContext(r.Context(), `SELECT e.id::text,e.title,e.category,e.description,e.certainty,e.approval_status,e.section_id::text,s.title FROM platform.narrative_events e JOIN platform.manuscript_sections s ON s.id=e.section_id AND s.workspace_id=e.workspace_id AND s.work_id=e.work_id WHERE e.workspace_id=$1 AND e.work_id=$2 AND e.origin='CONTEXTUALIZATION' AND s.archived_at IS NULL ORDER BY s.position,e.narrative_position NULLS LAST,e.created_at`, workspaceID, workID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		for eventRows.Next() {
			var event contentEvent
			if eventRows.Scan(&event.ID, &event.Title, &event.Category, &event.Description, &event.Certainty, &event.ApprovalStatus, &event.SectionID, &event.SectionTitle) == nil {
				if freshSections[event.SectionID] {
					events = append(events, event)
				}
			}
		}
		eventRows.Close()
		var consolidatedEntities, consolidatedEvents []byte
		if db.QueryRowContext(r.Context(), `SELECT entities_json,events_json FROM platform.work_contextualization_consolidations WHERE workspace_id=$1 AND work_id=$2`, workspaceID, workID).Scan(&consolidatedEntities, &consolidatedEvents) == nil {
			var entityItems, eventItems []map[string]any
			_ = json.Unmarshal(consolidatedEntities, &entityItems)
			_ = json.Unmarshal(consolidatedEvents, &eventItems)
			chapterTitles := make(map[string]string)
			chapterRows, chapterErr := db.QueryContext(r.Context(), `SELECT id::text,title FROM platform.manuscript_sections WHERE workspace_id=$1 AND work_id=$2 AND archived_at IS NULL`, workspaceID, workID)
			if chapterErr == nil {
				for chapterRows.Next() {
					var id, chapterTitle string
					if chapterRows.Scan(&id, &chapterTitle) == nil {
						chapterTitles[id] = chapterTitle
					}
				}
				chapterRows.Close()
			}
			entities = make([]contentEntity, 0, len(entityItems))
			for _, item := range entityItems {
				name := strings.TrimSpace(stringValue(item["name"]))
				if name == "" {
					continue
				}
				appearances := make([]appearance, 0)
				for _, chapterID := range stringSlice(item["chapterIds"]) {
					chunkMap := make(map[string]map[string]any)
					var chapterPlainText string
					var chapterContent []byte
					_ = db.QueryRowContext(r.Context(), `SELECT coalesce(plain_text,''),coalesce(content_json,'{}'::jsonb) FROM platform.manuscript_sections WHERE workspace_id=$1 AND work_id=$2 AND id=$3`, workspaceID, workID, chapterID).Scan(&chapterPlainText, &chapterContent)
					chapterRunes := []rune(extractChapterPlainText(chapterPlainText, chapterContent))
					for _, searchName := range append([]string{name}, stringSlice(item["aliases"])...) {
						chunkRows, chunkErr := db.QueryContext(r.Context(), `
							SELECT DISTINCT r.id::text,cc.chunk_index,cc.chunk_type,r.surface_text,r.anchor_from,r.anchor_to
							FROM platform.chapter_chunk_entity_refs r
							JOIN platform.chapter_chunks cc ON cc.workspace_id=r.workspace_id AND cc.work_id=r.work_id AND cc.section_id=r.section_id AND cc.chunk_type=r.chunk_type AND cc.chunk_index=r.chunk_index
							JOIN platform.entities e ON e.workspace_id=r.workspace_id AND e.id=r.entity_id
							WHERE r.workspace_id=$1 AND r.work_id=$2 AND r.section_id=$3 AND r.link_role='MENTION' AND r.anchor_from IS NOT NULL AND r.anchor_to IS NOT NULL AND (lower(e.name)=lower($4) OR EXISTS (SELECT 1 FROM platform.entity_aliases ea WHERE ea.workspace_id=e.workspace_id AND ea.entity_id=e.id AND lower(ea.alias_text)=lower($4)))`, workspaceID, workID, chapterID, searchName)
						if chunkErr != nil {
							continue
						}
						for chunkRows.Next() {
							var refID, chunkType, surfaceText string
							var chunkIndex, anchorFrom, anchorTo int
							if chunkRows.Scan(&refID, &chunkIndex, &chunkType, &surfaceText, &anchorFrom, &anchorTo) == nil {
								start := min(max(0, anchorFrom), len(chapterRunes))
								end := min(max(start, anchorTo), len(chapterRunes))
								for start > 0 && chapterRunes[start-1] != '\n' && chapterRunes[start-1] != '\r' {
									start--
								}
								for end < len(chapterRunes) && chapterRunes[end] != '\n' && chapterRunes[end] != '\r' {
									end++
								}
								excerpt := surfaceText
								if end > start {
									excerpt = strings.Join(strings.Fields(string(chapterRunes[start:end])), " ")
								}
								if len([]rune(excerpt)) > 500 {
									localStart := max(start, anchorFrom-220)
									localEnd := min(end, anchorTo+220)
									excerpt = "…" + strings.Join(strings.Fields(string(chapterRunes[localStart:localEnd])), " ") + "…"
								}
								paragraphKey := fmt.Sprintf("%d:%d", start, end)
								if _, exists := chunkMap[paragraphKey]; !exists {
									chunkMap[paragraphKey] = map[string]any{"id": refID, "chunkIndex": chunkIndex, "chunkType": chunkType, "content": excerpt, "surfaceText": surfaceText, "sourceOffset": start}
								}
							}
						}
						chunkRows.Close()
					}
					chunks := make([]map[string]any, 0, len(chunkMap))
					for _, chunk := range chunkMap {
						chunks = append(chunks, chunk)
					}
					sort.Slice(chunks, func(i, j int) bool { return chunks[i]["sourceOffset"].(int) < chunks[j]["sourceOffset"].(int) })
					appearances = append(appearances, appearance{SectionID: chapterID, Title: chapterTitles[chapterID], ChunkCount: len(chunks), Chunks: chunks})
				}
				entities = append(entities, contentEntity{ID: stringValue(item["id"]), Name: name, Kind: strings.ToUpper(stringValue(item["type"])), Aliases: stringSlice(item["aliases"]), Appearances: appearances})
			}
			events = make([]contentEvent, 0, len(eventItems))
			for _, item := range eventItems {
				sectionIDs := stringSlice(item["chapterIds"])
				sectionID := ""
				if len(sectionIDs) > 0 {
					sectionID = sectionIDs[0]
				}
				events = append(events, contentEvent{ID: stringValue(item["id"]), Title: stringValue(item["title"]), Category: "CUSTOM", Description: stringValue(item["description"]), Certainty: "INDETERMINATE", ApprovalStatus: "PENDING", SectionID: sectionID, SectionTitle: chapterTitles[sectionID], Nature: stringValue(item["nature"]), Confidence: item["confidence"], Evidence: item["evidence"]})
			}
		}
		structure := make([]map[string]any, 0)
		structureRows, structureErr := db.QueryContext(r.Context(), `SELECT c.section_id::text,c.structure_json FROM platform.chapter_contextualizations c JOIN platform.manuscript_sections s ON s.workspace_id=c.workspace_id AND s.work_id=c.work_id AND s.id=c.section_id WHERE c.workspace_id=$1 AND c.work_id=$2 AND c.status='READY' AND s.archived_at IS NULL ORDER BY s.position,s.created_at`, workspaceID, workID)
		if structureErr == nil {
			for structureRows.Next() {
				var sectionID string
				var raw []byte
				if structureRows.Scan(&sectionID, &raw) == nil {
					var items []map[string]any
					if json.Unmarshal(raw, &items) == nil {
						for _, item := range items {
							item["capitulo_id"] = sectionID
							structure = append(structure, item)
						}
					}
				}
			}
			structureRows.Close()
		}
		writeJSON(w, 200, map[string]any{"structure": structure, "entities": entities, "events": events, "loadedChapterCount": loadedChapterCount, "staleChapterCount": staleChapterCount})
	})

	// Grafo de conexões consolidado a partir dos capítulos contextualizados da obra
	mux.HandleFunc("GET /internal/works/{workId}/contextualization/graph", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("workId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "GRAPH_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "GRAPH_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var consolidatedEntities, consolidatedEvents, consolidatedRelations []byte
		if err := db.QueryRowContext(r.Context(), `SELECT entities_json,events_json,relations_json FROM platform.work_contextualization_consolidations WHERE workspace_id=$1 AND work_id=$2`, workspaceID, workID).Scan(&consolidatedEntities, &consolidatedEvents, &consolidatedRelations); err == nil {
			var entities, events, relationships []map[string]any
			_ = json.Unmarshal(consolidatedEntities, &entities)
			_ = json.Unmarshal(consolidatedEvents, &events)
			_ = json.Unmarshal(consolidatedRelations, &relationships)
			nodes := make([]map[string]any, 0, len(entities))
			nodeIDs := make(map[string]string, len(entities))
			for _, entity := range entities {
				name := strings.TrimSpace(stringValue(entity["name"]))
				if name == "" {
					continue
				}
				id := stringValue(entity["id"])
				nodeIDs[strings.ToLower(name)] = id
				for _, alias := range stringSlice(entity["aliases"]) {
					nodeIDs[strings.ToLower(alias)] = id
				}
				nodes = append(nodes, map[string]any{"id": id, "label": name, "kind": stringValue(entity["type"]), "aliases": entity["aliases"], "chapterIds": entity["chapterIds"], "evidence": entity["evidence"], "confidence": entity["confidence"]})
			}
			edges := make([]map[string]any, 0, len(relationships))
			for _, relation := range relationships {
				if strings.TrimSpace(stringValue(relation["source"])) == "" || strings.TrimSpace(stringValue(relation["target"])) == "" {
					continue
				}
				sourceID, targetID := nodeIDs[strings.ToLower(stringValue(relation["source"]))], nodeIDs[strings.ToLower(stringValue(relation["target"]))]
				if sourceID == "" || targetID == "" {
					continue
				}
				edges = append(edges, map[string]any{"source": sourceID, "target": targetID, "kind": relation["type"], "description": relation["description"], "chapterIds": relation["chapterIds"], "evidence": relation["evidence"], "confidence": relation["confidence"]})
			}
			writeJSON(w, 200, map[string]any{"nodes": nodes, "edges": edges, "events": events, "consolidated": true})
			return
		}

		rows, err := db.QueryContext(
			r.Context(),
			`SELECT section_id::text, entities_json, relations_json
			 FROM platform.chapter_contextualizations
			 WHERE workspace_id = $1 AND work_id = $2`,
			workspaceID, workID,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()

		nodesMap := map[string]map[string]any{}
		edges := make([]map[string]any, 0)
		seenEdge := map[string]bool{}
		for rows.Next() {
			var secID string
			var entRaw, relRaw []byte
			if rows.Scan(&secID, &entRaw, &relRaw) != nil {
				continue
			}
			var ents []struct {
				Name     string `json:"name"`
				Kind     string `json:"kind"`
				Mentions int    `json:"mentions"`
			}
			_ = json.Unmarshal(entRaw, &ents)
			for _, e := range ents {
				if existing, ok := nodesMap[e.Name]; ok {
					existing["mentions"] = existing["mentions"].(int) + e.Mentions
				} else {
					nodesMap[e.Name] = map[string]any{"id": e.Name, "label": e.Name, "kind": e.Kind, "mentions": e.Mentions}
				}
			}
			var rels []struct {
				Source   string `json:"source"`
				Target   string `json:"target"`
				Kind     string `json:"kind"`
				Evidence string `json:"evidence"`
			}
			_ = json.Unmarshal(relRaw, &rels)
			for _, rl := range rels {
				k := rl.Source + "|" + rl.Target + "|" + rl.Kind
				if seenEdge[k] {
					continue
				}
				seenEdge[k] = true
				edges = append(edges, map[string]any{
					"source": rl.Source, "target": rl.Target, "kind": rl.Kind, "evidence": rl.Evidence, "sectionId": secID,
				})
			}
		}
		nodes := make([]map[string]any, 0, len(nodesMap))
		for _, n := range nodesMap {
			nodes = append(nodes, n)
		}
		writeJSON(w, 200, map[string]any{"nodes": nodes, "edges": edges})
	})

	// Chat sobre o manuscrito com Context Builder 4-eixos (primary -> neighbor -> entity -> relation)
	mux.HandleFunc("POST /internal/works/{workId}/chat", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("workId"))
		var p struct {
			Question string              `json:"question"`
			History  []map[string]string `json:"history"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid chat request", Status: 400, Code: "CHAT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Question = strings.TrimSpace(p.Question)
		if p.Question == "" {
			writeProblem(w, 400, problem{Title: "Question is required", Status: 400, Code: "CHAT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CHAT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}

		type chunkCandidate struct {
			ID           string
			SectionID    string
			ChapterTitle string
			ChunkType    string
			ChunkIndex   int
			Content      string
			TokenCount   int
			EntitiesJSON []byte
			RelJSON      []byte
			Score        float64
			Source       string
		}

		priority := map[string]int{"primary": 0, "semantic": 1, "neighbor": 2, "entity": 3, "relation": 4}
		candidates := map[string]*chunkCandidate{}
		addCand := func(c *chunkCandidate) {
			if existing, ok := candidates[c.ID]; ok {
				if c.Score > existing.Score {
					existing.Score = c.Score
				}
				if priority[c.Source] < priority[existing.Source] {
					existing.Source = c.Source
				}
				return
			}
			candidates[c.ID] = c
		}

		// 1. Primary retrieval via Portuguese FTS
		primaryList := make([]*chunkCandidate, 0)
		rows, err := db.QueryContext(
			r.Context(),
			`SELECT id::text, section_id::text, chapter_title, chunk_type, chunk_index, content, token_count, entities_json, relations_json,
			        ts_rank(search_tsv, websearch_to_tsquery('portuguese', $3)) AS rank
			 FROM platform.chapter_chunks
			 WHERE workspace_id = $1 AND work_id = $2
			   AND search_tsv @@ websearch_to_tsquery('portuguese', $3)
			 ORDER BY rank DESC
			 LIMIT 5`,
			workspaceID, workID, p.Question,
		)
		if err == nil {
			for rows.Next() {
				c := &chunkCandidate{Source: "primary"}
				if rows.Scan(&c.ID, &c.SectionID, &c.ChapterTitle, &c.ChunkType, &c.ChunkIndex, &c.Content, &c.TokenCount, &c.EntitiesJSON, &c.RelJSON, &c.Score) == nil {
					if c.Score <= 0 {
						c.Score = 0.5
					}
					primaryList = append(primaryList, c)
					addCand(c)
				}
			}
			rows.Close()
		}

		// Semantic retrieval supplements FTS and is constrained to the authorized workspace and work.
		var queryEmbedding struct {
			Model      string      `json:"model"`
			Dimensions int         `json:"dimensions"`
			Embeddings [][]float64 `json:"embeddings"`
		}
		if err := callAIEngineJSON(r.Context(), "/internal/embeddings", map[string]any{
			"texts": []string{p.Question}, "input_type": "query",
		}, &queryEmbedding); err == nil && queryEmbedding.Dimensions > 0 && len(queryEmbedding.Embeddings) == 1 && len(queryEmbedding.Embeddings[0]) == queryEmbedding.Dimensions {
			vectorJSON, _ := json.Marshal(queryEmbedding.Embeddings[0])
			semanticRows, semanticErr := db.QueryContext(r.Context(),
				`SELECT c.id::text, c.section_id::text, c.chapter_title, c.chunk_type, c.chunk_index, c.content, c.token_count, c.entities_json, c.relations_json,
				        1 - (e.embedding <=> $4::vector) AS similarity
				 FROM platform.chapter_chunk_embeddings e
				JOIN platform.chapter_chunks c ON c.workspace_id = e.workspace_id AND c.work_id = e.work_id AND c.section_id = e.section_id AND c.chunk_type = e.chunk_type AND c.chunk_index = e.chunk_index
				 JOIN platform.manuscript_sections s ON s.id = c.section_id AND s.workspace_id = c.workspace_id AND s.archived_at IS NULL
				 WHERE e.workspace_id = $1 AND e.work_id = $2 AND e.model_name = $3 AND e.content_sha256 = c.content_sha256
				 ORDER BY e.embedding <=> $4::vector
				 LIMIT 5`,
				workspaceID, workID, queryEmbedding.Model, string(vectorJSON))
			if semanticErr == nil {
				for semanticRows.Next() {
					c := &chunkCandidate{Source: "semantic"}
					if semanticRows.Scan(&c.ID, &c.SectionID, &c.ChapterTitle, &c.ChunkType, &c.ChunkIndex, &c.Content, &c.TokenCount, &c.EntitiesJSON, &c.RelJSON, &c.Score) == nil {
						primaryList = append(primaryList, c)
						addCand(c)
					}
				}
				semanticRows.Close()
			}
		}

		// Fallback ILIKE on question tokens if FTS found nothing
		if len(primaryList) == 0 {
			for _, tok := range strings.Fields(p.Question) {
				clean := strings.Trim(tok, "?!.,;:\"'()")
				if len([]rune(clean)) < 3 {
					continue
				}
				fRows, fErr := db.QueryContext(
					r.Context(),
					`SELECT id::text, section_id::text, chapter_title, chunk_type, chunk_index, content, token_count, entities_json, relations_json
					 FROM platform.chapter_chunks
					 WHERE workspace_id = $1 AND work_id = $2 AND content ILIKE $3
					 LIMIT 4`,
					workspaceID, workID, "%"+clean+"%",
				)
				if fErr == nil {
					for fRows.Next() {
						c := &chunkCandidate{Source: "primary", Score: 0.45}
						if fRows.Scan(&c.ID, &c.SectionID, &c.ChapterTitle, &c.ChunkType, &c.ChunkIndex, &c.Content, &c.TokenCount, &c.EntitiesJSON, &c.RelJSON) == nil {
							primaryList = append(primaryList, c)
							addCand(c)
						}
					}
					fRows.Close()
				}
				if len(primaryList) >= 4 {
					break
				}
			}
		}

		// Broad fallback for general conversational questions (e.g. "quem são os personagens?", "resuma")
		if len(primaryList) == 0 {
			bRows, bErr := db.QueryContext(
				r.Context(),
				`SELECT id::text, section_id::text, chapter_title, chunk_type, chunk_index, content, token_count, entities_json, relations_json
				 FROM platform.chapter_chunks
				 WHERE workspace_id = $1 AND work_id = $2
				 ORDER BY CASE chunk_type WHEN 'CHAPTER' THEN 0 WHEN 'EVENT' THEN 1 WHEN 'CHARACTER' THEN 2 WHEN 'LOCATION' THEN 3 WHEN 'OBJECT' THEN 4 ELSE 5 END, chunk_index ASC
				 LIMIT 6`,
				workspaceID, workID,
			)
			if bErr == nil {
				for bRows.Next() {
					c := &chunkCandidate{Source: "primary", Score: 0.35}
					if bRows.Scan(&c.ID, &c.SectionID, &c.ChapterTitle, &c.ChunkType, &c.ChunkIndex, &c.Content, &c.TokenCount, &c.EntitiesJSON, &c.RelJSON) == nil {
						primaryList = append(primaryList, c)
						addCand(c)
					}
				}
				bRows.Close()
			}
		}

		// 2. Neighbor expansion (+-1 chunk in same chapter) & Entity/Relation expansion
		for _, pc := range primaryList {
			nRows, nErr := db.QueryContext(
				r.Context(),
				`SELECT id::text, section_id::text, chapter_title, chunk_type, chunk_index, content, token_count, entities_json, relations_json
				 FROM platform.chapter_chunks
				 WHERE workspace_id = $1 AND section_id = $2 AND chunk_type = $3 AND chunk_index IN ($4, $5)`,
				workspaceID, pc.SectionID, pc.ChunkType, pc.ChunkIndex-1, pc.ChunkIndex+1,
			)
			if nErr == nil {
				for nRows.Next() {
					nc := &chunkCandidate{Source: "neighbor", Score: pc.Score * 0.82}
					if nRows.Scan(&nc.ID, &nc.SectionID, &nc.ChapterTitle, &nc.ChunkType, &nc.ChunkIndex, &nc.Content, &nc.TokenCount, &nc.EntitiesJSON, &nc.RelJSON) == nil {
						addCand(nc)
					}
				}
				nRows.Close()
			}

			var ents []struct {
				Name    string   `json:"name"`
				Aliases []string `json:"aliases"`
			}
			_ = json.Unmarshal(pc.EntitiesJSON, &ents)
			for i, e := range ents {
				if i >= 3 || strings.TrimSpace(e.Name) == "" {
					break
				}
				terms := append([]string{e.Name}, e.Aliases...)
				for _, term := range terms {
					if strings.TrimSpace(term) == "" {
						continue
					}
					eRows, eErr := db.QueryContext(
						r.Context(),
						`SELECT id::text, section_id::text, chapter_title, chunk_type, chunk_index, content, token_count, entities_json, relations_json
						 FROM platform.chapter_chunks
						 WHERE workspace_id = $1 AND work_id = $2 AND id::text <> $3 AND (entities_json::text ILIKE $4 OR content ILIKE $4)
						 LIMIT 3`,
						workspaceID, workID, pc.ID, "%"+term+"%",
					)
					if eErr == nil {
						for eRows.Next() {
							ec := &chunkCandidate{Source: "entity", Score: pc.Score * 0.70}
							if eRows.Scan(&ec.ID, &ec.SectionID, &ec.ChapterTitle, &ec.ChunkType, &ec.ChunkIndex, &ec.Content, &ec.TokenCount, &ec.EntitiesJSON, &ec.RelJSON) == nil {
								addCand(ec)
							}
						}
						eRows.Close()
					}
				}
			}
		}

		ordered := make([]*chunkCandidate, 0, len(candidates))
		for _, c := range candidates {
			ordered = append(ordered, c)
		}
		sort.Slice(ordered, func(i, j int) bool {
			pi, pj := priority[ordered[i].Source], priority[ordered[j].Source]
			if pi != pj {
				return pi < pj
			}
			return ordered[i].Score > ordered[j].Score
		})

		totalTokens := 0
		contextBlocks := make([]map[string]any, 0, 10)
		sources := make([]map[string]any, 0, 10)
		for _, c := range ordered {
			if len(contextBlocks) >= 10 || totalTokens+c.TokenCount > 3200 {
				break
			}
			totalTokens += c.TokenCount
			contextBlocks = append(contextBlocks, map[string]any{
				"sectionId":    c.SectionID,
				"chapterTitle": c.ChapterTitle,
				"chunkType":    c.ChunkType,
				"chunkIndex":   c.ChunkIndex,
				"content":      c.Content,
				"source":       c.Source,
				"score":        c.Score,
			})
			excerpt := c.Content
			if len([]rune(excerpt)) > 140 {
				excerpt = string([]rune(excerpt)[:137]) + "..."
			}
			sources = append(sources, map[string]any{
				"sectionId":    c.SectionID,
				"chapterTitle": c.ChapterTitle,
				"chunkType":    c.ChunkType,
				"chunkIndex":   c.ChunkIndex,
				"source":       c.Source,
				"score":        c.Score,
				"excerpt":      excerpt,
			})
		}

		var workTitle, workGenre, workSynopsis string
		var workAuthorsJSON []byte
		_ = db.QueryRowContext(
			r.Context(),
			`SELECT coalesce(title, ''), coalesce(genre, ''), coalesce(synopsis, ''), coalesce(authors_json, '[]'::jsonb)
			 FROM platform.works WHERE id = $1 AND workspace_id = $2`,
			workID, workspaceID,
		).Scan(&workTitle, &workGenre, &workSynopsis, &workAuthorsJSON)

		var titlePagePlain string
		var titlePageRaw []byte
		_ = db.QueryRowContext(
			r.Context(),
			`SELECT coalesce(plain_text, ''), coalesce(content_json, '{}'::jsonb)
			 FROM platform.manuscript_sections
			 WHERE work_id = $1 AND workspace_id = $2 AND archived_at IS NULL
			   AND (lower(title) LIKE '%folha de rosto%' OR lower(title) LIKE '%capa%')
			 ORDER BY position ASC
			 LIMIT 1`,
			workID, workspaceID,
		).Scan(&titlePagePlain, &titlePageRaw)
		titlePageText := extractChapterPlainText(titlePagePlain, titlePageRaw)

		var aiChatRes struct {
			Answer string `json:"answer"`
			Model  string `json:"model"`
		}
		if err := callAIEngineJSON(r.Context(), "/internal/chat/manuscript", map[string]any{
			"question":       p.Question,
			"history":        p.History,
			"context_blocks": contextBlocks,
			"work_metadata": map[string]any{
				"title":     workTitle,
				"genre":     workGenre,
				"synopsis":  workSynopsis,
				"authors":   json.RawMessage(workAuthorsJSON),
				"titlePage": titlePageText,
			},
		}, &aiChatRes); err != nil {
			writeProblem(w, 503, problem{Title: "AI engine unavailable", Status: 503, Code: "AI_ENGINE_UNAVAILABLE", CorrelationID: correlationID(r)})
			return
		}

		writeJSON(w, 200, map[string]any{
			"answer":      aiChatRes.Answer,
			"model":       aiChatRes.Model,
			"totalTokens": totalTokens,
			"sources":     sources,
		})
	})

	// Enfileirar job assíncrono de contextualização no Celery worker
	mux.HandleFunc("POST /internal/works/{workId}/contextualize-jobs", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("workId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) {
			writeProblem(w, 400, problem{Title: "Invalid contextualization job request", Status: 400, Code: "CONTEXTUALIZE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTEXTUALIZE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}

		var body struct {
			SectionID string `json:"sectionId"`
			Force     bool   `json:"force"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		sectionID := strings.TrimSpace(body.SectionID)
		if sectionID != "" && !uuidPattern.MatchString(sectionID) {
			writeProblem(w, 400, problem{Title: "Invalid sectionId", Status: 400, Code: "CONTEXTUALIZE_REJECTED", CorrelationID: correlationID(r)})
			return
		}

		var total int
		if sectionID != "" {
			if err := db.QueryRowContext(
				r.Context(),
				`SELECT count(*) FROM platform.manuscript_sections WHERE id = $1 AND work_id = $2 AND workspace_id = $3 AND section_type = 'CHAPTER' AND archived_at IS NULL`,
				sectionID, workID, workspaceID,
			).Scan(&total); err != nil || total == 0 {
				writeProblem(w, 404, problem{Title: "Chapter not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
		} else {
			if err := db.QueryRowContext(
				r.Context(),
				`SELECT count(*) FROM platform.manuscript_sections WHERE work_id = $1 AND workspace_id = $2 AND section_type = 'CHAPTER' AND archived_at IS NULL`,
				workID, workspaceID,
			).Scan(&total); err != nil {
				writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
				return
			}
		}

		// Serialize create requests per work. A browser tab is not the owner of a
		// background job; repeated requests must attach to the existing job.
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Failed to create job", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, workspaceID+":"+workID); err != nil {
			writeProblem(w, 500, problem{Title: "Failed to lock contextualization job", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		// A worker may disappear after a host/container restart. Do not reuse a
		// RUNNING job that has made no durable progress beyond the max model-call
		// timeout; allow this request to enqueue a fresh job instead.
		if _, err := tx.ExecContext(r.Context(), `UPDATE platform.contextualization_jobs SET status='FAILED',error_message='Worker sem progresso por mais de 20 minutos; tente novamente.',updated_at=now() WHERE workspace_id=$1 AND work_id=$2 AND status IN ('QUEUED','RUNNING') AND updated_at < now() - interval '20 minutes'`, workspaceID, workID); err != nil {
			writeProblem(w, 500, problem{Title: "Failed to recover stale contextualization job", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		var existingID, existingSection, existingStatus, existingTitle string
		var existingForce bool
		var existingTotal, existingProcessed, existingUpdated, existingSkipped int
		err = tx.QueryRowContext(r.Context(),
			`SELECT id::text, COALESCE(section_id::text,''), force, status, total_chapters, processed_chapters,
			        updated_chapters, skipped_chapters, current_chapter_title
			 FROM platform.contextualization_jobs
			 WHERE workspace_id=$1 AND work_id=$2 AND status IN ('QUEUED','RUNNING')
			 ORDER BY created_at DESC LIMIT 1`, workspaceID, workID,
		).Scan(&existingID, &existingSection, &existingForce, &existingStatus, &existingTotal, &existingProcessed, &existingUpdated, &existingSkipped, &existingTitle)
		if err == nil && body.Force != existingForce {
			if _, cancelErr := tx.ExecContext(r.Context(), `UPDATE platform.contextualization_jobs SET status='CANCELLED',error_message='Cancelado para iniciar solicitação com outra política de processamento.',updated_at=now() WHERE id=$1 AND status IN ('QUEUED','RUNNING')`, existingID); cancelErr != nil {
				writeProblem(w, 500, problem{Title: "Failed to supersede active contextualization job", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
				return
			}
			err = sql.ErrNoRows
		} else if err == nil {
			_ = tx.Rollback()
			writeJSON(w, 202, map[string]any{
				"id": existingID, "workId": workID, "sectionId": existingSection, "force": existingForce,
				"status": existingStatus, "totalChapters": existingTotal, "processedChapters": existingProcessed,
				"updatedChapters": existingUpdated, "skippedChapters": existingSkipped,
				"currentChapterTitle": existingTitle, "reusedExistingJob": true,
			})
			return
		}
		if !errors.Is(err, sql.ErrNoRows) {
			writeProblem(w, 500, problem{Title: "Failed to check active contextualization job", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		jobID := newUUID()
		var secPtr any
		if sectionID != "" {
			secPtr = sectionID
		}
		if _, err := tx.ExecContext(
			r.Context(),
			`INSERT INTO platform.contextualization_jobs (id, workspace_id, work_id, section_id, requested_by, force, status, total_chapters)
			 VALUES ($1,$2,$3,$4,$5,$6,'QUEUED',$7)`,
			jobID, workspaceID, workID, secPtr, subject, body.Force, total,
		); err != nil {
			writeProblem(w, 500, problem{Title: "Failed to create job", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		if err := tx.Commit(); err != nil {
			writeProblem(w, 500, problem{Title: "Failed to commit contextualization job", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}

		var aiQueueRes map[string]any
		if err := callAIEngineJSON(r.Context(), "/internal/jobs/contextualize", map[string]any{"job_id": jobID}, &aiQueueRes); err != nil {
			_, _ = db.ExecContext(r.Context(), `UPDATE platform.contextualization_jobs SET status = 'FAILED', error_message = 'AI worker unavailable', updated_at = now() WHERE id = $1`, jobID)
			writeProblem(w, 503, problem{Title: "AI worker unavailable", Status: 503, Code: "AI_ENGINE_UNAVAILABLE", CorrelationID: correlationID(r)})
			return
		}

		writeJSON(w, 202, map[string]any{
			"id":                  jobID,
			"workId":              workID,
			"sectionId":           sectionID,
			"force":               body.Force,
			"status":              "QUEUED",
			"totalChapters":       total,
			"processedChapters":   0,
			"updatedChapters":     0,
			"skippedChapters":     0,
			"currentChapterTitle": "",
			"reusedExistingJob":   false,
		})
	})

	// Consultar status de um job de contextualização
	mux.HandleFunc("GET /internal/works/{workId}/contextualize-jobs/{jobId}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("workId"))
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(workID) || !uuidPattern.MatchString(jobID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CONTEXTUALIZE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTEXTUALIZE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}

		var secID sql.NullString
		var force bool
		var status, curTitle, errMsg string
		var total, processed, updated, skipped int
		var updatedAt time.Time
		if err := db.QueryRowContext(
			r.Context(),
			`SELECT section_id::text, force, status, total_chapters, processed_chapters, updated_chapters, skipped_chapters, current_chapter_title, error_message, updated_at
			 FROM platform.contextualization_jobs
			 WHERE id = $1 AND work_id = $2 AND workspace_id = $3`,
			jobID, workID, workspaceID,
		).Scan(&secID, &force, &status, &total, &processed, &updated, &skipped, &curTitle, &errMsg, &updatedAt); err != nil {
			writeProblem(w, 404, problem{Title: "Job not found", Status: 404, Code: "JOB_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id":                  jobID,
			"workId":              workID,
			"sectionId":           secID.String,
			"force":               force,
			"status":              status,
			"totalChapters":       total,
			"processedChapters":   processed,
			"updatedChapters":     updated,
			"skippedChapters":     skipped,
			"currentChapterTitle": curTitle,
			"errorMessage":        errMsg,
			"updatedAt":           updatedAt.UTC().Format(time.RFC3339),
		})
	})

	// Cancelar job de contextualização
	mux.HandleFunc("POST /internal/works/{workId}/contextualize-jobs/{jobId}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		workID := strings.TrimSpace(r.PathValue("workId"))
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CONTEXTUALIZE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		_, _ = db.ExecContext(
			r.Context(),
			`UPDATE platform.contextualization_jobs SET status = 'CANCELLED', updated_at = now()
			 WHERE id = $1 AND work_id = $2 AND workspace_id = $3 AND status IN ('QUEUED', 'RUNNING')`,
			jobID, workID, workspaceID,
		)
		writeJSON(w, 200, map[string]any{"id": jobID, "status": "CANCELLED"})
	})

	// Endpoint interno para o worker buscar capítulos do job
	mux.HandleFunc("GET /internal/contextualize-jobs/{jobId}/chapters", func(w http.ResponseWriter, r *http.Request) {
		if !systemKey.Verify(r.Header.Get("X-Bear-Lore-System-Key")) {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		if !uuidPattern.MatchString(jobID) {
			writeProblem(w, 400, problem{Title: "Invalid job ID", Status: 400, Code: "JOB_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var workID, workspaceID, status string
		var secID sql.NullString
		var force bool
		if err := db.QueryRowContext(
			r.Context(),
			`SELECT work_id::text, workspace_id::text, section_id::text, force, status FROM platform.contextualization_jobs WHERE id = $1`,
			jobID,
		).Scan(&workID, &workspaceID, &secID, &force, &status); err != nil {
			writeProblem(w, 404, problem{Title: "Job not found", Status: 404, Code: "JOB_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var workTitle string
		var authorsRaw []byte
		_ = db.QueryRowContext(r.Context(), `SELECT coalesce(title, ''), coalesce(authors_json, '[]'::jsonb) FROM platform.works WHERE id = $1 AND workspace_id = $2`, workID, workspaceID).Scan(&workTitle, &authorsRaw)
		workAuthors := extractAuthorNames(authorsRaw)

		existingSHA := map[string]string{}
		sRows, sErr := db.QueryContext(r.Context(), `SELECT section_id::text, content_sha256 FROM platform.chapter_contextualizations WHERE workspace_id = $1 AND work_id = $2 AND status = 'READY'`, workspaceID, workID)
		if sErr == nil {
			for sRows.Next() {
				var sid, sha string
				if sRows.Scan(&sid, &sha) == nil {
					existingSHA[sid] = sha
				}
			}
			sRows.Close()
		}

		query := `SELECT id::text, title, coalesce(plain_text, ''), coalesce(content_json, '{}'::jsonb)
				  FROM platform.manuscript_sections
				  WHERE work_id = $1 AND workspace_id = $2 AND section_type = 'CHAPTER' AND archived_at IS NULL
				  ORDER BY position ASC, created_at ASC`
		args := []any{workID, workspaceID}
		if secID.Valid && secID.String != "" {
			query = `SELECT id::text, title, coalesce(plain_text, ''), coalesce(content_json, '{}'::jsonb)
					 FROM platform.manuscript_sections
					 WHERE id = $1 AND work_id = $2 AND workspace_id = $3 AND archived_at IS NULL`
			args = []any{secID.String, workID, workspaceID}
		}
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		chapters := make([]map[string]any, 0)
		for rows.Next() {
			var id, title, plain string
			var raw []byte
			if rows.Scan(&id, &title, &plain, &raw) == nil {
				text := extractChapterPlainText(plain, raw)
				shaHex := chapterContentHash(text)
				alreadyReady := text != "" && existingSHA[id] == shaHex
				chapters = append(chapters, map[string]any{
					"id":            id,
					"title":         title,
					"text":          text,
					"contentSha256": shaHex,
					"alreadyReady":  alreadyReady,
				})
			}
		}
		writeJSON(w, 200, map[string]any{
			"jobId":       jobID,
			"workId":      workID,
			"workTitle":   workTitle,
			"workAuthors": workAuthors,
			"force":       force,
			"status":      status,
			"chapters":    chapters,
		})
	})

	// Etapa 1: persistir candidatos transitórios vinculados ao job e ao hash do capítulo.
	mux.HandleFunc("POST /internal/contextualize-jobs/{jobId}/staging/{sectionId}", func(w http.ResponseWriter, r *http.Request) {
		if !systemKey.Verify(r.Header.Get("X-Bear-Lore-System-Key")) {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		jobID, sectionID := strings.TrimSpace(r.PathValue("jobId")), strings.TrimSpace(r.PathValue("sectionId"))
		var workID, workspaceID, jobStatus string
		if !uuidPattern.MatchString(jobID) || !uuidPattern.MatchString(sectionID) || db.QueryRowContext(r.Context(), `SELECT work_id::text,workspace_id::text,status FROM platform.contextualization_jobs WHERE id=$1`, jobID).Scan(&workID, &workspaceID, &jobStatus) != nil {
			writeProblem(w, 404, problem{Title: "Job not found", Status: 404, Code: "JOB_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if jobStatus == "CANCELLED" || jobStatus == "COMPLETED" || jobStatus == "FAILED" {
			writeProblem(w, 409, problem{Title: "Job is no longer accepting candidates", Status: 409, Code: "JOB_NOT_ACTIVE", CorrelationID: correlationID(r)})
			return
		}
		var payload struct {
			ContentSha256 string           `json:"contentSha256"`
			Entities      []map[string]any `json:"entities"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&payload) != nil || len(payload.ContentSha256) != 64 || payload.Entities == nil {
			writeProblem(w, 400, problem{Title: "Invalid staging payload", Status: 400, Code: "STAGING_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var plain string
		var raw []byte
		if err := db.QueryRowContext(r.Context(), `SELECT coalesce(plain_text,''),coalesce(content_json,'{}'::jsonb) FROM platform.manuscript_sections WHERE id=$1 AND work_id=$2 AND workspace_id=$3 AND section_type='CHAPTER' AND archived_at IS NULL`, sectionID, workID, workspaceID).Scan(&plain, &raw); err != nil || chapterContentHash(extractChapterPlainText(plain, raw)) != payload.ContentSha256 {
			writeProblem(w, 409, problem{Title: "Chapter changed while candidates were being staged", Status: 409, Code: "CHAPTER_REVISION_CHANGED", CorrelationID: correlationID(r)})
			return
		}
		candidatesJSON, _ := json.Marshal(payload.Entities)
		_, err := db.ExecContext(r.Context(), `INSERT INTO platform.contextualization_entity_staging (id,workspace_id,job_id,work_id,section_id,content_sha256,candidates_json,status,updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,'PENDING',now())
			ON CONFLICT (workspace_id,job_id,section_id) DO UPDATE SET content_sha256=EXCLUDED.content_sha256,candidates_json=EXCLUDED.candidates_json,status='PENDING',updated_at=now()`, newUUID(), workspaceID, jobID, workID, sectionID, payload.ContentSha256, string(candidatesJSON))
		if err != nil {
			writeProblem(w, 500, problem{Title: "Candidate staging failed", Status: 500, Code: "STAGING_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{"jobId": jobID, "sectionId": sectionID, "candidateCount": len(payload.Entities), "status": "PENDING"})
	})

	// Etapa 2 lê candidatos do storage transitório; somente o callback final pode persistir entidades canônicas.
	mux.HandleFunc("GET /internal/contextualize-jobs/{jobId}/staging/{sectionId}", func(w http.ResponseWriter, r *http.Request) {
		if !systemKey.Verify(r.Header.Get("X-Bear-Lore-System-Key")) {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		jobID, sectionID := strings.TrimSpace(r.PathValue("jobId")), strings.TrimSpace(r.PathValue("sectionId"))
		var payload []byte
		var sha, status string
		if err := db.QueryRowContext(r.Context(), `SELECT candidates_json,content_sha256,status FROM platform.contextualization_entity_staging WHERE job_id=$1 AND section_id=$2`, jobID, sectionID).Scan(&payload, &sha, &status); err != nil {
			writeProblem(w, 404, problem{Title: "Staged candidates not found", Status: 404, Code: "STAGING_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"jobId": jobID, "sectionId": sectionID, "contentSha256": sha, "status": status, "entities": json.RawMessage(payload)})
	})

	// Source/result callbacks for the work-wide LLM reconciliation step.
	mux.HandleFunc("GET /internal/contextualize-jobs/{jobId}/consolidation-source", func(w http.ResponseWriter, r *http.Request) {
		if !systemKey.Verify(r.Header.Get("X-Bear-Lore-System-Key")) {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		var workspaceID, workID, status string
		if !uuidPattern.MatchString(jobID) || db.QueryRowContext(r.Context(), `SELECT workspace_id::text,work_id::text,status FROM platform.contextualization_jobs WHERE id=$1`, jobID).Scan(&workspaceID, &workID, &status) != nil || status == "CANCELLED" || status == "FAILED" {
			writeProblem(w, 404, problem{Title: "Job not found or inactive", Status: 404, Code: "JOB_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT c.section_id::text,s.title,c.structure_json,c.entities_json,c.events_json,c.relations_json FROM platform.chapter_contextualizations c JOIN platform.manuscript_sections s ON s.id=c.section_id AND s.workspace_id=c.workspace_id AND s.work_id=c.work_id WHERE c.workspace_id=$1 AND c.work_id=$2 AND c.status='READY' AND s.archived_at IS NULL ORDER BY s.position,s.created_at`, workspaceID, workID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		chapters := make([]map[string]any, 0)
		chapterIndex := make(map[string]int)
		for rows.Next() {
			var sectionID, title string
			var structure, entities, events, relations []byte
			if rows.Scan(&sectionID, &title, &structure, &entities, &events, &relations) == nil {
				chapterIndex[sectionID] = len(chapters)
				chapters = append(chapters, map[string]any{"sectionId": sectionID, "title": title, "structure": json.RawMessage(structure), "entities": json.RawMessage(entities), "events": json.RawMessage(events), "relations": json.RawMessage(relations), "chunks": make([]map[string]any, 0)})
			}
		}
		if rows.Err() != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		chunkRows, chunkErr := db.QueryContext(r.Context(), `
			SELECT section_id::text,chunk_type,chunk_index,content,entities_json,events_json,relations_json
			FROM platform.chapter_chunks
			WHERE workspace_id=$1 AND work_id=$2 AND chunk_type <> 'CHAPTER'
			  AND (entities_json <> '[]'::jsonb OR events_json <> '[]'::jsonb OR relations_json <> '[]'::jsonb)
			ORDER BY section_id,chunk_type,chunk_index`, workspaceID, workID)
		if chunkErr != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		for chunkRows.Next() {
			var sectionID, chunkType, content string
			var chunkIndex int
			var chunkEntities, chunkEvents, chunkRelations []byte
			if chunkRows.Scan(&sectionID, &chunkType, &chunkIndex, &content, &chunkEntities, &chunkEvents, &chunkRelations) != nil {
				continue
			}
			chapterPos, exists := chapterIndex[sectionID]
			if !exists {
				continue
			}
			runes := []rune(content)
			if len(runes) > 1800 {
				content = string(runes[:1800])
			}
			chunk := map[string]any{"chunkType": chunkType, "chunkIndex": chunkIndex, "content": content, "entities": json.RawMessage(chunkEntities), "events": json.RawMessage(chunkEvents), "relations": json.RawMessage(chunkRelations)}
			chapters[chapterPos]["chunks"] = append(chapters[chapterPos]["chunks"].([]map[string]any), chunk)
		}
		if chunkRows.Err() != nil {
			chunkRows.Close()
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		chunkRows.Close()
		writeJSON(w, 200, map[string]any{"jobId": jobID, "workspaceId": workspaceID, "workId": workID, "chapters": chapters})
	})

	mux.HandleFunc("POST /internal/contextualize-jobs/{jobId}/consolidation-result", func(w http.ResponseWriter, r *http.Request) {
		if !systemKey.Verify(r.Header.Get("X-Bear-Lore-System-Key")) {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		var workspaceID, workID, status string
		if !uuidPattern.MatchString(jobID) || db.QueryRowContext(r.Context(), `SELECT workspace_id::text,work_id::text,status FROM platform.contextualization_jobs WHERE id=$1`, jobID).Scan(&workspaceID, &workID, &status) != nil || status == "CANCELLED" || status == "FAILED" || status == "COMPLETED" {
			writeProblem(w, 409, problem{Title: "Job is not accepting a consolidation", Status: 409, Code: "JOB_NOT_ACTIVE", CorrelationID: correlationID(r)})
			return
		}
		var payload struct {
			Entities      []map[string]any `json:"entities"`
			Events        []map[string]any `json:"events"`
			Relationships []map[string]any `json:"relationships"`
			SourceHash    string           `json:"sourceHash"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&payload) != nil || payload.Entities == nil || payload.Events == nil || payload.Relationships == nil || len(payload.SourceHash) != 64 {
			writeProblem(w, 400, problem{Title: "Invalid consolidation payload", Status: 400, Code: "CONSOLIDATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		entitiesJSON, _ := json.Marshal(payload.Entities)
		eventsJSON, _ := json.Marshal(payload.Events)
		relationsJSON, _ := json.Marshal(payload.Relationships)
		if _, err := db.ExecContext(r.Context(), `INSERT INTO platform.work_contextualization_consolidations (workspace_id,work_id,entities_json,events_json,relations_json,source_hash,updated_at) VALUES ($1,$2,$3::jsonb,$4::jsonb,$5::jsonb,$6,now()) ON CONFLICT (workspace_id,work_id) DO UPDATE SET entities_json=EXCLUDED.entities_json,events_json=EXCLUDED.events_json,relations_json=EXCLUDED.relations_json,source_hash=EXCLUDED.source_hash,updated_at=now()`, workspaceID, workID, string(entitiesJSON), string(eventsJSON), string(relationsJSON), payload.SourceHash); err != nil {
			writeProblem(w, 500, problem{Title: "Consolidation save failed", Status: 500, Code: "CONSOLIDATION_SAVE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	// Callback do worker para salvar o resultado de 1 capítulo e avançar o progresso
	mux.HandleFunc("POST /internal/contextualize-jobs/{jobId}/chapter-result", func(w http.ResponseWriter, r *http.Request) {
		if !systemKey.Verify(r.Header.Get("X-Bear-Lore-System-Key")) {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		var workID, workspaceID, jobStatus, requestedBy string
		var jobSectionID sql.NullString
		if !uuidPattern.MatchString(jobID) || db.QueryRowContext(r.Context(), `SELECT work_id::text, workspace_id::text, section_id::text, requested_by, status FROM platform.contextualization_jobs WHERE id = $1`, jobID).Scan(&workID, &workspaceID, &jobSectionID, &requestedBy, &jobStatus) != nil {
			writeProblem(w, 404, problem{Title: "Job not found", Status: 404, Code: "JOB_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if jobStatus == "CANCELLED" || jobStatus == "COMPLETED" || jobStatus == "FAILED" {
			writeProblem(w, 409, problem{Title: "Job is no longer accepting results", Status: 409, Code: "JOB_NOT_ACTIVE", CorrelationID: correlationID(r)})
			return
		}
		role, member := workspaceMemberRole(r.Context(), db, workspaceID, requestedBy)
		if !member || !rbac.Allows(role, rbac.CapabilityContentWrite) || !authorizeScope(r.Context(), db, workspaceID, requestedBy, role, "WORK", workID, true) {
			writeProblem(w, 403, problem{Title: "Job authorization is no longer valid", Status: 403, Code: "JOB_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var payload struct {
			SectionID     string                  `json:"sectionId"`
			ChapterTitle  string                  `json:"chapterTitle"`
			ContentSha256 string                  `json:"contentSha256"`
			Skipped       bool                    `json:"skipped"`
			Result        contextualizeAIResponse `json:"result"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			writeProblem(w, 400, problem{Title: "Invalid payload", Status: 400, Code: "INVALID_PAYLOAD", CorrelationID: correlationID(r)})
			return
		}
		var belongs bool
		if err := db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM platform.manuscript_sections WHERE id = $1 AND work_id = $2 AND workspace_id = $3 AND section_type = 'CHAPTER' AND archived_at IS NULL)`, payload.SectionID, workID, workspaceID).Scan(&belongs); err != nil || !belongs || !uuidPattern.MatchString(payload.SectionID) || (jobSectionID.Valid && jobSectionID.String != payload.SectionID) {
			writeProblem(w, 400, problem{Title: "Chapter does not belong to job", Status: 400, Code: "SECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var currentPlain string
		var currentRaw []byte
		if err := db.QueryRowContext(r.Context(), `SELECT coalesce(plain_text,''), coalesce(content_json,'{}'::jsonb) FROM platform.manuscript_sections WHERE id=$1 AND work_id=$2 AND workspace_id=$3`, payload.SectionID, workID, workspaceID).Scan(&currentPlain, &currentRaw); err != nil || chapterContentHash(extractChapterPlainText(currentPlain, currentRaw)) != payload.ContentSha256 {
			writeProblem(w, 409, problem{Title: "Chapter changed while the job was running", Status: 409, Code: "CHAPTER_REVISION_CHANGED", CorrelationID: correlationID(r)})
			return
		}
		var priorHash string
		priorErr := db.QueryRowContext(r.Context(), `SELECT content_sha256 FROM platform.contextualization_job_chapter_results WHERE job_id=$1 AND section_id=$2`, jobID, payload.SectionID).Scan(&priorHash)
		if priorErr == nil {
			if priorHash == payload.ContentSha256 {
				writeJSON(w, 200, map[string]any{"ok": true, "duplicate": true})
			} else {
				writeProblem(w, 409, problem{Title: "Chapter already has a result in this job", Status: 409, Code: "CHAPTER_RESULT_CONFLICT", CorrelationID: correlationID(r)})
			}
			return
		}
		if !errors.Is(priorErr, sql.ErrNoRows) {
			writeProblem(w, 500, problem{Title: "Could not check chapter result idempotency", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		if !payload.Skipped {
			var stagedSHA, stagedStatus string
			if err := db.QueryRowContext(r.Context(), `SELECT content_sha256,status FROM platform.contextualization_entity_staging WHERE workspace_id=$1 AND job_id=$2 AND section_id=$3`, workspaceID, jobID, payload.SectionID).Scan(&stagedSHA, &stagedStatus); err != nil || stagedSHA != payload.ContentSha256 || stagedStatus != "PENDING" {
				writeProblem(w, 409, problem{Title: "Entity candidates were not staged for this chapter revision", Status: 409, Code: "STAGING_NOT_CONFIRMED", CorrelationID: correlationID(r)})
				return
			}
			res, status, code, msg := saveChapterContextualization(r.Context(), db, workspaceID, workID, payload.SectionID, payload.ChapterTitle, payload.ContentSha256, requestedBy, payload.Result)
			if res == nil {
				writeProblem(w, status, problem{Title: msg, Status: status, Code: code, CorrelationID: correlationID(r)})
				return
			}
			if _, err := db.ExecContext(r.Context(), `UPDATE platform.contextualization_entity_staging SET status='CONFIRMED',updated_at=now() WHERE workspace_id=$1 AND job_id=$2 AND section_id=$3 AND content_sha256=$4 AND status='PENDING'`, workspaceID, jobID, payload.SectionID, payload.ContentSha256); err != nil {
				writeProblem(w, 500, problem{Title: "Candidate confirmation state update failed", Status: 500, Code: "STAGING_CONFIRM_FAILED", CorrelationID: correlationID(r)})
				return
			}
		}
		outcome := "UPDATED"
		if payload.Skipped {
			outcome = "SKIPPED"
		}
		if _, err := db.ExecContext(r.Context(), `INSERT INTO platform.contextualization_job_chapter_results (job_id,section_id,content_sha256,outcome) VALUES ($1,$2,$3,$4) ON CONFLICT (job_id,section_id) DO NOTHING`, jobID, payload.SectionID, payload.ContentSha256, outcome); err != nil {
			writeProblem(w, 500, problem{Title: "Chapter progress save failed", Status: 500, Code: "PROGRESS_SAVE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		_, err := db.ExecContext(
			r.Context(),
			`UPDATE platform.contextualization_jobs
			 SET processed_chapters = (SELECT count(*) FROM platform.contextualization_job_chapter_results WHERE job_id=$1),
			     updated_chapters = (SELECT count(*) FROM platform.contextualization_job_chapter_results WHERE job_id=$1 AND outcome='UPDATED'),
			     skipped_chapters = (SELECT count(*) FROM platform.contextualization_job_chapter_results WHERE job_id=$1 AND outcome='SKIPPED'),
			     current_chapter_title = $2,
			     status = CASE WHEN status = 'QUEUED' THEN 'RUNNING' ELSE status END,
			     updated_at = now()
			 WHERE id = $3 AND workspace_id = $4 AND status NOT IN ('CANCELLED','COMPLETED','FAILED')`,
			jobID, payload.ChapterTitle, jobID, workspaceID,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Job progress update failed", Status: 500, Code: "PROGRESS_SAVE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	// Callback do worker para atualizar status do job (RUNNING, COMPLETED, FAILED)
	mux.HandleFunc("POST /internal/contextualize-jobs/{jobId}/progress", func(w http.ResponseWriter, r *http.Request) {
		if !systemKey.Verify(r.Header.Get("X-Bear-Lore-System-Key")) {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		var payload struct {
			Status              string `json:"status"`
			CurrentChapterTitle string `json:"currentChapterTitle"`
			ErrorMessage        string `json:"errorMessage"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			writeProblem(w, 400, problem{Title: "Invalid payload", Status: 400, Code: "INVALID_PAYLOAD", CorrelationID: correlationID(r)})
			return
		}
		if payload.Status != "RUNNING" && payload.Status != "COMPLETED" && payload.Status != "FAILED" {
			writeProblem(w, 400, problem{Title: "Invalid job status", Status: 400, Code: "JOB_STATUS_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		_, err := db.ExecContext(
			r.Context(),
			`UPDATE platform.contextualization_jobs
			 SET status = $1,
			     current_chapter_title = CASE WHEN $2 <> '' THEN $2 ELSE current_chapter_title END,
			     error_message = $3,
			     updated_at = now()
			 WHERE id = $4 AND status NOT IN ('CANCELLED','COMPLETED','FAILED')`,
			payload.Status, payload.CurrentChapterTitle, payload.ErrorMessage, jobID,
		)
		if err != nil {
			writeProblem(w, 404, problem{Title: "Job not found", Status: 404, Code: "JOB_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	// O worker consulta cancelamento pelo ID, sem receber o contexto do usuário.
	mux.HandleFunc("GET /internal/contextualize-jobs/{jobId}/status", func(w http.ResponseWriter, r *http.Request) {
		if !systemKey.Verify(r.Header.Get("X-Bear-Lore-System-Key")) {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		if !uuidPattern.MatchString(jobID) {
			writeProblem(w, 400, problem{Title: "Invalid job ID", Status: 400, Code: "JOB_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var status string
		if err := db.QueryRowContext(r.Context(), `SELECT status FROM platform.contextualization_jobs WHERE id = $1`, jobID).Scan(&status); err != nil {
			writeProblem(w, 404, problem{Title: "Job not found", Status: 404, Code: "JOB_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]string{"id": jobID, "status": status})
	})
}
