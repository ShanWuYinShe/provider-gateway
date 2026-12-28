package desktopapp

import (
	"encoding/json"
	"errors"
	"net"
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

func setupApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(dir, "state"))
	t.Setenv("CODEX_HOME", t.TempDir())
	cfgPath := filepath.Join(dir, "config.json")
	doc := map[string]any{
		"listen": "127.0.0.1:11437",
		"providers": map[string]any{
			"deepseek":     map[string]any{"enabled": true},
			"opencode-go":  map[string]any{"enabled": true},
			"workbuddy":    map[string]any{"enabled": false, "type": "workbuddy"},
			"workbuddy-ai": map[string]any{"enabled": false, "type": "workbuddy"},
		},
	}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(cfgPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	return app, cfgPath
}

func findProvider(t *testing.T, st State, name string) ProviderView {
	t.Helper()
	for _, p := range st.Providers {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("provider %s missing in state", name)
	return ProviderView{}
}

func TestModelToggleSyncsRegistryAndPersists(t *testing.T) {
	app, cfgPath := setupApp(t)
	st := app.GetState()
	ds := findProvider(t, st, "deepseek")
	if len(ds.Models) != 2 {
		t.Fatalf("deepseek models = %d", len(ds.Models))
	}
	for _, m := range ds.Models {
		if !m.Enabled {
			t.Fatalf("model %s should start enabled", m.ID)
		}
		if m.PublicID == "" {
			t.Fatalf("model %s missing public id", m.ID)
		}
	}
	if err := app.SetModelEnabled("deepseek", "deepseek-flash", false); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Registry().Resolve("deepseek/deepseek-flash"); err == nil {
		t.Fatal("disabled model still resolvable")
	}
	if _, err := app.Registry().Resolve("deepseek/deepseek-v4-pro"); err != nil {
		t.Fatalf("enabled model broken: %v", err)
	}
	ds = findProvider(t, app.GetState(), "deepseek")
	for _, m := range ds.Models {
		if m.ID == "deepseek-flash" && m.Enabled {
			t.Fatal("state still shows flash enabled")
		}
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if models := loaded.Providers["deepseek"].Models; len(models) != 1 || models[0] != "deepseek-v4-pro" {
		t.Fatalf("persisted models = %v", models)
	}
	if err := app.SetModelEnabled("deepseek", "deepseek-flash", true); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Registry().Resolve("deepseek/deepseek-flash"); err != nil {
		t.Fatalf("re-enabled model not resolvable: %v", err)
	}
	loaded, err = config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Providers["deepseek"].Models; got != nil {
		t.Fatalf("all-enabled models must canonicalize to nil, got %#v", got)
	}
}

func TestProviderAndAllToggle(t *testing.T) {
	app, cfgPath := setupApp(t)
	if err := app.SetAllModelsEnabled("opencode-go", false); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Registry().Resolve("opencode-go/glm-5.3"); err == nil {
		t.Fatal("all-disabled provider still resolvable")
	}
	loaded, _ := config.Load(cfgPath)
	if got := loaded.Providers["opencode-go"].Models; got == nil || len(got) != 0 {
		t.Fatalf("all-disabled must persist as empty non-nil list, got %#v", got)
	}
	if err := app.SetAllModelsEnabled("opencode-go", true); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Registry().Resolve("opencode-go/glm-5.3"); err != nil {
		t.Fatalf("re-enabled all broken: %v", err)
	}
	if err := app.SetProviderEnabled("deepseek", false); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Registry().Resolve("deepseek/deepseek-flash"); err == nil {
		t.Fatal("disabled provider still resolvable")
	}
	if err := app.SetProviderEnabled("deepseek", true); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Registry().Resolve("deepseek/deepseek-flash"); err != nil {
		t.Fatalf("re-enabled provider broken: %v", err)
	}
}

func TestSaveConfigFallsBackToInPlaceWrite(t *testing.T) {
	app, cfgPath := setupApp(t)
	oldRename := renameFile
	renameFile = func(oldpath, newpath string) error {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: errors.New("simulated sharing violation")}
	}
	defer func() { renameFile = oldRename }()

	if err := app.SetListen("127.0.0.1:11438"); err != nil {
		t.Fatalf("SetListen with rename failure: %v", err)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Listen != "127.0.0.1:11438" {
		t.Fatalf("persisted listen = %q, want 127.0.0.1:11438", loaded.Listen)
	}
	entries, err := os.ReadDir(filepath.Dir(cfgPath))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("leftover temporary file: %s", e.Name())
		}
	}
}

func TestPresetCatalogStaysInMemory(t *testing.T) {
	app, cfgPath := setupApp(t)
	if err := app.SetListen("127.0.0.1:11438"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Providers map[string]map[string]json.RawMessage `json:"providers"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"deepseek", "opencode-go"} {
		if _, ok := doc.Providers[name]["catalog"]; ok {
			t.Fatalf("preset catalog for %s must not be persisted:\n%s", name, raw)
		}
		if len(app.runtimes[name].AllModels()) == 0 {
			t.Fatalf("in-memory preset catalog for %s is empty", name)
		}
	}
}

func TestLegacyPresetCatalogCleanupPersistsAfterCatalogFetch(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-6.3-astra"}]}`))
	}))
	t.Cleanup(up.Close)
	pc, err := config.PresetProviderConfig("openai")
	if err != nil {
		t.Fatal(err)
	}
	enabled := true
	pc.Enabled = &enabled
	pc.ModelsURL = up.URL
	pc.Catalog = config.PresetCatalog(config.BuiltinPresets["openai"])

	dir := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(dir, "state"))
	t.Setenv("CODEX_HOME", t.TempDir())
	cfgPath := filepath.Join(dir, "config.json")
	doc := struct {
		Listen    string                           `json:"listen"`
		Providers map[string]config.ProviderConfig `json:"providers"`
	}{
		Listen: "127.0.0.1:11437", Providers: map[string]config.ProviderConfig{"openai": pc},
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.RefreshCatalog("openai"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted struct {
		Providers map[string]map[string]json.RawMessage `json:"providers"`
	}
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if _, ok := persisted.Providers["openai"]["catalog"]; ok {
		t.Fatalf("derived preset catalog was not removed after fetch:\n%s", raw)
	}
}

func TestGatewayStartStop(t *testing.T) {
	app, _ := setupApp(t)
	if err := app.StartGateway(); err != nil {
		t.Fatal(err)
	}
	defer app.StopGateway()
	ok := false
	for i := 0; i < 30; i++ {
		resp, err := http.Get("http://127.0.0.1:11437/healthz")
		if err == nil && resp.StatusCode == 200 {
			resp.Body.Close()
			ok = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ok {
		t.Fatal("gateway did not come up")
	}
	if err := app.StopGateway(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30 && app.IsRunning(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if app.IsRunning() {
		t.Fatal("gateway still running after stop")
	}
}

func waitHealth(t *testing.T, addr string) {
	t.Helper()
	for i := 0; i < 50; i++ {
		resp, err := http.Get("http://" + addr + "/healthz")
		if err == nil && resp.StatusCode == 200 {
			resp.Body.Close()
			return
		}
		if resp != nil {
			resp.Body.Close()
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("gateway not healthy on %s", addr)
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func TestStateIncludesDirectFormats(t *testing.T) {
	app, _ := setupApp(t)
	st := app.GetState()
	ds := findProvider(t, st, "deepseek")
	if len(ds.Models) == 0 {
		t.Fatal("no deepseek models in state")
	}
	want := map[string]bool{"openai": true, "anthropic": true, "responses": true}
	for _, m := range ds.Models {
		if len(m.Formats) != 3 {
			t.Fatalf("model %s formats = %v, want 3 direct formats", m.ID, m.Formats)
		}
		for _, f := range m.Formats {
			if !want[f] {
				t.Fatalf("model %s unexpected format %q", m.ID, f)
			}
		}
	}
}

func TestSetListenRebindsWhileRunning(t *testing.T) {
	app, cfgPath := setupApp(t)
	if err := app.StartGateway(); err != nil {
		t.Fatal(err)
	}
	defer app.StopGateway()
	waitHealth(t, "127.0.0.1:11437")
	// 非法地址：应报错且旧服务不受影响。
	if err := app.SetListen("127.0.0.1:notaport"); err == nil {
		t.Fatal("invalid listen must be rejected")
	}
	waitHealth(t, "127.0.0.1:11437")
	// 已被占用的地址：绑定失败，旧服务继续跑。
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := app.SetListen(held.Addr().String()); err == nil {
		t.Fatal("occupied listen must be rejected")
	}
	if got := app.GetState().Listen; got != "127.0.0.1:11437" {
		t.Fatalf("listen changed after failed rebind: %q", got)
	}
	waitHealth(t, "127.0.0.1:11437")
	// 合法新地址：自动重绑，旧地址关闭，新地址可达且已落盘。
	newAddr := freeAddr(t)
	if err := app.SetListen(newAddr); err != nil {
		t.Fatalf("rebind: %v", err)
	}
	if !app.IsRunning() {
		t.Fatal("gateway must still be running after rebind")
	}
	waitHealth(t, newAddr)
	if resp, err := http.Get("http://127.0.0.1:11437/healthz"); err == nil {
		resp.Body.Close()
		t.Fatal("old listen address must be closed after rebind")
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Listen != newAddr {
		t.Fatalf("persisted listen = %q, want %q", loaded.Listen, newAddr)
	}
}

func TestSetProviderAPIKeyPersists(t *testing.T) {
	app, cfgPath := setupApp(t)
	if err := app.SetProviderAPIKey("deepseek", "sk-test-123"); err != nil {
		t.Fatal(err)
	}
	if got := app.runtimes["deepseek"].APIKeyValue(); got != "sk-test-123" {
		t.Fatalf("runtime key not updated, got %q", got)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Providers["deepseek"].APIKey != "sk-test-123" {
		t.Fatalf("persisted provider key = %q", loaded.Providers["deepseek"].APIKey)
	}
	// 状态视图绝不回显上游密钥。
	st := app.GetState()
	for _, p := range st.Providers {
		for _, m := range p.Models {
			if m.PublicID == "sk-test-123" || m.ID == "sk-test-123" {
				t.Fatal("provider key leaked into state view")
			}
		}
	}
	if err := app.SetProviderAPIKey("nope", "x"); err == nil {
		t.Fatal("unknown provider must error")
	}
	if err := app.SetProviderAPIKey("deepseek", ""); err != nil {
		t.Fatal(err)
	}
	loaded, _ = config.Load(cfgPath)
	if loaded.Providers["deepseek"].APIKey != "" {
		t.Fatalf("cleared key must persist empty, got %q", loaded.Providers["deepseek"].APIKey)
	}
}

func TestProviderAPIKeyStatusView(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("OPENCODE_GO_API_KEY", "")
	t.Setenv("OPENCODE_API_KEY", "")
	app, _ := setupApp(t)

	ds := findProvider(t, app.GetState(), "deepseek")
	if ds.APIKeySet || ds.APIKeyFromEnv != "" {
		t.Fatalf("initial deepseek key status = set:%v env:%q", ds.APIKeySet, ds.APIKeyFromEnv)
	}
	if got, err := app.GetProviderAPIKey("deepseek"); err != nil || got != "" {
		t.Fatalf("initial GetProviderAPIKey = %q, %v", got, err)
	}
	t.Setenv("DEEPSEEK_API_KEY", "env-secret-key")
	ds = findProvider(t, app.GetState(), "deepseek")
	if !ds.APIKeySet || ds.APIKeyFromEnv != "DEEPSEEK_API_KEY" {
		t.Fatalf("env key status = set:%v env:%q", ds.APIKeySet, ds.APIKeyFromEnv)
	}
	if got, err := app.GetProviderAPIKey("deepseek"); err != nil || got != "env-secret-key" {
		t.Fatalf("env GetProviderAPIKey = %q, %v", got, err)
	}
	raw, err := json.Marshal(app.GetState())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "env-secret-key") {
		t.Fatal("environment provider key leaked into state JSON")
	}

	if err := app.SetProviderAPIKey("deepseek", "config-secret-key"); err != nil {
		t.Fatal(err)
	}
	ds = findProvider(t, app.GetState(), "deepseek")
	if !ds.APIKeySet || ds.APIKeyFromEnv != "" {
		t.Fatalf("configured key should take precedence = set:%v env:%q", ds.APIKeySet, ds.APIKeyFromEnv)
	}
	if got, err := app.GetProviderAPIKey("deepseek"); err != nil || got != "config-secret-key" {
		t.Fatalf("configured GetProviderAPIKey = %q, %v", got, err)
	}
	raw, _ = json.Marshal(app.GetState())
	if strings.Contains(string(raw), "config-secret-key") {
		t.Fatal("configured provider key leaked into state JSON")
	}

	if err := app.SetProviderAPIKey("deepseek", ""); err != nil {
		t.Fatal(err)
	}
	ds = findProvider(t, app.GetState(), "deepseek")
	if !ds.APIKeySet || ds.APIKeyFromEnv != "DEEPSEEK_API_KEY" {
		t.Fatalf("cleared config key should fall back to env = set:%v env:%q", ds.APIKeySet, ds.APIKeyFromEnv)
	}
	if got, err := app.GetProviderAPIKey("deepseek"); err != nil || got != "env-secret-key" {
		t.Fatalf("fallback GetProviderAPIKey = %q, %v", got, err)
	}
	if _, err := app.GetProviderAPIKey("nope"); err == nil {
		t.Fatal("unknown provider should fail GetProviderAPIKey")
	}

	opencode := findProvider(t, app.GetState(), "opencode-go")
	if opencode.APIKeySet || opencode.APIKeyFromEnv != "" {
		t.Fatalf("initial opencode key status = set:%v env:%q", opencode.APIKeySet, opencode.APIKeyFromEnv)
	}
	t.Setenv("OPENCODE_API_KEY", "opencode-fallback-key")
	opencode = findProvider(t, app.GetState(), "opencode-go")
	if !opencode.APIKeySet || opencode.APIKeyFromEnv != "OPENCODE_API_KEY" {
		t.Fatalf("opencode fallback env status = set:%v env:%q", opencode.APIKeySet, opencode.APIKeyFromEnv)
	}
}

func TestHarnessAutoSyncOptions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(home, "state"))
	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("DSH_HOME", home)
	cfgPath := filepath.Join(home, "config.json")
	doc := map[string]any{
		"listen": "127.0.0.1:11437",
		"providers": map[string]any{
			"deepseek":     map[string]any{"enabled": false},
			"opencode-go":  map[string]any{"enabled": false},
			"workbuddy":    map[string]any{"enabled": false, "type": "workbuddy"},
			"workbuddy-ai": map[string]any{"enabled": false, "type": "workbuddy"},
		},
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	catalogPath := filepath.Join(codexHome, "custom-models.json")
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte("model_catalog_json = '"+catalogPath+"'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	codexSentinel := `{"models":[{"slug":"codex-sentinel"}]}`
	dshPath := filepath.Join(home, "provider-gateway.patch.yml")
	dshSentinel := "# dsh-sentinel\n"
	if err := os.WriteFile(catalogPath, []byte(codexSentinel), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dshPath, []byte(dshSentinel), 0644); err != nil {
		t.Fatal(err)
	}

	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	app.reg.ReplaceProvider("workbuddy", []registry.Model{{
		Provider: "workbuddy", ID: "hy4std", Format: registry.FormatOpenAI,
		Price: registry.ParsePriceTag(map[string]any{"credits": "x0.29", "free": false}),
	}})
	// 默认所有 harness 自动同步关闭：目录变化不应覆盖任一导出文件。
	for _, name := range []string{"deepseek", "opencode-go", "workbuddy", "workbuddy-ai"} {
		if rt := app.runtimes[name]; rt != nil {
			if _, err := rt.RefreshCatalog(); err == nil {
				_ = err
			}
		}
	}
	rawCodex, _ := os.ReadFile(catalogPath)
	rawDsh, _ := os.ReadFile(dshPath)
	if string(rawCodex) != codexSentinel || string(rawDsh) != dshSentinel {
		t.Fatalf("auto sync should be off by default: codex=%s dsh=%s", rawCodex, rawDsh)
	}
	for _, h := range app.GetState().Harnesses {
		if h.AutoSyncEnabled {
			t.Fatalf("harness %s auto sync should be off by default", h.ID)
		}
	}

	// 仅开启 codex：只更新 codex 文件，dsh 文件保持不变。
	if err := app.SetHarnessAutoSync("codex", true); err != nil {
		t.Fatal(err)
	}
	rawCodex, _ = os.ReadFile(catalogPath)
	rawDsh, _ = os.ReadFile(dshPath)
	if !strings.Contains(string(rawCodex), "workbuddy/hy4std (x0.29)") || string(rawDsh) != dshSentinel {
		t.Fatalf("codex-only sync wrong: codex=%s dsh=%s", rawCodex, rawDsh)
	}
	byID := map[string]bool{}
	for _, h := range app.GetState().Harnesses {
		byID[h.ID] = h.AutoSyncEnabled
	}
	if !byID["codex"] || byID["dsh"] {
		t.Fatalf("per-harness sync state wrong: %+v", byID)
	}

	// 全部开启：两个 harness 都更新，且重启后偏好保留。
	if err := app.SetAllHarnessAutoSync(true); err != nil {
		t.Fatal(err)
	}
	rawDsh, _ = os.ReadFile(dshPath)
	if strings.Contains(string(rawDsh), "dsh-sentinel") || !strings.Contains(string(rawDsh), "workbuddy/hy4std") {
		t.Fatalf("dsh auto sync did not write: %s", rawDsh)
	}
	reloaded, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range reloaded.GetState().Harnesses {
		if !h.AutoSyncEnabled {
			t.Fatalf("harness %s auto sync preference did not persist", h.ID)
		}
	}

	// 全部关闭：偏好持久化，且后续目录变化不覆盖文件。
	if err := app.SetAllHarnessAutoSync(false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalogPath, []byte(codexSentinel), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dshPath, []byte(dshSentinel), 0644); err != nil {
		t.Fatal(err)
	}
	app.reg.ReplaceProvider("workbuddy", []registry.Model{{
		Provider: "workbuddy", ID: "hy4std", Format: registry.FormatOpenAI,
		Price: registry.ParsePriceTag(map[string]any{"credits": "x0.99", "free": false}),
	}})
	app.maybeSyncHarnessesLocked()
	rawCodex, _ = os.ReadFile(catalogPath)
	rawDsh, _ = os.ReadFile(dshPath)
	if string(rawCodex) != codexSentinel || string(rawDsh) != dshSentinel {
		t.Fatalf("auto sync off must not overwrite files: codex=%s dsh=%s", rawCodex, rawDsh)
	}
	reloaded2, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range reloaded2.GetState().Harnesses {
		if h.AutoSyncEnabled {
			t.Fatalf("harness %s should stay off after reload", h.ID)
		}
	}
}

func TestModelDisplayNameAliasKeepsIDRoutingAndPrice(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(dir, "state"))
	t.Setenv("CODEX_HOME", t.TempDir())
	cfgPath := filepath.Join(dir, "config.json")
	doc := map[string]any{
		"listen": "127.0.0.1:11437",
		"providers": map[string]any{
			"workbuddy":    map[string]any{"enabled": true, "models": []string{"glm-5.3"}},
			"deepseek":     map[string]any{"enabled": false},
			"opencode-go":  map[string]any{"enabled": false},
			"workbuddy-ai": map[string]any{"enabled": false, "type": "workbuddy"},
		},
	}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(cfgPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	app.runtimes["workbuddy"].SetModelsForTest([]registry.Model{{
		Provider: "workbuddy", ID: "glm-5.3", Format: registry.FormatOpenAI,
		Price: registry.ParsePriceTag(map[string]any{"credits": "x0.69", "free": false}),
	}})
	app.syncProviderLocked("workbuddy")
	if _, err := app.Registry().Resolve("workbuddy/glm-5.3"); err != nil {
		t.Fatalf("catalog stub not in registry: %v", err)
	}
	if err := app.SetModelDisplayName("workbuddy/glm-5.3", "主力模型"); err != nil {
		t.Fatal(err)
	}
	st := app.GetState()
	wb := findProvider(t, st, "workbuddy")
	var got ModelView
	for _, m := range wb.Models {
		if m.ID == "glm-5.3" {
			got = m
		}
	}
	if got.DisplayName != "主力模型 (x0.69)" || got.DisplayAlias != "主力模型" || got.Price != "x0.69" {
		t.Fatalf("model view = %+v", got)
	}
	if got.PublicID != "workbuddy/glm-5.3" {
		t.Fatalf("public id changed: %q", got.PublicID)
	}
	if _, err := app.Registry().Resolve("workbuddy/glm-5.3"); err != nil {
		t.Fatalf("real id no longer resolvable: %v", err)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ModelDisplayNames["workbuddy/glm-5.3"] != "主力模型" {
		t.Fatalf("alias not persisted: %v", loaded.ModelDisplayNames)
	}
	catalog, err := renderCodexCatalog(app.reg.Models(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(catalog), `"display_name": "主力模型 (x0.69)"`) ||
		!strings.Contains(string(catalog), `"slug": "workbuddy/glm-5.3"`) {
		t.Fatalf("codex catalog wrong: %s", catalog)
	}
	if err := app.SetModelDisplayName("workbuddy/glm-5.3", ""); err != nil {
		t.Fatal(err)
	}
	wb = findProvider(t, app.GetState(), "workbuddy")
	for _, m := range wb.Models {
		if m.ID == "glm-5.3" && m.DisplayName != "workbuddy/glm-5.3 (x0.69)" {
			t.Fatalf("clearing alias failed: %+v", m)
		}
	}
	loaded, _ = config.Load(cfgPath)
	if len(loaded.ModelDisplayNames) != 0 {
		t.Fatalf("cleared alias still persisted: %v", loaded.ModelDisplayNames)
	}
	if err := app.SetModelDisplayName("workbuddy/missing", "x"); err == nil {
		t.Fatal("unknown model must be rejected")
	}
}

// 重启应用后，持久化别名应在初始化阶段就注入注册表与导出文件，
// 不必等用户再次编辑别名。
func TestModelDisplayNameRestoredOnNew(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(dir, "state"))
	t.Setenv("CODEX_HOME", t.TempDir())
	cfgPath := filepath.Join(dir, "config.json")
	doc := map[string]any{
		"listen": "127.0.0.1:11437",
		"providers": map[string]any{
			"deepseek":     map[string]any{"enabled": true, "models": []string{"deepseek-flash"}},
			"workbuddy":    map[string]any{"enabled": false, "type": "workbuddy"},
			"opencode-go":  map[string]any{"enabled": false},
			"workbuddy-ai": map[string]any{"enabled": false, "type": "workbuddy"},
		},
		"modelDisplayNames": map[string]string{"deepseek/deepseek-flash": "deepseek/v4-flash"},
	}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(cfgPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	app.runtimes["deepseek"].SetModelsForTest([]registry.Model{{
		Provider: "deepseek", ID: "deepseek-flash", Format: registry.FormatOpenAI,
		Price: registry.ParsePriceTag(map[string]any{"credits": "x0.03", "free": false}),
	}})
	app.syncProviderLocked("deepseek")
	st := app.GetState()
	ds := findProvider(t, st, "deepseek")
	if len(ds.Models) != 1 || ds.Models[0].DisplayName != "deepseek/v4-flash (x0.03)" {
		t.Fatalf("restored display name = %+v", ds.Models)
	}
	catalog, err := renderCodexCatalog(app.reg.Models(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(catalog), `"display_name": "deepseek/v4-flash (x0.03)"`) {
		t.Fatalf("codex catalog missing alias: %s", catalog)
	}
	dsh, err := renderDSHExport(app.reg.Models(), app.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dsh), `name: "deepseek/v4-flash (x0.03)"`) ||
		!strings.Contains(string(dsh), `id: "deepseek/deepseek-flash"`) {
		t.Fatalf("dsh export missing alias: %s", dsh)
	}
}

// 展示别名应允许设置在当前未勾选/停用渠道的模型上：
// GUI 编辑的是 GetState 展示的完整目录，而非 LiveModels 的激活子集。
func TestModelDisplayNameAllowsDisabledModel(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(dir, "state"))
	t.Setenv("CODEX_HOME", t.TempDir())
	cfgPath := filepath.Join(dir, "config.json")
	doc := map[string]any{
		"listen": "127.0.0.1:11437",
		"providers": map[string]any{
			"deepseek":     map[string]any{"enabled": true, "models": []string{"other"}},
			"workbuddy":    map[string]any{"enabled": false, "type": "workbuddy"},
			"opencode-go":  map[string]any{"enabled": false},
			"workbuddy-ai": map[string]any{"enabled": false, "type": "workbuddy"},
		},
	}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(cfgPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	app.runtimes["deepseek"].SetModelsForTest([]registry.Model{
		{Provider: "deepseek", ID: "deepseek-flash", Format: registry.FormatOpenAI},
		{Provider: "deepseek", ID: "other", Format: registry.FormatOpenAI},
	})
	st := app.GetState()
	ds := findProvider(t, st, "deepseek")
	var found bool
	for _, m := range ds.Models {
		if m.PublicID == "deepseek/deepseek-flash" && !m.Enabled {
			found = true
		}
	}
	if !found {
		t.Fatal("disabled model should still be visible in GetState")
	}
	if err := app.SetModelDisplayName("deepseek/deepseek-flash", "flash"); err != nil {
		t.Fatalf("disabled model alias rejected: %v", err)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ModelDisplayNames["deepseek/deepseek-flash"] != "flash" {
		t.Fatalf("alias not persisted: %v", loaded.ModelDisplayNames)
	}
	ds = findProvider(t, app.GetState(), "deepseek")
	for _, m := range ds.Models {
		if m.PublicID == "deepseek/deepseek-flash" && (m.DisplayName != "flash" || m.DisplayAlias != "flash") {
			t.Fatalf("display name not updated: %+v", m)
		}
	}
}
