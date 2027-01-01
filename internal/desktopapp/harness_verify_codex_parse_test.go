package desktopapp

import (
	"strings"
	"testing"
)

// 目录解析失败要挑出原因行与文件路径。
func TestCodexCatalogParseErrorIsMismatch(t *testing.T) {
	out := "Error: failed to parse model_catalog_json path `/tmp/x.json` as JSON: missing field `supported_reasoning_levels` at line 147 column 5\n"
	line, path, ok := codexCatalogParseError(out)
	if !ok {
		t.Fatal("没认出目录解析失败")
	}
	if !strings.Contains(line, "missing field") {
		t.Fatalf("挑出的行没带真正的原因：%q", line)
	}
	if path != "/tmp/x.json" {
		t.Fatalf("挑出的路径 = %q, want /tmp/x.json", path)
	}
	if _, _, ok := codexCatalogParseError("error: unrecognized subcommand 'nosuchcmd'"); ok {
		t.Fatal("普通命令错误不该被当成目录解析失败")
	}
}

// 空档位要说清是空列表，不能写成「导出为 ，Codex 读到 high」。
func TestEffortListLabel(t *testing.T) {
	if got := effortListLabel(nil); !strings.Contains(got, "空列表") {
		t.Fatalf("空档位文案 = %q, want 说明是空列表", got)
	}
	if got := effortListLabel([]string{"low", "high"}); got != "high,low" {
		t.Fatalf("档位文案 = %q, want high,low", got)
	}
}
