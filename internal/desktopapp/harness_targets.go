package desktopapp

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"providergateway/internal/config"
)

// 导出目标（target）= 应用把托管内容写进去的一个文件。
//
// Codex 只有一个固定目标（它自己的 config.toml），DSH 则是每个 profile 一份
// cordis.patch.yml：DSH 的约定就是「补丁按 profile 生效」，
// 所以「给哪些 profile 导出」交给用户在界面上勾选。

// harnessTarget 是一条可勾选的导出目标。
type harnessTarget struct {
	Path string
	// Label 是原始名字（profile 名或路径）；界面显示用 DisplayName。
	Label string
	// Kind 是目标种类："profile"（标准 profile 形状）或 "custom"（其它路径）。
	Kind string
	// Profile 是 profile 名（Kind=profile 时有值）；空表示不是标准 profile，
	// DSH CLI 没法按 profile 校验它。
	Profile string
	// Exists 是这个文件现在存不存在。
	Exists bool
}

// HarnessTargetView 是导出目标在界面上的样子。
type HarnessTargetView struct {
	Path    string `json:"path"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	Profile string `json:"profile,omitempty"`
	// DisplayName 是界面上显示的名字：标准 profile 显示成用户认得的 app 名，
	// 其余仍是路径。Label 保留原始 profile 名（tooltip 用）。
	DisplayName string `json:"displayName,omitempty"`
	Exists      bool   `json:"exists"`
	Selected    bool   `json:"selected"`
}

// dshDiscoveredTargets 列出本机 DSH 的 profile：
// $DSH_HOME/profiles/<name>/cordis.patch.yml，一个 profile 一条。
//
// 只列已存在的 profile 目录：没建过的 profile 里没有文件，
// 也不该凭空建出一个来。
func dshDiscoveredTargets() []harnessTarget {
	home := dshHome()
	if home == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(home, "profiles"))
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	out := make([]harnessTarget, 0, len(names))
	for _, name := range names {
		p := filepath.Join(home, "profiles", name, "cordis.patch.yml")
		_, statErr := os.Stat(p)
		out = append(out, harnessTarget{
			Path: p, Label: name, Kind: "profile", Profile: name, Exists: statErr == nil,
		})
	}
	return out
}

// dshLegacyTarget 返回「上次应用的、但不是标准 profile 形状」的那条路径。
//
// 这种路径用户是自己指过去的（标准形状之外的 cordis.patch.yml）：
// 它仍然是用户要的写入位置，不能因为没在 profile 列表里就丢掉。
// 但它没有 profile 名，DSH CLI 没法按 profile 校验它。
func dshLegacyTargets(a *App, discovered []harnessTarget) []harnessTarget {
	legacy := make([]string, 0, 2)
	if st, ok := a.cfg.Desktop.HarnessApplied["dsh"]; ok {
		for _, p := range appliedHarnessConfigPaths(st) {
			if strings.TrimSpace(p) == "" {
				continue
			}
			known := false
			for _, t := range discovered {
				if sameCodexPath(t.Path, p) {
					known = true
					break
				}
			}
			if !known {
				legacy = append(legacy, p)
			}
		}
	}
	if len(legacy) == 0 {
		return nil
	}
	out := make([]harnessTarget, 0, len(legacy))
	for _, p := range legacy {
		_, statErr := os.Stat(p)
		out = append(out, harnessTarget{Path: p, Label: p, Kind: "custom", Exists: statErr == nil})
	}
	return out
}

// harnessSelectedTargets 返回某个 harness 当前勾选的目标。
//
// 从没勾过时用「上次实际应用过的那批」，再没有就用该 harness 的默认目标：
// 与旧行为一致——总有一个目标被维护着。
// 显式清空（勾了又取消）就是空列表：用户就是要一个都不导。
func (a *App) harnessSelectedTargets(id string) []string {
	if sel, ok := a.cfg.Desktop.HarnessTargets[id]; ok {
		return append([]string(nil), sel...)
	}
	if st, ok := a.cfg.Desktop.HarnessApplied[id]; ok {
		if paths := appliedHarnessConfigPaths(st); len(paths) > 0 {
			return paths
		}
	}
	return a.harnessDefaultTargets(id)
}

// harnessDefaultTargets 返回某个 harness 从没勾选过时的默认目标。
//
// 界面上显示的勾选状态必须与「真正会写入哪些文件」一致：
// 默认目标也要显示成勾上的样子，否则界面上三个 profile 都没勾，
// 点「应用并备份」却悄悄写进了其中一个。
func (a *App) harnessDefaultTargets(id string) []string {
	if id == "dsh" {
		if def := dshDefaultConfigPath(); def != "" {
			return []string{def}
		}
	}
	return nil
}

// harnessTargetViews 组出界面上的目标列表（带勾选状态）。
func (a *App) harnessTargetViews(id string) []HarnessTargetView {
	ex, err := findHarnessExporter(id)
	if err != nil || ex.targets == nil {
		return nil
	}
	discovered := ex.targets(a)
	discovered = append(discovered, dshLegacyTargets(a, discovered)...)
	selected := a.harnessSelectedTargets(id)
	views := make([]HarnessTargetView, 0, len(discovered))
	for _, t := range discovered {
		views = append(views, HarnessTargetView{
			Path: t.Path, Label: t.Label, DisplayName: harnessTargetDisplayName(t), Kind: t.Kind, Profile: t.Profile, Exists: t.Exists,
			Selected: pathInList(selected, t.Path),
		})
	}
	return views
}

// SetHarnessTargets 保存某个 harness 勾选了哪些导出目标。
//
// 勾选的是「导出目标文件」（DSH：各 profile 的 cordis.patch.yml）。
// 它只是用户的草稿：真正写盘要点「应用并备份」。
func (a *App) SetHarnessTargets(id string, targets []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	ex, err := findHarnessExporter(id)
	if err != nil {
		return err
	}
	if ex.targets == nil {
		return fmt.Errorf("%s 没有可选的导出目标", ex.name)
	}
	clean := make([]string, 0, len(targets))
	for _, raw := range targets {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		resolved, err := resolveHarnessExportPath(raw)
		if err != nil {
			return fmt.Errorf("导出目标路径无效: %w", err)
		}
		if err := a.checkHarnessConfigPath(id, resolved); err != nil {
			return err
		}
		if !pathInList(clean, resolved) {
			clean = append(clean, resolved)
		}
	}
	if a.cfg.Desktop.HarnessTargets == nil {
		a.cfg.Desktop.HarnessTargets = map[string][]string{}
	}
	a.cfg.Desktop.HarnessTargets[id] = clean
	return a.saveLocked()
}

// sameTargetSet 比较两组目标路径是否相同（顺序不算）。
func sameTargetSet(a, b []string) bool {
	as := append([]string(nil), a...)
	bs := append([]string(nil), b...)
	sort.Strings(as)
	sort.Strings(bs)
	if len(as) != len(bs) {
		return false
	}
	for i := range as {
		if !sameCodexPath(as[i], bs[i]) {
			return false
		}
	}
	return true
}

// pathInList 判断路径是否在列表里（按路径比较，不看写法差异）。
func pathInList(list []string, path string) bool {
	for _, p := range list {
		if sameCodexPath(p, path) {
			return true
		}
	}
	return false
}

// appliedHarnessConfigPaths 返回「上次实际写入过」的全部配置文件。
// 老记录只有 ConfigPath 一个字段：那时只写一份。
func appliedHarnessConfigPaths(st config.HarnessApplyConfig) []string {
	if len(st.ConfigPaths) > 0 {
		out := make([]string, 0, len(st.ConfigPaths))
		for _, p := range st.ConfigPaths {
			if strings.TrimSpace(p) != "" {
				out = append(out, p)
			}
		}
		return out
	}
	if strings.TrimSpace(st.ConfigPath) != "" {
		return []string{st.ConfigPath}
	}
	return nil
}
