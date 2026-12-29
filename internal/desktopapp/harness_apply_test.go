package desktopapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"providergateway/internal/config"
)

func harnessViewByID(t *testing.T, st State, id string) HarnessExportView {
	t.Helper()
	for _, h := range st.Harnesses {
		if h.ID == id {
			return h
		}
	}
	t.Fatalf("harness %q missing from state", id)
	return HarnessExportView{}
}

func TestApplyHarnessCodexUpdatesConfigAndCreatesBackup(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	configPath := filepath.Join(codexHome, "config.toml")
	originalConfig := `# user comment stays
model = "old-model"
model_provider = "old-provider"

[model_providers.old]
name = "Old"

[desktop]
enabled-reasoning-efforts = ["low", "high"]

[mcp_servers.example]
command = "echo"
`
	if err := os.WriteFile(configPath, []byte(originalConfig), 0600); err != nil {
		t.Fatal(err)
	}

	res, err := app.ApplyHarness("codex", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.BackupID == "" || res.ModelCount != len(app.Registry().Models()) {
		t.Fatalf("apply result = %+v", res)
	}
	catalogPath := filepath.Join(codexHome, defaultCodexCatalogFileName)
	if res.Path != catalogPath {
		t.Fatalf("result path = %q, want %q", res.Path, catalogPath)
	}
	reloaded, err := config.Load(app.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Desktop.HarnessApplied["codex"].ExportPath != catalogPath ||
		reloaded.Desktop.HarnessApplied["codex"].ConfigPath != configPath {
		t.Fatalf("applied harness paths were not persisted: %+v", reloaded.Desktop.HarnessApplied)
	}
	if _, rawModels := readCodexTestModels(t, catalogPath); len(rawModels) != len(app.Registry().Models()) {
		t.Fatalf("catalog models = %d, want %d", len(rawModels), len(app.Registry().Models()))
	}
	rawConfig, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	configText := string(rawConfig)
	for _, want := range []string{
		"# user comment stays",
		`model_provider = "provider-gateway"`,
		`model_catalog_json = '` + catalogPath + `'`,
		`model = "` + app.Registry().Models()[0].PublicID() + `"`,
		`[model_providers.provider-gateway]`,
		`name = "Provider Gateway"`,
		`base_url = "http://127.0.0.1:11437/v1"`,
		`wire_api = "responses"`,
		`[mcp_servers.example]`,
		`enabled-reasoning-efforts = ["low", "high"]`,
	} {
		if !strings.Contains(configText, want) {
			t.Fatalf("updated config missing %q:\n%s", want, configText)
		}
	}
	if strings.Contains(configText, `http_headers`) {
		t.Fatalf("config should not contain http_headers without gateway key:\n%s", configText)
	}

	view := harnessViewByID(t, app.GetState(), "codex")
	if !view.Applied {
		t.Fatalf("codex view should be marked applied: %+v", view)
	}
	if len(view.Backups) != 1 || view.Backups[0].ID != res.BackupID {
		t.Fatalf("codex backups = %+v", view.Backups)
	}
	if len(view.Backups[0].Files) != 2 {
		t.Fatalf("backup should record both config and catalog files: %+v", view.Backups[0].Files)
	}
	foundOriginal := false
	for _, f := range view.Backups[0].Files {
		if f.Path == configPath {
			foundOriginal = f.Existed && f.Size == int64(len(originalConfig))
		}
	}
	if !foundOriginal {
		t.Fatalf("missing backed-up config metadata: %+v", view.Backups[0].Files)
	}
	manifestRaw, err := os.ReadFile(filepath.Join(harnessBackupRoot("codex"), res.BackupID, harnessBackupManifestName))
	if err != nil {
		t.Fatal(err)
	}
	var manifest harnessBackupManifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	backupName := ""
	for _, f := range manifest.Files {
		if f.OriginalPath == configPath {
			backupName = f.BackupName
		}
	}
	if backupName == "" {
		t.Fatalf("backup manifest missing config file: %+v", manifest.Files)
	}
	backupConfig, err := os.ReadFile(filepath.Join(harnessBackupRoot("codex"), res.BackupID, backupName))
	if err != nil {
		t.Fatalf("backup file not stored: %v", err)
	}
	if string(backupConfig) != originalConfig {
		t.Fatalf("backup file content mismatch")
	}

	// Setting a gateway key must add Authorization header for the managed provider.
	if err := app.SetGatewayAPIKey("sk-test-gateway"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("codex", "", ""); err != nil {
		t.Fatal(err)
	}
	rawConfig, _ = os.ReadFile(configPath)
	if !strings.Contains(string(rawConfig), `http_headers = { Authorization = "Bearer sk-test-gateway" }`) {
		t.Fatalf("config missing gateway auth header:\n%s", rawConfig)
	}
}

func TestApplyHarnessIsIdempotentAndSkipsDuplicateBackup(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	first, err := app.ApplyHarness("codex", "", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := app.ApplyHarness("codex", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if second.BackupID != "" {
		t.Fatalf("unchanged reapply must not create another backup: %+v", second)
	}
	if !strings.Contains(second.Message, "已是最新") {
		t.Fatalf("unchanged message = %q", second.Message)
	}
	view := harnessViewByID(t, app.GetState(), "codex")
	if len(view.Backups) != 1 || view.Backups[0].ID != first.BackupID {
		t.Fatalf("backups after reapply = %+v", view.Backups)
	}
}

func TestRestoreHarnessBackupRestoresFilesAndIsReversible(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	configPath := filepath.Join(codexHome, "config.toml")
	original := "# pristine\nmodel = \"keep\"\n"
	if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := app.ApplyHarness("codex", "", "")
	if err != nil {
		t.Fatal(err)
	}
	catalogPath := first.Path
	if _, err := os.Stat(catalogPath); err != nil {
		t.Fatal(err)
	}
	appliedConfig, _ := os.ReadFile(configPath)

	restored, err := app.RestoreHarnessBackup("codex", first.BackupID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.BackupID == "" || restored.Applied {
		t.Fatalf("restore result = %+v", restored)
	}
	gotConfig, _ := os.ReadFile(configPath)
	if string(gotConfig) != original {
		t.Fatalf("restored config = %q, want %q", gotConfig, original)
	}
	if _, err := os.Stat(catalogPath); !os.IsNotExist(err) {
		t.Fatalf("catalog created by first apply should be removed on restore, stat err=%v", err)
	}
	view := harnessViewByID(t, app.GetState(), "codex")
	if view.Applied {
		t.Fatalf("harness should not remain applied after restore")
	}
	if len(view.Backups) < 2 || view.Backups[0].Label != "还原前自动备份" {
		t.Fatalf("restore should create pre-restore backup first: %+v", view.Backups)
	}
	// Restoring the pre-restore backup brings applied state back.
	if _, err := app.RestoreHarnessBackup("codex", restored.BackupID); err != nil {
		t.Fatal(err)
	}
	gotApplied, _ := os.ReadFile(configPath)
	if string(gotApplied) != string(appliedConfig) {
		t.Fatalf("reverting restore did not restore applied config")
	}
}

func TestApplyHarnessDSHMergesManagedPatchIntoProfile(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	profilePatch := filepath.Join(dshHome, "profiles", "web", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(profilePatch), 0755); err != nil {
		t.Fatal(err)
	}
	original := "# existing user patch\n- id: existing-entry\n  name: \"example\"\n  config:\n    foo: bar\n"
	if err := os.WriteFile(profilePatch, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	res, err := app.ApplyHarness("dsh", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.BackupID == "" {
		t.Fatalf("dsh apply = %+v", res)
	}
	exportPath := filepath.Join(dshHome, "provider-gateway.patch.yml")
	if res.Path != exportPath {
		t.Fatalf("dsh export path = %q, want %q", res.Path, exportPath)
	}
	profileRaw, _ := os.ReadFile(profilePatch)
	profileText := string(profileRaw)
	for _, want := range []string{
		"# existing user patch",
		"- id: existing-entry",
		dshManagedPatchStart,
		dshManagedPatchEnd,
		`provider: "provider-gateway"`,
	} {
		if !strings.Contains(profileText, want) {
			t.Fatalf("profile patch missing %q:\n%s", want, profileText)
		}
	}
	// Manager block uses baseURL key in generated DSH patch.
	if !strings.Contains(profileText, `baseURL: "http://127.0.0.1:11437/v1"`) {
		t.Fatalf("profile patch missing generated baseURL:\n%s", profileText)
	}
	if _, err := os.Stat(exportPath); err != nil {
		t.Fatalf("standalone dsh export missing: %v", err)
	}

	// Reapply after disabling a model: managed block is replaced, not duplicated.
	if err := app.SetModelEnabled("deepseek", "deepseek-flash", false); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("dsh", "", ""); err != nil {
		t.Fatal(err)
	}
	profileRaw, _ = os.ReadFile(profilePatch)
	profileText = string(profileRaw)
	if strings.Count(profileText, dshManagedPatchStart) != 1 || strings.Count(profileText, dshManagedPatchEnd) != 1 {
		t.Fatalf("managed DSH block duplicated or markers broken:\n%s", profileText)
	}
	if strings.Contains(profileText, `id: "deepseek/deepseek-flash"`) {
		t.Fatalf("disabled model should not remain in DSH managed block:\n%s", profileText)
	}
	if !strings.Contains(profileText, "- id: existing-entry") {
		t.Fatalf("reapply lost existing user patch:\n%s", profileText)
	}

	// Restore first apply backup -> original profile content.
	if _, err := app.RestoreHarnessBackup("dsh", res.BackupID); err != nil {
		t.Fatal(err)
	}
	restoredRaw, _ := os.ReadFile(profilePatch)
	if string(restoredRaw) != original {
		t.Fatalf("dsh profile restore mismatch:\n%s", restoredRaw)
	}
}

func TestApplyHarnessDSHRejectsNonListPatch(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	bad := filepath.Join(dshHome, "profiles", "web", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(bad), 0755); err != nil {
		t.Fatal(err)
	}
	content := "key: value\n"
	if err := os.WriteFile(bad, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplyHarness("dsh", "", bad); err == nil || !strings.Contains(err.Error(), "不是顶层 YAML 列表") {
		t.Fatalf("expected non-list rejection, got %v", err)
	}
	got, _ := os.ReadFile(bad)
	if string(got) != content {
		t.Fatalf("invalid target was modified:\n%s", got)
	}
}

func TestApplyHarnessCodexRejectsOriginalModelsJSON(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	if _, err := app.ApplyHarness("codex", filepath.Join(codexHome, "models.json"), filepath.Join(codexHome, "config.toml")); err == nil || !strings.Contains(err.Error(), "models.json") {
		t.Fatalf("expected rejection of Codex original models.json, got %v", err)
	}
}

func TestExportHarnessBacksUpAndRestoresExistingTarget(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	target := filepath.Join(t.TempDir(), "provider-gateway-models.json")
	if err := os.WriteFile(target, []byte(`{"old":true}`), 0644); err != nil {
		t.Fatal(err)
	}
	res, err := app.ExportHarness("codex", target)
	if err != nil {
		t.Fatal(err)
	}
	if res.BackupID == "" {
		t.Fatalf("export over existing file should create backup: %+v", res)
	}
	if _, err := app.RestoreHarnessBackup("codex", res.BackupID); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != `{"old":true}` {
		t.Fatalf("export restore = %q", got)
	}
}

func TestHarnessAutoSyncKeepsAppliedConfigUpdated(t *testing.T) {
	app, codexHome, _ := setupHarnessTestApp(t)
	if _, err := app.ApplyHarness("codex", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := app.SetHarnessAutoSync("codex", true); err != nil {
		t.Fatal(err)
	}
	models := app.Registry().Models()
	if len(models) < 2 {
		t.Fatalf("need at least 2 enabled models, got %d", len(models))
	}
	last := models[len(models)-1]
	catalogPath := filepath.Join(codexHome, defaultCodexCatalogFileName)
	before, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.SetModelEnabled(last.Provider, last.ID, false); err != nil {
		t.Fatal(err)
	}
	_, rawModels := readCodexTestModels(t, catalogPath)
	if len(rawModels) != len(app.Registry().Models()) {
		t.Fatalf("auto-synced catalog models = %d, want %d", len(rawModels), len(app.Registry().Models()))
	}
	for _, m := range rawModels {
		if string(m["slug"]) == `"`+last.PublicID()+`"` {
			t.Fatalf("disabled model still present after auto-sync")
		}
	}
	view := harnessViewByID(t, app.GetState(), "codex")
	if len(view.Backups) < 2 {
		t.Fatalf("auto-sync change should create backup: %+v", view.Backups)
	}
	latest := view.Backups[0]
	foundCatalog := false
	for _, f := range latest.Files {
		if f.Path == catalogPath {
			foundCatalog = true
			if !f.Existed || f.Size != int64(len(before)) {
				t.Fatalf("auto-sync backup catalog metadata = %+v, want size %d", f, len(before))
			}
		}
	}
	if !foundCatalog {
		t.Fatalf("auto-sync backup did not include catalog %q: %+v", catalogPath, latest.Files)
	}
}

func TestHarnessBackupJSONShapeAndRetention(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	target := filepath.Join(t.TempDir(), "models.json")
	for i := 0; i < harnessBackupKeep+4; i++ {
		// alternate a model on/off to force content changes each export
		enabled := i%2 == 0
		if err := app.SetEnabledModels("deepseek", []string{"deepseek-flash"}); err != nil {
			t.Fatal(err)
		}
		if !enabled {
			if err := app.SetAllModelsEnabled("deepseek", false); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := app.ExportHarness("codex", target); err != nil {
			t.Fatal(err)
		}
	}
	view := harnessViewByID(t, app.GetState(), "codex")
	if len(view.Backups) > harnessBackupKeep {
		t.Fatalf("backup retention exceeded: %d", len(view.Backups))
	}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"backups"`, `"applied"`, `"label"`, `"files"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("HarnessExportView JSON missing %s: %s", key, raw)
		}
	}
}
