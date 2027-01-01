package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 合成树里同名条目可能来自不同文件：应用只写 profile 层，
// 用户若照提示在根级也放了一份，两份都会留在树里（insert 是新增不是覆盖）。
// 接线提示必须说清「现在生效的是哪一份」，否则用户改错了地方也不知道。
func TestDSHProviderBlockSource(t *testing.T) {
	dump := "# == /Users/me/.dsh/profiles/web/cordis.patch.yml\n" +
		"- id: llm-pi-ai-provider-gateway\n" +
		"  config:\n" +
		"    baseURL: http://profile-layer:11435/v1\n" +
		"# == /Users/me/.dsh/cordis.patch.yml\n" +
		"- id: llm-pi-ai-provider-gateway\n" +
		"  config:\n" +
		"    baseURL: http://home-layer:11435/v1\n"
	blocks := dshComposedProviderBlocks(dump)
	if len(blocks) != 2 {
		t.Fatalf("取到 %d 个 provider 块, want 2", len(blocks))
	}
	if blocks[0].Source != "/Users/me/.dsh/profiles/web/cordis.patch.yml" {
		t.Fatalf("第一块的来源 = %q", blocks[0].Source)
	}
	if blocks[1].Source != "/Users/me/.dsh/cordis.patch.yml" {
		t.Fatalf("第二块的来源 = %q", blocks[1].Source)
	}
	// 包名不是文件路径：不算来源。
	blocks = dshComposedProviderBlocks("# == @deepseek-ai/dsh-base\n- id: llm-pi-ai-provider-gateway\n  config:\n    baseURL: x\n")
	if len(blocks) != 1 {
		t.Fatalf("取到 %d 个 provider 块, want 1", len(blocks))
	}
	if blocks[0].Source != "" {
		t.Fatalf("包名不该被当成来源文件：%q", blocks[0].Source)
	}
}

// DSH 的 home 来自 DSH_HOME 环境变量。应用写的 home 与用户终端里的 home
// 不是同一个时，要能分清「我写的」和「他用的」。
func TestDSHHomeComparison(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	defaultHome := filepath.Join(home, ".dsh")
	if !sameDSHHome(defaultHome, defaultHome) {
		t.Fatal("同一个目录该判定为相同")
	}
	// 末尾斜杠与展开 ~ 后是同一个目录。
	if !sameDSHHome(defaultHome+string(filepath.Separator), defaultHome) {
		t.Fatal("末尾斜杠不该被判成不同目录")
	}
	if !sameDSHHome("~/"+filepath.Base(defaultHome), defaultHome) {
		t.Fatal("~ 展开后不该被判成不同目录")
	}
	if sameDSHHome(defaultHome, filepath.Join(home, ".dsh-other")) {
		t.Fatal("不同目录不该判定为相同")
	}
	if sameDSHHome("", defaultHome) {
		t.Fatal("空路径不该判定为相同")
	}
}

// 子进程环境里 DSH_HOME 不能出现两次：先滤掉再追加。
func TestDSHEnvHome(t *testing.T) {
	t.Setenv("DSH_HOME", "/from/parent")
	env := dshEnvWithHome("/from/app")
	count := 0
	for _, kv := range env {
		if strings.HasPrefix(kv, "DSH_HOME=") {
			count++
			if kv != "DSH_HOME=/from/app" {
				t.Fatalf("DSH_HOME = %q, want /from/app", kv)
			}
		}
	}
	if count != 1 {
		t.Fatalf("DSH_HOME 出现了 %d 次, want 1", count)
	}
	// 剥掉之后子进程看不到 DSH_HOME：DSH 会退回默认 home。
	env = dshEnvWithoutHome()
	for _, kv := range env {
		if strings.HasPrefix(kv, "DSH_HOME=") {
			t.Fatalf("不该保留 DSH_HOME：%q", kv)
		}
	}
}
