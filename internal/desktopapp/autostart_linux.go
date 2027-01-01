//go:build linux

package desktopapp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// linuxAutostartPath 是登录项文件的位置（XDG 桌面自启动目录）。
func linuxAutostartPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "autostart", "provider-gateway.desktop")
}

func setAutoStart(enabled bool) error {
	path := linuxAutostartPath()
	if path == "" {
		return fmt.Errorf("找不到用户主目录，无法设置登录项")
	}
	if !enabled {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("移除登录项失败: %w", err)
		}
		return nil
	}
	exe := currentExecutable()
	if exe == "" {
		return fmt.Errorf("找不到当前程序的路径")
	}
	lines := []string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=Provider Gateway",
		"Comment=本地 AI 网关",
		"Exec=\"" + exe + "\" --autostart",
		"Terminal=false",
		"X-GNOME-Autostart-enabled=true",
		"",
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("创建登录项目录失败: %w", err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0600); err != nil {
		return fmt.Errorf("写入登录项失败: %w", err)
	}
	return nil
}

func autoStartStatus() AutoStartView {
	path := linuxAutostartPath()
	view := AutoStartView{Supported: true, Path: path}
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			view.Enabled = true
		}
	}
	return view
}
