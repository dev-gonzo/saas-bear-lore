package config

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port                                   int
	CoreAPIURL, AIEngineURL, OIDCIssuerURL string
	OIDCExternalIssuerURL                  string
	OIDCClientID, OIDCClientSecret         string
	CoreClientID, CoreClientSecret         string
	TechnicalTenantID                      string
	RedisURL                               string
	FrontendDistDir, StateDir              string
	SessionTTL                             time.Duration
	CookieSecure                           bool
	RequestTimeout                         time.Duration
	LogLevelText                           string
}

func Load() (Config, error) {
	port, err := portFromEnv("BFF_PORT", 8083)
	if err != nil {
		return Config{}, err
	}
	timeout, err := durationFromEnv("BFF_REQUEST_TIMEOUT", 10*time.Second)
	if err != nil {
		return Config{}, err
	}
	ttl, err := durationFromEnv("BFF_SESSION_TTL", 8*time.Hour)
	if err != nil {
		return Config{}, err
	}
	secure, err := boolFromEnv("BFF_COOKIE_SECURE", false)
	if err != nil {
		return Config{}, err
	}
	return Config{Port: port, CoreAPIURL: value("BFF_CORE_API_URL", "http://127.0.0.1:54641"), AIEngineURL: value("BFF_AI_ENGINE_URL", "http://127.0.0.1:54643"), OIDCIssuerURL: value("BFF_OIDC_ISSUER_URL", ""), OIDCExternalIssuerURL: value("BFF_OIDC_EXTERNAL_ISSUER_URL", ""), OIDCClientID: value("BFF_OIDC_CLIENT_ID", "bear-lore-bff"), OIDCClientSecret: strings.TrimSpace(os.Getenv("BFF_OIDC_CLIENT_SECRET")), CoreClientID: value("BFF_CORE_CLIENT_ID", "bear-lore-bff-internal"), CoreClientSecret: strings.TrimSpace(os.Getenv("BFF_CORE_CLIENT_SECRET")), TechnicalTenantID: value("BFF_TECHNICAL_TENANT_ID", "11111111-1111-4111-8111-111111111111"), RedisURL: strings.TrimSpace(os.Getenv("REDIS_URL")), FrontendDistDir: strings.TrimSpace(os.Getenv("BFF_FRONTEND_DIR")), StateDir: strings.TrimSpace(os.Getenv("BFF_STATE_DIR")), SessionTTL: ttl, CookieSecure: secure, RequestTimeout: timeout, LogLevelText: value("BEAR_LORE_LOG_LEVEL", "info")}, nil
}
func (c Config) HTTPAddress() string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port)) }
func (c Config) LogLevel() slog.Level {
	var level slog.Level
	if err := level.UnmarshalText([]byte(c.LogLevelText)); err != nil {
		return slog.LevelInfo
	}
	return level
}
func value(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}
func portFromEnv(name string, fallback int) (int, error) {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return fallback, nil
	}
	p, err := strconv.Atoi(v)
	if err != nil || p < 0 || p > 65535 {
		return 0, fmt.Errorf("%s must be a valid TCP port", name)
	}
	return p, nil
}
func durationFromEnv(name string, fallback time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return d, nil
}
func boolFromEnv(name string, fallback bool) (bool, error) {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s must be boolean", name)
	}
	return parsed, nil
}
