package desktopapp

import (
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func TestCompareCodexCatalog(t *testing.T) {
	models := []*registry.Model{
		{Provider: "wb", ID: "m1", ContextWindow: 960000, ContextWindows: []int{300000, 600000, 960000}},
		{Provider: "wb", ID: "m2", ContextWindow: 1000000},
	}
	cfg := &config.Config{Desktop: config.DesktopConfig{ModelContextWindows: map[string]int{"wb/m1": 300000}}}

	loaded := map[string]codexLoadedModel{
		"wb/m1": {displayName: models[0].DisplayName(), contextWindow: 300000, maxContextWindow: 960000},
		"wb/m2": {displayName: models[1].DisplayName(), contextWindow: 1000000, maxContextWindow: 1000000},
	}
	checked, issues, fieldDiffModels := compareCodexCatalog(models, cfg, loaded)
	if checked != 2 || len(issues) != 0 || len(fieldDiffModels) != 0 {
		t.Fatalf("compareCodexCatalog = %d checked, %v, %v fieldDiffModels", checked, issues, fieldDiffModels)
	}

	// 窗口被 Codex 读成了别的值：要记下条数，但不能在导出页逐条显示它的大小
	//（上下文大小属于渠道管理的设置，导出页只汇总条数）。
	loaded["wb/m1"] = codexLoadedModel{displayName: models[0].DisplayName(), contextWindow: 960000, maxContextWindow: 960000}
	checked, issues, fieldDiffModels = compareCodexCatalog(models, cfg, loaded)
	if checked != 2 || len(issues) != 0 || len(fieldDiffModels) != 1 || fieldDiffModels[0] != "wb/m1" {
		t.Fatalf("窗口对不上时只该点名模型：checked=%d issues=%v models=%v", checked, issues, fieldDiffModels)
	}

	// 模型没被 Codex 加载：也要报出来。
	loaded["wb/m1"] = codexLoadedModel{displayName: models[0].DisplayName(), contextWindow: 300000, maxContextWindow: 960000}
	delete(loaded, "wb/m2")
	checked, issues, fieldDiffModels = compareCodexCatalog(models, cfg, loaded)
	if checked != 1 || len(issues) != 1 || len(fieldDiffModels) != 0 || !strings.Contains(issues[0], "没有出现在") {
		t.Fatalf("missing model not reported: checked=%d issues=%v", checked, issues)
	}

	// 展示名不一致同样要报出来。
	loaded["wb/m2"] = codexLoadedModel{displayName: "别的名字", contextWindow: 1000000, maxContextWindow: 1000000}
	_, issues, _ = compareCodexCatalog(models, cfg, loaded)
	if len(issues) != 1 || !strings.Contains(issues[0], "展示名") {
		t.Fatalf("display name mismatch not reported: %v", issues)
	}
}
