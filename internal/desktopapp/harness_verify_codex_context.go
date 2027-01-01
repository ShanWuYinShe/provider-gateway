package desktopapp

import (
	"os"
	"strconv"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// Codex 的上下文窗口有两层语义（依据 Codex 官方仓库 openai/codex 的源码）：
//
//  1. 模型目录里的 context_window 是这个模型的默认窗口，max_context_window 是它的上限。
//     Codex 自带的内置目录就是这个形状（context_window=272000 / max_context_window=872000），
//     我们导出的文件也按这个形状写。
//  2. 配置里的 model_context_window 会在会话运行时覆盖目录里的 context_window，
//     并且按 max_context_window 截断
//     （codex-rs/models-manager/src/model_info.rs 的 with_config_overrides：
//     context_window.min(max_context_window)）。
//     它是全局的，对当前会话用到的那个模型生效。
//
// 结果：导出文件里为每个模型选定的默认值，只有在配置里没有 model_context_window 时才生效。
// 这一层覆盖在 "codex debug models" 的输出里看不出来（那只是渲染目录），只能自己算。

// codexContextWindowRow 是某个模型「导出值」与「运行时生效值」的对照。
type codexContextWindowRow struct {
	Slug      string
	Exported  int
	Effective int
}

// codexEffectiveContextWindow 算出 Codex 会话运行时真正生效的上下文窗口。
// override 是配置里的 model_context_window（0 表示没设）。
func codexEffectiveContextWindow(override, exported, max int) int {
	if override > 0 {
		if max > 0 && override > max {
			return max
		}
		return override
	}
	return exported
}

// codexConfigContextWindowOverride 读 Codex 配置里的 model_context_window；没设返回 0。
func codexConfigContextWindowOverride(configPath string) int {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return 0
	}
	return parseCodexConfigTOML(raw).ModelContextWindow
}

// codexContextWindowRows 列出各模型「导出值」与「运行时生效值」的对照。
// loaded 是 Codex 实际加载到的目录（可以为 nil：没调 CLI 时用模型自身上限代替）。
func codexContextWindowRows(models []*registry.Model, cfg *config.Config, loaded map[string]codexLoadedModel, override int) []codexContextWindowRow {
	rows := make([]codexContextWindowRow, 0, len(models))
	for _, m := range models {
		plan := resolveModelContext(cfg, *m)
		if plan.Chosen <= 0 {
			continue
		}
		max := plan.Max
		if got, ok := loaded[m.PublicID()]; ok && got.maxContextWindow > 0 {
			max = got.maxContextWindow
		}
		rows = append(rows, codexContextWindowRow{
			Slug:      m.PublicID(),
			Exported:  plan.Chosen,
			Effective: codexEffectiveContextWindow(override, plan.Chosen, max),
		})
	}
	return rows
}

// codexContextWindowWiringIssue 在配置里的 model_context_window 会盖掉导出值时，
// 返回一条接线提示；没有影响时返回空串。
func codexContextWindowWiringIssue(override int, rows []codexContextWindowRow) string {
	if override <= 0 {
		return ""
	}
	affected := make([]codexContextWindowRow, 0, len(rows))
	for _, r := range rows {
		if r.Exported != r.Effective {
			affected = append(affected, r)
		}
	}
	// 提示里不出现具体数值：上下文大小是渠道管理里设置的字段，
	// 导出页只说清「有几个模型的档位会被盖掉」，改的大小去渠道管理里看。
	head := "Codex 配置里还有一个全局上下文大小（model_context_window），它会盖掉你在应用里为每个模型选的档位"
	if len(affected) == 0 {
		if len(rows) > 0 {
			// 覆盖值与导出值一致：不影响结果，不用打扰用户。
			return ""
		}
		return head + "。点「应用并备份」会自动移除这一行。"
	}
	return head + "：有 " + strconv.Itoa(len(affected)) + " 个模型的档位会被盖掉" +
		"。点「应用并备份」会自动移除这一行。"
}
