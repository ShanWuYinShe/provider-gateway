package desktopapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

const defaultCodexBaseInstructions = "You are Codex, a coding agent working with the user in their workspace. Inspect relevant files before editing, make the requested changes with the available tools, verify your work, and keep the final response concise."

// Codex 原生 ModelInfo 的稳定默认值，字段与本机 Codex CLI 内置目录保持一致。
const (
	defaultCodexMinimalClientVersion = "0.164.0"
	defaultCodexCompHash             = "3000"
	defaultCodexEffectiveContextPct  = 95
	defaultCodexTruncationLimit      = 10000
)

// defaultCodexCatalogFileName 是网关专用的模型目录文件名，避免覆盖 Codex
// 自带的 models.json（以及 Codex Desktop / ChatGPT 的原始模型目录）。
const defaultCodexCatalogFileName = "provider-gateway-models.json"

func codexHome() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// codexCatalogInfo 描述当前 Codex 模型目录配置的解析结果。
// Codex 原始 models.json 永远不作为网关写入目标；默认使用独立的
// provider-gateway-models.json，仅当 config.toml 显式指向其它自定义文件时跟随。
type codexCatalogInfo struct {
	ConfigPath  string
	DefaultPath string
	TargetPath  string
	Custom      bool
	Active      bool
}

func codexCatalogTarget(home string) (codexCatalogInfo, error) {
	if home == "" {
		return codexCatalogInfo{}, nil
	}
	info := codexCatalogInfo{
		ConfigPath:  filepath.Join(home, "config.toml"),
		DefaultPath: filepath.Join(home, defaultCodexCatalogFileName),
		TargetPath:  filepath.Join(home, defaultCodexCatalogFileName),
	}
	raw, configured, err := readCodexCatalogSetting(home)
	if err != nil {
		return info, err
	}
	if configured {
		resolved := resolveCodexConfigPath(home, raw)
		if !isCodexOriginalModelsPath(home, resolved) {
			info.TargetPath = resolved
			info.Custom = true
			info.Active = true
			return info, nil
		}
	}
	if _, err := os.Stat(info.TargetPath); err == nil {
		info.Active = true
	} else if !os.IsNotExist(err) {
		return info, err
	}
	return info, nil
}

func sameCodexPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func isCodexOriginalModelsPath(home, path string) bool {
	return sameCodexPath(path, filepath.Join(home, "models.json"))
}

// codexTOMLPath 将路径格式化为 TOML 字符串字面量。路径无单引号时使用字面量
// 单引号字符串，Windows 反斜杠无需转义，页面展示和复制都保持一致。
func codexTOMLPath(path string) string {
	if path != "" && !strings.ContainsAny(path, "'\r\n") {
		return "'" + path + "'"
	}
	return strconv.Quote(path)
}

func codexCatalogHint(info codexCatalogInfo) string {
	if info.TargetPath == "" {
		return "仅包含当前启用的网关模型。Codex 启动时读取 model_catalog_json 指向的目录，更新后需要重启 Codex；若目标文件已有模型目录，会复用其中第一条模型的指令模板。"
	}
	dedicated := info.DefaultPath
	configPath := info.ConfigPath
	dedicatedLit := codexTOMLPath(dedicated)
	if info.Custom {
		return "仅包含当前启用的网关模型。当前 " + configPath + " 的 model_catalog_json 指向 " + info.TargetPath +
			"，默认导出到该路径；如需改用独立文件，可将其改为 " + dedicatedLit +
			"。Codex 启动时读取该目录，更新后需要重启 Codex；若目标文件已有模型目录，会复用其中第一条模型的指令模板。"
	}
	return "仅包含当前启用的网关模型。默认写入独立的 " + defaultCodexCatalogFileName + "（" + dedicated + "），并在 " +
		configPath + " 配置 model_catalog_json = " + dedicatedLit +
		" 让 Codex 加载；Codex 启动时读取该目录，更新后需要重启 Codex；若目标文件已有模型目录，会复用其中第一条模型的指令模板。"
}

func readCodexCatalogSetting(home string) (string, bool, error) {
	raw, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			break
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "model_catalog_json" {
			continue
		}
		value, err := parseTOMLString(strings.TrimSpace(value))
		if err != nil {
			return "", false, fmt.Errorf("codex config.toml model_catalog_json: %w", err)
		}
		if value == "" {
			return "", false, fmt.Errorf("codex config.toml model_catalog_json is empty")
		}
		return value, true, nil
	}
	return "", false, nil
}

func parseTOMLString(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("expected string")
	}
	switch raw[0] {
	case '"':
		for i := 1; i < len(raw); i++ {
			if raw[i] == '\\' {
				i++
				continue
			}
			if raw[i] == '"' {
				return strconv.Unquote(raw[:i+1])
			}
		}
		return "", fmt.Errorf("unterminated string")
	case '\'':
		end := strings.IndexByte(raw[1:], '\'')
		if end < 0 {
			return "", fmt.Errorf("unterminated string")
		}
		return raw[1 : 1+end], nil
	default:
		return "", fmt.Errorf("expected quoted string")
	}
}

func resolveCodexConfigPath(home, raw string) string {
	if raw == "~" {
		if userHome, err := os.UserHomeDir(); err == nil {
			return userHome
		}
	}
	if strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, "~\\") {
		if userHome, err := os.UserHomeDir(); err == nil {
			return filepath.Join(userHome, raw[2:])
		}
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	return filepath.Join(home, raw)
}

func readCodexCatalogTemplate(path string) map[string]any {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	for _, m := range doc.Models {
		if hasCodexInstructions(m) {
			return m
		}
	}
	if len(doc.Models) > 0 {
		return doc.Models[0]
	}
	return nil
}

func hasCodexInstructions(m map[string]any) bool {
	if mm, ok := m["model_messages"].(map[string]any); ok {
		if s, ok := mm["instructions_template"].(string); ok && s != "" {
			return true
		}
	}
	if s, ok := m["base_instructions"].(string); ok && s != "" {
		return true
	}
	return false
}

// buildCodexCatalog 生成 Codex 的模型目录。
//
// 这份文件就是 Codex 实际使用的模型列表：
//   - 实测 Codex 会用它替换自带目录（内置模型不再出现在选择器里）；
//   - Codex 也会尝试从 provider 拉远程目录，但网关的 /v1/models 是 OpenAI 形状，
//     Codex 解析不了 → 刷新失败后它继续用这份文件（实测：无远程目录时同样用文件）。
//
// 所以这里写的每个模型上下文窗口就是生效的那个。
// 反过来说：别把网关的 /v1/models 改成 Codex 原生目录形状
// （{"models":[...]} 且每条带 base_instructions）——那样 Codex 会优先用远程目录，
// 我们为每个模型选定的窗口就被远程目录盖掉了。
func buildCodexCatalog(models []*registry.Model, template map[string]any, cfg *config.Config) map[string]any {
	ordered := append([]*registry.Model(nil), models...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].PublicID() < ordered[j].PublicID() })
	out := make([]map[string]any, 0, len(ordered))
	for i, m := range ordered {
		out = append(out, buildCodexModelInfo(m, i+1, template, cfg))
	}
	return map[string]any{"models": out}
}

func buildCodexModelInfo(m *registry.Model, priority int, template map[string]any, cfg *config.Config) map[string]any {
	entry := make(map[string]any, len(template)+16)
	for k, v := range template {
		entry[k] = v
	}
	// 这些字段一律按当前模型重算，不沿用模板里的旧值。
	// 其中 auto_compact_token_limit 是刻意不写的：Codex 在目录里没有这个字段时，
	// 会按生效窗口的 90% 推导自动压缩阈值
	// （openai/codex 的 codex-rs/protocol/src/openai_models.rs），
	// 正好跟着我们为每个模型选定的 context_window 走；
	// 写死一个绝对值反而会在换档位后失准。
	for _, k := range []string{
		"slug", "display_name", "description",
		"default_reasoning_level", "supported_reasoning_levels",
		"priority", "visibility", "supported_in_api",
		"context_window", "max_context_window", "auto_compact_token_limit", "comp_hash",
		"effective_context_window_percent", "minimal_client_version",
		"input_modalities", "support_verbosity", "default_verbosity",
		"additional_speed_tiers", "service_tiers", "default_service_tier",
		"available_access_programs", "model_specialty", "model_etag",
		"availability_nux", "upgrade",
		"reasoning_summary_format", "default_reasoning_summary",
		"supports_reasoning_summaries", "supports_reasoning_summary_parameter",
		"supports_search_tool", "supports_image_detail_original",
		"web_search_tool_type", "multi_agent_version", "use_responses_lite",
		"include_skills_usage_instructions", "include_apps_usage_instructions", "include_plugin_usage_instructions",
	} {
		delete(entry, k)
	}
	modalities := codexInputModalities(m.Input)
	hasImage := false
	for _, mod := range modalities {
		if mod == "image" {
			hasImage = true
			break
		}
	}
	entry["slug"] = m.PublicID()
	entry["display_name"] = m.DisplayName()
	entry["description"] = fmt.Sprintf("%s via Provider Gateway", m.ID)
	entry["supported_reasoning_levels"] = codexReasoningLevels(m.ReasoningLevels)
	if def := codexDefaultReasoningLevel(m.ReasoningLevels); def != "" {
		entry["default_reasoning_level"] = def
	}
	entry["priority"] = priority
	entry["visibility"] = "list"
	entry["supported_in_api"] = true
	entry["support_verbosity"] = false
	entry["default_verbosity"] = "low"
	entry["reasoning_summary_format"] = "experimental"
	entry["default_reasoning_summary"] = "none"
	entry["supports_reasoning_summaries"] = true
	entry["supports_reasoning_summary_parameter"] = true
	entry["web_search_tool_type"] = "text"
	entry["supports_search_tool"] = false
	entry["supports_image_detail_original"] = hasImage
	entry["multi_agent_version"] = "v2"
	entry["use_responses_lite"] = false
	entry["include_skills_usage_instructions"] = false
	entry["include_apps_usage_instructions"] = false
	entry["include_plugin_usage_instructions"] = false
	entry["minimal_client_version"] = defaultCodexMinimalClientVersion
	entry["comp_hash"] = defaultCodexCompHash
	entry["effective_context_window_percent"] = defaultCodexEffectiveContextPct
	// 上下文窗口按模型分别设置：context_window 写用户为该模型选定的默认值，
	// max_context_window 写模型自身上限——两者都是 Codex 原生支持的字段。
	if plan := resolveModelContext(cfg, *m); plan.Chosen > 0 {
		entry["context_window"] = plan.Chosen
		if plan.Max > 0 {
			entry["max_context_window"] = plan.Max
		}
	}
	entry["input_modalities"] = modalities
	if _, ok := entry["shell_type"]; !ok {
		entry["shell_type"] = "shell_command"
	}
	if _, ok := entry["truncation_policy"]; !ok {
		entry["truncation_policy"] = map[string]any{"mode": "tokens", "limit": defaultCodexTruncationLimit}
	}
	if _, ok := entry["supports_parallel_tool_calls"]; !ok {
		entry["supports_parallel_tool_calls"] = true
	}
	if _, ok := entry["experimental_supported_tools"]; !ok || entry["experimental_supported_tools"] == nil {
		entry["experimental_supported_tools"] = []any{}
	}
	if _, ok := entry["apply_patch_tool_type"]; !ok {
		entry["apply_patch_tool_type"] = "freeform"
	}
	if _, ok := entry["auto_review_model_override"]; !ok {
		entry["auto_review_model_override"] = nil
	}
	if _, ok := entry["node_repl_disabled"]; !ok {
		entry["node_repl_disabled"] = false
	}
	if _, ok := entry["node_repl_auto_review_required"]; !ok {
		entry["node_repl_auto_review_required"] = false
	}
	ensureCodexInstructions(entry)
	return entry
}

func ensureCodexInstructions(entry map[string]any) {
	if hasCodexInstructions(entry) {
		return
	}
	if mm, ok := entry["model_messages"].(map[string]any); ok {
		cloned := make(map[string]any, len(mm)+1)
		for k, v := range mm {
			cloned[k] = v
		}
		cloned["instructions_template"] = defaultCodexBaseInstructions
		entry["model_messages"] = cloned
		return
	}
	entry["base_instructions"] = defaultCodexBaseInstructions
}

func codexReasoningLevels(levels []string) []map[string]string {
	normalized := codexEffortLevels(levels)
	out := make([]map[string]string, 0, len(normalized))
	for _, effort := range normalized {
		out = append(out, map[string]string{
			"effort":      effort,
			"description": codexReasoningDescription(effort),
		})
	}
	return out
}

// normalizedReasoningLevels 去空白、转小写、去重。
// "off"（该模型可以关闭思考）会被保留：它和「上游没报任何档位」是两种不同的状态，
// 导出时必须能区分，否则会把支持推理的模型错判成非推理模型。
func normalizedReasoningLevels(levels []string) []string {
	out := make([]string, 0, len(levels))
	seen := make(map[string]bool, len(levels))
	for _, raw := range levels {
		effort := strings.ToLower(strings.TrimSpace(raw))
		if effort == "" || seen[effort] {
			continue
		}
		seen[effort] = true
		out = append(out, effort)
	}
	return out
}

// codexEffortLevels 是 Codex 能识别的思考等级：Codex 用 "none" 表示关闭，
// 没有 "off" 这一档，所以导出到 Codex 时要去掉它。
func codexEffortLevels(levels []string) []string {
	normalized := normalizedReasoningLevels(levels)
	out := make([]string, 0, len(normalized))
	for _, effort := range normalized {
		if effort == "off" {
			continue
		}
		out = append(out, effort)
	}
	return out
}

func codexReasoningDescription(effort string) string {
	switch effort {
	case "minimal":
		return "Minimal reasoning effort"
	case "low":
		return "Fast responses with lighter reasoning"
	case "medium":
		return "Balances speed and reasoning depth for everyday tasks"
	case "high":
		return "Greater reasoning depth for complex problems"
	case "xhigh":
		return "Extra high reasoning depth for complex problems"
	case "max":
		return "Maximum reasoning depth for the hardest problems"
	case "ultra":
		return "Maximum reasoning with automatic task delegation"
	case "persistent":
		return "Keep working on long-running tasks"
	default:
		return effort + " reasoning effort"
	}
}

func codexDefaultReasoningLevel(levels []string) string {
	normalized := codexEffortLevels(levels)
	if len(normalized) == 0 {
		return ""
	}
	valid := make(map[string]bool, len(normalized))
	for _, effort := range normalized {
		valid[effort] = true
	}
	for _, preferred := range []string{"high", "medium", "low", "xhigh", "max", "minimal"} {
		if valid[preferred] {
			return preferred
		}
	}
	return normalized[0]
}

func codexInputModalities(input []string) []string {
	out := make([]string, 0, len(input))
	seen := make(map[string]bool, len(input))
	for _, raw := range input {
		modality := strings.ToLower(strings.TrimSpace(raw))
		switch modality {
		case "text", "image", "audio":
			if !seen[modality] {
				seen[modality] = true
				out = append(out, modality)
			}
		}
	}
	if len(out) == 0 {
		return []string{"text"}
	}
	return out
}

func writeCodexCatalog(path string, data []byte) error {
	mode := os.FileMode(0644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	return replaceFile(path, data, mode)
}

func renderCodexCatalog(models []*registry.Model, templatePath string, cfg *config.Config) ([]byte, error) {
	if len(models) == 0 {
		return nil, fmt.Errorf("没有已启用的模型可导出")
	}
	template := readCodexCatalogTemplate(templatePath)
	doc := buildCodexCatalog(models, template, cfg)
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// syncCodexCatalogFile writes a Codex-native model catalog for the enabled
// gateway models, reusing the instruction template from an existing catalog.
func syncCodexCatalogFile(path string, models []*registry.Model, cfg *config.Config) (int, error) {
	if path == "" || len(models) == 0 {
		return 0, nil
	}
	out, err := renderCodexCatalog(models, path, cfg)
	if err != nil {
		return 0, err
	}
	old, _ := os.ReadFile(path)
	if !bytes.Equal(old, out) {
		if err := writeCodexCatalog(path, out); err != nil {
			return 0, err
		}
	}
	return len(models), nil
}

func (a *App) syncCodexCatalogLocked() {
	info, err := codexCatalogTarget(codexHome())
	if err != nil {
		a.codexCatalogErr = err.Error()
		return
	}
	if !info.Active || info.TargetPath == "" {
		a.codexCatalogCount = 0
		a.codexCatalogErr = ""
		return
	}
	// 已应用的 Codex 配置由 applyHarnessLocked 统一维护：这样自动同步写入
	// provider-gateway-models.json 前一定会先备份，且会同步更新 config.toml。
	if st, ok := a.cfg.Desktop.HarnessApplied["codex"]; ok && sameCodexPath(info.TargetPath, st.ExportPath) {
		if _, err := a.applyHarnessLocked("codex", st.ExportPath, st.ConfigPath, autoSyncBackupLabel, harnessApplyMode{}); err != nil {
			a.codexCatalogErr = err.Error()
			return
		}
		a.codexCatalogCount = len(a.reg.Models())
		a.codexCatalogErr = ""
		return
	}
	// 自动同步写盘前也要过守卫：model_catalog_json 可能被指到 config.toml
	// 或某个 DSH 补丁文件上，那份文件整份冲掉就回不来了。
	if err := a.checkHarnessExportPath(info.TargetPath, false); err != nil {
		a.codexCatalogErr = err.Error()
		return
	}
	n, err := syncCodexCatalogFile(info.TargetPath, a.reg.Models(), a.cfg)
	if err != nil {
		a.codexCatalogErr = err.Error()
		return
	}
	a.codexCatalogCount = n
	a.codexCatalogErr = ""
}
