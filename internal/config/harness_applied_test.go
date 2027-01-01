package config

import "testing"

// 已应用记录里的指纹要能活过「保存 → 重新加载」：
// 这一项丢了，每次重启都会把用户静默降级成「无法判断，不提示」。
func TestLoadKeepsHarnessAppliedSig(t *testing.T) {
	path := writeConfig(t, `{"desktop": {"harnessApplied": {"codex": {"exportPath": "/tmp/models.json", "configPath": "/tmp/config.toml", "sig": "sig-abc123"}}}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := cfg.Desktop.HarnessApplied["codex"]
	if !ok {
		t.Fatalf("harnessApplied 丢了 codex：%v", cfg.Desktop.HarnessApplied)
	}
	if got.Sig != "sig-abc123" {
		t.Fatalf("harnessApplied.sig = %q, want sig-abc123", got.Sig)
	}
	if got.ExportPath != "/tmp/models.json" || got.ConfigPath != "/tmp/config.toml" {
		t.Fatalf("harnessApplied = %+v", got)
	}
}
