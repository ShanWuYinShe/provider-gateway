//go:build !bindings

package main

import (
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"

	"providergateway/internal/desktopapp"
)

func run() {
	core, err := desktopapp.New("")
	if err != nil {
		log.Fatalf("init app: %v", err)
	}
	app := &App{core: core}
	// 注册系统托盘：外部事件循环模式，必须在 wails.Run 之前由主线程启动。
	// 关闭窗口仅隐藏（HideWindowOnClose），网关继续在后台运行。
	startTray(app)
	err = wails.Run(&options.App{
		Title:             "Provider Gateway",
		Width:             1120,
		Height:            780,
		MinWidth:          860,
		MinHeight:         600,
		HideWindowOnClose: true,
		AssetServer:       &assetserver.Options{Assets: assets},
		BackgroundColour:  &options.RGBA{R: 246, G: 245, B: 241, A: 255},
		Linux: &linux.Options{
			Icon: appIconPNG,
			// Wails 在 Linux 选项为空时默认禁用 GPU；显式设置图标后保持原行为。
			WebviewGpuPolicy: linux.WebviewGpuPolicyNever,
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "provider-gateway-desktop",
			// 三平台统一：重复启动时唤起已有窗口（而非静默退出），
			// 便于日常使用及自动化截图采集。
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if app.tray != nil {
					app.tray.showWindow()
				}
			},
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Bind:       []interface{}{app},
	})
	if err != nil {
		log.Fatalf("run wails app: %v", err)
	}
}
