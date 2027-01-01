package desktopapp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// harnessProtectedFile 描述一个不允许被导出文件整份覆盖的文件。
type harnessProtectedFile struct {
	path string
	// owner 是这个文件属于哪个 harness："codex" 或 "dsh"。
	owner string
	// reason 说明为什么不能覆盖它，错误信息里直接用。
	reason string
}

// dshPatchFiles 列出 DSH home 下所有会被补丁占用的文件：
// 根目录的 cordis.patch.yml 与每个 profile 下的同名文件。
//
// 只列当前存在的 profile 目录：没建过的 profile 里还没有文件，
// 写不出「覆盖掉别人补丁」的事。
func dshPatchFiles() []string {
	home := dshHome()
	if home == "" {
		return nil
	}
	out := []string{filepath.Join(home, "cordis.patch.yml")}
	entries, err := os.ReadDir(filepath.Join(home, "profiles"))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(home, "profiles", e.Name(), "cordis.patch.yml"))
		}
	}
	return out
}

// harnessProtectedFiles 列出导出文件不能覆盖的文件。
//
// 三类都在这里：Codex 原始模型目录（本应用承诺永不修改）、Codex 配置文件、
// DSH home 下所有补丁配置文件。整份覆盖它们会破坏用户的环境：Codex 会读不到
// 自己的模型目录或配置；DSH 会丢掉 profile 里的其它补丁，而且那份文件再被
// 应用一次会出现两份同名 provider 条目。
//
// 此外还带上「已应用」记录里用过的配置路径：用户可能把它指到 dshHome 之外，
// 那份文件同样不能被整份冲掉。
func (a *App) harnessProtectedFiles() []harnessProtectedFile {
	out := make([]harnessProtectedFile, 0, 8)
	if home := codexHome(); home != "" {
		out = append(out,
			harnessProtectedFile{
				path:   filepath.Join(home, "models.json"),
				owner:  "codex",
				reason: "Codex 原始模型目录，本应用承诺不修改它；请改用独立目录文件，例如 " + filepath.Join(home, defaultCodexCatalogFileName),
			},
			harnessProtectedFile{
				path:   filepath.Join(home, "config.toml"),
				owner:  "codex",
				reason: "Codex 的配置文件；导出文件是模型目录，不是配置文件",
			},
		)
	}
	for _, p := range dshPatchFiles() {
		out = append(out, harnessProtectedFile{
			path:   p,
			owner:  "dsh",
			reason: "DSH 的配置文件，整份覆盖会丢掉里面其它的内容；请换一个导出位置，或用「应用并备份」把内容并进去",
		})
	}
	for id, st := range a.cfg.Desktop.HarnessApplied {
		// 一个 harness 可能写过好几份配置（DSH 的多个 profile）：都要保护。
		for _, p := range appliedHarnessConfigPaths(st) {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			// 已经在上面登记过的路径不再重复登记：owner 要按文件本身算，
			// 不能因为记录属于哪个 harness，就把别人的文件认成自己的。
			if hasProtectedPath(out, p) {
				continue
			}
			out = append(out, harnessProtectedFile{
				path:   p,
				owner:  id,
				reason: "「已应用」记录里的 Harness 配置文件，整份覆盖会冲掉它的内容",
			})
		}
	}
	return out
}

// hasProtectedPath 判断这份清单里是否已经有这个路径。
func hasProtectedPath(files []harnessProtectedFile, path string) bool {
	for _, f := range files {
		if sameCodexPath(f.path, path) {
			return true
		}
	}
	return false
}

// checkHarnessExportPath 检查导出文件的目标路径会不会整份覆盖受保护的文件。
//
// allowDSHMerge 为真时允许目标是 DSH 的补丁配置文件：那条路径会改成合并托管块，
// 而不是整份覆盖，是安全的。
func (a *App) checkHarnessExportPath(resolved string, allowDSHMerge bool) error {
	for _, f := range a.harnessProtectedFiles() {
		if !sameCodexPath(f.path, resolved) {
			continue
		}
		if allowDSHMerge && f.owner == "dsh" {
			continue
		}
		return fmt.Errorf("不会把导出文件写到 %s：%s", f.path, f.reason)
	}
	return nil
}

// checkHarnessConfigPath 检查 Harness 配置文件的目标路径。
//
// 它可以是自己这个 harness 的配置文件（那正是要写的地方），
// 但不能落到另一个 harness 的文件上：Codex 的 TOML 写进 YAML profile、
// 或者 DSH 的 YAML 写进 Codex 的配置，都会把那份文件弄坏。
func (a *App) checkHarnessConfigPath(id, resolved string) error {
	for _, f := range a.harnessProtectedFiles() {
		if !sameCodexPath(f.path, resolved) {
			continue
		}
		if f.owner == id {
			continue
		}
		return fmt.Errorf("不能把 %s 的配置写到 %s：那是 %s 的文件，写进去会把它的格式弄坏", id, f.path, f.owner)
	}
	return nil
}
