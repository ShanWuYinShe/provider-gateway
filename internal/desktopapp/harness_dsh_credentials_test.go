package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 凭据文件：refs 段里加一条引用名，别的内容一个字都不能动。
func TestPlanDSHCredentialAddsMissingRef(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.yaml")
	original := "version: 1\nrecords:\n  some-login:\n    kind: oauth\n    payload:\n      token: \"secret-token\"\nrefs:\n  OTHER_KEY: \"other-value\"\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	plan := planDSHCredential(path, "PROVIDER_GW_API_KEY", "sk-gw")
	if plan.Err != nil {
		t.Fatalf("不该报错: %v", plan.Err)
	}
	if !plan.Changed {
		t.Fatal("缺引用名时该改")
	}
	if plan.HadRef {
		t.Fatal("原来没有这个引用名")
	}
	got := string(plan.NewData)
	if !strings.Contains(got, "PROVIDER_GW_API_KEY: \"sk-gw\"") {
		t.Fatalf("没写进新的引用名:\n%s", got)
	}
	// 其它内容必须逐字保留：DSH 自己的登录记录不能被碰。
	if !strings.Contains(got, "token: \"secret-token\"") || !strings.Contains(got, "OTHER_KEY: \"other-value\"") {
		t.Fatalf("把别人��内容弄丢了:\n%s", got)
	}
	if !strings.Contains(got, "version: 1") {
		t.Fatalf("version 行不见了:\n%s", got)
	}
}

// 已经有同名引用：值一样就不动，不一样才改（并把旧值报出来）。
func TestPlanDSHCredentialUpdatesDifferentValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.yaml")
	original := "version: 1\nrefs:\n  PROVIDER_GW_API_KEY: \"old-key\"\n  OTHER: \"x\"\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	plan := planDSHCredential(path, "PROVIDER_GW_API_KEY", "new-key")
	if plan.Err != nil {
		t.Fatalf("不该报错: %v", plan.Err)
	}
	if !plan.Changed || !plan.HadRef {
		t.Fatalf("该改并报出原来的值: %+v", plan)
	}
	if plan.OldValue != "old-key" {
		t.Fatalf("旧值 = %q, want old-key", plan.OldValue)
	}
	got := string(plan.NewData)
	if !strings.Contains(got, "PROVIDER_GW_API_KEY: \"new-key\"") {
		t.Fatalf("没换成新值:\n%s", got)
	}
	if !strings.Contains(got, "OTHER: \"x\"") {
		t.Fatalf("别的引用名被弄丢了:\n%s", got)
	}

	// 值已经一样：不动。
	plan = planDSHCredential(path, "PROVIDER_GW_API_KEY", "old-key")
	if plan.Changed {
		t.Fatal("值一样时不该改")
	}
}

// 形状不认识就不动：缺 version、flow 写法、别名，一律拒绝。
func TestPlanDSHCredentialRefusesUnknownShape(t *testing.T) {
	cases := map[string]string{
		"没有 version": "refs:\n  A: \"b\"\n",
		"版本不认识":      "version: 2\nrefs:\n  A: \"b\"\n",
		"内联写法":       "version: 1\nrefs: { A: \"b\" }\n",
		"带别名":        "version: 1\nrefs:\n  A: *anchor\n",
		"嵌套结构":       "version: 1\nrefs:\n  A:\n    b: c\n",
	}
	for name, content := range cases {
		dir := t.TempDir()
		path := filepath.Join(dir, ".credentials.yaml")
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		plan := planDSHCredential(path, "PROVIDER_GW_API_KEY", "sk-gw")
		if plan.Err == nil {
			t.Fatalf("%s：形状不认识时该报错", name)
		}
		if plan.Changed {
			t.Fatalf("%s：形状不认识时不该改", name)
		}
		// 文件必须原样不动。
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != content {
			t.Fatalf("%s：文件被改了:\n%s", name, raw)
		}
		// 真正写的时候也要拒绝：不能绕过计划直接写。
		if _, err := ensureDSHCredential(path, "PROVIDER_GW_API_KEY", "sk-gw"); err == nil {
			t.Fatalf("%s：写入时该拒绝", name)
		}
		raw, _ = os.ReadFile(path)
		if string(raw) != content {
			t.Fatalf("%s：写入时把文件改了:\n%s", name, raw)
		}
	}
}

// 真正写盘：写进去的值要对，权限是 0600，其它内容保留。
func TestEnsureDSHCredentialWritesRef(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.yaml")
	original := "version: 1\nrefs:\n  OTHER: \"x\"\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	upd, err := ensureDSHCredential(path, "PROVIDER_GW_API_KEY", "sk-gw")
	if err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if !upd.Written {
		t.Fatal("该写入")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "PROVIDER_GW_API_KEY: \"sk-gw\"") {
		t.Fatalf("没写进去:\n%s", raw)
	}
	if !strings.Contains(string(raw), "OTHER: \"x\"") {
		t.Fatalf("别的内容被弄丢了:\n%s", raw)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("凭据文件权限 = %o, want 600", info.Mode().Perm())
	}
	// 读回来要对得上。
	value, found, err := dshCredentialValue(path, "PROVIDER_GW_API_KEY")
	if err != nil || !found || value != "sk-gw" {
		t.Fatalf("读回来 = %q %v %v", value, found, err)
	}
}

// 文件不存在时新建一份最小可用的。
func TestEnsureDSHCredentialCreatesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.yaml")
	upd, err := ensureDSHCredential(path, "PROVIDER_GW_API_KEY", "sk-gw")
	if err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if !upd.Written || upd.Existed {
		t.Fatalf("该新建文件: %+v", upd)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "version: 1") || !strings.Contains(string(raw), "PROVIDER_GW_API_KEY: \"sk-gw\"") {
		t.Fatalf("新建的文件不对:\n%s", raw)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("凭据文件权限 = %o, want 600", info.Mode().Perm())
	}
}

// 值里带引号或反斜杠时也要写得进去、读得出来。
func TestEnsureDSHCredentialEscapesValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.yaml")
	if err := os.WriteFile(path, []byte("version: 1\nrefs:\n  OTHER: \"x\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tricky := `sk-"weird"\value`
	if _, err := ensureDSHCredential(path, "PROVIDER_GW_API_KEY", tricky); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	value, found, err := dshCredentialValue(path, "PROVIDER_GW_API_KEY")
	if err != nil || !found {
		t.Fatalf("读不到: %v %v", found, err)
	}
	if value != tricky {
		t.Fatalf("读回来 = %q, want %q", value, tricky)
	}
}

// 应用 DSH 时：补丁里写凭据名，密钥写进 DSH 自己的凭据文件。
func TestApplyHarnessDSHWritesCredentialFile(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	if err := app.SetGatewayAPIKey("sk-gw-test"); err != nil {
		t.Fatal(err)
	}
	web := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", []string{web}); err != nil {
		t.Fatal(err)
	}
	exportPath := filepath.Join(dshHome, "provider-gateway.patch.yml")
	if _, err := app.ApplyHarness("dsh", exportPath, ""); err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	// 补丁里只有凭据名，没有密钥。
	raw, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "apiKeyEnv: \"PROVIDER_GW_API_KEY\"") {
		t.Fatalf("补丁里没有凭据名:\n%s", raw)
	}
	if strings.Contains(string(raw), "sk-gw-test") {
		t.Fatalf("补丁里不该出现网关密钥:\n%s", raw)
	}
	// 密钥写进了 DSH 的凭据文件。
	credPath := filepath.Join(dshHome, ".credentials.yaml")
	value, found, err := dshCredentialValue(credPath, dshCredentialRefName)
	if err != nil || !found {
		t.Fatalf("凭据文件里没有那条凭据: %v %v", found, err)
	}
	if value != "sk-gw-test" {
		t.Fatalf("凭据值不对: %q", value)
	}
}

// 网关没设密钥时不写凭据：那个引用名对应的凭据并不存在，
// 写进去只会让人以为配好了。
func TestApplyHarnessDSHWithoutGatewayKeySkipsCredential(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	web := dshProfileFile(t, dshHome, "web", "- insert:\n    - id: \"other-provider\"\n")
	if err := app.SetHarnessTargets("dsh", []string{web}); err != nil {
		t.Fatal(err)
	}
	exportPath := filepath.Join(dshHome, "provider-gateway.patch.yml")
	if _, err := app.ApplyHarness("dsh", exportPath, ""); err != nil {
		t.Fatalf("应用失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dshHome, ".credentials.yaml")); !os.IsNotExist(err) {
		t.Fatalf("没有网关密钥时不该建凭据文件")
	}
}

// 凭据文件对别人可读时 DSH 会拒绝启动：写完（或值已经一样时）都要收紧权限。
func TestEnsureDSHCredentialTightensPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.yaml")
	content := "version: 1\nrefs:\n  PROVIDER_GW_API_KEY: \"sk-gw\"\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	// 值已经一样：内容不用改，权限也要收紧。
	if _, err := ensureDSHCredential(path, "PROVIDER_GW_API_KEY", "sk-gw"); err != nil {
		t.Fatalf("收紧权限失败: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("凭据文件权限 = %o, want 600", info.Mode().Perm())
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != content {
		t.Fatalf("内容被改了:\n%s", raw)
	}
}

// 只点「仅导出文件」也要写凭据：
// 用户可能把导出的补丁拿自己去用，那条路不经过应用，凭据没人写就等于没有。
func TestExportHarnessDSHWritesCredentialFile(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	if err := app.SetGatewayAPIKey("sk-gw-test"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dshHome, "provider-gateway.patch.yml")
	res, err := app.ExportHarness("dsh", target)
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	if !strings.Contains(res.Message, "凭据") {
		t.Fatalf("结果消息里该说凭据写进去了: %q", res.Message)
	}
	credPath := filepath.Join(dshHome, ".credentials.yaml")
	value, found, err := dshCredentialValue(credPath, dshCredentialRefName)
	if err != nil || !found {
		t.Fatalf("凭据文件里没有那条凭据: %v %v", found, err)
	}
	if value != "sk-gw-test" {
		t.Fatalf("凭据值不对: %q", value)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "sk-gw-test") {
		t.Fatalf("导出文件里不该出现网关密钥:\n%s", raw)
	}
}
