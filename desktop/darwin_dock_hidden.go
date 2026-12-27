//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#import <dispatch/dispatch.h>

static void scheduleAccessoryActivationPolicy(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [[NSApplication sharedApplication] setActivationPolicy:NSApplicationActivationPolicyAccessory];
    });
}
*/
import "C"

// hideDockIconOnDarwin 把应用切换为 accessory，使 Dock 和 Cmd-Tab 都不显示图标，
// 仅保留菜单栏托盘。Wails 在独立 goroutine 调用 OnStartup，而 AppKit 必须在主线程
// 操作；异步派发到主队列也确保执行顺序晚于 AppDelegate 设置的 Regular 策略。
func hideDockIconOnDarwin() {
	C.scheduleAccessoryActivationPolicy()
}
