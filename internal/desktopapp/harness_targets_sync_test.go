package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 多 profile 应用过之后，自动同步要逐个重写：
// 只同步第一个 profile 的话，其余 profile 会悄悄过期。
func TestSyncRewritesEveryAppliedProfile(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	web := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	headless := dshProfileFile(t, dshHome, "headless", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", []string{web, headless}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("dsh", filepath.Join(dshHome, "provider-gateway.patch.yml"), ""); err != nil {
		t.Fatal(err)
	}
	// 模拟文件被别处改过：两个 profile 的托管块都没了。
	for _, p := range []string{web, headless} {
		raw, _ := os.ReadFile(p)
		clean := strings.ReplaceAll(string(raw), dshManagedPatchStart+"\n", "")
		clean = strings.ReplaceAll(clean, dshManagedPatchEnd+"\n", "")
		if err := os.WriteFile(p, []byte(clean), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.syncHarnessLocked("dsh"); err != nil {
		t.Fatalf("自动同步失败: %v", err)
	}
	for _, p := range []string{web, headless} {
		raw, _ := os.ReadFile(p)
		if !strings.Contains(string(raw), dshProviderEntryID) {
			t.Fatalf("%s 没被自动同步重写:\n%s", p, raw)
		}
	}
}

// 预览必须与真正会写入的那一批同源：改了勾选，预览里就该是勾中的那些 profile。
func TestPreviewFollowsSelectedProfiles(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	web := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	headless := dshProfileFile(t, dshHome, "headless", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", []string{web}); err != nil {
		t.Fatal(err)
	}
	prev, err := app.PreviewHarness("dsh", filepath.Join(dshHome, "provider-gateway.patch.yml"), "")
	if err != nil {
		t.Fatalf("预览失败: %v", err)
	}
	paths := make([]string, 0, len(prev.Files))
	for _, f := range prev.Files {
		paths = append(paths, f.Path)
	}
	if !containsPath(paths, web) {
		t.Fatalf("预览里没有勾中的 profile: %v", paths)
	}
	if containsPath(paths, headless) {
		t.Fatalf("预览里出现了没勾的 profile: %v", paths)
	}
	// 改了勾选，预览要跟着变。
	if err := app.SetHarnessTargets("dsh", []string{headless}); err != nil {
		t.Fatal(err)
	}
	prev, err = app.PreviewHarness("dsh", filepath.Join(dshHome, "provider-gateway.patch.yml"), "")
	if err != nil {
		t.Fatalf("预览失败: %v", err)
	}
	paths = paths[:0]
	for _, f := range prev.Files {
		paths = append(paths, f.Path)
	}
	if !containsPath(paths, headless) || containsPath(paths, web) {
		t.Fatalf("预览没跟着勾选走: %v", paths)
	}
}

func containsPath(list []string, path string) bool {
	for _, p := range list {
		if p == path {
			return true
		}
	}
	return false
}
