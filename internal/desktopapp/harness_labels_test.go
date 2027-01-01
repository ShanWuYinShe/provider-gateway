package desktopapp

import "testing"

// DSH 内部的 profile 名要翻成用户认得的 app 名：
// 用户用的是「DSH 网页版」这些名字，不知道 web 是什么。
func TestDSHProfileDisplayName(t *testing.T) {
	cases := map[string]string{
		"web":      "DSH 网页版",
		"desktop":  "DSH 桌面端",
		"headless": "DSH 命令行版",
		"work":     "work", // 自己建的 profile：原样显示，不猜
		"":         "",
	}
	for profile, want := range cases {
		if got := dshProfileDisplayName(profile); got != want {
			t.Fatalf("profile %q 显示成 %q，want %q", profile, got, want)
		}
	}
}

// 导出目标列表里显示的是 app 名；原始 profile 名仍留在 Label 里（tooltip 用）。
func TestHarnessTargetDisplayName(t *testing.T) {
	profile := harnessTarget{Kind: "profile", Profile: "web", Label: "web"}
	if got := harnessTargetDisplayName(profile); got != "DSH 网页版" {
		t.Fatalf("profile 目标的显示名 = %q，want DSH 网页版", got)
	}
	custom := harnessTarget{Kind: "custom", Label: "/tmp/x/cordis.patch.yml"}
	if got := harnessTargetDisplayName(custom); got != custom.Label {
		t.Fatalf("自定义目标的显示名 = %q，want %q", got, custom.Label)
	}
}
