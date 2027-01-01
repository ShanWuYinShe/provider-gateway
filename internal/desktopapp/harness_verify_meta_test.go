package desktopapp

import "testing"

// 校验按钮的文案与校验能力必须同时有、同时没有：
// 只填文案没有实现时，界面会显示一个点下去只会说「不支持」的按钮。
func TestHarnessVerifyCapabilityMatchesLabel(t *testing.T) {
	for _, ex := range harnessExporters() {
		hasLabel := ex.verifyLabel != ""
		hasVerify := ex.verify != nil
		if hasLabel != hasVerify {
			t.Fatalf("%s: 有校验文案=%v 但有校验实现=%v，两者必须同时有或同时没有", ex.id, hasLabel, hasVerify)
		}
		if hasLabel && ex.verifyHint == "" {
			t.Fatalf("%s: 有校验按钮却没有说明文字", ex.id)
		}
	}
}

// 界面实际拿到的视图也要守住这条：按钮 ⇔ 后端真的能验。
// 只测注册表不够——view 回调可能在组装视图时写出一个后端不支持的按钮。
func TestHarnessViewVerifyButtonMatchesCapability(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	views := app.GetState().Harnesses
	if len(views) == 0 {
		t.Fatal("导出视图是空的")
	}
	for _, h := range views {
		ex, err := findHarnessExporter(h.ID)
		if err != nil {
			t.Fatalf("视图里的 %s 不在导出器注册表里", h.ID)
		}
		if (h.VerifyLabel != "") != (ex.verify != nil) {
			t.Fatalf("%s: 界面显示校验按钮=%v，但后端没有校验实现=%v", h.ID, h.VerifyLabel != "", ex.verify != nil)
		}
	}
}
