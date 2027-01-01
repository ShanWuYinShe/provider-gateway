package desktopapp

import (
	"testing"

	"providergateway/internal/registry"
)

// 已应用的配置一旦跟当前设置对不上，界面必须如实说出来：
// 自动同步关着的时候，这种不一致会一直存在，光写「已应用」是假话。
func TestAppliedHarnessReportsStaleState(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	app.reg.Add(registry.Model{
		Provider:       "workbuddy",
		ID:             "hy4.1-flash",
		ContextWindow:  960000,
		ContextWindows: []int{300000, 960000},
		MaxTokens:      384000,
		Input:          []string{"text"},
	})
	view := func() HarnessExportView {
		for _, h := range app.GetState().Harnesses {
			if h.ID == "codex" {
				return h
			}
		}
		t.Fatal("导出视图里没有 codex")
		return HarnessExportView{}
	}

	if _, err := app.ApplyHarness("codex", "", ""); err != nil {
		t.Fatal(err)
	}
	v := view()
	if !v.Applied {
		t.Fatal("刚应用完却说没应用")
	}
	if v.AppliedSig == "" {
		t.Fatal("应用完没有记下指纹：以后就分不出过期与否")
	}
	if v.AppliedStale {
		t.Fatal("刚应用完就说已应用的配置过期了")
	}

	// 改了选定的上下文大小：已经写进文件的内容跟不上了。
	app.cfg.Desktop.ModelContextWindows = map[string]int{"workbuddy/hy4.1-flash": 300000}
	if v = view(); !v.AppliedStale {
		t.Fatal("改了档位，界面却说已应用的配置还跟得上")
	}

	// 重新应用一次：又跟上了。
	if _, err := app.ApplyHarness("codex", "", ""); err != nil {
		t.Fatal(err)
	}
	if v = view(); v.AppliedStale {
		t.Fatal("重新应用后还说过期")
	}

	// 自动同步开着的时候，同步写入会把指纹一起更新：不该再说过期。
	app.cfg.Desktop.ModelContextWindows = map[string]int{"workbuddy/hy4.1-flash": 960000}
	app.cfg.Desktop.HarnessAutoSync = map[string]bool{"codex": true}
	if v = view(); !v.AppliedStale {
		t.Fatal("改了档位却没察觉已应用的配置过期")
	}
	app.maybeSyncHarnessesLocked()
	if v = view(); v.AppliedStale {
		t.Fatal("自动同步重写了文件，界面还说过期")
	}

	// 还原备份：应用记录被清掉，卡片不该再声称「已应用」。
	// 磁盘上此刻是备份里的旧内容，说成「已应用」才是假话。
	backups := app.harnessBackups("codex")
	if len(backups) == 0 {
		t.Fatal("应用过就该有备份")
	}
	if _, err := app.RestoreHarnessBackup("codex", backups[0].ID); err != nil {
		t.Fatal(err)
	}
	if v = view(); v.Applied || v.AppliedStale {
		t.Fatalf("还原之后不该再声称已应用：applied=%v stale=%v", v.Applied, v.AppliedStale)
	}
}
