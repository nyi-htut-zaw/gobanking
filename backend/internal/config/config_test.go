package config

import (
	"testing"
	"time"
)

func TestLoadFromEnv_DefaultsAndValidation(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("HTTP_PORT", "8080")
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/db?sslmode=disable")
	t.Setenv("JWT_SECRET", "super-secure-jwt-secret-with-at-least-32-chars")
	t.Setenv("JWT_EXPIRY", "4h")
	t.Setenv("DB_MAX_CONNS", "20")
	t.Setenv("DB_MIN_CONNS", "5")

	cfg, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("expected valid config, got error: %v", err)
	}
	if cfg.HTTPPort != "8080" {
		t.Errorf("expected HTTPPort 8080, got %s", cfg.HTTPPort)
	}
	if cfg.JWTExpiry != 4*time.Hour {
		t.Errorf("expected JWTExpiry 4h, got %v", cfg.JWTExpiry)
	}
	if cfg.DBMaxConns != 20 || cfg.DBMinConns != 5 {
		t.Errorf("unexpected pool conns: max=%d min=%d", cfg.DBMaxConns, cfg.DBMinConns)
	}
}

func TestConfigValidate_RejectsShortSecretAndInvalidBounds(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{
			name:   "empty database url",
			mutate: func(c *Config) { c.DatabaseURL = "" },
		},
		{
			name:   "short jwt secret",
			mutate: func(c *Config) { c.JWTSecret = "too-short" },
		},
		{
			name:   "non-positive jwt expiry",
			mutate: func(c *Config) { c.JWTExpiry = 0 },
		},
		{
			name:   "min conns exceeds max conns",
			mutate: func(c *Config) { c.DBMaxConns = 5; c.DBMinConns = 10 },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{
				AppEnv:      "production",
				HTTPPort:    "8080",
				DatabaseURL: "postgres://u:p@localhost:5432/gobanking",
				DBMaxConns:  10,
				DBMinConns:  2,
				JWTSecret:   "0123456789abcdef0123456789abcdef",
				JWTExpiry:   time.Hour,
			}
			tc.mutate(cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("expected validation error for case %q, got nil", tc.name)
			}
		})
	}
}
