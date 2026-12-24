//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>

static void setAccessoryActivationPolicy(void) {
    [[NSApplication sharedApplication] setActivationPolicy:NSApplicationActivationPolicyAccessory];
}
*/
import "C"

// hideDockIconOnDarwin 在 AppDelegate 设置 Regular 策略之后把应用切换为 accessory：
// 关闭窗口后 Dock 不再显示图标，主窗口仍可显示，菜单栏托盘与后台网关继续运行。
func hideDockIconOnDarwin() {
	C.setAccessoryActivationPolicy()
}
