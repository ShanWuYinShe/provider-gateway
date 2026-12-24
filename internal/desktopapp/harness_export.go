package desktopapp

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// HarnessExportView 描述一个可导出的 harness 及其当前导出参数。
type HarnessExportView struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	Format          string `json:"format"`
	FileName        string `json:"fileName"`
	DefaultPath     string `json:"defaultPath"`
	Hint            string `json:"hint"`
	ModelCount      int    `json:"modelCount"`
	ConfigPath      string `json:"configPath,omitempty"`
	AutoSyncEnabled bool   `json:"autoSyncEnabled"`
}

// HarnessExportResult 是某次导出文件的结果。
type HarnessExportResult struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	ModelCount int    `json:"modelCount"`
	Bytes      int    `json:"bytes"`
}

type harnessExporter struct {
	id          string
	name        string
	description string
	format      string
	fileName    string
	hint        string
	defaultPath func(*App) string
	render      func(*App, string) ([]byte, error)
	// view 可选：按当前环境动态补充视图字段（如 Codex 的路径/提示）。
	view func(*App, *HarnessExportView)
}

// harnessExporters 是全部可导出 harness 的注册表。后续增加新 harness 时
// 只需在这里追加实现，State.Harnesses 与桌面导出界面会自动展示对应卡片。
func harnessExporters() []harnessExporter {
	return []harnessExporter{codexHarnessExporter(), dshHarnessExporter()}
}

func (a *App) harnessExportViewsLocked() []HarnessExportView {
	modelCount := len(a.reg.Models())
	exporters := harnessExporters()
	views := make([]HarnessExportView, 0, len(exporters))
	for _, ex := range exporters {
		view := HarnessExportView{
			ID: ex.id, Name: ex.name, Description: ex.description,
			Format: ex.format, FileName: ex.fileName,
			DefaultPath: ex.defaultPath(a), Hint: ex.hint, ModelCount: modelCount,
			AutoSyncEnabled: a.autoSyncHarnesses()[ex.id],
		}
		if ex.view != nil {
			ex.view(a, &view)
		}
		views = append(views, view)
	}
	return views
}

// ExportHarness 按 harness id 导出仅包含当前启用模型的文件。path 为空时使用
// 该 harness 的默认路径；支持 ~ 展开，相对路径会被拒绝。
func (a *App) ExportHarness(id, targetPath string) (HarnessExportResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var chosen *harnessExporter
	for _, ex := range harnessExporters() {
		if ex.id == id {
			e := ex
			chosen = &e
			break
		}
	}
	if chosen == nil {
		return HarnessExportResult{}, fmt.Errorf("未知的 Harness 导出器 %q", id)
	}
	// 导出前按当前配置重新注入展示别名，避免后台目录刷新覆盖注册表展示名。
	a.refreshAllDisplayAliasesLocked()
	models := a.reg.Models()
	if len(models) == 0 {
		return HarnessExportResult{}, fmt.Errorf("没有已启用的模型可导出")
	}
	rawPath := strings.TrimSpace(targetPath)
	if rawPath == "" {
		rawPath = chosen.defaultPath(a)
	}
	resolved, err := resolveHarnessExportPath(rawPath)
	if err != nil {
		return HarnessExportResult{}, err
	}
	if info, err := os.Stat(resolved); err == nil && info.IsDir() {
		return HarnessExportResult{}, fmt.Errorf("导出路径是目录: %s", resolved)
	} else if err != nil && !os.IsNotExist(err) {
		return HarnessExportResult{}, err
	}
	data, err := chosen.render(a, resolved)
	if err != nil {
		return HarnessExportResult{}, err
	}
	mode := os.FileMode(0644)
	if info, err := os.Stat(resolved); err == nil {
		mode = info.Mode().Perm()
	}
	if err := replaceFile(resolved, data, mode); err != nil {
		return HarnessExportResult{}, err
	}
	return HarnessExportResult{
		ID: chosen.id, Name: chosen.name, Path: resolved,
		ModelCount: len(models), Bytes: len(data),
	}, nil
}

func resolveHarnessExportPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("导出路径为空")
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if raw == "~" {
			return home, nil
		}
		return filepath.Join(home, raw[2:]), nil
	}
	if !filepath.IsAbs(raw) {
		return "", fmt.Errorf("导出路径需要是绝对路径或以 ~/ 开头: %q", raw)
	}
	return filepath.Clean(raw), nil
}

func expandHomePath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return raw
		}
		if raw == "~" {
			return home
		}
		return filepath.Join(home, raw[2:])
	}
	return filepath.Clean(raw)
}

func codexHarnessExporter() harnessExporter {
	return harnessExporter{
		id:          "codex",
		name:        "Codex",
		description: "Codex 自定义 provider 的原生模型目录（{\"models\": [ModelInfo...]}）。默认生成独立的 provider-gateway-models.json，可在 Codex 配置中用 model_catalog_json 指向它，不会覆盖 Codex 原始 models.json。",
		format:      "JSON",
		fileName:    defaultCodexCatalogFileName,
		defaultPath: func(a *App) string {
			info, _ := codexCatalogTarget(codexHome())
			if info.TargetPath != "" {
				return info.TargetPath
			}
			return ""
		},
		view: func(a *App, view *HarnessExportView) {
			info, err := codexCatalogTarget(codexHome())
			if info.TargetPath != "" {
				view.DefaultPath = info.TargetPath
				view.FileName = filepath.Base(info.TargetPath)
				view.ConfigPath = info.ConfigPath
				view.Hint = codexCatalogHint(info)
				if err != nil {
					view.Hint = "读取 Codex 配置失败: " + err.Error()
				}
				return
			}
			view.DefaultPath = ""
			view.Hint = codexCatalogHint(info)
		},
		render: func(a *App, target string) ([]byte, error) {
			// 仅从目标文件复用指令模板，避免误读 Codex 原始 models.json。
			return renderCodexCatalog(a.reg.Models(), target)
		},
	}
}

func dshHome() string {
	if raw := strings.TrimSpace(os.Getenv("DSH_HOME")); raw != "" {
		return expandHomePath(raw)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".dsh")
}

func dshHarnessExporter() harnessExporter {
	return harnessExporter{
		id:          "dsh",
		name:        "DeepSeek Harness (DSH)",
		description: "DSH pi-ai provider 补丁（YAML overlay），把当前启用的网关模型注册为自定义 pi-ai 路由。",
		format:      "YAML",
		fileName:    "provider-gateway.patch.yml",
		hint:        "仅包含当前启用的网关模型。用 dsh --profile <name> --patch <文件> 加载，也可把内容并入 $DSH_HOME/cordis.patch.yml 或 profile 的 cordis.patch.yml；DSH 在下次请求读取变更。",
		defaultPath: func(a *App) string {
			home := dshHome()
			if home == "" {
				return "provider-gateway.patch.yml"
			}
			return filepath.Join(home, "provider-gateway.patch.yml")
		},
		render: func(a *App, target string) ([]byte, error) {
			return renderDSHExport(a.reg.Models(), a.cfg)
		},
	}
}

func yamlString(s string) string {
	return strconv.Quote(s)
}

func dshInputModalities(input []string) []string {
	out := make([]string, 0, 2)
	seen := make(map[string]bool, 2)
	for _, raw := range input {
		modality := strings.ToLower(strings.TrimSpace(raw))
		if modality != "text" && modality != "image" {
			continue
		}
		if !seen[modality] {
			seen[modality] = true
			out = append(out, modality)
		}
	}
	if len(out) == 0 {
		return []string{"text"}
	}
	return out
}

var dshKnownReasoningLevels = map[string]bool{
	"minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true,
}

func dshReasoningLevels(levels []string) []string {
	normalized := normalizedReasoningLevels(levels)
	out := make([]string, 0, len(normalized))
	for _, level := range normalized {
		if dshKnownReasoningLevels[level] {
			out = append(out, level)
		}
	}
	return out
}

func renderDSHExport(models []*registry.Model, cfg *config.Config) ([]byte, error) {
	if len(models) == 0 {
		return nil, fmt.Errorf("没有已启用的模型可导出")
	}
	ordered := append([]*registry.Model(nil), models...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].PublicID() < ordered[j].PublicID() })
	var b strings.Builder
	b.WriteString("# Provider Gateway -> DeepSeek Harness (DSH) provider patch\n")
	b.WriteString("# 仅包含导出时已启用的模型；使用：dsh --profile <name> --patch <this file>\n")
	b.WriteString("# 也可把下列条目并入 $DSH_HOME/cordis.patch.yml 或 profile 的 cordis.patch.yml。\n")
	b.WriteString("- insert:\n")
	b.WriteString("    - id: \"llm-pi-ai-provider-gateway\"\n")
	b.WriteString("      name: \"@deepseek-ai/dsh-llm-pi-ai/provider\"\n")
	b.WriteString("      config:\n")
	b.WriteString("        provider: \"provider-gateway\"\n")
	b.WriteString("        displayName: \"Provider Gateway\"\n")
	b.WriteString("        api: \"openai-completions\"\n")
	b.WriteString("        baseURL: " + yamlString(displayHost(cfg.Listen)+"/v1") + "\n")
	if cfg.APIKey != "" {
		b.WriteString("        apiKeyEnv: \"PROVIDER_GATEWAY_API_KEY\"\n")
	}
	b.WriteString("        models:\n")
	for _, m := range ordered {
		b.WriteString("          - id: " + yamlString(m.PublicID()) + "\n")
		b.WriteString("            name: " + yamlString(m.DisplayName()) + "\n")
		if m.ContextWindow > 0 {
			b.WriteString("            contextWindow: " + strconv.Itoa(m.ContextWindow) + "\n")
		}
		if m.MaxTokens > 0 {
			b.WriteString("            maxTokens: " + strconv.Itoa(m.MaxTokens) + "\n")
		}
		inputs := dshInputModalities(m.Input)
		quotedInputs := make([]string, len(inputs))
		for i, in := range inputs {
			quotedInputs[i] = yamlString(in)
		}
		b.WriteString("            input: [" + strings.Join(quotedInputs, ", ") + "]\n")
		levels := dshReasoningLevels(m.ReasoningLevels)
		if len(levels) > 0 {
			b.WriteString("            reasoningEfforts:\n")
			for _, level := range levels {
				b.WriteString("              " + yamlString(level) + ": " + yamlString(level) + "\n")
			}
		}
	}
	return []byte(b.String()), nil
}
