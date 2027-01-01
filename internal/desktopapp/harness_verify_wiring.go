package desktopapp

import (
	"os"
	"strings"
)

// codexWiringIssues 检查 Codex 配置里的「接线」对不对。
//
// 导出的模型目录写对了，Codex 未必会用它：配置可能指着别的文件、
// model_provider 可能不是网关、provider 区块可能缺了、base_url 可能还是旧地址。
// 这些与「导出内容对不对」是两回事，所以单独列出来，不混进字段差异里。
//
// 判断的是「Codex 实际在用的那个 provider」：用户可以给自己的 provider 起别的名字
// （model_provider = "provider-gw"），只要它指的是网关就算接上了，不该被说成不对。
//
// wantAuth 是该有的 Authorization 头（"Bearer <网关密钥>"）；空串表示网关没设密钥、
// 不需要这个头。密钥本身不进提示语——只说一致与否。
//
// 实测（Codex v0.180）：
//   - 从配置文件读取 model_catalog_json 时会展开 ~，所以 ~/.codex/x.json 与绝对路径是同一个文件；
//   - config.toml 里的 [profiles.*] 已不生效，生效的是顶层 model_provider；
//   - 顶层 profile = "x" 是旧写法，Codex 会直接拒绝加载整份配置。
func codexWiringIssues(configPath, wantCatalog, wantBaseURL, wantAuth string) ([]string, bool) {
	issues := make([]string, 0, 4)
	raw, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return append(issues, "找不到 Codex 配置文件 "+configPath+"（点「应用并备份」会创建它）"), false
		}
		return append(issues, "读 Codex 配置文件失败："+err.Error()), false
	}
	view := parseCodexConfigTOML(raw)
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")

	// 旧写法 profile：Codex 会拒绝加载这份配置，其它接线再对也没用。
	if view.LegacyProfile != "" {
		issues = append(issues, "Codex 配置里的 profile = \""+view.LegacyProfile+"\" 是旧写法，当前 Codex 会直接拒绝加载这份配置，请删掉这一行")
	}

	// 模型目录指向。
	switch {
	case view.Catalog == "":
		issues = append(issues, "Codex 配置里没有 model_catalog_json，Codex 不会加载网关的模型目录")
	case wantCatalog != "" && !sameCodexPath(expandHomePath(view.Catalog), expandHomePath(wantCatalog)):
		issues = append(issues, "Codex 配置里的 model_catalog_json 指向 "+view.Catalog+"，不是本应用导出的 "+wantCatalog)
	}

	provider := view.Provider
	blk, hasBlock := view.Providers[provider]
	switch {
	case provider == "":
		issues = append(issues, "Codex 配置里没有 model_provider，Codex 不会走网关（config.toml 里的 [profiles.*] 当前已不生效）")
	case !hasBlock:
		issues = append(issues, "Codex 配置里没有 [model_providers."+provider+"] 区块，Codex 不知道它怎么连")
	default:
		switch {
		case blk.baseURL == "":
			issues = append(issues, "Codex 的 provider 区块 "+provider+" 里没有 base_url，Codex 连不上")
		case wantBaseURL != "" && !sameGatewayURL(blk.baseURL, wantBaseURL):
			issues = append(issues, "Codex 现在走的是 "+provider+"（base_url "+blk.baseURL+"），不是网关现在的地址 "+wantBaseURL)
		}
		if blk.wireAPI != "" && blk.wireAPI != "responses" {
			issues = append(issues, "Codex 的 provider 区块里 wire_api 是 "+blk.wireAPI+"，不是 responses")
		}
		// 鉴权也要对得上：网关要求密钥时，配置里没有这个头、或者还是旧的密钥，
		// Codex 的请求会被网关拒绝（401）——但从目录渲染里看不出来。
		//
		// 点号键写法的 provider（model_providers.x.base_url = …）跳过：
		// 那种形状的 http_headers 在段外，本应用也改不了它（会拒绝改写点号键 provider），
		// 说「点应用并备份」是骗人的。
		if wantAuth != "" && !blk.dotted {
			switch st := codexProviderAuthState(lines, codexProviderSectionIDOf(provider)); {
			case !st.Readable:
				issues = append(issues, "Codex 的 provider 区块 "+provider+" 里 http_headers 的值认不出来，没法确认网关密钥对不对")
			case st.Value == "":
				issues = append(issues, "Codex 的 provider 区块 "+provider+" 里没有 Authorization 头：若密钥也不是从环境变量（env_key）来的，Codex 的请求会被网关拒绝（401）")
			case st.Value != wantAuth:
				issues = append(issues, "Codex 的 provider 区块 "+provider+" 里的网关密钥与当前不一致：网关会拒绝这些请求（401），点「应用并备份」更新")
			}
		}
	}

	// Codex 载入配置时要求每个 model_providers 段都有非空的 name：
	// 少一个整份配置都加载不了（实测：provider name must not be empty）。
	broken := false
	for _, id := range codexProviderIDsSorted(view.Providers) {
		if strings.TrimSpace(view.Providers[id].name) == "" {
			issues = append(issues, "Codex 的 provider 区块 "+id+" 没有 name，Codex 会拒绝加载整份配置")
			broken = true
		}
	}

	// 接上了没有：模型目录有着落，且 Codex 实际在用的那个 provider 指着网关。
	wired := false
	switch {
	case view.Catalog == "" || view.LegacyProfile != "" || broken:
		wired = false
	case wantCatalog != "" && !sameCodexPath(expandHomePath(view.Catalog), expandHomePath(wantCatalog)):
		wired = false
	case provider == "" || !hasBlock:
		wired = false
	default:
		wired = blk.baseURL != "" && (wantBaseURL == "" || sameGatewayURL(blk.baseURL, wantBaseURL))
	}
	return issues, wired
}
