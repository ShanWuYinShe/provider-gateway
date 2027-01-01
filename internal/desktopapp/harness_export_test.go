package desktopapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func setupHarnessTestApp(t *testing.T) (*App, string, string) {
	t.Helper()
	codexHome, cfgPath := setupCodexHome(t)
	dshHome := t.TempDir()
	t.Setenv("DSH_HOME", dshHome)
	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	return app, codexHome, dshHome
}

func TestHarnessExportViews(t *testing.T) {
	app, codexHome, dshHome := setupHarnessTestApp(t)
	st := app.GetState()
	if len(st.Harnesses) != 2 {
		t.Fatalf("harness views = %d, want 2", len(st.Harnesses))
	}
	byID := map[string]HarnessExportView{}
	for _, h := range st.Harnesses {
		byID[h.ID] = h
	}
	codex, ok := byID["codex"]
	if !ok {
		t.Fatal("missing codex harness")
	}
	if codex.Name != "Codex" || codex.Format != "JSON" || codex.DefaultPath != filepath.Join(codexHome, defaultCodexCatalogFileName) || codex.FileName != defaultCodexCatalogFileName {
		t.Fatalf("codex harness view = %+v", codex)
	}
	if codex.ConfigPath != filepath.Join(codexHome, "config.toml") {
		t.Fatalf("codex config path = %q, want %q", codex.ConfigPath, filepath.Join(codexHome, "config.toml"))
	}
	if !strings.Contains(codex.Hint, codex.DefaultPath) || !strings.Contains(codex.Hint, codex.ConfigPath) {
		t.Fatalf("codex hint should use the resolved OS paths, got %q", codex.Hint)
	}
	if strings.Contains(codex.Hint, "~/.codex") {
		t.Fatalf("codex view should not mix hardcoded unix paths: %q", codex.Hint)
	}
	if codex.ModelCount != st.EnabledCount {
		t.Fatalf("codex model count = %d, enabled = %d", codex.ModelCount, st.EnabledCount)
	}
	dsh, ok := byID["dsh"]
	if !ok {
		t.Fatal("missing dsh harness")
	}
	if dsh.Format != "YAML" || dsh.DefaultPath != filepath.Join(dshHome, "provider-gateway.patch.yml") {
		t.Fatalf("dsh harness view = %+v", dsh)
	}
	if dsh.ModelCount != st.EnabledCount {
		t.Fatalf("dsh model count = %d, enabled = %d", dsh.ModelCount, st.EnabledCount)
	}
}

func TestHarnessExportViewsFollowCustomConfiguredCatalog(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	custom := filepath.Join(codexHome, "custom-catalog.json")
	configToml := "model_catalog_json = " + codexTOMLPath(custom) + "\n"
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}
	st := app.GetState()
	var codex HarnessExportView
	for _, h := range st.Harnesses {
		if h.ID == "codex" {
			codex = h
		}
	}
	if codex.DefaultPath != custom || codex.FileName != filepath.Base(custom) {
		t.Fatalf("codex custom view = %+v, want default %s", codex, custom)
	}
	if codex.ConfigPath != filepath.Join(codexHome, "config.toml") {
		t.Fatalf("codex config path = %q", codex.ConfigPath)
	}
	if !strings.Contains(codex.Hint, custom) || !strings.Contains(codex.Hint, filepath.Join(codexHome, defaultCodexCatalogFileName)) {
		t.Fatalf("codex custom hint = %q", codex.Hint)
	}
}

func TestExportHarnessCodexEnabledOnlyAndTemplate(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	if err := app.SetEnabledModels("deepseek", []string{"deepseek-v4-pro"}); err != nil {
		t.Fatal(err)
	}
	st := app.GetState()
	target := filepath.Join(t.TempDir(), "nested", "models.json")
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		t.Fatal(err)
	}
	template := []byte(`{"models":[{"slug":"legacy","base_instructions":"KEEP CODEX PROMPT"}]}`)
	if err := os.WriteFile(target, template, 0644); err != nil {
		t.Fatal(err)
	}
	res, err := app.ExportHarness("codex", target)
	if err != nil {
		t.Fatal(err)
	}
	if res.ID != "codex" || res.Path != target || res.ModelCount != st.EnabledCount || res.Bytes == 0 {
		t.Fatalf("export result = %+v, want count %d", res, st.EnabledCount)
	}
	models, rawModels := readCodexTestModels(t, target)
	if len(models) != st.EnabledCount {
		t.Fatalf("exported models = %d, want %d", len(models), st.EnabledCount)
	}
	var sawPro, sawOpenCode bool
	for _, m := range models {
		if m.Slug == "deepseek/deepseek-flash" {
			t.Fatalf("disabled model exported: %s", m.Slug)
		}
		if m.Slug == "deepseek/deepseek-v4-pro" {
			sawPro = true
			if m.BaseInstructions != "KEEP CODEX PROMPT" {
				t.Fatalf("template instructions not preserved: %q", m.BaseInstructions)
			}
		}
		if strings.HasPrefix(m.Slug, "opencode-go/") {
			sawOpenCode = true
		}
	}
	if !sawPro || !sawOpenCode {
		t.Fatalf("missing expected enabled model: pro=%v opencode=%v", sawPro, sawOpenCode)
	}
	if len(rawModels) > 0 {
		if _, ok := rawModels[0]["supported_reasoning_levels"]; !ok {
			t.Fatalf("codex export missing supported_reasoning_levels")
		}
	}

	// 空路径时使用 Codex 默认目录。
	if err := app.SetEnabledModels("opencode-go", []string{"deepseek-v4.1-flash"}); err != nil {
		t.Fatal(err)
	}
	res, err = app.ExportHarness("codex", "")
	if err != nil {
		t.Fatal(err)
	}
	wantDefault := filepath.Join(os.Getenv("CODEX_HOME"), defaultCodexCatalogFileName)
	if res.Path != wantDefault || res.ModelCount != len(app.Registry().Models()) {
		t.Fatalf("default export = %+v, want path %s", res, wantDefault)
	}
	if _, err := os.Stat(wantDefault); err != nil {
		t.Fatalf("default export file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("CODEX_HOME"), "models.json")); !os.IsNotExist(err) {
		t.Fatalf("default export must not create Codex models.json: %v", err)
	}
}

func TestExportHarnessCodexDoesNotBorrowTemplateFromConfiguredCatalog(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	configured := filepath.Join(codexHome, "configured-models.json")
	configToml := "model_catalog_json = \"" + configured + "\"\n"
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}
	template := []byte(`{"models":[{"slug":"configured","base_instructions":"SHOULD NOT BE BORROWED"}]}`)
	if err := os.WriteFile(configured, template, 0644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "fresh-models.json")
	if _, err := app.ExportHarness("codex", target); err != nil {
		t.Fatal(err)
	}
	_, rawModels := readCodexTestModels(t, target)
	if len(rawModels) > 0 {
		want := `"SHOULD NOT BE BORROWED"`
		if got := string(rawModels[0]["base_instructions"]); got == want {
			t.Fatalf("export borrowed template from configured catalog instead of target")
		}
	}
	if got, err := os.ReadFile(configured); err != nil || !strings.Contains(string(got), "SHOULD NOT BE BORROWED") {
		t.Fatalf("configured catalog changed: %q, %v", got, err)
	}
}

func TestExportHarnessDSHEnabledOnlyAndFormat(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	if err := app.SetEnabledModels("deepseek", []string{"deepseek-v4-pro"}); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "provider-gateway.patch.yml")
	res, err := app.ExportHarness("dsh", target)
	if err != nil {
		t.Fatal(err)
	}
	st := app.GetState()
	if res.ID != "dsh" || res.ModelCount != st.EnabledCount || res.Bytes == 0 {
		t.Fatalf("dsh export result = %+v, want count %d", res, st.EnabledCount)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"- insert:",
		"id: \"llm-pi-ai-provider-gateway\"",
		"name: \"@deepseek-ai/dsh-llm-pi-ai/provider\"",
		"provider: \"provider-gateway\"",
		"api: \"openai-completions\"",
		"baseURL: \"http://127.0.0.1:11437/v1\"",
		"id: \"deepseek/deepseek-v4-pro\"",
		"reasoningEfforts:",
		"\"max\": \"max\"",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("dsh export missing %q:\n%s", want, text[:minInt(len(text), 1200)])
		}
	}
	if strings.Contains(text, "deepseek/deepseek-flash") {
		t.Fatalf("disabled model exported to dsh file")
	}
	// 网关没设密钥时没有可引用的凭据，这时才退回请求头形式：
	// pi-ai 既没有密钥、又找不到这个头时会拒绝发请求。
	if strings.Contains(text, "apiKeyEnv") {
		t.Fatalf("没有网关密钥时不该引用凭据：\n%s", text)
	}
	if !strings.Contains(text, "Authorization: \"Bearer unused\"") {
		t.Fatalf("没有网关密钥时该写占位的 Authorization 头：\n%s", text)
	}
	if strings.Contains(text, "\"off\"") {
		t.Fatalf("off level should not be exported")
	}

	if err := app.SetGatewayAPIKey("sk-secret-test"); err != nil {
		t.Fatal(err)
	}
	target2 := filepath.Join(t.TempDir(), "with-key.patch.yml")
	if _, err := app.ExportHarness("dsh", target2); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(target2)
	text = string(raw)
	// 补丁里只写凭据名，不写网关密钥：
	// 密钥放在 DSH 自己的凭据文件里，补丁可以随手复制、传阅。
	if !strings.Contains(text, "apiKeyEnv: \"PROVIDER_GW_API_KEY\"") {
		t.Fatalf("dsh export missing the credential reference:\n%s", text)
	}
	if strings.Contains(text, "sk-secret-test") {
		t.Fatalf("导出里不该出现网关密钥：\n%s", text)
	}
	info, err := os.Stat(target2)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("带网关密钥的导出文件权限 = %o, want 600", info.Mode().Perm())
	}
}

func TestRenderDSHExportEdges(t *testing.T) {
	models := []*registry.Model{
		{
			Provider: "acme", ID: "plain", ContextWindow: 0, MaxTokens: 8192,
			Input:           []string{"image", "audio", "text", "image"},
			ReasoningLevels: []string{"low", "off", "bogus", "max", "ultra", "persistent", "low"},
		},
		{
			Provider: "acme", ID: "vision", Format: registry.FormatOpenAI,
			ContextWindow: 131072, Input: nil,
		},
	}
	raw, err := renderDSHExport(models, &config.Config{Listen: "0.0.0.0:11435"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"baseURL: \"http://127.0.0.1:11435/v1\"",
		"id: \"acme/plain\"",
		"maxTokens: 8192",
		"input: [\"image\", \"text\"]",
		"\"low\": \"low\"",
		"\"max\": \"max\"",
		"id: \"acme/vision\"",
		"contextWindow: 131072",
		"input: [\"text\"]",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("render missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "bogus") || strings.Contains(text, "\"audio\"") ||
		strings.Contains(text, "\"off\"") || strings.Contains(text, "\"ultra\"") || strings.Contains(text, "\"persistent\"") {
		t.Fatalf("render kept unsupported values:\n%s", text)
	}
	if strings.Contains(text, "contextWindow: 0") {
		t.Fatalf("zero contextWindow should be omitted")
	}
	// acme/plain has reasoning levels and must not get reasoningEfforts: false or off.
	if strings.Count(text, "reasoningEfforts:") != 1 {
		t.Fatalf("expected one reasoningEfforts block:\n%s", text)
	}
}

func TestExportHarnessErrorsAndPaths(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	if _, err := app.ExportHarness("nope", ""); err == nil {
		t.Fatal("unknown harness should fail")
	}
	if _, err := app.ExportHarness("codex", "relative/models.json"); err == nil || !strings.Contains(err.Error(), "绝对路径") {
		t.Fatalf("relative path error = %v", err)
	}
	if _, err := app.ExportHarness("codex", t.TempDir()); err == nil || !strings.Contains(err.Error(), "目录") {
		t.Fatalf("directory target error = %v", err)
	}
	if err := app.SetAllModelsEnabled("deepseek", false); err != nil {
		t.Fatal(err)
	}
	if err := app.SetAllModelsEnabled("opencode-go", false); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ExportHarness("codex", filepath.Join(t.TempDir(), "models.json")); err == nil || !strings.Contains(err.Error(), "没有已启用的模型") {
		t.Fatalf("empty models error = %v", err)
	}
	if _, err := app.ExportHarness("dsh", filepath.Join(t.TempDir(), "patch.yml")); err == nil || !strings.Contains(err.Error(), "没有已启用的模型") {
		t.Fatalf("empty models dsh error = %v", err)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	got, err := resolveHarnessExportPath("~/exports/models.json")
	if err != nil || got != filepath.Join(home, "exports", "models.json") {
		t.Fatalf("tilde path = %q, %v", got, err)
	}
	if _, err := resolveHarnessExportPath(""); err == nil {
		t.Fatal("empty path should fail")
	}
	t.Setenv("DSH_HOME", "~/dsh-home")
	if got := dshHome(); got != filepath.Join(home, "dsh-home") {
		t.Fatalf("dshHome tilde = %q", got)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// 防止 JSON 导出结果字段在未来被误删。
func TestHarnessExportViewJSONShape(t *testing.T) {
	v := HarnessExportView{ID: "codex", Name: "Codex", Format: "JSON", ModelCount: 1, ConfigPath: "/tmp/config.toml"}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"id"`, `"name"`, `"format"`, `"defaultPath"`, `"modelCount"`, `"configPath"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("HarnessExportView JSON missing %s: %s", key, raw)
		}
	}
}

func TestRenderDSHExportUsesDisplayAlias(t *testing.T) {
	models := []*registry.Model{
		{Provider: "deepseek", ID: "deepseek-flash", Format: registry.FormatOpenAI,
			Price:        registry.ParsePriceTag(map[string]any{"credits": "x0.03", "free": false}),
			DisplayAlias: "主力快闪"},
	}
	raw, err := renderDSHExport(models, &config.Config{Listen: "127.0.0.1:11435"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		`id: "deepseek/deepseek-flash"`,
		`name: "主力快闪 (x0.03)"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("render missing %q:\n%s", want, text)
		}
	}
}
