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
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Format      string `json:"format"`
	FileName    string `json:"fileName"`
	DefaultPath string `json:"defaultPath"`
	Hint        string `json:"hint"`
	ModelCount  int    `json:"modelCount"`
	// Models 是当前配置下「下次导出将写入」的模型条目（与导出文件同源）。
	Models []HarnessModelRow `json:"models,omitempty"`
	// BackupDir 是这个 harness 的备份目录：界面直接显示真实路径，
	// 不用在文案里写死 ~/.provider-gateway/... （状态目录可能在别处）。
	BackupDir       string              `json:"backupDir,omitempty"`
	ConfigPath      string              `json:"configPath,omitempty"`
	AutoSyncEnabled bool                `json:"autoSyncEnabled"`
	Applied         bool                `json:"applied"`
	Backups         []HarnessBackupView `json:"backups,omitempty"`
	// Sig 是导出内容的指纹：模型表、网关地址或密钥一变它就变。
	// 预览面板拿它判断自己是否已过期（前端自己算不出这些输入）。
	Sig string `json:"sig"`
	// AppliedSig 是已应用配置写入当时的指纹。
	AppliedSig string `json:"appliedSig,omitempty"`
	// VerifyLabel 是外部校验按钮的文案；为空表示该 harness 没有外部校验方式。
	VerifyLabel string `json:"verifyLabel,omitempty"`
	// VerifyHint 说明这次校验用的是哪个真实客户端、验了什么。
	VerifyHint string `json:"verifyHint,omitempty"`
	// AppliedStale 表示已应用的配置已经跟当前设置对不上：
	// 模型启停、展示名、网关地址或密钥都算在内。
	// 自动同步关着的时候，这种不一致会一直存在，界面必须说出来。
	AppliedStale bool `json:"appliedStale,omitempty"`
	// Targets 是可选的写入目标（DSH：各 profile 的 cordis.patch.yml）。
	// 为空表示这个 harness 只有一个固定目标（Codex 的 config.toml）。
	Targets []HarnessTargetView `json:"targets,omitempty"`
}

// HarnessExportResult 是某次导出或直接应用/还原文件的结果。
type HarnessExportResult struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Path       string   `json:"path"`
	ModelCount int      `json:"modelCount"`
	Bytes      int      `json:"bytes"`
	Applied    bool     `json:"applied,omitempty"`
	BackupID   string   `json:"backupId,omitempty"`
	Files      []string `json:"files,omitempty"`
	Message    string   `json:"message,omitempty"`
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
	// rows 列出「下次导出将写入」的模型条目；与 render 走同一套计算。
	rows func(*App) []HarnessModelRow
	// targets 列出这个 harness 可选的写入目标（DSH：各 profile 的补丁文件）。
	// 为 nil 表示它只有一个固定目标（Codex：config.toml），界面不显示勾选列表。
	targets func(*App) []harnessTarget
	// verifyLabel 是外部校验按钮的文案；为空表示这个 harness 没有可用的外部校验方式。
	// 由后端给出，前端不再按 harness id 硬编码。
	verifyLabel string
	// verifyHint 是校验按钮的说明：讲清楚「用哪个真实客户端验了什么」。
	verifyHint string
	// verify 用真实客户端校验导出结果；为 nil 表示这个 harness 没有可用的外部校验方式。
	// 它和 verifyLabel 写在同一个结构体里：文案与能力不可能分叉
	// （填了文案却没有实现时，界面会显示一个点下去只会说「不支持」的按钮）。
	verify func(*App) HarnessVerifyResult
	// secret 表示导出内容里含网关密钥：这类文件按 0600 写（只有本人能读）。
	secret bool
}

// harnessExporters 是全部可导出 harness 的注册表。后续增加新 harness 时
// 只需在这里追加实现，State.Harnesses 与桌面导出界面会自动展示对应卡片。
func harnessExporters() []harnessExporter {
	return []harnessExporter{codexHarnessExporter(), dshHarnessExporter()}
}

func (a *App) harnessExportViewsLocked() []HarnessExportView {
	// 展示别名先按配置刷新：模型表与指纹都要反映「真正会写下的名字」，
	// 否则改了展示名，界面与导出内容都会差一步。
	a.refreshRegistryAliasesLocked()
	modelCount := len(a.reg.Models())
	exporters := harnessExporters()
	views := make([]HarnessExportView, 0, len(exporters))
	for _, ex := range exporters {
		applied, hasApplied := a.cfg.Desktop.HarnessApplied[ex.id]
		view := HarnessExportView{
			ID: ex.id, Name: ex.name, Description: ex.description,
			Format: ex.format, FileName: ex.fileName,
			DefaultPath: ex.defaultPath(a), Hint: ex.hint, ModelCount: modelCount,
			AutoSyncEnabled: a.harnessAutoSyncEnabled(ex.id),
			Applied:         hasApplied,
			Backups:         a.harnessBackups(ex.id),
			BackupDir:       harnessBackupRoot(ex.id),
		}
		if ex.view != nil {
			ex.view(a, &view)
		}
		if ex.rows != nil {
			view.Models = ex.rows(a)
		}
		// 校验文案放在 ex.view 之后赋值：view 回调不能凭空写出一个后端不支持的校验按钮。
		view.VerifyLabel = ex.verifyLabel
		view.VerifyHint = ex.verifyHint
		view.Sig = a.harnessContentSigLocked(ex.id)
		// 可选的写入目标（DSH 的 profile 列表）与当前勾选。
		view.Targets = a.harnessTargetViews(ex.id)
		// 已应用的配置是不是还跟得上当前设置：指纹对不上就是过期了。
		// 旧版本记的指纹（没有版本号）不认识：按「不知道」处理，不提示过期。
		if hasApplied && applied.Sig != "" && strings.HasPrefix(applied.Sig, harnessSigVersion) {
			view.AppliedSig = applied.Sig
			view.AppliedStale = applied.Sig != view.Sig
		}
		// 勾选的目标与上次实际写入的不是一批：也算过期（要重新应用才生效）。
		if hasApplied && len(view.Targets) > 0 {
			if !sameTargetSet(a.harnessSelectedTargets(ex.id), appliedHarnessConfigPaths(applied)) {
				view.AppliedStale = true
			}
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
	chosen, err := findHarnessExporter(id)
	if err != nil {
		return HarnessExportResult{}, err
	}
	// 导出前按当前配置重新注入展示别名，避免后台目录刷新覆盖注册表展示名。
	a.refreshRegistryAliasesLocked()
	models := a.reg.Models()
	if len(models) == 0 {
		return HarnessExportResult{}, fmt.Errorf("没有已启用的模型可导出")
	}
	rawPath := strings.TrimSpace(targetPath)
	if rawPath == "" {
		// 空路径 = 接着上次应用的那条走（没有记录才用默认路径）。
		rawPath = a.harnessEffectiveExportPath(id, chosen.defaultPath(a))
	}
	resolved, err := resolveHarnessExportPath(rawPath)
	if err != nil {
		return HarnessExportResult{}, err
	}
	// 导出文件不能整份覆盖 Codex / DSH 自己的文件：
	// 那些文件里有用户自己的内容，覆盖掉就再也回不来了。
	if err := a.checkHarnessExportPath(resolved, false); err != nil {
		return HarnessExportResult{}, err
	}
	data, err := chosen.render(a, resolved)
	if err != nil {
		return HarnessExportResult{}, err
	}
	// 补丁里引用的是 DSH 凭据存储里的一个名字：密钥要落在 DSH 自己的
	// 凭据文件里，否则 DSH 会拒绝这条路由。
	// 导出这条路不经过应用，所以这里也要写一次。
	credNote := a.ensureHarnessCredential(data)
	target, err := readHarnessTarget(resolved, data, true, harnessFileMode(chosen.id))
	if err != nil {
		return HarnessExportResult{}, err
	}
	result := HarnessExportResult{
		ID: chosen.id, Name: chosen.name, Path: resolved,
		ModelCount: len(models), Bytes: len(data), Files: []string{resolved},
	}
	if !target.changed {
		// 内容没变也要把权限收紧：文件里现在有网关密钥，
		// 磁盘上那份旧的可能是 0644（同机其它用户能读）。
		if err := tightenHarnessFileMode(target); err != nil {
			return HarnessExportResult{}, err
		}
		result.Message = "导出文件已是最新，无需修改"
		if credNote != "" {
			result.Message += "。" + credNote
		}
		a.clearHarnessSyncErr(chosen.id)
		return result, nil
	}
	backup, err := createHarnessBackup(id, "导出前自动备份", []harnessApplyTarget{target})
	if err != nil {
		return HarnessExportResult{}, fmt.Errorf("创建备份失败: %w", err)
	}
	if err := writeHarnessTarget(target); err != nil {
		return HarnessExportResult{}, err
	}
	result.BackupID = backup.ID
	result.Message = "已导出 " + strconv.Itoa(len(models)) + " 个模型，原文件已备份（" + backup.ID + "）"
	if credNote != "" {
		result.Message += "。" + credNote
	}
	// 导出文件已经跟上当前设置：之前记下的同步失败原因不再成立。
	a.clearHarnessSyncErr(chosen.id)
	return result, nil
}

// harnessFileMode 返回某个 harness 的导出文件该用什么权限。
// 内容里含网关密钥的文件（DSH 补丁）按 0600 写：只有本人能读。
func harnessFileMode(exporterID string) os.FileMode {
	if ex, err := findHarnessExporter(exporterID); err == nil && ex.secret {
		return 0600
	}
	return 0644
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
		description: "把当前已启用的网关模型直接接入 Codex：写入模型目录并让 config.toml 指向它，Codex 的模型选择器里就能选到这些模型。",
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
			view.ConfigPath = info.ConfigPath
			if info.TargetPath != "" {
				view.DefaultPath = info.TargetPath
				view.FileName = filepath.Base(info.TargetPath)
			} else {
				view.DefaultPath = ""
			}
			// 已应用记录里的路径才是这个 harness 现在真正维护的那条：
			// 字段与提示都要说它，不能让人以为写的是默认路径。
			if st, ok := a.cfg.Desktop.HarnessApplied["codex"]; ok {
				view.DefaultPath = a.harnessEffectiveExportPath("codex", view.DefaultPath)
				view.FileName = filepath.Base(view.DefaultPath)
				if p := strings.TrimSpace(st.ConfigPath); p != "" {
					view.ConfigPath = p
				}
			}
			view.Hint = codexApplyHint(view.DefaultPath, view.ConfigPath, info)
			if err != nil {
				view.Hint = "读取 Codex 配置失败: " + err.Error()
			}
		},
		render: func(a *App, target string) ([]byte, error) {
			// 仅从目标文件复用指令模板，避免误读 Codex 原始 models.json。
			return renderCodexCatalog(a.reg.Models(), target, a.cfg)
		},
		rows: func(a *App) []HarnessModelRow {
			return codexExportRows(a.reg.Models(), a.cfg)
		},
		verifyLabel: "用 Codex 校验",
		verifyHint:  "调用本机 Codex CLI 渲染它实际加载的模型目录，逐项比对导出的模型、展示名与推理档位，并检查 Codex 有没有真的用上网关（模型目录指向、provider、网关地址）",
		verify: func(a *App) HarnessVerifyResult {
			// 锁内只做快照，外部命令放到锁外跑。
			a.mu.Lock()
			snap := a.snapshotCodexVerifyLocked()
			a.mu.Unlock()
			return verifyCodexCatalog(snap)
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
		description: "把当前已启用的网关模型直接写进你勾选的 DSH 应用，DSH 里就能选到这些模型。",
		format:      "YAML",
		fileName:    "provider-gateway.patch.yml",
		hint:        "仅包含当前已启用的网关模型。用 dsh --profile <name> --patch <文件> 加载（<name> 是 DSH 里的名字，比如 web），或把内容并入某个 DSH 应用的 cordis.patch.yml（只对该应用生效），或并入 DSH 目录下的 cordis.patch.yml（对所有应用生效，排在应用目录里的那份之后）。改动是否立刻生效取决于那个应用有没有开启配置热监视（dsh-hmr）：没开启时要重启 DSH 才生效。",
		defaultPath: func(a *App) string {
			home := dshHome()
			if home == "" {
				return "provider-gateway.patch.yml"
			}
			return filepath.Join(home, "provider-gateway.patch.yml")
		},
		view: func(a *App, view *HarnessExportView) {
			view.ConfigPath = dshDefaultConfigPath()
			// 已应用记录里的路径才是这个 harness 现在真正维护的那条：
			// 字段与提示都要说它，不能让人以为写的是默认路径。
			if st, ok := a.cfg.Desktop.HarnessApplied["dsh"]; ok {
				view.DefaultPath = a.harnessEffectiveExportPath("dsh", view.DefaultPath)
				view.FileName = filepath.Base(view.DefaultPath)
				if paths := appliedHarnessConfigPaths(st); len(paths) > 0 {
					view.ConfigPath = paths[0]
				}
			}
			view.Hint = "点击「应用并备份」会把本应用管理的配置写进下面勾选的每个 DSH 应用（文件里的其它内容原样保留，重复应用会自动替换旧的那段），同时生成独立的导出文件 " + view.DefaultPath + "；修改前自动备份，可在备份历史中一键还原。某个应用若没有开启配置热监视（dsh-hmr），改动要重启 DSH 才生效。导出内容里只写凭据名 " + dshCredentialRefName + "，不写网关密钥；密钥放在 DSH 自己的凭据文件（" + dshCredentialsPath() + "）里，点应用时会一并写好（写前自动备份）。"
		},
		render: func(a *App, target string) ([]byte, error) {
			return renderDSHExport(a.reg.Models(), a.cfg)
		},
		rows: func(a *App) []HarnessModelRow {
			return dshExportRows(a.reg.Models(), a.cfg)
		},
		// DSH 的补丁按 profile 生效：每个 profile 一份 cordis.patch.yml，
		// 给哪些 profile 导出由用户勾选。
		targets: func(a *App) []harnessTarget {
			return dshDiscoveredTargets()
		},
		verifyLabel: "用 DSH 校验",
		verifyHint:  "调用本机 DSH CLI 加载当前要导出的配置，看它会不会被采纳，并逐项比对模型、展示名、推理声明与网关密钥",
		secret:      true,
		verify: func(a *App) HarnessVerifyResult {
			// 锁内只做快照，外部命令放到锁外跑。
			a.mu.Lock()
			snaps := a.snapshotDSHVerifyLocked()
			a.mu.Unlock()
			return verifyDSHProfiles(snaps)
		},
	}
}

// harnessEffectiveExportPath 返回导出文件该走哪条路径。
//
// 「已应用」记录里的导出路径才是这个 harness 现在真正维护的那条；但当它与配置
// 路径相同（DSH 原地合并）时，那条路径不能整份写——会冲掉 profile 里的其它补丁，
// 守卫也会拒绝。这种情况下仍用默认的独立补丁文件。
func (a *App) harnessEffectiveExportPath(id, fallback string) string {
	if st, ok := a.cfg.Desktop.HarnessApplied[id]; ok {
		exportPath := strings.TrimSpace(st.ExportPath)
		if exportPath != "" {
			// 导出文件与任何一个配置目标相同（DSH 原地合并）：那条路径不能整份写。
			for _, cp := range appliedHarnessConfigPaths(st) {
				if sameCodexPath(exportPath, cp) {
					return fallback
				}
			}
			return exportPath
		}
	}
	return fallback
}

// codexApplyHint 说明「应用并备份」会写哪两个文件。
// catalogPath / configPath 是这次真正会写的路径（可能来自「已应用」记录）。
func codexApplyHint(catalogPath, configPath string, info codexCatalogInfo) string {
	if catalogPath == "" {
		return "点击「应用并备份」会写入 Codex 模型目录，并保证 config.toml 的 model_catalog_json、model_provider 与 model 指向网关；已经指向网关的 provider 段只就地更新（保留你的其它设置）；修改前自动备份，可在备份历史中一键还原。"
	}
	hint := "点击「应用并备份」会写入 Codex 模型目录 " + catalogPath + "，并保证 " + configPath + " 里的 model_catalog_json 指向它、model_provider 指向网关；已经指向网关的 provider 段只就地更新（保留你的其它设置），model 若还在导出列表里也保留；修改前会自动备份，可在备份历史中一键还原。"
	if info.Custom && info.DefaultPath != "" && !sameCodexPath(info.DefaultPath, catalogPath) {
		hint += " 默认独立目录文件为 " + info.DefaultPath + "。"
	}
	return hint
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

// dshProviderEntryID 是我们在 DSH profile 里插入的 provider 条目 id。
const dshProviderEntryID = "llm-pi-ai-provider-gateway"

var dshKnownReasoningLevels = map[string]bool{
	"off": true, "minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true,
}

// dshReasoningLevels 返回 DSH 能声明的思考等级（保序去重）。
// "off" 表示该模型可以关闭思考，是 DSH 等级表里的一档。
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

// dshReasoningEfforts 描述某个模型在 DSH 里该怎么声明推理能力。
// DSH（pi-ai 的 provider profile schema）的约定：
//   - 省略 reasoningEfforts：沿用客户端已安装目录里该模型的能力（安全兜底）。
//   - reasoningEfforts: false：明确声明该模型不做推理。
//   - reasoningEfforts: {等级: 线路拼写}：声明该模型可选的思考等级。
//
// 只含 "off" 的字典会被 DSH 拒绝（没有除 off 之外的等级），
// 这类模型没有任何思考档位，等价于非推理模型。
type dshReasoningEfforts struct {
	Write        bool
	NonReasoning bool
	Levels       []string
}

func dshReasoningEffortsFor(m *registry.Model) dshReasoningEfforts {
	levels := dshReasoningLevels(m.ReasoningLevels)
	real := make([]string, 0, len(levels))
	for _, level := range levels {
		if level == "off" {
			continue
		}
		real = append(real, level)
	}
	switch {
	case len(real) > 0:
		// "off" 不写进字典：DSH 的 Chat Completions 线路没有厂商格式，
		// 关不掉思考，写上去只会承诺一条路由做不到的事。
		return dshReasoningEfforts{Write: true, Levels: real}
	case len(levels) > 0:
		// 上游只声明了 off ⇒ 该模型没有任何思考档位。
		return dshReasoningEfforts{Write: true, NonReasoning: true}
	case m.NonReasoning:
		// 渠道明确声明该模型不做推理。
		return dshReasoningEfforts{Write: true, NonReasoning: true}
	default:
		// 上游没报档位：不知道就省略，让 DSH 沿用已安装目录的能力。
		return dshReasoningEfforts{}
	}
}

// dshMaxTokensToWrite 返回这次导出要写的输出上限；0 表示不写这个字段。
//
// DSH 的 contextWindow 是「输入 + 输出合计」的上限，maxTokens 是这个模型的
// 每请求输出上限：写进条目就等于让 DSH 每次请求都发这个 max_tokens
// （llm-pi-ai 把显式配置的 maxTokens 记成该模型的请求默认值）。
// 选的窗口比模型的输出上限还小时，这两个数放不下——写出去就是一个必然越界的
// max_tokens。这时干脆不写：省略后 DSH 回落到路由的默认值（128000），
// 既是正整数（不会被 llm-pi-ai 判为非法），也不会比整个窗口还大。
func dshMaxTokensToWrite(m registry.Model, plan modelContextPlan) int {
	if m.MaxTokens <= 0 {
		return 0
	}
	if plan.Chosen > 0 && m.MaxTokens >= plan.Chosen {
		return 0
	}
	return m.MaxTokens
}

// dshAuthHeaderValue 返回导出到 DSH 的 Authorization 头。
//
// DSH 的 provider 条目带密钥有两种方式：
//   - apiKeyEnv：写一个凭据名，DSH 每次请求去凭据文件
//     （$DSH_HOME/.credentials.yaml 的 refs 段）或同名环境变量里取。
//     只要写了它，DSH 就要求那个凭据必须存在：取不到就直接抛
//     MISSING_CREDENTIAL（"no credential for provider route … which is not set"），
//     整条路由都用不了，请求根本发不出去。
//   - headers.Authorization：直接把请求头写进条目。
//
// 我们用后者：导出文件自己就带着网关密钥，DSH 不需要额外的环境变量或凭据配置，
// 也不会因为凭据没配好而整条路由失效。与 Codex 侧写
// http_headers = { Authorization = "Bearer …" } 是同一个做法。
//
// 网关没设密钥时也得给一个头：pi-ai 既没有密钥、请求头里也没有 Authorization 时
// 会拒绝发请求（"No API key for provider"）。这里写 pi-ai 自己用的占位值 unused——
// 网关不校验密钥时它不影响任何事。
func dshAuthHeaderValue(apiKey string) string {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		key = "unused"
	}
	return "Bearer " + key
}

func renderDSHExport(models []*registry.Model, cfg *config.Config) ([]byte, error) {
	if len(models) == 0 {
		return nil, fmt.Errorf("没有已启用的模型可导出")
	}
	ordered := append([]*registry.Model(nil), models...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].PublicID() < ordered[j].PublicID() })
	var b strings.Builder
	b.WriteString("# Provider Gateway -> DeepSeek Harness (DSH) provider patch\n")
	b.WriteString("# 仅包含导出时已启用的模型；使用：dsh --profile <name> --patch <本文件>\n")
	b.WriteString("#   <name> 是 DSH 里的名字（比如 web），不是界面上显示的「DSH 网页版」。\n")
	b.WriteString("# 也可把下列条目并入某个 DSH 应用的 cordis.patch.yml（只对该应用生效）\n")
	b.WriteString("# 或 $DSH_HOME/cordis.patch.yml（对所有应用生效，排在应用目录里的那份之后）。\n")
	b.WriteString("- insert:\n")
	b.WriteString("    - id: " + yamlString(dshProviderEntryID) + "\n")
	b.WriteString("      name: \"@deepseek-ai/dsh-llm-pi-ai/provider\"\n")
	b.WriteString("      config:\n")
	b.WriteString("        provider: \"provider-gateway\"\n")
	b.WriteString("        displayName: \"Provider Gateway\"\n")
	b.WriteString("        api: \"openai-completions\"\n")
	b.WriteString("        baseURL: " + yamlString(displayHost(cfg.Listen)+"/v1") + "\n")
	// 密钥不写进补丁：provider 条目只引用 DSH 凭据存储里的一个名字，
	// 真正的密钥放在 DSH 自己的凭据文件里（点应用时写进去）。
	// 网关没设密钥时没有可引用的东西，这时才退回请求头形式：
	// pi-ai 没有 key 也不会发请求，写个占位值至少能把请求发出去。
	if strings.TrimSpace(cfg.APIKey) != "" {
		b.WriteString("        apiKeyEnv: " + yamlString(dshCredentialRefName) + "\n")
	} else {
		b.WriteString("        headers:\n")
		b.WriteString("          Authorization: " + yamlString(dshAuthHeaderValue(cfg.APIKey)) + "\n")
	}
	b.WriteString("        models:\n")
	for _, m := range ordered {
		b.WriteString("          - id: " + yamlString(m.PublicID()) + "\n")
		b.WriteString("            name: " + yamlString(m.DisplayName()) + "\n")
		// DSH 的模型条目只接受单个 contextWindow 数值：写入用户为该模型选定的默认值。
		if plan := resolveModelContext(cfg, *m); plan.Chosen > 0 {
			b.WriteString("            contextWindow: " + strconv.Itoa(plan.Chosen) + "\n")
		}
		if maxTok := dshMaxTokensToWrite(*m, resolveModelContext(cfg, *m)); maxTok > 0 {
			b.WriteString("            maxTokens: " + strconv.Itoa(maxTok) + "\n")
		}
		inputs := dshInputModalities(m.Input)
		quotedInputs := make([]string, len(inputs))
		for i, in := range inputs {
			quotedInputs[i] = yamlString(in)
		}
		b.WriteString("            input: [" + strings.Join(quotedInputs, ", ") + "]\n")
		efforts := dshReasoningEffortsFor(m)
		switch {
		case !efforts.Write:
			// 省略 reasoningEfforts：沿用客户端已安装目录里该模型的能力。
		case efforts.NonReasoning:
			b.WriteString("            reasoningEfforts: false\n")
		default:
			b.WriteString("            reasoningEfforts:\n")
			for _, level := range efforts.Levels {
				b.WriteString("              " + yamlString(level) + ": " + yamlString(level) + "\n")
			}
		}
	}
	return []byte(b.String()), nil
}
