package http

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

func registerNarrativeStateMysteryRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-143: Registrar estado de personagem (morte possível não produz estado morto confirmado)
	mux.HandleFunc("POST /internal/characters/{id}/states", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		entityID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			StateKey          string `json:"stateKey"`
			StateValue        string `json:"stateValue"`
			Certainty         string `json:"certainty"`
			NarrativePosition *int   `json:"narrativePosition"`
			ChronologicalDate string `json:"chronologicalDate"`
			SourceEventID     string `json:"sourceEventId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(entityID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid character state", Status: 400, Code: "STATE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.StateKey = strings.ToUpper(strings.TrimSpace(p.StateKey))
		p.StateValue = strings.TrimSpace(p.StateValue)
		p.Certainty = strings.ToUpper(strings.TrimSpace(p.Certainty))
		if p.Certainty == "" {
			p.Certainty = "CONFIRMED"
		}
		if p.StateKey == "" || p.StateValue == "" || !validEventCertainties[p.Certainty] {
			writeProblem(w, 400, problem{Title: "Invalid state fields", Status: 400, Code: "STATE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "STATE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.entities WHERE id = $1 AND workspace_id = $2)", entityID, workspaceID).Scan(&exists)
		if !exists {
			writeProblem(w, 404, problem{Title: "Character entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var srcEvArg any = nil
		if strings.TrimSpace(p.SourceEventID) != "" {
			if !uuidPattern.MatchString(p.SourceEventID) {
				writeProblem(w, 400, problem{Title: "Invalid sourceEventId", Status: 400, Code: "STATE_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var evExists bool
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.narrative_events WHERE id = $1 AND workspace_id = $2)", p.SourceEventID, workspaceID).Scan(&evExists)
			if !evExists {
				writeProblem(w, 404, problem{Title: "Source event not found", Status: 404, Code: "EVENT_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			srcEvArg = p.SourceEventID
		}
		id := newUUID()
		var createdAt time.Time
		var chronArg any = nil
		if strings.TrimSpace(p.ChronologicalDate) != "" {
			chronArg = strings.TrimSpace(p.ChronologicalDate)
		}
		err := db.QueryRowContext(
			r.Context(),
			`INSERT INTO platform.character_states (id, workspace_id, entity_id, state_key, state_value, certainty, narrative_position, chronological_date, source_event_id, created_by)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING created_at`,
			id, workspaceID, entityID, p.StateKey, p.StateValue, p.Certainty, p.NarrativePosition, chronArg, srcEvArg, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "entityId": entityID, "stateKey": p.StateKey,
			"stateValue": p.StateValue, "certainty": p.Certainty, "narrativePosition": p.NarrativePosition,
			"chronologicalDate": p.ChronologicalDate, "sourceEventId": p.SourceEventID,
			"confirmedDead": strings.EqualFold(p.StateKey, "VITAL_STATUS") && strings.EqualFold(p.StateValue, "DEAD") && p.Certainty == "CONFIRMED",
			"createdAt":     createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-143 & UC-152: Consultar estados de personagem (com filtro por ponto narrativo)
	mux.HandleFunc("GET /internal/characters/{id}/states", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		entityID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(entityID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "STATE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "STATE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		query := "SELECT id::text, state_key, state_value, certainty, narrative_position, chronological_date, COALESCE(source_event_id::text,''), created_at FROM platform.character_states WHERE workspace_id = $1 AND entity_id = $2"
		args := []any{workspaceID, entityID}
		if posStr := strings.TrimSpace(r.URL.Query().Get("atNarrativePosition")); posStr != "" {
			if pos, err := strconv.Atoi(posStr); err == nil {
				args = append(args, pos)
				query += " AND (narrative_position IS NULL OR narrative_position <= $" + strconv.Itoa(len(args)) + ")"
			}
		}
		if strings.EqualFold(r.URL.Query().Get("confirmedOnly"), "true") {
			query += " AND certainty = 'CONFIRMED'"
		}
		query += " ORDER BY narrative_position ASC NULLS FIRST, created_at ASC"
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, sk, sv, cert, srcEv string
			var narPos sql.NullInt64
			var chronDate sql.NullString
			var createdAt time.Time
			if rows.Scan(&id, &sk, &sv, &cert, &narPos, &chronDate, &srcEv, &createdAt) == nil {
				item := map[string]any{
					"id": id, "entityId": entityID, "stateKey": sk, "stateValue": sv, "certainty": cert,
					"sourceEventId": srcEv, "createdAt": createdAt.UTC().Format(time.RFC3339),
				}
				if narPos.Valid {
					item["narrativePosition"] = narPos.Int64
				} else {
					item["narrativePosition"] = nil
				}
				if chronDate.Valid {
					item["chronologicalDate"] = chronDate.String
				} else {
					item["chronologicalDate"] = nil
				}
				items = append(items, item)
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-144: Registrar conhecimento de personagem em ponto narrativo
	mux.HandleFunc("POST /internal/characters/{id}/knowledge", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		entityID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Topic             string `json:"topic"`
			FactSummary       string `json:"factSummary"`
			Knows             *bool  `json:"knows"`
			LearnedAtPosition int    `json:"learnedAtPosition"`
			RevelationID      string `json:"revelationId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(entityID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid character knowledge", Status: 400, Code: "KNOWLEDGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Topic = strings.TrimSpace(p.Topic)
		p.FactSummary = strings.TrimSpace(p.FactSummary)
		if p.Topic == "" || len([]rune(p.Topic)) > 160 || p.LearnedAtPosition < 1 {
			writeProblem(w, 400, problem{Title: "Invalid knowledge fields", Status: 400, Code: "KNOWLEDGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		knows := true
		if p.Knows != nil {
			knows = *p.Knows
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "KNOWLEDGE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.entities WHERE id = $1 AND workspace_id = $2)", entityID, workspaceID).Scan(&exists)
		if !exists {
			writeProblem(w, 404, problem{Title: "Character entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var revArg any = nil
		if strings.TrimSpace(p.RevelationID) != "" {
			if !uuidPattern.MatchString(p.RevelationID) {
				writeProblem(w, 400, problem{Title: "Invalid revelationId", Status: 400, Code: "KNOWLEDGE_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			revArg = p.RevelationID
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			`INSERT INTO platform.character_knowledge (id, workspace_id, entity_id, topic, fact_summary, knows, learned_at_position, revelation_id, created_by)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING created_at`,
			id, workspaceID, entityID, p.Topic, p.FactSummary, knows, p.LearnedAtPosition, revArg, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "entityId": entityID, "topic": p.Topic,
			"factSummary": p.FactSummary, "knows": knows, "learnedAtPosition": p.LearnedAtPosition,
			"revelationId": p.RevelationID, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-144 & UC-153: Consultar conhecimento em ponto narrativo (segredo posterior fica ausente)
	mux.HandleFunc("GET /internal/characters/{id}/knowledge", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		entityID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(entityID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "KNOWLEDGE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "KNOWLEDGE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		query := "SELECT id::text, topic, fact_summary, knows, learned_at_position, COALESCE(revelation_id::text,''), created_at FROM platform.character_knowledge WHERE workspace_id = $1 AND entity_id = $2"
		args := []any{workspaceID, entityID}
		if posStr := strings.TrimSpace(r.URL.Query().Get("atNarrativePosition")); posStr != "" {
			if pos, err := strconv.Atoi(posStr); err == nil {
				args = append(args, pos)
				query += " AND learned_at_position <= $" + strconv.Itoa(len(args))
			}
		}
		query += " ORDER BY learned_at_position ASC, created_at ASC"
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, topic, summary, revID string
			var knows bool
			var pos int
			var createdAt time.Time
			if rows.Scan(&id, &topic, &summary, &knows, &pos, &revID, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "entityId": entityID, "topic": topic, "factSummary": summary,
					"knows": knows, "learnedAtPosition": pos, "revelationId": revID, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-145: Vincular causalidade explícita (coincidência não vira causa automaticamente)
	mux.HandleFunc("POST /internal/events/causality", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			CauseEventID  string `json:"causeEventId"`
			EffectEventID string `json:"effectEventId"`
			RelationType  string `json:"relationType"`
			Certainty     string `json:"certainty"`
			Note          string `json:"note"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid causality", Status: 400, Code: "CAUSALITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if !uuidPattern.MatchString(p.CauseEventID) || !uuidPattern.MatchString(p.EffectEventID) || p.CauseEventID == p.EffectEventID {
			writeProblem(w, 400, problem{Title: "Invalid event IDs", Status: 400, Code: "CAUSALITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.RelationType = strings.ToUpper(strings.TrimSpace(p.RelationType))
		if p.RelationType == "" {
			p.RelationType = "CAUSAL"
		}
		p.Certainty = strings.ToUpper(strings.TrimSpace(p.Certainty))
		if p.Certainty == "" {
			p.Certainty = "CONFIRMED"
		}
		if (p.RelationType != "CAUSAL" && p.RelationType != "COINCIDENCE") || !validEventCertainties[p.Certainty] {
			writeProblem(w, 400, problem{Title: "Invalid relationType or certainty", Status: 400, Code: "CAUSALITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CAUSALITY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var evCount int
		if db.QueryRowContext(r.Context(), "SELECT count(DISTINCT id) FROM platform.narrative_events WHERE workspace_id = $1 AND id IN ($2,$3)", workspaceID, p.CauseEventID, p.EffectEventID).Scan(&evCount) != nil || evCount != 2 {
			writeProblem(w, 404, problem{Title: "Events not found in workspace", Status: 404, Code: "EVENT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			`INSERT INTO platform.event_causalities (id, workspace_id, cause_event_id, effect_event_id, relation_type, certainty, note, created_by)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at`,
			id, workspaceID, p.CauseEventID, p.EffectEventID, p.RelationType, p.Certainty, strings.TrimSpace(p.Note), subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 409, problem{Title: "Causality conflict", Status: 409, Code: "CAUSALITY_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "causeEventId": p.CauseEventID, "effectEventId": p.EffectEventID,
			"relationType": p.RelationType, "certainty": p.Certainty, "note": strings.TrimSpace(p.Note), "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-145: Listar vínculos causais
	mux.HandleFunc("GET /internal/events/causality", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "CAUSALITY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "CAUSALITY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		eventID := strings.TrimSpace(r.URL.Query().Get("eventId"))
		query := "SELECT id::text, cause_event_id::text, effect_event_id::text, relation_type, certainty, note, created_at FROM platform.event_causalities WHERE workspace_id = $1"
		args := []any{workspaceID}
		if uuidPattern.MatchString(eventID) {
			args = append(args, eventID)
			query += " AND (cause_event_id = $" + strconv.Itoa(len(args)) + " OR effect_event_id = $" + strconv.Itoa(len(args)) + ")"
		}
		rows, err := db.QueryContext(r.Context(), query+" ORDER BY created_at ASC", args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, causeID, effectID, relType, cert, note string
			var createdAt time.Time
			if rows.Scan(&id, &causeID, &effectID, &relType, &cert, &note, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "causeEventId": causeID, "effectEventId": effectID, "relationType": relType,
					"certainty": cert, "note": note, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-146: Refutar evento com evidência sem apagar histórico
	mux.HandleFunc("POST /internal/events/{id}/refute", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		eventID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			EvidenceID string `json:"evidenceId"`
			SourceType string `json:"sourceType"`
			SourceID   string `json:"sourceId"`
			Excerpt    string `json:"excerpt"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(eventID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid refute request", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EVENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var prevCertainty string
		err := db.QueryRowContext(r.Context(), "SELECT certainty FROM platform.narrative_events WHERE id = $1 AND workspace_id = $2", eventID, workspaceID).Scan(&prevCertainty)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Event not found", Status: 404, Code: "EVENT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		evID := strings.TrimSpace(p.EvidenceID)
		if evID == "" && strings.TrimSpace(p.SourceID) != "" {
			evID = newUUID()
			st := strings.ToUpper(strings.TrimSpace(p.SourceType))
			if st == "" {
				st = "EXTERNAL"
			}
			_, err = db.ExecContext(
				r.Context(),
				"INSERT INTO platform.evidences (id, workspace_id, target_type, target_id, source_type, source_id, excerpt, created_by) VALUES ($1,$2,'EVENT',$3,$4,$5,$6,$7)",
				evID, workspaceID, eventID, st, strings.TrimSpace(p.SourceID), strings.TrimSpace(p.Excerpt), subject,
			)
			if err != nil {
				writeProblem(w, 400, problem{Title: "Invalid refuting evidence", Status: 400, Code: "EVIDENCE_REJECTED", CorrelationID: correlationID(r)})
				return
			}
		}
		var version int
		if db.QueryRowContext(r.Context(), "UPDATE platform.narrative_events SET certainty = 'REFUTED', version = version + 1 WHERE id = $1 AND workspace_id = $2 RETURNING version", eventID, workspaceID).Scan(&version) != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{
			"id": eventID, "certainty": "REFUTED", "previousCertainty": prevCertainty, "evidenceId": evID, "version": version,
		})
	})

	// UC-147: Abrir mistério narrativo
	mux.HandleFunc("POST /internal/mysteries", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			ScopeType  string `json:"scopeType"`
			ScopeID    string `json:"scopeId"`
			Title      string `json:"title"`
			Question   string `json:"question"`
			EvidenceID string `json:"evidenceId"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid mystery", Status: 400, Code: "MYSTERY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.ScopeType = strings.ToUpper(strings.TrimSpace(p.ScopeType))
		if p.ScopeType == "" {
			p.ScopeType = "WORKSPACE"
			p.ScopeID = workspaceID
		}
		p.Title = strings.TrimSpace(p.Title)
		p.Question = strings.TrimSpace(p.Question)
		if p.Title == "" || len([]rune(p.Title)) > 200 {
			writeProblem(w, 400, problem{Title: "Invalid mystery title", Status: 400, Code: "MYSTERY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MYSTERY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if !authorizeScope(r.Context(), db, workspaceID, subject, role, p.ScopeType, p.ScopeID, true) {
			writeProblem(w, 403, problem{Title: "Scope forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var evArg any = nil
		if strings.TrimSpace(p.EvidenceID) != "" {
			if !uuidPattern.MatchString(p.EvidenceID) {
				writeProblem(w, 400, problem{Title: "Invalid evidenceId", Status: 400, Code: "MYSTERY_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var evExists bool
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.evidences WHERE id = $1 AND workspace_id = $2)", p.EvidenceID, workspaceID).Scan(&evExists)
			if !evExists {
				writeProblem(w, 404, problem{Title: "Evidence not found", Status: 404, Code: "EVIDENCE_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			evArg = p.EvidenceID
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.mysteries (id, workspace_id, scope_type, scope_id, title, question, initial_evidence_id, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at",
			id, workspaceID, p.ScopeType, p.ScopeID, p.Title, p.Question, evArg, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "scopeType": p.ScopeType, "scopeId": p.ScopeID,
			"title": p.Title, "question": p.Question, "evidenceId": p.EvidenceID, "status": "OPEN",
			"createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-147: Listar mistérios
	mux.HandleFunc("GET /internal/mysteries", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "MYSTERY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MYSTERY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, scope_type, scope_id::text, title, question, status, resolution_note, created_at FROM platform.mysteries WHERE workspace_id = $1 ORDER BY created_at ASC", workspaceID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, st, sid, title, q, status, resNote string
			var createdAt time.Time
			if rows.Scan(&id, &st, &sid, &title, &q, &status, &resNote, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "scopeType": st, "scopeId": sid, "title": title, "question": q,
					"status": status, "resolutionNote": resNote, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-148: Vincular pista a mistério (não resolve automaticamente)
	mux.HandleFunc("POST /internal/mysteries/{id}/clues", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		mysteryID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Title             string `json:"title"`
			Description       string `json:"description"`
			EvidenceID        string `json:"evidenceId"`
			NarrativePosition *int   `json:"narrativePosition"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(mysteryID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid clue", Status: 400, Code: "CLUE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Title = strings.TrimSpace(p.Title)
		if p.Title == "" {
			writeProblem(w, 400, problem{Title: "Invalid clue title", Status: 400, Code: "CLUE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MYSTERY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var mysteryStatus string
		if db.QueryRowContext(r.Context(), "SELECT status FROM platform.mysteries WHERE id = $1 AND workspace_id = $2", mysteryID, workspaceID).Scan(&mysteryStatus) != nil {
			writeProblem(w, 404, problem{Title: "Mystery not found", Status: 404, Code: "MYSTERY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var evArg any = nil
		if strings.TrimSpace(p.EvidenceID) != "" {
			if !uuidPattern.MatchString(p.EvidenceID) {
				writeProblem(w, 400, problem{Title: "Invalid evidenceId", Status: 400, Code: "CLUE_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			evArg = p.EvidenceID
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.mystery_clues (id, workspace_id, mystery_id, title, description, evidence_id, narrative_position, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at",
			id, workspaceID, mysteryID, p.Title, strings.TrimSpace(p.Description), evArg, p.NarrativePosition, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "mysteryId": mysteryID, "title": p.Title, "description": strings.TrimSpace(p.Description),
			"mysteryStatus": mysteryStatus, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-148: Listar pistas de um mistério
	mux.HandleFunc("GET /internal/mysteries/{id}/clues", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		mysteryID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(mysteryID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "MYSTERY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MYSTERY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, title, description, COALESCE(evidence_id::text,''), narrative_position, created_at FROM platform.mystery_clues WHERE workspace_id = $1 AND mystery_id = $2 ORDER BY created_at ASC", workspaceID, mysteryID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, title, desc, evID string
			var narPos sql.NullInt64
			var createdAt time.Time
			if rows.Scan(&id, &title, &desc, &evID, &narPos, &createdAt) == nil {
				item := map[string]any{"id": id, "mysteryId": mysteryID, "title": title, "description": desc, "evidenceId": evID, "createdAt": createdAt.UTC().Format(time.RFC3339)}
				if narPos.Valid {
					item["narrativePosition"] = narPos.Int64
				}
				items = append(items, item)
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-149: Registrar revelação
	mux.HandleFunc("POST /internal/mysteries/{id}/revelations", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		mysteryID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Summary           string   `json:"summary"`
			NarrativePosition int      `json:"narrativePosition"`
			ClueIDs           []string `json:"clueIds"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(mysteryID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid revelation", Status: 400, Code: "REVELATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Summary = strings.TrimSpace(p.Summary)
		if p.Summary == "" || p.NarrativePosition < 1 {
			writeProblem(w, 400, problem{Title: "Invalid revelation fields", Status: 400, Code: "REVELATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MYSTERY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var exists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.mysteries WHERE id = $1 AND workspace_id = $2)", mysteryID, workspaceID).Scan(&exists)
		if !exists {
			writeProblem(w, 404, problem{Title: "Mystery not found", Status: 404, Code: "MYSTERY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if p.ClueIDs == nil {
			p.ClueIDs = []string{}
		}
		cluesJSON, _ := json.Marshal(p.ClueIDs)
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.mystery_revelations (id, workspace_id, mystery_id, summary, narrative_position, clue_ids, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING created_at",
			id, workspaceID, mysteryID, p.Summary, p.NarrativePosition, string(cluesJSON), subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "mysteryId": mysteryID, "summary": p.Summary, "narrativePosition": p.NarrativePosition,
			"clueIds": p.ClueIDs, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-149: Consultar revelações até um ponto narrativo
	mux.HandleFunc("GET /internal/mysteries/{id}/revelations", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		mysteryID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(mysteryID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "MYSTERY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MYSTERY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		query := "SELECT id::text, summary, narrative_position, clue_ids, created_at FROM platform.mystery_revelations WHERE workspace_id = $1 AND mystery_id = $2"
		args := []any{workspaceID, mysteryID}
		if posStr := strings.TrimSpace(r.URL.Query().Get("atNarrativePosition")); posStr != "" {
			if pos, err := strconv.Atoi(posStr); err == nil {
				args = append(args, pos)
				query += " AND narrative_position <= $" + strconv.Itoa(len(args))
			}
		}
		rows, err := db.QueryContext(r.Context(), query+" ORDER BY narrative_position ASC, created_at ASC", args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, summary string
			var pos int
			var cluesRaw []byte
			var createdAt time.Time
			if rows.Scan(&id, &summary, &pos, &cluesRaw, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "mysteryId": mysteryID, "summary": summary, "narrativePosition": pos,
					"clueIds": json.RawMessage(cluesRaw), "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})

	// UC-150: Resolver mistério (mantém pistas e histórico)
	mux.HandleFunc("POST /internal/mysteries/{id}/resolve", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		mysteryID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			ResolutionNote string `json:"resolutionNote"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p)
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(mysteryID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "MYSTERY_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "MYSTERY_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var resolvedAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.mysteries SET status = 'RESOLVED', resolution_note = $3, resolved_at = now() WHERE id = $1 AND workspace_id = $2 RETURNING resolved_at",
			mysteryID, workspaceID, strings.TrimSpace(p.ResolutionNote),
		).Scan(&resolvedAt)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Mystery not found", Status: 404, Code: "MYSTERY_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		var clueCount int
		_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.mystery_clues WHERE workspace_id = $1 AND mystery_id = $2", workspaceID, mysteryID).Scan(&clueCount)
		writeJSON(w, 200, map[string]any{
			"id": mysteryID, "status": "RESOLVED", "resolutionNote": strings.TrimSpace(p.ResolutionNote),
			"clueCount": clueCount, "resolvedAt": resolvedAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-151: Visualizar cronologia (ordem cronológica distinta da ordem narrativa)
	mux.HandleFunc("GET /internal/timeline", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "TIMELINE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "TIMELINE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		workID := strings.TrimSpace(r.URL.Query().Get("workId"))
		baseWhere := "WHERE workspace_id = $1"
		args := []any{workspaceID}
		if uuidPattern.MatchString(workID) {
			args = append(args, workID)
			baseWhere += " AND work_id = $2"
		}
		fetchOrdered := func(orderBy string) []map[string]any {
			rows, err := db.QueryContext(r.Context(), "SELECT id::text, title, category, certainty, narrative_position, chronological_date, chronology_unknown FROM platform.narrative_events "+baseWhere+" ORDER BY "+orderBy, args...)
			out := make([]map[string]any, 0)
			if err != nil {
				return out
			}
			defer rows.Close()
			for rows.Next() {
				var id, title, cat, cert string
				var narPos sql.NullInt64
				var chronDate sql.NullString
				var chronUnknown bool
				if rows.Scan(&id, &title, &cat, &cert, &narPos, &chronDate, &chronUnknown) == nil {
					item := map[string]any{"id": id, "title": title, "category": cat, "certainty": cert, "chronologyUnknown": chronUnknown}
					if narPos.Valid {
						item["narrativePosition"] = narPos.Int64
					} else {
						item["narrativePosition"] = nil
					}
					if chronDate.Valid {
						item["chronologicalDate"] = chronDate.String
					} else {
						item["chronologicalDate"] = nil
					}
					out = append(out, item)
				}
			}
			return out
		}
		writeJSON(w, 200, map[string]any{
			"chronologicalOrder": fetchOrdered("chronology_unknown ASC, chronological_date ASC NULLS LAST, narrative_position ASC NULLS LAST, created_at ASC"),
			"narrativeOrder":     fetchOrdered("narrative_position ASC NULLS LAST, created_at ASC"),
		})
	})
}
