//go:build !darwin && !windows && !linux

package desktopapp

import "fmt"

// setAutoStart 在不支持的系统上明确说不支持，不留一个「看起来开了其实没开」的假象。
func setAutoStart(enabled bool) error {
	return fmt.Errorf("当前系统不支持登录时自动启动")
}

func autoStartStatus() AutoStartView {
	return AutoStartView{Supported: false, Detail: "当前系统不支持登录时自动启动"}
}
