package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadProxyConfigAndEnvOverride(t *testing.T) {
	clearGatewayEnv(t)
	path := writeConfig(t, `{"proxy":"http://127.0.0.1:7890","providers":{}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Proxy != "http://127.0.0.1:7890" {
		t.Fatalf("proxy = %q", cfg.Proxy)
	}
	t.Setenv("GATEWAY_PROXY", "socks5://127.0.0.1:1080")
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Proxy != "socks5://127.0.0.1:1080" {
		t.Fatalf("env override proxy = %q", cfg.Proxy)
	}
}

func TestValidateProxyURL(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:7890",
		"https://proxy.example.com:8080",
		"socks5://proxy.example.com:1080",
		"http://user:pass@127.0.0.1:7890",
	}
	for _, raw := range valid {
		clean, u, err := ValidateProxyURL(" " + raw + " ")
		if err != nil || clean != raw || u == nil {
			t.Errorf("ValidateProxyURL(%q) = %q, %v, %v", raw, clean, u, err)
		}
	}
	if clean, u, err := ValidateProxyURL("  "); err != nil || clean != "" || u != nil {
		t.Fatalf("empty proxy = %q, %v, %v", clean, u, err)
	}
	invalid := []string{"ftp://127.0.0.1:21", "http://", "http://user@127.0.0.1:7890", "://bad"}
	for _, raw := range invalid {
		if _, _, err := ValidateProxyURL(raw); err == nil {
			t.Errorf("ValidateProxyURL(%q) should fail", raw)
		}
	}
	path := writeConfig(t, `{"proxy":"ftp://127.0.0.1:21","providers":{}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("invalid proxy in config should be rejected")
	}
}

func TestExpandEnvInProxy(t *testing.T) {
	clearGatewayEnv(t)
	t.Setenv("MY_PROXY", "http://127.0.0.1:7891")
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"proxy":"${MY_PROXY}","providers":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Proxy != "http://127.0.0.1:7891" {
		t.Fatalf("expanded proxy = %q", cfg.Proxy)
	}
}
