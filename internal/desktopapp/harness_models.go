package desktopapp

import (
	"sort"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// HarnessModelRow 描述「下次导出将写入」的模型条目。
// 数值与导出文件里的内容同源（都走 resolveModelContext），
// 界面不自己重算，避免和实际写进文件的值漂移。
type HarnessModelRow struct {
	Slug          string `json:"slug"`
	DisplayName   string `json:"displayName"`
	ContextWindow int    `json:"contextWindow"`
	// MaxContextWindow 只有 Codex 会写（max_context_window），DSH 没有这个字段。
	MaxContextWindow int      `json:"maxContextWindow,omitempty"`
	ReasoningLevels  []string `json:"reasoningLevels,omitempty"`
	// NonReasoning 表示导出文件里会写死「该模型不做推理」。
	NonReasoning bool `json:"nonReasoning,omitempty"`
	// InheritsCatalog 表示导出文件里省略了推理声明，由客户端已安装目录决定。
	InheritsCatalog bool `json:"inheritsCatalog,omitempty"`
	// ReasoningEmpty 表示导出文件里写的是「空的档位列表」。
	// Codex 的目录 schema 强制要求 supported_reasoning_levels 字段，
	// 没有可声明的档位时只能写空列表（等于声明该模型没有推理档位）。
	ReasoningEmpty bool `json:"reasoningEmpty,omitempty"`
	// MaxTokens 是导出文件里写明的最大输出 token 数（DSH 写，Codex 不写）。
	// 界面不显示这一列，但它进指纹：上游改了它，导出内容就变了。
	// 0 表示这次导出不写这个字段（输出上限放不进所选的上下文窗口），
	// 这里的值必须与文件里实际写出来的一致，否则指纹与预览都会说谎。
	MaxTokens int `json:"maxTokens,omitempty"`
	// Input 是导出文件里写明的输入模态列表（已按各自 harness 的规则归一）。
	// 同样不显示，但要进指纹。
	Input []string `json:"input,omitempty"`
}

// harnessExportModels 按 PublicID 排序列出导出文件里的模型顺序。
func harnessExportModels(models []*registry.Model) []*registry.Model {
	ordered := append([]*registry.Model(nil), models...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].PublicID() < ordered[j].PublicID() })
	return ordered
}

// codexExportRows 列出 Codex 模型目录里会写入的条目。
func codexExportRows(models []*registry.Model, cfg *config.Config) []HarnessModelRow {
	ordered := harnessExportModels(models)
	rows := make([]HarnessModelRow, 0, len(ordered))
	for _, m := range ordered {
		plan := resolveModelContext(cfg, *m)
		levels := codexEffortLevels(m.ReasoningLevels)
		rows = append(rows, HarnessModelRow{
			Slug:             m.PublicID(),
			DisplayName:      m.DisplayName(),
			ContextWindow:    plan.Chosen,
			MaxContextWindow: plan.Max,
			ReasoningLevels:  levels,
			ReasoningEmpty:   len(levels) == 0,
			Input:            codexInputModalities(m.Input),
		})
	}
	return rows
}

// dshExportRows 列出 DSH profile 里会写入的条目。
func dshExportRows(models []*registry.Model, cfg *config.Config) []HarnessModelRow {
	ordered := harnessExportModels(models)
	rows := make([]HarnessModelRow, 0, len(ordered))
	for _, m := range ordered {
		plan := resolveModelContext(cfg, *m)
		efforts := dshReasoningEffortsFor(m)
		rows = append(rows, HarnessModelRow{
			Slug:            m.PublicID(),
			DisplayName:     m.DisplayName(),
			ContextWindow:   plan.Chosen,
			ReasoningLevels: efforts.Levels,
			NonReasoning:    efforts.NonReasoning,
			InheritsCatalog: !efforts.Write,
			MaxTokens:       dshMaxTokensToWrite(*m, plan),
			Input:           dshInputModalities(m.Input),
		})
	}
	return rows
}
