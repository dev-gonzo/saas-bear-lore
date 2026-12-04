package http

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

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

func NewRouter(logger *slog.Logger, db *sql.DB, serviceName, version string, services *auth.ServiceVerifier) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", healthHandler(serviceName, version, nil))
	mux.HandleFunc("GET /health/ready", healthHandler(serviceName, version, db))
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
	return withCorrelationID(logger, mux)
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
