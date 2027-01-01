//go:build windows

package desktopapp

import (
	"fmt"
	"os/exec"
	"strings"
)

const (
	// windowsRunKey 是当前用户的「登录时启动」注册表位置。
	windowsRunKey = "HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Run"
	// windowsRunValue 是这条启动项的名字。
	windowsRunValue = "ProviderGateway"
)

// setAutoStart 写入或移除注册表里的登录启动项。
// 用 reg.exe 而不是额外引依赖：注册表里的这项只有一个值，
// 犯不着为此给这个模块拖进一个注册表库。
func setAutoStart(enabled bool) error {
	if !enabled {
		out, err := exec.Command("reg.exe", "delete", windowsRunKey, "/v", windowsRunValue, "/f").CombinedOutput()
		if err != nil {
			low := strings.ToLower(string(out))
			if !strings.Contains(low, "cannot find") && !strings.Contains(low, "unable to find") {
				return fmt.Errorf("移除登录项失败: %s", strings.TrimSpace(string(out)))
			}
		}
		return nil
	}
	exe := currentExecutable()
	if exe == "" {
		return fmt.Errorf("找不到当前程序的路径")
	}
	value := fmt.Sprintf("\"%s\" --autostart", exe)
	out, err := exec.Command("reg.exe", "add", windowsRunKey, "/v", windowsRunValue, "/t", "REG_SZ", "/d", value, "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("写入登录项失败: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func autoStartStatus() AutoStartView {
	view := AutoStartView{Supported: true, Path: windowsRunKey + "\\" + windowsRunValue}
	out, err := exec.Command("reg.exe", "query", windowsRunKey, "/v", windowsRunValue).CombinedOutput()
	if err == nil && strings.Contains(string(out), windowsRunValue) {
		view.Enabled = true
	}
	return view
}
