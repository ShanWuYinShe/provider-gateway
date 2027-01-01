//go:build darwin

package desktopapp

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// launchAgentLabel 是登录项的名字（launchd 用它标识这个服务）。
const launchAgentLabel = "com.providergateway.desktop"

// launchAgentPath 是登录项文件的位置。
// 放在 ~/Library/LaunchAgents 下：launchd 会在每次登录时自动读取这个目录，
// 不需要额外注册，也不需要管理员权限。
func launchAgentPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchAgentLabel+".plist")
}

// installedAppExecutable 返回可以写进登录项的可执行文件路径。
//
// 只有装好的 .app 里那份才可以：构建目录里的副本路径随时会变，
// 写进登录项等于留一个下次开机就报错的死条目。
func installedAppExecutable() (string, string) {
	exe := currentExecutable()
	if exe == "" {
		return "", "找不到当前程序的路径"
	}
	dir := filepath.Dir(exe)
	if filepath.Base(dir) != "MacOS" || filepath.Base(filepath.Dir(dir)) != "Contents" {
		return "", "当前运行的不是安装好的 App"
	}
	return exe, ""
}

// launchAgentPlist 生成登录项内容。
//
// 只设 RunAtLoad，不设 KeepAlive：KeepAlive 会在程序退出后反复把它拉起来，
// 和单实例锁打架（第二个实例会把第一个顶掉，用户的窗口莫名其妙弹出来）。
func launchAgentPlist(exe string) string {
	lines := []string{
		"<?xml version=\"1.0\" encoding=\"UTF-8\"?>",
		"<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">",
		"<plist version=\"1.0\">",
		"<dict>",
		"  <key>Label</key>",
		"  <string>" + launchAgentLabel + "</string>",
		"  <key>ProgramArguments</key>",
		"  <array>",
		"    <string>" + exe + "</string>",
		"    <string>--autostart</string>",
		"  </array>",
		"  <key>RunAtLoad</key>",
		"  <true/>",
		"  <key>ProcessType</key>",
		"  <string>Interactive</string>",
		"</dict>",
		"</plist>",
		"",
	}
	return strings.Join(lines, "\n")
}

// setAutoStart 写入或移除登录项。
func setAutoStart(enabled bool) error {
	path := launchAgentPath()
	if path == "" {
		return fmt.Errorf("找不到用户主目录，无法设置登录项")
	}
	if !enabled {
		bootoutLaunchAgent()
		return removeLaunchAgentFile(path)
	}
	exe, why := installedAppExecutable()
	if why != "" {
		return fmt.Errorf("%s；请从「应用程序」里安装好的 Provider Gateway 打开后再开启这个开关", why)
	}
	if err := writeLaunchAgentFile(path, exe); err != nil {
		return err
	}
	// 故意不 launchctl bootstrap：plist 放在 ~/Library/LaunchAgents 下，
	// 下次登录 launchd 自己会读它并拉起（RunAtLoad）。
	// 现在就 bootstrap 会立刻多起一个实例：第二个实例被单实例锁顶掉，
	// 还会把已有实例的窗口强行唤到前台——用户只是点了个开关。
	return nil
}

// writeLaunchAgentFile 把登录项写到指定位置（拆出来是为了能单独测）。
func writeLaunchAgentFile(path, exe string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("创建登录项目录失败: %w", err)
	}
	if err := os.WriteFile(path, []byte(launchAgentPlist(exe)), 0600); err != nil {
		return fmt.Errorf("写入登录项失败: %w", err)
	}
	return nil
}

// removeLaunchAgentFile 删掉登录项文件（不存在也不算错）。
func removeLaunchAgentFile(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("移除登录项失败: %w", err)
	}
	return nil
}

func autoStartStatus() AutoStartView {
	path := launchAgentPath()
	view := AutoStartView{Supported: true, Path: path}
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			view.Enabled = true
			return view
		}
	}
	if _, why := installedAppExecutable(); why != "" {
		view.Detail = why + "：从「应用程序」里的 Provider Gateway 打开后就能开启「登录时自动启动」。"
	}
	return view
}

// bootoutLaunchAgent 卸载登录项（没加载过时静默忽略）。
func bootoutLaunchAgent() {
	cmd := exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d/%s", os.Getuid(), launchAgentLabel))
	_ = cmd.Run()
}
