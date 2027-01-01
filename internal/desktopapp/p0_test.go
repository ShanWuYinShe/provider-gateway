package desktopapp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 没设置过的配置项按「默认开启」处理：老配置里没有这一项，
// 但这个 App 的主要用途就是跑网关，打开就该跑起来。
func TestStartGatewayOnLaunchDefaultsOn(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	if !app.StartGatewayOnLaunchEnabled() {
		t.Fatal("默认应该是打开 App 就自动启动网关")
	}
	if err := app.SetStartGatewayOnLaunch(false); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if app.StartGatewayOnLaunchEnabled() {
		t.Fatal("显式关掉后不应该还自动启动")
	}
	// 再读一遍配置：显式关必须被记住（普通 bool 会被下一次保存覆盖成默认值）。
	reloaded, err := New(app.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.StartGatewayOnLaunchEnabled() {
		t.Fatal("重读配置后显式关掉的状态丢了")
	}
}

// 自动同步的三种状态：没应用过=关；应用过但没设置过=开；显式关=关。
func TestHarnessAutoSyncDefaultAndExplicitStates(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	if app.harnessAutoSyncEnabled("dsh") {
		t.Fatal("从没应用过就不该默认开自动同步")
	}
	profile := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", []string{profile}); err != nil {
		t.Fatalf("设置导出目标失败: %v", err)
	}
	if _, err := app.ApplyHarness("dsh", dshHome+"/provider-gateway.patch.yml", ""); err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	if !app.harnessAutoSyncEnabled("dsh") {
		t.Fatal("用户主动应用过之后，自动同步应该默认是开的")
	}
	app.mu.Lock()
	stored := app.cfg.Desktop.HarnessAutoSync["dsh"]
	app.mu.Unlock()
	if !stored {
		t.Fatal("自动同步开关应该被记进配置")
	}
	// 用户显式关掉：之后的应用不能把它顶回来。
	if err := app.SetHarnessAutoSync("dsh", false); err != nil {
		t.Fatalf("关闭自动同步失败: %v", err)
	}
	if _, err := app.ApplyHarness("dsh", dshHome+"/provider-gateway.patch.yml", ""); err != nil {
		t.Fatalf("再次应用失败: %v", err)
	}
	if app.harnessAutoSyncEnabled("dsh") {
		t.Fatal("用户显式关掉的自动同步不该被一次应用顶回来")
	}
}

// 体检要能说出「哪里不对、怎么办」，且不泄露任何密钥内容。
func TestRunDiagnosticsReportsActionableResults(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	report, err := app.RunDiagnostics()
	if err != nil {
		t.Fatalf("体检失败: %v", err)
	}
	byID := map[string]DiagnosticItem{}
	for _, item := range report.Items {
		byID[item.ID] = item
	}
	gw, ok := byID["gateway"]
	if !ok {
		t.Fatal("体检结果里没有网关这一项")
	}
	if gw.Status != "fail" || gw.Action != "start_gateway" {
		t.Fatalf("网关没在跑时应报 fail/start_gateway，实际 %+v", gw)
	}

	// 设了网关密钥，导出的 DSH 条目才会引用凭据文件里的名字。
	if err := app.SetGatewayAPIKey("sk-diagnostic-original"); err != nil {
		t.Fatalf("设置网关密钥失败: %v", err)
	}
	profile := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", []string{profile}); err != nil {
		t.Fatalf("设置导出目标失败: %v", err)
	}
	if _, err := app.ApplyHarness("dsh", dshHome+"/provider-gateway.patch.yml", ""); err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	report, err = app.RunDiagnostics()
	if err != nil {
		t.Fatalf("体检失败: %v", err)
	}
	byID = map[string]DiagnosticItem{}
	for _, item := range report.Items {
		byID[item.ID] = item
	}
	applied, ok := byID["harness-dsh"]
	if !ok {
		t.Fatal("体检结果里没有已应用配置这一项")
	}
	if applied.Status != "ok" {
		t.Fatalf("刚应用完的配置应该是最新的，实际 %+v", applied)
	}
	cred, ok := byID["dsh-credential"]
	if !ok {
		t.Fatal("体检结果里没有 DSH 凭据这一项")
	}
	if cred.Status != "ok" {
		t.Fatalf("刚写完凭据应报一致，实际 %+v", cred)
	}

	// 关掉自动同步后再改密钥：已应用的文件不会跟着更新，
	// 体检要能说出「该重新应用」。
	if err := app.SetHarnessAutoSync("dsh", false); err != nil {
		t.Fatalf("关闭自动同步失败: %v", err)
	}
	if err := app.SetGatewayAPIKey("sk-diagnostic-changed"); err != nil {
		t.Fatalf("改密钥失败: %v", err)
	}
	report, err = app.RunDiagnostics()
	if err != nil {
		t.Fatalf("体检失败: %v", err)
	}
	byID = map[string]DiagnosticItem{}
	for _, item := range report.Items {
		byID[item.ID] = item
	}
	applied = byID["harness-dsh"]
	if applied.Status != "warn" || applied.Action != "open_exports" {
		t.Fatalf("改密钥后已应用配置应报 warn/open_exports，实际 %+v", applied)
	}
	cred = byID["dsh-credential"]
	if cred.Status != "warn" {
		t.Fatalf("改密钥后 DSH 凭据应报不一致，实际 %+v", cred)
	}

	// 密钥内容一个字都不许出现在体检结果里。
	for _, item := range report.Items {
		if strings.Contains(item.Detail, "sk-diagnostic-changed") {
			t.Fatalf("体检结果泄露了密钥内容: %+v", item)
		}
	}
}

// 目录还没加载完的时候，不能误报「配置过时」：
// 指纹是按当前注册表算的，模型列表空着时算出来的指纹必然不同。
func TestDiagnosticsDoesNotReportStaleWhenCatalogEmpty(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	profile := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", []string{profile}); err != nil {
		t.Fatalf("设置导出目标失败: %v", err)
	}
	if _, err := app.ApplyHarness("dsh", dshHome+"/provider-gateway.patch.yml", ""); err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	// 关掉自动同步，免得动模型时顺手把文件改了。
	if err := app.SetHarnessAutoSync("dsh", false); err != nil {
		t.Fatalf("关闭自动同步失败: %v", err)
	}
	// 一个模型都不启用：相当于目录还没加载完。
	for _, p := range app.GetState().Providers {
		if err := app.SetAllModelsEnabled(p.Name, false); err != nil {
			t.Fatalf("停用模型失败: %v", err)
		}
	}
	report, err := app.RunDiagnostics()
	if err != nil {
		t.Fatalf("体检失败: %v", err)
	}
	for _, item := range report.Items {
		if item.ID == "harness-dsh" && item.Status == "warn" {
			t.Fatalf("目录还没加载完时不该报「过时」: %+v", item)
		}
	}
}

// 用户把托管块删掉了：指纹照样对得上，但文件里已经没有本应用的内容了。
func TestDiagnosticsReportsMissingManagedBlock(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	profile := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", []string{profile}); err != nil {
		t.Fatalf("设置导出目标失败: %v", err)
	}
	if _, err := app.ApplyHarness("dsh", dshHome+"/provider-gateway.patch.yml", ""); err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	if err := app.SetHarnessAutoSync("dsh", false); err != nil {
		t.Fatalf("关闭自动同步失败: %v", err)
	}
	// 把托管块整段删掉：文件还在，内容没了。
	if err := os.WriteFile(profile, []byte("- insert:\n    - id: \"other-provider\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := app.RunDiagnostics()
	if err != nil {
		t.Fatalf("体检失败: %v", err)
	}
	found := false
	for _, item := range report.Items {
		if item.ID != "harness-dsh" {
			continue
		}
		found = true
		if item.Status != "fail" {
			t.Fatalf("托管块没了应报 fail，实际 %+v", item)
		}
	}
	if !found {
		t.Fatal("体检结果里没有已应用配置这一项")
	}
}

// 自动同步会频繁建备份：剪枝时用户手动留下的那份要留住。
func TestPruneBackupsKeepsManualOnes(t *testing.T) {
	root := t.TempDir()
	base := time.Now().UTC()
	write := func(id, label string, offsetMin int) {
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		m := harnessBackupManifest{ID: id, HarnessID: "dsh", Label: label, CreatedAt: base.Add(time.Duration(offsetMin) * time.Minute)}
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, harnessBackupManifestName), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 25; i++ {
		write(fmt.Sprintf("auto-%02d", i), autoSyncBackupLabel, i)
	}
	for i := 0; i < 3; i++ {
		write(fmt.Sprintf("manual-%02d", i), "应用前自动备份", 100+i)
	}
	pruneHarnessBackups(root)
	entries := backupDirTimes(root)
	if len(entries) != harnessBackupKeep {
		t.Fatalf("备份份数 = %d, want %d", len(entries), harnessBackupKeep)
	}
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("manual-%02d", i)
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatalf("手动备份被自动同步的备份挤掉了: %v", err)
		}
	}
}
