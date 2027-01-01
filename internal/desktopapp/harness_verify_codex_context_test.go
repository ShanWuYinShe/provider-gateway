package desktopapp

import (
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func TestParseCodexConfigTOMLModelContextWindow(t *testing.T) {
	cases := []struct {
		name string
		toml string
		want int
	}{
		{"没设", "model = \"x\"\n", 0},
		{"顶层整数", "model_context_window = 123456\n", 123456},
		{"带行尾注释", "model_context_window = 123456  # 手动指定\n", 123456},
		{"数字带下划线", "model_context_window = 123_456\n", 123456},
		{"段里的不算顶层", "[desktop]\nmodel_context_window = 123456\n", 0},
		{"不是整数", "model_context_window = \"123456\"\n", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := parseCodexConfigTOML([]byte(c.toml)).ModelContextWindow
			if got != c.want {
				t.Fatalf("ModelContextWindow = %d, want %d", got, c.want)
			}
		})
	}
}

func TestCodexEffectiveContextWindow(t *testing.T) {
	cases := []struct {
		name                          string
		override, exported, max, want int
	}{
		{"没覆盖就用导出的值", 0, 300000, 960000, 300000},
		{"覆盖生效", 123456, 300000, 960000, 123456},
		{"覆盖被上限截断", 2000000, 300000, 960000, 960000},
		{"没有上限就不截断", 2000000, 300000, 0, 2000000},
		{"没覆盖也没有导出值", 0, 0, 960000, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := codexEffectiveContextWindow(c.override, c.exported, c.max)
			if got != c.want {
				t.Fatalf("codexEffectiveContextWindow(%d,%d,%d) = %d, want %d",
					c.override, c.exported, c.max, got, c.want)
			}
		})
	}
}

func TestCodexContextWindowWiringIssue(t *testing.T) {
	rows := []codexContextWindowRow{
		{Slug: "p/a", Exported: 300000, Effective: 123456},
		{Slug: "p/b", Exported: 960000, Effective: 123456},
	}
	msg := codexContextWindowWiringIssue(123456, rows)
	if msg == "" {
		t.Fatal("覆盖值与导出值不一致时应该有接线提示")
	}
	// 提示只说清「有几个模型的档位会被盖掉」：不出现具体数值，
	// 上下文大小是渠道管理里设置的字段，导出页不重复显示它。
	for _, want := range []string{"model_context_window", "2 个模型"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("提示里少了 %q：%s", want, msg)
		}
	}
	for _, unwanted := range []string{"123456", "300000", "960000"} {
		if strings.Contains(msg, unwanted) {
			t.Fatalf("提示里不该出现上下文大小 %q：%s", unwanted, msg)
		}
	}
	if msg := codexContextWindowWiringIssue(0, rows); msg != "" {
		t.Fatalf("配置里没设覆盖时不该有提示：%s", msg)
	}
	same := []codexContextWindowRow{{Slug: "p/a", Exported: 300000, Effective: 300000}}
	if msg := codexContextWindowWiringIssue(300000, same); msg != "" {
		t.Fatalf("覆盖值与导出值一致时不该有提示：%s", msg)
	}
	if msg := codexContextWindowWiringIssue(123456, nil); msg == "" {
		t.Fatal("算不出每个模型的值时也应该说明覆盖存在")
	}
}

func TestCodexContextWindowRows(t *testing.T) {
	m := &registry.Model{Provider: "p", ID: "a", ContextWindow: 960000, ContextWindows: []int{300000, 600000, 960000}}
	cfg := &config.Config{Desktop: config.DesktopConfig{ModelContextWindows: map[string]int{"p/a": 300000}}}

	rows := codexContextWindowRows([]*registry.Model{m}, cfg, nil, 0)
	if len(rows) != 1 {
		t.Fatalf("rows = %#v, want 1 行", rows)
	}
	if rows[0].Exported != 300000 || rows[0].Effective != 300000 {
		t.Fatalf("row = %#v, want Exported=300000 Effective=300000", rows[0])
	}

	rows = codexContextWindowRows([]*registry.Model{m}, cfg, nil, 123456)
	if rows[0].Effective != 123456 {
		t.Fatalf("覆盖后 Effective = %d, want 123456", rows[0].Effective)
	}

	// 目录里的上限更小时，覆盖值按它截断。
	loaded := map[string]codexLoadedModel{"p/a": {maxContextWindow: 200000}}
	rows = codexContextWindowRows([]*registry.Model{m}, cfg, loaded, 500000)
	if rows[0].Effective != 200000 {
		t.Fatalf("Effective = %d, want 200000", rows[0].Effective)
	}
}
