package desktopapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/providers"
)

const (
	harnessBackupKeep           = 20
	harnessBackupManifestName   = "manifest.json"
	dshManagedPatchStart        = "# >>> provider-gateway managed patch >>>"
	dshManagedPatchEnd          = "# <<< provider-gateway managed patch <<<"
	codexManagedProviderID      = "provider-gateway"
	codexManagedProviderName    = "Provider Gateway"
	codexManagedReasoningLevels = `["low", "medium", "high", "xhigh", "max", "ultra", "persistent"]`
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

type codexApplyOptions struct {
	CatalogPath string
	Model       string
	BaseURL     string
	APIKey      string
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

func harnessBackupRoot(harnessID string) string {
	return filepath.Join(providers.StateDir(), "harness-backups", harnessID)
}

func sanitizeBackupFileName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "file"
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "file"
	}
	return b.String()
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
		return nil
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
	baseID := now.Format("20060102-150405.000000000")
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
	for i, t := range targets {
		if !t.changed {
			continue
		}
		bf := harnessBackupFile{OriginalPath: t.path, Existed: t.existed, Mode: uint32(t.mode.Perm()), Size: int64(len(t.oldData))}
		if t.existed {
			bf.BackupName = fmt.Sprintf("%d-%s", i, sanitizeBackupFileName(filepath.Base(t.path)))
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
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	if len(names) <= harnessBackupKeep {
		return
	}
	sort.Strings(names)
	for _, name := range names[:len(names)-harnessBackupKeep] {
		_ = os.RemoveAll(filepath.Join(root, name))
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
	root := harnessBackupRoot(harnessID)
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	views := make([]HarnessBackupView, 0, len(entries))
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
		views = append(views, manifestView(m))
	}
	sort.SliceStable(views, func(i, j int) bool {
		if views[i].CreatedAt != views[j].CreatedAt {
			return views[i].CreatedAt > views[j].CreatedAt
		}
		return views[i].ID > views[j].ID
	})
	if len(views) > harnessBackupKeep {
		views = views[:harnessBackupKeep]
	}
	return views
}

// ApplyHarness 直接写入（或修改）对应 harness 的配置文件与导出文件，
// 修改前自动创建可一键还原的备份。
func (a *App) ApplyHarness(id, exportPath, configPath string) (HarnessExportResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.applyHarnessLocked(id, exportPath, configPath, "应用前自动备份", true)
}

func (a *App) applyHarnessLocked(id, exportPath, configPath, backupLabel string, persistApplied bool) (HarnessExportResult, error) {
	ex, err := findHarnessExporter(id)
	if err != nil {
		return HarnessExportResult{}, err
	}
	a.refreshRegistryAliasesLocked()
	models := a.reg.Models()
	if len(models) == 0 {
		return HarnessExportResult{}, fmt.Errorf("没有已启用的模型可导出")
	}

	rawExport := strings.TrimSpace(exportPath)
	if rawExport == "" {
		rawExport = ex.defaultPath(a)
	}
	if rawExport == "" {
		return HarnessExportResult{}, fmt.Errorf("导出路径为空")
	}
	resolvedExport, err := resolveHarnessExportPath(rawExport)
	if err != nil {
		return HarnessExportResult{}, err
	}

	var targets []harnessApplyTarget
	var configTarget string
	var exported []byte
	switch id {
	case "codex":
		if sameCodexPath(resolvedExport, filepath.Join(codexHome(), "models.json")) {
			return HarnessExportResult{}, fmt.Errorf("不会写入 Codex 原始 models.json；请使用独立模型目录文件")
		}
		rawConfig := strings.TrimSpace(configPath)
		if rawConfig == "" {
			rawConfig = filepath.Join(codexHome(), "config.toml")
		}
		configTarget, err = resolveHarnessExportPath(rawConfig)
		if err != nil {
			return HarnessExportResult{}, fmt.Errorf("Harness 配置路径无效: %w", err)
		}
		if sameCodexPath(configTarget, resolvedExport) {
			return HarnessExportResult{}, fmt.Errorf("模型目录与 Codex 配置文件不能是同一个路径")
		}
		if sameCodexPath(configTarget, filepath.Join(codexHome(), "models.json")) {
			return HarnessExportResult{}, fmt.Errorf("不会修改 Codex 原始 models.json；请使用 config.toml")
		}
		exported, err = renderCodexCatalog(models, resolvedExport)
		if err != nil {
			return HarnessExportResult{}, err
		}
		configTargetState, err := readHarnessTarget(configTarget, nil, true, 0600)
		if err != nil {
			return HarnessExportResult{}, err
		}
		firstModel := ""
		if len(models) > 0 {
			firstModel = models[0].PublicID()
		}
		managed, err := updateCodexConfigTOML(configTargetState.oldData, codexApplyOptions{
			CatalogPath: resolvedExport,
			Model:       firstModel,
			BaseURL:     displayHost(a.cfg.Listen) + "/v1",
			APIKey:      a.cfg.APIKey,
		})
		if err != nil {
			return HarnessExportResult{}, err
		}
		configTargetState.newData = managed
		configTargetState.changed = !configTargetState.existed || !bytes.Equal(configTargetState.oldData, managed)
		exportState, err := readHarnessTarget(resolvedExport, exported, true, 0644)
		if err != nil {
			return HarnessExportResult{}, err
		}
		targets = []harnessApplyTarget{exportState, configTargetState}
	case "dsh":
		rawConfig := strings.TrimSpace(configPath)
		if rawConfig == "" {
			rawConfig = dshDefaultConfigPath()
		}
		if rawConfig == "" {
			return HarnessExportResult{}, fmt.Errorf("未找到 DSH 配置文件路径")
		}
		configTarget, err = resolveHarnessExportPath(rawConfig)
		if err != nil {
			return HarnessExportResult{}, fmt.Errorf("Harness 配置路径无效: %w", err)
		}
		exported, err = renderDSHExport(models, a.cfg)
		if err != nil {
			return HarnessExportResult{}, err
		}
		if sameCodexPath(configTarget, resolvedExport) {
			state, err := readHarnessTarget(configTarget, nil, true, 0644)
			if err != nil {
				return HarnessExportResult{}, err
			}
			merged, err := mergeDSHManagedPatch(state.oldData, exported)
			if err != nil {
				return HarnessExportResult{}, err
			}
			state.newData = merged
			state.changed = !state.existed || !bytes.Equal(state.oldData, merged)
			targets = []harnessApplyTarget{state}
		} else {
			configState, err := readHarnessTarget(configTarget, nil, true, 0644)
			if err != nil {
				return HarnessExportResult{}, err
			}
			merged, err := mergeDSHManagedPatch(configState.oldData, exported)
			if err != nil {
				return HarnessExportResult{}, err
			}
			configState.newData = merged
			configState.changed = !configState.existed || !bytes.Equal(configState.oldData, merged)
			exportState, err := readHarnessTarget(resolvedExport, exported, true, 0644)
			if err != nil {
				return HarnessExportResult{}, err
			}
			targets = []harnessApplyTarget{exportState, configState}
		}
	default:
		return HarnessExportResult{}, fmt.Errorf("Harness %q 暂不支持直接应用", id)
	}

	result := HarnessExportResult{
		ID: id, Name: ex.name, Path: resolvedExport,
		ModelCount: len(models), Bytes: len(exported), Applied: true,
	}
	anyChanged := false
	changedFiles := make([]string, 0, len(targets))
	for _, t := range targets {
		if t.changed {
			anyChanged = true
		}
		changedFiles = append(changedFiles, t.path)
	}

	if !anyChanged {
		result.Message = "配置已是最新，未修改文件"
		result.Files = changedFiles
		if persistApplied {
			if err := a.setHarnessAppliedLocked(id, resolvedExport, configTarget); err != nil {
				return HarnessExportResult{}, err
			}
		}
		a.updateCodexCatalogStatusLocked(id, len(models), nil)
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
	if persistApplied {
		if err := a.setHarnessAppliedLocked(id, resolvedExport, configTarget); err != nil {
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
	}
	a.updateCodexCatalogStatusLocked(id, len(models), nil)
	result.BackupID = backup.ID
	result.Files = changedFiles
	result.Message = "已应用到 " + ex.name + "，修改前状态已备份（备份 " + backup.ID + "）"
	return result, nil
}

func (a *App) setHarnessAppliedLocked(id, exportPath, configPath string) error {
	if a.cfg.Desktop.HarnessApplied == nil {
		a.cfg.Desktop.HarnessApplied = map[string]config.HarnessApplyConfig{}
	}
	next := config.HarnessApplyConfig{ExportPath: exportPath, ConfigPath: configPath}
	if cur, ok := a.cfg.Desktop.HarnessApplied[id]; ok && cur == next {
		return nil
	}
	a.cfg.Desktop.HarnessApplied[id] = next
	return a.saveLocked()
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
	dir := filepath.Join(harnessBackupRoot(id), backupID)
	raw, err := os.ReadFile(filepath.Join(dir, harnessBackupManifestName))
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

func dshDefaultConfigPath() string {
	home := dshHome()
	if home == "" {
		return ""
	}
	preferred := []string{
		filepath.Join(home, "profiles", "web", "cordis.patch.yml"),
		filepath.Join(home, "profiles", "desktop", "cordis.patch.yml"),
	}
	for _, p := range preferred {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	entries, err := os.ReadDir(filepath.Join(home, "profiles"))
	if err == nil {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			p := filepath.Join(home, "profiles", name, "cordis.patch.yml")
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return preferred[0]
}

func mergeDSHManagedPatch(current, patchData []byte) ([]byte, error) {
	crlf := bytes.Contains(current, []byte("\r\n"))
	text := strings.ReplaceAll(string(current), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	startIdx, endIdx := -1, -1
	for i, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if trimmed == dshManagedPatchStart {
			startIdx = i
		} else if trimmed == dshManagedPatchEnd {
			endIdx = i
		}
	}
	if (startIdx >= 0) != (endIdx >= 0) {
		return nil, fmt.Errorf("目标文件中的 provider-gateway 托管标记不完整，已中止修改")
	}
	if startIdx >= 0 {
		if endIdx < startIdx {
			return nil, fmt.Errorf("目标文件中的 provider-gateway 托管标记顺序异常，已中止修改")
		}
		lines = append(lines[:startIdx], lines[endIdx+1:]...)
	}
	remaining := strings.TrimSpace(strings.Join(lines, "\n"))
	block := dshManagedPatchStart + "\n" + strings.TrimRight(string(patchData), "\n") + "\n" + dshManagedPatchEnd
	bodyLines := make([]string, 0)
	for _, ln := range strings.Split(remaining, "\n") {
		trimmed := strings.TrimSpace(ln)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		bodyLines = append(bodyLines, trimmed)
	}
	var out string
	switch {
	case len(bodyLines) == 0:
		out = block + "\n"
	case len(bodyLines) == 1 && bodyLines[0] == "[]":
		out = block + "\n"
	case strings.HasPrefix(bodyLines[0], "- "):
		out = remaining + "\n\n" + block + "\n"
	default:
		return nil, fmt.Errorf("目标文件不是顶层 YAML 列表（cordis.patch.yml），已中止修改")
	}
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return []byte(out), nil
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

	setTopLevelKey := func(key, rendered string) {
		firstSection := len(lines)
		for i, ln := range lines {
			if isTOMLSectionHeader(ln) {
				firstSection = i
				break
			}
		}
		for i := 0; i < firstSection; i++ {
			if tomlLineKey(lines[i]) == key {
				lines[i] = key + " = " + rendered
				return
			}
		}
		insertAt := firstSection
		for insertAt > 0 && strings.TrimSpace(lines[insertAt-1]) == "" {
			insertAt--
		}
		lines = insertStringAt(lines, insertAt, key+" = "+rendered)
	}

	setTopLevelKey("model_provider", strconv.Quote(codexManagedProviderID))
	setTopLevelKey("model_catalog_json", codexTOMLPath(opts.CatalogPath))
	if strings.TrimSpace(opts.Model) != "" {
		setTopLevelKey("model", strconv.Quote(opts.Model))
	}

	providerBlock := []string{
		"[model_providers." + codexManagedProviderID + "]",
		"name = " + strconv.Quote(codexManagedProviderName),
		"base_url = " + strconv.Quote(opts.BaseURL),
		`wire_api = "responses"`,
	}
	if opts.APIKey != "" {
		providerBlock = append(providerBlock, `http_headers = { Authorization = `+strconv.Quote("Bearer "+opts.APIKey)+` }`)
	}
	lines = replaceTOMLLinesSection(lines, "[model_providers."+codexManagedProviderID+"]", providerBlock)

	// 若已有 [desktop] 且未自定义 enabled-reasoning-efforts，补充常用推理档位；不覆盖用户已有设置。
	desktopHeaderIdx := -1
	for i, ln := range lines {
		if strings.TrimSpace(ln) == "[desktop]" {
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
			if tomlLineKey(lines[i]) == "enabled-reasoning-efforts" {
				found = true
				break
			}
		}
		if !found {
			lines = insertStringAt(lines, desktopHeaderIdx+1, reasoningLine)
		}
	} else {
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, "[desktop]", reasoningLine)
	}

	out := strings.Join(lines, "\n") + "\n"
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return []byte(out), nil
}

func isTOMLSectionHeader(line string) bool {
	t := strings.TrimSpace(line)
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
	for i, ln := range lines {
		if strings.TrimSpace(ln) != header {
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
	out := append([]string(nil), lines...)
	if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
		out = append(out, "")
	}
	return append(out, block...)
}

// refreshRegistryAliasesLocked 只刷新内存中的展示别名，不触发目录写入或 harness 自动同步，
// 避免在 apply/export 过程中递归调用或绕过备份直接改写目标文件。
func (a *App) refreshRegistryAliasesLocked() {
	a.reg.SetAliases(a.cfg.Aliases)
	a.reg.SetDisplayAliases(a.cfg.ModelDisplayNames)
}
