//go:build !bindings

package main

import (
	"log"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"

	"providergateway/internal/desktopapp"
)

// windowBackgroundColour 窗口底色跟着系统外观走。
// webview 出图前窗口底色就得定下来，所以这里只在启动时读一次系统外观；
// 运行中切换外观时界面里的 CSS 会立刻跟随（matchMedia 监听），
// 底色要等下次启动才同步 —— 但 webview 铺满整窗，底色基本看不见。
// 取值对应 style.css 里的 --bg：浅色 #f6f5f1，深色 #1b1e1d。
func windowBackgroundColour() *options.RGBA {
	if systemIsDark() {
		return &options.RGBA{R: 27, G: 30, B: 29, A: 255}
	}
	return &options.RGBA{R: 246, G: 245, B: 241, A: 255}
}

// autostartRequested 判断这次是不是登录项拉起的启动。
func autostartRequested() bool {
	for _, arg := range os.Args[1:] {
		if arg == "--autostart" {
			return true
		}
	}
	return false
}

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
		// 登录项拉起的启动不弹窗口：网关在后台跑起来就够了，
		// 用户想看界面可以从托盘点开。
		StartHidden:      autostartRequested(),
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: windowBackgroundColour(),
		Mac: &mac.Options{
			// 透明无标题 + 内容铺满整窗：侧栏背景 seamless 融入标题栏。
			// 系统交通灯会被藏掉（见 window_darwin.go）：透明标题栏窗口里原生按钮
			// 始终会被画出来（失焦时是很淡的灰影，聚焦时是实心红黄绿），
			// 界面改为自绘窗口按钮，任何时候都在，原生那层藏掉避免两层并存。
			DisableZoom: false,
			TitleBar: &mac.TitleBar{
				TitlebarAppearsTransparent: true,
				HideTitle:                  true,
				FullSizeContent:            true,
				UseToolbar:                 false,
				HideToolbarSeparator:       true,
			},
		},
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
