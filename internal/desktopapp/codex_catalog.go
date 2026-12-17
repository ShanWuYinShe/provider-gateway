package desktopapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type codexCatalogModel struct {
	Slug string `json:"slug"`
}

func codexCatalogPath() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return filepath.Join(home, "gateway-model-catalog.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex", "gateway-model-catalog.json")
}

func codexCatalogTemplatePath(path string) string {
	return strings.TrimSuffix(path, ".json") + ".full.json"
}

func writeCodexCatalog(path string, data []byte) error {
	mode := os.FileMode(0644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// syncCodexCatalogFile filters the full Codex model catalog down to enabled
// public model ids. When no catalog exists, it is a no-op.
func syncCodexCatalogFile(path string, enabledIDs []string) (int, error) {
	if path == "" {
		return 0, nil
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	templatePath := codexCatalogTemplatePath(path)
	if _, err := os.Stat(templatePath); err != nil {
		if !os.IsNotExist(err) {
			return 0, err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return 0, err
		}
		if err := writeCodexCatalog(templatePath, raw); err != nil {
			return 0, err
		}
	}
	raw, err := os.ReadFile(templatePath)
	if err != nil {
		return 0, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return 0, fmt.Errorf("decode codex model catalog: %w", err)
	}
	var models []json.RawMessage
	if err := json.Unmarshal(doc["models"], &models); err != nil {
		return 0, fmt.Errorf("decode codex model catalog models: %w", err)
	}
	allowed := make(map[string]bool, len(enabledIDs))
	for _, id := range enabledIDs {
		allowed[id] = true
	}
	kept := make([]json.RawMessage, 0, len(allowed))
	seen := make(map[string]bool, len(allowed))
	for _, m := range models {
		var meta codexCatalogModel
		if err := json.Unmarshal(m, &meta); err != nil {
			return 0, fmt.Errorf("decode codex model catalog entry: %w", err)
		}
		if allowed[meta.Slug] && !seen[meta.Slug] {
			kept = append(kept, m)
			seen[meta.Slug] = true
		}
	}
	modelsJSON, err := json.Marshal(kept)
	if err != nil {
		return 0, err
	}
	doc["models"] = modelsJSON
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return 0, err
	}
	out = append(out, '\n')
	old, _ := os.ReadFile(path)
	if !bytes.Equal(old, out) {
		if err := writeCodexCatalog(path, out); err != nil {
			return 0, err
		}
	}
	return len(kept), nil
}

func (a *App) syncCodexCatalogLocked() {
	ids := make([]string, 0)
	for _, m := range a.reg.Models() {
		ids = append(ids, m.PublicID())
	}
	n, err := syncCodexCatalogFile(codexCatalogPath(), ids)
	if err != nil {
		a.codexCatalogErr = err.Error()
		return
	}
	a.codexCatalogCount = n
	a.codexCatalogErr = ""
}
