package main

import (
	_ "embed"

	"fyne.io/systray"
)

// trayIconPNG 是 Linux StatusNotifierItem 使用的托盘图标。
//
//go:embed build/appicon.png
var trayIconPNG []byte

func setTrayIcon() {
	systray.SetIcon(trayIconPNG)
}
