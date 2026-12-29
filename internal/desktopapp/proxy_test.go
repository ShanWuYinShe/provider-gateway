package desktopapp

import (
	"encoding/json"
	"os"
	"testing"

	"providergateway/internal/upstream"
)

func TestSetProxyPersistsAndApplies(t *testing.T) {
	app, cfgPath := setupApp(t)
	t.Cleanup(func() { _ = upstream.SetProxy("") })

	if err := app.SetProxy(" http://127.0.0.1:7890 "); err != nil {
		t.Fatal(err)
	}
	if got := app.GetState().Proxy; got != "http://127.0.0.1:7890" {
		t.Fatalf("state proxy = %q", got)
	}
	if got := upstream.ProxyURL(); got != "http://127.0.0.1:7890" {
		t.Fatalf("upstream proxy = %q", got)
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["proxy"] != "http://127.0.0.1:7890" {
		t.Fatalf("config proxy = %v", doc["proxy"])
	}

	if err := app.SetProxy(""); err != nil {
		t.Fatal(err)
	}
	if app.GetState().Proxy != "" || upstream.ProxyURL() != "" {
		t.Fatal("clearing proxy should reset state and upstream client")
	}
	data, _ = os.ReadFile(cfgPath)
	doc = map[string]any{}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["proxy"]; ok {
		t.Fatalf("cleared proxy should be omitted from config: %s", data)
	}
}

func TestSetProxyRejectsInvalidAndKeepsPrevious(t *testing.T) {
	app, _ := setupApp(t)
	t.Cleanup(func() { _ = upstream.SetProxy("") })
	if err := app.SetProxy("socks5://127.0.0.1:1080"); err != nil {
		t.Fatal(err)
	}
	if err := app.SetProxy("ftp://127.0.0.1:21"); err == nil {
		t.Fatal("invalid proxy should be rejected")
	}
	if app.GetState().Proxy != "socks5://127.0.0.1:1080" || upstream.ProxyURL() != "socks5://127.0.0.1:1080" {
		t.Fatal("invalid proxy must not change state or upstream client")
	}
}

func TestNewAppliesConfiguredProxy(t *testing.T) {
	app, _ := setupApp(t)
	t.Cleanup(func() { _ = upstream.SetProxy("") })
	if err := app.SetProxy("http://127.0.0.1:7892"); err != nil {
		t.Fatal(err)
	}
	reloaded, err := New(app.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := upstream.ProxyURL(); got != "http://127.0.0.1:7892" {
		t.Fatalf("startup proxy = %q", got)
	}
	if reloaded.GetState().Proxy != "http://127.0.0.1:7892" {
		t.Fatalf("reloaded state proxy = %q", reloaded.GetState().Proxy)
	}
}
