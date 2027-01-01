package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"providergateway/internal/registry"
)

// 用户自己那一段 provider 已经指向网关：应用只改网关相关的键，
// 其它设置（重试次数、其它请求头、子段、段名）都要留着。
func TestApplyKeepsUserProviderSection(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("拿不到用户主目录")
	}
	catalog := filepath.Join(home, ".codex", "provider-gateway-models.json")
	rel := strings.TrimPrefix(catalog, home+string(filepath.Separator))
	tildeCatalog := "~/" + filepath.ToSlash(rel)

	existing := tomlText(
		"model_provider = \"provider-gw\"",
		"model = \"workbuddy/hy4.1-flash\"",
		"model_catalog_json = '"+tildeCatalog+"'",
		"",
		"[model_providers.provider-gw]",
		"name = \"provider-gw\"",
		"base_url = \"http://127.0.0.1:11435/v1\"",
		"wire_api = \"responses\"",
		"request_max_retries = 10",
		"stream_max_retries = 20",
		"http_headers = { Authorization = \"Bearer old-key\", \"X-Trace\" = \"on\" }",
		"",
		"[model_providers.provider-gw.capabilities]",
		"remote_compaction = \"unsupported\"",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: catalog,
		Model:       "workbuddy/hy4.1-flash",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)

	// provider id 沿用用户的，不再改写成 provider-gateway。
	if !strings.Contains(got, "model_provider = \"provider-gw\"") {
		t.Fatalf("provider id 被改写了：%s", got)
	}
	if strings.Contains(got, "[model_providers.provider-gateway]") {
		t.Fatalf("不该再写一段自己的 provider：%s", got)
	}
	// 用户自己的设置都还在。
	for _, want := range []string{
		"name = \"provider-gw\"",
		"request_max_retries = 10",
		"stream_max_retries = 20",
		"\"X-Trace\" = \"on\"",
		"[model_providers.provider-gw.capabilities]",
		"remote_compaction = \"unsupported\"",
		"model = \"workbuddy/hy4.1-flash\"",
		"model_catalog_json = '" + tildeCatalog + "'",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("用户自己的设置被弄丢了（%q）：%s", want, got)
		}
	}
	// 密钥换成新的，旧的不能留着。
	if strings.Contains(got, "old-key") {
		t.Fatalf("旧密钥还留着：%s", got)
	}
	if !strings.Contains(got, "Authorization = \"Bearer new-key\"") {
		t.Fatalf("新密钥没写进去：%s", got)
	}
}

// 没有指向网关的 provider 段：应用写自己那段（provider-gateway），
// 用户原来的段不动。
func TestApplyWritesManagedProviderSection(t *testing.T) {
	existing := tomlText(
		"model_provider = \"openai\"",
		"model = \"gpt-5\"",
		"",
		"[model_providers.openai]",
		"name = \"OpenAI\"",
		"base_url = \"https://api.openai.com/v1\"",
		"wire_api = \"responses\"",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if !strings.Contains(got, "model_provider = \"provider-gateway\"") {
		t.Fatalf("没把 provider 接到应用自己那段：%s", got)
	}
	for _, want := range []string{
		"[model_providers.provider-gateway]",
		"base_url = \"http://127.0.0.1:11435/v1\"",
		"wire_api = \"responses\"",
		"Authorization = \"Bearer new-key\"",
		"model = \"acme/first\"",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("应用自己那段没写对（%q）：%s", want, got)
		}
	}
	// 用户原来的 provider 段留着：不动用户自己的其它 provider。
	if !strings.Contains(got, "[model_providers.openai]") {
		t.Fatalf("用户的 provider 段被删了：%s", got)
	}
}

// http_headers 用点号键写法：不能另插一行同名整键（那是重复键，Codex 会拒绝加载）。
func TestApplyKeepsDottedHTTPHeaders(t *testing.T) {
	existing := tomlText(
		"model_provider = \"provider-gw\"",
		"model_catalog_json = '/Users/liyou/.codex/provider-gateway-models.json'",
		"",
		"[model_providers.provider-gw]",
		"name = \"provider-gw\"",
		"base_url = \"http://127.0.0.1:11435/v1\"",
		"wire_api = \"responses\"",
		"http_headers.X-Trace = \"on\"",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if strings.Contains(got, "http_headers = ") {
		t.Fatalf("又插了一个同名整键（重复键）：%s", got)
	}
	if !strings.Contains(got, "http_headers.Authorization = \"Bearer new-key\"") {
		t.Fatalf("没沿用点号键写法写进 Authorization：%s", got)
	}
	if !strings.Contains(got, "http_headers.X-Trace = \"on\"") {
		t.Fatalf("用户的点号键被弄丢了：%s", got)
	}
}

// http_headers 的值认不出来时宁可报错中止，也不能写出重复键把用户的配置弄坏。
func TestApplyRefusesUnknownHTTPHeaders(t *testing.T) {
	existing := tomlText(
		"model_provider = \"provider-gw\"",
		"model_catalog_json = '/Users/liyou/.codex/provider-gateway-models.json'",
		"",
		"[model_providers.provider-gw]",
		"name = \"provider-gw\"",
		"base_url = \"http://127.0.0.1:11435/v1\"",
		"http_headers = not-an-inline-table",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err == nil {
		t.Fatalf("认不出来的 http_headers 该报错中止，却写出了文件：%s", string(out))
	}
	if out != nil {
		t.Fatalf("报错时不该返回内容：%s", string(out))
	}
}

// 地址等价时保留用户原写法，不做无意义的改写。
func TestApplyKeepsEquivalentBaseURL(t *testing.T) {
	existing := tomlText(
		"model_provider = \"provider-gw\"",
		"model_catalog_json = '/Users/liyou/.codex/provider-gateway-models.json'",
		"",
		"[model_providers.provider-gw]",
		"name = \"provider-gw\"",
		"base_url = \"http://localhost:11435/v1/\"",
		"wire_api = \"responses\"",
		"http_headers = { Authorization = \"Bearer old-key\" }",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if !strings.Contains(got, "base_url = \"http://localhost:11435/v1/\"") {
		t.Fatalf("等价的地址不该被改写：%s", got)
	}
	if !strings.Contains(got, "Authorization = \"Bearer new-key\"") {
		t.Fatalf("密钥没更新：%s", got)
	}
}

// 跨行内联表也要能合并：不能认不出结尾就中止，也不能把表截断。
func TestApplyMergesMultilineHTTPHeaders(t *testing.T) {
	existing := tomlText(
		"model_provider = \"provider-gw\"",
		"model_catalog_json = '/Users/liyou/.codex/provider-gateway-models.json'",
		"",
		"[model_providers.provider-gw]",
		"name = \"provider-gw\"",
		"base_url = \"http://127.0.0.1:11435/v1\"",
		"http_headers = {",
		"  Authorization = \"Bearer old-key\",",
		"  \"X-Trace\" = \"on\",",
		"}",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if strings.Count(got, "http_headers") != 1 {
		t.Fatalf("不该出现第二处 http_headers：%s", got)
	}
	if !strings.Contains(got, "Authorization = \"Bearer new-key\"") {
		t.Fatalf("跨行内联表没合并上：%s", got)
	}
	if !strings.Contains(got, "\"X-Trace\" = \"on\"") {
		t.Fatalf("用户的其它请求头被弄丢了：%s", got)
	}
}

// countTOMLKey 数一份 TOML 里某个整键出现了几次（用来确认没写出重复键）。
func countTOMLKey(text, key string) int {
	n := 0
	for _, ln := range strings.Split(text, "\n") {
		parts := splitTOMLKeyParts(tomlLineKey(ln))
		if len(parts) == 1 && parts[0] == key {
			n++
		}
	}
	return n
}

// countTOMLDottedKey 数点号键（http_headers.Authorization）出现了几次。
func countTOMLDottedKey(text, root, child string) int {
	n := 0
	for _, ln := range strings.Split(text, "\n") {
		parts := splitTOMLKeyParts(tomlLineKey(ln))
		if len(parts) == 2 && parts[0] == root && parts[1] == child {
			n++
		}
	}
	return n
}

// 键名带引号或点两侧带空格时也要认出来：
// 认错就会另插一行同名键（重复键，Codex 会拒绝加载整份配置）。
func TestApplyHandlesQuotedAndSpacedKeys(t *testing.T) {
	existing := tomlText(
		"\"model_provider\" = \"provider-gw\"",
		"model_catalog_json = '/Users/liyou/.codex/provider-gateway-models.json'",
		"",
		"[model_providers.provider-gw]",
		"\"name\" = \"provider-gw\"",
		"\"base_url\" = \"http://127.0.0.1:11435/v1\"",
		"http_headers . Authorization = \"Bearer old-key\"",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, key := range []string{"model_provider", "base_url", "name"} {
		if n := countTOMLKey(got, key); n != 1 {
			t.Fatalf("%s 出现了 %d 次（重复键会让 Codex 拒绝加载）：%s", key, n, got)
		}
	}
	// 用户用的是点号键：不该另插一个 http_headers 整键，那正是重复键。
	if n := countTOMLKey(got, "http_headers"); n != 0 {
		t.Fatalf("又插了一个 http_headers 整键（重复键）：%s", got)
	}
	if n := countTOMLDottedKey(got, "http_headers", "Authorization"); n != 1 {
		t.Fatalf("http_headers.Authorization 出现了 %d 次：%s", n, got)
	}
	if !strings.Contains(got, "Bearer new-key") {
		t.Fatalf("密钥没更新：%s", got)
	}
	if !strings.Contains(got, "http_headers . Authorization = \"Bearer new-key\"") {
		t.Fatalf("没沿用用户带空格的键写法：%s", got)
	}
}

// provider 段缺 name 时要补上：Codex 缺了会拒绝加载整份配置。
func TestApplyAddsMissingProviderName(t *testing.T) {
	existing := tomlText(
		"model_provider = \"provider-gw\"",
		"model_catalog_json = '/Users/liyou/.codex/provider-gateway-models.json'",
		"",
		"[model_providers.provider-gw]",
		"base_url = \"http://127.0.0.1:11435/v1\"",
		"http_headers = { Authorization = \"Bearer old-key\" }",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if !strings.Contains(got, "name = \"provider-gw\"") {
		t.Fatalf("没给缺 name 的 provider 段补上：%s", got)
	}
	if n := countTOMLKey(got, "name"); n != 1 {
		t.Fatalf("name 出现了 %d 次：%s", n, got)
	}
}

// 段标题后面带注释也要认得出：不能把顶层键插到段后面，也不能写出第二个同名段。
func TestApplyHandlesSectionHeaderComment(t *testing.T) {
	existing := tomlText(
		"model_provider = \"provider-gw\"",
		"model_catalog_json = '/Users/liyou/.codex/provider-gateway-models.json'",
		"",
		"[model_providers.provider-gw]  # 网关",
		"name = \"provider-gw\"",
		"base_url = \"http://127.0.0.1:11435/v1\"",
		"wire_api = \"responses\"",
		"http_headers = { Authorization = \"Bearer old-key\" }",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if n := strings.Count(got, "[model_providers.provider-gw]"); n != 1 {
		t.Fatalf("provider 段出现了 %d 次（重复段 Codex 会拒绝加载）：%s", n, got)
	}
	if strings.Index(got, "model_provider") > strings.Index(got, "[model_providers") {
		t.Fatalf("顶层键被插到段后面了：%s", got)
	}
	if !strings.Contains(got, "Bearer new-key") {
		t.Fatalf("密钥没更新：%s", got)
	}
}

// provider 用点号键写的：本应用不改写它（改写会写出重复的表）。
func TestApplyRefusesDottedProvider(t *testing.T) {
	existing := tomlText(
		"model_provider = \"provider-gw\"",
		"model_catalog_json = '/Users/liyou/.codex/provider-gateway-models.json'",
		"model_providers.provider-gw.name = \"provider-gw\"",
		"model_providers.provider-gw.base_url = \"http://127.0.0.1:11435/v1\"",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err == nil {
		t.Fatalf("点号键写法的 provider 该中止，却写出了文件：%s", string(out))
	}
	if out != nil {
		t.Fatalf("中止时不该返回内容：%s", string(out))
	}
}

// [desktop] 段带注释、键名带引号：不能写出第二个段或重复键。
func TestApplyHandlesDesktopSectionVariants(t *testing.T) {
	existing := tomlText(
		"model_provider = \"provider-gateway\"",
		"",
		"[desktop]  # 桌面设置",
		"\"enabled-reasoning-efforts\" = [\"low\", \"high\"]",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if n := strings.Count(got, "[desktop]"); n != 1 {
		t.Fatalf("[desktop] 出现了 %d 次（重复段 Codex 会拒绝加载）：%s", n, got)
	}
	if n := countTOMLKey(got, "enabled-reasoning-efforts"); n != 1 {
		t.Fatalf("enabled-reasoning-efforts 出现了 %d 次：%s", n, got)
	}
	if !strings.Contains(got, "\"low\", \"high\"") {
		t.Fatalf("用户自己设的推理档位被改了：%s", got)
	}
}

// 只有子段、没有父段时：新写的父段要插在子段前面
// （TOML 1.0：先定义子表再定义父表是无效写法）。
func TestApplyInsertsParentBeforeSubSection(t *testing.T) {
	existing := tomlText(
		"model_provider = \"provider-gateway\"",
		"",
		"[model_providers.provider-gateway.capabilities]",
		"remote_compaction = \"unsupported\"",
		"",
		"[desktop.appearanceDarkChromeTheme]",
		"accent = \"#10e82f\"",
	)
	out, err := updateCodexConfigTOML([]byte(existing), codexApplyOptions{
		CatalogPath: "/Users/liyou/.codex/provider-gateway-models.json",
		Model:       "acme/first",
		BaseURL:     "http://127.0.0.1:11435/v1",
		APIKey:      "new-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	parent := strings.Index(got, "[model_providers.provider-gateway]\n")
	child := strings.Index(got, "[model_providers.provider-gateway.capabilities]")
	if parent < 0 || child < 0 || parent > child {
		t.Fatalf("provider 父段没插在子段前面：%s", got)
	}
	desktop := strings.Index(got, "[desktop]\n")
	desktopChild := strings.Index(got, "[desktop.appearanceDarkChromeTheme]")
	if desktop < 0 || desktopChild < 0 || desktop > desktopChild {
		t.Fatalf("[desktop] 没插在子段前面：%s", got)
	}
}

// 顶层 model：还在导出列表里就保留，不在才回退到第一个。
func TestCodexModelToWrite(t *testing.T) {
	models := []*registry.Model{
		{Provider: "acme", ID: "first"},
		{Provider: "acme", ID: "second"},
	}
	if got := codexModelToWrite([]byte(tomlText("model = \"acme/second\"")), models); got != "acme/second" {
		t.Fatalf("还在列表里的模型被换掉了：%q", got)
	}
	if got := codexModelToWrite([]byte(tomlText("model = \"acme/gone\"")), models); got != "acme/first" {
		t.Fatalf("模型不在列表里时该回退到第一个：%q", got)
	}
	if got := codexModelToWrite(nil, models); got != "acme/first" {
		t.Fatalf("没有 model 时该用第一个：%q", got)
	}
	if got := codexModelToWrite(nil, nil); got != "" {
		t.Fatalf("没有模型时不该写 model：%q", got)
	}
}
