package desktopapp

import (
	"testing"

	"providergateway/internal/registry"
)

// 预览指纹必须跟着「真正会写进文件的内容」走。
// 内容变了却看不出预览过期，界面上那份预览就成了假信息。
//
// 这里走的是公开路径（GetState / PreviewHarness），因为展示别名是在这两个
// 入口刷新的：直接调内部函数测不出「界面看到的名字」和「导出的名字」是否一致。
func TestHarnessContentSigTracksExportContent(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	app.reg.Add(registry.Model{
		Provider:        "workbuddy",
		ID:              "hy4.1-flash",
		ContextWindow:   960000,
		ContextWindows:  []int{300000, 960000},
		MaxTokens:       384000,
		Input:           []string{"text"},
		Reasoning:       true,
		ReasoningLevels: []string{"high"},
	})
	viewSig := func(id string) string {
		for _, h := range app.GetState().Harnesses {
			if h.ID == id {
				return h.Sig
			}
		}
		return ""
	}
	previewSig := func(id string) string {
		p, err := app.PreviewHarness(id, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return p.Sig
	}

	base := viewSig("codex")
	if base == "" {
		t.Fatal("指纹不能为空")
	}
	if previewSig("codex") != base {
		t.Fatal("预览指纹与界面指纹对不上")
	}
	if again := viewSig("codex"); again != base {
		t.Fatalf("内容没变，指纹却变了：%q → %q", base, again)
	}

	// 用户为每个模型选定的上下文大小存在配置里（desktop.modelContextWindows），
	// 改它必须改指纹：否则预览面板会拿旧的上下文继续显示。
	app.cfg.Desktop.ModelContextWindows = map[string]int{"workbuddy/hy4.1-flash": 300000}
	afterCtx := viewSig("codex")
	if afterCtx == base {
		t.Fatal("改了选定的上下文大小，指纹没变：界面会以为旧预览还作数")
	}
	if previewSig("codex") != afterCtx {
		t.Fatal("改完档位，预览指纹与界面指纹对不上")
	}
	// 选定值也要真的落到导出行里（模型表与导出文件同源）。
	var found *HarnessModelRow
	rows := codexExportRows(app.reg.Models(), app.cfg)
	for i, r := range rows {
		if r.Slug == "workbuddy/hy4.1-flash" {
			found = &rows[i]
		}
	}
	if found == nil {
		t.Fatal("导出行里没有 workbuddy/hy4.1-flash")
	}
	if found.ContextWindow != 300000 || found.MaxContextWindow != 960000 {
		t.Fatalf("选定的上下文大小没落到导出行：%+v", found)
	}

	// 展示名变了：导出文件里写的是展示名，指纹必须跟着变。
	app.cfg.ModelDisplayNames = map[string]string{"workbuddy/hy4.1-flash": "我的模型"}
	afterName := viewSig("codex")
	if afterName == afterCtx {
		t.Fatal("改了展示名，指纹没变")
	}
	if previewSig("codex") != afterName {
		t.Fatal("改完展示名，预览指纹与界面指纹对不上")
	}

	// 网关地址变了：导出文件里写着 baseURL，指纹必须跟着变。
	app.cfg.Listen = "127.0.0.1:19999"
	afterListen := viewSig("codex")
	if afterListen == afterName {
		t.Fatal("改了网关地址，指纹没变")
	}

	// 密钥变了：导出的接入配置带着它，指纹必须跟着变。
	app.cfg.APIKey = "another-secret"
	if viewSig("codex") == afterListen {
		t.Fatal("换了密钥，指纹没变")
	}

	// 指纹按导出器分：Codex 与 DSH 写出的内容不同，指纹不能相同。
	if viewSig("codex") == viewSig("dsh") {
		t.Fatal("两个导出器的指纹一样：其中一个的内容变了另一个却看不出来")
	}
}

// 上游改了 maxTokens 或输入模态：导出文件的内容变了，指纹必须跟着变。
// 不变的话，「已应用」会说没过期，而磁盘上的文件其实已经落后。
func TestHarnessContentSigTracksMaxTokensAndInput(t *testing.T) {
	app, _, _ := setupHarnessTestApp(t)
	viewSig := func(id string) string {
		for _, h := range app.GetState().Harnesses {
			if h.ID == id {
				return h.Sig
			}
		}
		return ""
	}
	deepseekModels := func() []registry.Model {
		var out []registry.Model
		for _, m := range app.reg.Models() {
			if m.Provider == "deepseek" {
				out = append(out, *m)
			}
		}
		return out
	}
	base := viewSig("dsh")
	if base == "" {
		t.Fatal("指纹不能为空")
	}
	models := deepseekModels()
	if len(models) == 0 {
		t.Fatal("测试环境里没有 deepseek 模型")
	}

	// 只改 maxTokens：模型集合不变，导出内容变了，指纹必须跟着变。
	models[0].MaxTokens = models[0].MaxTokens + 12345
	app.reg.ReplaceProvider("deepseek", models)
	afterTokens := viewSig("dsh")
	if afterTokens == base {
		t.Fatal("改了 maxTokens，指纹没变")
	}

	// 只改输入模态：同理。取反一次，确保真的与原值不同。
	models = deepseekModels()
	hasImage := false
	for _, in := range models[0].Input {
		if in == "image" {
			hasImage = true
		}
	}
	if hasImage {
		kept := make([]string, 0, len(models[0].Input))
		for _, in := range models[0].Input {
			if in != "image" {
				kept = append(kept, in)
			}
		}
		models[0].Input = kept
	} else {
		models[0].Input = append(append([]string(nil), models[0].Input...), "image")
	}
	app.reg.ReplaceProvider("deepseek", models)
	if viewSig("dsh") == afterTokens {
		t.Fatal("改了输入模态，指纹没变")
	}
}
