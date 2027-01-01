package desktopapp

import (
	"os"
	"path/filepath"
)

// AutoStartView 是「登录时自动启动」在界面上的样子。
type AutoStartView struct {
	// Supported 是当前系统是否支持这个功能。
	Supported bool `json:"supported"`
	// Enabled 现在是否已经开着（以系统里的实际状态为准）。
	Enabled bool `json:"enabled"`
	// Path 是登录项落在系统里的位置，写出来让用户看清楚多了什么。
	Path string `json:"path,omitempty"`
	// Detail 在当前状态下开不了时，说明原因。
	Detail string `json:"detail,omitempty"`
}

// AutoStartStatus 返回「登录时自动启动」的当前状态。
//
// 状态以系统里的实际登录项为准：用户可以自己去系统设置里把它删掉，
// 配置里记一份「开过」反而会和现实对不上。
func (a *App) AutoStartStatus() AutoStartView {
	return autoStartStatus()
}

// SetAutoStart 开启或关闭「登录时自动启动」。
// 状态存在系统里，不另存一份到配置文件：两份状态迟早会对不上。
func (a *App) SetAutoStart(enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return setAutoStart(enabled)
}

// StartGatewayOnLaunchEnabled 表示打开 App 时是否自动启动网关。
// 老配置里没有这一项：默认是开的——这个 App 的主要用途就是跑网关。
func (a *App) StartGatewayOnLaunchEnabled() bool {
	v := a.cfg.Desktop.StartGatewayOnLaunch
	return v == nil || *v
}

// SetStartGatewayOnLaunch 设置「打开 App 时自动启动网关」。
func (a *App) SetStartGatewayOnLaunch(enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.Desktop.StartGatewayOnLaunch = boolPtr(enabled)
	return a.saveLocked()
}

// boolPtr 取一个 bool 的指针。
// 配置里必须用指针：普通 bool 分不出「没设置」和「显式关」，
// 而 saveLocked 每次改设置都会把整份配置写回去，普通 bool 的 false 会把默认值覆盖掉。
func boolPtr(b bool) *bool { return &b }

// currentExecutable 返回当前运行的可执行文件路径（尽力解析软链接）。
func currentExecutable() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		exe = resolved
	}
	return exe
}
