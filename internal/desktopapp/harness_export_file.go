package desktopapp

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// harnessExportFileMaxBytes 是回显导出文件内容时的上限：
// 超出只给前一段，避免把整个界面撑爆。
const harnessExportFileMaxBytes = 256 * 1024

// HarnessExportFileView 是导出文件在磁盘上的现状。
type HarnessExportFileView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Path 是这次查看的文件路径（已展开 ~ 的绝对路径）。
	Path string `json:"path"`
	// PathSource 说明这个路径的来由：applied（已应用记录里的）或 default（该 harness 的默认路径）。
	PathSource string `json:"pathSource,omitempty"`
	// Exists：磁盘上现在有没有这个文件。
	Exists bool `json:"exists"`
	// Content 是文件内容；文件不存在时为空。
	Content string `json:"content,omitempty"`
	// Bytes 是文件大小；Truncated 表示内容太长、只回显了前一段。
	Bytes     int  `json:"bytes"`
	Truncated bool `json:"truncated,omitempty"`
	// Masked 表示内容里的网关密钥被替换成了 ***：
	// 这时复制出去的内容与磁盘上的不完全一致，界面必须说明。
	Masked bool `json:"masked,omitempty"`
	// Stale 表示磁盘上的文件已经和当前设置对不上：
	// 模型启停、展示名、网关地址或密钥变了都算。
	// 界面据此提示「重新导出即可更新」。
	Stale bool `json:"stale,omitempty"`
	// ExpectedBytes 是当前设置下导出会写出的字节数，用来对照磁盘现状。
	ExpectedBytes int `json:"expectedBytes,omitempty"`
	// ModifiedAt 是文件最后修改时间（RFC3339）。
	ModifiedAt string `json:"modifiedAt,omitempty"`
}

// ExportFileContent 读出导出文件在磁盘上的真实内容。
//
// 模型表说的是「下次会写什么」，这里给的是「磁盘上现在是什么」：
// 两者对不上时（文件被别处改过、导出失败、还没导出过），能一眼看出来。
//
// 路径只取「已应用记录里的路径」或该 harness 的默认路径：
// 不接受外部传入的路径，界面里改路径栏不会读到别的文件。
// 这个功能只给导出文件用，不给用户的配置文件（Codex 的 config.toml 才是真密钥所在）。
func (a *App) ExportFileContent(id string) (HarnessExportFileView, error) {
	// 锁内只解析路径并算出「当前设置下会写出的内容」；读文件是外部 IO，
	// 放在锁外，别让一次慢盘卡住整个应用。
	a.mu.Lock()
	ex, err := findHarnessExporter(id)
	if err != nil {
		a.mu.Unlock()
		return HarnessExportFileView{}, err
	}
	rawPath := ""
	source := "default"
	comparable := true
	if st, ok := a.cfg.Desktop.HarnessApplied[id]; ok && strings.TrimSpace(st.ExportPath) != "" {
		rawPath = st.ExportPath
		source = "applied"
		// 导出路径与配置路径相同（DSH 原地合并）：磁盘上那份是合并后的内容，
		// 不是纯导出内容，逐字节比必然不等；而且重新导出到那个路径会被守卫拒绝。
		// 这种情况下不比，也不给结论。
		if sameCodexPath(strings.TrimSpace(st.ExportPath), strings.TrimSpace(st.ConfigPath)) {
			comparable = false
		}
	}
	if rawPath == "" {
		rawPath = ex.defaultPath(a)
	}
	gatewayKey := a.cfg.APIKey
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		a.mu.Unlock()
		return HarnessExportFileView{ID: id, Name: ex.name}, fmt.Errorf("还没有确定导出文件路径")
	}
	resolved, err := resolveHarnessExportPath(rawPath)
	if err != nil {
		a.mu.Unlock()
		return HarnessExportFileView{ID: id, Name: ex.name, Path: rawPath}, err
	}
	// 与真正导出走同一套渲染：磁盘上的文件因此可以逐字节对比，
	// 判断它是不是已经落后于当前设置。
	expected, renderErr := ex.render(a, resolved)
	a.mu.Unlock()

	out := HarnessExportFileView{ID: id, Name: ex.name, Path: resolved, PathSource: source}
	info, err := os.Stat(resolved)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return out, err
	}
	out.Exists = true
	out.Bytes = int(info.Size())
	out.ModifiedAt = info.ModTime().Format(time.RFC3339)
	// 只读前 cap+1 个字节：多一个字节用来判断有没有超出，不用把整个文件读进内存。
	f, err := os.Open(resolved)
	if err != nil {
		return out, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, harnessExportFileMaxBytes+1))
	if err != nil {
		return out, err
	}
	if len(data) > harnessExportFileMaxBytes {
		data = data[:harnessExportFileMaxBytes]
		out.Truncated = true
	}
	// 只有完整读到整份文件时才比长短：截断过的内容比出来的结论不作数。
	if comparable && !out.Truncated && renderErr == nil {
		out.ExpectedBytes = len(expected)
		out.Stale = !bytes.Equal(data, expected)
	}
	masked := maskGatewayKey(string(data), gatewayKey)
	out.Masked = masked != string(data)
	out.Content = masked
	return out, nil
}

// maskGatewayKey 把内容里出现的网关密钥换成占位符：
// 导出文件里本来只有环境变量名，但万一混进了密钥，也不该在界面上明文显示。
func maskGatewayKey(content, key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return content
	}
	return strings.ReplaceAll(content, key, "***")
}
