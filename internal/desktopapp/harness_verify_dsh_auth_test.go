package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// DSH 的鉴权：补丁里不写密钥，只写一个凭据名。
//
// DSH 的 provider 条目用 apiKeyEnv 引用 DSH 凭据存储里的一个名字：
// DSH 先在自己的凭据文件（$DSH_HOME/.credentials.yaml 的 refs 段）里找它，
// 再找启动环境里的同名变量；两处都没有就抛 MISSING_CREDENTIAL，
// 整条路由都用不了（请求根本发不出去）。
//
// 所以密钥放在 DSH 自己的凭据文件里，补丁文件可以随手复制、传阅。
// 点「应用并备份」时，应用会顺手把凭据写进那个文件（写前自动备份）。

func TestDSHAuthHeaderValue(t *testing.T) {
	if got := dshAuthHeaderValue("sk-test"); got != "Bearer sk-test" {
		t.Fatalf("dshAuthHeaderValue = %q, want Bearer sk-test", got)
	}
	// 网关没设密钥时也要给一个头：pi-ai 既没有密钥、请求里又没有 Authorization 时
	// 会拒绝发请求（"No API key for provider"）。这里用 pi-ai 自己的占位值。
	if got := dshAuthHeaderValue(""); got != "Bearer unused" {
		t.Fatalf("dshAuthHeaderValue(空) = %q, want Bearer unused", got)
	}
}

// 导出文件里不能出现网关密钥：只写凭据名。
func TestDSHExportReferencesCredentialInsteadOfKey(t *testing.T) {
	models := []*registry.Model{{Provider: "acme", ID: "m1", ContextWindow: 1000000, MaxTokens: 1000, Input: []string{"text"}}}
	cfg := &config.Config{
		Listen:  "127.0.0.1:11435",
		APIKey:  "sk-test",
		Desktop: config.DesktopConfig{ModelContextWindows: map[string]int{}},
	}
	raw, err := renderDSHExport(models, cfg)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "        apiKeyEnv: \"PROVIDER_GW_API_KEY\"\n") {
		t.Fatalf("导出里没有写凭据名：\n%s", text)
	}
	if strings.Contains(text, "sk-test") {
		t.Fatalf("导出里不该出现网关密钥：\n%s", text)
	}
	if strings.Contains(text, "Authorization") {
		t.Fatalf("导出里不该再写明文请求头：\n%s", text)
	}
}

// 网关没设密钥时没有可引用的凭据：这时才退回请求头形式。
func TestDSHExportWithoutGatewayKeyKeepsHeader(t *testing.T) {
	models := []*registry.Model{{Provider: "acme", ID: "m1", ContextWindow: 1000000, MaxTokens: 1000, Input: []string{"text"}}}
	cfg := &config.Config{
		Listen:  "127.0.0.1:11435",
		Desktop: config.DesktopConfig{ModelContextWindows: map[string]int{}},
	}
	raw, err := renderDSHExport(models, cfg)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "        headers:\n          Authorization: \"Bearer unused\"\n") {
		t.Fatalf("没有网关密钥时该写占位的请求头：\n%s", text)
	}
	if strings.Contains(text, "apiKeyEnv") {
		t.Fatalf("没有密钥时不该引用凭据（那个凭据并不存在）：\n%s", text)
	}
}

func TestDSHProviderAuthHeaderParsing(t *testing.T) {
	// 块状写法（旧版导出写出来的形状）。
	block := "- id: x\n  config:\n    headers:\n      Authorization: Bearer k\n"
	if got := dshProviderAuthHeader(block); got != "Bearer k" {
		t.Fatalf("块状写法解析 = %q, want Bearer k", got)
	}
	// 行内表写法。
	inline := "- id: x\n  config:\n    headers: { Authorization: \"Bearer k\" }\n"
	if got := dshProviderAuthHeader(inline); got != "Bearer k" {
		t.Fatalf("行内写法解析 = %q, want Bearer k", got)
	}
	// 没有 headers。
	if got := dshProviderAuthHeader("- id: x\n  config:\n    baseURL: http://x/v1\n"); got != "" {
		t.Fatalf("没有 headers 时该返回空：%q", got)
	}
}

func TestDSHProviderAPIKeyEnvParsing(t *testing.T) {
	block := "- id: x\n  config:\n    apiKeyEnv: PROVIDER_GW_API_KEY\n"
	if got := dshProviderAPIKeyEnv(block); got != "PROVIDER_GW_API_KEY" {
		t.Fatalf("apiKeyEnv 解析 = %q", got)
	}
	if got := dshProviderAPIKeyEnv("- id: x\n  config:\n    baseURL: http://x/v1\n"); got != "" {
		t.Fatalf("没有 apiKeyEnv 时该返回空：%q", got)
	}
}

// 凭据这一环要真的对得上：引用名、凭据在不在、值是不是当前的网关密钥。
func TestVerifyDSHReportsCredentialProblems(t *testing.T) {
	models := []*registry.Model{{Provider: "acme", ID: "m1", ContextWindow: 1000000, MaxTokens: 1000, Input: []string{"text"}}}
	snap := dshVerifySnapshot{
		models:     models,
		chosen:     map[string]int{},
		listen:     "127.0.0.1:11435",
		apiKey:     "k",
		exportPath: filepath.Join(t.TempDir(), "provider-gateway.patch.yml"),
		configPath: filepath.Join("/Users/me", ".dsh", "profiles", "web", "cordis.patch.yml"),
		profile:    "web",
	}
	// 凭据文件里没有那个名字：DSH 取不到就会拒绝这条路由。
	snap.credentialsPath = missingCredentialPath(t)
	writeFakeDSH(t,
		dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName),
		dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName))
	res := verifyDSHPatch(snap)
	if !strings.Contains(strings.Join(res.Issues, "|"), "凭据文件里没有") {
		t.Fatalf("该报出凭据缺失：%v", res.Issues)
	}
	// 凭据在，但值是旧的：DSH 会拿旧密钥访问网关。
	snap.credentialsPath = writeFakeDSHCredentials(t, dshCredentialRefName, "old")
	res = verifyDSHPatch(snap)
	if !strings.Contains(strings.Join(res.Issues, "|"), "与网关密钥不一致") {
		t.Fatalf("该报出凭据与网关密钥不一致：%v", res.Issues)
	}
	// 凭据对上了：不该再有差异。
	snap.credentialsPath = writeFakeDSHCredentials(t, dshCredentialRefName, "k")
	res = verifyDSHPatch(snap)
	if len(res.Issues) != 0 {
		t.Fatalf("凭据一致时不该报差异：%v", res.Issues)
	}
	// 合成结果里还留着明文请求头：那是旧导出的内容。
	writeFakeDSH(t,
		dshFakeHeaderEntry(1000000, 1000, "http://127.0.0.1:11435/v1", "Bearer old"),
		dshFakeHeaderEntry(1000000, 1000, "http://127.0.0.1:11435/v1", "Bearer old"))
	res = verifyDSHPatch(snap)
	if !strings.Contains(strings.Join(res.Issues, "|"), "明文") {
		t.Fatalf("该报出残留的明文请求头：%v", res.Issues)
	}
}

// 磁盘上已有的导出文件可能权限更宽（0644）。
// 写进网关密钥之前必须收紧到 0600：同机的其它用户不该读到密钥。
func TestDSHExportTightensFilePermissions(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	if err := app.SetGatewayAPIKey("sk-secret-test"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "provider-gateway.patch.yml")
	if err := os.WriteFile(target, []byte("# 旧内容\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ExportHarness("dsh", target); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("导出文件权限 = %o, want 600", info.Mode().Perm())
	}
}

// 内容没变化时也要收紧权限：磁盘上那份旧的可能是 0644。
func TestDSHExportTightensPermissionsEvenWhenUnchanged(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	if err := app.SetGatewayAPIKey("sk-secret-test"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "provider-gateway.patch.yml")
	if _, err := app.ExportHarness("dsh", target); err != nil {
		t.Fatal(err)
	}
	// 权限被改宽了，但内容没变。
	if err := os.Chmod(target, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ExportHarness("dsh", target); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("导出文件权限 = %o, want 600", info.Mode().Perm())
	}
}
