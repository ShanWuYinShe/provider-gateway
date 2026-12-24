package desktopapp

// autoSyncHarnesses 返回当前配置的 harness 自动同步开关（只读视图）。
func (a *App) autoSyncHarnesses() map[string]bool {
	return a.cfg.Desktop.HarnessAutoSync
}

// setAutoSyncHarness 修改单个 harness 的自动同步开关并写回主配置文件。
func (a *App) setAutoSyncHarness(id string, enabled bool) error {
	if !enabled {
		if a.cfg.Desktop.HarnessAutoSync == nil {
			return nil
		}
		delete(a.cfg.Desktop.HarnessAutoSync, id)
	} else {
		if a.cfg.Desktop.HarnessAutoSync == nil {
			a.cfg.Desktop.HarnessAutoSync = map[string]bool{}
		}
		a.cfg.Desktop.HarnessAutoSync[id] = true
	}
	if err := a.saveLocked(); err != nil {
		return err
	}
	return nil
}

// setAllAutoSyncHarnesses 批量设置全部 harness 的自动同步开关并写回主配置文件。
func (a *App) setAllAutoSyncHarnesses(enabled bool) error {
	if a.cfg.Desktop.HarnessAutoSync == nil {
		a.cfg.Desktop.HarnessAutoSync = map[string]bool{}
	}
	for _, ex := range harnessExporters() {
		a.cfg.Desktop.HarnessAutoSync[ex.id] = enabled
	}
	return a.saveLocked()
}

func cloneBoolMap(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}
