//go:build darwin

package desktopapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 登录项文件：内容要对（RunAtLoad、不带 KeepAlive、带上 --autostart）。
func TestLaunchAgentFileContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "LaunchAgents", "com.providergateway.desktop.plist")
	exe := "/Applications/Provider Gateway.app/Contents/MacOS/provider-gateway"
	if err := writeLaunchAgentFile(path, exe); err != nil {
		t.Fatalf("写登录项失败: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{launchAgentLabel, exe, "--autostart", "<key>RunAtLoad</key>"} {
		if !strings.Contains(text, want) {
			t.Fatalf("登录项里缺少 %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "KeepAlive") {
		t.Fatalf("登录项不该带 KeepAlive（退出后会被反复拉起，和单实例锁打架）:\n%s", text)
	}
	if err := removeLaunchAgentFile(path); err != nil {
		t.Fatalf("删登录项失败: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("登录项文件还在: %v", err)
	}
}

// 状态以系统里的实际登录项为准。
func TestAutoStartStatusReflectsSystem(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if autoStartStatus().Enabled {
		t.Fatal("没写过登录项时不该是开着的")
	}
	path := filepath.Join(home, "Library", "LaunchAgents", "com.providergateway.desktop.plist")
	if err := writeLaunchAgentFile(path, "/Applications/Provider Gateway.app/Contents/MacOS/provider-gateway"); err != nil {
		t.Fatal(err)
	}
	view := autoStartStatus()
	if !view.Enabled {
		t.Fatal("写了登录项后状态该是开着的")
	}
	if view.Path != path {
		t.Fatalf("登录项路径 = %q, want %q", view.Path, path)
	}
}
