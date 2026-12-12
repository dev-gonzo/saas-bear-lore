package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port                                                     int
	LogLevel, ServiceName, Version, DatabaseURL              string
	OIDCInternalIssuerURL, OIDCExternalIssuerURL, ServiceAZP string
	ContextualizationSystemKey                               string
}

func Load() (Config, error) {
	port, err := intFromEnv("CORE_API_PORT", 8082)
	if err != nil {
		return Config{}, err
	}
	databaseURL := strings.TrimSpace(os.Getenv("CORE_API_DATABASE_URL"))
	if databaseURL == "" {
		return Config{}, fmt.Errorf("CORE_API_DATABASE_URL must be set")
	}
	return Config{Port: port, LogLevel: valueOrDefault("BEAR_LORE_LOG_LEVEL", "info"), ServiceName: valueOrDefault("CORE_API_SERVICE_NAME", "core-api"), Version: valueOrDefault("CORE_API_VERSION", "dev"), DatabaseURL: databaseURL, OIDCInternalIssuerURL: valueOrDefault("CORE_API_OIDC_INTERNAL_ISSUER_URL", "http://keycloak:8080/realms/bear-lore"), OIDCExternalIssuerURL: valueOrDefault("CORE_API_OIDC_EXTERNAL_ISSUER_URL", "http://localhost:8081/realms/bear-lore"), ServiceAZP: valueOrDefault("CORE_API_SERVICE_AZP", "bear-lore-bff-internal"), ContextualizationSystemKey: strings.TrimSpace(os.Getenv("CONTEXTUALIZATION_SYSTEM_KEY"))}, nil
}

func (c Config) HTTPAddress() string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port)) }
func intFromEnv(name string, fallback int) (int, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 || parsed > 65535 {
		return 0, fmt.Errorf("%s must be a valid TCP port", name)
	}
	return parsed, nil
}
func valueOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
