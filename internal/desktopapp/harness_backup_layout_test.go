package desktopapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 备份目录与文件的名字要能直接看懂：目录是本地时间，文件沿用原文件名。
func TestBackupLayoutUsesReadableNames(t *testing.T) {
	state := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", state)
	target := harnessApplyTarget{
		path: filepath.Join(state, "config.toml"), newData: []byte("new"), newExisted: true,
		existed: true, oldData: []byte("old"), mode: 0600, changed: true,
	}
	view, err := createHarnessBackup("codex", "测试备份", []harnessApplyTarget{target})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := time.Parse(backupTimeLayout, view.ID); err != nil {
		t.Fatalf("备份 ID %q 不是可读的时间名：%v", view.ID, err)
	}
	dir := filepath.Join(harnessBackupRoot("codex"), view.ID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := map[string]bool{harnessBackupManifestName: true, "config.toml": true}
	for _, n := range names {
		if !want[n] {
			t.Fatalf("备份目录里的文件名 %q 不可读：%v", n, names)
		}
		delete(want, n)
	}
	if len(want) != 0 {
		t.Fatalf("备份目录里少了文件：%v（实际 %v）", want, names)
	}
}

// 同名文件才加序号，不加序号时保留原文件名。
func TestBackupFileNameKeepsOriginalName(t *testing.T) {
	used := map[string]bool{harnessBackupManifestName: true}
	if got := backupFileName("config.toml", used); got != "config.toml" {
		t.Fatalf("备份文件名 = %q, want config.toml", got)
	}
	if got := backupFileName("config.toml", used); got != "2-config.toml" {
		t.Fatalf("重名时的备份文件名 = %q, want 2-config.toml", got)
	}
	// 中文名保留原样（macOS 的文件系统支持）。
	if got := backupFileName("模型目录.json", used); got != "模型目录.json" {
		t.Fatalf("中文文件名 = %q, want 模型目录.json", got)
	}
}

// 旧命名的备份目录要迁移成新命名：旧根目录整体搬过去，目录名换成可读时间。
func TestLegacyBackupLayoutIsMigrated(t *testing.T) {
	state := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", state)
	legacyDir := filepath.Join(state, backupLegacyDirName, "codex", "20261230-075319.728371000")
	if err := os.MkdirAll(legacyDir, 0700); err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 12, 30, 15, 53, 19, 0, time.UTC)
	manifest := harnessBackupManifest{
		ID: "20261230-075319.728371000", HarnessID: "codex", Label: "旧备份", CreatedAt: created,
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, harnessBackupManifestName), raw, 0600); err != nil {
		t.Fatal(err)
	}

	views := (&App{}).harnessBackups("codex")
	if len(views) != 1 {
		t.Fatalf("备份列表 = %d 条, want 1：%+v", len(views), views)
	}
	wantName := created.Local().Format(backupTimeLayout)
	if views[0].ID != wantName {
		t.Fatalf("迁移后的备份 ID = %q, want %q", views[0].ID, wantName)
	}
	if _, err := os.Stat(filepath.Join(harnessBackupRoot("codex"), wantName)); err != nil {
		t.Fatalf("新命名的备份目录不存在：%v", err)
	}
	if _, err := os.Stat(filepath.Join(state, backupLegacyDirName)); !os.IsNotExist(err) {
		t.Fatalf("旧根目录还在：%v", err)
	}
	// 清单里的 ID 要跟着目录名一起改。
	m, err := readBackupManifest(filepath.Join(harnessBackupRoot("codex"), wantName))
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != wantName {
		t.Fatalf("清单里的 ID = %q, want %q", m.ID, wantName)
	}
}

// 目录改过名之后，按清单里的 ID 仍能找到它（界面手里的旧 ID 不该失效）。
func TestFindBackupDirByIDFindsRenamedDir(t *testing.T) {
	state := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", state)
	dir := filepath.Join(harnessBackupRoot("dsh"), "2026-12-30_15-53-19")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := harnessBackupManifest{ID: "旧名字", HarnessID: "dsh", Label: "x", CreatedAt: time.Now().UTC()}
	if err := writeBackupManifest(dir, manifest); err != nil {
		t.Fatal(err)
	}
	found, ok := findBackupDirByID(harnessBackupRoot("dsh"), "旧名字")
	if !ok {
		t.Fatal("按清单里的 ID 没找到备份目录")
	}
	if filepath.Base(found) != "2026-12-30_15-53-19" {
		t.Fatalf("找到的目录 = %q", found)
	}
}

// 显式「应用并备份」会移除会盖住应用内选择的全局上下文大小；
// 用户自己选的模型不是网关模型时不动它。
func TestApplyRemovesConflictingContextWindowOverride(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	configPath := filepath.Join(codexHome, "config.toml")
	var ids []string
	for _, m := range app.Registry().Models() {
		ids = append(ids, m.PublicID())
	}
	if len(ids) == 0 {
		t.Fatal("测试应用里没有模型")
	}
	original := "model = \"" + ids[0] + "\"\nmodel_context_window = 123456\n\n[model_providers.deepseek]\nname = \"x\"\n"
	if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	res, err := app.ApplyHarness("codex", "", "")
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), "model_context_window") {
		t.Fatalf("冲突的全局上下文大小没有被移除：\n%s", after)
	}
	if !strings.Contains(res.Message, "全局上下文大小") {
		t.Fatalf("结果里没有说明移除了什么：%s", res.Message)
	}
}

// 用户自己选的模型不在网关的模型里时，应用会把 model 指向网关的模型；
// 这时那一行全局覆盖同样会盖住导出里选的档位，所以也要移除。
func TestApplyRemovesContextWindowOverrideWhenModelIsRepointed(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	configPath := filepath.Join(codexHome, "config.toml")
	original := "model = \"gpt-5\"\nmodel_context_window = 123456\n\n[model_providers.deepseek]\nname = \"x\"\n"
	if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("codex", "", ""); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), "model_context_window") {
		t.Fatalf("model 被指向网关模型后，全局上下文大小应该一起移除：\n%s", after)
	}
	if strings.Contains(string(after), "model = \"gpt-5\"") {
		t.Fatalf("model 应该被指向网关的模型：\n%s", after)
	}
}

// 迁移时把旧式「0-」前缀的备份文件名换成原文件名。
func TestLegacyBackupFilesAreRenamed(t *testing.T) {
	state := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", state)
	legacyDir := filepath.Join(state, backupLegacyDirName, "codex", "20261230-075319.728371000")
	if err := os.MkdirAll(legacyDir, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := harnessBackupManifest{
		ID: "20261230-075319.728371000", HarnessID: "codex", Label: "旧备份",
		CreatedAt: time.Date(2026, 12, 30, 15, 53, 19, 0, time.UTC),
		Files: []harnessBackupFile{{
			OriginalPath: "/Users/liyou/.codex/provider-gateway-models.json",
			BackupName:   "0-provider-gateway-models.json",
			Existed:      true,
		}},
	}
	if err := writeBackupManifest(legacyDir, manifest); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "0-provider-gateway-models.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}

	(&App{}).harnessBackups("codex")

	created := time.Date(2026, 12, 30, 15, 53, 19, 0, time.UTC)
	newDir := filepath.Join(harnessBackupRoot("codex"), created.Local().Format(backupTimeLayout))
	if _, err := os.Stat(filepath.Join(newDir, "provider-gateway-models.json")); err != nil {
		t.Fatalf("备份文件没有换成原文件名：%v", err)
	}
	if _, err := os.Stat(filepath.Join(newDir, "0-provider-gateway-models.json")); !os.IsNotExist(err) {
		t.Fatal("旧文件名的备份文件还在")
	}
	m, err := readBackupManifest(newDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Files) != 1 || m.Files[0].BackupName != "provider-gateway-models.json" {
		t.Fatalf("清单里的文件名没跟着改：%+v", m.Files)
	}
}
