package desktopapp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"providergateway/internal/checkin"
	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// keyPtr 让测试能直接构造 CustomEndpointInput.APIKey 指针（nil = 不改动）。
func keyPtr(s string) *string { return &s }

func customMockServer(t *testing.T) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, `{"data":[{"id":"m1","context_length":4096,"max_tokens":1024}]}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/quota") {
			io.WriteString(w, `{"remaining":42}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(up.Close)
	return up
}

func waitCustomModel(t *testing.T, app *App, provider, modelID string) ProviderView {
	t.Helper()
	for i := 0; i < 100; i++ {
		st := app.GetState()
		for _, p := range st.Providers {
			if p.Name != provider {
				continue
			}
			for _, m := range p.Models {
				if m.ID == modelID {
					return p
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("model %s/%s never appeared", provider, modelID)
	return ProviderView{}
}

func hasFormat(formats []string, want string) bool {
	for _, f := range formats {
		if f == want {
			return true
		}
	}
	return false
}

func TestCustomEndpointCRUD(t *testing.T) {
	app, cfgPath := setupApp(t)
	up := customMockServer(t)
	in := CustomEndpointInput{
		APIKey: keyPtr("sk-custom"), BaseURL: up.URL + "/api/v1",
		Protocols:    []string{"openai", "anthropic"},
		ProtocolURLs: map[string]string{"anthropic": up.URL + "/anthropic"},
		ModelsURL:    up.URL + "/custom/models", QuotaURL: up.URL + "/quota",
		QuotaFormat: &config.QuotaFormat{Unit: "USD", Remaining: "data.remaining", Total: "data.total"},
	}
	if err := app.AddCustomEndpoint("acme", in); err != nil {
		t.Fatal(err)
	}
	pv := waitCustomModel(t, app, "acme", "m1")
	if pv.Type != "custom" || pv.Endpoint == nil || pv.Endpoint.BaseURL != in.BaseURL || pv.Endpoint.ModelsURL != in.ModelsURL || !pv.Endpoint.APIKeySet {
		t.Fatalf("custom provider view = %+v endpoint=%+v", pv, pv.Endpoint)
	}
	if strings.Join(pv.Endpoint.Protocols, ",") != "openai,anthropic" || pv.Endpoint.ProtocolURLs["anthropic"] != in.ProtocolURLs["anthropic"] {
		t.Fatalf("endpoint protocols/urls = %+v", pv.Endpoint)
	}
	if pv.Endpoint.QuotaFormat == nil || pv.Endpoint.QuotaFormat.Unit != "USD" || pv.Endpoint.QuotaFormat.Remaining != "data.remaining" {
		t.Fatalf("endpoint quotaFormat = %+v", pv.Endpoint.QuotaFormat)
	}
	m := pv.Models[0]
	if !hasFormat(m.Formats, "openai") || !hasFormat(m.Formats, "anthropic") || hasFormat(m.Formats, "responses") {
		t.Fatalf("custom model formats = %v", m.Formats)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	pc := loaded.Providers["acme"]
	if pc.Type != "custom" || pc.APIKey != "sk-custom" || pc.ModelsURL != in.ModelsURL || loaded.Listen != "127.0.0.1:11437" {
		t.Fatalf("persisted custom provider = %+v", pc)
	}
	if pc.QuotaFormat == nil || pc.QuotaFormat.Total != "data.total" {
		t.Fatalf("persisted quotaFormat = %+v", pc.QuotaFormat)
	}
	if err := app.SetProviderAPIKey("acme", "sk-new"); err != nil {
		t.Fatal(err)
	}
	// 编辑协议/URL 时保留密钥、enabled 状态和模型勾选。
	if err := app.SetModelEnabled("acme", "m1", false); err != nil {
		t.Fatal(err)
	}
	if err := app.UpdateCustomEndpoint("acme", CustomEndpointInput{
		BaseURL: up.URL + "/v2", Protocols: []string{"responses"}, ModelsURL: up.URL + "/v2/models",
	}); err != nil {
		t.Fatal(err)
	}
	pv = waitCustomModel(t, app, "acme", "m1")
	if !hasFormat(pv.Models[0].Formats, "responses") || hasFormat(pv.Models[0].Formats, "openai") {
		t.Fatalf("updated formats = %v", pv.Models[0].Formats)
	}
	if pv.Models[0].Enabled {
		t.Fatal("model enabled state must be preserved across endpoint edit")
	}
	if !pv.Endpoint.APIKeySet || pv.Endpoint.BaseURL != up.URL+"/v2" || pv.Endpoint.QuotaURL != "" || pv.Endpoint.QuotaFormat != nil {
		t.Fatalf("update lost endpoint/key: %+v", pv.Endpoint)
	}
	if got := app.runtimes["acme"].APIKeyValue(); got != "sk-new" {
		t.Fatalf("api key after update = %q", got)
	}
	if err := app.DeleteCustomEndpoint("acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Registry().Resolve("acme/m1"); err == nil {
		t.Fatal("deleted custom endpoint still resolves")
	}
	loaded, _ = config.Load(cfgPath)
	if _, ok := loaded.Providers["acme"]; ok {
		t.Fatal("deleted custom endpoint still persisted")
	}
}

// TestUpdateCustomEndpointAPIKeySemantics 验证 CustomEndpointInput.APIKey 的指针语义：
// nil = 保留原密钥；空串 = 清除；非空 = 覆盖。
func TestUpdateCustomEndpointAPIKeySemantics(t *testing.T) {
	app, _ := setupApp(t)
	up := customMockServer(t)
	in := CustomEndpointInput{
		APIKey: keyPtr("sk-1"), BaseURL: up.URL + "/api/v1",
		Protocols: []string{"openai"}, ModelsURL: up.URL + "/custom/models",
	}
	if err := app.AddCustomEndpoint("acme", in); err != nil {
		t.Fatal(err)
	}
	base := CustomEndpointInput{
		BaseURL: up.URL + "/v2", Protocols: []string{"openai"}, ModelsURL: up.URL + "/v2/models",
	}
	// nil：只改地址，密钥保持不变。
	if err := app.UpdateCustomEndpoint("acme", base); err != nil {
		t.Fatal(err)
	}
	if got := app.runtimes["acme"].APIKeyValue(); got != "sk-1" {
		t.Fatalf("api key after nil update = %q, want sk-1", got)
	}
	// 空串：清除密钥。
	clear := base
	clear.APIKey = keyPtr("")
	if err := app.UpdateCustomEndpoint("acme", clear); err != nil {
		t.Fatal(err)
	}
	if got := app.runtimes["acme"].APIKeyValue(); got != "" {
		t.Fatalf("api key after clear = %q, want empty", got)
	}
	// 非空：覆盖密钥。
	set := base
	set.APIKey = keyPtr("sk-2")
	if err := app.UpdateCustomEndpoint("acme", set); err != nil {
		t.Fatal(err)
	}
	if got := app.runtimes["acme"].APIKeyValue(); got != "sk-2" {
		t.Fatalf("api key after overwrite = %q, want sk-2", got)
	}
}

// TestCustomEndpointInheritsPresetQuotaAuth 验证「默认（跟随预设）」保存后运行期立刻生效：
// 渠道名与内置预设同名、地址一致时，空串要补成预设的额度鉴权写法（智谱监控接口用裸 key）。
func TestCustomEndpointInheritsPresetQuotaAuth(t *testing.T) {
	app, cfgPath := setupApp(t)
	up := customMockServer(t)
	preset := config.BuiltinPresets["zhipu"]
	if preset.QuotaAuth != "raw" {
		t.Fatalf("zhipu preset quotaAuth = %q, want raw", preset.QuotaAuth)
	}
	in := CustomEndpointInput{
		APIKey: keyPtr("zhipu-key"), BaseURL: preset.BaseURL,
		Protocols: []string{"openai"}, ModelsURL: up.URL + "/custom/models",
		QuotaURL: up.URL + "/quota", QuotaFormat: preset.QuotaFormat,
	}
	if err := app.AddCustomEndpoint("zhipu", in); err != nil {
		t.Fatal(err)
	}
	rt := app.runtimes["zhipu"]
	if rt == nil || rt.Cfg.QuotaAuth != "raw" {
		t.Fatalf("runtime quotaAuth = %+v", rt)
	}
	st := app.GetState()
	for _, p := range st.Providers {
		if p.Name == "zhipu" {
			if p.Endpoint == nil || p.Endpoint.QuotaAuth != "raw" {
				t.Fatalf("endpoint quotaAuth = %+v", p.Endpoint)
			}
		}
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Providers["zhipu"].QuotaAuth; got != "raw" {
		t.Fatalf("persisted quotaAuth = %q, want raw", got)
	}
	// 再编辑一次（表单里仍留空），运行期不能退回 bearer。
	if err := app.UpdateCustomEndpoint("zhipu", in); err != nil {
		t.Fatal(err)
	}
	if got := app.runtimes["zhipu"].Cfg.QuotaAuth; got != "raw" {
		t.Fatalf("quotaAuth after update = %q, want raw", got)
	}
	// 用户自建地址时不该继承预设的裸 key（那属于另一台服务器）。
	if err := app.AddCustomEndpoint("zhipu", CustomEndpointInput{
		APIKey: keyPtr("k"), BaseURL: up.URL + "/api/v1", Protocols: []string{"openai"},
		ModelsURL: up.URL + "/custom/models",
	}); err == nil {
		t.Fatal("adding a duplicate channel must fail")
	}
}

func TestCatalogRefreshReconcilesPersistedModelsAndAliases(t *testing.T) {
	var catalogMu sync.Mutex
	catalogIDs := []string{"keep", "gone", "other"}
	catalogStatus := http.StatusOK
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		catalogMu.Lock()
		status := catalogStatus
		ids := append([]string(nil), catalogIDs...)
		catalogMu.Unlock()
		if status != http.StatusOK {
			w.WriteHeader(status)
			io.WriteString(w, `{"error":"temporary failure"}`)
			return
		}
		type model struct {
			ID string `json:"id"`
		}
		doc := struct {
			Data []model `json:"data"`
		}{}
		for _, id := range ids {
			doc.Data = append(doc.Data, model{ID: id})
		}
		_ = json.NewEncoder(w).Encode(doc)
	}))
	t.Cleanup(up.Close)

	dir := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", filepath.Join(dir, "state"))
	t.Setenv("CODEX_HOME", t.TempDir())
	cfgPath := filepath.Join(dir, "config.json")
	doc := map[string]any{
		"listen":    "127.0.0.1:11437",
		"providers": map[string]any{},
		"aliases": map[string]string{
			"keep-route": "acme/keep",
			"gone-route": "acme/gone",
		},
		"modelDisplayNames": map[string]string{
			"acme/keep":  "Keep display",
			"acme/gone":  "Gone display",
			"acme/other": "Other display",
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
	in := CustomEndpointInput{
		BaseURL: up.URL, Protocols: []string{"openai"}, ModelsURL: up.URL + "/models",
	}
	if err := app.AddCustomEndpoint("acme", in); err != nil {
		t.Fatal(err)
	}
	waitCustomModel(t, app, "acme", "gone")
	if _, err := app.RefreshCatalog("acme"); err != nil {
		t.Fatal(err)
	}
	firstLoaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(firstLoaded.Providers["acme"].Models, ","); got != "keep,gone,other" {
		t.Fatalf("all active models must be written explicitly after fetch, got %q", got)
	}
	if err := app.SetModelEnabled("acme", "gone", false); err != nil {
		t.Fatal(err)
	}
	if err := app.SetModelEnabled("acme", "other", false); err != nil {
		t.Fatal(err)
	}

	if err := app.DeleteCustomEndpoint("acme"); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ModelDisplayNames["acme/gone"] != "Gone display" ||
		loaded.Aliases["gone-route"] != "acme/gone" {
		t.Fatalf("provider deletion dropped aliases: display=%v routes=%v", loaded.ModelDisplayNames, loaded.Aliases)
	}

	if err := app.AddCustomEndpoint("acme", in); err != nil {
		t.Fatal(err)
	}
	readded := waitCustomModel(t, app, "acme", "gone")
	if _, err := app.RefreshCatalog("acme"); err != nil {
		t.Fatal(err)
	}
	keepAliasRestored := false
	for _, model := range readded.Models {
		if model.ID == "keep" && model.DisplayAlias == "Keep display" {
			keepAliasRestored = true
		}
	}
	if !keepAliasRestored {
		t.Fatalf("display alias was not restored after re-adding provider: %+v", readded.Models)
	}
	if err := app.SetModelEnabled("acme", "other", false); err != nil {
		t.Fatal(err)
	}

	catalogMu.Lock()
	catalogIDs = []string{"keep", "other"}
	catalogMu.Unlock()
	if _, err := app.RefreshCatalog("acme"); err != nil {
		t.Fatal(err)
	}
	loaded, err = config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	pc := loaded.Providers["acme"]
	if strings.Join(pc.Models, ",") != "keep" {
		t.Fatalf("persisted enabled models = %#v, want only keep", pc.Models)
	}
	if _, ok := loaded.ModelDisplayNames["acme/gone"]; ok {
		t.Fatalf("missing model display alias was kept: %v", loaded.ModelDisplayNames)
	}
	if loaded.ModelDisplayNames["acme/keep"] != "Keep display" ||
		loaded.ModelDisplayNames["acme/other"] != "Other display" {
		t.Fatalf("valid display aliases were lost: %v", loaded.ModelDisplayNames)
	}
	if _, ok := loaded.Aliases["gone-route"]; ok || loaded.Aliases["keep-route"] != "acme/keep" {
		t.Fatalf("routing aliases were not reconciled: %v", loaded.Aliases)
	}
	if _, err := app.Registry().Resolve("keep-route"); err != nil {
		t.Fatalf("valid routing alias stopped resolving: %v", err)
	}
	if _, err := app.Registry().Resolve("acme/gone"); err == nil {
		t.Fatal("removed model still resolves after successful catalog refresh")
	}
	if _, err := app.Registry().Resolve("gone-route"); err == nil {
		t.Fatal("removed routing alias still resolves")
	}

	// 拉取失败时保留现有配置；只有后续成功拿到新目录才继续清理。
	catalogMu.Lock()
	catalogStatus = http.StatusInternalServerError
	catalogMu.Unlock()
	app.mu.Lock()
	pc = app.cfg.Providers["acme"]
	pc.Models = []string{"keep", "ghost"}
	app.cfg.Providers["acme"] = pc
	app.cfg.ModelDisplayNames["acme/ghost"] = "Ghost display"
	app.cfg.Aliases["ghost-route"] = "acme/ghost"
	if err := app.saveLocked(); err != nil {
		app.mu.Unlock()
		t.Fatal(err)
	}
	app.mu.Unlock()
	if _, err := app.RefreshCatalog("acme"); err == nil {
		t.Fatal("failed catalog fetch must not reconcile config")
	}
	loaded, err = config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ModelDisplayNames["acme/ghost"] != "Ghost display" ||
		loaded.Aliases["ghost-route"] != "acme/ghost" ||
		strings.Join(loaded.Providers["acme"].Models, ",") != "keep,ghost" {
		t.Fatalf("failed fetch changed persisted config: %+v %v %v",
			loaded.Providers["acme"].Models, loaded.ModelDisplayNames, loaded.Aliases)
	}

	catalogMu.Lock()
	catalogStatus = http.StatusOK
	catalogMu.Unlock()
	if _, err := app.RefreshCatalog("acme"); err != nil {
		t.Fatal(err)
	}
	loaded, err = config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.ModelDisplayNames["acme/ghost"]; ok {
		t.Fatalf("stale display alias survived successful fetch: %v", loaded.ModelDisplayNames)
	}
	if _, ok := loaded.Aliases["ghost-route"]; ok {
		t.Fatalf("stale routing alias survived successful fetch: %v", loaded.Aliases)
	}
	if strings.Join(loaded.Providers["acme"].Models, ",") != "keep" {
		t.Fatalf("stale enabled model survived successful fetch: %#v", loaded.Providers["acme"].Models)
	}
}

func TestDeleteBuiltinProviderAndRestore(t *testing.T) {
	app, cfgPath := setupApp(t)
	hasProvider := func(st State, name string) (ProviderView, bool) {
		for _, p := range st.Providers {
			if p.Name == name {
				return p, true
			}
		}
		return ProviderView{}, false
	}
	if p, ok := hasProvider(app.GetState(), "opencode-go"); !ok || !p.IsBuiltin {
		t.Fatal("opencode-go should be shown as built-in preset")
	}
	if err := app.DeleteCustomEndpoint("opencode-go"); err != nil {
		t.Fatalf("delete built-in provider: %v", err)
	}
	st := app.GetState()
	if p, ok := hasProvider(st, "opencode-go"); ok {
		t.Fatalf("deleted built-in provider still in state: %+v", p)
	}
	for _, p := range st.Presets {
		if p.Name == "opencode-go" {
			if p.Added {
				t.Fatalf("deleted provider still listed as added: %+v", p)
			}
		}
	}
	if _, err := app.Registry().Resolve("opencode-go/gpt-5.2"); err == nil {
		t.Fatal("deleted built-in provider still resolves")
	}
	reloaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if pc, ok := reloaded.Providers["opencode-go"]; ok {
		t.Fatalf("deleted provider resurrected on reload: %+v", pc)
	}
	if _, ok := reloaded.Providers["deepseek"]; !ok {
		t.Fatal("other configured providers lost on reload")
	}
	if err := app.AddBuiltinProvider("opencode-go"); err != nil {
		t.Fatalf("restore built-in provider: %v", err)
	}
	if p, ok := hasProvider(app.GetState(), "opencode-go"); !ok || !p.IsBuiltin || !p.Enabled {
		t.Fatalf("restored built-in provider = %+v", p)
	}
	reloaded, err = config.Load(cfgPath)
	if err != nil || !reloaded.Providers["opencode-go"].IsEnabled() {
		t.Fatalf("restored provider not persisted: %+v, err=%v", reloaded, err)
	}
}

func TestDeleteAddedBuiltinPreset(t *testing.T) {
	app, cfgPath := setupApp(t)
	hasProvider := func(name string) (ProviderView, bool) {
		for _, x := range app.GetState().Providers {
			if x.Name == name {
				return x, true
			}
		}
		return ProviderView{}, false
	}
	if err := app.AddBuiltinProvider("ollama"); err != nil {
		t.Fatalf("add ollama: %v", err)
	}
	p, ok := hasProvider("ollama")
	if !ok || !p.IsBuiltin {
		t.Fatalf("ollama should be built-in: %+v", p)
	}
	if err := app.DeleteCustomEndpoint("ollama"); err != nil {
		t.Fatalf("delete ollama: %v", err)
	}
	if p, ok := hasProvider("ollama"); ok {
		t.Fatalf("deleted ollama still in state: %+v", p)
	}
	reloaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if pc, ok := reloaded.Providers["ollama"]; ok {
		t.Fatalf("deleted ollama persisted: %+v", pc)
	}
	for _, p := range app.GetState().Presets {
		if p.Name == "ollama" && p.Added {
			t.Fatal("deleted ollama still listed as added preset")
		}
	}
	if err := app.AddBuiltinProvider("ollama"); err != nil {
		t.Fatalf("re-add ollama: %v", err)
	}
	if p, ok := hasProvider("ollama"); !ok || !p.IsBuiltin {
		t.Fatalf("re-added ollama = %+v", p)
	}
	reloaded, err = config.Load(cfgPath)
	if err != nil || reloaded.Providers["ollama"].BaseURL == "" {
		t.Fatalf("re-added ollama not persisted: %+v, err=%v", reloaded, err)
	}
}

func TestDeleteWorkBuddyProviderAndRestore(t *testing.T) {
	app, cfgPath := setupApp(t)
	checkinPath := filepath.Join(t.TempDir(), "checkin-state.json")
	if err := os.WriteFile(checkinPath, []byte(`{"version":1,"providers":{"workbuddy":{"day":"2026-12-28","status":"claimed","credit":100}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	app.checkinSvc = checkin.New(app.checkinTargets, checkinPath)
	hasProvider := func(name string) (ProviderView, bool) {
		for _, p := range app.GetState().Providers {
			if p.Name == name {
				return p, true
			}
		}
		return ProviderView{}, false
	}
	if p, ok := hasProvider("workbuddy"); !ok || !p.IsWorkBuddy {
		t.Fatalf("workbuddy should be present: %+v", p)
	}
	if err := app.DeleteCustomEndpoint("workbuddy"); err != nil {
		t.Fatalf("delete workbuddy: %v", err)
	}
	if p, ok := hasProvider("workbuddy"); ok {
		t.Fatalf("deleted workbuddy still in state: %+v", p)
	}
	if p := findProvider(t, app.GetState(), "workbuddy-ai"); !p.IsWorkBuddy {
		t.Fatalf("other workbuddy channel disturbed: %+v", p)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if pc, ok := loaded.Providers["workbuddy"]; ok {
		t.Fatalf("deleted workbuddy resurrected on reload: %+v", pc)
	}
	if _, ok := app.checkinSvc.Lookup("workbuddy"); ok {
		t.Fatal("checkin state for deleted workbuddy not cleared")
	}
	raw, err := os.ReadFile(checkinPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Providers map[string]any `json:"providers"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.Providers["workbuddy"]; ok {
		t.Fatal("deleted workbuddy checkin state still persisted")
	}
	if err := app.AddBuiltinProvider("workbuddy"); err != nil {
		t.Fatalf("restore workbuddy: %v", err)
	}
	if p, ok := hasProvider("workbuddy"); !ok || !p.IsWorkBuddy || !p.Enabled {
		t.Fatalf("restored workbuddy = %+v", p)
	}
	loaded, err = config.Load(cfgPath)
	if err != nil || loaded.Providers["workbuddy"].Type != "workbuddy" || !loaded.Providers["workbuddy"].IsEnabled() {
		t.Fatalf("restored workbuddy not persisted: %+v, err=%v", loaded, err)
	}
}

func TestDeleteProviderStopsCheckinRunner(t *testing.T) {
	app, _ := setupApp(t)
	app.runtimes["workbuddy"].SetModelsForTest([]registry.Model{{ID: "glm-5.3"}})
	app.checkinSvc = checkin.New(app.checkinTargets, filepath.Join(t.TempDir(), "checkin-state.json"))
	if err := app.DeleteCustomEndpoint("workbuddy"); err != nil {
		t.Fatal(err)
	}
	for _, target := range app.checkinTargets() {
		if target.Provider == "workbuddy" {
			t.Fatal("deleted workbuddy still registered as checkin target")
		}
	}
}

func TestValidateCustomEndpointName(t *testing.T) {
	for _, name := range []string{"acme", "Acme", "MiniMax", "a", "0", "a1._-b", strings.Repeat("a", 64)} {
		if err := validateCustomEndpointName(name); err != nil {
			t.Fatalf("valid name %q rejected: %v", name, err)
		}
	}
	for _, name := range []string{"", "Bad Name", "a/b", "a\\b", "-bad", ".bad", "_bad", "渠道", "a b", strings.Repeat("a", 65)} {
		if err := validateCustomEndpointName(name); err == nil {
			t.Fatalf("invalid name %q accepted", name)
		}
	}
}

func TestCustomEndpointValidation(t *testing.T) {
	app, _ := setupApp(t)
	up := customMockServer(t)
	valid := CustomEndpointInput{BaseURL: up.URL, Protocols: []string{"openai"}}
	for name, in := range map[string]CustomEndpointInput{
		"missing protocols":              {BaseURL: up.URL},
		"missing base":                   {Protocols: []string{"openai"}},
		"bad url":                        {BaseURL: "not a url", Protocols: []string{"openai"}},
		"bad model url":                  {BaseURL: up.URL, Protocols: []string{"openai"}, ModelsURL: "ftp://x/models"},
		"quota format without quota url": {BaseURL: up.URL, Protocols: []string{"openai"}, QuotaFormat: &config.QuotaFormat{Remaining: "data.x"}},
		"quota format with no field":     {BaseURL: up.URL, Protocols: []string{"openai"}, QuotaURL: up.URL + "/quota", QuotaFormat: &config.QuotaFormat{Unit: "USD"}},
		"quota format invalid path":      {BaseURL: up.URL, Protocols: []string{"openai"}, QuotaURL: up.URL + "/quota", QuotaFormat: &config.QuotaFormat{Remaining: "data..x"}},
	} {
		if err := app.AddCustomEndpoint("x", in); err == nil {
			t.Fatalf("%s: must reject", name)
		}
	}
	for _, name := range []string{"", "Bad Name", "a/b", "-bad"} {
		if err := app.AddCustomEndpoint(name, valid); err == nil {
			t.Fatalf("invalid name %q accepted", name)
		}
	}
	// 大小写字母都允许，且与已有渠道名按大小写区分。
	if err := app.AddCustomEndpoint("Acme", valid); err != nil {
		t.Fatalf("uppercase name rejected: %v", err)
	}
	if err := app.AddCustomEndpoint("acme", valid); err != nil {
		t.Fatalf("lowercase name rejected: %v", err)
	}
	if err := app.AddCustomEndpoint("deepseek", valid); err == nil {
		t.Fatal("existing provider name must be rejected")
	}
}

func TestCustomEndpointCRUDRunningGateway(t *testing.T) {
	app, _ := setupApp(t)
	up := customMockServer(t)
	if err := app.StartGateway(); err != nil {
		t.Fatal(err)
	}
	defer app.StopGateway()
	waitHealth(t, "127.0.0.1:11437")
	in := CustomEndpointInput{BaseURL: up.URL + "/api/v1", Protocols: []string{"openai", "anthropic"}, ModelsURL: up.URL + "/api/v1/models"}
	if err := app.AddCustomEndpoint("acme", in); err != nil {
		t.Fatal(err)
	}
	if !app.IsRunning() {
		t.Fatal("gateway stopped after add")
	}
	waitHealth(t, "127.0.0.1:11437")
	waitCustomModel(t, app, "acme", "m1")
	resp, err := http.Get("http://127.0.0.1:11437/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "acme/m1") {
		t.Fatalf("running gateway missing new model: %s", body)
	}
	if err := app.UpdateCustomEndpoint("acme", CustomEndpointInput{BaseURL: up.URL + "/v2", Protocols: []string{"openai"}, ModelsURL: up.URL + "/v2/models"}); err != nil {
		t.Fatal(err)
	}
	if !app.IsRunning() {
		t.Fatal("gateway stopped after update")
	}
	waitHealth(t, "127.0.0.1:11437")
	if err := app.DeleteCustomEndpoint("acme"); err != nil {
		t.Fatal(err)
	}
	if !app.IsRunning() {
		t.Fatal("gateway stopped after delete")
	}
	waitHealth(t, "127.0.0.1:11437")
	resp, err = http.Get("http://127.0.0.1:11437/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(body), "acme/m1") {
		t.Fatalf("deleted custom model still served: %s", body)
	}

}
