package desktopapp

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	dshManagedPatchStart = "# >>> provider-gateway managed patch >>>"
	dshManagedPatchEnd   = "# <<< provider-gateway managed patch <<<"
)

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
