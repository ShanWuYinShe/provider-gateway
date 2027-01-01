package desktopapp

import (
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func TestResolveModelContext(t *testing.T) {
	m := &registry.Model{
		Provider: "wb", ID: "m1", ContextWindow: 960000,
		ContextWindows: []int{300000, 600000, 960000},
	}
	cases := []struct {
		chosen     int
		wantChosen int
		wantMax    int
		comment    string
	}{
		{0, 960000, 960000, "没有选择时回落到模型上限"},
		{300000, 300000, 960000, "选中的档位直接生效"},
		{600000, 600000, 960000, "选中的中间档位直接生效"},
		{524288, 960000, 960000, "选的值已不在候选内时回落到模型上限"},
	}
	for _, c := range cases {
		cfg := &config.Config{Desktop: config.DesktopConfig{ModelContextWindows: map[string]int{}}}
		if c.chosen != 0 {
			cfg.Desktop.ModelContextWindows[m.PublicID()] = c.chosen
		}
		plan := resolveModelContext(cfg, *m)
		if plan.Chosen != c.wantChosen || plan.Max != c.wantMax {
			t.Fatalf("resolveModelContext(chosen=%d) = %d/%d, want %d/%d（%s）",
				c.chosen, plan.Chosen, plan.Max, c.wantChosen, c.wantMax, c.comment)
		}
	}
}

func TestResolveModelContextSingleOption(t *testing.T) {
	m := &registry.Model{Provider: "openai", ID: "m1", ContextWindow: 1000000}
	plan := resolveModelContext(nil, *m)
	if plan.Chosen != 1000000 || plan.Max != 1000000 {
		t.Fatalf("single option plan = %d/%d, want 1000000/1000000", plan.Chosen, plan.Max)
	}
}

func TestCodexCatalogPerModelContextWindow(t *testing.T) {
	m := &registry.Model{
		Provider: "openai", ID: "m1", ContextWindow: 960000,
		ContextWindows: []int{300000, 600000, 960000}, Input: []string{"text"},
	}
	cfg := &config.Config{Desktop: config.DesktopConfig{ModelContextWindows: map[string]int{"openai/m1": 300000}}}

	info := buildCodexModelInfo(m, 1, nil, cfg)
	if got := info["context_window"]; got != 300000 {
		t.Fatalf("context_window = %#v, want 300000（选定的默认值）", got)
	}
	if got := info["max_context_window"]; got != 960000 {
		t.Fatalf("max_context_window = %#v, want 960000（模型上限）", got)
	}

	// 没有为该模型选择时，两个字段都取模型上限。
	info = buildCodexModelInfo(m, 1, nil, &config.Config{})
	if got := info["context_window"]; got != 960000 {
		t.Fatalf("default context_window = %#v, want 960000", got)
	}
}

func TestDSHExportPerModelContextWindow(t *testing.T) {
	models := []*registry.Model{{
		Provider: "openai", ID: "m1", ContextWindow: 960000,
		ContextWindows: []int{300000, 600000, 960000},
	}}
	cfg := &config.Config{
		Listen:  "127.0.0.1:11435",
		Desktop: config.DesktopConfig{ModelContextWindows: map[string]int{"openai/m1": 600000}},
	}
	raw, err := renderDSHExport(models, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "contextWindow: 600000") {
		t.Fatalf("导出内容缺少选定的档位：%s", raw)
	}
}

// 模型从上游目录里消失后，它选定的上下文大小必须一起被清理：
// 既不该继续留在配置里，也不该影响其它渠道的同名键。
func TestReconcileRemovesStaleModelContextWindow(t *testing.T) {
	app, cfgPath := setupApp(t)
	defer app.StopBackgroundWrites()

	ds := findProvider(t, app.GetState(), "deepseek")
	if len(ds.Models) == 0 {
		t.Fatal("deepseek 渠道没有模型")
	}
	model := ds.Models[0]
	if err := app.SetModelContextWindow(model.PublicID, model.Context); err != nil {
		t.Fatalf("设置上下文大小被拒: %v", err)
	}

	app.mu.Lock()
	app.cfg.Desktop.ModelContextWindows["deepseek/gone-model"] = 300000
	app.cfg.Desktop.ModelContextWindows["other/keep-me"] = 300000
	app.mu.Unlock()

	if err := app.reconcileCatalogConfigLocked("deepseek"); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.Desktop.ModelContextWindows["deepseek/gone-model"]; ok {
		t.Fatalf("已失效模型的上下文大小仍留在配置里: %v", loaded.Desktop.ModelContextWindows)
	}
	if loaded.Desktop.ModelContextWindows[model.PublicID] != model.Context {
		t.Fatalf("有效模型的上下文大小被误删: %v", loaded.Desktop.ModelContextWindows)
	}
	if loaded.Desktop.ModelContextWindows["other/keep-me"] != 300000 {
		t.Fatalf("其它渠道的上下文大小被误删: %v", loaded.Desktop.ModelContextWindows)
	}
}
