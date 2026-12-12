package http

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
)

type dashboardWork struct {
	ID               string    `json:"id"`
	Title            string    `json:"title"`
	UpdatedAt        time.Time `json:"updatedAt"`
	ChapterCount     int       `json:"chapterCount"`
	IsImported       bool      `json:"isImported"`
	LastSectionID    string    `json:"lastSectionId,omitempty"`
	LastSectionTitle string    `json:"lastSectionTitle,omitempty"`
}

type dashboardActivityDay struct {
	Date  string `json:"date"`
	Words int    `json:"words"`
}

func registerDashboardRoutes(mux *http.ServeMux, db *sql.DB, services *auth.ServiceVerifier) {
	mux.HandleFunc("GET /internal/dashboard/overview", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid dashboard request", Status: 400, Code: "DASHBOARD_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		role, ok := workspaceMemberRole(r.Context(), db, workspaceID, subject)
		if !ok || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Dashboard forbidden", Status: 403, Code: "DASHBOARD_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}

		const visibleWorks = `w.workspace_id=$1 AND w.archived_at IS NULL AND
			(w.restricted=false OR $2=true OR EXISTS (SELECT 1 FROM platform.work_permissions p WHERE p.work_id=w.id AND p.subject=$3))`
		var universes, works, importedWorks, writtenWords, connections int
		if err := db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM platform.workspaces w JOIN platform.workspace_memberships m ON m.workspace_id=w.id WHERE m.subject=$1", subject).Scan(&universes); err != nil {
			writeProblem(w, 503, problem{Title: "Dashboard unavailable", Status: 503, Code: "DASHBOARD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if err := db.QueryRowContext(r.Context(), `SELECT COUNT(*),
			COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM platform.work_import_drafts d WHERE d.workspace_id=w.workspace_id AND d.committed_work_id=w.id AND d.status='COMMITTED'))
			FROM platform.works w WHERE `+visibleWorks, workspaceID, role == rbac.RoleOwner, subject).Scan(&works, &importedWorks); err != nil {
			writeProblem(w, 503, problem{Title: "Dashboard unavailable", Status: 503, Code: "DASHBOARD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if err := db.QueryRowContext(r.Context(), `SELECT COALESCE(SUM(a.word_delta),0)::integer
			FROM platform.manuscript_activity_log a LEFT JOIN platform.works w ON w.id=a.work_id
			WHERE a.workspace_id=$1 AND a.event_type='SAVE' AND ((w.id IS NULL AND a.actor_id=$3) OR (w.id IS NOT NULL AND (`+visibleWorks+`)))`, workspaceID, role == rbac.RoleOwner, subject).Scan(&writtenWords); err != nil {
			writeProblem(w, 503, problem{Title: "Dashboard unavailable", Status: 503, Code: "DASHBOARD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if err := db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM platform.relationships WHERE workspace_id=$1 AND revoked_at IS NULL", workspaceID).Scan(&connections); err != nil {
			writeProblem(w, 503, problem{Title: "Dashboard unavailable", Status: 503, Code: "DASHBOARD_FAILED", CorrelationID: correlationID(r)})
			return
		}

		recentRows, err := db.QueryContext(r.Context(), `SELECT w.id::text,w.title,
			GREATEST(w.updated_at, COALESCE((SELECT MAX(s.updated_at) FROM platform.manuscript_sections s WHERE s.work_id=w.id AND s.archived_at IS NULL), w.updated_at)) AS last_updated_at,
			(SELECT COUNT(*) FROM platform.manuscript_sections s WHERE s.work_id=w.id AND s.section_type='CHAPTER' AND s.archived_at IS NULL),
			EXISTS (SELECT 1 FROM platform.work_import_drafts d WHERE d.workspace_id=w.workspace_id AND d.committed_work_id=w.id AND d.status='COMMITTED'),
			COALESCE((SELECT s.id::text FROM platform.manuscript_sections s WHERE s.work_id=w.id AND s.section_type='CHAPTER' AND s.archived_at IS NULL ORDER BY s.updated_at DESC, s.position ASC LIMIT 1), ''),
			COALESCE((SELECT s.title FROM platform.manuscript_sections s WHERE s.work_id=w.id AND s.section_type='CHAPTER' AND s.archived_at IS NULL ORDER BY s.updated_at DESC, s.position ASC LIMIT 1), '')
			FROM platform.works w WHERE `+visibleWorks+` ORDER BY last_updated_at DESC LIMIT 5`, workspaceID, role == rbac.RoleOwner, subject)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Dashboard unavailable", Status: 503, Code: "DASHBOARD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		recentWorks := make([]dashboardWork, 0, 5)
		for recentRows.Next() {
			var item dashboardWork
			if recentRows.Scan(&item.ID, &item.Title, &item.UpdatedAt, &item.ChapterCount, &item.IsImported, &item.LastSectionID, &item.LastSectionTitle) != nil {
				recentRows.Close()
				writeProblem(w, 503, problem{Title: "Dashboard unavailable", Status: 503, Code: "DASHBOARD_FAILED", CorrelationID: correlationID(r)})
				return
			}
			recentWorks = append(recentWorks, item)
		}
		if err := recentRows.Err(); err != nil {
			recentRows.Close()
			writeProblem(w, 503, problem{Title: "Dashboard unavailable", Status: 503, Code: "DASHBOARD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		recentRows.Close()

		activityRows, err := db.QueryContext(r.Context(), `WITH daily_activity AS (
			SELECT a.happened_at::date AS day, SUM(a.word_delta)::integer AS words
			FROM platform.manuscript_activity_log a LEFT JOIN platform.works w ON w.id=a.work_id
			WHERE a.workspace_id=$1 AND a.event_type='SAVE' AND ((w.id IS NULL AND a.actor_id=$3) OR (w.id IS NOT NULL AND (`+visibleWorks+`)))
			AND a.happened_at::date >= (CURRENT_DATE - EXTRACT(DOW FROM CURRENT_DATE)::int)
			AND a.happened_at::date <= (CURRENT_DATE - EXTRACT(DOW FROM CURRENT_DATE)::int + 6)
			GROUP BY a.happened_at::date
			), days AS (
			SELECT generate_series((CURRENT_DATE - EXTRACT(DOW FROM CURRENT_DATE)::int),(CURRENT_DATE - EXTRACT(DOW FROM CURRENT_DATE)::int + 6),interval '1 day')::date AS day
			)
			SELECT to_char(days.day,'YYYY-MM-DD'),COALESCE(daily_activity.words,0) FROM days LEFT JOIN daily_activity USING(day) ORDER BY days.day`, workspaceID, role == rbac.RoleOwner, subject)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Dashboard unavailable", Status: 503, Code: "DASHBOARD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		activity := make([]dashboardActivityDay, 0, 7)
		for activityRows.Next() {
			var item dashboardActivityDay
			if activityRows.Scan(&item.Date, &item.Words) != nil {
				activityRows.Close()
				writeProblem(w, 503, problem{Title: "Dashboard unavailable", Status: 503, Code: "DASHBOARD_FAILED", CorrelationID: correlationID(r)})
				return
			}
			activity = append(activity, item)
		}
		if err := activityRows.Err(); err != nil {
			activityRows.Close()
			writeProblem(w, 503, problem{Title: "Dashboard unavailable", Status: 503, Code: "DASHBOARD_FAILED", CorrelationID: correlationID(r)})
			return
		}
		activityRows.Close()
		writeJSON(w, http.StatusOK, map[string]any{
			"universes": universes, "works": works, "importedWorks": importedWorks,
			"writtenWords": writtenWords, "connections": connections,
			"recentWorks": recentWorks, "activity": activity,
		})
	})
}
