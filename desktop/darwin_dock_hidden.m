#import <AppKit/AppKit.h>

// Wails 的 AppDelegate 在 applicationWillFinishLaunching 中设置 Regular；
// 这里在 OnStartup 回调（applicationDidFinishLaunching 之后）切回 accessory，
// 以隐藏 Dock 图标，同时保留菜单栏托盘与可显示的主窗口。
void setAccessoryActivationPolicy(void) {
    [[NSApplication sharedApplication] setActivationPolicy:NSApplicationActivationPolicyAccessory];
}
