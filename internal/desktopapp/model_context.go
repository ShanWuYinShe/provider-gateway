package desktopapp

import (
	"fmt"
	"strings"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// modelContextPlan 描述某个模型导出时使用的上下文窗口。
// Chosen 是用户为该模型选定的默认值（客户端实际使用的窗口），
// Max 是模型自身声明的上限。
type modelContextPlan struct {
	Chosen int
	Max    int
}

// modelContextCandidates 返回某模型支持的上下文大小列表（升序）。
// 渠道没有声明额外档位时，列表里只有模型自身上限这一项。
func modelContextCandidates(m registry.Model) []int {
	return m.SupportedContextWindows()
}

// resolveModelContext 解析某模型导出时应写入的上下文窗口。
// 用户为该模型选定的默认值必须落在模型支持的档位内；没有选择、
// 或目录刷新后该值已不在候选内时，回落到模型自身上限。
func resolveModelContext(cfg *config.Config, m registry.Model) modelContextPlan {
	plan := modelContextPlan{}
	candidates := modelContextCandidates(m)
	if len(candidates) == 0 {
		return plan
	}
	plan.Max = candidates[len(candidates)-1]
	chosen := 0
	if cfg != nil {
		chosen = cfg.Desktop.ModelContextWindows[m.PublicID()]
	}
	for _, v := range candidates {
		if v == chosen {
			plan.Chosen = v
			return plan
		}
	}
	plan.Chosen = plan.Max
	return plan
}

// SetModelContextWindow 设置某个模型导出时使用的上下文大小。
// value 必须是该模型支持的档位之一；传 0 表示恢复默认（模型自身上限）。
// 保存后立刻按新档位重写已应用过的导出文件（重写前自动备份）。
func (a *App) SetModelContextWindow(publicID string, value int) error {
	publicID = strings.TrimSpace(publicID)
	a.mu.Lock()
	defer a.mu.Unlock()
	model, ok := a.findModelLocked(publicID)
	if !ok {
		return fmt.Errorf("unknown model %q", publicID)
	}
	candidates := modelContextCandidates(model)
	if value != 0 {
		valid := false
		for _, v := range candidates {
			if v == value {
				valid = true
				break
			}
		}
		if !valid {
			return fmt.Errorf("模型 %s 不支持上下文大小 %d", publicID, value)
		}
	}
	if a.cfg.Desktop.ModelContextWindows == nil {
		a.cfg.Desktop.ModelContextWindows = map[string]int{}
	}
	if value == 0 {
		delete(a.cfg.Desktop.ModelContextWindows, publicID)
	} else {
		a.cfg.Desktop.ModelContextWindows[publicID] = value
	}
	if err := a.saveLocked(); err != nil {
		return err
	}
	// 导出文件重写失败不影响设置本身：设置已经落盘，重写失败的原因记在 exportRewriteErr 里，
	// 由界面如实提示，避免用户看到「保存失败」但设置其实已经生效。
	a.rewriteAppliedExportsLocked("上下文大小调整前自动备份")
	return nil
}

// findModelLocked 在全部渠道的完整目录里按 publicId 查找模型。
func (a *App) findModelLocked(publicID string) (registry.Model, bool) {
	for _, rt := range a.runtimes {
		for _, m := range rt.AllModels() {
			if m.PublicID() == publicID {
				return m, true
			}
		}
	}
	return registry.Model{}, false
}

// rewriteAppliedExportsLocked 按当前配置重写已应用过的导出文件。
// Codex 目标目录走自动同步路径，其余已应用的 harness 重新应用一次。
func (a *App) rewriteAppliedExportsLocked(backupLabel string) error {
	a.exportRewriteErr = ""
	a.syncCodexCatalogLocked()
	for id, st := range a.cfg.Desktop.HarnessApplied {
		if st.ExportPath == "" {
			continue
		}
		if _, err := a.applyHarnessLocked(id, st.ExportPath, st.ConfigPath, backupLabel, harnessApplyMode{}); err != nil {
			a.exportRewriteErr = err.Error()
			return err
		}
	}
	return nil
}
