package desktopapp

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// 真实 dsh --dump-config 输出的一段（我们 provider 条目所在的部分）。
const dshDumpSample = `# == @deepseek-ai/dsh-base
- id: tool-plugin-manager
  name: '@deepseek-ai/dsh-plugin-manager/tools'
  disabled: true
# == /tmp/provider-gateway.patch.yml
- id: llm-pi-ai-provider-gateway
  name: '@deepseek-ai/dsh-llm-pi-ai/provider'
  config:
    provider: provider-gateway
    displayName: Provider Gateway
    api: openai-completions
    baseURL: http://127.0.0.1:11435/v1
    models:
      - id: workbuddy/hy4.1-flash
        name: hy4.1-flash
        contextWindow: 960000
        maxTokens: 64000
        input:
          - text
        reasoningEfforts:
          high: high
      - id: opencode-go/deepseek-v4.1-flash
        name: deepseek-v4.1-flash
        contextWindow: 1000000
        maxTokens: 384000
        input:
          - text
# == @deepseek-ai/dsh-base
- id: timer
  name: '@deepseek-ai/cordis-plugin-timer'
`

// 用户点过「应用并备份」之后，profile 层里已经有一份旧的托管块，
// 合成树里会出现两个同名条目；--patch 覆盖层在最后，那份才生效。
const dshDumpWithStaleBlock = `# == /Users/me/.dsh/profiles/web/cordis.patch.yml
- id: llm-pi-ai-provider-gateway
  name: '@deepseek-ai/dsh-llm-pi-ai/provider'
  config:
    provider: provider-gateway
    models:
      - id: workbuddy/hy4.1-flash
        name: hy4.1-flash
        contextWindow: 111111
# == /tmp/provider-gateway.patch.yml
- id: llm-pi-ai-provider-gateway
  name: '@deepseek-ai/dsh-llm-pi-ai/provider'
  config:
    provider: provider-gateway
    models:
      - id: workbuddy/hy4.1-flash
        name: hy4.1-flash
        contextWindow: 960000
`

// 假 dsh CLI：带 --patch 时输出补丁层的内容，不带时输出 profile 层的内容。
// 用来确定性地测「DSH 直接启动时能不能用上网关」这条接线检查。
func writeFakeDSH(t *testing.T, patchOut, profileOut string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "dsh")
	script := "#!/bin/sh\nfor a in \"$@\"; do\n  if [ \"$a\" = \"--patch\" ]; then\n" +
		"cat <<'PG_PATCH_EOF'\n" + patchOut + "PG_PATCH_EOF\n    exit 0\n  fi\ndone\n" +
		"cat <<'PG_PROFILE_EOF'\n" + profileOut + "PG_PROFILE_EOF\n"
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// dshFakeEntry 造一条我们 provider 条目的合成结果（凭据引用的形式）。
func dshFakeEntry(contextWindow, maxTokens int, baseURL, ref string) string {
	return "- id: llm-pi-ai-provider-gateway\n" +
		"  name: '@deepseek-ai/dsh-llm-pi-ai/provider'\n" +
		"  config:\n" +
		"    provider: provider-gateway\n" +
		"    baseURL: " + baseURL + "\n" +
		"    apiKeyEnv: " + ref + "\n" +
		"    models:\n" +
		"      - id: acme/m1\n" +
		"        name: acme/m1\n" +
		"        contextWindow: " + strconv.Itoa(contextWindow) + "\n" +
		"        maxTokens: " + strconv.Itoa(maxTokens) + "\n"
}

// dshFakeHeaderEntry 是旧版导出写出来的条目：把明文密钥写在请求头里。
// 那种补丁文件里带着密钥，重新应用就会换成凭据引用。
func dshFakeHeaderEntry(contextWindow, maxTokens int, baseURL, auth string) string {
	return "- id: llm-pi-ai-provider-gateway\n" +
		"  name: '@deepseek-ai/dsh-llm-pi-ai/provider'\n" +
		"  config:\n" +
		"    provider: provider-gateway\n" +
		"    baseURL: " + baseURL + "\n" +
		"    headers:\n" +
		"      Authorization: " + auth + "\n" +
		"    models:\n" +
		"      - id: acme/m1\n" +
		"        name: acme/m1\n" +
		"        contextWindow: " + strconv.Itoa(contextWindow) + "\n" +
		"        maxTokens: " + strconv.Itoa(maxTokens) + "\n"
}

// writeFakeDSHCredentials 造一份 DSH 凭据文件：refs 段里放一个引用名。
//
// 不改 DSH_HOME：改了会让「不带 DSH_HOME 启动」那条对照路径跑偏。
// 测试自己把路径填进快照的 credentialsPath。
func writeFakeDSHCredentials(t *testing.T, ref, value string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".credentials.yaml")
	content := "version: 1\nrefs:\n  " + ref + ": \"" + value + "\"\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// missingCredentialPath 返回一个不存在的凭据文件路径（凭据缺失的情况）。
func missingCredentialPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), ".credentials.yaml")
}

func dshFakeOther() string {
	return "- id: other-entry\n  name: 'other'\n"
}

// DSH 接线：导出的补丁内容是对的，不等于 DSH 启动时会用它。
// 这里用假 CLI 把三种情况都走一遍。
func TestVerifyDSHWiring(t *testing.T) {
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
	// 凭据文件里要有那个引用名，且值与网关密钥一致：否则会报凭据问题。
	snap.credentialsPath = writeFakeDSHCredentials(t, dshCredentialRefName, "k")
	// profile 层里没有我们的条目：DSH 直接启动时用不上 → 接线要报。
	// （profile 层那份的 baseURL 也要一起看：模型一样也可能连的是旧地址。）
	writeFakeDSH(t, dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName), dshFakeOther())
	res := verifyDSHPatch(snap)
	if len(res.Wiring) != 1 || !strings.Contains(res.Wiring[0], "直接启动") {
		t.Fatalf("profile 层没有我们的条目时该报接线问题：%v", res.Wiring)
	}
	// profile 层里有一份、且与当前导出一致：没有接线问题。
	writeFakeDSH(t, dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName), dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName))
	res = verifyDSHPatch(snap)
	if len(res.Wiring) != 0 {
		t.Fatalf("接上了不该报接线问题：%v", res.Wiring)
	}
	if len(res.Issues) != 0 {
		t.Fatalf("内容一致时不该报差异：%v", res.Issues)
	}
	// profile 层里有一份但是旧的：DSH 直接启动时生效的是旧那份。
	// 这属于接线问题，不该把「导出内容对不对」翻成差异（红）。
	writeFakeDSH(t, dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName), dshFakeEntry(111111, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName))
	res = verifyDSHPatch(snap)
	if !strings.Contains(strings.Join(res.Wiring, "|"), "与当前导出不一致") {
		t.Fatalf("没指出 profile 层里的托管块是旧的：%v", res.Wiring)
	}
	if len(res.Issues) != 0 {
		t.Fatalf("profile 层旧内容不该算导出差异：%v", res.Issues)
	}
	// profile 层那份引用的是别的凭据名：DSH 会去要另一个凭据，路由用不上。
	writeFakeDSH(t, dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName), dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", "OTHER_CREDENTIAL"))
	res = verifyDSHPatch(snap)
	if !strings.Contains(strings.Join(res.Wiring, "|"), "凭据名") {
		t.Fatalf("没指出 profile 层引用了别的凭据名：%v", res.Wiring)
	}
	// profile 层那份还是旧导出：明文密钥写在请求头里。
	writeFakeDSH(t, dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName), dshFakeHeaderEntry(1000000, 1000, "http://127.0.0.1:11435/v1", "Bearer old"))
	res = verifyDSHPatch(snap)
	if !strings.Contains(strings.Join(res.Wiring, "|"), "明文") {
		t.Fatalf("没指出 profile 层还留着明文密钥：%v", res.Wiring)
	}
	// profile 层那份还指着旧的网关地址：模型一样也照样连错地方。
	writeFakeDSH(t, dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName), dshFakeEntry(1000000, 1000, "http://127.0.0.1:9999/v1", dshCredentialRefName))
	res = verifyDSHPatch(snap)
	if !strings.Contains(strings.Join(res.Wiring, "|"), "9999") {
		t.Fatalf("没指出 profile 层里指着旧的网关地址：%v", res.Wiring)
	}
}

// DSH 的配置热监视：能不能确定没开（确定没开才提示重启）。
func TestDSHHMRDisabled(t *testing.T) {
	// 合成树里没有 hmr 条目：说不准，不提示重启。
	if dshHMRDisabled("- id: llm\n  name: 'x'\n") {
		t.Fatal("没有 hmr 条目时不该断言成没开热监视")
	}
	// hmr 被明确关掉。
	if !dshHMRDisabled("- id: hmr\n  name: '@deepseek-ai/dsh-hmr'\n  disabled: true\n  config:\n    root: []\n") {
		t.Fatal("disabled: true 时该判定为没开热监视")
	}
	// 运行期表达式：不做断言，当作开着处理（不提示重启）。
	if dshHMRDisabled("- id: hmr\n  name: '@deepseek-ai/dsh-hmr'\n  disabled: !!js \"!ctx.get('profileContext')\"\n  config:\n    root: []\n") {
		t.Fatal("运行期表达式不该断言成没开热监视")
	}
}

// 应用之后要告诉用户这份配置什么时候生效。
func TestDSHEffectNote(t *testing.T) {
	// 假 dsh：profile 层里 hmr 被关掉 → 应用后要提示重启 DSH。
	writeFakeDSH(t, dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName), "- id: hmr\n  name: '@deepseek-ai/dsh-hmr'\n  disabled: true\n")
	note := dshEffectNote("web")
	if !strings.Contains(note, "重启 DSH") {
		t.Fatalf("没开热监视时该提示重启：%q", note)
	}
	// hmr 用了运行期表达式：说不准，不提示重启。
	writeFakeDSH(t, dshFakeEntry(1000000, 1000, "http://127.0.0.1:11435/v1", dshCredentialRefName), "- id: hmr\n  name: '@deepseek-ai/dsh-hmr'\n  disabled: !!js \"!ctx.get('profileContext')\"\n")
	if note := dshEffectNote("web"); note != "" {
		t.Fatalf("说不准时不该提示重启：%q", note)
	}
}

// desktop 这类 profile 由 DSH 的 Electron 应用独占管理：命令行合成不了，
// 这不是补丁内容的问题，不能报成「内容有差异」。
func TestVerifyDSHElectronManagedProfile(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "dsh")
	script := "#!/bin/sh\necho 'error: profile \"desktop\" is managed exclusively by the Electron application' >&2\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	snap := dshVerifySnapshot{
		models:     []*registry.Model{{Provider: "acme", ID: "m1", ContextWindow: 1000000, MaxTokens: 1000, Input: []string{"text"}}},
		chosen:     map[string]int{},
		listen:     "127.0.0.1:11435",
		apiKey:     "k",
		exportPath: filepath.Join(t.TempDir(), "provider-gateway.patch.yml"),
		configPath: filepath.Join("/Users/me", ".dsh", "profiles", "desktop", "cordis.patch.yml"),
		profile:    "desktop",
	}
	res := verifyDSHPatch(snap)
	if res.Status != harnessVerifyUnavailable {
		t.Fatalf("命令行校验不了它时不该报内容差异：%+v", res)
	}
	if !strings.Contains(res.Summary, "DSH 桌面端") || !strings.Contains(res.Summary, "没法自动校验") {
		t.Fatalf("该说清是桌面端自己管理的应用：%q", res.Summary)
	}
	if len(res.Wiring) != 0 {
		t.Fatalf("Electron 独占的 profile 不该再报接线问题：%v", res.Wiring)
	}
}

func TestDSHProfileName(t *testing.T) {
	if got := dshProfileName(filepath.Join("/Users/me", ".dsh", "profiles", "web", "cordis.patch.yml")); got != "web" {
		t.Fatalf("profile 名 = %q, want web", got)
	}
	// 不在 profiles 目录下的路径推不出 profile 名。
	if got := dshProfileName(filepath.Join("/Users/me", ".dsh", "cordis.patch.yml")); got != "" {
		t.Fatalf("profile 名 = %q, want 空", got)
	}
	if got := dshProfileName(""); got != "" {
		t.Fatalf("profile 名 = %q, want 空", got)
	}
}

// lastDSHBlock 取合成树里最后一块：--patch 覆盖层在 profile 层之后生效。
func lastDSHBlock(t *testing.T, dump string) string {
	t.Helper()
	blocks := dshComposedProviderBlocks(dump)
	if len(blocks) == 0 {
		t.Fatal("没找到 provider 条目")
	}
	return blocks[len(blocks)-1].Block
}

func TestDSHComposedProviderBlock(t *testing.T) {
	block := lastDSHBlock(t, dshDumpSample)
	if !strings.Contains(block, dshProviderEntryID) {
		t.Fatalf("取出的块里没有 provider 条目：\n%s", block)
	}
	// 块到下一个同级条目为止：后面的 timer 条目不能混进来。
	if strings.Contains(block, "cordis-plugin-timer") {
		t.Fatalf("块里混进了后面的条目：\n%s", block)
	}
	if len(dshComposedProviderBlocks("- id: other-plugin\n  name: 'x'\n")) != 0 {
		t.Fatal("没有我们的条目时不该返回块")
	}
}

func TestDSHComposedProviderBlockTakesLast(t *testing.T) {
	block := lastDSHBlock(t, dshDumpWithStaleBlock)
	// 生效的是覆盖层那份（960000），不是 profile 层里的旧块（111111）。
	if strings.Contains(block, "111111") {
		t.Fatalf("取到了 profile 层里的旧块：\n%s", block)
	}
	if !strings.Contains(block, "960000") {
		t.Fatalf("没取到覆盖层那份：\n%s", block)
	}
}

func TestDSHComposedModels(t *testing.T) {
	models := dshComposedModels(lastDSHBlock(t, dshDumpSample))
	if len(models) != 2 {
		t.Fatalf("取到 %d 个模型，want 2：%v", len(models), models)
	}
	got := models["workbuddy/hy4.1-flash"]
	if got.ContextWindow != 960000 || !got.HasContextWindow {
		t.Fatalf("workbuddy/hy4.1-flash 的 contextWindow = %+v, want 960000", got)
	}
	if got.Name != "hy4.1-flash" {
		t.Fatalf("workbuddy/hy4.1-flash 的展示名 = %q, want hy4.1-flash", got.Name)
	}
	if got.Reasoning != "levels:high" {
		t.Fatalf("workbuddy/hy4.1-flash 的推理声明 = %q, want levels:high", got.Reasoning)
	}
	other := models["opencode-go/deepseek-v4.1-flash"]
	if other.ContextWindow != 1000000 || !other.HasContextWindow {
		t.Fatalf("opencode-go/deepseek-v4.1-flash 的 contextWindow = %+v, want 1000000", other)
	}
	// 没写 reasoningEfforts 的模型：空声明，不是 false。
	if other.Reasoning != "" {
		t.Fatalf("opencode-go/deepseek-v4.1-flash 的推理声明 = %q, want 空", other.Reasoning)
	}
	// provider 条目本身不算模型。
	if _, ok := models[dshProviderEntryID]; ok {
		t.Fatalf("provider 条目被当成模型了：%v", models)
	}
}

func TestDSHComposedModelsWithoutContextWindow(t *testing.T) {
	block := "- id: llm-pi-ai-provider-gateway\n  config:\n    models:\n      - id: workbuddy/plain\n        name: plain\n"
	models := dshComposedModels(block)
	got, ok := models["workbuddy/plain"]
	if !ok {
		t.Fatalf("没写 contextWindow 的模型不该被当成「没出现」：%v", models)
	}
	// 「没这个字段」和「字段值是 0」必须分得开。
	if got.HasContextWindow {
		t.Fatalf("没写 contextWindow 时不该标成有值：%+v", got)
	}
	if got.ContextWindow != 0 {
		t.Fatalf("contextWindow = %d, want 0", got.ContextWindow)
	}
}

func TestDSHSameModels(t *testing.T) {
	base := dshComposedModel{Name: "hy4.1-flash", ContextWindow: 960000, HasContextWindow: true, Reasoning: "levels:high"}
	a := map[string]dshComposedModel{"workbuddy/hy4.1-flash": base}
	other := base
	other.ContextWindow = 111111
	if sameDSHModels(a, map[string]dshComposedModel{"workbuddy/hy4.1-flash": other}) {
		t.Fatal("上下文窗口不同不该算一致")
	}
	if !sameDSHModels(a, map[string]dshComposedModel{"workbuddy/hy4.1-flash": base}) {
		t.Fatal("完全相同的两份该算一致")
	}
	if sameDSHModels(a, map[string]dshComposedModel{}) {
		t.Fatal("模型数量不同不该算一致")
	}
	// 只差推理声明时也必须报出来：DSH 实际生效的可能是旧的那份。
	stale := base
	stale.Reasoning = ""
	if sameDSHModels(a, map[string]dshComposedModel{"workbuddy/hy4.1-flash": stale}) {
		t.Fatal("只差推理声明不该算一致")
	}
	diff := dshModelDiff(map[string]dshComposedModel{"workbuddy/hy4.1-flash": stale}, a)
	if !strings.Contains(diff, "推理声明") {
		t.Fatalf("差异说明 = %q, want 提到推理声明", diff)
	}
	renamed := base
	renamed.Name = "hy4.1-flash-v2"
	if sameDSHModels(a, map[string]dshComposedModel{"workbuddy/hy4.1-flash": renamed}) {
		t.Fatal("只差展示名不该算一致")
	}
}

func TestDSHErrorLine(t *testing.T) {
	out := "`file:///Users/me/node_modules/dsh-app-boot/lib/index.js:5259\n\t\tthrow new Error(\"failed to parse\");\n\nError: dsh: failed to parse overlay /tmp/x.yml: YAMLParseError: bad indent\n`"
	line := dshErrorLine(out)
	if !strings.HasPrefix(line, "Error:") {
		t.Fatalf("挑出的行 = %q, want 以 Error: 开头", line)
	}
	if !strings.Contains(line, "YAMLParseError") {
		t.Fatalf("挑出的行没有真正的原因：%q", line)
	}
	// 没有 Error: 行时退回 dsh: 开头的行。
	line = dshErrorLine("dsh: warning: something\n")
	if !strings.HasPrefix(line, "dsh:") {
		t.Fatalf("挑出的行 = %q, want 以 dsh: 开头", line)
	}
}

// 渲染器写出去的推理声明，解析回来必须和预期形态一致：
// 三个形态（档位字典 / false / 整个省略）都要对得上。
func TestDSHRoundTripReasoningShape(t *testing.T) {
	models := []*registry.Model{
		{Provider: "p", ID: "a", ContextWindow: 960000, Reasoning: true, ReasoningLevels: []string{"low", "high"}},
		{Provider: "p", ID: "b", ContextWindow: 960000, Reasoning: true, ReasoningLevels: []string{"off"}},
		{Provider: "p", ID: "c", ContextWindow: 960000},
	}
	out, err := renderDSHExport(models, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	blocks := dshComposedProviderBlocks(string(out))
	if len(blocks) != 1 {
		t.Fatalf("取到 %d 个 provider 块, want 1", len(blocks))
	}
	composed := dshComposedModels(blocks[0].Block)
	for _, m := range models {
		want := dshReasoningShape(m)
		got := composed[m.PublicID()].Reasoning
		if got != want {
			t.Errorf("%s 的推理声明 = %q, want %q", m.PublicID(), got, want)
		}
		if !composed[m.PublicID()].HasContextWindow || composed[m.PublicID()].ContextWindow != m.ContextWindow {
			t.Errorf("%s 的上下文 = %+v, want %d", m.PublicID(), composed[m.PublicID()], m.ContextWindow)
		}
	}
}

// 展示名被合成时改写（引号没写好的典型后果）要报出来：
// DSH 选择器里显示的就是这个名字，用户看到的是另一个名字。
func TestDSHVerifyReportsMangledDisplayName(t *testing.T) {
	models := []*registry.Model{{Provider: "acme", ID: "m1", ContextWindow: 1000000, MaxTokens: 1000, Input: []string{"text"}}}
	entry := "- id: llm-pi-ai-provider-gateway\n" +
		"  name: '@deepseek-ai/dsh-llm-pi-ai/provider'\n" +
		"  config:\n" +
		"    provider: provider-gateway\n" +
		"    baseURL: http://127.0.0.1:11435/v1\n" +
		"    models:\n" +
		"      - id: acme/m1\n" +
		"        name: acme/m1 被改写\n" +
		"        contextWindow: 1000000\n" +
		"        maxTokens: 1000\n"
	writeFakeDSH(t, entry, entry)
	snap := dshVerifySnapshot{
		models:     models,
		chosen:     map[string]int{},
		listen:     "127.0.0.1:11435",
		apiKey:     "k",
		exportPath: filepath.Join(t.TempDir(), "provider-gateway.patch.yml"),
		configPath: filepath.Join("/Users/me", ".dsh", "profiles", "web", "cordis.patch.yml"),
		profile:    "web",
	}
	res := verifyDSHPatch(snap)
	if !strings.Contains(strings.Join(res.Issues, "|"), "展示名") {
		t.Fatalf("展示名被改写时该报差异：%v", res.Issues)
	}
}

// 假的 dsh CLI：直接失败并往 stderr 写指定内容。
func writeFailingDSH(t *testing.T, stderr string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "dsh")
	script := "#!/bin/sh\ncat >&2 <<'PG_ERR_EOF'\n" + stderr + "\nPG_ERR_EOF\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// profile 自带的插件与本机 DSH 版本不兼容时，合成会在读插件时就失败：
// 这与我们的补丁无关，不能报成「内容有差异」（会把人引到错误的方向）。
func TestDSHVerifyReportsIncompatibleBundle(t *testing.T) {
	stderr := "dsh: skipping profile bundle \"@chaoset/sandbox-extra-roots\": Error: Plugin " +
		"@chaoset/sandbox-extra-roots@0.4.37-alpha.3 is incompatible with dsh 0.4.0-alpha.1: " +
		"requirements {\"engines.dsh\":\">=0.2.3-alpha.2 <0.2.4-0\"}. " +
		"Exact-version exemption: not active."
	if !dshIncompatibleBundle(stderr) {
		t.Fatal("这段输出该被认成插件版本不兼容")
	}
	if dshIncompatibleBundle("profile X does not exist") {
		t.Fatal("别把别的失败认成插件版本不兼容")
	}

	models := []*registry.Model{{Provider: "acme", ID: "m1", ContextWindow: 1000000, MaxTokens: 1000, Input: []string{"text"}}}
	writeFailingDSH(t, stderr)
	snap := dshVerifySnapshot{
		models:     models,
		chosen:     map[string]int{},
		listen:     "127.0.0.1:11435",
		apiKey:     "k",
		exportPath: filepath.Join(t.TempDir(), "provider-gateway.patch.yml"),
		configPath: filepath.Join("/Users/me", ".dsh", "profiles", "headless", "cordis.patch.yml"),
		profile:    "headless",
	}
	res := verifyDSHPatch(snap)
	if res.Status != harnessVerifyUnavailable {
		t.Fatalf("插件版本不兼容不该报成内容有差异：status=%q summary=%s", res.Status, res.Summary)
	}
	if !strings.Contains(strings.Join(res.Issues, "|"), "incompatible with dsh") {
		t.Fatalf("提示里该有真正的原因：%v", res.Issues)
	}
}
