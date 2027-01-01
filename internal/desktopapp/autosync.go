package desktopapp

// autoSyncHarnesses 返回当前配置的 harness 自动同步开关（只读视图）。
func (a *App) autoSyncHarnesses() map[string]bool {
	return a.cfg.Desktop.HarnessAutoSync
}

// harnessAutoSyncEnabled 返回某个 harness 现在是否自动同步。
//
// 三种状态：
//   - 配置里写过 true / false：用户显式选的，照办。
//   - 没写过，但应用过：默认开——用户主动应用过，就是希望它一直保持最新。
//   - 没写过，也没应用过：默认关（还没有要维护的文件）。
func (a *App) harnessAutoSyncEnabled(id string) bool {
	if v, ok := a.cfg.Desktop.HarnessAutoSync[id]; ok {
		return v
	}
	if st, ok := a.cfg.Desktop.HarnessApplied[id]; ok {
		if st.ExportPath != "" || len(st.ConfigPaths) > 0 {
			return true
		}
	}
	return false
}

// setAutoSyncHarness 修改单个 harness 的自动同步开关并写回主配置文件。
//
// 关掉时写 false（而不是删掉这一项）：删掉与「从没设置过」分不开，
// 而「从没设置过」对应用过的 harness 是默认开的。
func (a *App) setAutoSyncHarness(id string, enabled bool) error {
	if a.cfg.Desktop.HarnessAutoSync == nil {
		a.cfg.Desktop.HarnessAutoSync = map[string]bool{}
	}
	a.cfg.Desktop.HarnessAutoSync[id] = enabled
	return a.saveLocked()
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
