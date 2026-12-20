package main

import (
	_ "embed"

	"fyne.io/systray"
)

// trayTemplateIcon 是 macOS 菜单栏模板图标的 alpha 轮廓，随系统深/浅色自动反色。
//
//go:embed build/trayicon_template.png
var trayTemplateIcon []byte

func setTrayIcon() {
	systray.SetTemplateIcon(trayTemplateIcon, trayTemplateIcon)
}
