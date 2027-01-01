package desktopapp

import (
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func TestDSHReasoningEffortsStates(t *testing.T) {
	cases := []struct {
		name         string
		model        registry.Model
		write        bool
		nonReasoning bool
		levels       []string
	}{
		{name: "有档位", model: registry.Model{Reasoning: true, ReasoningLevels: []string{"low", "high"}}, write: true, levels: []string{"low", "high"}},
		{name: "渠道明确声明非推理", model: registry.Model{NonReasoning: true}, write: true, nonReasoning: true},
		{name: "上游没报档位", model: registry.Model{Reasoning: true}, write: false},
		{name: "只声明了 off", model: registry.Model{Reasoning: true, ReasoningLevels: []string{"off"}}, write: true, nonReasoning: true},
		{name: "off 与其它档位并存", model: registry.Model{Reasoning: true, ReasoningLevels: []string{"off", "low"}}, write: true, levels: []string{"low"}},
	}
	for _, tc := range cases {
		got := dshReasoningEffortsFor(&tc.model)
		if got.Write != tc.write || got.NonReasoning != tc.nonReasoning ||
			strings.Join(got.Levels, ",") != strings.Join(tc.levels, ",") {
			t.Fatalf("%s: got %+v, want write=%v nonReasoning=%v levels=%v",
				tc.name, got, tc.write, tc.nonReasoning, tc.levels)
		}
	}
}

func TestRenderDSHExportReasoningEfforts(t *testing.T) {
	models := []*registry.Model{
		{Provider: "p", ID: "with-levels", Reasoning: true, ReasoningLevels: []string{"low", "high"}},
		{Provider: "p", ID: "non-reasoning", NonReasoning: true},
		{Provider: "p", ID: "unknown"},
	}
	out, err := renderDSHExport(models, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if !strings.Contains(text, "\"low\": \"low\"") {
		t.Fatalf("缺少数组档位字典：\n%s", text)
	}
	if !strings.Contains(text, "reasoningEfforts: false") {
		t.Fatalf("缺少非推理声明：\n%s", text)
	}
	// 未知档位的模型要省略字段：只应有「档位字典」与「false」两处。
	if got := strings.Count(text, "reasoningEfforts:"); got != 2 {
		t.Fatalf("reasoningEfforts 出现 %d 次，期望 2：\n%s", got, text)
	}
}

func TestCodexEffortLevelsDropOff(t *testing.T) {
	if got := strings.Join(codexEffortLevels([]string{"off", "high", "off"}), ","); got != "high" {
		t.Fatalf("codexEffortLevels = %q, want \"high\"", got)
	}
	if def := codexDefaultReasoningLevel([]string{"off"}); def != "" {
		t.Fatalf("codexDefaultReasoningLevel(off) = %q, want 空", def)
	}
	efforts := codexReasoningLevels([]string{"off", "high"})
	if len(efforts) != 1 || efforts[0]["effort"] != "high" {
		t.Fatalf("codexReasoningLevels = %v, want 只含 high", efforts)
	}
}

func TestExportRowsMirrorExportContent(t *testing.T) {
	models := []*registry.Model{
		{Provider: "p", ID: "b", ContextWindow: 960000, ContextWindows: []int{300000, 960000}},
		{Provider: "p", ID: "a", ContextWindow: 1000000, ContextWindows: []int{1000000}, Reasoning: true, ReasoningLevels: []string{"low"}},
	}
	cfg := &config.Config{}
	cfg.Desktop.ModelContextWindows = map[string]int{"p/b": 300000}

	codexRows := codexExportRows(models, cfg)
	if len(codexRows) != 2 || codexRows[0].Slug != "p/a" || codexRows[1].Slug != "p/b" {
		t.Fatalf("codex 行顺序 = %+v, want p/a p/b", codexRows)
	}
	if codexRows[1].ContextWindow != 300000 || codexRows[1].MaxContextWindow != 960000 {
		t.Fatalf("codex 行 = %+v, want 上下文 300000 / 上限 960000", codexRows[1])
	}
	// 行里只带「写进文件的那个值」：支持的全部档位不再随导出行下发，
	// 渠道管理页已经能看到档位表，导出页不重复显示。

	dshRows := dshExportRows(models, cfg)
	if dshRows[1].ContextWindow != 300000 {
		t.Fatalf("dsh 行上下文 = %d, want 300000", dshRows[1].ContextWindow)
	}
	if dshRows[1].MaxContextWindow != 0 {
		t.Fatalf("dsh 不该有上限字段：%+v", dshRows[1])
	}
	if dshRows[0].ReasoningLevels == nil || strings.Join(dshRows[0].ReasoningLevels, ",") != "low" {
		t.Fatalf("dsh 行推理档位 = %v, want [low]", dshRows[0].ReasoningLevels)
	}
	if !dshRows[1].InheritsCatalog {
		t.Fatalf("dsh 未声明档位的模型应标记为沿用客户端目录：%+v", dshRows[1])
	}

	// 行里的数值必须和真正写进文件的数值一致。
	out, err := renderDSHExport(models, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "contextWindow: 300000") {
		t.Fatalf("DSH 导出文件没有用选定的档位：\n%s", out)
	}
}

// 表格里的推理状态必须和真正写进文件的声明一致：
// 只声明 off 的模型在文件里写 reasoningEfforts: false（声明非推理），
// 上游没表态的模型在文件里整个省略（沿用客户端目录）。
func TestDSHExportRowsMirrorReasoningDeclaration(t *testing.T) {
	models := []*registry.Model{
		{Provider: "p", ID: "off-only", ContextWindow: 960000, Reasoning: true, ReasoningLevels: []string{"off"}},
		{Provider: "p", ID: "unknown", ContextWindow: 960000},
	}
	cfg := &config.Config{}
	rows := dshExportRows(models, cfg)
	if len(rows) != 2 {
		t.Fatalf("行数 = %d, want 2", len(rows))
	}
	if !rows[0].NonReasoning || rows[0].InheritsCatalog || len(rows[0].ReasoningLevels) != 0 {
		t.Fatalf("只声明 off 的模型行 = %+v, want 非推理模型（不沿用目录、无档位）", rows[0])
	}
	if rows[1].NonReasoning || !rows[1].InheritsCatalog {
		t.Fatalf("上游没表态的模型行 = %+v, want 沿用客户端目录", rows[1])
	}

	out, err := renderDSHExport(models, cfg)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if !strings.Contains(text, "reasoningEfforts: false") {
		t.Fatalf("文件里缺少非推理声明：\n%s", text)
	}
	if strings.Contains(text, "reasoningEfforts:\n") {
		t.Fatalf("不该出现档位字典：\n%s", text)
	}
	// 只有一行写了推理声明，另一行整个省略。
	if got := strings.Count(text, "reasoningEfforts:"); got != 1 {
		t.Fatalf("reasoningEfforts 出现 %d 次, want 1：\n%s", got, text)
	}
}
