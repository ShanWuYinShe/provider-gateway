package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"providergateway/internal/registry"
)

// TestVerifyDSHPatchRealCLI 用真实 DSH CLI 跑一遍校验链路。
//
// 这里盯的是「窗口比输出上限还小时不写 maxTokens」这条改动：
// 省略之后 DSH 必须照样能加载这个 provider，校验也必须报「一致」。
func TestVerifyDSHPatchRealCLI(t *testing.T) {
	if _, ok := dshCLIBinary(); !ok {
		t.Skip("本机没有 DSH CLI，跳过真实客户端校验")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, ".dsh")
	if err := os.MkdirAll(home, 0755); err != nil {
		t.Fatalf("准备临时 DSH home 失败：%v", err)
	}
	if err := os.MkdirAll(filepath.Join(home, "profiles", "web"), 0755); err != nil {
		t.Fatalf("准备临时 profile 失败：%v", err)
	}
	// DSH_HOME 与 HOME 都指到临时目录：既不碰用户真实的 DSH 数据，
	// 也让「不带 DSH_HOME 启动」那条对照路径落在同一个临时 home 上。
	t.Setenv("HOME", tmp)
	t.Setenv("DSH_HOME", home)

	m := &registry.Model{
		Provider: "p", ID: "deepseek-v4.1-flash",
		ContextWindow: 1000000, ContextWindows: []int{300000, 600000, 1000000},
		MaxTokens:       393216,
		ReasoningLevels: []string{"medium"},
	}
	chosen := map[string]int{"p/deepseek-v4.1-flash": 300000}
	// 补丁里引用的是 DSH 凭据存储里的一个名字：那份凭据要真的在。
	credPath := filepath.Join(home, ".credentials.yaml")
	credContent := "version: 1\nrefs:\n  " + dshCredentialRefName + ": \"test-key\"\n"
	if err := os.WriteFile(credPath, []byte(credContent), 0600); err != nil {
		t.Fatalf("准备临时凭据文件失败：%v", err)
	}
	snap := dshVerifySnapshot{
		models:          []*registry.Model{m},
		chosen:          chosen,
		listen:          "127.0.0.1:11435",
		apiKey:          "test-key",
		configPath:      filepath.Join(home, "profiles", "web", "cordis.patch.yml"),
		profile:         "web",
		credentialsPath: credPath,
	}
	res := verifyDSHPatch(snap)
	if res.Status != harnessVerifyOK {
		t.Fatalf("状态 = %q（%s），issues=%v wiring=%v", res.Status, res.Summary, res.Issues, res.Wiring)
	}
	if res.Checked != 1 {
		t.Fatalf("校验了 %d 个模型，want 1", res.Checked)
	}
	for _, issue := range res.Issues {
		if strings.Contains(issue, "输出上限") {
			t.Fatalf("输出上限不该报差异：%s", issue)
		}
	}
}
