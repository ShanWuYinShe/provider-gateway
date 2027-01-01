package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hasIssueContaining(issues []string, want string) bool {
	for _, s := range issues {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}

// tomlText 把若干行拼成一份 TOML 内容（测试里不用反引号，免得和模板串打架）。
func tomlText(lines ...string) string {
	return strings.Join(lines, "\n") + "\n"
}

// 接线检查：导出的模型目录写对了，Codex 未必会用它。
// 逐项核对 model_catalog_json / model_provider / provider 区块 / base_url。
func TestCodexWiringIssues(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.toml")
	catalog := filepath.Join(dir, "provider-gateway-models.json")
	base := "http://127.0.0.1:11437/v1"
	good := tomlText(
		"model_provider = \"provider-gateway\"",
		"model_catalog_json = '"+catalog+"'",
		"model = \"deepseek/deepseek-v4-pro\"",
		"",
		"[model_providers.provider-gateway]",
		"name = \"Provider Gateway\"",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
	)

	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(cfg, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	// 配置正确时不该有问题。
	write(good)
	issues, wired := codexWiringIssues(cfg, catalog, base, "")
	if len(issues) != 0 || !wired {
		t.Fatalf("配置正确却报出问题：%v（wired=%v）", issues, wired)
	}

	// 指向别的文件：要说清现在指向哪里。
	other := filepath.Join(dir, "old-models.json")
	write(strings.Replace(good, catalog, other, 1))
	if issues, _ := codexWiringIssues(cfg, catalog, base, ""); !hasIssueContaining(issues, other) {
		t.Fatalf("没指出指向了别的文件：%v", issues)
	}

	// Codex 实际在用的 provider 没有对应区块。
	write(strings.Replace(good, "model_provider = \"provider-gateway\"", "model_provider = \"openai\"", 1))
	if issues, _ := codexWiringIssues(cfg, catalog, base, ""); !hasIssueContaining(issues, "openai") {
		t.Fatalf("没指出 provider 不对：%v", issues)
	}

	// provider 区块缺失。
	write(tomlText(
		"model_provider = \"provider-gateway\"",
		"model_catalog_json = '"+catalog+"'",
	))
	issues, wired = codexWiringIssues(cfg, catalog, base, "")
	if !hasIssueContaining(issues, "model_providers.provider-gateway") {
		t.Fatalf("没指出缺 provider 区块：%v", issues)
	}
	if wired {
		t.Fatalf("缺 provider 区块却算接上了：%v", issues)
	}

	// base_url 还是旧地址。
	write(strings.Replace(good, base, "http://127.0.0.1:9999/v1", 1))
	if issues, _ := codexWiringIssues(cfg, catalog, base, ""); !hasIssueContaining(issues, "9999") {
		t.Fatalf("没指出网关地址过期：%v", issues)
	}

	// 用户可以给自己的 provider 起别的名字：只要它指着网关就算接上了。
	custom := tomlText(
		"model_provider = \"provider-gw\"",
		"model_catalog_json = '"+catalog+"'",
		"",
		"[model_providers.provider-gw]",
		"name = \"provider-gw\"",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
	)
	write(custom)
	if issues, wired := codexWiringIssues(cfg, catalog, base, ""); len(issues) != 0 || !wired {
		t.Fatalf("自定义 provider 名指向网关时不该报问题：%v（wired=%v）", issues, wired)
	}

	// ~ 开头的路径：实测 Codex 从配置文件读取时会展开它，
	// 展开后是同一个文件就不该报问题。
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("拿不到用户主目录")
	}
	tildeCatalog := filepath.Join(home, ".codex", "pg-wiring-test-models.json")
	rel := strings.TrimPrefix(tildeCatalog, home+string(filepath.Separator))
	tildeValue := "~/" + filepath.ToSlash(rel)
	write(tomlText(
		"model_provider = \"provider-gateway\"",
		"model_catalog_json = '"+tildeValue+"'",
		"",
		"[model_providers.provider-gateway]",
		"name = \"provider-gateway\"",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
	))
	issues, wired = codexWiringIssues(cfg, tildeCatalog, base, "")
	if len(issues) != 0 || !wired {
		t.Fatalf("~ 路径展开后是同一个文件，不该报问题：%v（wired=%v）", issues, wired)
	}

	// ~ 指向别的文件：按「指向别处」报，不再说「Codex 不会展开 ~」。
	write(tomlText(
		"model_provider = \"provider-gateway\"",
		"model_catalog_json = '~/.codex/other-models.json'",
		"",
		"[model_providers.provider-gateway]",
		"name = \"provider-gateway\"",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
	))
	issues, wired = codexWiringIssues(cfg, tildeCatalog, base, "")
	if !hasIssueContaining(issues, "other-models.json") {
		t.Fatalf("没指出 ~ 指向了别的文件：%v", issues)
	}
	if wired {
		t.Fatalf("~ 指向别的文件却算接上了：%v", issues)
	}
	if hasIssueContaining(issues, "不会展开") {
		t.Fatalf("不该再说 Codex 不会展开 ~：%v", issues)
	}

	// ~user 这种写法 Codex 不认：按指向别处报。
	write(tomlText(
		"model_provider = \"provider-gateway\"",
		"model_catalog_json = '~someone/.codex/models.json'",
		"",
		"[model_providers.provider-gateway]",
		"name = \"provider-gateway\"",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
	))
	if issues, _ := codexWiringIssues(cfg, tildeCatalog, base, ""); !hasIssueContaining(issues, "~someone") {
		t.Fatalf("没指出 ~user 写法读不到：%v", issues)
	}

	// 地址写法不同但指向同一个：不该报「不是网关现在的地址」。
	write(strings.Replace(good, base, "http://localhost:11437/v1/", 1))
	if issues, wired := codexWiringIssues(cfg, catalog, base, ""); len(issues) != 0 || !wired {
		t.Fatalf("同一地址的不同写法不该报问题：%v（wired=%v）", issues, wired)
	}

	// CRLF 与行尾注释都要能读出来。
	crlf := strings.ReplaceAll(good, "\n", "\r\n")
	crlf = strings.Replace(crlf, "model_provider = \"provider-gateway\"", "model_provider = \"provider-gateway\"  # 网关", 1)
	write(crlf)
	if issues, _ := codexWiringIssues(cfg, catalog, base, ""); len(issues) != 0 {
		t.Fatalf("CRLF/带注释时不该报问题：%v", issues)
	}

	// config.toml 里的 [profiles.*] 当前已不生效：不能拿它当「provider 可能来自 profile」。
	write(tomlText(
		"model_catalog_json = '"+catalog+"'",
		"",
		"[model_providers.provider-gateway]",
		"name = \"provider-gateway\"",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
		"",
		"[profiles.work]",
		"model_provider = \"openai\"",
	))
	issues, wired = codexWiringIssues(cfg, catalog, base, "")
	if !hasIssueContaining(issues, "model_provider") {
		t.Fatalf("没指出缺顶层 model_provider：%v", issues)
	}
	if wired {
		t.Fatalf("profiles 段当前不生效，没有顶层 model_provider 就是没接上：%v", issues)
	}

	// 顶层旧写法 profile：Codex 会拒绝加载整份配置。
	write(tomlText(
		"model_provider = \"provider-gateway\"",
		"profile = \"work\"",
		"model_catalog_json = '"+catalog+"'",
		"",
		"[model_providers.provider-gateway]",
		"name = \"provider-gateway\"",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
	))
	issues, wired = codexWiringIssues(cfg, catalog, base, "")
	if !hasIssueContaining(issues, "profile") {
		t.Fatalf("没指出旧写法 profile 会让 Codex 拒绝加载：%v", issues)
	}
	if wired {
		t.Fatalf("配置根本加载不了，不该算接上：%v", issues)
	}

	// provider 段缺 name：Codex 会拒绝加载整份配置，要报出来。
	noName := tomlText(
		"model_provider = \"provider-gateway\"",
		"model_catalog_json = '"+catalog+"'",
		"",
		"[model_providers.provider-gateway]",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
	)
	write(noName)
	issues, wired = codexWiringIssues(cfg, catalog, base, "")
	if !hasIssueContaining(issues, "没有 name") {
		t.Fatalf("没指出 provider 段缺 name：%v", issues)
	}
	if wired {
		t.Fatalf("配置根本加载不了，不该算接上：%v", issues)
	}

	// 配置文件不存在。
	issues, wired = codexWiringIssues(filepath.Join(dir, "missing.toml"), catalog, base, "")
	if len(issues) == 0 || wired {
		t.Fatalf("配置文件不存在却没说问题：%v（wired=%v）", issues, wired)
	}
}

// 选中的模型不在 Codex 真正加载的那份目录里：要说清是"退回默认元数据"，不是"加载不到"。
func TestCodexModelWiringIssue(t *testing.T) {
	dir := t.TempDir()
	catalog := filepath.Join(dir, "models.json")
	if err := os.WriteFile(catalog, []byte("{\"models\":[{\"slug\":\"acme/first\"}]}"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "config.toml")
	write := func(model, cat string) {
		t.Helper()
		if err := os.WriteFile(cfg, []byte("model = \""+model+"\"\nmodel_catalog_json = '"+cat+"'\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("acme/first", catalog)
	if msg := codexModelWiringIssue(cfg); msg != "" {
		t.Fatalf("目录里有这个模型，不该报：%s", msg)
	}
	write("acme/gone", catalog)
	msg := codexModelWiringIssue(cfg)
	if !strings.Contains(msg, "acme/gone") || !strings.Contains(msg, "默认元数据") {
		t.Fatalf("没把模型不在目录里说清楚：%q", msg)
	}
	write("acme/gone", filepath.Join(dir, "missing.json"))
	if msg := codexModelWiringIssue(cfg); msg != "" {
		t.Fatalf("目录读不到时不该报：%s", msg)
	}
}

// 没接上网关时不该去跑 CLI 比对：先说清楚缺什么接线。
func TestVerifyCodexWithoutWiring(t *testing.T) {
	res := verifyCodexCatalog(codexVerifySnapshot{configPath: filepath.Join(t.TempDir(), "config.toml")})
	if res.Status != harnessVerifyUnavailable {
		t.Fatalf("没接上网关却给了别的状态：%+v", res)
	}
	if !strings.Contains(res.Summary, "还没接上网关") {
		t.Fatalf("没说还没接上网关：%q", res.Summary)
	}
	if len(res.Wiring) == 0 {
		t.Fatal("没接上网关时也没说接线哪里不对")
	}
}

// 网关换了密钥之后，Codex 配置里还是旧的：请求会被网关拒绝（401）。
// 这在目录渲染里看不出来（codex debug models 不看鉴权），校验必须说出来。
func TestCodexWiringIssuesGatewayKey(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.toml")
	catalog := filepath.Join(dir, "provider-gateway-models.json")
	base := "http://127.0.0.1:11437/v1"
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(cfg, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	withKey := tomlText(
		"model_provider = \"provider-gateway\"",
		"model_catalog_json = '"+catalog+"'",
		"",
		"[model_providers.provider-gateway]",
		"name = \"Provider Gateway\"",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
		"http_headers = { Authorization = \"Bearer sk-new\" }",
	)
	write(withKey)
	// 密钥一致：没问题。
	issues, wired := codexWiringIssues(cfg, catalog, base, "Bearer sk-new")
	if len(issues) != 0 || !wired {
		t.Fatalf("密钥一致却报出问题：%v（wired=%v）", issues, wired)
	}
	// 还是旧密钥：要说出来。
	issues, _ = codexWiringIssues(cfg, catalog, base, "Bearer sk-newer")
	if !hasIssueContaining(issues, "网关密钥与当前不一致") {
		t.Fatalf("没指出网关密钥过期了：%v", issues)
	}
	// 整个头都没有：也要说出来。
	write(tomlText(
		"model_provider = \"provider-gateway\"",
		"model_catalog_json = '"+catalog+"'",
		"",
		"[model_providers.provider-gateway]",
		"name = \"Provider Gateway\"",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
	))
	issues, _ = codexWiringIssues(cfg, catalog, base, "Bearer sk-new")
	if !hasIssueContaining(issues, "没有 Authorization 头") {
		t.Fatalf("没指出缺少 Authorization 头：%v", issues)
	}
	// 网关没设密钥：不该提这个要求。
	issues, wired = codexWiringIssues(cfg, catalog, base, "")
	if len(issues) != 0 || !wired {
		t.Fatalf("网关没设密钥时不该提鉴权要求：%v（wired=%v）", issues, wired)
	}
}

// http_headers 有三种写法，取值都要认。
func TestCodexProviderAuthorizationForms(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
	}{
		{"内联表", []string{
			"[model_providers.gw]",
			"http_headers = { Authorization = \"Bearer k\", X-Test = \"1\" }",
		}},
		{"内联表跨多行", []string{
			"[model_providers.gw]",
			"http_headers = {",
			"  Authorization = \"Bearer k\",",
			"}",
		}},
		{"点号键", []string{
			"[model_providers.gw]",
			"http_headers.Authorization = \"Bearer k\"",
		}},
		{"子段", []string{
			"[model_providers.gw]",
			"",
			"[model_providers.gw.http_headers]",
			"Authorization = \"Bearer k\"",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := codexProviderAuthState(c.lines, "model_providers.gw")
			if st.Value != "Bearer k" {
				t.Fatalf("Authorization = %q, want Bearer k", st.Value)
			}
			if !st.HasHeaders || !st.Readable {
				t.Fatalf("状态不对：%+v", st)
			}
		})
	}
	// 没有 http_headers：HasHeaders 为 false，但仍是「认得出来」。
	st := codexProviderAuthState([]string{"[model_providers.gw]", "name = \"x\""}, "model_providers.gw")
	if st.Value != "" || st.HasHeaders || !st.Readable {
		t.Fatalf("没有 http_headers 时状态不对：%+v", st)
	}
	// 值认不出来：如实说认不出来，不能当成「没有这个头」。
	broken := codexProviderAuthState([]string{"[model_providers.gw]", "http_headers = { Authorization = "}, "model_providers.gw")
	if broken.Readable || !broken.HasHeaders {
		t.Fatalf("认不出来时状态不对：%+v", broken)
	}
}

// http_headers 的值认不出来：要单独说，不能当成「没有这个头」。
func TestCodexWiringIssuesUnreadableHeaders(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.toml")
	catalog := filepath.Join(dir, "provider-gateway-models.json")
	base := "http://127.0.0.1:11437/v1"
	if err := os.WriteFile(cfg, []byte(tomlText(
		"model_provider = \"provider-gateway\"",
		"model_catalog_json = '"+catalog+"'",
		"",
		"[model_providers.provider-gateway]",
		"name = \"Provider Gateway\"",
		"base_url = \""+base+"\"",
		"wire_api = \"responses\"",
		"http_headers = { Authorization = ",
	)), 0600); err != nil {
		t.Fatal(err)
	}
	issues, _ := codexWiringIssues(cfg, catalog, base, "Bearer sk-new")
	if !hasIssueContaining(issues, "认不出来") {
		t.Fatalf("没指出 http_headers 的值认不出来：%v", issues)
	}
	if hasIssueContaining(issues, "没有 Authorization 头") {
		t.Fatalf("认不出来不该说成「没有这个头」：%v", issues)
	}
}

// 点号键写法的 provider：那形状的 http_headers 在段外，本应用也改不了它。
// 报成「没有 Authorization 头」会让人去点一个点不动的按钮。
func TestCodexWiringIssuesDottedProvider(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.toml")
	catalog := filepath.Join(dir, "provider-gateway-models.json")
	base := "http://127.0.0.1:11437/v1"
	if err := os.WriteFile(cfg, []byte(tomlText(
		"model_provider = \"provider-gateway\"",
		"model_catalog_json = '"+catalog+"'",
		"model_providers.provider-gateway.name = \"Provider Gateway\"",
		"model_providers.provider-gateway.base_url = \""+base+"\"",
		"model_providers.provider-gateway.http_headers.Authorization = \"Bearer sk-new\"",
	)), 0600); err != nil {
		t.Fatal(err)
	}
	issues, _ := codexWiringIssues(cfg, catalog, base, "Bearer sk-new")
	if hasIssueContaining(issues, "Authorization") {
		t.Fatalf("点号键 provider 不该报鉴权问题：%v", issues)
	}
}
