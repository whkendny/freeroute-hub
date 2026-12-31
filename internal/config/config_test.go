package config

import (
	"strings"
	"testing"
)

func setEnv(t *testing.T, kv map[string]string) {
	t.Helper()
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func TestLoadSandboxDefaults(t *testing.T) {
	setEnv(t, map[string]string{
		"FR_MODE": "sandbox", "FR_LISTEN_ADDR": "127.0.0.1:0",
		"FR_PROXY_KEY": "", "FR_ADMIN_TOKEN": "",
	})
	cfg, err := Load()
	if err != nil {
		t.Fatalf("expected valid sandbox defaults, got %v", err)
	}
	if cfg.ProbeTimeout.Seconds() != 8 || cfg.FallbackAttempts != 5 || cfg.Headroom != 0.20 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestOmniRouteRequiresProxyKey(t *testing.T) {
	setEnv(t, map[string]string{"FR_MODE": "omniroute", "FR_PROXY_KEY": ""})
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "FR_PROXY_KEY") {
		t.Fatalf("expected CREDENTIAL_REQUIRED naming FR_PROXY_KEY, got %v", err)
	}
}

func TestPublicOmniRouteRequiresAdminToken(t *testing.T) {
	setEnv(t, map[string]string{
		"FR_MODE": "omniroute", "FR_PROXY_KEY": "olx_test", "FR_ADMIN_TOKEN": "",
		"FR_LISTEN_ADDR": "0.0.0.0:20129",
	})
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "FR_ADMIN_TOKEN") {
		t.Fatalf("expected CREDENTIAL_REQUIRED naming FR_ADMIN_TOKEN, got %v", err)
	}
}

func TestInvalidValuesFailFast(t *testing.T) {
	cases := map[string]string{
		"FR_MODE":                     "invalid",
		"FR_PROBE_TIMEOUT":            "-1s",
		"FR_FALLBACK_MAX_ATTEMPTS":    "0",
		"FR_HEADROOM_THRESHOLD":       "1.5",
		"FR_BASE_URL":                 "ftp://bad",
		"FR_ALLOW_UNVERIFIED_BALANCE": "maybe",
	}
	for k, v := range cases {
		t.Run(k, func(t *testing.T) {
			setEnv(t, map[string]string{k: v})
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), "CONFIG_INVALID") {
				t.Fatalf("expected CONFIG_INVALID for %s=%s, got %v", k, v, err)
			}
		})
	}
}
