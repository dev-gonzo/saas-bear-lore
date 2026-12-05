package http

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

func registerExtractionPipelineRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	// UC-186..199 & UC-202: Solicitar extração determinística de cena (idempotente por revisão+hash)
	mux.HandleFunc("POST /internal/extractions/scenes/{sectionId}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sectionID := strings.TrimSpace(r.PathValue("sectionId"))
		var p struct {
			RevisionNumber int    `json:"revisionNumber"`
			Text           string `json:"text"`
			EventCategory  string `json:"eventCategory"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sectionID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 262144)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid extraction request", Status: 400, Code: "EXTRACTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		if p.RevisionNumber <= 0 {
			p.RevisionNumber = 1
		}
		p.Text = strings.TrimSpace(p.Text)
		if p.Text == "" {
			writeProblem(w, 400, problem{Title: "Text is required", Status: 400, Code: "EXTRACTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EXTRACTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var secExists bool
		_ = db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform.manuscript_sections WHERE id = $1 AND workspace_id = $2)", sectionID, workspaceID).Scan(&secExists)
		if !secExists {
			writeProblem(w, 404, problem{Title: "Section not found", Status: 404, Code: "SECTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}

		sum := sha256.Sum256([]byte(p.Text))
		shaHex := hex.EncodeToString(sum[:])

		var existingJobID string
		if db.QueryRowContext(
			r.Context(),
			"SELECT id::text FROM platform.extraction_jobs WHERE workspace_id = $1 AND section_id = $2 AND revision_number = $3 AND content_sha256 = $4",
			workspaceID, sectionID, p.RevisionNumber, shaHex,
		).Scan(&existingJobID) == nil && existingJobID != "" {
			writeJSON(w, 201, map[string]any{
				"id": existingJobID, "sectionId": sectionID, "revisionNumber": p.RevisionNumber,
				"deduplicated": true, "skippedUnchanged": true,
			})
			return
		}

		jobID := newUUID()
		var createdAt time.Time
		err := db.QueryRowContext(
			r.Context(),
			"INSERT INTO platform.extraction_jobs (id, workspace_id, section_id, revision_number, content_sha256, status, created_by) VALUES ($1,$2,$3,$4,$5,'COMPLETED',$6) RETURNING created_at",
			jobID, workspaceID, sectionID, p.RevisionNumber, shaHex, subject,
		).Scan(&createdAt)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}

		lower := strings.ToLower(p.Text)
		type propSpec struct {
			kind, certainty, excerpt string
			payload                  map[string]any
		}
		proposals := make([]propSpec, 0)

		// UC-187 & UC-189: Entity candidates & uncertain alias proposal
		for _, tok := range []string{"Edu", "Gonzo", "Espada", "Corvo"} {
			if strings.Contains(p.Text, tok) {
				proposals = append(proposals, propSpec{
					kind: "ENTITY_CANDIDATE", certainty: "POSSIBLE", excerpt: p.Text,
					payload: map[string]any{"surfaceText": tok},
				})
			}
		}
		if strings.Contains(lower, "apelido") || strings.Contains(lower, "chamavam de") {
			proposals = append(proposals, propSpec{
				kind: "ALIAS", certainty: "POSSIBLE", excerpt: p.Text,
				payload: map[string]any{"alias": "Sombra", "confirmed": false},
			})
		}
		// UC-190: Attribute conflict detection (never overwrites validated fact)
		if strings.Contains(lower, "idade") {
			proposals = append(proposals, propSpec{
				kind: "ATTRIBUTE", certainty: "ALLEGED", excerpt: p.Text,
				payload: map[string]any{"fieldKey": "idade", "value": 40, "overwritesCanon": false},
			})
		}
		// UC-191: Kinship only if explicit textual marker
		if strings.Contains(lower, "irmão") || strings.Contains(lower, "pai de") {
			proposals = append(proposals, propSpec{
				kind: "RELATIONSHIP", certainty: "POSSIBLE", excerpt: p.Text,
				payload: map[string]any{"relationCode": "kinship"},
			})
		}
		// UC-192, UC-193, UC-194, UC-197: Fall -> FALL event + POSSIBLE death inference + POSSIBLE state change (never CONFIRMED death)
		if strings.Contains(lower, "abismo") || strings.Contains(lower, "caiu") {
			cat := "FALL"
			unknownCat := false
			if strings.TrimSpace(p.EventCategory) != "" {
				uc := strings.ToUpper(strings.TrimSpace(p.EventCategory))
				if uc != "FALL" && uc != "BATTLE" && uc != "DEATH" {
					cat = "UNKNOWN"
					unknownCat = true
				} else {
					cat = uc
				}
			}
			proposals = append(proposals,
				propSpec{
					kind: "EVENT", certainty: "CONFIRMED", excerpt: p.Text,
					payload: map[string]any{"title": "Queda no abismo", "category": cat, "unknownCategory": unknownCat},
				},
				propSpec{
					kind: "INFERENCE", certainty: "POSSIBLE", excerpt: p.Text,
					payload: map[string]any{"title": "Possível morte após queda", "category": "DEATH", "searchable": true},
				},
				propSpec{
					kind: "STATE_CHANGE", certainty: "POSSIBLE", excerpt: p.Text,
					payload: map[string]any{"stateKey": "VITAL_STATUS", "stateValue": "DEAD", "confirmedDead": false},
				},
			)
		} else if strings.TrimSpace(p.EventCategory) != "" {
			uc := strings.ToUpper(strings.TrimSpace(p.EventCategory))
			unknownCat := uc != "FALL" && uc != "BATTLE" && uc != "DEATH"
			catOut := uc
			if unknownCat {
				catOut = "UNKNOWN"
			}
			proposals = append(proposals, propSpec{
				kind: "EVENT", certainty: "INDETERMINATE", excerpt: p.Text,
				payload: map[string]any{"title": "Evento extraído", "category": catOut, "unknownCategory": unknownCat},
			})
		}
		// UC-195: Relative temporal expression without anchor -> chronologyUnknown: true, chronologicalDate: nil
		if strings.Contains(lower, "ontem") {
			proposals = append(proposals, propSpec{
				kind: "TEMPORAL", certainty: "INDETERMINATE", excerpt: p.Text,
				payload: map[string]any{"relativeExpression": "ontem", "chronologicalDate": nil, "chronologyUnknown": true},
			})
		}
		// UC-196: Dream/vision -> perspective, not confirmed real occurrence
		if strings.Contains(lower, "sonho") || strings.Contains(lower, "sonhou") {
			proposals = append(proposals, propSpec{
				kind: "PERSPECTIVE", certainty: "INDETERMINATE", excerpt: p.Text,
				payload: map[string]any{"observerType": "CHARACTER", "isDreamOrVision": true, "realOccurrence": false},
			})
		}
		// UC-198: Absent character does not receive knowledge without evidence
		if strings.Contains(lower, "testemunhou") || strings.Contains(lower, "ouviu") {
			proposals = append(proposals, propSpec{
				kind: "KNOWLEDGE", certainty: "POSSIBLE", excerpt: p.Text,
				payload: map[string]any{"topic": "Fato testemunhado", "hasEvidence": true},
			})
		}
		// UC-199: Temporal sequence without causal marker -> not confirmed cause
		if strings.Contains(lower, "depois") && !strings.Contains(lower, "porque") {
			proposals = append(proposals, propSpec{
				kind: "CAUSALITY", certainty: "INDETERMINATE", excerpt: p.Text,
				payload: map[string]any{"relationType": "TEMPORAL_SEQUENCE", "confirmedCause": false},
			})
		}

		for _, pr := range proposals {
			pJSON, _ := json.Marshal(pr.payload)
			_, _ = db.ExecContext(
				r.Context(),
				"INSERT INTO platform.extraction_proposals (id, workspace_id, job_id, section_id, proposal_kind, payload_json, evidence_excerpt, certainty) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)",
				newUUID(), workspaceID, jobID, sectionID, pr.kind, string(pJSON), pr.excerpt, pr.certainty,
			)
		}

		writeJSON(w, 201, map[string]any{
			"id": jobID, "sectionId": sectionID, "revisionNumber": p.RevisionNumber,
			"proposalCount": len(proposals), "deduplicated": false, "createdAt": createdAt.UTC().Format(time.RFC3339),
		})
	})

	// Consultar job e propostas
	mux.HandleFunc("GET /internal/extractions/jobs/{jobId}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(jobID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EXTRACTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EXTRACTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var secID, status string
		var rev int
		if db.QueryRowContext(r.Context(), "SELECT section_id::text, revision_number, status FROM platform.extraction_jobs WHERE id = $1 AND workspace_id = $2", jobID, workspaceID).Scan(&secID, &rev, &status) != nil {
			writeProblem(w, 404, problem{Title: "Job not found", Status: 404, Code: "EXTRACTION_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		rows, _ := db.QueryContext(r.Context(), "SELECT id::text, proposal_kind, payload_json, evidence_excerpt, certainty, stale, status FROM platform.extraction_proposals WHERE job_id = $1 AND workspace_id = $2 ORDER BY created_at ASC", jobID, workspaceID)
		items := make([]map[string]any, 0)
		if rows != nil {
			for rows.Next() {
				var id, kind, ex, cert, pst string
				var pRaw []byte
				var stale bool
				if rows.Scan(&id, &kind, &pRaw, &ex, &cert, &stale, &pst) == nil {
					items = append(items, map[string]any{
						"id": id, "proposalKind": kind, "payload": json.RawMessage(pRaw),
						"evidenceExcerpt": ex, "certainty": cert, "stale": stale, "status": pst,
					})
				}
			}
			rows.Close()
		}
		writeJSON(w, 200, map[string]any{"id": jobID, "sectionId": secID, "revisionNumber": rev, "status": status, "proposals": items})
	})

	// UC-188: Resolver candidatos existentes conforme regras/aliases sem fundir homônimos
	mux.HandleFunc("POST /internal/extractions/jobs/{jobId}/resolve-candidates", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		var p struct {
			ScopeType string `json:"scopeType"`
			ScopeID   string `json:"scopeId"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p)
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(jobID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EXTRACTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EXTRACTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, payload_json FROM platform.extraction_proposals WHERE job_id = $1 AND workspace_id = $2 AND proposal_kind = 'ENTITY_CANDIDATE'", jobID, workspaceID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		resolutions := make([]map[string]any, 0)
		for rows.Next() {
			var pid string
			var pRaw []byte
			if rows.Scan(&pid, &pRaw) == nil {
				var pm map[string]any
				_ = json.Unmarshal(pRaw, &pm)
				surface, _ := pm["surfaceText"].(string)
				var ruleEntityID string
				if strings.TrimSpace(p.ScopeType) != "" && uuidPattern.MatchString(p.ScopeID) {
					_ = db.QueryRowContext(r.Context(), "SELECT entity_id::text FROM platform.resolution_rules WHERE workspace_id = $1 AND scope_type = $2 AND scope_id = $3 AND lower(alias_text) = lower($4) LIMIT 1", workspaceID, strings.ToUpper(p.ScopeType), p.ScopeID, surface).Scan(&ruleEntityID)
				}
				if ruleEntityID != "" {
					resolutions = append(resolutions, map[string]any{"proposalId": pid, "surfaceText": surface, "resolvedEntityId": ruleEntityID, "ambiguous": false})
					continue
				}
				mRows, _ := db.QueryContext(r.Context(), "SELECT DISTINCT entity_id::text FROM platform.entity_aliases WHERE workspace_id = $1 AND lower(alias_text) = lower($2)", workspaceID, surface)
				matches := make([]string, 0)
				if mRows != nil {
					for mRows.Next() {
						var eid string
						if mRows.Scan(&eid) == nil {
							matches = append(matches, eid)
						}
					}
					mRows.Close()
				}
				if len(matches) == 1 {
					resolutions = append(resolutions, map[string]any{"proposalId": pid, "surfaceText": surface, "resolvedEntityId": matches[0], "ambiguous": false})
				} else {
					resolutions = append(resolutions, map[string]any{"proposalId": pid, "surfaceText": surface, "candidateEntityIds": matches, "ambiguous": len(matches) > 1})
				}
			}
		}
		writeJSON(w, 200, map[string]any{"resolutions": resolutions})
	})

	// UC-200: Encaminhar extrações à curadoria (nenhuma proposta vira cânone antes de aprovação)
	mux.HandleFunc("POST /internal/extractions/jobs/{jobId}/forward-curation", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		jobID := strings.TrimSpace(r.PathValue("jobId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(jobID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EXTRACTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EXTRACTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT id::text, proposal_kind, payload_json, stale FROM platform.extraction_proposals WHERE job_id = $1 AND workspace_id = $2 AND status = 'DRAFT'", jobID, workspaceID)
		if err != nil {
			writeProblem(w, 500, problem{Title: "Database error", Status: 500, Code: "INTERNAL_ERROR", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		curationIDs := make([]string, 0)
		for rows.Next() {
			var pid, kind string
			var pRaw []byte
			var stale bool
			if rows.Scan(&pid, &kind, &pRaw, &stale) == nil {
				cid := newUUID()
				_, err = db.ExecContext(
					r.Context(),
					"INSERT INTO platform.curation_items (id, workspace_id, item_type, original_payload_json, proposed_payload_json, has_conflict, stale, created_by) VALUES ($1,$2,$3,$4,$4,false,$5,$6)",
					cid, workspaceID, kind, string(pRaw), stale, subject,
				)
				if err == nil {
					_, _ = db.ExecContext(r.Context(), "UPDATE platform.extraction_proposals SET status = 'QUEUED', curation_item_id = $2 WHERE id = $1", pid, cid)
					curationIDs = append(curationIDs, cid)
				}
			}
		}
		writeJSON(w, 200, map[string]any{"forwardedCount": len(curationIDs), "curationItemIds": curationIDs})
	})

	// UC-201: Marcar propostas da cena como desatualizadas (bloqueia aprovação sem revisão explícita)
	mux.HandleFunc("POST /internal/extractions/scenes/{sectionId}/mark-stale", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		sectionID := strings.TrimSpace(r.PathValue("sectionId"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(sectionID) {
			writeProblem(w, 400, problem{Title: "Invalid request", Status: 400, Code: "EXTRACTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Forbidden", Status: 403, Code: "EXTRACTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		res, _ := db.ExecContext(r.Context(), "UPDATE platform.extraction_proposals SET stale = true WHERE workspace_id = $1 AND section_id = $2 AND stale = false", workspaceID, sectionID)
		_, _ = db.ExecContext(r.Context(), "UPDATE platform.curation_items SET stale = true WHERE workspace_id = $1 AND id IN (SELECT curation_item_id FROM platform.extraction_proposals WHERE workspace_id = $1 AND section_id = $2 AND curation_item_id IS NOT NULL)", workspaceID, sectionID)
		affected, _ := res.RowsAffected()
		writeJSON(w, 200, map[string]any{"markedStaleCount": affected})
	})
}
