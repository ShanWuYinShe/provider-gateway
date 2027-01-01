package desktopapp

import (
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// Codex 的目录 schema 强制要求 supported_reasoning_levels，
// 少了或改了都会直接影响模型在 Codex 里的可选档位，所以必须一起比对。
func TestCompareCodexCatalogChecksReasoning(t *testing.T) {
	models := []*registry.Model{
		{Provider: "wb", ID: "m1", ContextWindow: 960000, Reasoning: true, ReasoningLevels: []string{"low", "high"}},
	}
	cfg := &config.Config{}
	loaded := map[string]codexLoadedModel{
		"wb/m1": {
			displayName:           models[0].DisplayName(),
			contextWindow:         960000,
			maxContextWindow:      960000,
			reasoningEfforts:      []string{"low", "high"},
			defaultReasoningLevel: "high",
		},
	}
	checked, issues, _ := compareCodexCatalog(models, cfg, loaded)
	if checked != 1 || len(issues) != 0 {
		t.Fatalf("一致时不该报差异：checked=%d issues=%v", checked, issues)
	}

	// Codex 读到的档位少了一个：必须报出来。
	loaded["wb/m1"] = codexLoadedModel{
		displayName:           models[0].DisplayName(),
		contextWindow:         960000,
		maxContextWindow:      960000,
		reasoningEfforts:      []string{"low"},
		defaultReasoningLevel: "high",
	}
	_, issues, _ = compareCodexCatalog(models, cfg, loaded)
	if len(issues) != 1 || !strings.Contains(issues[0], "推理档位") {
		t.Fatalf("推理档位差异没报出来：%v", issues)
	}

	// 默认档位不一致：也要报出来。
	loaded["wb/m1"] = codexLoadedModel{
		displayName:           models[0].DisplayName(),
		contextWindow:         960000,
		maxContextWindow:      960000,
		reasoningEfforts:      []string{"low", "high"},
		defaultReasoningLevel: "medium",
	}
	_, issues, _ = compareCodexCatalog(models, cfg, loaded)
	if len(issues) != 1 || !strings.Contains(issues[0], "默认推理档位") {
		t.Fatalf("默认推理档位差异没报出来：%v", issues)
	}

	// 档位顺序不同不算差异。
	loaded["wb/m1"] = codexLoadedModel{
		displayName:           models[0].DisplayName(),
		contextWindow:         960000,
		maxContextWindow:      960000,
		reasoningEfforts:      []string{"high", "low"},
		defaultReasoningLevel: "high",
	}
	_, issues, _ = compareCodexCatalog(models, cfg, loaded)
	if len(issues) != 0 {
		t.Fatalf("顺序不同不该算差异：%v", issues)
	}
}

// 上游只声明 off 时，Codex 侧写的是空的档位列表（该字段是必需的），
// 导出表要如实标出「无推理档位」，不能和「沿用客户端目录」混为一谈。
func TestCodexExportRowsMarkEmptyReasoning(t *testing.T) {
	models := []*registry.Model{
		{Provider: "p", ID: "off-only", ContextWindow: 960000, Reasoning: true, ReasoningLevels: []string{"off"}},
		{Provider: "p", ID: "with-levels", ContextWindow: 960000, Reasoning: true, ReasoningLevels: []string{"low"}},
	}
	rows := codexExportRows(models, &config.Config{})
	if len(rows) != 2 {
		t.Fatalf("行数 = %d, want 2", len(rows))
	}
	if !rows[0].ReasoningEmpty || len(rows[0].ReasoningLevels) != 0 {
		t.Fatalf("只声明 off 的行 = %+v, want 空的档位列表", rows[0])
	}
	if rows[1].ReasoningEmpty || strings.Join(rows[1].ReasoningLevels, ",") != "low" {
		t.Fatalf("有档位的行 = %+v, want [low]", rows[1])
	}
	// 文件里确实写的是空列表。
	out, err := renderCodexCatalog(models, "", &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"supported_reasoning_levels": []`) {
		t.Fatalf("文件里没有写空的档位列表：\n%s", out)
	}
}
