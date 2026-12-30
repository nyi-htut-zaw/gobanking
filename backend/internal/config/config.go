package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds validated runtime configuration for the banking backend.
type Config struct {
	AppEnv             string
	HTTPPort           string
	DatabaseURL        string
	DBMaxConns         int32
	DBMinConns         int32
	DBMaxConnLifetime  time.Duration
	JWTSecret          string
	JWTIssuer          string
	JWTExpiry          time.Duration
	CORSAllowedOrigins []string
	AutoMigrate        bool
	AutoSeed           bool
}

// LoadFromEnv loads configuration from environment variables with safe development defaults
// and validates critical security and database constraints.
func LoadFromEnv() (*Config, error) {
	appEnv := getEnv("APP_ENV", "development")
	dbMaxConns, err := getEnvInt32("DB_MAX_CONNS", 25)
	if err != nil {
		return nil, fmt.Errorf("invalid DB_MAX_CONNS: %w", err)
	}
	dbMinConns, err := getEnvInt32("DB_MIN_CONNS", 4)
	if err != nil {
		return nil, fmt.Errorf("invalid DB_MIN_CONNS: %w", err)
	}
	dbLifetime, err := getEnvDuration("DB_MAX_CONN_LIFETIME", 30*time.Minute)
	if err != nil {
		return nil, fmt.Errorf("invalid DB_MAX_CONN_LIFETIME: %w", err)
	}
	jwtExpiry, err := getEnvDuration("JWT_EXPIRY", 8*time.Hour)
	if err != nil {
		return nil, fmt.Errorf("invalid JWT_EXPIRY: %w", err)
	}
	autoMigrate, err := getEnvBool("AUTO_MIGRATE", true)
	if err != nil {
		return nil, fmt.Errorf("invalid AUTO_MIGRATE: %w", err)
	}
	autoSeed, err := getEnvBool("AUTO_SEED", false)
	if err != nil {
		return nil, fmt.Errorf("invalid AUTO_SEED: %w", err)
	}

	defaultSecret := ""
	if appEnv == "development" || appEnv == "test" {
		defaultSecret = "dev-only-gobanking-jwt-secret-key-min-32-bytes"
	}

	originsRaw := getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:5173,http://localhost:3000")
	var origins []string
	for _, part := range strings.Split(originsRaw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			origins = append(origins, trimmed)
		}
	}

	cfg := &Config{
		AppEnv:             appEnv,
		HTTPPort:           getEnv("HTTP_PORT", "8080"),
		DatabaseURL:        getEnv("DATABASE_URL", "postgres://postgres:admin@localhost:5432/gobanking?sslmode=disable"),
		DBMaxConns:         dbMaxConns,
		DBMinConns:         dbMinConns,
		DBMaxConnLifetime:  dbLifetime,
		JWTSecret:          getEnv("JWT_SECRET", defaultSecret),
		JWTIssuer:          getEnv("JWT_ISSUER", "gobanking-api"),
		JWTExpiry:          jwtExpiry,
		CORSAllowedOrigins: origins,
		AutoMigrate:        autoMigrate,
		AutoSeed:           autoSeed,
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate checks invariants across all configuration fields.
func (c *Config) Validate() error {
	if strings.TrimSpace(c.DatabaseURL) == "" {
		return errors.New("DATABASE_URL is required")
	}
	if strings.TrimSpace(c.HTTPPort) == "" {
		return errors.New("HTTP_PORT is required")
	}
	if len(c.JWTSecret) < 32 {
		return errors.New("JWT_SECRET must be at least 32 characters long")
	}
	if c.JWTExpiry <= 0 {
		return errors.New("JWT_EXPIRY must be positive")
	}
	if c.DBMaxConns < 1 {
		return errors.New("DB_MAX_CONNS must be at least 1")
	}
	if c.DBMinConns < 0 || c.DBMinConns > c.DBMaxConns {
		return errors.New("DB_MIN_CONNS must be between 0 and DB_MAX_CONNS")
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func getEnvInt32(key string, fallback int32) (int32, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(v), 10, 32)
	if err != nil {
		return 0, err
	}
	return int32(parsed), nil
}

func getEnvDuration(key string, fallback time.Duration) (time.Duration, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback, nil
	}
	return time.ParseDuration(strings.TrimSpace(v))
}

func getEnvBool(key string, fallback bool) (bool, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback, nil
	}
	return strconv.ParseBool(strings.TrimSpace(v))
}
