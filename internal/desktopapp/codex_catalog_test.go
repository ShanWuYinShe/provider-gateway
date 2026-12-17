package desktopapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"providergateway/internal/config"
)

func catalogSlugs(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Models []struct {
			Slug string `json:"slug"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(doc.Models))
	for _, m := range doc.Models {
		out = append(out, m.Slug)
	}
	return out
}

func writeCatalog(t *testing.T, path string, slugs []string) {
	t.Helper()
	doc := map[string]any{"models": nil}
	models := make([]map[string]any, 0, len(slugs))
	for _, s := range slugs {
		models = append(models, map[string]any{"slug": s, "display_name": s + " display"})
	}
	doc["models"] = models
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0644); err != nil {
		t.Fatal(err)
	}
}

func sorted(v []string) []string {
	out := append([]string(nil), v...)
	sort.Strings(out)
	return out
}

func TestCodexCatalogFollowsEnabledModels(t *testing.T) {
	app, cfgPath := setupApp(t)
	st := app.GetState()
	all := make([]string, 0, st.TotalCount)
	for _, p := range st.Providers {
		for _, m := range p.Models {
			all = append(all, m.PublicID)
		}
	}
	catalogPath := codexCatalogPath()
	if catalogPath == "" || filepath.Dir(catalogPath) != os.Getenv("CODEX_HOME") {
		t.Fatalf("unexpected test CODEX_HOME/catalog path: %q", catalogPath)
	}
	if got := app.GetState().CodexCatalogCount; got != 0 {
		t.Fatalf("missing catalog should report count 0, got %d", got)
	}
	writeCatalog(t, catalogPath, all)
	if len(all) == 0 {
		t.Fatal("setup has no models")
	}

	// A fresh App (same CODEX_HOME) must sync on startup from the template.
	app, err := New(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	st = app.GetState()
	if st.CodexCatalogCount != st.EnabledCount {
		t.Fatalf("startup sync count = %d, enabled = %d", st.CodexCatalogCount, st.EnabledCount)
	}
	if got := len(catalogSlugs(t, catalogPath)); got != st.EnabledCount {
		t.Fatalf("filtered startup catalog = %d, want %d", got, st.EnabledCount)
	}
	full := codexCatalogTemplatePath(catalogPath)
	if got := len(catalogSlugs(t, full)); got != len(all) {
		t.Fatalf("template = %d, want %d", got, len(all))
	}

	if err := app.SetEnabledModels("deepseek", []string{"deepseek-v4-pro"}); err != nil {
		t.Fatal(err)
	}
	st = app.GetState()
	if st.CodexCatalogCount != st.EnabledCount {
		t.Fatalf("after single-model set, sync = %d, enabled = %d", st.CodexCatalogCount, st.EnabledCount)
	}
	if _, err := app.Registry().Resolve("deepseek/deepseek-flash"); err == nil {
		t.Fatal("disabled model still resolvable after SetEnabledModels")
	}
	if _, err := app.Registry().Resolve("deepseek/deepseek-v4-pro"); err != nil {
		t.Fatalf("selected model not resolvable: %v", err)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Providers["deepseek"].Models; len(got) != 1 || got[0] != "deepseek-v4-pro" {
		t.Fatalf("persisted deepseek models = %#v", got)
	}
	gotSlugs := sorted(catalogSlugs(t, catalogPath))
	wantSlugs := []string{"deepseek/deepseek-v4-pro"}
	for _, m := range app.GetState().Providers[1].Models {
		if m.Enabled {
			wantSlugs = append(wantSlugs, m.PublicID)
		}
	}
	if len(gotSlugs) != len(wantSlugs) {
		t.Fatalf("catalog slugs = %v want %v", gotSlugs, wantSlugs)
	}

	if err := app.SetAllModelsEnabled("opencode-go", false); err != nil {
		t.Fatal(err)
	}
	if got := catalogSlugs(t, catalogPath); len(got) != 1 || got[0] != "deepseek/deepseek-v4-pro" {
		t.Fatalf("after disable all opencode, catalog = %v", got)
	}
	if got := app.GetState().CodexCatalogCount; got != 1 {
		t.Fatalf("after disable all opencode, count = %d", got)
	}

	if err := app.SetAllModelsEnabled("opencode-go", true); err != nil {
		t.Fatal(err)
	}
	if got := app.GetState().CodexCatalogCount; got != 1+31 {
		t.Fatalf("after re-enable opencode, count = %d, want 32", got)
	}
	if got := len(catalogSlugs(t, full)); got != len(all) {
		t.Fatalf("template shrank to %d after toggles, want %d", got, len(all))
	}

	// Setting every model id canonicalizes back to nil ("all"), not a fixed whitelist.
	if err := app.SetEnabledModels("deepseek", []string{"deepseek-flash", "deepseek-v4-pro"}); err != nil {
		t.Fatal(err)
	}
	loaded, _ = config.Load(cfgPath)
	if loaded.Providers["deepseek"].Models != nil {
		t.Fatalf("all-selected whitelist should persist nil, got %#v", loaded.Providers["deepseek"].Models)
	}

	before := app.GetState().CodexCatalogCount
	if err := app.SetEnabledModels("deepseek", []string{"no-such-model"}); err == nil {
		t.Fatal("unknown model id must be rejected")
	}
	if after := app.GetState().CodexCatalogCount; after != before {
		t.Fatalf("state changed after rejected id: %d -> %d", before, after)
	}
}
