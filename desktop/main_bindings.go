//go:build bindings

package main

import (
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

// run 在 Wails 生成 bindings 阶段只声明绑定类型，不初始化核心、托盘或网关，
// 避免交叉编译时访问构建机上的用户配置、凭据与系统托盘。
func run() {
	_ = wails.Run(&options.App{
		Title:       "Provider Gateway",
		AssetServer: &assetserver.Options{Assets: assets},
		Bind:        []interface{}{&App{}},
	})
}
