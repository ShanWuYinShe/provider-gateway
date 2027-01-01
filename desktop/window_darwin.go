//go:build darwin

package main

import "context"

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#import <dispatch/dispatch.h>

// 找到应用主窗口：优先 key window，其次 main window，最后第一个可见窗口。
static NSWindow *pg_main_window(void) {
    NSWindow *win = [[NSApplication sharedApplication] keyWindow];
    if (win == nil) {
        win = [[NSApplication sharedApplication] mainWindow];
    }
    if (win == nil) {
        for (NSWindow *candidate in [[NSApplication sharedApplication] windows]) {
            if ([candidate isVisible]) {
                win = candidate;
                break;
            }
        }
    }
    return win;
}

// 隐藏系统交通灯：界面里自绘窗口按钮，隐藏原生按钮避免两套并存。
// 原生按钮还有更实际的问题——macOS 对透明标题栏窗口，失焦时根本不画这三个按钮，
// 用户会以为按钮消失（Electron 为此自建了 WindowButtonsProxy）。
static void pg_hide_native_buttons(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSWindow *win = pg_main_window();
        if (win == nil) return;
        [[win standardWindowButton:NSWindowCloseButton] setHidden:YES];
        [[win standardWindowButton:NSWindowMiniaturizeButton] setHidden:YES];
        [[win standardWindowButton:NSWindowZoomButton] setHidden:YES];
    });
}

// 收进托盘：与系统关闭按钮在 HideWindowOnClose 下的行为一致（隐藏应用，后台继续跑网关）。
static void pg_hide_app(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp hide:nil];
    });
}

// Dock 图标：窗口打开=Regular（显示图标），窗口关闭=Accessory（不显示图标）。
// 只跟窗口开没打开有关，与焦点、前后台无关。
static void pg_set_dock_visible(int visible) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSApplicationActivationPolicy policy = visible ? NSApplicationActivationPolicyRegular
                                                      : NSApplicationActivationPolicyAccessory;
        [[NSApplication sharedApplication] setActivationPolicy:policy];
    });
}

// 监听应用隐藏/显示：系统菜单关闭、Cmd+W、托盘等路径都会触发，
// Dock 图标必须跟着窗口开合走，不能只认我们自己的按钮。
static void pg_install_dock_observer(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSNotificationCenter *center = [NSNotificationCenter defaultCenter];
        [center addObserverForName:@"NSApplicationDidHideNotification"
                            object:nil
                             queue:[NSOperationQueue mainQueue]
                        usingBlock:^(NSNotification *note) {
            [[NSApplication sharedApplication] setActivationPolicy:NSApplicationActivationPolicyAccessory];
        }];
        [center addObserverForName:@"NSApplicationDidUnhideNotification"
                            object:nil
                             queue:[NSOperationQueue mainQueue]
                        usingBlock:^(NSNotification *note) {
            [[NSApplication sharedApplication] setActivationPolicy:NSApplicationActivationPolicyRegular];
        }];
    });
}
*/
import "C"

// hideNativeWindowButtons 隐藏系统交通灯，改用界面里自绘的窗口按钮。
func hideNativeWindowButtons() {
	C.pg_hide_native_buttons()
}

// hideWindowToTray 隐藏窗口（收进托盘继续运行）。
func hideWindowToTray(context.Context) {
	C.pg_hide_app()
}

// setDockIconVisible 控制 Dock 图标是否显示：只跟窗口开合有关，与焦点无关。
func setDockIconVisible(visible bool) {
	if visible {
		C.pg_set_dock_visible(1)
		return
	}
	C.pg_set_dock_visible(0)
}

// installDockObserver 监听应用隐藏/显示，把 Dock 图标和窗口开合对齐。
func installDockObserver() {
	C.pg_install_dock_observer()
}
