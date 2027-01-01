package desktopapp

import (
	"fmt"
	"strings"
)

// SetHarnessAutoSync 控制单个 harness 是否在模型目录/启用状态变化时自动同步导出文件。
func (a *App) SetHarnessAutoSync(id string, enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	known := false
	for _, ex := range harnessExporters() {
		if ex.id == id {
			known = true
			break
		}
	}
	if !known {
		return fmt.Errorf("未知的 Harness 导出器 %q", id)
	}
	if err := a.setAutoSyncHarness(id, enabled); err != nil {
		return err
	}
	if enabled {
		if err := a.syncHarnessLocked(id); err != nil {
			return err
		}
	} else {
		// 自动同步关了，之前记下的同步失败原因不再成立。
		a.clearHarnessSyncErr(id)
	}
	return nil
}

// SetAllHarnessAutoSync 批量开启或关闭全部 harness 的自动同步。
func (a *App) SetAllHarnessAutoSync(enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.setAllAutoSyncHarnesses(enabled); err != nil {
		return err
	}
	if enabled {
		return a.syncEnabledHarnessesLocked()
	}
	return nil
}

// SyncAppliedHarnesses 把已经应用过的导出文件同步到当前设置。
//
// 只在桌面端启动时调用：模型目录还没拉到的时候不动文件——
// 用一份残缺的模型列表去改用户已经配好的文件，比不同步更糟。
func (a *App) SyncAppliedHarnesses() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.reg.Models()) == 0 {
		return nil
	}
	return a.syncEnabledHarnessesLocked()
}

// maybeSyncHarnessesLocked 按每个 harness 的自动同步开关更新导出文件；需持有 a.mu。
func (a *App) maybeSyncHarnessesLocked() {
	_ = a.syncEnabledHarnessesLocked()
}

func (a *App) syncEnabledHarnessesLocked() error {
	var firstErr error
	for _, ex := range harnessExporters() {
		if !a.harnessAutoSyncEnabled(ex.id) {
			continue
		}
		if err := a.syncHarnessLocked(ex.id); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// noteHarnessSyncErr 记录一次自动同步失败的原因。
//
// Codex 侧有 codexCatalogErr（全局横幅）；其它 harness 没有别的出口：
// 后台刷新那条路会把错误丢掉，原因必须落到界面上，
// 否则「模型变了、导出文件没更新」这件事一点提示都没有。
func (a *App) noteHarnessSyncErr(id string, err error) {
	if err == nil {
		return
	}
	if id == "codex" {
		a.codexCatalogErr = err.Error()
		return
	}
	a.exportSyncErr = err.Error()
}

// clearHarnessSyncErr 清掉该 harness 上一次自动同步失败的原因。
func (a *App) clearHarnessSyncErr(id string) {
	if id == "codex" {
		a.codexCatalogErr = ""
		return
	}
	a.exportSyncErr = ""
}

func (a *App) syncHarnessLocked(id string) error {
	if st, ok := a.cfg.Desktop.HarnessApplied[id]; ok && (st.ExportPath != "" || st.ConfigPath != "") {
		_, err := a.applyHarnessLocked(id, st.ExportPath, st.ConfigPath, autoSyncBackupLabel, harnessApplyMode{})
		if err != nil {
			a.noteHarnessSyncErr(id, err)
		} else {
			a.clearHarnessSyncErr(id)
		}
		return err
	}
	chosen, err := findHarnessExporter(id)
	if err != nil {
		return err
	}
	rawPath := strings.TrimSpace(chosen.defaultPath(a))
	if rawPath == "" || len(a.reg.Models()) == 0 {
		return nil
	}
	resolved, err := resolveHarnessExportPath(rawPath)
	if err != nil {
		a.noteHarnessSyncErr(id, err)
		return err
	}
	// 自动同步写盘前也要过守卫：默认路径可能落在别人的文件上。
	if err := a.checkHarnessExportPath(resolved, false); err != nil {
		a.noteHarnessSyncErr(id, err)
		return err
	}
	data, err := chosen.render(a, resolved)
	if err != nil {
		a.noteHarnessSyncErr(id, err)
		return err
	}
	target, err := readHarnessTarget(resolved, data, true, harnessFileMode(chosen.id))
	if err != nil {
		a.noteHarnessSyncErr(id, err)
		return err
	}
	if !target.changed {
		// 内容没变也要把权限收紧：含网关密钥的文件不该被同机其它用户读到。
		if err := tightenHarnessFileMode(target); err != nil {
			a.noteHarnessSyncErr(id, err)
			return err
		}
		if id == "codex" {
			a.codexCatalogCount = len(a.reg.Models())
		}
		a.clearHarnessSyncErr(id)
		return nil
	}
	if _, err := createHarnessBackup(id, autoSyncBackupLabel, []harnessApplyTarget{target}); err != nil {
		a.noteHarnessSyncErr(id, err)
		return err
	}
	if err := writeHarnessTarget(target); err != nil {
		a.noteHarnessSyncErr(id, err)
		return err
	}
	if id == "codex" {
		a.codexCatalogCount = len(a.reg.Models())
	}
	a.clearHarnessSyncErr(id)
	return nil
}
