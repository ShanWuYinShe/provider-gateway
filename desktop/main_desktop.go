//go:build !bindings

package main

import (
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"providergateway/internal/desktopapp"
)

func run() {
	ok, err := acquireSingleInstance()
	if err != nil {
		log.Printf("single instance check: %v", err)
	}
	if !ok {
		return
	}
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
		BackgroundColour:  &options.RGBA{R: 18, G: 20, B: 26, A: 1},
		OnStartup:         app.startup,
		OnShutdown:        app.shutdown,
		Bind:              []interface{}{app},
	})
	if err != nil {
		log.Fatalf("run wails app: %v", err)
	}
}
