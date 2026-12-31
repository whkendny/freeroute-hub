// Package config loads and validates external runtime configuration.
// Startup fails fast with the exact env key name when a required credential is missing (总纲 §8.4).
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the validated runtime configuration. Secrets never enter source control.
type Config struct {
	Mode             string
	ListenAddr       string
	BaseURL          string
	ProxyKey         string
	AdminToken       string
	AdminTokenHeader string
	CatalogURL       string
	CatalogPubKey    string
	ProbeTimeout     time.Duration
	FallbackAttempts int
	FallbackBudget   time.Duration
	Headroom         float64
	SessionTTL       time.Duration
	BaselineMin      int
	AuthMode         string
	LogLevel         string
	// AllowUnverifiedBalance lets free endpoints without a prepaid balance pass
	// PR-09 reconciliation with balance 0 once management auth is verified.
	AllowUnverifiedBalance bool
	// PR-25: public HTTPS entry
	TLSCertFile string
	TLSKeyFile  string
	PublicURL   string
}

// Load reads configuration from environment variables and validates it.
func Load() (Config, error) {
	c := Config{
		Mode:             envOr("FR_MODE", "sandbox"),
		ListenAddr:       envOr("FR_LISTEN_ADDR", "127.0.0.1:20129"),
		BaseURL:          envOr("FR_BASE_URL", "http://127.0.0.1:20128"),
		ProxyKey:         os.Getenv("FR_PROXY_KEY"),
		AdminToken:       os.Getenv("FR_ADMIN_TOKEN"),
		AdminTokenHeader: envOr("FR_ADMIN_TOKEN_HEADER", "X-OmniRoute-Admin-Token"),
		CatalogURL:       os.Getenv("FR_CATALOG_URL"),
		CatalogPubKey:    os.Getenv("FR_CATALOG_PUBKEY"),
		AuthMode:         envOr("FR_AUTH_MODE", "demo"),
		LogLevel:         envOr("FR_LOG_LEVEL", "info"),
		TLSCertFile:      os.Getenv("FR_TLS_CERT_FILE"),
		TLSKeyFile:       os.Getenv("FR_TLS_KEY_FILE"),
		PublicURL:        os.Getenv("FR_PUBLIC_URL"),
	}
	var err error
	if c.AllowUnverifiedBalance, err = envBool("FR_ALLOW_UNVERIFIED_BALANCE"); err != nil {
		return c, err
	}
	if c.ProbeTimeout, err = envDuration("FR_PROBE_TIMEOUT", 8*time.Second); err != nil {
		return c, err
	}
	if c.FallbackBudget, err = envDuration("FR_FALLBACK_BUDGET", 30*time.Second); err != nil {
		return c, err
	}
	if c.SessionTTL, err = envDuration("FR_SESSION_TTL", 30*time.Minute); err != nil {
		return c, err
	}
	if c.FallbackAttempts, err = envInt("FR_FALLBACK_MAX_ATTEMPTS", 5); err != nil {
		return c, err
	}
	if c.BaselineMin, err = envInt("FR_BASELINE_MIN_SAMPLES", 3); err != nil {
		return c, err
	}
	if c.Headroom, err = envFloat("FR_HEADROOM_THRESHOLD", 0.20); err != nil {
		return c, err
	}
	return c, c.Validate()
}

// Validate enforces the non-negotiable engineering rules (总纲 §8.4, NFR-07).
func (c Config) Validate() error {
	if c.Mode != "sandbox" && c.Mode != "omniroute" {
		return fmt.Errorf("CONFIG_INVALID: FR_MODE must be sandbox or omniroute, got %q", c.Mode)
	}
	if c.AuthMode != "demo" && c.AuthMode != "strict" {
		return fmt.Errorf("CONFIG_INVALID: FR_AUTH_MODE must be demo or strict, got %q", c.AuthMode)
	}
	if c.ListenAddr == "" {
		return fmt.Errorf("CONFIG_INVALID: FR_LISTEN_ADDR is required")
	}
	host, _, err := net.SplitHostPort(c.ListenAddr)
	if err != nil {
		return fmt.Errorf("CONFIG_INVALID: FR_LISTEN_ADDR %q is invalid: %w", c.ListenAddr, err)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		if c.Mode == "omniroute" && c.AdminToken == "" {
			return fmt.Errorf("CREDENTIAL_REQUIRED: FR_ADMIN_TOKEN is required when listening on a public interface in omniroute mode")
		}
	}
	if c.BaseURL != "" {
		u, err := url.Parse(c.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("CONFIG_INVALID: FR_BASE_URL must be an http(s) URL, got %q", c.BaseURL)
		}
	}
	if c.Mode == "omniroute" {
		if strings.TrimSpace(c.ProxyKey) == "" {
			return fmt.Errorf("CREDENTIAL_REQUIRED: FR_PROXY_KEY is required in omniroute mode")
		}
	}
	if c.ProbeTimeout <= 0 {
		return fmt.Errorf("CONFIG_INVALID: FR_PROBE_TIMEOUT must be positive")
	}
	if c.FallbackAttempts < 1 || c.FallbackAttempts > 20 {
		return fmt.Errorf("CONFIG_INVALID: FR_FALLBACK_MAX_ATTEMPTS must be between 1 and 20")
	}
	if c.FallbackBudget <= 0 {
		return fmt.Errorf("CONFIG_INVALID: FR_FALLBACK_BUDGET must be positive")
	}
	if c.Headroom < 0 || c.Headroom > 1 {
		return fmt.Errorf("CONFIG_INVALID: FR_HEADROOM_THRESHOLD must be between 0 and 1")
	}
	if c.SessionTTL <= 0 {
		return fmt.Errorf("CONFIG_INVALID: FR_SESSION_TTL must be positive")
	}
	if c.BaselineMin < 1 {
		return fmt.Errorf("CONFIG_INVALID: FR_BASELINE_MIN_SAMPLES must be >= 1")
	}
	if c.CatalogURL != "" {
		u, err := url.Parse(c.CatalogURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("CONFIG_INVALID: FR_CATALOG_URL must be an http(s) URL")
		}
	}
	return nil
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("CONFIG_INVALID: %s must be a positive duration: %q", key, v)
	}
	return d, nil
}

func envInt(key string, fallback int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("CONFIG_INVALID: %s must be an integer: %q", key, v)
	}
	return n, nil
}

func envFloat(key string, fallback float64) (float64, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, fmt.Errorf("CONFIG_INVALID: %s must be a number: %q", key, v)
	}
	return f, nil
}

func envBool(key string) (bool, error) {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "", "false", "0", "no", "off":
		return false, nil
	case "true", "1", "yes", "on":
		return true, nil
	default:
		return false, fmt.Errorf("CONFIG_INVALID: %s must be a boolean: %q", key, v)
	}
}
