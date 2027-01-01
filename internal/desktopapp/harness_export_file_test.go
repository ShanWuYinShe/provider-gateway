package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"providergateway/internal/registry"
)

// 「查看导出文件」给的是磁盘上的真实内容：
// 模型表说的是「下次会写什么」，两者对不上时用户要能一眼看出来。
func TestExportFileContent(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	app.reg.Add(registry.Model{
		Provider:      "workbuddy",
		ID:            "hy4.1-flash",
		ContextWindow: 960000,
		MaxTokens:     384000,
		Input:         []string{"text"},
	})
	// 还没导出：文件不存在，如实说没有。
	view, err := app.ExportFileContent("codex")
	if err != nil {
		t.Fatal(err)
	}
	if view.Exists {
		t.Fatal("还没导出却说文件存在")
	}
	if view.Content != "" {
		t.Fatalf("文件不存在却回显了内容：%q", view.Content)
	}

	if _, err := app.ExportHarness("codex", ""); err != nil {
		t.Fatal(err)
	}
	view, err = app.ExportFileContent("codex")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Exists {
		t.Fatal("导出后却说文件不存在")
	}
	if !strings.Contains(view.Content, "workbuddy/hy4.1-flash") {
		t.Fatalf("回显内容里没有导出���模型：%s", view.Content)
	}
	if view.ModifiedAt == "" {
		t.Fatal("回显里没有文件的修改时间")
	}
	// 回显的必须就是磁盘上的那份。
	onDisk, err := os.ReadFile(filepath.Join(codexHome, defaultCodexCatalogFileName))
	if err != nil {
		t.Fatal(err)
	}
	if view.Content != string(onDisk) {
		t.Fatal("回显的内容与磁盘上的文件不一致")
	}
}

// 密钥不出现在回显内容里：导出文件里本来只有环境变量名，
// 但万一混进了密钥，也不该在界面上明文显示。
func TestExportFileContentMasksGatewayKey(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	app.cfg.APIKey = "super-secret-key"
	path := filepath.Join(codexHome, defaultCodexCatalogFileName)
	if err := os.WriteFile(path, []byte("key = super-secret-key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ExportHarness("codex", ""); err != nil {
		t.Fatal(err)
	}
	// 直接把密钥写进文件，再回显一次。
	if err := os.WriteFile(path, []byte("key = super-secret-key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	view, err := app.ExportFileContent("codex")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(view.Content, "super-secret-key") {
		t.Fatalf("回显内容里出现了密钥：%q", view.Content)
	}
	if !strings.Contains(view.Content, "***") {
		t.Fatalf("密钥没有被遮住：%q", view.Content)
	}
}

// 磁盘上的文件可能已经落后于当前设置：模型启停、上下文档位、展示名变了都会算。
// 界面要据此提示「重新导出即可更新」，否则用户只能自己比对一大段 JSON。
func TestExportFileContentDetectsStaleFile(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	// 用 DSH：它的导出文件不会被后台自动重写，模型变了就真的会落后。
	if _, err := app.ExportHarness("dsh", ""); err != nil {
		t.Fatal(err)
	}
	view, err := app.ExportFileContent("dsh")
	if err != nil {
		t.Fatal(err)
	}
	if view.Stale {
		t.Fatal("刚导出的文件不该被说成过时")
	}
	if view.ExpectedBytes == 0 {
		t.Fatal("没有给出当前设置下的字节数")
	}

	// 停用一个模型：磁盘上的文件就落后于当前设置了。
	if err := app.SetAllModelsEnabled("deepseek", false); err != nil {
		t.Fatal(err)
	}
	view, err = app.ExportFileContent("dsh")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Stale {
		t.Fatal("模型启停变了，磁盘上的文件应被说成过时")
	}

	// 重新导出后就跟上了。
	if _, err := app.ExportHarness("dsh", ""); err != nil {
		t.Fatal(err)
	}
	view, err = app.ExportFileContent("dsh")
	if err != nil {
		t.Fatal(err)
	}
	if view.Stale {
		t.Fatal("重新导出后不该再说过时")
	}
}

// DSH 原地合并时，磁盘上那份是「合并后的」内容，不是纯导出内容：
// 那时不能说它过时（重新导出也会被守卫拒绝），也不能说它一致 —— 只能不给结论。
func TestExportFileContentSkipsComparisonForMergedDSHConfig(t *testing.T) {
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
	view, err := app.ExportFileContent("dsh")
	if err != nil {
		t.Fatal(err)
	}
	if view.Stale {
		t.Fatal("原地合并的文件不该被说成过时")
	}
	if view.ExpectedBytes != 0 {
		t.Fatalf("没有比对就不该给出字节数：%d", view.ExpectedBytes)
	}
}
