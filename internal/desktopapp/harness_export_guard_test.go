package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"providergateway/internal/config"
)

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(raw) != want {
		t.Fatalf("%s changed:\n got: %q\nwant: %q", path, string(raw), want)
	}
}

// 导出文件不能整份覆盖 Codex / DSH 自己的文件：那些文件里有用户自己的内容。
func TestExportHarnessRefusesProtectedFiles(t *testing.T) {
	app, codexHome, dshHome := setupHarnessTestApp(t)

	modelsJSON := filepath.Join(codexHome, "models.json")
	originalModels := `{"models":[{"slug":"codex-native","base_instructions":"NATIVE"}]}`
	if err := os.WriteFile(modelsJSON, []byte(originalModels), 0644); err != nil {
		t.Fatal(err)
	}
	configToml := filepath.Join(codexHome, "config.toml")
	originalConfig := "model = \"gpt-5-codex\"\n"
	if err := os.WriteFile(configToml, []byte(originalConfig), 0600); err != nil {
		t.Fatal(err)
	}
	dshConfig := filepath.Join(dshHome, "profiles", "web", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(dshConfig), 0755); err != nil {
		t.Fatal(err)
	}
	originalPatch := "- insert:\n    - id: \"other-provider\"\n"
	if err := os.WriteFile(dshConfig, []byte(originalPatch), 0644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		id      string
		path    string
		wantMsg string
	}{
		{"codex models.json", "codex", modelsJSON, "models.json"},
		{"codex config.toml", "codex", configToml, "config.toml"},
		{"dsh config", "dsh", dshConfig, "cordis.patch.yml"},
		{"dsh export onto codex config", "dsh", configToml, "config.toml"},
		{"codex export onto dsh config", "codex", dshConfig, "cordis.patch.yml"},
	}
	for _, tc := range cases {
		if _, err := app.ExportHarness(tc.id, tc.path); err == nil {
			t.Fatalf("%s: export should be refused", tc.name)
		} else if !strings.Contains(err.Error(), tc.wantMsg) {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
	}

	assertFileContent(t, modelsJSON, originalModels)
	assertFileContent(t, configToml, originalConfig)
	assertFileContent(t, dshConfig, originalPatch)
}

// 导出路径与配置路径相同是安全的：那条路径会合并托管块，不是整份覆盖。
func TestApplyHarnessMergesIntoDSHConfigInPlace(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	dshConfig := filepath.Join(dshHome, "profiles", "web", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(dshConfig), 0755); err != nil {
		t.Fatal(err)
	}
	original := "- insert:\n    - id: \"other-provider\"\n"
	if err := os.WriteFile(dshConfig, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("dsh", dshConfig, dshConfig); err != nil {
		t.Fatalf("in-place apply should be allowed: %v", err)
	}
	raw, err := os.ReadFile(dshConfig)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"other-provider", dshManagedPatchStart, dshProviderEntryID} {
		if !strings.Contains(text, want) {
			t.Fatalf("merged patch missing %q:\n%s", want, text)
		}
	}
}

// 导出路径落在 DSH 配置文件上、但配置路径另指他处时必须拒绝：
// 那会把 profile 里的其它补丁整份冲掉。
func TestApplyHarnessRefusesExportOverDSHConfig(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	dshConfig := filepath.Join(dshHome, "profiles", "web", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(dshConfig), 0755); err != nil {
		t.Fatal(err)
	}
	original := "- insert:\n    - id: \"other-provider\"\n"
	if err := os.WriteFile(dshConfig, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "cordis.patch.yml")
	if _, err := app.ApplyHarness("dsh", dshConfig, other); err == nil {
		t.Fatal("apply should refuse to write the export file over the DSH config")
	}
	assertFileContent(t, dshConfig, original)
}

// DSH 的补丁配置文件不止默认那一个：根目录的、每个 profile 下的都要护住。
// 只护住默认路径时，导出到另一个 profile 就会把那里的其它补丁冲掉。
func TestExportHarnessRefusesAllDSHPatchFiles(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	patches := []string{
		filepath.Join(dshHome, "profiles", "web", "cordis.patch.yml"),
		filepath.Join(dshHome, "profiles", "desktop", "cordis.patch.yml"),
		filepath.Join(dshHome, "cordis.patch.yml"),
	}
	original := "- insert:\n    - id: \"other-provider\"\n"
	for _, p := range patches {
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(original), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range patches {
		if _, err := app.ExportHarness("dsh", p); err == nil {
			t.Fatalf("导出到 %s 应该被拒绝", p)
		}
	}
	for _, p := range patches {
		assertFileContent(t, p, original)
	}
}

// 配置路径不能落到另一个 harness 的文件上：
// Codex 的 TOML 写进 YAML profile、或 DSH 的 YAML 写进 Codex 的配置，
// 都会把那份文件弄坏（后者还会凭空建出一份 YAML 配置）。
func TestApplyHarnessRefusesForeignConfigPath(t *testing.T) {
	app, codexHome, dshHome := setupHarnessTestApp(t)
	dshPatch := filepath.Join(dshHome, "profiles", "web", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(dshPatch), 0755); err != nil {
		t.Fatal(err)
	}
	originalPatch := "- insert:\n    - id: \"other-provider\"\n"
	if err := os.WriteFile(dshPatch, []byte(originalPatch), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("codex", "", dshPatch); err == nil {
		t.Fatal("Codex 的配置写进 DSH profile 应该被拒绝")
	}
	assertFileContent(t, dshPatch, originalPatch)

	codexConfig := filepath.Join(codexHome, "config.toml")
	originalConfig := "model = \"gpt-5-codex\"\n"
	if err := os.WriteFile(codexConfig, []byte(originalConfig), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("dsh", "", codexConfig); err == nil {
		t.Fatal("DSH 的配置写进 Codex config.toml 应该被拒绝")
	}
	assertFileContent(t, codexConfig, originalConfig)
}

// 自动同步写盘前也要过守卫：model_catalog_json 可能被指到别人的文件上，
// 那时模型一变动就会把那份文件整份冲掉，不需要用户点任何按钮。
func TestSyncCodexCatalogRefusesForeignTarget(t *testing.T) {
	app, codexHome, dshHome := setupHarnessTestApp(t)
	dshPatch := filepath.Join(dshHome, "profiles", "web", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(dshPatch), 0755); err != nil {
		t.Fatal(err)
	}
	original := "- insert:\n    - id: \"other-provider\"\n"
	if err := os.WriteFile(dshPatch, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	configToml := "model_catalog_json = " + codexTOMLPath(dshPatch) + "\n"
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}
	app.syncCodexCatalogLocked()
	assertFileContent(t, dshPatch, original)
	if app.codexCatalogErr == "" {
		t.Fatal("拒绝的原因没有记进 codexCatalogErr")
	}
	if st := app.GetState(); st.CodexCatalogErr == "" {
		t.Fatal("拒绝的原因没有进 State，界面上看不到")
	}
}

// DSH 侧没有全局横幅：自动同步被拒的原因必须走 State，
// 否则「导出文件没更新」这件事一点提示都没有。
func TestSyncDSHRefusalReachesState(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	dshConfig := filepath.Join(dshHome, "profiles", "web", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(dshConfig), 0755); err != nil {
		t.Fatal(err)
	}
	original := "- insert:\n    - id: \"other-provider\"\n"
	if err := os.WriteFile(dshConfig, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	// 已应用记录把导出路径指到 DSH 自己的补丁文件上：自动同步必须拒绝。
	app.cfg.Desktop.HarnessApplied = map[string]config.HarnessApplyConfig{
		"dsh": {ExportPath: dshConfig, ConfigPath: filepath.Join(t.TempDir(), "cordis.patch.yml")},
	}
	app.cfg.Desktop.HarnessAutoSync = map[string]bool{"dsh": true}
	if err := app.syncHarnessLocked("dsh"); err == nil {
		t.Fatal("自动同步应该被拒绝")
	}
	if st := app.GetState(); st.ExportSyncErr == "" {
		t.Fatal("自动同步被拒的原因没有进 State，界面上看不到")
	}
	assertFileContent(t, dshConfig, original)
	// 照着提示改好之后重新应用成功：那条红色提示必须跟着消失，不能一直挂着。
	app.cfg.Desktop.HarnessApplied = nil
	if _, err := app.ApplyHarness("dsh", "", ""); err != nil {
		t.Fatal(err)
	}
	if st := app.GetState(); st.ExportSyncErr != "" {
		t.Fatalf("重新应用成功后提示没有消失：%q", st.ExportSyncErr)
	}
}

// 重启后界面与自动同步都要接着「已应用」的那条路径走：
// 否则手动应用写到默认路径、自动同步维护着自定义路径，两边各写各的。
func TestApplyHarnessKeepsAppliedPathsAfterRestart(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	customExport := filepath.Join(t.TempDir(), "custom-catalog.json")
	customConfig := filepath.Join(t.TempDir(), "custom-config.toml")
	if _, err := app.ApplyHarness("codex", customExport, customConfig); err != nil {
		t.Fatal(err)
	}
	// 模拟重启：同一个配置文件重新打开。
	restarted, err := New(app.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	view := harnessViewByID(t, restarted.GetState(), "codex")
	if view.DefaultPath != customExport || view.ConfigPath != customConfig {
		t.Fatalf("重启后丢了已应用的路径：%+v", view)
	}
	// 空路径 = 接着已应用的那条走：默认路径上不该出现文件。
	if _, err := restarted.ApplyHarness("codex", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(codexHome, defaultCodexCatalogFileName)); !os.IsNotExist(err) {
		t.Fatalf("默认路径上不该出现文件：%v", err)
	}
	if _, err := os.Stat(customExport); err != nil {
		t.Fatalf("自定义导出文件不在：%v", err)
	}
	raw, err := os.ReadFile(customConfig)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), codexManagedProviderID) {
		t.Fatalf("自定义配置没被写入：%s", raw)
	}
	// 导出也走同一条路。
	res, err := restarted.ExportHarness("codex", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != customExport {
		t.Fatalf("空路径导出写到了 %s，应该接着已应用的 %s", res.Path, customExport)
	}
}

// DSH 原地合并时（导出路径与配置路径相同），导出路径字段不能变成那份 profile 文件：
// 往那个路径整份写会冲掉里面的其它补丁，守卫也会拒绝。
func TestDSHInPlaceMergeKeepsStandaloneExportPath(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	dshConfig := filepath.Join(dshHome, "profiles", "web", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(dshConfig), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dshConfig, []byte("- insert:\n    - id: \"other-provider\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("dsh", dshConfig, dshConfig); err != nil {
		t.Fatal(err)
	}
	view := harnessViewByID(t, app.GetState(), "dsh")
	standalone := filepath.Join(dshHome, "provider-gateway.patch.yml")
	if view.DefaultPath != standalone {
		t.Fatalf("原地合并后导出路径应是独立补丁文件 %s，实际 %s", standalone, view.DefaultPath)
	}
	if view.ConfigPath != dshConfig {
		t.Fatalf("原地合并后配置路径应是 %s，实际 %s", dshConfig, view.ConfigPath)
	}
	// 照着字段里的路径导出应当成功（不会被守卫拒绝）。
	if _, err := app.ExportHarness("dsh", view.DefaultPath); err != nil {
		t.Fatalf("按字段里的路径导出应当成功：%v", err)
	}
}
