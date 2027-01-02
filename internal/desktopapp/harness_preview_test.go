package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 预览只算不写；而且它列出的增删行，必须和真正写入后的文件完全对得上。
func TestPreviewHarnessDoesNotWrite(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	configPath := filepath.Join(codexHome, "config.toml")
	original := "# 用户注释要留下\nmodel = \"old-model\"\nmodel_provider = \"old-provider\"\n"
	if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}

	preview, err := app.PreviewHarness("codex", "", "")
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != original {
		t.Fatalf("预览竟然改了文件：\n%s", after)
	}

	var configFile *HarnessPreviewFile
	for i := range preview.Files {
		f := &preview.Files[i]
		if f.Role == "config" {
			configFile = f
		}
		if f.Role == "export" && len(f.Added) > 0 {
			t.Fatalf("整份生成的导出文件不该列差异行：%+v", f)
		}
	}
	if configFile == nil {
		t.Fatalf("预览里没有用户的配置文件：%+v", preview.Files)
	}
	if configFile.Path != configPath {
		t.Fatalf("预览的配置文件路径 = %q, want %q", configFile.Path, configPath)
	}
	if !configFile.Changed {
		t.Fatal("配置要变，预览却说没变")
	}
	joined := strings.Join(configFile.Added, "\n")
	if !strings.Contains(joined, "model_provider") || !strings.Contains(joined, "model_catalog_json") {
		t.Fatalf("预览没列出要写入的接入项：%v", configFile.Added)
	}
	if len(configFile.Removed) == 0 {
		t.Fatalf("旧值该出现在删除行里：%+v", configFile)
	}

	// 真正应用后，预览列出的增删行必须与文件实际内容一致。
	if _, err := app.ApplyHarness("codex", "", ""); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range configFile.Added {
		if !strings.Contains(string(written), l) {
			t.Fatalf("预览说会新增的行没写进去：%q\n文件内容：\n%s", l, written)
		}
	}
	for _, l := range configFile.Removed {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if strings.Contains(string(written), l) {
			t.Fatalf("预览说会删除的行还在文件里：%q\n文件内容：\n%s", l, written)
		}
	}
}

// DSH 侧：预览要说明往用户自己的 profile 补丁里写托管块，别动他其它内容。
func TestPreviewHarnessDSHKeepsUserContent(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	profileDir := filepath.Join(dshHome, "profiles", "web")
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		t.Fatal(err)
	}
	profilePath := filepath.Join(profileDir, "cordis.patch.yml")
	original := "- id: my-own-plugin\n  name: '@chaoset/mine'\n  config:\n    keep: true\n"
	if err := os.WriteFile(profilePath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}

	preview, err := app.PreviewHarness("dsh", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var profile *HarnessPreviewFile
	for i := range preview.Files {
		if preview.Files[i].Path == profilePath {
			profile = &preview.Files[i]
		}
	}
	if profile == nil {
		t.Fatalf("预览里没有 profile 补丁文件：%+v", preview.Files)
	}
	for _, l := range profile.Removed {
		if strings.Contains(l, "my-own-plugin") || strings.Contains(l, "keep: true") {
			t.Fatalf("预览说会删用户自己的内容：%q", l)
		}
	}
	if !strings.Contains(profile.BlockAdded, "llm-pi-ai-provider-gateway") {
		t.Fatalf("预览没列出要写入的托管块：%q", profile.BlockAdded)
	}
	// 托管块以外，用户自己的内容一行都不该动。
	if len(profile.Added) > 0 || len(profile.Removed) > 0 {
		t.Fatalf("托管块以外还有改动：added=%v removed=%v", profile.Added, profile.Removed)
	}
	// 预览不能动用户文件。
	after, err := os.ReadFile(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != original {
		t.Fatalf("预览竟然改了 profile 文件：\n%s", after)
	}
}

// 界面里改了路径栏，预览必须按新路径算——不能还按已应用记录里的旧路径。
func TestPreviewHarnessUsesGivenPaths(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	customDir := t.TempDir()
	customCatalog := filepath.Join(customDir, "my-models.json")
	customConfig := filepath.Join(customDir, "my-config.toml")
	if err := os.WriteFile(customConfig, []byte("model = \"old\"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	preview, err := app.PreviewHarness("codex", customCatalog, customConfig)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, f := range preview.Files {
		paths[f.Path] = true
	}
	if !paths[customCatalog] || !paths[customConfig] {
		t.Fatalf("预览没按传入的路径算：%+v", preview.Files)
	}

	// 真正按同样的路径应用后，写出来的内容要和预览一致。
	if _, err := app.ApplyHarness("codex", customCatalog, customConfig); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(customConfig)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range preview.Files {
		if f.Path != customConfig {
			continue
		}
		for _, l := range f.Added {
			if !strings.Contains(string(written), l) {
				t.Fatalf("预览说会新增的行没写进去：%q\n文件内容：\n%s", l, written)
			}
		}
	}
	if _, err := os.Stat(customCatalog); err != nil {
		t.Fatalf("自定义目录文件没生成：%v", err)
	}
}

// 行级差异要保持文件顺序：读者才能把删掉的行和新增的行对上位置。
func TestPreviewLineChangesKeepsFileOrder(t *testing.T) {
	added, removed := previewLineChanges([]byte("a\nb\nc\n"), []byte("a\nx\nc\n"))
	if len(added) != 1 || added[0] != "x" {
		t.Fatalf("新增行 = %v, want [x]", added)
	}
	if len(removed) != 1 || removed[0] != "b" {
		t.Fatalf("删除行 = %v, want [b]", removed)
	}

	// 同一行出现多次时按出现次数配对，多出来的才算改动。
	added, removed = previewLineChanges([]byte("a\na\n"), []byte("a\na\na\n"))
	if len(added) != 1 || added[0] != "a" {
		t.Fatalf("新增行 = %v, want [a]", added)
	}
	if len(removed) != 0 {
		t.Fatalf("删除行 = %v, want 空", removed)
	}
}

// 预览里不能出现网关密钥：DSH 补丁与 Codex 配置里都带着它。
func TestMaskGatewayKeyHidesKey(t *testing.T) {
	if got := maskGatewayKey("key = super-secret-key\n", "super-secret-key"); strings.Contains(got, "super-secret-key") {
		t.Fatalf("密钥没有被遮住：%q", got)
	}
	if got := maskGatewayKey("key = super-secret-key\n", "super-secret-key"); !strings.Contains(got, "***") {
		t.Fatalf("密钥没有被替换成占位符：%q", got)
	}
	// 没设密钥时内容原样返回：不该凭空多出占位符。
	if got := maskGatewayKey("plain content\n", ""); got != "plain content\n" {
		t.Fatalf("空密钥时内容被改了：%q", got)
	}
}
