package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/config"
	"github.com/redis/go-redis/v9"
	"golang.org/x/oauth2"
)

const sessionCookie = "bear_lore_session"
const flowCookie = "bear_lore_oidc_flow"
const csrfCookie = "bear_lore_csrf"

type Session struct {
	Subject     string `json:"subject"`
	CSRF        string `json:"csrf"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	WorkspaceID string `json:"workspaceId,omitempty"`
}
type flow struct {
	State    string `json:"state"`
	Verifier string `json:"verifier"`
}
type Manager struct {
	cfg      config.Config
	redis    *redis.Client
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func New(ctx context.Context, cfg config.Config) (*Manager, error) {
	if cfg.OIDCClientSecret == "" || cfg.RedisURL == "" {
		return nil, fmt.Errorf("OIDC client secret and Redis URL must be set")
	}
	options, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return nil, fmt.Errorf("parse Redis URL: %w", err)
	}
	client := redis.NewClient(options)
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("connect session Redis: %w", err)
	}
	internal := strings.TrimRight(cfg.OIDCIssuerURL, "/")
	external := strings.TrimRight(cfg.OIDCExternalIssuerURL, "/")
	keyset := oidc.NewRemoteKeySet(ctx, internal+"/protocol/openid-connect/certs")
	return &Manager{cfg: cfg, redis: client, oauth: oauth2.Config{ClientID: cfg.OIDCClientID, ClientSecret: cfg.OIDCClientSecret, RedirectURL: "http://localhost:8080/auth/callback", Endpoint: oauth2.Endpoint{AuthURL: external + "/protocol/openid-connect/auth", TokenURL: internal + "/protocol/openid-connect/token"}, Scopes: []string{oidc.ScopeOpenID, "profile"}}, verifier: oidc.NewVerifier(external, keyset, &oidc.Config{ClientID: cfg.OIDCClientID})}, nil
}
func (m *Manager) Close() error { return m.redis.Close() }
func (m *Manager) Login(w http.ResponseWriter, r *http.Request) {
	m.login(w, r, false)
}
func (m *Manager) Register(w http.ResponseWriter, r *http.Request) {
	m.login(w, r, true)
}
func (m *Manager) login(w http.ResponseWriter, r *http.Request, register bool) {
	state := random()
	verifier := random()
	raw, _ := json.Marshal(flow{State: state, Verifier: verifier})
	m.writeCookie(w, flowCookie, base64.RawURLEncoding.EncodeToString(raw), true, 300)
	authorizationURL := m.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))
	if register {
		// Keycloak exposes registration through its own OIDC endpoint. Using an
		// action parameter can be rejected when the authentication flow has no
		// application-initiated-action configuration.
		authorizationURL = strings.Replace(authorizationURL, "/protocol/openid-connect/auth?", "/protocol/openid-connect/registrations?", 1)
	}
	http.Redirect(w, r, authorizationURL, http.StatusFound)
}
func (m *Manager) Callback(w http.ResponseWriter, r *http.Request) error {
	cookie, err := r.Cookie(flowCookie)
	if err != nil {
		return fmt.Errorf("missing login state")
	}
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return fmt.Errorf("invalid login state")
	}
	var data flow
	if json.Unmarshal(raw, &data) != nil || subtle.ConstantTimeCompare([]byte(data.State), []byte(r.URL.Query().Get("state"))) != 1 {
		return fmt.Errorf("invalid login state")
	}
	token, err := m.oauth.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(data.Verifier))
	if err != nil {
		return fmt.Errorf("exchange authorization code: %w", err)
	}
	rawID, ok := token.Extra("id_token").(string)
	if !ok {
		return fmt.Errorf("missing id token")
	}
	idToken, err := m.verifier.Verify(r.Context(), rawID)
	if err != nil {
		return fmt.Errorf("verify id token: %w", err)
	}
	var claims struct {
		Subject string `json:"sub"`
		Name    string `json:"name"`
		Email   string `json:"email"`
	}
	if err := idToken.Claims(&claims); err != nil || claims.Subject == "" {
		return fmt.Errorf("invalid id token claims")
	}
	sessionID := random()
	csrf := random()
	payload, _ := json.Marshal(Session{Subject: claims.Subject, CSRF: csrf, Name: claims.Name, Email: claims.Email})
	if err := m.redis.Set(r.Context(), "session:"+sessionID, payload, m.cfg.SessionTTL).Err(); err != nil {
		return fmt.Errorf("store session: %w", err)
	}
	m.writeCookie(w, sessionCookie, sessionID, true, int(m.cfg.SessionTTL.Seconds()))
	m.writeCookie(w, csrfCookie, csrf, false, int(m.cfg.SessionTTL.Seconds()))
	m.clearCookie(w, flowCookie)
	return nil
}
func (m *Manager) Session(r *http.Request) (Session, string, error) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return Session{}, "", fmt.Errorf("unauthenticated")
	}
	raw, err := m.redis.Get(r.Context(), "session:"+cookie.Value).Bytes()
	if err != nil {
		return Session{}, "", fmt.Errorf("unauthenticated")
	}
	var session Session
	if json.Unmarshal(raw, &session) != nil {
		return Session{}, "", fmt.Errorf("unauthenticated")
	}
	return session, cookie.Value, nil
}
func (m *Manager) UpdateWorkspace(ctx context.Context, sessionID, workspaceID string) error {
	raw, err := m.redis.Get(ctx, "session:"+sessionID).Bytes()
	if err != nil {
		return fmt.Errorf("load session: %w", err)
	}
	var session Session
	if err := json.Unmarshal(raw, &session); err != nil {
		return fmt.Errorf("decode session: %w", err)
	}
	ttl, err := m.redis.TTL(ctx, "session:"+sessionID).Result()
	if err != nil || ttl <= 0 {
		return fmt.Errorf("session expiry unavailable")
	}
	session.WorkspaceID = workspaceID
	updated, err := json.Marshal(session)
	if err != nil {
		return fmt.Errorf("encode session: %w", err)
	}
	return m.redis.Set(ctx, "session:"+sessionID, updated, ttl).Err()
}
func (m *Manager) Logout(w http.ResponseWriter, r *http.Request) error {
	session, id, err := m.Session(r)
	if err != nil {
		return err
	}
	_ = session
	csrf, err := r.Cookie(csrfCookie)
	if err != nil || subtle.ConstantTimeCompare([]byte(csrf.Value), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
		return fmt.Errorf("csrf rejected")
	}
	if err := m.redis.Del(r.Context(), "session:"+id).Err(); err != nil {
		return err
	}
	m.clearCookie(w, sessionCookie)
	m.clearCookie(w, csrfCookie)
	return nil
}
func (m *Manager) writeCookie(w http.ResponseWriter, name, value string, httpOnly bool, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: httpOnly, Secure: m.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
}
func (m *Manager) clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", HttpOnly: true, Secure: m.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}
func random() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
