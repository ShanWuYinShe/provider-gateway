package desktopapp

import (
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// DSH 的 contextWindow 是「输入 + 输出合计」的上限，maxTokens 是每请求输出上限
// （DSH 会把它当默认 max_tokens 发出去）。
// 选的窗口比模型的输出上限还小时，这两个数放不下——导出时就不能再写 maxTokens。
func TestDSHMaxTokensToWrite(t *testing.T) {
	cases := []struct {
		name              string
		maxTokens, chosen int
		want              int
	}{
		{"没有声明输出上限", 0, 300000, 0},
		{"输出上限远小于窗口", 64000, 300000, 64000},
		{"输出上限正好等于窗口", 300000, 300000, 0},
		{"输出上限大于窗口", 393216, 300000, 0},
		{"没有窗口时照写", 393216, 0, 393216},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := dshMaxTokensToWrite(registry.Model{MaxTokens: c.maxTokens}, modelContextPlan{Chosen: c.chosen})
			if got != c.want {
				t.Fatalf("dshMaxTokensToWrite = %d, want %d", got, c.want)
			}
		})
	}
}

// 真实的坑：deepseek-v4.1-flash 的输出上限是 393216，却支持 300000 的窗口。
// 选了 300000 的窗口还写 maxTokens 的话，DSH 会发出一个比整个窗口还大的 max_tokens。
func TestDSHExportOmitsMaxTokensThatDoesNotFit(t *testing.T) {
	models := []*registry.Model{{
		Provider: "p", ID: "deepseek-v4.1-flash",
		ContextWindow: 1000000, ContextWindows: []int{300000, 600000, 1000000},
		MaxTokens: 393216,
	}}
	cfg := &config.Config{
		Listen:  "127.0.0.1:11435",
		Desktop: config.DesktopConfig{ModelContextWindows: map[string]int{"p/deepseek-v4.1-flash": 300000}},
	}
	raw, err := renderDSHExport(models, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "contextWindow: 300000") {
		t.Fatalf("导出内容缺少选定的档位：%s", raw)
	}
	if strings.Contains(string(raw), "maxTokens:") {
		t.Fatalf("窗口比输出上限还小时不该写 maxTokens：%s", raw)
	}

	// 换个大窗口：输出上限放得下，就照写。
	cfg.Desktop.ModelContextWindows["p/deepseek-v4.1-flash"] = 1000000
	raw, err = renderDSHExport(models, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "maxTokens: 393216") {
		t.Fatalf("窗口放得下时应该写 maxTokens：%s", raw)
	}
}

func TestDSHComposedModelsReadsMaxTokens(t *testing.T) {
	block := strings.Join([]string{
		`    - id: "llm-pi-ai-provider-gateway"`,
		`      name: "@deepseek-ai/dsh-llm-pi-ai/provider"`,
		`      config:`,
		`        provider: "provider-gateway"`,
		`        models:`,
		`          - id: "p/a"`,
		`            name: "A"`,
		`            contextWindow: 300000`,
		`            maxTokens: 64000`,
		"",
	}, "\n")
	got := dshComposedModels(block)
	m, ok := got["p/a"]
	if !ok {
		t.Fatalf("合成结果里没有 p/a：%v", got)
	}
	if !m.HasMaxTokens || m.MaxTokens != 64000 {
		t.Fatalf("maxTokens = %d（存在=%v），want 64000", m.MaxTokens, m.HasMaxTokens)
	}

	// 只差 maxTokens 的两份不算一致，差异说明里要提到输出上限。
	a := map[string]dshComposedModel{"p/a": {
		Name: "A", ContextWindow: 300000, HasContextWindow: true,
		MaxTokens: 64000, HasMaxTokens: true,
	}}
	b := map[string]dshComposedModel{"p/a": {
		Name: "A", ContextWindow: 300000, HasContextWindow: true,
		MaxTokens: 128000, HasMaxTokens: true,
	}}
	if sameDSHModels(a, b) {
		t.Fatal("只差 maxTokens 的两份不该算一致")
	}
	if diff := dshModelDiff(a, b); !strings.Contains(diff, "输出上限") {
		t.Fatalf("差异说明里没有输出上限：%s", diff)
	}
}

// 导出行里的输出上限必须与文件里实际写出来的一致：
// 输出上限放不进所选的上下文窗口时，文件里不写这个字段，
// 行里也不能说它有——指纹与预览都靠这行值，说谎就会让界面显示与文件对不上。
func TestDSHExportRowMaxTokensMatchesFile(t *testing.T) {
	m := &registry.Model{
		Provider: "p", ID: "m",
		ContextWindow: 1000000, ContextWindows: []int{300000, 1000000},
		MaxTokens: 393216,
	}
	cfg := &config.Config{Desktop: config.DesktopConfig{ModelContextWindows: map[string]int{"p/m": 300000}}}

	rows := dshExportRows([]*registry.Model{m}, cfg)
	if len(rows) != 1 {
		t.Fatalf("rows = %#v, want 1 行", rows)
	}
	if rows[0].MaxTokens != 0 {
		t.Fatalf("放不下时导出行不该报告输出上限：%d", rows[0].MaxTokens)
	}
	raw, err := renderDSHExport([]*registry.Model{m}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "maxTokens:") {
		t.Fatalf("文件里不该有 maxTokens：%s", raw)
	}

	// 换个大窗口：放得下了，行里与文件都要有。
	cfg.Desktop.ModelContextWindows["p/m"] = 1000000
	rows = dshExportRows([]*registry.Model{m}, cfg)
	if rows[0].MaxTokens != 393216 {
		t.Fatalf("放得下时导出行该报告输出上限：%d", rows[0].MaxTokens)
	}
	raw, err = renderDSHExport([]*registry.Model{m}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "maxTokens: 393216") {
		t.Fatalf("文件里该有 maxTokens：%s", raw)
	}
}
