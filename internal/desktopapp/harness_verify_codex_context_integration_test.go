package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// TestVerifyCodexCatalogRealCLI 端到端跑一次真实客户端校验：
// 用应用自己的渲染函数写出模型目录，用真实的 Codex CLI 读它，
// 再确认「配置里的 model_context_window 会盖掉导出值」这条接线提示确实出现。
//
// 这一层覆盖在 Codex 的目录输出里看不出来（debug models 只渲染目录），
// 所以只能由我们自己算——这个测试守的就是那条算式与真实配置的配合。
func TestVerifyCodexCatalogRealCLI(t *testing.T) {
	if _, ok := codexCLIBinary(); !ok {
		t.Skip("本机没有 Codex CLI，跳过真实客户端校验")
	}
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)

	m := &registry.Model{
		Provider:        "p",
		ID:              "a",
		ContextWindow:   960000,
		ContextWindows:  []int{300000, 960000},
		ReasoningLevels: []string{"medium"},
	}
	models := []*registry.Model{m}
	chosen := map[string]int{"p/a": 300000}
	cfg := &config.Config{Desktop: config.DesktopConfig{ModelContextWindows: chosen}}

	catalogPath := filepath.Join(home, defaultCodexCatalogFileName)
	data, err := renderCodexCatalog(models, catalogPath, cfg)
	if err != nil {
		t.Fatalf("渲染模型目录失败：%v", err)
	}
	if err := os.WriteFile(catalogPath, data, 0o644); err != nil {
		t.Fatalf("写模型目录失败：%v", err)
	}

	configPath := filepath.Join(home, "config.toml")
	base := "http://127.0.0.1:9/v1"
	writeConfig := func(override string) {
		text := strings.Join([]string{
			"model = \"p/a\"",
			"model_provider = \"provider-gateway\"",
			"model_catalog_json = \"" + catalogPath + "\"",
			override,
			"",
			"[model_providers.provider-gateway]",
			"name = \"provider-gateway\"",
			"base_url = \"" + base + "\"",
			"wire_api = \"responses\"",
			"",
		}, "\n")
		if err := os.WriteFile(configPath, []byte(text), 0o644); err != nil {
			t.Fatalf("写配置失败：%v", err)
		}
	}
	snap := codexVerifySnapshot{
		models:            models,
		chosen:            chosen,
		applied:           config.HarnessApplyConfig{ExportPath: catalogPath, ConfigPath: configPath},
		hasApplied:        true,
		exportPaths:       []string{catalogPath},
		configPath:        configPath,
		appliedConfigPath: configPath,
		catalogPath:       catalogPath,
		baseURL:           base,
	}

	// 没有覆盖时：真实 CLI 读到我们写的目录，字段一致，也不该有覆盖提示。
	writeConfig("")
	res := verifyCodexCatalog(snap)
	t.Logf("真实 CLI 校验：%s（issues=%v wiring=%v）", res.Summary, res.Issues, res.Wiring)
	if res.Status != harnessVerifyOK {
		t.Fatalf("状态 = %q（%s），issues=%v wiring=%v", res.Status, res.Summary, res.Issues, res.Wiring)
	}
	if msg := findWiring(res.Wiring, "model_context_window"); msg != "" {
		t.Fatalf("配置里没设覆盖时不该有这条提示：%s", msg)
	}

	// 设了覆盖时：Codex 目录输出照样一致（它只看目录），
	// 但运行时生效的是覆盖值——这条提示必须出现。
	writeConfig("model_context_window = 123456")
	res = verifyCodexCatalog(snap)
	msg := findWiring(res.Wiring, "model_context_window")
	if msg == "" {
		t.Fatalf("配置里设了 model_context_window，接线提示里却没有：%v", res.Wiring)
	}
	for _, want := range []string{"model_context_window", "1 个模型"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("提示里少了 %q：%s", want, msg)
		}
	}
	// 导出页不显示上下文大小：提示里不该出现具体数值。
	for _, unwanted := range []string{"123456", "300000"} {
		if strings.Contains(msg, unwanted) {
			t.Fatalf("提示里不该出现上下文大小 %q：%s", unwanted, msg)
		}
	}
}

// findWiring 在接线提示里找包含关键字的那一条；找不到返回空串。
func findWiring(wiring []string, keyword string) string {
	for _, w := range wiring {
		if strings.Contains(w, keyword) {
			return w
		}
	}
	return ""
}
