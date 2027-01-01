package desktopapp

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// normalizeTOMLKey 把一个 TOML 键归一化：按点拆段、去空白、剥掉段两侧引号。
//
// TOML 允许点两侧有空格（http_headers . Authorization = "…"），
// 也允许引号键（"base_url" = "…"）。比较键名之前都要先归一化：
// 否则会把同一个键当成两个，写出重复键——Codex 遇到重复键会拒绝加载整份配置。
func normalizeTOMLKey(key string) string {
	return strings.Join(splitTOMLKeyParts(key), ".")
}

// splitTOMLKeyParts 把键按点拆成各段（不在引号内拆）。
func splitTOMLKeyParts(key string) []string {
	parts := make([]string, 0, 2)
	var cur strings.Builder
	var quote byte
	flush := func() {
		part := strings.TrimSpace(cur.String())
		part = strings.Trim(strings.TrimSpace(part), "\"'")
		part = strings.TrimSpace(part)
		if part != "" {
			parts = append(parts, part)
		}
		cur.Reset()
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				cur.WriteByte(c)
				i++
				if i < len(key) {
					cur.WriteByte(key[i])
				}
				continue
			}
			if c == quote {
				quote = 0
			}
			cur.WriteByte(c)
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
			cur.WriteByte(c)
		case '.':
			flush()
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return parts
}

// tomlLineKeyNormalized 取一行里归一化后的键名（没有键时为空）。
func tomlLineKeyNormalized(line string) string {
	return normalizeTOMLKey(tomlLineKey(line))
}

// codexProviderBlock 是 Codex 配置里某个 [model_providers.*] 段里我们关心的字段。
type codexProviderBlock struct {
	name    string
	baseURL string
	wireAPI string
	// dotted 表示这个 provider 是用点号键写的（model_providers.x.base_url = "…"），
	// 不是 [model_providers.x] 段：本应用不改写它（改写会写出重复的表）。
	dotted bool
}

// codexConfigView 是 Codex config.toml 的解析结果：只看应用关心的那部分。
//
// 顶层键只认第一个段之前的那些（与 Codex 的加载规则一致）：
// 段标题之后的键属于各自的段，不算顶层键。
type codexConfigView struct {
	// Catalog 是顶层 model_catalog_json 的原样文本（可能是 ~/.codex/… 这种写法）。
	Catalog string
	// Provider 是顶层 model_provider。
	Provider string
	// Model 是顶层 model。
	Model string
	// ModelContextWindow 是顶层 model_context_window（0 表示没设）。
	// 它会在会话运行时覆盖模型目录里的 context_window（按 max_context_window 截断）。
	ModelContextWindow int
	// LegacyProfile 是顶层 profile：这是旧写法，当前 Codex 会直接拒绝加载整份配置。
	LegacyProfile string
	// Providers 是各个 [model_providers.*] 段。
	Providers map[string]*codexProviderBlock
}

// parseCodexConfigTOML 解析 Codex config.toml 里应用关心的那几个键与段。
func parseCodexConfigTOML(existing []byte) codexConfigView {
	view := codexConfigView{Providers: map[string]*codexProviderBlock{}}
	text := strings.ReplaceAll(string(existing), "\r\n", "\n")
	topLevel := true
	section := ""
	for _, ln := range strings.Split(text, "\n") {
		if isTOMLSectionHeader(strings.TrimSpace(ln)) {
			topLevel = false
			section = strings.TrimSpace(ln)
			continue
		}
		key := tomlLineKeyNormalized(ln)
		if key == "" {
			continue
		}
		value := tomlStringValue(ln)
		// [model_providers.x] 的直接键属于这个 provider；
		// [model_providers.x.capabilities] 这种子段不算（codexProviderSectionID 会排除）。
		if id, ok := codexProviderSectionID(section); ok {
			blk := view.Providers[id]
			if blk == nil {
				blk = &codexProviderBlock{}
				view.Providers[id] = blk
			}
			switch key {
			case "name":
				blk.name = value
			case "base_url":
				blk.baseURL = value
			case "wire_api":
				blk.wireAPI = value
			}
			continue
		}
		if !topLevel {
			continue
		}
		// 点号键写法的 provider：model_providers.x.base_url = "…"
		// （不是 [model_providers.x] 段；改写它会写出重复的表。）
		if parts := splitTOMLKeyParts(tomlLineKey(ln)); len(parts) >= 2 && parts[0] == "model_providers" {
			blk := view.Providers[parts[1]]
			if blk == nil {
				blk = &codexProviderBlock{}
				view.Providers[parts[1]] = blk
			}
			blk.dotted = true
			if len(parts) == 3 {
				switch parts[2] {
				case "name":
					blk.name = value
				case "base_url":
					blk.baseURL = value
				case "wire_api":
					blk.wireAPI = value
				}
			}
			continue
		}
		switch key {
		case "model_catalog_json":
			view.Catalog = value
		case "model_provider":
			view.Provider = value
		case "model":
			view.Model = value
		case "model_context_window":
			view.ModelContextWindow = tomlIntValue(ln)
		case "profile":
			view.LegacyProfile = value
		}
	}
	return view
}

// codexProviderSectionID 从段标题里取出 provider id（段标题里的空格也算）。
func codexProviderSectionID(section string) (string, bool) {
	const prefix = "model_providers."
	id := codexSectionIDOf(section)
	if !strings.HasPrefix(id, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(id, prefix)
	if rest == "" || strings.Contains(rest, ".") {
		return "", false
	}
	return rest, true
}

// codexProviderSectionIDOf 是 codexProviderSectionID 的反向：provider id → 段 id。
func codexProviderSectionIDOf(providerID string) string {
	return "model_providers." + providerID
}

// tomlStringValue 取一行里的字符串值（必须带引号）。
// 行尾注释不算：model_provider = "provider-gateway"  # 网关
// 也要能读出来。
func tomlStringValue(line string) string {
	idx := strings.IndexByte(line, '=')
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(line[idx+1:])
	if rest == "" {
		return ""
	}
	quote := rest[0]
	if quote != '"' && quote != '\'' {
		return ""
	}
	for i := 1; i < len(rest); i++ {
		ch := rest[i]
		if quote == '"' && ch == '\\' {
			i++
			continue
		}
		if ch == quote {
			value, err := parseTOMLString(rest[:i+1])
			if err != nil {
				return ""
			}
			return value
		}
	}
	return ""
}

// tomlIntValue 取一行里的整数值；不是合法整数时返回 0。
//
// 行尾注释不算（model_context_window = 123456  # 手动指定），
// TOML 允许数字里带下划线（123_456），这里按去掉下划线处理。
func tomlIntValue(line string) int {
	idx := strings.IndexByte(line, '=')
	if idx < 0 {
		return 0
	}
	rest := strings.TrimSpace(tomlStripComment(line[idx+1:]))
	rest = strings.ReplaceAll(rest, "_", "")
	if rest == "" {
		return 0
	}
	n, err := strconv.Atoi(rest)
	if err != nil {
		return 0
	}
	return n
}

// normalizeGatewayURL 归一化网关地址，让写法不同但指向同一个的地址不再误报：
// 大小写、末尾斜杠、默认端口都算同一个；
// localhost 与 127.0.0.1 是同一台机器上的同一个端口，也算同一个。
func normalizeGatewayURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return strings.ToLower(strings.TrimRight(s, "/"))
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	switch host {
	case "localhost", "127.0.0.1", "::1":
		host = "loopback"
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	out := scheme + "://" + host
	if port != "" {
		out += ":" + port
	}
	out += strings.TrimRight(u.Path, "/")
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out
}

// sameGatewayURL 判断两个地址是不是同一个网关。
func sameGatewayURL(a, b string) bool {
	na, nb := normalizeGatewayURL(a), normalizeGatewayURL(b)
	if na == "" || nb == "" {
		return false
	}
	return na == nb
}

// tomlStripComment 去掉行尾注释（引号外的 # 之后的内容）。
// 段标题后面也可能有注释：[model_providers.x]  # 网关
func tomlStripComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '#':
			return line[:i]
		}
	}
	return line
}

// codexSectionIDOf 从段标题里取出段 id（"[model_providers.x]" → "model_providers.x"）。
func codexSectionIDOf(header string) string {
	t := strings.TrimSpace(tomlStripComment(header))
	if !strings.HasPrefix(t, "[") || !strings.HasSuffix(t, "]") {
		return ""
	}
	// 段 id 里也可能带引号（[model_providers."provider-gw"]）：剥掉再比。
	parts := splitTOMLKeyParts(t[1 : len(t)-1])
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ".")
}

// codexSectionRange 找出某个段自身的键值行范围：返回标题行号与直接键的结束行号（不含）。
// 子段（[model_providers.x.capabilities]）属于这个 provider，但不算它的直接键。
func codexSectionRange(lines []string, sectionID string) (int, int, bool) {
	start := -1
	for i, ln := range lines {
		if codexSectionIDOf(ln) == sectionID {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, 0, false
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if !isTOMLSectionHeader(strings.TrimSpace(lines[i])) {
			continue
		}
		id := codexSectionIDOf(lines[i])
		if strings.HasPrefix(id, sectionID+".") {
			// 子段：它归这个段管，但键不是这个段的直接键。
			continue
		}
		end = i
		break
	}
	for i := start + 1; i < end; i++ {
		if isTOMLSectionHeader(strings.TrimSpace(lines[i])) {
			end = i
			break
		}
	}
	return start, end, true
}

// codexFirstSubSectionIndex 找出第一个 sectionID.* 子段的行号；没有则返回 -1。
//
// TOML 1.0 里"先定义子表、再定义父表"是无效写法：新增父段要插在子段前面，
// 不能追加到文件末尾。
func codexFirstSubSectionIndex(lines []string, sectionID string) int {
	for i, ln := range lines {
		id := codexSectionIDOf(ln)
		if id != "" && strings.HasPrefix(id, sectionID+".") {
			return i
		}
	}
	return -1
}

// codexHasSection 判断文件里有没有某个段。
func codexHasSection(lines []string, sectionID string) bool {
	_, _, ok := codexSectionRange(lines, sectionID)
	return ok
}

// setCodexSectionKey 在某个段里设置一个键：已有就改值，没有就加在段首。
func setCodexSectionKey(lines []string, sectionID, key, rendered string) []string {
	start, end, ok := codexSectionRange(lines, sectionID)
	if !ok {
		return lines
	}
	for i := start + 1; i < end; i++ {
		if tomlLineKeyNormalized(lines[i]) == key {
			lines[i] = tomlLineKey(lines[i]) + " = " + rendered
			return lines
		}
	}
	return insertStringAt(lines, start+1, key+" = "+rendered)
}

// setCodexSectionKeyBaseURL 设置段里的 base_url：地址等价时（localhost 与 127.0.0.1、
// 末尾斜杠、默认端口）保留用户原来的写法，不做无意义的改写。
func setCodexSectionKeyBaseURL(lines []string, sectionID, baseURL string) []string {
	start, end, ok := codexSectionRange(lines, sectionID)
	if !ok {
		return lines
	}
	for i := start + 1; i < end; i++ {
		if tomlLineKeyNormalized(lines[i]) != "base_url" {
			continue
		}
		if sameGatewayURL(tomlStringValue(lines[i]), baseURL) {
			return lines
		}
		lines[i] = tomlLineKey(lines[i]) + " = " + strconv.Quote(baseURL)
		return lines
	}
	return insertStringAt(lines, start+1, "base_url = "+strconv.Quote(baseURL))
}

// codexAuthHeaderValue 是 Codex 配置里该有的 Authorization 头。
//
// 网关没设密钥时返回空串：那时网关不校验密钥，配置里也不需要这个头。
func codexAuthHeaderValue(apiKey string) string {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return ""
	}
	return "Bearer " + key
}

// codexAuthHeaderState 描述某个 provider 段里鉴权头的状态。
//
// 三种情况要分清：「没有 http_headers」「http_headers 的值认不出来」
// 「有 http_headers 但里面没有 Authorization」——它们的说法不一样，
// 认不出来时更不能说「没有这个头」（那是另一种问题）。
type codexAuthHeaderState struct {
	// Value 是 Authorization 头的值（没找到时为空串）。
	Value string
	// HasHeaders 说明段里有没有 http_headers。
	HasHeaders bool
	// Readable 说明 http_headers 的值认不认得出来。
	Readable bool
}

// codexProviderAuthState 读出某个 provider 段里的鉴权头状态。
//
// http_headers 有三种写法，都得认：内联表 http_headers = { … }、
// 点号键 http_headers.Authorization = "…"、子段 [段.http_headers]。
// 认不出来时如实说认不出来，不猜。
func codexProviderAuthState(lines []string, sectionID string) codexAuthHeaderState {
	st := codexAuthHeaderState{Readable: true}
	start, end, ok := codexSectionRange(lines, sectionID)
	if !ok {
		return st
	}
	for i := start + 1; i < end; i++ {
		parts := splitTOMLKeyParts(tomlLineKey(lines[i]))
		switch {
		case len(parts) == 1 && parts[0] == "http_headers":
			st.HasHeaders = true
			value, _, ok := codexInlineTableValue(lines, i, end)
			if !ok {
				st.Readable = false
				return st
			}
			st.Value = inlineTableAuthorization(value)
			return st
		case len(parts) == 2 && parts[0] == "http_headers" && parts[1] == "Authorization":
			st.HasHeaders = true
			st.Value = tomlStringValue(lines[i])
			return st
		}
	}
	// 子段形式：[段.http_headers]
	if sub := sectionID + ".http_headers"; codexHasSection(lines, sub) {
		st.HasHeaders = true
		s, e, ok := codexSectionRange(lines, sub)
		if !ok {
			st.Readable = false
			return st
		}
		for i := s + 1; i < e; i++ {
			if tomlLineKeyNormalized(lines[i]) == "Authorization" {
				st.Value = tomlStringValue(lines[i])
				return st
			}
		}
	}
	return st
}

// inlineTableAuthorization 从内联表 "{ Authorization = "Bearer x", … }" 里取出 Authorization 的值。
func inlineTableAuthorization(value string) string {
	inner := strings.TrimSpace(value)
	if !strings.HasPrefix(inner, "{") || !strings.HasSuffix(inner, "}") {
		return ""
	}
	inner = inner[1 : len(inner)-1]
	for _, entry := range splitInlineTableEntries(inner) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		key, _, ok := strings.Cut(entry, "=")
		if !ok || strings.TrimSpace(key) != "Authorization" {
			continue
		}
		return tomlStringValue(entry)
	}
	return ""
}

// mergeCodexHTTPHeaders 在段里更新 http_headers 的 Authorization，其余条目原样保留。
//
// 段里的 http_headers 有三种写法，都不能弄出重复键（Codex 遇到重复键会拒绝加载整份配置）：
// 内联表 http_headers = { … }、点号键 http_headers.X = "…"、子段 [段.http_headers]。
// 内联表的值认不出来时宁可报错中止，也不能另插一行同名键。
func mergeCodexHTTPHeaders(lines []string, sectionID, authorization string) ([]string, error) {
	start, end, ok := codexSectionRange(lines, sectionID)
	if !ok {
		return lines, nil
	}
	hasDotted := false
	for i := start + 1; i < end; i++ {
		parts := splitTOMLKeyParts(tomlLineKey(lines[i]))
		switch {
		case len(parts) == 1 && parts[0] == "http_headers":
			value, last, ok := codexInlineTableValue(lines, i, end)
			if !ok {
				return lines, fmt.Errorf("Codex 的 %s 段里 http_headers 的值认不出来，为免写出重复键已中止", sectionID)
			}
			merged := mergeInlineTableAuthorization(value, authorization)
			if merged == "" {
				return lines, fmt.Errorf("Codex 的 %s 段里 http_headers 的值认不出来，为免写出重复键已中止", sectionID)
			}
			out := make([]string, 0, len(lines))
			out = append(out, lines[:i]...)
			out = append(out, "http_headers = "+merged)
			out = append(out, lines[last+1:]...)
			return out, nil
		case len(parts) > 1 && parts[0] == "http_headers":
			hasDotted = true
		}
	}
	// 子段形式：[段.http_headers]
	if sub := sectionID + ".http_headers"; codexHasSection(lines, sub) {
		return setCodexSectionKey(lines, sub, "Authorization", strconv.Quote(authorization)), nil
	}
	// 用户用点号键写法：沿用同样的写法，别插一个同名整键（那是重复键）。
	if hasDotted {
		for i := start + 1; i < end; i++ {
			parts := splitTOMLKeyParts(tomlLineKey(lines[i]))
			if len(parts) == 2 && parts[0] == "http_headers" && parts[1] == "Authorization" {
				lines[i] = tomlLineKey(lines[i]) + " = " + strconv.Quote(authorization)
				return lines, nil
			}
		}
		return insertStringAt(lines, start+1, "http_headers.Authorization = "+strconv.Quote(authorization)), nil
	}
	// 段里没有 http_headers：加一条。
	return insertStringAt(lines, start+1, "http_headers = { Authorization = "+strconv.Quote(authorization)+" }"), nil
}

// codexProviderIDsSorted 按字典序列出 provider id（提示语的顺序要稳定）。
func codexProviderIDsSorted(providers map[string]*codexProviderBlock) []string {
	ids := make([]string, 0, len(providers))
	for id := range providers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// codexProviderSectionIDs 按出现顺序列出文件里所有 [model_providers.*] 段的 provider id。
func codexProviderSectionIDs(lines []string) []string {
	ids := make([]string, 0, 4)
	for _, ln := range lines {
		if id, ok := codexProviderSectionID(strings.TrimSpace(ln)); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// ensureCodexProviderNames 给缺 name 的 provider 段补一条 name。
//
// Codex 载入配置时要求每个 model_providers 段都有非空的 name，
// 少一个就整份配置都加载不了（实测：provider name must not be empty）。
// 只补缺失的，不覆盖用户已有的 name。
func ensureCodexProviderNames(lines []string) []string {
	for {
		patched := false
		for _, id := range codexProviderSectionIDs(lines) {
			start, end, ok := codexSectionRange(lines, codexProviderSectionIDOf(id))
			if !ok {
				continue
			}
			nameIdx := -1
			for i := start + 1; i < end; i++ {
				if tomlLineKeyNormalized(lines[i]) == "name" {
					nameIdx = i
					break
				}
			}
			if nameIdx < 0 {
				lines = insertStringAt(lines, start+1, "name = "+strconv.Quote(id))
				patched = true
				break
			}
			if strings.TrimSpace(tomlStringValue(lines[nameIdx])) == "" {
				lines[nameIdx] = tomlLineKey(lines[nameIdx]) + " = " + strconv.Quote(id)
				patched = true
				break
			}
		}
		if !patched {
			return lines
		}
	}
}

// codexInlineTableValue 取内联表的值（{ … }，可能跨多行）与最后一行行号。
// 结尾按括号配对找，跳过引号里的括号：字符串里的 } 不会提前截断。
// 认不出来时返回 false（调用方据此中止，不能另写一行同名键）。
func codexInlineTableValue(lines []string, i, limit int) (string, int, bool) {
	eq := strings.IndexByte(lines[i], '=')
	if eq < 0 {
		return "", i, false
	}
	parts := []string{strings.TrimSpace(lines[i][eq+1:])}
	if !strings.HasPrefix(parts[0], "{") {
		return "", i, false
	}
	depth := 0
	var quote byte
	closed := false
	last := i
	for j := i; j < limit; j++ {
		text := parts[j-i]
		for k := 0; k < len(text); k++ {
			c := text[k]
			if quote != 0 {
				if c == '\\' && quote == '"' {
					k++
					continue
				}
				if c == quote {
					quote = 0
				}
				continue
			}
			switch c {
			case '"', '\'':
				quote = c
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					closed = true
				}
			}
		}
		last = j
		if closed {
			break
		}
		if j+1 < limit {
			parts = append(parts, strings.TrimSpace(lines[j+1]))
		}
	}
	if !closed {
		return "", i, false
	}
	return strings.Join(parts, " "), last, true
}

// mergeInlineTableAuthorization 把内联表里的 Authorization 换成新的值，其余条目保留。
func mergeInlineTableAuthorization(value, authorization string) string {
	inner := strings.TrimSpace(value)
	if !strings.HasPrefix(inner, "{") || !strings.HasSuffix(inner, "}") {
		return ""
	}
	inner = inner[1 : len(inner)-1]
	kept := make([]string, 0, 4)
	for _, entry := range splitInlineTableEntries(inner) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if key, _, ok := strings.Cut(entry, "="); ok && strings.TrimSpace(key) == "Authorization" {
			continue
		}
		kept = append(kept, entry)
	}
	kept = append(kept, "Authorization = "+strconv.Quote(authorization))
	return "{ " + strings.Join(kept, ", ") + " }"
}

// splitInlineTableEntries 按顶层逗号切分内联表的条目（引号与嵌套括号里的逗号不算）。
func splitInlineTableEntries(inner string) []string {
	entries := make([]string, 0, 4)
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		case ',':
			if depth == 0 {
				entries = append(entries, inner[start:i])
				start = i + 1
			}
		}
	}
	return append(entries, inner[start:])
}
