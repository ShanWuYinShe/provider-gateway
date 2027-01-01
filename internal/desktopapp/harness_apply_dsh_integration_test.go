package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 假 dsh CLI：每次被调用都往 marker 文件里记一笔，
// 用来证明「应用之后确实跑了 DSH CLI」而不是悄悄跳过。
func writeFakeDSHMarker(t *testing.T, marker string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "dsh")
	script := "#!/bin/sh\n" +
		"echo called >> \"" + marker + "\"\n" +
		"for a in \"$@\"; do\n" +
		"  if [ \"$a\" = \"--patch\" ]; then\n" +
		"    echo \"- id: llm-pi-ai-provider-gateway\"\n" +
		"    echo \"  config:\"\n" +
		"    echo \"    baseURL: http://127.0.0.1:11435/v1\"\n" +
		"    exit 0\n" +
		"  fi\n" +
		"done\n" +
		"echo \"- id: hmr\"\n" +
		"echo \"  disabled: true\"\n"
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// 应用 DSH 配置的完整路径：写入 profile 的 cordis.patch.yml、
// 生成独立补丁文件，并在结果里说清这份配置什么时候生效。
func TestApplyHarnessDSHIntegration(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	profileDir := filepath.Join(dshHome, "profiles", "web")
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		t.Fatal(err)
	}
	profilePatch := filepath.Join(profileDir, "cordis.patch.yml")
	marker := filepath.Join(t.TempDir(), "dsh-calls.log")
	writeFakeDSHMarker(t, marker)

	res, err := app.ApplyHarness("dsh", "", profilePatch)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.BackupID == "" {
		t.Fatalf("dsh apply = %+v", res)
	}

	// profile 的 cordis.patch.yml 里要有我们的托管块。
	raw, err := os.ReadFile(profilePatch)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), dshManagedPatchStart) {
		t.Fatalf("profile patch 里没有托管块：\n%s", raw)
	}

	// 独立补丁文件也要生成。
	exportPath := filepath.Join(dshHome, "provider-gateway.patch.yml")
	if _, err := os.Stat(exportPath); err != nil {
		t.Fatalf("独立补丁文件没生成：%v", err)
	}

	// 假 dsh 被调用过：说明「什么时候生效」这句提示真的问过 DSH。
	calls, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("DSH CLI 没被调用：%v", err)
	}
	if !strings.Contains(string(calls), "called") {
		t.Fatalf("DSH CLI 调用记录异常：%q", calls)
	}

	// 应用名要出现在提示里：用户要知道重启的是哪个 DSH 应用。
	if !strings.Contains(res.Message, "DSH 网页版") {
		t.Fatalf("提示里没有 DSH 应用名：%q", res.Message)
	}
}

// 找不到 DSH CLI 时不能报错，也不能凭空说「要重启」。
func TestApplyHarnessDSHWithoutCLIDoesNotFail(t *testing.T) {
	app, _, dshHome := setupHarnessTestApp(t)
	profileDir := filepath.Join(dshHome, "profiles", "web")
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		t.Fatal(err)
	}
	// PATH 里没有 dsh，也没有那些常见安装位置：本机确实没有。
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	res, err := app.ApplyHarness("dsh", "", filepath.Join(profileDir, "cordis.patch.yml"))
	if err != nil {
		t.Fatalf("没有 DSH CLI 时不该报错：%v", err)
	}
	if !res.Applied {
		t.Fatalf("没有 DSH CLI 时也该完成应用：%+v", res)
	}
	if strings.Contains(res.Message, "重启") {
		t.Fatalf("没问过 DSH 就不该说要重启：%q", res.Message)
	}
}
