package desktopapp

import (
	"strings"
	"testing"
)

// Codex CLI 的失败输出要分清「内容不符」与「没能校验」，
// 还要分清坏掉的到底是不是我们导出的那份文件。
func TestClassifyCodexFailure(t *testing.T) {
	ours := []string{"/Users/me/.codex/provider-gateway-models.json"}

	// 真机上 Codex 目录解析失败的原话，路径是我们导出的那份 → 内容不符。
	parseErr := "Error: failed to parse model_catalog_json path `/Users/me/.codex/provider-gateway-models.json` as JSON: missing field `supported_reasoning_levels` at line 147 column 5\n"
	status, summary, issues := classifyCodexFailure(parseErr, ours)
	if status != harnessVerifyMismatch {
		t.Fatalf("我们的文件解析失败：状态 = %q, want mismatch", status)
	}
	if !strings.Contains(summary, "读不了") || len(issues) != 2 {
		t.Fatalf("我们的文件解析失败：摘要 = %q issues=%v", summary, issues)
	}
	if !strings.Contains(issues[0], "missing field") {
		t.Fatalf("原因行没带真正的原因：%v", issues)
	}

	// 路径不是我们的（用户把 model_catalog_json 指到了别的文件）：
	// 重新导出修不好它，只能算「没能校验」，别把人带进死胡同。
	otherErr := "Error: failed to parse model_catalog_json path `/Users/me/.codex/models.json` as JSON: missing field `supported_reasoning_levels` at line 147 column 5\n"
	status, summary, issues = classifyCodexFailure(otherErr, ours)
	if status != harnessVerifyUnavailable {
		t.Fatalf("别人的文件解析失败：状态 = %q, want unavailable", status)
	}
	if !strings.Contains(summary, "不是网关导出的文件") {
		t.Fatalf("别人的文件解析失败：摘要 = %q", summary)
	}
	if !strings.Contains(summary, "models.json") {
		t.Fatalf("摘要里没点出是哪个文件：%q", summary)
	}
	if len(issues) == 0 || !strings.Contains(issues[1], "model_catalog_json") {
		t.Fatalf("没提示去检查 model_catalog_json：%v", issues)
	}

	// CLI 版本太旧：属于「没能校验」。
	status, summary, _ = classifyCodexFailure("error: unrecognized subcommand 'nosuchcmd'", ours)
	if status != harnessVerifyUnavailable {
		t.Fatalf("旧版 CLI 的状态 = %q, want unavailable", status)
	}
	if !strings.Contains(summary, "未能校验") {
		t.Fatalf("旧版 CLI 的摘要 = %q", summary)
	}

	// 其它失败：也是「没能校验」，且要写明不是字段差异。
	status, summary, _ = classifyCodexFailure("error: connection refused", ours)
	if status != harnessVerifyUnavailable {
		t.Fatalf("其它失败的状态 = %q, want unavailable", status)
	}
	if !strings.Contains(summary, "不是字段差异") {
		t.Fatalf("其它失败的摘要 = %q", summary)
	}
}
