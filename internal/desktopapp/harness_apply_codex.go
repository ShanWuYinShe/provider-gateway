package desktopapp

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"providergateway/internal/registry"
)

const (
	codexManagedProviderID      = "provider-gateway"
	codexManagedProviderName    = "Provider Gateway"
	codexManagedReasoningLevels = `["low", "medium", "high", "xhigh", "ultra", "max", "persistent"]`
)

type codexApplyOptions struct {
	CatalogPath string
	Model       string
	BaseURL     string
	APIKey      string
	// RemoveContextOverride 表示可以删掉顶层 model_context_window。
	// 只有用户显式点「应用并备份」时才会传 true：
	// 后台自动同步不能悄悄改用户自己写的配置。
	RemoveContextOverride bool
}

func updateCodexConfigTOML(existing []byte, opts codexApplyOptions) ([]byte, error) {
	if strings.TrimSpace(opts.CatalogPath) == "" {
		return nil, fmt.Errorf("Codex 模型目录路径为空")
	}
	crlf := bytes.Contains(existing, []byte("\r\n"))
	text := strings.ReplaceAll(string(existing), "\r\n", "\n")
	text = strings.TrimRight(text, "\n")
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}

	// provider 段：用户自己那一段已经指向网关就沿用它，
	// 只改网关相关的键，其余设置（env_key、重试次数、其它请求头…）留着；
	// 否则用应用自己那段，整段替换（免得留着上一次的旧密钥）。
	view := parseCodexConfigTOML(existing)
	// provider 用点号键写的（model_providers.x.base_url = "…"）：不改写它——
	// 改写会写出重复的表，Codex 遇到重复表会拒绝加载整份配置。
	for _, id := range []string{view.Provider, codexManagedProviderID} {
		if id == "" {
			continue
		}
		if blk, ok := view.Providers[id]; ok && blk.dotted {
			return nil, fmt.Errorf("Codex 配置里的 provider %q 是用点号键写的（model_providers.%s.…），本应用不改写它：改写会写出重复的表，Codex 会拒绝加载整份配置。请手动把它改成 [model_providers.%s] 段", id, id, id)
		}
	}
	providerID := codexManagedProviderID
	keepUserSection := false
	if view.Provider != "" {
		if blk, ok := view.Providers[view.Provider]; ok && sameGatewayURL(blk.baseURL, opts.BaseURL) {
			providerID = view.Provider
			keepUserSection = true
		}
	}
	if keepUserSection {
		sectionID := codexProviderSectionIDOf(providerID)
		lines = setCodexSectionKeyBaseURL(lines, sectionID, opts.BaseURL)
		lines = setCodexSectionKey(lines, sectionID, "wire_api", `"responses"`)
		if opts.APIKey != "" {
			merged, err := mergeCodexHTTPHeaders(lines, sectionID, "Bearer "+opts.APIKey)
			if err != nil {
				return nil, err
			}
			lines = merged
		}
	} else {
		providerBlock := []string{
			"[model_providers." + providerID + "]",
			"name = " + strconv.Quote(codexManagedProviderName),
			"base_url = " + strconv.Quote(opts.BaseURL),
			`wire_api = "responses"`,
		}
		if opts.APIKey != "" {
			providerBlock = append(providerBlock, `http_headers = { Authorization = `+strconv.Quote("Bearer "+opts.APIKey)+` }`)
		}
		lines = replaceTOMLLinesSection(lines, "[model_providers."+providerID+"]", providerBlock)
	}

	// Codex 载入配置时要求每个 model_providers 段都有非空的 name：
	// 少一个整份配置都加载不了。缺的那条补上（不覆盖用户已有的）。
	lines = ensureCodexProviderNames(lines)

	// 顶层 model_context_window 会在会话运行时盖掉模型目录里每个模型的窗口。
	// 用户已经在应用里为每个模型选定了档位，这一行留着就等于选了不算：
	// 显式点「应用并备份」时删掉它（改动前已备份，可一键还原）。
	// 判据是「这次会不会把 model 指向网关的模型」：会，就删。
	// 应用不写 model 时（没有可导出的模型）不动——那是用户自己的用法。
	if opts.RemoveContextOverride && view.ModelContextWindow > 0 && strings.TrimSpace(opts.Model) != "" {
		lines = removeCodexTopLevelKey(lines, "model_context_window")
	}

	setTopLevelKey := func(key, value, rendered string) {
		firstSection := len(lines)
		for i, ln := range lines {
			if isTOMLSectionHeader(ln) {
				firstSection = i
				break
			}
		}
		for i := 0; i < firstSection; i++ {
			if tomlLineKeyNormalized(lines[i]) == key {
				// 值没变就别动那一行：用户的写法与行尾注释留着。
				if tomlStringValue(lines[i]) == value {
					return
				}
				lines[i] = tomlLineKey(lines[i]) + " = " + rendered
				return
			}
		}
		insertAt := firstSection
		for insertAt > 0 && strings.TrimSpace(lines[insertAt-1]) == "" {
			insertAt--
		}
		lines = insertStringAt(lines, insertAt, key+" = "+rendered)
	}

	// 模型目录：已经指向同一个文件就保留用户原来的写法（~ 展开后是同一个文件）。
	if !(view.Catalog != "" && sameCodexPath(expandHomePath(view.Catalog), expandHomePath(opts.CatalogPath))) {
		setTopLevelKey("model_catalog_json", opts.CatalogPath, codexTOMLPath(opts.CatalogPath))
	}
	setTopLevelKey("model_provider", providerID, strconv.Quote(providerID))
	if strings.TrimSpace(opts.Model) != "" {
		setTopLevelKey("model", opts.Model, strconv.Quote(opts.Model))
	}

	// 若已有 [desktop] 且未自定义 enabled-reasoning-efforts，补充常用推理档位；不覆盖用户已有设置。
	desktopHeaderIdx := -1
	for i, ln := range lines {
		if codexSectionIDOf(ln) == "desktop" {
			desktopHeaderIdx = i
			break
		}
	}
	reasoningLine := "enabled-reasoning-efforts = " + codexManagedReasoningLevels
	if desktopHeaderIdx >= 0 {
		end := desktopHeaderIdx + 1
		for end < len(lines) && !isTOMLSectionHeader(lines[end]) {
			end++
		}
		found := false
		for i := desktopHeaderIdx + 1; i < end; i++ {
			if tomlLineKeyNormalized(lines[i]) == "enabled-reasoning-efforts" {
				found = true
				break
			}
		}
		if !found {
			lines = insertStringAt(lines, desktopHeaderIdx+1, reasoningLine)
		}
	} else {
		desktopBlock := []string{"[desktop]", reasoningLine}
		if idx := codexFirstSubSectionIndex(lines, "desktop"); idx >= 0 {
			merged := make([]string, 0, len(lines)+len(desktopBlock)+1)
			merged = append(merged, lines[:idx]...)
			merged = append(merged, desktopBlock...)
			if idx > 0 && strings.TrimSpace(lines[idx-1]) != "" {
				merged = append(merged, "")
			}
			merged = append(merged, lines[idx:]...)
			lines = merged
		} else {
			if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
				lines = append(lines, "")
			}
			lines = append(lines, desktopBlock...)
		}
	}

	out := strings.Join(lines, "\n") + "\n"
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return []byte(out), nil
}

// removeCodexTopLevelKey 删掉顶层某个键：只删第一段里的，
// 段内的同名键（属于别的表）不动。
func removeCodexTopLevelKey(lines []string, key string) []string {
	firstSection := len(lines)
	for i, ln := range lines {
		if isTOMLSectionHeader(ln) {
			firstSection = i
			break
		}
	}
	out := make([]string, 0, len(lines))
	for i, ln := range lines {
		if i < firstSection && tomlLineKeyNormalized(ln) == key {
			continue
		}
		out = append(out, ln)
	}
	return out
}

func isTOMLSectionHeader(line string) bool {
	t := strings.TrimSpace(tomlStripComment(line))
	return strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]")
}

func tomlLineKey(line string) string {
	t := strings.TrimSpace(line)
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "[") {
		return ""
	}
	idx := strings.IndexByte(t, '=')
	if idx < 0 {
		return ""
	}
	return strings.TrimSpace(t[:idx])
}

func insertStringAt(lines []string, at int, value string) []string {
	if at < 0 {
		at = 0
	}
	if at > len(lines) {
		at = len(lines)
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:at]...)
	out = append(out, value)
	out = append(out, lines[at:]...)
	return out
}

func replaceTOMLLinesSection(lines []string, header string, block []string) []string {
	target := codexSectionIDOf(header)
	for i, ln := range lines {
		if codexSectionIDOf(ln) != target {
			continue
		}
		end := i + 1
		for end < len(lines) && !isTOMLSectionHeader(lines[end]) {
			end++
		}
		rest := lines[end:]
		out := make([]string, 0, len(lines)+len(block))
		out = append(out, lines[:i]...)
		out = append(out, block...)
		if len(rest) > 0 {
			out = append(out, "")
			out = append(out, rest...)
		}
		return out
	}
	// 目标段不存在，但已有它的子段：父段要插在子段前面
	// （TOML 1.0：先定义子表再定义父表是无效写法）。
	if idx := codexFirstSubSectionIndex(lines, target); idx >= 0 {
		merged := make([]string, 0, len(lines)+len(block)+1)
		merged = append(merged, lines[:idx]...)
		merged = append(merged, block...)
		if idx > 0 && strings.TrimSpace(lines[idx-1]) != "" {
			merged = append(merged, "")
		}
		merged = append(merged, lines[idx:]...)
		return merged
	}
	out := append([]string(nil), lines...)
	if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
		out = append(out, "")
	}
	return append(out, block...)
}

// codexModelToWrite 决定这次应用写哪个 model：
// 用户现在用的模型还在导出列表里就保留，否则才用列表里的第一个。
func codexModelToWrite(existing []byte, models []*registry.Model) string {
	if len(models) == 0 {
		return ""
	}
	current := strings.TrimSpace(parseCodexConfigTOML(existing).Model)
	if current != "" {
		for _, m := range models {
			if m.PublicID() == current {
				return current
			}
		}
	}
	return models[0].PublicID()
}
