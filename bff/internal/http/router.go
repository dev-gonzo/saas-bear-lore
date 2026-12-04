package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/clients"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/config"
)

type health struct {
	Status    string    `json:"status"`
	Service   string    `json:"service"`
	Timestamp time.Time `json:"timestamp"`
}

func NewRouter(logger *slog.Logger, cfg config.Config, sessions *auth.Manager) http.Handler {
	core := clients.NewCoreClient(cfg)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, r *http.Request) { writeHealth(w) })
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) { writeHealth(w) })
	mux.HandleFunc("GET /auth/login", sessions.Login)
	mux.HandleFunc("GET /auth/callback", func(w http.ResponseWriter, r *http.Request) {
		if err := sessions.Callback(w, r); err != nil {
			http.Error(w, "invalid authentication response", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/", http.StatusFound)
	})
	mux.HandleFunc("POST /auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if err := sessions.Logout(w, r); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/technical/session", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]string{"subject": session.Subject, "csrfToken": session.CSRF})
	})
	mux.HandleFunc("GET /api/technical/core-context", func(w http.ResponseWriter, r *http.Request) {
		session, _, err := sessions.Session(r)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		result, err := core.Context(r.Context(), session.Subject)
		if err != nil {
			http.Error(w, "service unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(result)
	})
	return requestLog(logger, mux)
}
func writeHealth(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(health{Status: "ok", Service: "bff", Timestamp: time.Now().UTC()})
}
func requestLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		logger.Info("http request", "method", r.Method, "path", r.URL.Path)
	})
}
