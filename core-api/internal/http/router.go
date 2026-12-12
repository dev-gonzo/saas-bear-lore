package http

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/rbac"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/tenant"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
var emailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

type healthStatus struct {
	Status    string            `json:"status"`
	Service   string            `json:"service"`
	Timestamp time.Time         `json:"timestamp"`
	Version   string            `json:"version,omitempty"`
	Checks    map[string]string `json:"checks,omitempty"`
}
type problem struct {
	Type          string `json:"type"`
	Title         string `json:"title"`
	Status        int    `json:"status"`
	Code          string `json:"code"`
	CorrelationID string `json:"correlationId"`
}

func NewRouter(logger *slog.Logger, db *sql.DB, serviceName, version string, services *auth.ServiceVerifier, systemKey *auth.SystemKeyVerifier) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", healthHandler(serviceName, version, nil))
	mux.HandleFunc("GET /health/ready", healthHandler(serviceName, version, db))
	mux.HandleFunc("GET /internal/workspaces", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		if subject == "" {
			http.Error(w, "forbidden", 403)
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT w.id::text,w.name,m.role,w.version FROM platform.workspaces w JOIN platform.workspace_memberships m ON m.workspace_id=w.id WHERE m.subject=$1 ORDER BY w.created_at", subject)
		if err != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, name, role string
			var version int
			if err := rows.Scan(&id, &name, &role, &version); err != nil {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			items = append(items, map[string]any{"id": id, "name": name, "role": role, "version": version})
		}
		if err := rows.Err(); err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})
	mux.HandleFunc("PUT /internal/session/workspace", func(w http.ResponseWriter, r *http.Request) {
		if err := services.Verify(r.Context(), r.Header.Get("Authorization")); err != nil {
			writeProblem(w, http.StatusUnauthorized, problem{Title: "Unauthorized", Status: http.StatusUnauthorized, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		var payload struct {
			WorkspaceID string `json:"workspaceId"`
		}
		if subject == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&payload) != nil || !uuidPattern.MatchString(payload.WorkspaceID) {
			writeProblem(w, http.StatusBadRequest, problem{Title: "Invalid workspace selection", Status: http.StatusBadRequest, Code: "WORKSPACE_SELECTION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var workspace struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Role    string `json:"role"`
			Version int    `json:"version"`
		}
		err := db.QueryRowContext(r.Context(), "SELECT w.id::text, w.name, m.role, w.version FROM platform.workspaces w JOIN platform.workspace_memberships m ON m.workspace_id = w.id WHERE m.subject = $1 AND w.id = $2", subject, payload.WorkspaceID).Scan(&workspace.ID, &workspace.Name, &workspace.Role, &workspace.Version)
		if err == sql.ErrNoRows {
			writeProblem(w, http.StatusForbidden, problem{Title: "Workspace unavailable", Status: http.StatusForbidden, Code: "WORKSPACE_SELECTION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: http.StatusServiceUnavailable, Code: "WORKSPACE_SELECTION_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, http.StatusOK, workspace)
	})
	mux.HandleFunc("PATCH /internal/workspaces/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := services.Verify(r.Context(), r.Header.Get("Authorization")); err != nil {
			writeProblem(w, http.StatusUnauthorized, problem{Title: "Unauthorized", Status: http.StatusUnauthorized, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), r.PathValue("id")
		var payload struct {
			Name            string `json:"name"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload) != nil {
			writeProblem(w, http.StatusBadRequest, problem{Title: "Invalid workspace rename", Status: http.StatusBadRequest, Code: "WORKSPACE_RENAME_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		payload.Name = strings.TrimSpace(payload.Name)
		if len([]rune(payload.Name)) == 0 || len([]rune(payload.Name)) > 120 || payload.ExpectedVersion < 1 {
			writeProblem(w, http.StatusBadRequest, problem{Title: "Invalid workspace rename", Status: http.StatusBadRequest, Code: "WORKSPACE_RENAME_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var workspace struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Role    string `json:"role"`
			Version int    `json:"version"`
		}
		err := db.QueryRowContext(r.Context(), "UPDATE platform.workspaces w SET name = $1, version = w.version + 1 FROM platform.workspace_memberships m WHERE w.id = $2 AND m.workspace_id = w.id AND m.subject = $3 AND m.role = $4 AND w.version = $5 RETURNING w.id::text, w.name, m.role, w.version", payload.Name, workspaceID, subject, rbac.RoleOwner, payload.ExpectedVersion).Scan(&workspace.ID, &workspace.Name, &workspace.Role, &workspace.Version)
		if err == nil {
			writeJSON(w, http.StatusOK, workspace)
			return
		}
		if err != sql.ErrNoRows {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: http.StatusServiceUnavailable, Code: "WORKSPACE_RENAME_FAILED", CorrelationID: correlationID(r)})
			return
		}
		var currentVersion int
		var role string
		err = db.QueryRowContext(r.Context(), "SELECT w.version, m.role FROM platform.workspaces w JOIN platform.workspace_memberships m ON m.workspace_id = w.id WHERE w.id = $1 AND m.subject = $2", workspaceID, subject).Scan(&currentVersion, &role)
		if err == sql.ErrNoRows {
			writeProblem(w, http.StatusForbidden, problem{Title: "Workspace unavailable", Status: http.StatusForbidden, Code: "WORKSPACE_RENAME_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: http.StatusServiceUnavailable, Code: "WORKSPACE_RENAME_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if !rbac.Allows(role, rbac.CapabilityWorkspaceRename) {
			writeProblem(w, http.StatusForbidden, problem{Title: "Workspace rename forbidden", Status: http.StatusForbidden, Code: "WORKSPACE_RENAME_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		writeProblem(w, http.StatusConflict, problem{Title: "Workspace changed", Status: http.StatusConflict, Code: "WORKSPACE_VERSION_CONFLICT", CorrelationID: correlationID(r)})
	})
	mux.HandleFunc("POST /internal/workspaces/{id}/invitations", func(w http.ResponseWriter, r *http.Request) {
		if err := services.Verify(r.Context(), r.Header.Get("Authorization")); err != nil {
			writeProblem(w, http.StatusUnauthorized, problem{Title: "Unauthorized", Status: http.StatusUnauthorized, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), r.PathValue("id")
		var payload struct {
			Email string `json:"email"`
			Role  string `json:"role"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload) != nil {
			writeProblem(w, http.StatusBadRequest, problem{Title: "Invalid invitation", Status: http.StatusBadRequest, Code: "INVITATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		payload.Email, payload.Role = strings.ToLower(strings.TrimSpace(payload.Email)), strings.TrimSpace(payload.Role)
		if !emailPattern.MatchString(payload.Email) || (payload.Role != rbac.RoleEditor && payload.Role != rbac.RoleReviewer && payload.Role != rbac.RoleViewer) {
			writeProblem(w, http.StatusBadRequest, problem{Title: "Invalid invitation", Status: http.StatusBadRequest, Code: "INVITATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var issuerRole string
		err := db.QueryRowContext(r.Context(), "SELECT role FROM platform.workspace_memberships WHERE workspace_id = $1 AND subject = $2", workspaceID, subject).Scan(&issuerRole)
		if err == sql.ErrNoRows || !rbac.Allows(issuerRole, rbac.CapabilityMembersManage) {
			writeProblem(w, http.StatusForbidden, problem{Title: "Invitation forbidden", Status: http.StatusForbidden, Code: "INVITATION_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: http.StatusServiceUnavailable, Code: "INVITATION_FAILED", CorrelationID: correlationID(r)})
			return
		}
		token := invitationToken()
		hash := sha256.Sum256([]byte(token))
		expiresAt := time.Now().UTC().Add(7 * 24 * time.Hour)
		var invitationID string
		err = db.QueryRowContext(r.Context(), "INSERT INTO platform.workspace_invitations (id, workspace_id, invitee_email, role, token_hash, expires_at, created_by_subject) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id::text", newUUID(), workspaceID, payload.Email, payload.Role, hash[:], expiresAt, subject).Scan(&invitationID)
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: http.StatusServiceUnavailable, Code: "INVITATION_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": invitationID, "email": payload.Email, "role": payload.Role, "token": token, "expiresAt": expiresAt.Format(time.RFC3339)})
	})
	mux.HandleFunc("POST /internal/invitations/{token}/accept", func(w http.ResponseWriter, r *http.Request) {
		if err := services.Verify(r.Context(), r.Header.Get("Authorization")); err != nil {
			writeProblem(w, http.StatusUnauthorized, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, email, token := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.ToLower(strings.TrimSpace(r.Header.Get("X-Bear-Lore-Email"))), r.PathValue("token")
		if subject == "" || !emailPattern.MatchString(email) || len(token) != 64 {
			writeProblem(w, http.StatusBadRequest, problem{Title: "Invalid invitation", Status: 400, Code: "INVITATION_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		hash := sha256.Sum256([]byte(token))
		var workspaceID, role string
		err := db.QueryRowContext(r.Context(), "UPDATE platform.workspace_invitations SET accepted_at = now() WHERE token_hash = $1 AND invitee_email = $2 AND accepted_at IS NULL AND expires_at > now() RETURNING workspace_id::text, role", hash[:], email).Scan(&workspaceID, &role)
		if err == sql.ErrNoRows {
			writeProblem(w, http.StatusForbidden, problem{Title: "Invitation unavailable", Status: 403, Code: "INVITATION_UNAVAILABLE", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: 503, Code: "INVITATION_ACCEPT_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if _, err = db.ExecContext(r.Context(), "INSERT INTO platform.workspace_memberships (workspace_id, subject, role) VALUES ($1, $2, $3) ON CONFLICT (workspace_id, subject) DO NOTHING", workspaceID, subject, role); err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: 503, Code: "INVITATION_ACCEPT_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"workspaceId": workspaceID, "role": role})
	})
	mux.HandleFunc("GET /internal/workspaces/{id}/members", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), r.PathValue("id")
		var role string
		err := db.QueryRowContext(r.Context(), "SELECT role FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, subject).Scan(&role)
		if err != nil || !rbac.Allows(role, rbac.CapabilityMembersManage) {
			writeProblem(w, http.StatusForbidden, problem{Title: "Members forbidden", Status: 403, Code: "MEMBERS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT subject, role FROM platform.workspace_memberships WHERE workspace_id=$1 ORDER BY created_at", workspaceID)
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: 503, Code: "MEMBERS_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]string, 0)
		for rows.Next() {
			var memberSubject, memberRole string
			if rows.Scan(&memberSubject, &memberRole) != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "MEMBERS_FAILED", CorrelationID: correlationID(r)})
				return
			}
			items = append(items, map[string]string{"subject": memberSubject, "role": memberRole})
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})
	mux.HandleFunc("PATCH /internal/workspaces/{id}/members/{subject}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		issuer, workspaceID, member := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), r.PathValue("id"), strings.TrimSpace(r.PathValue("subject"))
		var payload struct {
			Role string `json:"role"`
		}
		if issuer == "" || member == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&payload) != nil || (payload.Role != rbac.RoleOwner && payload.Role != rbac.RoleEditor && payload.Role != rbac.RoleReviewer && payload.Role != rbac.RoleViewer) {
			writeProblem(w, 400, problem{Title: "Invalid member role", Status: 400, Code: "MEMBER_ROLE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var issuerRole, priorRole string
		err := db.QueryRowContext(r.Context(), "SELECT role FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, issuer).Scan(&issuerRole)
		if err != nil || !rbac.Allows(issuerRole, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Members forbidden", Status: 403, Code: "MEMBERS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		err = db.QueryRowContext(r.Context(), "SELECT role FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, member).Scan(&priorRole)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Member not found", Status: 404, Code: "MEMBER_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "MEMBER_ROLE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if priorRole == rbac.RoleOwner && payload.Role != rbac.RoleOwner {
			var owners int
			if db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.workspace_memberships WHERE workspace_id=$1 AND role='OWNER'", workspaceID).Scan(&owners) != nil || owners < 2 {
				writeProblem(w, 409, problem{Title: "Last owner", Status: 409, Code: "LAST_OWNER", CorrelationID: correlationID(r)})
				return
			}
		}
		if _, err = db.ExecContext(r.Context(), "UPDATE platform.workspace_memberships SET role=$1 WHERE workspace_id=$2 AND subject=$3", payload.Role, workspaceID, member); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "MEMBER_ROLE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, map[string]string{"subject": member, "role": payload.Role})
	})
	mux.HandleFunc("DELETE /internal/workspaces/{id}/members/{subject}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		issuer, workspaceID, member := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), r.PathValue("id"), strings.TrimSpace(r.PathValue("subject"))
		var issuerRole, memberRole string
		if err := db.QueryRowContext(r.Context(), "SELECT role FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, issuer).Scan(&issuerRole); err != nil || !rbac.Allows(issuerRole, rbac.CapabilityMembersManage) {
			writeProblem(w, 403, problem{Title: "Members forbidden", Status: 403, Code: "MEMBERS_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		err := db.QueryRowContext(r.Context(), "SELECT role FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, member).Scan(&memberRole)
		if err == sql.ErrNoRows {
			writeProblem(w, 404, problem{Title: "Member not found", Status: 404, Code: "MEMBER_NOT_FOUND", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "MEMBER_REVOKE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		if memberRole == rbac.RoleOwner {
			var owners int
			_ = db.QueryRowContext(r.Context(), "SELECT count(*) FROM platform.workspace_memberships WHERE workspace_id=$1 AND role='OWNER'", workspaceID).Scan(&owners)
			if owners < 2 {
				writeProblem(w, 409, problem{Title: "Last owner", Status: 409, Code: "LAST_OWNER", CorrelationID: correlationID(r)})
				return
			}
		}
		if _, err := db.ExecContext(r.Context(), "DELETE FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, member); err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "MEMBER_REVOKE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /internal/workspaces/personal", func(w http.ResponseWriter, r *http.Request) {
		if err := services.Verify(r.Context(), r.Header.Get("Authorization")); err != nil {
			writeProblem(w, http.StatusUnauthorized, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		var payload struct {
			Name string `json:"name"`
		}
		subject := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject"))
		payload.Name = strings.TrimSpace(payload.Name)
		if subject == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload) != nil || len([]rune(strings.TrimSpace(payload.Name))) == 0 || len([]rune(strings.TrimSpace(payload.Name))) > 120 {
			writeProblem(w, http.StatusBadRequest, problem{Title: "Invalid workspace", Status: 400, Code: "WORKSPACE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		name := strings.TrimSpace(payload.Name)
		id, created, err := createPersonalWorkspace(r.Context(), db, subject, name)
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: 503, Code: "WORKSPACE_CREATION_FAILED", CorrelationID: correlationID(r)})
			return
		}
		var workspace struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Role    string `json:"role"`
			Version int    `json:"version"`
			Created bool   `json:"created"`
		}
		workspace.Created = created
		if err := db.QueryRowContext(r.Context(), "SELECT w.id::text, w.name, m.role, w.version FROM platform.workspaces w JOIN platform.workspace_memberships m ON m.workspace_id = w.id WHERE w.id = $1 AND m.subject = $2", id, subject).Scan(&workspace.ID, &workspace.Name, &workspace.Role, &workspace.Version); err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: 503, Code: "WORKSPACE_CREATION_FAILED", CorrelationID: correlationID(r)})
			return
		}
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		writeJSON(w, status, workspace)
	})
	mux.HandleFunc("POST /internal/universes", func(w http.ResponseWriter, r *http.Request) {
		if err := services.Verify(r.Context(), r.Header.Get("Authorization")); err != nil {
			writeProblem(w, 401, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		var payload struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&payload) != nil {
			writeProblem(w, 400, problem{Title: "Invalid universe", Status: 400, Code: "UNIVERSE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		payload.Name, payload.Description = strings.TrimSpace(payload.Name), strings.TrimSpace(payload.Description)
		if len([]rune(payload.Name)) == 0 || len([]rune(payload.Name)) > 120 || len([]rune(payload.Description)) > 4000 {
			writeProblem(w, 400, problem{Title: "Invalid universe", Status: 400, Code: "UNIVERSE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var role string
		err := db.QueryRowContext(r.Context(), "SELECT role FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, subject).Scan(&role)
		if err == sql.ErrNoRows || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Universe forbidden", Status: 403, Code: "UNIVERSE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "UNIVERSE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		var universe struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Version     int    `json:"version"`
			WorkspaceID string `json:"workspaceId"`
		}
		universe.WorkspaceID = workspaceID
		err = db.QueryRowContext(r.Context(), "INSERT INTO platform.universes (id,workspace_id,name,description) VALUES ($1,$2,$3,$4) RETURNING id::text,name,description,version", newUUID(), workspaceID, payload.Name, payload.Description).Scan(&universe.ID, &universe.Name, &universe.Description, &universe.Version)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "UNIVERSE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 201, universe)
	})
	mux.HandleFunc("GET /internal/universes", func(w http.ResponseWriter, r *http.Request) {
		if err := services.Verify(r.Context(), r.Header.Get("Authorization")); err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id"))
		if subject == "" || !uuidPattern.MatchString(workspaceID) {
			writeProblem(w, 400, problem{Title: "Invalid universe list", Status: 400, Code: "UNIVERSE_LIST_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		limit, offset := 20, 0
		if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 100 {
			limit = v
		}
		if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v >= 0 {
			offset = v
		}
		var role string
		err := db.QueryRowContext(r.Context(), "SELECT role FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, subject).Scan(&role)
		if err == sql.ErrNoRows || !rbac.Allows(role, rbac.CapabilityContentRead) {
			writeProblem(w, 403, problem{Title: "Universe list forbidden", Status: 403, Code: "UNIVERSE_LIST_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "UNIVERSE_LIST_FAILED", CorrelationID: correlationID(r)})
			return
		}
		includeArchived := r.URL.Query().Get("includeArchived") == "true"
		query := "SELECT id::text,name,description,version,archived_at FROM platform.universes WHERE workspace_id=$1 AND archived_at IS NULL ORDER BY created_at DESC LIMIT $2 OFFSET $3"
		if includeArchived {
			query = "SELECT id::text,name,description,version,archived_at FROM platform.universes WHERE workspace_id=$1 ORDER BY created_at DESC LIMIT $2 OFFSET $3"
		}
		rows, err := db.QueryContext(r.Context(), query, workspaceID, limit, offset)
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "UNIVERSE_LIST_FAILED", CorrelationID: correlationID(r)})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, name, description string
			var version int
			var archivedAt sql.NullTime
			if rows.Scan(&id, &name, &description, &version, &archivedAt) != nil {
				writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "UNIVERSE_LIST_FAILED", CorrelationID: correlationID(r)})
				return
			}
			item := map[string]any{"id": id, "workspaceId": workspaceID, "name": name, "description": description, "version": version}
			if archivedAt.Valid {
				item["archivedAt"] = archivedAt.Time.UTC().Format(time.RFC3339)
			}
			items = append(items, item)
		}
		writeJSON(w, 200, map[string]any{"items": items, "limit": limit, "offset": offset})
	})
	mux.HandleFunc("PATCH /internal/universes/{id}", func(w http.ResponseWriter, r *http.Request) {
		if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
		var p struct {
			Name            string `json:"name"`
			Description     string `json:"description"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if subject == "" || !uuidPattern.MatchString(workspaceID) || !uuidPattern.MatchString(id) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&p) != nil {
			writeProblem(w, 400, problem{Title: "Invalid universe", Status: 400, Code: "UNIVERSE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		p.Name, p.Description = strings.TrimSpace(p.Name), strings.TrimSpace(p.Description)
		if p.Name == "" || len([]rune(p.Name)) > 120 || len([]rune(p.Description)) > 4000 || p.ExpectedVersion < 1 {
			writeProblem(w, 400, problem{Title: "Invalid universe", Status: 400, Code: "UNIVERSE_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		var role string
		err := db.QueryRowContext(r.Context(), "SELECT role FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, subject).Scan(&role)
		if err != nil || !rbac.Allows(role, rbac.CapabilityContentWrite) {
			writeProblem(w, 403, problem{Title: "Universe forbidden", Status: 403, Code: "UNIVERSE_FORBIDDEN", CorrelationID: correlationID(r)})
			return
		}
		var out struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Version     int    `json:"version"`
			WorkspaceID string `json:"workspaceId"`
		}
		out.WorkspaceID = workspaceID
		err = db.QueryRowContext(r.Context(), "UPDATE platform.universes SET name=$1,description=$2,version=version+1,updated_at=now() WHERE id=$3 AND workspace_id=$4 AND archived_at IS NULL AND version=$5 RETURNING id::text,name,description,version", p.Name, p.Description, id, workspaceID, p.ExpectedVersion).Scan(&out.ID, &out.Name, &out.Description, &out.Version)
		if err == sql.ErrNoRows {
			writeProblem(w, 409, problem{Title: "Universe changed", Status: 409, Code: "UNIVERSE_VERSION_CONFLICT", CorrelationID: correlationID(r)})
			return
		}
		if err != nil {
			writeProblem(w, 503, problem{Title: "Service unavailable", Status: 503, Code: "UNIVERSE_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, 200, out)
	})
	for _, action := range []struct {
		path    string
		archive bool
	}{{"POST /internal/universes/{id}/archive", true}, {"POST /internal/universes/{id}/restore", false}} {
		a := action
		mux.HandleFunc(a.path, func(w http.ResponseWriter, r *http.Request) {
			if services.Verify(r.Context(), r.Header.Get("Authorization")) != nil {
				http.Error(w, "unauthorized", 401)
				return
			}
			subject, workspaceID, id := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Workspace-Id")), r.PathValue("id")
			var role string
			err := db.QueryRowContext(r.Context(), "SELECT role FROM platform.workspace_memberships WHERE workspace_id=$1 AND subject=$2", workspaceID, subject).Scan(&role)
			if err != nil || !rbac.Allows(role, rbac.CapabilityContentWrite) {
				writeProblem(w, 403, problem{Title: "Universe forbidden", Status: 403, Code: "UNIVERSE_FORBIDDEN", CorrelationID: correlationID(r)})
				return
			}
			q := "UPDATE platform.universes SET archived_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND archived_at IS NULL"
			if !a.archive {
				q = "UPDATE platform.universes SET archived_at=NULL,version=version+1,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND archived_at IS NOT NULL"
			}
			res, err := db.ExecContext(r.Context(), q, id, workspaceID)
			n, _ := res.RowsAffected()
			if err != nil || n != 1 {
				writeProblem(w, 404, problem{Title: "Universe unavailable", Status: 404, Code: "UNIVERSE_NOT_FOUND", CorrelationID: correlationID(r)})
				return
			}
			w.WriteHeader(204)
		})
	}
	mux.HandleFunc("GET /internal/technical/context", func(w http.ResponseWriter, r *http.Request) {
		if err := services.Verify(r.Context(), r.Header.Get("Authorization")); err != nil {
			writeProblem(w, http.StatusUnauthorized, problem{Type: "about:blank", Title: "Unauthorized", Status: http.StatusUnauthorized, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		subject, tenant := strings.TrimSpace(r.Header.Get("X-Bear-Lore-Subject")), strings.TrimSpace(r.Header.Get("X-Bear-Lore-Tenant-Id"))
		if subject == "" || !uuidPattern.MatchString(tenant) {
			writeProblem(w, http.StatusForbidden, problem{Type: "about:blank", Title: "Forbidden", Status: http.StatusForbidden, Code: "CONTEXT_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"subject": subject, "tenantId": tenant, "status": "authorized"})
	})
	mux.HandleFunc("POST /internal/technical/jobs/callback", func(w http.ResponseWriter, r *http.Request) {
		if err := services.Verify(r.Context(), r.Header.Get("Authorization")); err != nil {
			writeProblem(w, http.StatusUnauthorized, problem{Title: "Unauthorized", Status: 401, Code: "UNAUTHORIZED", CorrelationID: correlationID(r)})
			return
		}
		var payload struct {
			TenantID       string `json:"tenantId"`
			IdempotencyKey string `json:"idempotencyKey"`
			TaskID         string `json:"taskId"`
			Status         string `json:"status"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&payload) != nil || !uuidPattern.MatchString(payload.TenantID) || len(payload.IdempotencyKey) < 16 || payload.TaskID == "" || (payload.Status != "succeeded" && payload.Status != "failed") {
			writeProblem(w, http.StatusBadRequest, problem{Title: "Invalid callback", Status: 400, Code: "CALLBACK_REJECTED", CorrelationID: correlationID(r)})
			return
		}
		inserted := false
		err := tenant.WithTransaction(r.Context(), db, payload.TenantID, func(tx *sql.Tx) error {
			result, err := tx.ExecContext(r.Context(), "INSERT INTO platform.technical_jobs (tenant_id,idempotency_key,task_id,status) VALUES ($1,$2,$3,$4) ON CONFLICT (tenant_id,idempotency_key) DO NOTHING", payload.TenantID, payload.IdempotencyKey, payload.TaskID, payload.Status)
			if err == nil {
				rows, _ := result.RowsAffected()
				inserted = rows == 1
			}
			return err
		})
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Title: "Service unavailable", Status: 503, Code: "CALLBACK_FAILED", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "accepted", "duplicate": !inserted})
	})
	registerWorkRoutes(mux, db, services)
	registerDashboardRoutes(mux, db, services)
	registerArtifactRoutes(mux, db, services)
	registerArtifactLifecycleRoutes(mux, db, services)
	registerManuscriptRoutes(mux, db, services)
	registerLayoutRoutes(mux, db, services)
	registerReviewRoutes(mux, db, services)
	registerContextualizationRoutes(mux, db, services, systemKey)
	registerAuthorContentRoutes(mux, db, services)
	registerManuscriptRevisionRoutes(mux, db, services)
	registerManuscriptIORoutes(mux, db, services)
	registerCatalogRoutes(mux, db, services)
	registerEntityKnowledgeRoutes(mux, db, services)
	registerCurationRelationshipRoutes(mux, db, services)
	registerNarrativeEventRoutes(mux, db, services)
	registerNarrativeStateMysteryRoutes(mux, db, services)
	registerResearchIndexingRoutes(mux, db, services)
	registerRAGSearchRoutes(mux, db, services)
	registerAIGovernanceRoutes(mux, db, services)
	registerExtractionPipelineRoutes(mux, db, services)
	registerContinuityGraphRoutes(mux, db, services)
	registerPlanningBoardsMapsRoutes(mux, db, services)
	registerArcsAndGoalsRoutes(mux, db, services)
	registerEditorialReviewRoutes(mux, db, services)
	registerReportsAnalyticsRoutes(mux, db, services)
	registerOpsPrivacyPlansRoutes(mux, db, services)
	registerBillingCollabRoutes(mux, db, services)
	registerImportStructureRoutes(mux, db, services)
	registerWorkImportWorkflowRoutes(mux, db, services)
	return withCorrelationID(logger, mux)
}
func createPersonalWorkspace(ctx context.Context, db *sql.DB, subject, name string) (string, bool, error) {
	id := newUUID()
	var workspaceID string
	var created bool
	err := db.QueryRowContext(ctx, "SELECT id::text, created FROM platform.create_personal_workspace($1, $2, $3, $4)", id, "workspace-"+strings.ReplaceAll(id, "-", ""), name, subject).Scan(&workspaceID, &created)
	return workspaceID, created, err
}
func healthHandler(serviceName, version string, db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if db == nil {
			writeJSON(w, http.StatusOK, healthStatus{Status: "ok", Service: serviceName, Version: version, Timestamp: time.Now().UTC()})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			writeProblem(w, http.StatusServiceUnavailable, problem{Type: "about:blank", Title: "Service unavailable", Status: http.StatusServiceUnavailable, Code: "DEPENDENCY_UNAVAILABLE", CorrelationID: correlationID(r)})
			return
		}
		writeJSON(w, http.StatusOK, healthStatus{Status: "ok", Service: serviceName, Version: version, Timestamp: time.Now().UTC(), Checks: map[string]string{"database": "ok"}})
	}
}
func withCorrelationID(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tracked := &responseWriter{ResponseWriter: w, status: http.StatusOK}
		requestID := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Request-ID")))
		if !uuidPattern.MatchString(requestID) {
			requestID = newUUID()
		}
		tracked.Header().Set("X-Request-ID", requestID)
		next.ServeHTTP(tracked, r.WithContext(context.WithValue(r.Context(), correlationContextKey{}, requestID)))
		logger.Info("http request", "method", r.Method, "path", r.URL.Path, "status", tracked.status, "correlation_id", requestID)
	})
}

type responseWriter struct {
	http.ResponseWriter
	status int
}

func (w *responseWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

type correlationContextKey struct{}

func correlationID(r *http.Request) string {
	if id, ok := r.Context().Value(correlationContextKey{}).(string); ok {
		return id
	}
	return newUUID()
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeProblem(w http.ResponseWriter, status int, value problem) {
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func newUUID() string {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(bytes)
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32]
}

func invitationToken() string {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return ""
	}
	return hex.EncodeToString(bytes)
}
