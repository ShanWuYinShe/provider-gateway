package providers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func TestCredentialValidAtMargin(t *testing.T) {
	now := time.Now().UnixMilli()
	c := &wbCredential{AccessToken: "tok", ExpiresAtMs: now + 10*60*1000}
	if !c.validAt(now, 5*60*1000) {
		t.Fatal("10min left with 5min margin must be valid")
	}
	if c.validAt(now, 20*60*1000) {
		t.Fatal("10min left with 20min margin must be invalid")
	}
	if (&wbCredential{ExpiresAtMs: now + 10*60*1000}).validAt(now, 0) {
		t.Fatal("empty access token must never be valid")
	}
}

func TestCredFromFlatMapExpiryNormalization(t *testing.T) {
	if credFromFlatMap(map[string]any{"refreshToken": "r"}) != nil {
		t.Fatal("missing accessToken must yield nil credential")
	}
	c := credFromFlatMap(map[string]any{
		"accessToken": "tok", "refreshToken": "r",
		"expiresAt":        float64(1800000000),    // 秒级
		"refreshExpiresAt": float64(1900000000000), // 毫秒级
		"domain":           "codebuddy.cn", "uid": "u1",
	})
	if c == nil {
		t.Fatal("credential lost")
	}
	if c.ExpiresAtMs != 1800000000000 {
		t.Fatalf("seconds expiry not scaled: %d", c.ExpiresAtMs)
	}
	if c.RefreshExpiresAtMs != 1900000000000 {
		t.Fatalf("ms expiry must pass through: %d", c.RefreshExpiresAtMs)
	}
}

func TestAccessTokenCachedAndThrottled(t *testing.T) {
	p := newTestWB(t, "workbuddy")
	now := time.Now().UnixMilli()
	p.cred = &wbCredential{AccessToken: "valid-tok", RefreshToken: "r", ExpiresAtMs: now + 60*60*1000, Domain: "codebuddy.cn"}
	got, err := p.accessToken()
	if err != nil || got != "valid-tok" {
		t.Fatalf("valid cached token = %q, %v", got, err)
	}
	// 已过期但刚刷新过（30 秒节流内）：回落旧 token 而不发请求。
	p.cred = &wbCredential{AccessToken: "stale-tok", RefreshToken: "r", ExpiresAtMs: now - 1000, Domain: "codebuddy.cn"}
	p.lastRefresh = time.Now()
	got, err = p.accessToken()
	if err != nil || got != "stale-tok" {
		t.Fatalf("throttled token = %q, %v", got, err)
	}
	// 已过期且无 refreshToken：有 accessToken 时回落，无则报错。
	p.cred = &wbCredential{AccessToken: "stale-tok", ExpiresAtMs: now - 1000, Domain: "codebuddy.cn"}
	if got, err = p.accessToken(); err != nil || got != "stale-tok" {
		t.Fatalf("no-refresh fallback = %q, %v", got, err)
	}
	p.cred = &wbCredential{ExpiresAtMs: now - 1000, Domain: "codebuddy.cn"}
	if _, err = p.accessToken(); err == nil {
		t.Fatal("expired empty credential must error")
	}
}

func TestDoRefreshUpdatesCredential(t *testing.T) {
	var gotRefresh string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRefresh = r.Header.Get("X-Refresh-Token")
		if r.URL.Path != "/v2/plugin/auth/token/refresh" {
			t.Errorf("refresh path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"code":0,"msg":"","data":{"accessToken":"new-tok","refreshToken":"rt2","expiresIn":3600}}`)
	}))
	defer srv.Close()
	p, err := newWorkBuddyProvider("workbuddy", config.ProviderConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	cred := &wbCredential{AccessToken: "old", RefreshToken: "rt1", Domain: "codebuddy.cn"}
	if err := p.doRefresh(cred, false); err != nil {
		t.Fatal(err)
	}
	if gotRefresh != "rt1" {
		t.Fatalf("refresh token header = %q", gotRefresh)
	}
	if cred.AccessToken != "new-tok" || cred.RefreshToken != "rt2" {
		t.Fatalf("credential not updated: %+v", cred)
	}
	if cred.ExpiresAtMs <= time.Now().UnixMilli() {
		t.Fatalf("expiry not extended: %d", cred.ExpiresAtMs)
	}
}

func TestDoRefreshFailureKeepsToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"code":40103,"msg":"refresh expired","data":{}}`)
	}))
	defer srv.Close()
	p, err := newWorkBuddyProvider("workbuddy", config.ProviderConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	cred := &wbCredential{AccessToken: "old", RefreshToken: "rt1", Domain: "codebuddy.cn"}
	if err := p.doRefresh(cred, false); err == nil || !strings.Contains(err.Error(), "refresh expired") {
		t.Fatalf("refresh failure err = %v", err)
	}
	if cred.AccessToken != "old" {
		t.Fatalf("token must be unchanged on failure: %+v", cred)
	}
}

func TestOwnCredentialAndCatalogCacheRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(home, "state"))
	p := newTestWB(t, "workbuddy")
	cred := &wbCredential{AccessToken: "tok", RefreshToken: "rt", ExpiresAtMs: 123, Domain: "codebuddy.cn", UID: "u1"}
	p.saveOwnCredential(cred)
	info, err := os.Stat(p.ownStatePath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("credential file mode = %v, want 0600", info.Mode().Perm())
	}
	loaded := p.loadOwnCredential()
	if loaded == nil || loaded.AccessToken != "tok" || loaded.UID != "u1" {
		t.Fatalf("own credential round trip = %+v", loaded)
	}
	p.meta["hy3-x"] = wbModelMeta{OnlyReasoning: true, DefaultEffort: "high"}
	models := []registry.Model{{Provider: "workbuddy", ID: "hy3-x", Format: registry.FormatOpenAI, BaseURL: "https://example.com/v2", ContextWindow: 1000}}
	p.saveOwnCatalogCache(models)
	got := p.loadOwnCatalogCache()
	if len(got) != 1 || got[0].ID != "hy3-x" || got[0].ContextWindow != 1000 {
		t.Fatalf("catalog cache round trip = %+v", got)
	}
	if meta := p.metaFor("hy3-x"); !meta.OnlyReasoning || meta.DefaultEffort != "high" {
		t.Fatalf("catalog meta lost: %+v", meta)
	}
}

func TestRefreshCatalogDisabledAndNoCredential(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(home, "state"))
	p := newTestWB(t, "workbuddy")
	before := len(p.models())
	if before == 0 {
		t.Fatal("static fallback catalog expected")
	}
	p.enabledFn = func() bool { return false }
	if n, err := p.refreshCatalogOnce(false); n != 0 || err != nil {
		t.Fatalf("disabled refresh = %d, %v", n, err)
	}
	p.enabledFn = func() bool { return true }
	if _, err := p.refreshCatalogOnce(true); err == nil {
		t.Fatal("refresh without any credential must error")
	}
	if len(p.models()) != before {
		t.Fatalf("failed refresh must keep old catalog: %d -> %d", before, len(p.models()))
	}
}

func TestStaticFallbackRegions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(home, "state"))
	cn := newTestWB(t, "workbuddy")
	cnModels := cn.staticFallbackModels()
	found := map[string]bool{}
	for _, m := range cnModels {
		found[m.ID] = true
		if !strings.HasSuffix(m.BaseURL, "/v2") {
			t.Fatalf("cn base = %q", m.BaseURL)
		}
	}
	if !found["hy3-x"] || found["gpt-5.6-luna"] {
		t.Fatalf("cn static catalog wrong: %v", found)
	}
	ai := newTestWB(t, "workbuddy-ai")
	found = map[string]bool{}
	for _, m := range ai.staticFallbackModels() {
		found[m.ID] = true
	}
	if !found["gpt-5.6-luna"] {
		t.Fatalf("international static catalog missing gpt-5.6-luna: %v", found)
	}
	if meta := ai.metaFor("gpt-5.6-luna"); meta.DefaultEffort != "high" || len(meta.SupportedEfforts) == 0 {
		t.Fatalf("international meta wrong: %+v", meta)
	}
}

func TestBuildRejectsUnknownProviderType(t *testing.T) {
	// 渠道地址指向本地服务器：Build 会给渠道建 runtime，而 runtime 会起目录发现的
	// 后台 goroutine —— 地址要是真实域名，单测就会连公网把线上目录拉下来。
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"no models here"}}`, http.StatusServiceUnavailable)
	}))
	defer up.Close()

	cfg := &config.Config{
		Listen: "127.0.0.1:11435",
		Providers: map[string]config.ProviderConfig{
			"acme": {Type: "bogus", BaseURL: up.URL},
		},
	}
	if _, _, err := Build(cfg); err == nil || !strings.Contains(err.Error(), "unknown type") {
		t.Fatalf("Build must reject unknown type, err = %v", err)
	}
	delete(cfg.Providers, "acme")
	cfg.Providers["deepseek"] = config.ProviderConfig{Type: "deepseek", BaseURL: up.URL}
	_, runtimes, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(runtimes["deepseek"].LiveModels()) != 2 {
		t.Fatalf("legacy deepseek-typed custom provider models = %d", len(runtimes["deepseek"].LiveModels()))
	}
}
