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

var validEventCertainties = map[string]bool{
	"CONFIRMED":     true,
	"PROBABLE":      true,
	"POSSIBLE":      true,
	"ALLEGED":       true,
	"SUSPECTED":     true,
	"INDETERMINATE": true,
	"REFUTED":       true,
}

var validApprovalStatuses = map[string]bool{
	"PENDING":  true,
	"APPROVED": true,
	"REJECTED": true,
}

func registerNarrativeEventRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-136: Registrar evento narrativo (não altera status vital de personagens)
	mux.HandleFunc("POST /internal/events", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var p struct {
			WorkID      string `json:"workId"`
			Title       string `json:"title"`
			Category    string `json:"category"`
			Description string `json:"description"`
			Certainty   string `json:"certainty"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid event", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Title = strings.TrimSpace(p.Title)
		p.Category = strings.ToUpper(strings.TrimSpace(p.Category))
		p.Description = strings.TrimSpace(p.Description)
		p.Certainty = strings.ToUpper(strings.TrimSpace(p.Certainty))
		if p.Certainty == "" {
			p.Certainty = "CONFIRMED"
		}
		if p.Title == "" || len([]rune(p.Title)) > 200 || p.Category == "" || len([]rune(p.Category)) > 80 || !validEventCertainties[p.Certainty] {
			writeProblem(w, 400, problem{Title: "Invalid event fields", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EVENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var workArg any = nil
		if strings.TrimSpace(p.WorkID) != "" {
			if !uuidPattern.MatchString(p.WorkID) || !authorizeScope(r.Context(), db, workspaceID, subject, role, "WORK", p.WorkID, true) {
				writeProblem(w, 403, problem{Title: "Work forbidden", Status: 403, Code: "SCOPE_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			workArg = p.WorkID
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			`INSERT INTO platform.narrative_events (id, workspace_id, work_id, title, category, description, certainty, created_by)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at`,
			id, workspaceID, workArg, p.Title, p.Category, p.Description, p.Certainty, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "workId": p.WorkID, "title": p.Title, "category": p.Category,
			"description": p.Description, "certainty": p.Certainty, "approvalStatus": "PENDING", "isInferred": false,
			"chronologyUnknown": true, "version": 1, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-139: Buscar eventos por categoria/certeza/obra (inclui eventos inferidos)
	mux.HandleFunc("GET /internal/events/search", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EVENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		category := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("category")))
		certainty := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("certainty")))
		workID := strings.TrimSpace(r.URL.Query().Get("workId"))
		query := `SELECT id::text, workspace_id::text, COALESCE(work_id::text,''), title, category, description, certainty, approval_status,
			is_inferred, COALESCE(source_event_id::text,''), COALESCE(section_id::text,''), narrative_position, chronological_date, chronology_unknown, version, created_at
			FROM platform.narrative_events WHERE workspace_id = $1`
		args := []any{workspaceID}
		if category != "" {
			args = append(args, category)
			query += " AND category = $" + strconv.Itoa(len(args))
		}
		if certainty != "" {
			args = append(args, certainty)
			query += " AND certainty = $" + strconv.Itoa(len(args))
		}
		if uuidPattern.MatchString(workID) {
			args = append(args, workID)
			query += " AND work_id = $" + strconv.Itoa(len(args))
		}
		query += " ORDER BY narrative_position ASC NULLS LAST, created_at ASC"
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, wsID, wID, title, cat, desc, cert, appStatus, srcEventID, secID string
			var isInferred, chronUnknown bool
			var narPos sql.NullInt64
			var chronDate sql.NullString
			var version int
			var createdAt time.Time
			if rows.Scan(&id, &wsID, &wID, &title, &cat, &desc, &cert, &appStatus, &isInferred, &srcEventID, &secID, &narPos, &chronDate, &chronUnknown, &version, &createdAt) == nil {
				item := map[string]any{
					"id": id, "workspaceId": wsID, "workId": wID, "title": title, "category": cat, "description": desc,
					"certainty": cert, "approvalStatus": appStatus, "isInferred": isInferred, "sourceEventId": srcEventID,
					"sectionId": secID, "chronologyUnknown": chronUnknown, "version": version, "createdAt": createdAt.UTC().Format(time.RFC3339),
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

	// UC-137: Atualizar certeza e/ou aprovação autoral de evento (distintos)
	mux.HandleFunc("PATCH /internal/events/{id}/certainty", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		eventID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Certainty      string `json:"certainty"`
			ApprovalStatus string `json:"approvalStatus"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(eventID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid event certainty update", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || (!rbac.Allows(role, rbac.CapabilityContentWrite) && !rbac.Allows(role, rbac.CapabilityReviewWrite)) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EVENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		p.Certainty = strings.ToUpper(strings.TrimSpace(p.Certainty))
		p.ApprovalStatus = strings.ToUpper(strings.TrimSpace(p.ApprovalStatus))
		if p.Certainty != "" && !validEventCertainties[p.Certainty] {
			writeProblem(w, 400, problem{Title: "Invalid certainty", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if p.ApprovalStatus != "" && !validApprovalStatuses[p.ApprovalStatus] {
			writeProblem(w, 400, problem{Title: "Invalid approvalStatus", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var currentCert, currentApp string
		err := db.QueryRowContext(r.Context(), "SELECT certainty, approval_status FROM platform.narrative_events WHERE id = $1 AND workspace_id = $2", eventID, workspaceID).Scan(&currentCert, &currentApp)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Event not found", Status: 404, Code: "EVENT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		if p.Certainty == "" {
			p.Certainty = currentCert
		}
		if p.ApprovalStatus == "" {
			p.ApprovalStatus = currentApp
		}
		var version int
		err = db.QueryRowContext(
			r.Context(),
			"UPDATE platform.narrative_events SET certainty = $3, approval_status = $4, version = version + 1 WHERE id = $1 AND workspace_id = $2 RETURNING version",
			eventID, workspaceID, p.Certainty, p.ApprovalStatus,
		).Scan(&version)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]any{"id": eventID, "workspaceId": workspaceID, "certainty": p.Certainty, "approvalStatus": p.ApprovalStatus, "version": version})
	})

	// UC-138: Vincular consequência inferida a partir de evento explícito
	mux.HandleFunc("POST /internal/events/{id}/inferences", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sourceEventID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			Title       string `json:"title"`
			Category    string `json:"category"`
			Description string `json:"description"`
			Certainty   string `json:"certainty"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sourceEventID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid inference", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EVENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var workID sql.NullString
		err := db.QueryRowContext(r.Context(), "SELECT work_id::text FROM platform.narrative_events WHERE id = $1 AND workspace_id = $2", sourceEventID, workspaceID).Scan(&workID)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Source event not found", Status: 404, Code: "EVENT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		p.Title = strings.TrimSpace(p.Title)
		p.Category = strings.ToUpper(strings.TrimSpace(p.Category))
		p.Description = strings.TrimSpace(p.Description)
		p.Certainty = strings.ToUpper(strings.TrimSpace(p.Certainty))
		if p.Certainty == "" {
			p.Certainty = "POSSIBLE"
		}
		if p.Title == "" || p.Category == "" || !validEventCertainties[p.Certainty] {
			writeProblem(w, 400, problem{Title: "Invalid inference fields", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		id := newUUID()
		var createdAt time.Time
		var workArg any = nil
		if workID.Valid {
			workArg = workID.String
		}
		err = db.QueryRowContext(
			r.Context(),
			`INSERT INTO platform.narrative_events (id, workspace_id, work_id, title, category, description, certainty, is_inferred, source_event_id, created_by)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,true,$8,$9) RETURNING created_at`,
			id, workspaceID, workArg, p.Title, p.Category, p.Description, p.Certainty, sourceEventID, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "title": p.Title, "category": p.Category,
			"certainty": p.Certainty, "isInferred": true, "sourceEventId": sourceEventID,
			"approvalStatus": "PENDING", "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-140: Definir posição narrativa (não altera chronological_date)
	mux.HandleFunc("PUT /internal/events/{id}/narrative-position", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		eventID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			SectionID         string `json:"sectionId"`
			NarrativePosition int    `json:"narrativePosition"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(eventID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid narrative position", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EVENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var secArg any = nil
		if strings.TrimSpace(p.SectionID) != "" {
			if !uuidPattern.MatchString(p.SectionID) {
				writeProblem(w, 400, problem{Title: "Invalid sectionId", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var exists bool
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.manuscript_sections WHERE id = $1 AND workspace_id = $2)", p.SectionID, workspaceID).Scan(&exists)
			if !exists {
				writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			secArg = p.SectionID
		}
		var chronDate sql.NullString
		var chronUnknown bool
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.narrative_events SET section_id = $3, narrative_position = $4, version = version + 1 WHERE id = $1 AND workspace_id = $2 RETURNING chronological_date, chronology_unknown",
			eventID, workspaceID, secArg, p.NarrativePosition,
		).Scan(&chronDate, &chronUnknown)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Event not found", Status: 404, Code: "EVENT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		var cd any = nil
		if chronDate.Valid {
			cd = chronDate.String
		}
		writeJSON(w, 200, map[string]any{
			"id": eventID, "sectionId": p.SectionID, "narrativePosition": p.NarrativePosition,
			"chronologicalDate": cd, "chronologyUnknown": chronUnknown,
		})
	})

	// UC-141: Definir cronologia (suporta unknown: true com date null)
	mux.HandleFunc("PUT /internal/events/{id}/chronology", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		eventID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			ChronologicalDate *string `json:"chronologicalDate"`
			Unknown           bool    `json:"unknown"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(eventID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid chronology", Status: 400, Code: "EVENT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EVENT_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var dateArg any = nil
		if !p.Unknown && p.ChronologicalDate != nil && strings.TrimSpace(*p.ChronologicalDate) != "" {
			dateArg = strings.TrimSpace(*p.ChronologicalDate)
		}
		if p.Unknown {
			dateArg = nil
		}
		var narPos sql.NullInt64
		err := db.QueryRowContext(
			r.Context(),
			"UPDATE platform.narrative_events SET chronological_date = $3, chronology_unknown = $4, version = version + 1 WHERE id = $1 AND workspace_id = $2 RETURNING narrative_position",
			eventID, workspaceID, dateArg, p.Unknown,
		).Scan(&narPos)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Event not found", Status: 404, Code: "EVENT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		var np any = nil
		if narPos.Valid {
			np = narPos.Int64
		}
		writeJSON(w, 200, map[string]any{
			"id": eventID, "chronologicalDate": dateArg, "unknown": p.Unknown, "narrativePosition": np,
		})
	})

	// UC-142: Registrar perspectiva de observador sem alterar certeza canônica do evento
	mux.HandleFunc("POST /internal/events/{id}/perspectives", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		eventID := strings.TrimSpace(r.PathValue("id"))
		var p struct {
			ObserverType      string `json:"observerType"`
			ObserverEntityID  string `json:"observerEntityId"`
			BelievedCertainty string `json:"believedCertainty"`
			Note              string `json:"note"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(eventID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid perspective", Status: 400, Code: "PERSPECTIVE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.ObserverType = strings.ToUpper(strings.TrimSpace(p.ObserverType))
		p.ObserverEntityID = strings.TrimSpace(p.ObserverEntityID)
		p.BelievedCertainty = strings.ToUpper(strings.TrimSpace(p.BelievedCertainty))
		p.Note = strings.TrimSpace(p.Note)
		if (p.ObserverType != "CHARACTER" && p.ObserverType != "READER" && p.ObserverType != "AUTHOR") || !validEventCertainties[p.BelievedCertainty] {
			writeProblem(w, 400, problem{Title: "Invalid perspective fields", Status: 400, Code: "PERSPECTIVE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PERSPECTIVE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var canonicalCertainty string
		if db.QueryRowContext(r.Context(), "SELECT certainty FROM platform.narrative_events WHERE id = $1 AND workspace_id = $2", eventID, workspaceID).Scan(&canonicalCertainty) != nil {
			writeProblem(w, 404, problem{Title: "Event not found", Status: 404, Code: "EVENT_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		var obsEntityArg any = nil
		if p.ObserverEntityID != "" {
			if !uuidPattern.MatchString(p.ObserverEntityID) {
				writeProblem(w, 400, problem{Title: "Invalid observerEntityId", Status: 400, Code: "PERSPECTIVE_REJECTED", CorrelationID: correlationID(r)})
				return
			}
			var exists bool
			_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.entities WHERE id = $1 AND workspace_id = $2)", p.ObserverEntityID, workspaceID).Scan(&exists)
			if !exists {
				writeProblem(w, 404, problem{Title: "Observer entity not found", Status: 404, Code: "ENTITY_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			obsEntityArg = p.ObserverEntityID
		}
		id := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			`INSERT INTO platform.narrative_event_perspectives (id, workspace_id, event_id, observer_type, observer_entity_id, believed_certainty, note, created_by)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at`,
			id, workspaceID, eventID, p.ObserverType, obsEntityArg, p.BelievedCertainty, p.Note, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, map[string]any{
			"id": id, "workspaceId": workspaceID, "eventId": eventID,
			"observerType": p.ObserverType, "observerEntityId": p.ObserverEntityID,
			"believedCertainty": p.BelievedCertainty, "canonicalCertainty": canonicalCertainty,
			"note": p.Note, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// UC-142: Listar perspectivas de um evento
	mux.HandleFunc("GET /internal/events/{id}/perspectives", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		eventID := strings.TrimSpace(r.PathValue("id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(eventID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "PERSPECTIVE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "PERSPECTIVE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(
			r.Context(),
			"SELECT id::text, workspace_id::text, event_id::text, observer_type, COALESCE(observer_entity_id::text,''), believed_certainty, note, created_at FROM platform.narrative_event_perspectives WHERE event_id = $1 AND workspace_id = $2 ORDER BY created_at ASC",
			eventID, workspaceID,
		)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, wsID, evID, obsType, obsEntityID, believed, note string
			var createdAt time.Time
			if rows.Scan(&id, &wsID, &evID, &obsType, &obsEntityID, &believed, &note, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "workspaceId": wsID, "eventId": evID, "observerType": obsType,
					"observerEntityId": obsEntityID, "believedCertainty": believed, "note": note, "createdAt": createdAt.UTC().Format(time.RFC3339),
				})
			}
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})
}
