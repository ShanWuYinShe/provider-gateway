package desktopapp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// HarnessPreviewFile 是预览里的一个文件：会写成什么、与磁盘现状差在哪。
type HarnessPreviewFile struct {
	Path string `json:"path"`
	// Role 区分文件性质：
	//   export —— 整份由本应用生成（Codex 模型目录、DSH 独立补丁）
	//   config —— 用户自己的配置文件，我们只改其中一部分
	Role string `json:"role"`
	// Existed：磁盘上现在有没有这个文件。
	Existed bool `json:"existed"`
	// Changed：写入后与磁盘现状是否有差异。
	Changed bool `json:"changed"`
	// Bytes：写入后的大小。
	Bytes int `json:"bytes"`
	// BlockRemoved / BlockAdded：带托管标记的文件里，我们替换掉的那一块与新的那一块。
	// 整块展示比逐行更有用：里面是整份模型清单，逐行看只是噪音。
	BlockRemoved string `json:"blockRemoved,omitempty"`
	BlockAdded   string `json:"blockAdded,omitempty"`
	// Added / Removed：托管块以外会被增删的行（只改几行的文件用得上）。
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
	// Truncated：差异行数过多，已截断。
	Truncated bool `json:"truncated,omitempty"`
	// Note 是一句说明：这个文件会怎么被改。
	// 凭据文件不列行级差异（那会把密钥摊开），只说改哪一条。
	Note string `json:"note,omitempty"`
}

// HarnessPreview 是一次导出/应用会写什么的预览。
type HarnessPreview struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Sig 是导出内容的指纹：模型表、网关地址或密钥一变它就变。
	// 前端拿它和导出视图里的同名指纹比对，判断这份预览是否已过期。
	Sig   string               `json:"sig"`
	Files []HarnessPreviewFile `json:"files"`
}

// previewMaxChangedLines 预览里最多列出的差异行数，超出就截断并说明。
const previewMaxChangedLines = 200

// PreviewHarness 预览这次导出/应用会写哪些文件、改动在哪。
// 只算不写：用的是和真正应用完全相同的计算路径，所以预览到的就是会写下的。
// exportPath / configPath 与 ApplyHarness 同义：空串才回落已应用记录与默认路径。
func (a *App) PreviewHarness(id, exportPath, configPath string) (HarnessPreview, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ex, err := findHarnessExporter(id)
	if err != nil {
		return HarnessPreview{}, err
	}
	if st, ok := a.cfg.Desktop.HarnessApplied[id]; ok {
		if strings.TrimSpace(exportPath) == "" {
			exportPath = st.ExportPath
		}
		// 有可选目标（DSH 的 profile 列表）时，配置路径由「当前勾选」决定，
		// 不能用已应用记录里的那一个补：预览必须与真正会写入的那一批同源。
		if ex.targets == nil && strings.TrimSpace(configPath) == "" {
			configPath = st.ConfigPath
		}
	}
	// 预览的是「点应用并备份会写什么」：与显式应用走同一套计算，
	// 模式也一样（Explicit），预览里看到的差异就是真会发生的差异。
	plan, err := a.planHarnessApplyLocked(id, exportPath, configPath, harnessApplyMode{Explicit: true})
	if err != nil {
		return HarnessPreview{}, err
	}
	// 展示别名按配置刷新：指纹里的展示名必须是「真正会写下的名字」。
	a.refreshRegistryAliasesLocked()
	out := HarnessPreview{ID: id, Name: ex.name, Sig: a.harnessContentSigLocked(id), Files: make([]HarnessPreviewFile, 0, len(plan.targets))}
	// 预览里不出现网关密钥：DSH 补丁与 Codex 配置里都带着它。
	gatewayKey := a.cfg.APIKey
	for _, t := range plan.targets {
		f := HarnessPreviewFile{
			Path:    t.path,
			Role:    "config",
			Existed: t.existed,
			Changed: t.changed,
			Bytes:   len(t.newData),
		}
		// 整份由我们生成的导出文件不用列差异：内容完全由本应用按当前配置生成。
		if sameCodexPath(t.path, plan.exportPath) && !pathInList(plan.configPaths, t.path) {
			f.Role = "export"
			out.Files = append(out.Files, f)
			continue
		}
		// 带托管标记的文件：整块展示，别把上百行模型清单摊成行级噪音。
		oldBlock, oldHasBlock := previewManagedBlock(t.oldData)
		newBlock, newHasBlock := previewManagedBlock(t.newData)
		if oldHasBlock || newHasBlock {
			f.BlockRemoved = oldBlock
			f.BlockAdded = newBlock
			added, removed := previewLineChanges(previewStripBlock(t.oldData), previewStripBlock(t.newData))
			// 空行不算改动：托管块前后各留一个空行是排版，不是内容变化。
			f.Added, f.Removed = previewDropBlank(added), previewDropBlank(removed)
			f.BlockRemoved = maskGatewayKey(f.BlockRemoved, gatewayKey)
			f.BlockAdded = maskGatewayKey(f.BlockAdded, gatewayKey)
			f.Added = previewMaskKeyLines(f.Added, gatewayKey)
			f.Removed = previewMaskKeyLines(f.Removed, gatewayKey)
			out.Files = append(out.Files, f)
			continue
		}
		added, removed := previewLineChanges(t.oldData, t.newData)
		if len(added) > previewMaxChangedLines {
			added = added[:previewMaxChangedLines]
			f.Truncated = true
		}
		if len(removed) > previewMaxChangedLines {
			removed = removed[:previewMaxChangedLines]
			f.Truncated = true
		}
		f.Added = previewMaskKeyLines(added, gatewayKey)
		f.Removed = previewMaskKeyLines(removed, gatewayKey)
		out.Files = append(out.Files, f)
	}
	// 凭据文件：补丁里引用的是 DSH 凭据存储里的名字，
	// 密钥要落在 DSH 自己的凭据文件里——这个文件也要在预览里说清楚。
	if plan.credential != nil {
		f := HarnessPreviewFile{
			Path:    plan.credential.Path,
			Role:    "credential",
			Existed: plan.credential.Existed,
			Changed: plan.credential.Changed,
		}
		switch {
		case plan.credential.Err != nil:
			f.Note = "没能写进这个凭据文件：" + plan.credential.Err.Error()
		case plan.credential.Changed:
			f.Note = "只改 " + plan.credential.Name + " 这一条凭据（密钥不显示）"
		default:
			f.Note = "凭据 " + plan.credential.Name + " 已经是当前密钥，不用改"
		}
		out.Files = append(out.Files, f)
	}
	return out, nil
}

// harnessSigVersion 是指纹的版本号。
// 指纹算法改了以后，旧记录里的指纹不认识：按「不知道」处理，不提示过期，
// 也不悄悄回填。
const harnessSigVersion = "v2:"

// harnessContentSigLocked 算出导出内容的指纹：界面用它判断预览是否已过期。
// 指纹只覆盖真正会写进文件的东西——导出器算出来的模型行（含用户为每个模型
// 选定的上下文窗口、展示名、推理档位）、网关地址与密钥。
// 注意用 rows 而不是注册表原始字段：选定的上下文窗口存在配置里，
// 直接哈希注册表会漏掉用户改档位这件事。
// 文件本身的内容不进指纹：外部改过目标文件时预览会过期这一点，
// 由界面上的说明文字讲清楚，不靠指纹。
// 调用方必须先刷新展示别名（refreshRegistryAliasesLocked）：
// 指纹算的是导出行里的展示名，别名没刷新就会算出旧名字的指纹。
func (a *App) harnessContentSigLocked(exporterID string) string {
	ex, err := findHarnessExporter(exporterID)
	if err != nil {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "exporter=%s\x00", ex.id)
	if ex.rows != nil {
		for _, r := range ex.rows(a) {
			fmt.Fprintf(h, "%s\x00%s\x00%d\x00%d\x00%d\x00%s\x00%s\x00%v\x00%v\x00%v\x00",
				r.Slug, r.DisplayName, r.ContextWindow, r.MaxContextWindow, r.MaxTokens,
				strings.Join(r.ReasoningLevels, ","), strings.Join(r.Input, ","),
				r.NonReasoning, r.InheritsCatalog, r.ReasoningEmpty)
		}
	} else {
		for _, m := range a.reg.Models() {
			fmt.Fprintf(h, "%s\x00%s\x00%d\x00",
				m.PublicID(), m.DisplayName(), m.ContextWindow)
		}
	}
	// 密钥只参与指纹，不落明文。
	fmt.Fprintf(h, "listen=%s\x00key=%x\x00", a.cfg.Listen, sha256.Sum256([]byte(a.cfg.APIKey)))
	// 带版本号：算法改了以后，旧指纹不认识，就不该被当成「已过期」。
	return harnessSigVersion + hex.EncodeToString(h.Sum(nil))
}

// maskGatewayKey 把内容里出现的网关密钥换成占位符。
// 导出文件里本来只有环境变量名，但万一混进了密钥，也不该在界面上明文显示。
func maskGatewayKey(content, key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return content
	}
	return strings.ReplaceAll(content, key, "***")
}

// previewMaskKeyLines 把预览行里的网关密钥换成占位符。
func previewMaskKeyLines(lines []string, key string) []string {
	if strings.TrimSpace(key) == "" || len(lines) == 0 {
		return lines
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = maskGatewayKey(l, key)
	}
	return out
}

// previewManagedBlock 取文件里带托管标记的那一段。
func previewManagedBlock(data []byte) (string, bool) {
	text := string(data)
	start := strings.Index(text, dshManagedPatchStart)
	if start < 0 {
		return "", false
	}
	rest := text[start:]
	end := strings.Index(rest, dshManagedPatchEnd)
	if end < 0 {
		return "", false
	}
	return rest[:end+len(dshManagedPatchEnd)], true
}

// previewStripBlock 去掉文件里的托管块，只留用户自己的内容。
func previewStripBlock(data []byte) []byte {
	block, ok := previewManagedBlock(data)
	if !ok {
		return data
	}
	return []byte(strings.Replace(string(data), block, "", 1))
}

// previewLineChanges 算出写入后会新增与删除哪些行。
// 按文件顺序遍历：同一行在旧文件里还有剩余就配掉，剩下的才算改动。
// 保持文件原顺序，读者才能把「删掉的行」和「新增的行」对上位置。
func previewLineChanges(oldData, newData []byte) (added, removed []string) {
	oldLines := previewSplitLines(oldData)
	newLines := previewSplitLines(newData)
	// oldPool[l] 是旧文件里内容为 l 的、还没被配掉的行号。
	oldPool := make(map[string][]int, len(oldLines))
	for i, l := range oldLines {
		oldPool[l] = append(oldPool[l], i)
	}
	paired := make([]bool, len(oldLines))
	for _, l := range newLines {
		idxs := oldPool[l]
		if len(idxs) == 0 {
			added = append(added, l)
			continue
		}
		paired[idxs[0]] = true
		oldPool[l] = idxs[1:]
	}
	for i, l := range oldLines {
		if !paired[i] {
			removed = append(removed, l)
		}
	}
	return added, removed
}

// previewDropBlank 去掉空行（只留空白的行不算内容改动）。
func previewDropBlank(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		out = append(out, l)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// previewSplitLines 按行切分并去掉行尾空白，避免无关的行尾差异被算成改动。
func previewSplitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, strings.TrimRight(l, " \t\r"))
	}
	return out
}
