package desktopapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

// 校验结果的三种状态：校验通过 / 内容有差异 / 没能完成校验。
const (
	harnessVerifyOK          = "ok"
	harnessVerifyMismatch    = "mismatch"
	harnessVerifyUnavailable = "unavailable"
)

// HarnessVerifyResult 是「用真实客户端校验导出结果」的结果。
// 与「文件已写入」不同，这里回答的是：客户端到底加载到了什么。
type HarnessVerifyResult struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Status 取值：ok（客户端读到的与导出一致）、mismatch（有字段差异）、
	// unavailable（没能完成校验：找不到 CLI、超时、CLI 执行失败）。
	Status  string   `json:"status"`
	Summary string   `json:"summary"`
	Checked int      `json:"checked"`
	Issues  []string `json:"issues,omitempty"`
	// Wiring 是「接线」上的问题：导出的文件本身没问题，但 Codex 未必会用它
	// （配置指着别的文件、provider 不是网关、网关地址过期…）。
	// 与字段差异分开列：导出内容对不对、接线通不通，是两回事。
	Wiring []string `json:"wiring,omitempty"`
	// Profiles 是按 profile 分开的校验结论（DSH 一次维护好几个 profile 时用）。
	// 各 profile 的情况差别很大（Electron 独占、插件版本不兼容、正常），
	// 混成一个列表就看不出是谁的问题。
	Profiles []HarnessProfileVerify `json:"profiles,omitempty"`
}

// HarnessProfileVerify 是单个 profile 的校验结论。
type HarnessProfileVerify struct {
	// Profile 是 profile 名；不是标准 profile 形状时为空。
	Profile string `json:"profile"`
	// Label 是界面上显示的名字（DSH 应用名或路径）。
	Label   string   `json:"label"`
	Status  string   `json:"status"`
	Summary string   `json:"summary"`
	Checked int      `json:"checked,omitempty"`
	Issues  []string `json:"issues,omitempty"`
	Wiring  []string `json:"wiring,omitempty"`
}

// codexCLIBinary 定位本机的 Codex CLI。
// 先找已知的绝对路径：GUI 启动的进程 PATH 很窄，exec.LookPath 常常找不到；
// 再退回 PATH 上的独立安装。
func codexCLIBinary() (string, bool) {
	for _, p := range []string{
		"/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex",
		"/Applications/Codex.app/Contents/Resources/codex-cli/bin/codex",
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	if p, err := exec.LookPath("codex"); err == nil {
		return p, true
	}
	return "", false
}

// codexVerifySnapshot 是校验需要的数据快照：在锁内复制，锁外使用。
// 外部命令（Codex CLI）可能跑几秒，绝不能占着锁不放——前端每 4 秒轮询一次 GetState。
type codexVerifySnapshot struct {
	models     []*registry.Model
	chosen     map[string]int
	applied    config.HarnessApplyConfig
	hasApplied bool
	// exportPaths 是网关自己会写出去的模型目录文件。
	// Codex 报「目录解析失败」时，只有路径落在这里才说明是我们导出的文件坏了。
	exportPaths []string
	// configPath 是 Codex CLI 真正加载的那份配置（CODEX_HOME 下的 config.toml）。
	configPath string
	// appliedConfigPath 是「已应用」记录里的配置路径：它可能指到别处，
	// 那时要说清楚 CLI 校验的不是那一份。
	appliedConfigPath string
	// catalogPath 是本次导出真正会写到的模型目录（已应用优先）。
	catalogPath string
	// baseURL 是网关现在的接入地址。
	baseURL string
	// apiKey 是网关现在的密钥：Codex 配置里的 Authorization 头要跟它对得上，
	// 否则网关会拒绝请求（401），而目录渲染里看不出来。
	apiKey string
}

func (a *App) snapshotCodexVerifyLocked() codexVerifySnapshot {
	live := a.reg.Models()
	models := make([]*registry.Model, 0, len(live))
	for _, m := range live {
		cp := *m
		models = append(models, &cp)
	}
	chosen := make(map[string]int, len(a.cfg.Desktop.ModelContextWindows))
	for k, v := range a.cfg.Desktop.ModelContextWindows {
		chosen[k] = v
	}
	applied, ok := a.cfg.Desktop.HarnessApplied["codex"]
	paths := []string{codexHarnessExporter().defaultPath(a)}
	if ok && applied.ExportPath != "" {
		paths = append(paths, applied.ExportPath)
	}
	defaultCatalog := codexHarnessExporter().defaultPath(a)
	return codexVerifySnapshot{
		models: models, chosen: chosen, applied: applied, hasApplied: ok, exportPaths: paths,
		configPath:        filepath.Join(codexHome(), "config.toml"),
		appliedConfigPath: strings.TrimSpace(applied.ConfigPath),
		catalogPath:       a.harnessEffectiveExportPath("codex", defaultCatalog),
		baseURL:           displayHost(a.cfg.Listen) + "/v1",
		apiKey:            a.cfg.APIKey,
	}
}

// VerifyHarness 用真实的客户端校验已应用的导出文件。
// 目前只有 Codex 支持：它自带 `codex debug models`，能渲染 Codex 实际加载的模型目录，
// 正好用来确认导出的模型、展示名与推理档位确实被 Codex 读到了。
func (a *App) VerifyHarness(id string) (HarnessVerifyResult, error) {
	ex, err := findHarnessExporter(id)
	if err != nil {
		return HarnessVerifyResult{}, err
	}
	// 校验能力跟按钮文案写在同一个结构体里：没有实现就没有按钮。
	if ex.verify == nil {
		return HarnessVerifyResult{
			ID: id, Name: ex.name, Status: harnessVerifyUnavailable,
			Summary: "这个 Harness 没有可用的外部校验方式（没有能读出它实际加载了什么的真实客户端）",
		}, nil
	}
	res := ex.verify(a)
	// 校验器可能被多个 harness 复用：结果里的名字以注册表为准，别顶着旧名字。
	res.ID = ex.id
	res.Name = ex.name
	return res, nil
}

// codexLoadedModel 是 Codex 实际加载到的单个模型条目。
type codexLoadedModel struct {
	displayName      string
	contextWindow    int
	maxContextWindow int
	// reasoningEfforts 是 supported_reasoning_levels 里的 effort 列表；
	// defaultReasoningLevel 是 default_reasoning_level（没写时为空）。
	reasoningEfforts      []string
	defaultReasoningLevel string
}

func verifyCodexCatalog(snap codexVerifySnapshot) HarnessVerifyResult {
	res := HarnessVerifyResult{ID: "codex", Name: "Codex", Status: harnessVerifyUnavailable}
	// 接线检查读的是 CLI 真正加载的那份配置（CODEX_HOME 下的 config.toml）。
	// 还没应用过时不知道该指向哪个模型目录，只看有没有接线，不做指向比对。
	wantCatalog := ""
	if snap.hasApplied {
		wantCatalog = snap.catalogPath
	}
	wiring, wired := codexWiringIssues(snap.configPath, wantCatalog, snap.baseURL, codexAuthHeaderValue(snap.apiKey))
	res.Wiring = wiring
	if snap.appliedConfigPath != "" && !sameCodexPath(snap.appliedConfigPath, snap.configPath) {
		res.Wiring = append(res.Wiring, "Codex CLI 读的是 "+snap.configPath+"，而你应用时写的是 "+snap.appliedConfigPath+"：这次校验的不是那一份")
	}
	// 选中的模型不在网关导出的模型里：Codex 会加载不到它。
	if msg := codexModelWiringIssue(snap.configPath); msg != "" {
		res.Wiring = append(res.Wiring, msg)
	}
	// 配置里的 model_context_window 会盖掉导出文件里为每个模型选的默认值：
	// 这层覆盖在 Codex 的目录输出里看不出来（那只是渲染目录），只能自己算。
	if override := codexConfigContextWindowOverride(snap.configPath); override > 0 {
		overrideCfg := &config.Config{Desktop: config.DesktopConfig{ModelContextWindows: snap.chosen}}
		rows := codexContextWindowRows(snap.models, overrideCfg, nil, override)
		if msg := codexContextWindowWiringIssue(override, rows); msg != "" {
			res.Wiring = append(res.Wiring, msg)
		}
	}

	// 没接上网关就没有可比的东西：先说清楚缺什么，别拿一堆字段差异吓人。
	// 老版本应用过的配置没有「已应用」记录，但线是通的，照常校验。
	if !wired {
		res.Summary = "Codex 还没接上网关的模型目录，先点「应用并备份」把配置写好，再校验它有没有真的用上"
		return res
	}
	bin, ok := codexCLIBinary()
	if !ok {
		res.Summary = "未找到本机 Codex CLI（已装位置与 PATH 都没有），未能校验"
		return res
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "debug", "models")
	cmd.Env = append(os.Environ(), "CODEX_HOME="+codexHome())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	combined := strings.TrimSpace(stdout.String() + "\n" + stderr.String())

	if ctx.Err() != nil {
		res.Summary = "Codex CLI 校验超时（30 秒），未能完成校验"
		return res
	}
	// 老版本 Codex 没有 debug models：识别成「没能校验」而不是内容差异。
	if runErr != nil || !strings.HasPrefix(strings.TrimSpace(stdout.String()), "{") {
		status, summary, issues := classifyCodexFailure(combined, snap.exportPaths)
		res.Status = status
		res.Summary = summary
		res.Issues = issues
		return res
	}
	var doc struct {
		Models []struct {
			Slug                     string `json:"slug"`
			DisplayName              string `json:"display_name"`
			ContextWindow            int    `json:"context_window"`
			MaxContextWindow         int    `json:"max_context_window"`
			DefaultReasoningLevel    string `json:"default_reasoning_level"`
			SupportedReasoningLevels []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		res.Summary = "无法解析 Codex CLI 的目录输出（不是字段差异）：" + err.Error()
		return res
	}
	loaded := make(map[string]codexLoadedModel, len(doc.Models))
	for _, m := range doc.Models {
		efforts := make([]string, 0, len(m.SupportedReasoningLevels))
		for _, l := range m.SupportedReasoningLevels {
			efforts = append(efforts, l.Effort)
		}
		loaded[m.Slug] = codexLoadedModel{
			displayName:           m.DisplayName,
			contextWindow:         m.ContextWindow,
			maxContextWindow:      m.MaxContextWindow,
			reasoningEfforts:      efforts,
			defaultReasoningLevel: m.DefaultReasoningLevel,
		}
	}

	cfgSnap := &config.Config{Desktop: config.DesktopConfig{ModelContextWindows: snap.chosen}}
	checked, issues, fieldDiffModels := compareCodexCatalog(snap.models, cfgSnap, loaded)
	res.Checked = checked
	if checked == 0 && len(snap.models) > 0 {
		issues = append(issues, "Codex 一个网关模型都没加载到（原因见下方的「没接上」问题）")
	}
	if msg := verifyFieldDiffSummary(fieldDiffModels); msg != "" {
		issues = append(issues, msg)
	}

	// 导出文件本身是否还和当前配置一致：目录刷新或模型启停变化后，
	// 没开自动同步时磁盘上的文件会与当前配置脱节。
	if snap.hasApplied && snap.applied.ExportPath != "" {
		want, err := renderCodexCatalog(snap.models, snap.applied.ExportPath, cfgSnap)
		if err == nil {
			onDisk, readErr := os.ReadFile(snap.applied.ExportPath)
			switch {
			case readErr != nil:
				issues = append(issues, "读不到已应用的导出文件："+readErr.Error())
			case string(onDisk) != string(want):
				issues = append(issues, "已应用的导出文件与当前配置不一致（点「仅导出文件」或开启自动同步即可刷新）")
			}
		}
	}

	res.Issues = issues
	if len(issues) == 0 {
		res.Status = harnessVerifyOK
		res.Summary = fmt.Sprintf("Codex 实际加载了 %d 个网关模型，字段与导出一致", res.Checked)
		if len(res.Wiring) > 0 {
			res.Summary += fmt.Sprintf("（另有 %d 处没接上）", len(res.Wiring))
		}
		return res
	}
	res.Status = harnessVerifyMismatch
	res.Summary = fmt.Sprintf("Codex 实际加载了 %d 个网关模型，发现 %d 处差异", res.Checked, len(issues))
	if len(res.Wiring) > 0 {
		res.Summary += fmt.Sprintf("（另有 %d 处没接上）", len(res.Wiring))
	}
	return res
}

// codexModelWiringIssue 检查 Codex 选中的模型是不是它实际加载的目录里有的模型。
//
// 比的是磁盘上 model_catalog_json 指向的那份文件（Codex 加载的就是它），
// 不是应用当前启用的模型：自动同步关着时两者会差开，那时报出来就是假警报。
//
// 实测：模型不在目录里 Codex 不会拒绝加载，只会退回默认元数据并给出警告。
func codexModelWiringIssue(configPath string) string {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return ""
	}
	view := parseCodexConfigTOML(raw)
	current := strings.TrimSpace(view.Model)
	catalog := strings.TrimSpace(view.Catalog)
	if current == "" || catalog == "" {
		return ""
	}
	catalogPath := expandHomePath(catalog)
	data, err := os.ReadFile(catalogPath)
	if err != nil {
		return ""
	}
	var doc struct {
		Models []struct {
			Slug string `json:"slug"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || len(doc.Models) == 0 {
		return ""
	}
	for _, m := range doc.Models {
		if m.Slug == current {
			return ""
		}
	}
	return "Codex 选中的模型 " + current + " 不在它加载的模型目录（" + catalogPath + "）里，Codex 会退回默认元数据（可能影响表现）"
}

// classifyCodexFailure 把 Codex CLI 的失败输出归类：
//   - 目录解析失败且坏的就是我们导出的那份 → 内容不符（重新导出即可）
//   - 目录解析失败但坏的是别的文件 → 没能校验（重新导出修不好它）
//   - 不支持 debug models → 没能校验（CLI 版本太旧）
//   - 其它失败 → 没能校验（不是字段差异）
func classifyCodexFailure(combined string, exportPaths []string) (string, string, []string) {
	if line, path, ok := codexCatalogParseError(combined); ok {
		if sameCodexExportPath(path, exportPaths) {
			return harnessVerifyMismatch, "Codex 读不了我们导出的模型目录",
				[]string{line, "导出文件的字段不符合 Codex 的模型目录格式，重新导出即可"}
		}
		where := path
		if where == "" {
			where = "未知路径"
		}
		return harnessVerifyUnavailable,
			"Codex 加载的模型目录不是网关导出的文件（" + where + "），未能校验",
			[]string{line, "那份文件不是本应用导出的，重新导出不会修好它；请检查 Codex 配置里的 model_catalog_json 指向"}
	}
	if isUnsupportedCodexCommand(combined) {
		return harnessVerifyUnavailable, "本机 Codex CLI 没有 debug models（版本较旧），未能校验", nil
	}
	return harnessVerifyUnavailable, "调用 Codex CLI 失败（不是字段差异）：" + codexErrorLine(combined), nil
}

// sameCodexExportPath 判断报错里的路径是不是网关自己写出去的那份。
func sameCodexExportPath(got string, exportPaths []string) bool {
	if strings.TrimSpace(got) == "" {
		return false
	}
	for _, p := range exportPaths {
		if sameCodexPath(got, p) {
			return true
		}
	}
	return false
}

// codexErrorLine 从 Codex 的输出里挑出真正说明原因的那一行：
// 它可能把堆栈路径打在第一行。
func codexErrorLine(output string) string {
	for _, ln := range strings.Split(output, "\n") {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "Error:") {
			return t
		}
	}
	return firstLine(output)
}

// codexCatalogParseError 从 Codex 的输出里挑出「模型目录解析失败」那行，
// 连同报错里指向的文件路径一起返回。
func codexCatalogParseError(msg string) (string, string, bool) {
	for _, ln := range strings.Split(msg, "\n") {
		t := strings.TrimSpace(ln)
		if t == "" {
			continue
		}
		if strings.Contains(t, "failed to parse model_catalog_json") ||
			strings.Contains(t, "failed to parse model catalog") {
			return t, codexParseErrorPath(t), true
		}
	}
	return "", "", false
}

// codexParseErrorPath 从报错里取出目录文件路径（报错里用反引号括着）。
func codexParseErrorPath(line string) string {
	const marker = "model_catalog_json path "
	i := strings.Index(line, marker)
	if i < 0 {
		return ""
	}
	rest := line[i+len(marker):]
	if !strings.HasPrefix(rest, "`") {
		return ""
	}
	j := strings.Index(rest[1:], "`")
	if j < 0 {
		return ""
	}
	return rest[1 : 1+j]
}

// isUnsupportedCodexCommand 判断 Codex CLI 是否不支持我们用的子命令。
func isUnsupportedCodexCommand(msg string) bool {
	lower := strings.ToLower(msg)
	for _, s := range []string{"unrecognized subcommand", "unknown subcommand", "unexpected argument", "unknown command"} {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

// compareCodexCatalog 比对「我们导出的模型」与「Codex 实际加载到的模型」：
// 模型是否在、展示名与推理档位是否一致。
//
// 上下文大小只做汇总、不逐条列出：它是渠道管理里设置的字段，
// 导出页不重复显示它的大小（要改就去渠道管理改）。
// 返回校验通过的模型数、逐条差异说明，以及只做了汇总的差异模型。
func compareCodexCatalog(expected []*registry.Model, cfg *config.Config, loaded map[string]codexLoadedModel) (int, []string, []string) {
	issues := make([]string, 0, 4)
	checked := 0
	fieldDiffModels := make([]string, 0, 2)
	for _, m := range expected {
		plan := resolveModelContext(cfg, *m)
		got, ok := loaded[m.PublicID()]
		if !ok {
			issues = append(issues, m.PublicID()+" 没有出现在 Codex 实际加载的目录里")
			continue
		}
		checked++
		// 上下文大小对不上只点名模型：不在这里显示它的大小。
		if (plan.Chosen > 0 && got.contextWindow != plan.Chosen) ||
			(plan.Max > 0 && got.maxContextWindow != plan.Max) {
			fieldDiffModels = append(fieldDiffModels, m.PublicID())
		}
		if got.displayName != m.DisplayName() {
			issues = append(issues, fmt.Sprintf("%s 的展示名：导出为 %q，Codex 读到 %q",
				m.PublicID(), m.DisplayName(), got.displayName))
		}
		// 推理档位也要对得上：Codex 的目录 schema 强制要求 supported_reasoning_levels，
		// 少了或改了都会直接影响模型在 Codex 里的可选档位。
		if want := codexEffortLevels(m.ReasoningLevels); !sameEffortSet(want, got.reasoningEfforts) {
			issues = append(issues, fmt.Sprintf("%s 的推理档位：导出为 %s，Codex 读到 %s",
				m.PublicID(), effortListLabel(want), effortListLabel(got.reasoningEfforts)))
		}
		if want := codexDefaultReasoningLevel(m.ReasoningLevels); want != got.defaultReasoningLevel {
			issues = append(issues, fmt.Sprintf("%s 的默认推理档位：导出为 %s，Codex 读到 %s",
				m.PublicID(), effortText(want), effortText(got.defaultReasoningLevel)))
		}
	}
	return checked, issues, fieldDiffModels
}

// verifyFieldDiffSummary 把「只做了汇总的字段差异」写成人话：
// 点名是哪些模型，不点名字段，也不显示数值——
// 上下文大小是渠道管理里设置的字段，导出页不重复显示它。
func verifyFieldDiffSummary(ids []string) string {
	switch len(ids) {
	case 0:
		return ""
	case 1:
		return ids[0] + " 的导出字段与客户端读到的不一致"
	}
	names := make([]string, 0, 3)
	for i, id := range ids {
		if i >= 3 {
			break
		}
		names = append(names, id)
	}
	return strings.Join(names, "、") + " 等 " + strconv.Itoa(len(ids)) + " 个模型的导出字段与客户端读到的不一致"
}

// sameEffortSet 比较两组推理档位是否一致（忽略顺序与重复）。
func sameEffortSet(a, b []string) bool {
	return effortListText(a) == effortListText(b)
}

// effortListText 把档位列表归一化成「a,b,c」形式（去重、排序）。
func effortListText(levels []string) string {
	seen := make(map[string]bool, len(levels))
	out := make([]string, 0, len(levels))
	for _, raw := range levels {
		e := strings.ToLower(strings.TrimSpace(raw))
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// effortText 单个档位的可读写法。
func effortText(level string) string {
	if level == "" {
		return "未设置"
	}
	return level
}

// effortListLabel 档位列表的可读写法：空列表要说清是「空列表」，
// 不能写成「导出为 ，Codex 读到 high」这种读不通的话。
func effortListLabel(levels []string) string {
	if effortListText(levels) == "" {
		return "无档位（空列表）"
	}
	return effortListText(levels)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}
