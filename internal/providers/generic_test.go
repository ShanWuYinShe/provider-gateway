package providers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func discoveryServer(t *testing.T, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Errorf("discovery path = %s", r.URL.Path)
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			io.WriteString(w, `{"error":"boom"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[
			{"id":"test/static","context_length":555,"architecture":{"modality":"text->text"}},
			{"id":"test/new-one","context_length":2000,"architecture":{"modality":"text+image->text","input_modalities":["text","image"]},"supported_parameters":["reasoning","tools"],"supported_reasoning_levels":["low","max","persistent"],"top_provider":{"context_length":2000,"max_completion_tokens":777}},
			{"id":"","context_length":10}
		]}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func waitForModel(t *testing.T, reg *registry.Registry, publicID string) *registry.Model {
	t.Helper()
	for i := 0; i < 50; i++ {
		if m, err := reg.Resolve(publicID); err == nil {
			return m
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("model %s never appeared in registry", publicID)
	return nil
}

func TestGenericStaticCatalogAndDiscovery(t *testing.T) {
	up := discoveryServer(t, http.StatusOK)
	cfg := &config.Config{
		Listen: "127.0.0.1:0",
		ModelDisplayNames: map[string]string{
			"genx/test/static":  "主力静态",
			"genx/test/new-one": "发现模型",
		},
		Providers: map[string]config.ProviderConfig{
			"genx": {
				Type:    "openai-compatible",
				BaseURL: up.URL,
				APIKey:  "test-key",
				Catalog: []config.ModelCatalogEntry{
					{ID: "test/static", Format: "anthropic", ContextWindow: 999, MaxTokens: 111, Input: []string{"text", "image"}, Reasoning: true},
				},
			},
		},
	}
	reg, runtimes, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	rt := runtimes["genx"]
	// 静态条目立即可见且元数据不被发现结果覆盖。
	m := waitForModel(t, reg, "genx/test/static")
	if m.Format != registry.FormatAnthropic || m.ContextWindow != 999 || m.MaxTokens != 111 || !m.Reasoning {
		t.Fatalf("static entry overwritten by discovery: %+v", m)
	}
	if m.PublicID() != "genx/test/static" || m.DisplayAlias != "主力静态" {
		t.Fatalf("static display alias wrong: %+v", m)
	}
	// 发现的新模型_defaults 合理。
	nm := waitForModel(t, reg, "genx/test/new-one")
	if nm.Format != registry.FormatOpenAI || nm.BaseURL != up.URL || nm.ContextWindow != 2000 || nm.MaxTokens != 777 {
		t.Fatalf("discovered model wrong: %+v", nm)
	}
	if len(nm.Input) != 2 || nm.Input[1] != "image" || !nm.Reasoning || strings.Join(nm.ReasoningLevels, ",") != "low,max,persistent" {
		t.Fatalf("discovered modalities/reasoning wrong: %+v", nm)
	}
	if nm.PublicID() != "genx/test/new-one" || nm.DisplayAlias != "发现模型" {
		t.Fatalf("discovered display alias wrong: %+v", nm)
	}
	if _, ok := nm.BaseFor(registry.FormatAnthropic); ok {
		t.Fatal("generic discovered model must only support openai native")
	}
	// 激活过滤只影响 LiveModels，不影响 AllModels（桌面端需要全量可勾选）。
	pc := cfg.Providers["genx"]
	pc.Models = []string{"test/static"}
	cfg.Providers["genx"] = pc
	rt.SetConfig(pc)
	if got := rt.LiveModels(); len(got) != 1 || got[0].ID != "test/static" {
		t.Fatalf("LiveModels filter = %v", got)
	}
	if got := rt.AllModels(); len(got) < 2 {
		t.Fatalf("AllModels must include discovered models, got %d", len(got))
	}
}

func TestGenericDiscoveryFailureKeepsStatic(t *testing.T) {
	up := discoveryServer(t, http.StatusInternalServerError)
	cfg := &config.Config{
		Listen: "127.0.0.1:0",
		Providers: map[string]config.ProviderConfig{
			"genx": {
				Type:    "openai-compatible",
				BaseURL: up.URL,
				APIKey:  "test-key",
				Catalog: []config.ModelCatalogEntry{{ID: "test/static", ContextWindow: 999}},
			},
		},
	}
	_, runtimes, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	rt := runtimes["genx"]
	if _, err := rt.RefreshCatalog(); err == nil {
		t.Fatal("failed discovery must return error")
	}
	if got := rt.AllModels(); len(got) != 1 || got[0].ID != "test/static" || got[0].ContextWindow != 999 {
		t.Fatalf("static catalog must survive discovery failure: %+v", got)
	}
}

func TestGenericPresetDefaultsAreReplacedByFetchedCatalog(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":[{"id":"deepseek-flash","context_length":12}]}`)
	}))
	t.Cleanup(up.Close)
	pc := config.ProviderConfig{
		Type: "custom", BaseURL: up.URL, ModelsURL: up.URL + "/models",
		Protocols: []string{"openai", "anthropic", "responses"},
	}
	p := newGenericProvider("deepseek", pc, "custom")
	if len(p.models()) < 2 {
		t.Fatalf("preset defaults missing from memory: %+v", p.models())
	}
	if _, err := p.refreshOnce(true); err != nil {
		t.Fatal(err)
	}
	models := p.models()
	if len(models) != 1 || models[0].ID != "deepseek-flash" {
		t.Fatalf("fetched list did not replace preset defaults: %+v", models)
	}
	if models[0].ContextWindow != 1000000 {
		t.Fatalf("matching preset metadata was not retained: %+v", models[0])
	}
}

func TestOpenRouterPresetRefreshDiscoversModelsWhileDisabled(t *testing.T) {
	up := discoveryServer(t, http.StatusOK)
	disabled := false
	cfg := &config.Config{
		Listen: "127.0.0.1:0",
		Providers: map[string]config.ProviderConfig{
			"openrouter": {
				Type:      "custom",
				BaseURL:   up.URL,
				ModelsURL: up.URL + "/models",
				Protocols: []string{"openai"},
				Catalog:   []config.ModelCatalogEntry{{ID: "meta/muse-ember-1.1:free"}},
				Enabled:   &disabled,
			},
		},
	}
	reg, runtimes, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	rt := runtimes["openrouter"]
	t.Cleanup(rt.Stop)
	n, err := rt.RefreshCatalog()
	if err != nil {
		t.Fatalf("refresh OpenRouter catalog: %v", err)
	}
	if n < 3 {
		t.Fatalf("OpenRouter catalog count = %d, want seed + discovered models", n)
	}
	found := false
	for _, m := range rt.AllModels() {
		if m.ID == "test/new-one" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("discovered OpenRouter model missing: %+v", rt.AllModels())
	}
	if _, err := reg.Resolve("openrouter/test/new-one"); err == nil {
		t.Fatal("手动刷新停用渠道时不得把模型写入路由注册表")
	}
}

func TestGenericEntryDefaults(t *testing.T) {
	m := genericEntryModel("genx", "https://example.com/v1/", config.ModelCatalogEntry{ID: "a/b"})
	if m.Format != registry.FormatOpenAI || m.BaseURL != "https://example.com/v1" || len(m.Input) != 1 || m.Input[0] != "text" {
		t.Fatalf("defaults wrong: %+v", m)
	}
	m2 := genericEntryModel("genx", "https://example.com/v1", config.ModelCatalogEntry{ID: "c", Format: "responses", BaseURL: "https://other.example.com/v2/"})
	if m2.Format != registry.FormatResponses || m2.BaseURL != "https://other.example.com/v2" {
		t.Fatalf("explicit entry wrong: %+v", m2)
	}
	if !strings.HasSuffix(strings.TrimRight(m2.BaseURL, "/"), "/v2") {
		t.Fatalf("base trim wrong: %q", m2.BaseURL)
	}
	m3 := genericEntryModel("genx", "https://example.com/v1", config.ModelCatalogEntry{
		ID: "gpt-test", Format: "responses",
		ReasoningLevels: []string{" Low ", "high", "persistent", "low"},
	})
	if m3.Format != registry.FormatResponses || !m3.Reasoning ||
		strings.Join(m3.ReasoningLevels, ",") != "low,high,persistent" {
		t.Fatalf("reasoningLevels defaults/normalization wrong: %+v", m3)
	}
}
