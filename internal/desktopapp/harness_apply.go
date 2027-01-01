package desktopapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"providergateway/internal/config"
)

const (
	harnessBackupKeep = 20
	// autoSyncBackupLabel 是自动同步建的备份的来由标记。
	// 剪枝时优先删它：用户手动应用留下的备份更该留住。
	autoSyncBackupLabel       = "自动同步前自动备份"
	harnessBackupManifestName = "manifest.json"
)

// HarnessBackupView 描述一次应用/导出/还原前自动创建的配置备份。
type HarnessBackupView struct {
	ID        string                  `json:"id"`
	Label     string                  `json:"label"`
	CreatedAt string                  `json:"createdAt"`
	Files     []HarnessBackupFileView `json:"files"`
}

// HarnessBackupFileView 描述备份中包含的单个文件原路径与状态。
type HarnessBackupFileView struct {
	Path    string `json:"path"`
	Existed bool   `json:"existed"`
	Size    int64  `json:"size,omitempty"`
}

type harnessBackupManifest struct {
	ID        string              `json:"id"`
	HarnessID string              `json:"harnessId"`
	Label     string              `json:"label"`
	CreatedAt time.Time           `json:"createdAt"`
	Files     []harnessBackupFile `json:"files"`
}

type harnessBackupFile struct {
	OriginalPath string `json:"originalPath"`
	BackupName   string `json:"backupName,omitempty"`
	Existed      bool   `json:"existed"`
	Mode         uint32 `json:"mode,omitempty"`
	Size         int64  `json:"size,omitempty"`
}

type harnessApplyTarget struct {
	path        string
	newData     []byte
	newExisted  bool
	defaultMode os.FileMode
	oldData     []byte
	existed     bool
	mode        os.FileMode
	changed     bool
}

func findHarnessExporter(id string) (*harnessExporter, error) {
	for _, ex := range harnessExporters() {
		if ex.id == id {
			e := ex
			return &e, nil
		}
	}
	return nil, fmt.Errorf("未知的 Harness 导出器 %q", id)
}

func readHarnessTarget(path string, newData []byte, newExisted bool, defaultMode os.FileMode) (harnessApplyTarget, error) {
	t := harnessApplyTarget{
		path: path, newData: newData, newExisted: newExisted,
		defaultMode: defaultMode, mode: defaultMode,
	}
	if info, err := os.Stat(path); err == nil {
		if info.IsDir() {
			return t, fmt.Errorf("目标路径是目录: %s", path)
		}
		t.existed = true
		if perm := info.Mode().Perm(); perm != 0 {
			t.mode = perm
			// 默认要 0600 的文件（含网关密钥）不能沿用更宽的旧权限：
			// 写进去的密钥会被同机的其它用户读到。
			if defaultMode == 0600 && perm&0077 != 0 {
				t.mode = 0600
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return t, err
		}
		t.oldData = data
	} else if !os.IsNotExist(err) {
		return t, err
	}
	t.changed = t.existed != t.newExisted || (t.newExisted && !bytes.Equal(t.oldData, t.newData))
	return t, nil
}

func writeHarnessTarget(t harnessApplyTarget) error {
	if !t.changed {
		// 内容没变也要把权限收紧：文件里现在有网关密钥，
		// 磁盘上那份旧的可能是 0644（同机其它用户能读）。
		return tightenHarnessFileMode(t)
	}
	if !t.newExisted {
		if err := os.Remove(t.path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	mode := t.mode
	if mode == 0 {
		mode = t.defaultMode
	}
	if mode == 0 {
		mode = 0644
	}
	return replaceFile(t.path, t.newData, mode)
}

// tightenHarnessFileMode 把目标文件的权限收紧到只有本人能读。
//
// 只在「目标要求 0600、而磁盘上那份更宽」时才动：
// 不把用户特意设成更严的权限放宽，也不碰本来就不含密钥的文件。
func tightenHarnessFileMode(t harnessApplyTarget) error {
	if t.path == "" || t.mode&0077 != 0 {
		return nil
	}
	info, err := os.Stat(t.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode().Perm()&0077 == 0 {
		return nil
	}
	return os.Chmod(t.path, t.mode)
}

func rollbackHarnessTargets(targets []harnessApplyTarget, written int) {
	for i := written - 1; i >= 0; i-- {
		t := targets[i]
		if !t.changed {
			continue
		}
		if t.existed {
			mode := t.mode
			if mode == 0 {
				mode = t.defaultMode
			}
			_ = replaceFile(t.path, t.oldData, mode)
		} else {
			_ = os.Remove(t.path)
		}
	}
}

// createHarnessBackup 将 targets 的“修改前状态”写入备份目录。
// 即使某些文件修改前不存在，也记录 Existed=false，还原时可据此删除新建文件。
func createHarnessBackup(harnessID, label string, targets []harnessApplyTarget) (HarnessBackupView, error) {
	root := harnessBackupRoot(harnessID)
	if err := os.MkdirAll(root, 0700); err != nil {
		return HarnessBackupView{}, err
	}
	now := time.Now().UTC()
	// 目录名用本地时间：用户在 Finder 里看到的就是自己那边的钟点，
	// 不用再对着 UTC 减八小时。
	baseID := now.Local().Format(backupTimeLayout)
	id := baseID
	var dir string
	for i := 0; ; i++ {
		if i > 0 {
			id = fmt.Sprintf("%s-%d", baseID, i)
		}
		dir = filepath.Join(root, id)
		if err := os.Mkdir(dir, 0700); err == nil {
			break
		} else if !os.IsExist(err) {
			return HarnessBackupView{}, err
		}
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	manifest := harnessBackupManifest{ID: id, HarnessID: harnessID, Label: label, CreatedAt: now}
	// 备份里的文件沿用原文件名：一眼认得出哪个是哪份配置。
	// 重名时才加序号（manifest.json 这个名字先占住）。
	used := map[string]bool{harnessBackupManifestName: true}
	for _, t := range targets {
		if !t.changed {
			continue
		}
		bf := harnessBackupFile{OriginalPath: t.path, Existed: t.existed, Mode: uint32(t.mode.Perm()), Size: int64(len(t.oldData))}
		if t.existed {
			bf.BackupName = backupFileName(filepath.Base(t.path), used)
			if err := os.WriteFile(filepath.Join(dir, bf.BackupName), t.oldData, 0600); err != nil {
				cleanup()
				return HarnessBackupView{}, err
			}
		}
		manifest.Files = append(manifest.Files, bf)
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		cleanup()
		return HarnessBackupView{}, err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(filepath.Join(dir, harnessBackupManifestName), raw, 0600); err != nil {
		cleanup()
		return HarnessBackupView{}, err
	}
	pruneHarnessBackups(root)
	return manifestView(manifest), nil
}

func pruneHarnessBackups(root string) {
	entries := backupDirTimes(root)
	if len(entries) <= harnessBackupKeep {
		return
	}
	// 按备份时间保留最新的 N 份：不能按目录名排序——
	// 新旧两种命名混在一起时，字符串顺序不等于时间顺序。
	sortBackupDirsByTime(entries)
	// 自动同步会频繁建备份（目录一变就写文件）：只按时间留最近 N 份的话，
	// 用户手动应用时留下的那份很快就被挤掉。
	// 所以先留手动备份，再用自动同步的补满剩下的名额。
	keep := make([]bool, len(entries))
	kept := 0
	for i := range entries {
		if kept >= harnessBackupKeep {
			break
		}
		if entries[i].label == autoSyncBackupLabel {
			continue
		}
		keep[i] = true
		kept++
	}
	for i := range entries {
		if kept >= harnessBackupKeep {
			break
		}
		if keep[i] {
			continue
		}
		keep[i] = true
		kept++
	}
	for i := range entries {
		if !keep[i] {
			_ = os.RemoveAll(filepath.Join(root, entries[i].name))
		}
	}
}

func manifestView(m harnessBackupManifest) HarnessBackupView {
	files := make([]HarnessBackupFileView, 0, len(m.Files))
	for _, f := range m.Files {
		files = append(files, HarnessBackupFileView{Path: f.OriginalPath, Existed: f.Existed, Size: f.Size})
	}
	return HarnessBackupView{ID: m.ID, Label: m.Label, CreatedAt: m.CreatedAt.Format(time.RFC3339), Files: files}
}

func (a *App) harnessBackups(harnessID string) []HarnessBackupView {
	// 旧命名的备份目录顺手换成新命名：迁移与列表在同一次调用里完成，
	// 返回给界面的已经是新 ID，不会出现「界面上有、磁盘上找不到」。
	migrateLegacyBackupLayout()
	root := harnessBackupRoot(harnessID)
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	type entry struct {
		view HarnessBackupView
		at   time.Time
	}
	views := make([]entry, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, e.Name(), harnessBackupManifestName))
		if err != nil {
			continue
		}
		var m harnessBackupManifest
		if json.Unmarshal(raw, &m) != nil || m.HarnessID != harnessID {
			continue
		}
		if m.ID == "" {
			m.ID = e.Name()
		}
		views = append(views, entry{view: manifestView(m), at: m.CreatedAt})
	}
	// 按解析出来的时间排序，不按字符串：新旧两种命名混排时字符串顺序 ≠ 时间顺序。
	sort.SliceStable(views, func(i, j int) bool {
		if !views[i].at.Equal(views[j].at) {
			return views[i].at.After(views[j].at)
		}
		return views[i].view.ID > views[j].view.ID
	})
	out := make([]HarnessBackupView, 0, len(views))
	for _, v := range views {
		out = append(out, v.view)
	}
	if len(out) > harnessBackupKeep {
		out = out[:harnessBackupKeep]
	}
	return out
}

// ApplyHarness 直接写入（或修改）对应 harness 的配置文件与导出文件，
// 修改前自动创建可一键还原的备份。
// harnessApplyMode 区分「用户点了应用并备份」和「后台自动同步」。
type harnessApplyMode struct {
	// PersistApplied：写完把这次结果记进「已应用」状态。
	PersistApplied bool
	// Explicit：用户点了「应用并备份」。
	// 只有这条路径会动用户配置里的全局上下文大小那一行——
	// 后台自动刷新不能悄悄改用户自己的设置。
	Explicit bool
}

func (a *App) ApplyHarness(id, exportPath, configPath string) (HarnessExportResult, error) {
	// 加锁段用闭包包起来并 defer 解锁：中途 panic 时锁也会释放，
	// 否则这个 App 会永久卡死。外部命令（dsh CLI）仍然留在锁外跑。
	res, profile, err := func() (HarnessExportResult, string, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		res, err := a.applyHarnessLocked(id, exportPath, configPath, "应用前自动备份", harnessApplyMode{PersistApplied: true, Explicit: true})
		profile := ""
		if st, ok := a.cfg.Desktop.HarnessApplied["dsh"]; ok {
			profile = dshProfileName(st.ConfigPath)
		}
		return res, profile, err
	}()
	if err != nil || id != "dsh" || !strings.HasPrefix(res.Message, "已应用") {
		return res, err
	}
	// 锁外跑外部命令：告诉用户这份配置什么时候生效。
	if note := dshEffectNote(profile); note != "" {
		res.Message += note
	}
	return res, nil
}

// harnessApplyPlan 是一次「导出并应用」算出来的写入计划。
// 计算与写入分开：预览用同一份计算结果，保证「预览到的」就是「会写下的」。
type harnessApplyPlan struct {
	exportPath string
	configPath string
	// configPaths 是这次要写入的全部配置文件（DSH 可以有多个 profile）。
	configPaths []string
	// targetLabels 是这些配置文件的显示名（profile 名），写进结果提示里。
	targetLabels []string
	exported     []byte
	targets      []harnessApplyTarget
	modelCount   int
	// contextOverrideRemoved：这次写入删掉了用户配置里的全局上下文大小。
	contextOverrideRemoved bool
	// skipped 是这次没能写的目标（如目录已不存在）：要如实告诉用户。
	skipped []string
	// credential 是这次要写进 DSH 凭据文件的那一条凭据（没有则为 nil）。
	credential *dshCredentialPlan
}

func (a *App) planHarnessApplyLocked(id, exportPath, configPath string, mode harnessApplyMode) (harnessApplyPlan, error) {
	ex, err := findHarnessExporter(id)
	if err != nil {
		return harnessApplyPlan{}, err
	}
	a.refreshRegistryAliasesLocked()
	models := a.reg.Models()
	if len(models) == 0 {
		return harnessApplyPlan{}, fmt.Errorf("没有已启用的模型可导出")
	}

	rawExport := strings.TrimSpace(exportPath)
	if rawExport == "" {
		// 空路径 = 接着上次应用的那条走：自动同步维护的也是那条路径，
		// 两边写去不同文件是最容易让人找不着北的情况。
		rawExport = a.harnessEffectiveExportPath(id, ex.defaultPath(a))
	}
	if rawExport == "" {
		return harnessApplyPlan{}, fmt.Errorf("导出路径为空")
	}
	resolvedExport, err := resolveHarnessExportPath(rawExport)
	if err != nil {
		return harnessApplyPlan{}, err
	}

	var targets []harnessApplyTarget
	var configTarget string
	var configPaths []string
	var targetLabels []string
	var exported []byte
	// skipped 是这次没能写的目标（如目录已不存在）：要如实告诉用户。
	var skipped []string
	// credential 是 DSH 那条要写进凭据文件的内容（其它 harness 没有）。
	var credential *dshCredentialPlan
	// contextOverrideRemoved：这次写入把用户配置里的全局上下文大小删掉了。
	contextOverrideRemoved := false
	switch id {
	case "codex":
		if sameCodexPath(resolvedExport, filepath.Join(codexHome(), "models.json")) {
			return harnessApplyPlan{}, fmt.Errorf("不会写入 Codex 原始 models.json；请使用独立模型目录文件")
		}
		// 导出文件不能整份覆盖 Codex / DSH 自己的文件。
		if err := a.checkHarnessExportPath(resolvedExport, false); err != nil {
			return harnessApplyPlan{}, err
		}
		rawConfig := strings.TrimSpace(configPath)
		if rawConfig == "" {
			if st, ok := a.cfg.Desktop.HarnessApplied[id]; ok && strings.TrimSpace(st.ConfigPath) != "" {
				rawConfig = st.ConfigPath
			} else {
				rawConfig = filepath.Join(codexHome(), "config.toml")
			}
		}
		configTarget, err = resolveHarnessExportPath(rawConfig)
		if err != nil {
			return harnessApplyPlan{}, fmt.Errorf("Harness 配置路径无效: %w", err)
		}
		if sameCodexPath(configTarget, resolvedExport) {
			return harnessApplyPlan{}, fmt.Errorf("模型目录与 Codex 配置文件不能是同一个路径")
		}
		if sameCodexPath(configTarget, filepath.Join(codexHome(), "models.json")) {
			return harnessApplyPlan{}, fmt.Errorf("不会修改 Codex 原始 models.json；请使用 config.toml")
		}
		// 配置路径不能落到另一个 harness 的文件上：
		// 把 TOML 写进 YAML profile、或把 YAML 写进 Codex 配置，都会把那份文件弄坏。
		if err := a.checkHarnessConfigPath("codex", configTarget); err != nil {
			return harnessApplyPlan{}, err
		}
		exported, err = renderCodexCatalog(models, resolvedExport, a.cfg)
		if err != nil {
			return harnessApplyPlan{}, err
		}
		configTargetState, err := readHarnessTarget(configTarget, nil, true, 0600)
		if err != nil {
			return harnessApplyPlan{}, err
		}
		managed, err := updateCodexConfigTOML(configTargetState.oldData, codexApplyOptions{
			CatalogPath:           resolvedExport,
			Model:                 codexModelToWrite(configTargetState.oldData, models),
			BaseURL:               displayHost(a.cfg.Listen) + "/v1",
			APIKey:                a.cfg.APIKey,
			RemoveContextOverride: mode.Explicit,
		})
		if err != nil {
			return harnessApplyPlan{}, err
		}
		// 有没有把那行全局上下文大小删掉：看写出去的内容里还有没有它。
		contextOverrideRemoved = parseCodexConfigTOML(configTargetState.oldData).ModelContextWindow > 0 &&
			parseCodexConfigTOML(managed).ModelContextWindow == 0
		configTargetState.newData = managed
		configTargetState.changed = !configTargetState.existed || !bytes.Equal(configTargetState.oldData, managed)
		configPaths = append(configPaths, configTarget)
		exportState, err := readHarnessTarget(resolvedExport, exported, true, 0644)
		if err != nil {
			return harnessApplyPlan{}, err
		}
		targets = []harnessApplyTarget{exportState, configTargetState}
	case "dsh":
		exported, err = renderDSHExport(models, a.cfg)
		if err != nil {
			return harnessApplyPlan{}, err
		}
		// 凭据：补丁里只引用 DSH 凭据存储里的一个名字，
		// 真正的密钥要落在 DSH 自己的凭据文件里——
		// DSH 取不到它就会拒绝整条路由（请求根本发不出去）。
		if dshExportUsesCredentialRef(exported) {
			cred := planDSHCredential(dshCredentialsPath(), dshCredentialRefName, strings.TrimSpace(a.cfg.APIKey))
			credential = &cred
		}
		// 写入目标：显式应用/预览用用户当前勾选的那批；
		// 自动同步只维护「上次实际应用过的那批」——
		// 用户只勾了还没应用时，后台不该悄悄改他没点的文件。
		targetPaths := a.dshApplyTargetsLocked(id, configPath, mode)
		for _, raw := range targetPaths {
			resolved, err := resolveHarnessExportPath(raw)
			if err != nil {
				return harnessApplyPlan{}, fmt.Errorf("Harness 配置路径无效: %w", err)
			}
			if err := a.checkHarnessConfigPath("dsh", resolved); err != nil {
				return harnessApplyPlan{}, err
			}
			// profile 目录没了就跳过并说明：不能凭空建出一个 profile 目录来。
			if info, statErr := os.Stat(filepath.Dir(resolved)); statErr != nil || !info.IsDir() {
				skipped = append(skipped, resolved+"（所在目录已不存在）")
				continue
			}
			state, err := readHarnessTarget(resolved, nil, true, harnessFileMode(id))
			if err != nil {
				return harnessApplyPlan{}, err
			}
			merged, err := mergeDSHManagedPatch(state.oldData, exported)
			if err != nil {
				return harnessApplyPlan{}, err
			}
			state.newData = merged
			state.changed = !state.existed || !bytes.Equal(state.oldData, merged)
			targets = append(targets, state)
			configPaths = append(configPaths, resolved)
			targetLabels = append(targetLabels, dshTargetLabel(resolved))
		}
		// 有目标却一个都没写成：目标全都不在了，要说清楚，不能装作成功。
		// 一个都没勾是另一回事：那就只写独立补丁文件。
		if len(targetPaths) > 0 && len(targets) == 0 {
			return harnessApplyPlan{}, fmt.Errorf("要写入的 DSH 应用都不在了：%s", strings.Join(skipped, "；"))
		}
		// 导出路径与任何一个目标相同：那个目标已经是「合并托管块」的结果，
		// 不能再整份覆盖它（会冲掉用户自己写的补丁），也不能再多写一份。
		mergeInPlace := pathInList(configPaths, resolvedExport)
		if err := a.checkHarnessExportPath(resolvedExport, mergeInPlace); err != nil {
			return harnessApplyPlan{}, err
		}
		if !mergeInPlace {
			exportState, err := readHarnessTarget(resolvedExport, exported, true, harnessFileMode(id))
			if err != nil {
				return harnessApplyPlan{}, err
			}
			targets = append([]harnessApplyTarget{exportState}, targets...)
		}
	default:
		return harnessApplyPlan{}, fmt.Errorf("Harness %q 暂不支持直接应用", id)
	}
	if len(configPaths) > 0 {
		configTarget = configPaths[0]
	}
	return harnessApplyPlan{
		exportPath: resolvedExport, configPath: configTarget, configPaths: configPaths,
		targetLabels: targetLabels, exported: exported,
		targets: targets, modelCount: len(models), contextOverrideRemoved: contextOverrideRemoved,
		skipped: skipped, credential: credential,
	}, nil
}

// dshApplyTargetsLocked 决定这次要写入哪些 DSH 目标文件。
//
// 显式应用/预览用用户当前勾选的那批；自动同步只维护上次实际应用过的那批——
// 用户只勾了还没应用时，后台不该悄悄改他没点的文件。
func (a *App) dshApplyTargetsLocked(id, configPath string, mode harnessApplyMode) []string {
	// 自动同步（以及其它非显式写入）：一律维护「上次实际应用过的那批」。
	// 这条要排在「调用方点名路径」之前——同步传的就是记录里的第一个路径，
	// 让它生效的话，多 profile 应用过之后其余 profile 会悄悄不再被同步。
	if !mode.Explicit {
		if st, ok := a.cfg.Desktop.HarnessApplied[id]; ok {
			if paths := appliedHarnessConfigPaths(st); len(paths) > 0 {
				return paths
			}
		}
		return nil
	}
	// 调用方明确点名了路径：就按它来（接口的旧用法，界面上的勾选才是主路）。
	if p := strings.TrimSpace(configPath); p != "" {
		return []string{p}
	}
	// 显式勾选（哪怕一个都没勾）就是用户的意思。
	if sel, ok := a.cfg.Desktop.HarnessTargets[id]; ok {
		return append([]string(nil), sel...)
	}
	// 从没勾过：沿用上次应用过的那批，再没有就用默认 profile——
	// 与界面上显示的勾选状态是同一套算法（harnessSelectedTargets）。
	return a.harnessSelectedTargets(id)
}

// dshTargetLabel 给一个写入目标取显示名：标准 profile 用 app 名，其余用路径。
func dshTargetLabel(path string) string {
	if name := dshProfileName(path); name != "" {
		return dshProfileDisplayName(name)
	}
	return path
}

func (a *App) applyHarnessLocked(id, exportPath, configPath, backupLabel string, mode harnessApplyMode) (HarnessExportResult, error) {
	ex, err := findHarnessExporter(id)
	if err != nil {
		return HarnessExportResult{}, err
	}
	plan, err := a.planHarnessApplyLocked(id, exportPath, configPath, mode)
	if err != nil {
		return HarnessExportResult{}, err
	}
	resolvedExport := plan.exportPath
	exported := plan.exported
	targets := plan.targets

	result := HarnessExportResult{
		ID: id, Name: ex.name, Path: resolvedExport,
		ModelCount: plan.modelCount, Bytes: len(exported), Applied: true,
	}
	anyChanged := false
	changedFiles := make([]string, 0, len(targets))
	for _, t := range targets {
		if t.changed {
			anyChanged = true
		}
		changedFiles = append(changedFiles, t.path)
	}

	// 凭据先写：补丁引用的是 DSH 凭据存储里的一个名字，
	// 密钥没落进去的话，DSH 会拒绝这条路由（请求根本发不出去）。
	credNote := ""
	if plan.credential != nil {
		if plan.credential.Err != nil {
			// 形状不认识：不动那个文件，把原因说清楚。
			credNote = "没能把凭据写进 DSH 的凭据文件（" + plan.credential.Err.Error() + "）"
		} else {
			// 值已经对上了也要走这一遍：凭据文件的权限同样要收紧
			//（DSH 发现它对别人可读会拒绝启动）。
			credNote = a.ensureHarnessCredential(plan.exported)
		}
	}

	if !anyChanged {
		result.Message = "配置已是最新，未修改文件"
		if credNote != "" {
			result.Message += "。" + credNote
		}
		result.Files = changedFiles
		if mode.PersistApplied {
			if err := a.setHarnessAppliedLocked(id, resolvedExport, plan.configPaths); err != nil {
				return HarnessExportResult{}, err
			}
		} else {
			// 文件本来就与当前内容一致：记下指纹，别再被说成过期。
			a.noteHarnessAppliedSigLocked(id)
		}
		a.updateCodexCatalogStatusLocked(id, plan.modelCount, nil)
		// 文件已经跟上了当前设置：之前记下的同步失败原因不再成立。
		a.clearHarnessSyncErr(id)
		return result, nil
	}

	backup, err := createHarnessBackup(id, backupLabel, targets)
	if err != nil {
		return HarnessExportResult{}, fmt.Errorf("创建备份失败: %w", err)
	}
	written := 0
	for _, t := range targets {
		if err := writeHarnessTarget(t); err != nil {
			rollbackHarnessTargets(targets, written)
			return HarnessExportResult{}, fmt.Errorf("写入 %s 失败: %w", t.path, err)
		}
		written++
	}
	if mode.PersistApplied {
		if err := a.setHarnessAppliedLocked(id, resolvedExport, plan.configPaths); err != nil {
			for i := len(targets) - 1; i >= 0; i-- {
				t := targets[i]
				if !t.changed {
					continue
				}
				if t.existed {
					_ = replaceFile(t.path, t.oldData, t.mode)
				} else {
					_ = os.Remove(t.path)
				}
			}
			return HarnessExportResult{}, fmt.Errorf("保存应用设置失败: %w", err)
		}
	} else {
		// 同步写入：文件已经跟上了当前设置，指纹也要跟着更新。
		a.noteHarnessAppliedSigLocked(id)
	}
	a.updateCodexCatalogStatusLocked(id, plan.modelCount, nil)
	// 文件已经跟上了当前设置：之前记下的同步失败原因不再成立。
	a.clearHarnessSyncErr(id)
	result.BackupID = backup.ID
	result.Files = changedFiles
	result.Message = "已应用到 " + ex.name + "，修改前状态已备份（备份 " + backup.ID + "）"
	if credNote != "" {
		result.Message += "。" + credNote
	}
	if len(plan.targetLabels) > 0 {
		result.Message += "。已写入：" + strings.Join(plan.targetLabels, "、")
	} else if id == "dsh" {
		result.Message += "。没有勾选任何 DSH 应用：只写了独立导出文件"
	}
	if len(plan.skipped) > 0 {
		result.Message += "。跳过（目标已不存在）：" + strings.Join(plan.skipped, "、")
	}
	if plan.contextOverrideRemoved {
		result.Message += "。另外移除了 Codex 配置里的全局上下文大小设置，导出里为每个模型选的档位现在会生效"
	}
	return result, nil
}

func (a *App) setHarnessAppliedLocked(id, exportPath string, configPaths []string) error {
	if a.cfg.Desktop.HarnessApplied == nil {
		a.cfg.Desktop.HarnessApplied = map[string]config.HarnessApplyConfig{}
	}
	next := config.HarnessApplyConfig{
		ExportPath: exportPath,
		Sig:        a.harnessContentSigLocked(id),
	}
	next.ConfigPaths = append([]string(nil), configPaths...)
	if len(next.ConfigPaths) > 0 {
		// ConfigPath 保留第一项：老代码与旧记录都按它读。
		next.ConfigPath = next.ConfigPaths[0]
	}
	cur, ok := a.cfg.Desktop.HarnessApplied[id]
	// 刚应用过就把自动同步打开：用户主动应用了，就是希望它一直保持最新。
	// 用户显式关过的不动：那是他自己的意愿，不能被一次「应用」顶回来。
	autoSyncChanged := false
	if _, explicit := a.cfg.Desktop.HarnessAutoSync[id]; !explicit {
		if a.cfg.Desktop.HarnessAutoSync == nil {
			a.cfg.Desktop.HarnessAutoSync = map[string]bool{}
		}
		if !a.cfg.Desktop.HarnessAutoSync[id] {
			a.cfg.Desktop.HarnessAutoSync[id] = true
			autoSyncChanged = true
		}
	}
	if ok && sameHarnessApplyConfig(cur, next) && !autoSyncChanged {
		return nil
	}
	a.cfg.Desktop.HarnessApplied[id] = next
	return a.saveLocked()
}

// sameHarnessApplyConfig 比较两条应用记录。
// 记录里有切片，不能直接用 == 比较。
func sameHarnessApplyConfig(a, b config.HarnessApplyConfig) bool {
	if a.ExportPath != b.ExportPath || a.ConfigPath != b.ConfigPath || a.Sig != b.Sig {
		return false
	}
	if len(a.ConfigPaths) != len(b.ConfigPaths) {
		return false
	}
	for i := range a.ConfigPaths {
		if a.ConfigPaths[i] != b.ConfigPaths[i] {
			return false
		}
	}
	return true
}

// noteHarnessAppliedSigLocked 在同步写入后记下当时的指纹。
// 自动同步改写了文件，已应用的配置就重新跟上了当前设置，
// 界面不该再把它说成过期。
// 记不下来时不影响结果：最坏只是多提示一次「需重新应用」。
func (a *App) noteHarnessAppliedSigLocked(id string) {
	cur, ok := a.cfg.Desktop.HarnessApplied[id]
	if !ok {
		return
	}
	next := cur
	next.Sig = a.harnessContentSigLocked(id)
	if sameHarnessApplyConfig(next, cur) {
		return
	}
	a.cfg.Desktop.HarnessApplied[id] = next
	_ = a.saveLocked()
}

func (a *App) updateCodexCatalogStatusLocked(id string, count int, err error) {
	if id != "codex" {
		return
	}
	if err != nil {
		a.codexCatalogErr = err.Error()
		return
	}
	a.codexCatalogCount = count
	a.codexCatalogErr = ""
}

// RestoreHarnessBackup 将 harness 相关文件还原到指定备份对应的状态。
// 还原前会先备份当前状态，因此还原操作本身也可撤销。
func (a *App) RestoreHarnessBackup(id, backupID string) (HarnessExportResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ex, err := findHarnessExporter(id)
	if err != nil {
		return HarnessExportResult{}, err
	}
	backupID = strings.TrimSpace(backupID)
	if backupID == "" || filepath.Base(backupID) != backupID {
		return HarnessExportResult{}, fmt.Errorf("无效的备份 ID")
	}
	root := harnessBackupRoot(id)
	dir := filepath.Join(root, backupID)
	raw, err := os.ReadFile(filepath.Join(dir, harnessBackupManifestName))
	if err != nil {
		// 目录名对不上（备份改过名）：按清单里的 ID 再找一遍，
		// 免得界面手里拿着的旧 ID 直接失效。
		if found, ok := findBackupDirByID(root, backupID); ok {
			dir = found
			raw, err = os.ReadFile(filepath.Join(dir, harnessBackupManifestName))
		}
	}
	if err != nil {
		return HarnessExportResult{}, fmt.Errorf("读取备份失败: %w", err)
	}
	var manifest harnessBackupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return HarnessExportResult{}, fmt.Errorf("解析备份清单失败: %w", err)
	}
	if manifest.HarnessID != id {
		return HarnessExportResult{}, fmt.Errorf("备份 %s 不属于 %s", backupID, id)
	}
	if len(manifest.Files) == 0 {
		return HarnessExportResult{}, fmt.Errorf("备份中不包含任何文件")
	}

	targets := make([]harnessApplyTarget, 0, len(manifest.Files))
	for _, f := range manifest.Files {
		if !filepath.IsAbs(f.OriginalPath) {
			return HarnessExportResult{}, fmt.Errorf("备份清单包含无效路径: %s", f.OriginalPath)
		}
		var data []byte
		if f.Existed {
			data, err = os.ReadFile(filepath.Join(dir, f.BackupName))
			if err != nil {
				return HarnessExportResult{}, fmt.Errorf("读取备份文件失败: %w", err)
			}
		}
		mode := os.FileMode(f.Mode)
		if mode == 0 {
			mode = 0644
		}
		t, err := readHarnessTarget(f.OriginalPath, data, f.Existed, mode)
		if err != nil {
			return HarnessExportResult{}, err
		}
		targets = append(targets, t)
	}

	anyChanged := false
	for _, t := range targets {
		if t.changed {
			anyChanged = true
			break
		}
	}
	result := HarnessExportResult{ID: id, Name: ex.name, ModelCount: len(a.reg.Models()), Applied: false}
	files := make([]string, 0, len(targets))
	for _, t := range targets {
		files = append(files, t.path)
	}
	result.Files = files
	if !anyChanged {
		result.Message = "当前文件已与该备份一致，无需还原"
		return result, nil
	}
	pre, err := createHarnessBackup(id, "还原前自动备份", targets)
	if err != nil {
		return HarnessExportResult{}, fmt.Errorf("创建还原前备份失败: %w", err)
	}
	written := 0
	for _, t := range targets {
		if err := writeHarnessTarget(t); err != nil {
			rollbackHarnessTargets(targets, written)
			return HarnessExportResult{}, fmt.Errorf("还原 %s 失败: %w", t.path, err)
		}
		written++
	}
	if a.cfg.Desktop.HarnessApplied != nil {
		if _, ok := a.cfg.Desktop.HarnessApplied[id]; ok {
			delete(a.cfg.Desktop.HarnessApplied, id)
			if err := a.saveLocked(); err != nil {
				for i := len(targets) - 1; i >= 0; i-- {
					t := targets[i]
					if !t.changed {
						continue
					}
					if t.existed {
						_ = replaceFile(t.path, t.oldData, t.mode)
					} else {
						_ = os.Remove(t.path)
					}
				}
				return HarnessExportResult{}, fmt.Errorf("保存还原状态失败: %w", err)
			}
		}
	}
	if id == "codex" {
		a.codexCatalogErr = ""
		a.codexCatalogCount = 0
		for _, f := range manifest.Files {
			if f.Existed && strings.HasSuffix(strings.ToLower(f.OriginalPath), ".json") {
				a.codexCatalogCount = len(a.reg.Models())
				break
			}
		}
	}
	result.BackupID = pre.ID
	result.Message = "已还原到备份 " + backupID + "（还原前状态已备份为 " + pre.ID + "）"
	return result, nil
}

// refreshRegistryAliasesLocked 只刷新内存中的展示别名，不触发目录写入或 harness 自动同步，
// 避免在 apply/export 过程中递归调用或绕过备份直接改写目标文件。
func (a *App) refreshRegistryAliasesLocked() {
	a.reg.SetAliases(a.cfg.Aliases)
	a.reg.SetDisplayAliases(a.cfg.ModelDisplayNames)
}
