package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// dshProfileFile 造一个 profile 的补丁文件，返回它的路径。
func dshProfileFile(t *testing.T, dshHome, name, content string) string {
	t.Helper()
	p := filepath.Join(dshHome, "profiles", name, "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

// DSH 的补丁按 profile 生效：勾了哪几个 profile，就写哪几个。
func TestApplyHarnessDSHWritesEverySelectedProfile(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	web := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	headless := dshProfileFile(t, dshHome, "headless", "- insert:\n    - id: \"other-provider\"\n")
	desktop := dshProfileFile(t, dshHome, "desktop", "- insert:\n    - id: \"other-provider\"\n")

	if err := app.SetHarnessTargets("dsh", []string{web, headless}); err != nil {
		t.Fatalf("设置导出目标失败: %v", err)
	}
	res, err := app.ApplyHarness("dsh", filepath.Join(dshHome, "provider-gateway.patch.yml"), "")
	if err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	for _, p := range []string{web, headless} {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if !strings.Contains(text, dshManagedPatchStart) || !strings.Contains(text, dshProviderEntryID) {
			t.Fatalf("%s 里没有托管块:\n%s", p, text)
		}
		if !strings.Contains(text, "other-provider") {
			t.Fatalf("%s 里用户自己的补丁被冲掉了:\n%s", p, text)
		}
	}
	// 没勾的 profile 不该被动。
	raw, _ := os.ReadFile(desktop)
	if strings.Contains(string(raw), dshManagedPatchStart) {
		t.Fatalf("没勾的 profile 也被写了:\n%s", raw)
	}
	// 已应用记录里要留痕：这次实际写了哪几个文件。
	app.mu.Lock()
	st := app.cfg.Desktop.HarnessApplied["dsh"]
	app.mu.Unlock()
	if len(st.ConfigPaths) != 2 {
		t.Fatalf("已应用的配置路径 = %v, want 2 个", st.ConfigPaths)
	}
	if !strings.Contains(res.Message, "DSH 网页版") || !strings.Contains(res.Message, "DSH 命令行版") {
		t.Fatalf("结果消息里没说写到哪些 DSH 应用: %q", res.Message)
	}
}

// 勾选的目标在应用时已经不在了：跳过并说明，不要凭空建出 profile 目录。
func TestApplyHarnessDSHSkipsVanishedProfile(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	web := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	vanished := filepath.Join(dshHome, "profiles", "gone", "cordis.patch.yml")
	if err := app.SetHarnessTargets("dsh", []string{web, vanished}); err != nil {
		t.Fatalf("设置导出目标失败: %v", err)
	}
	res, err := app.ApplyHarness("dsh", filepath.Join(dshHome, "provider-gateway.patch.yml"), "")
	if err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	if !strings.Contains(res.Message, "跳过") {
		t.Fatalf("结果消息没说跳过哪个目标: %q", res.Message)
	}
	if _, err := os.Stat(filepath.Join(dshHome, "profiles", "gone")); !os.IsNotExist(err) {
		t.Fatalf("不该凭空建出 profile 目录")
	}
}

// 自动同步只维护上次实际应用过的那批：
// 用户改了勾选但还没应用时，后台不该悄悄改他没点的 profile。
func TestSyncKeepsOnlyAppliedProfiles(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	web := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	headless := dshProfileFile(t, dshHome, "headless", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", []string{web}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("dsh", filepath.Join(dshHome, "provider-gateway.patch.yml"), ""); err != nil {
		t.Fatal(err)
	}
	// 用户改勾选，但还没点「应用并备份」。
	if err := app.SetHarnessTargets("dsh", []string{web, headless}); err != nil {
		t.Fatal(err)
	}
	if err := app.syncHarnessLocked("dsh"); err != nil {
		t.Fatalf("自动同步失败: %v", err)
	}
	raw, _ := os.ReadFile(headless)
	if strings.Contains(string(raw), dshManagedPatchStart) {
		t.Fatalf("还没应用的 profile 被后台改了:\n%s", raw)
	}
}

// 导出路径与其中一个目标相同：那条路径必须走「合并托管块」，
// 不能被整份覆盖（用户自己写的补丁会没了）。
func TestApplyHarnessDSHExportPathEqualsTargetMergesInPlace(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	web := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	headless := dshProfileFile(t, dshHome, "headless", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", []string{web, headless}); err != nil {
		t.Fatal(err)
	}
	// 导出路径就指向 web 的补丁文件。
	if _, err := app.ApplyHarness("dsh", web, ""); err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	raw, _ := os.ReadFile(web)
	text := string(raw)
	if !strings.Contains(text, "other-provider") {
		t.Fatalf("web 里的用户补丁被整份冲掉了:\n%s", text)
	}
	if strings.Count(text, dshManagedPatchStart) != 1 {
		t.Fatalf("托管块重复了:\n%s", text)
	}
}

// 目标列表：本机发现的 profile 都在，勾选状态如实反映。
func TestHarnessTargetViewsListProfiles(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	web := dshProfileFile(t, dshHome, "web", "- insert:\n")
	headless := dshProfileFile(t, dshHome, "headless", "- insert:\n")
	if err := app.SetHarnessTargets("dsh", []string{web}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("dsh", filepath.Join(dshHome, "provider-gateway.patch.yml"), ""); err != nil {
		t.Fatal(err)
	}
	// 应用之后改勾选：界面上要提示「需重新应用」。
	if err := app.SetHarnessTargets("dsh", []string{headless}); err != nil {
		t.Fatal(err)
	}
	st := app.GetState()
	var dsh HarnessExportView
	for _, h := range st.Harnesses {
		if h.ID == "dsh" {
			dsh = h
		}
	}
	if len(dsh.Targets) != 2 {
		t.Fatalf("目标数 = %d, want 2: %+v", len(dsh.Targets), dsh.Targets)
	}
	sel := map[string]bool{}
	for _, tv := range dsh.Targets {
		sel[tv.Path] = tv.Selected
		if tv.Kind != "profile" || tv.Profile == "" {
			t.Fatalf("目标应该是标准 profile: %+v", tv)
		}
	}
	if !sel[headless] || sel[web] {
		t.Fatalf("勾选状态不对: %+v", dsh.Targets)
	}
	// 勾选与上次应用的不一致时，要说「需重新应用」。
	if !dsh.AppliedStale {
		t.Fatalf("改了勾选却没提示需要重新应用: %+v", dsh)
	}
}

// 一个都没勾：应用只写独立补丁文件，不动任何 profile。
func TestApplyHarnessDSHWithoutSelectedProfiles(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	web := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("dsh", filepath.Join(dshHome, "provider-gateway.patch.yml"), ""); err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	raw, _ := os.ReadFile(web)
	if strings.Contains(string(raw), dshManagedPatchStart) {
		t.Fatalf("没勾 profile 却写了它:\n%s", raw)
	}
	if _, err := os.Stat(filepath.Join(dshHome, "provider-gateway.patch.yml")); err != nil {
		t.Fatalf("独立补丁文件没写出来: %v", err)
	}
}

// 从没勾过、也没应用过：默认 profile 要显示成勾上的样子，
// 而且真会写进它——界面上不能三个都没勾，点「应用并备份」却写了一个。
func TestHarnessTargetViewsShowDefaultSelection(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	web := dshProfileFile(t, dshHome, "web", "- insert:\n")
	dshProfileFile(t, dshHome, "headless", "- insert:\n")

	var dsh HarnessExportView
	for _, h := range app.GetState().Harnesses {
		if h.ID == "dsh" {
			dsh = h
		}
	}
	if len(dsh.Targets) != 2 {
		t.Fatalf("目标数 = %d, want 2: %+v", len(dsh.Targets), dsh.Targets)
	}
	selected := ""
	for _, tv := range dsh.Targets {
		if tv.Selected {
			if selected != "" {
				t.Fatalf("默认只该勾一个目标: %+v", dsh.Targets)
			}
			selected = tv.Path
		}
	}
	if selected != web {
		t.Fatalf("默认勾选 = %q, want %q", selected, web)
	}

	// 勾选状态说什么，apply 就写什么。
	if _, err := app.ApplyHarness("dsh", filepath.Join(dshHome, "provider-gateway.patch.yml"), ""); err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	raw, err := os.ReadFile(web)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), dshManagedPatchStart) {
		t.Fatalf("默认 profile 没被写入:\n%s", raw)
	}
}

// 校验要查的 profile 与「应用并备份」写入的是同一批：用户勾了哪个就查哪个。
func TestDSHVerifyUsesSelectedProfiles(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	dshProfileFile(t, dshHome, "web", "- insert:\n")
	headless := dshProfileFile(t, dshHome, "headless", "- insert:\n")

	if err := app.SetHarnessTargets("dsh", []string{headless}); err != nil {
		t.Fatalf("设置导出目标失败: %v", err)
	}
	app.mu.Lock()
	snaps := app.snapshotDSHVerifyLocked()
	app.mu.Unlock()
	if len(snaps) != 1 {
		t.Fatalf("校验快照数 = %d, want 1: %+v", len(snaps), snaps)
	}
	if snaps[0].profile != "headless" {
		t.Fatalf("校验的 profile = %q, want headless", snaps[0].profile)
	}
}
