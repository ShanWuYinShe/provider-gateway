//go:build darwin

package main

import "context"

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#import <dispatch/dispatch.h>

// 找到本应用的 Wails 主窗口。
// 旧写法是 keyWindow → mainWindow → 第一个可见窗口，启动那一刻没能把原生按钮藏掉
// （具体是哪一条落空没有钉死），原生交通灯就和界面自绘的那套叠成了两层。
// 现在改成按窗口类名定位：Wails 建的窗口固定是 WailsWindow 子类，
// 与焦点、可见性都无关。
static NSWindow *pg_app_window(void) {
    Class wailsWindow = NSClassFromString(@"WailsWindow");
    if (wailsWindow != nil) {
        for (NSWindow *w in [[NSApplication sharedApplication] windows]) {
            if ([w isKindOfClass:wailsWindow]) {
                return w;
            }
        }
    }
    NSWindow *win = [[NSApplication sharedApplication] keyWindow];
    if (win == nil) {
        win = [[NSApplication sharedApplication] mainWindow];
    }
    return win;
}

// 藏掉窗口的系统交通灯（关闭 / 最小化 / 缩放）。
static void pg_hide_buttons_in(NSWindow *win) {
    if (win == nil) return;
    NSButton *buttons[3];
    buttons[0] = [win standardWindowButton:NSWindowCloseButton];
    buttons[1] = [win standardWindowButton:NSWindowMiniaturizeButton];
    buttons[2] = [win standardWindowButton:NSWindowZoomButton];
    for (int i = 0; i < 3; i++) {
        if (buttons[i] != nil) {
            [buttons[i] setHidden:YES];
        }
    }
}

static void pg_hide_native_buttons_now(void) {
    pg_hide_buttons_in(pg_app_window());
}

// 装上"再藏一次"的钩子：窗口每次拿到焦点、App 每次变活跃，
// AppKit 都可能把系统按钮重新摆出来，这些时机都要补藏一次。
static void pg_install_button_watcher(void) {
    NSNotificationCenter *center = [NSNotificationCenter defaultCenter];
    [center addObserverForName:@"NSWindowDidBecomeKeyNotification"
                        object:nil
                         queue:[NSOperationQueue mainQueue]
                    usingBlock:^(NSNotification *note) {
        // 只处理本应用的 WailsWindow：note.object 可能是托盘菜单之类的
        // 无边框窗口，对它们调 standardWindowButton: 没有意义。
        pg_hide_native_buttons_now();
    }];
    // 全屏进出是唯一可能让 AppKit 重建标题栏、而上面几条又覆盖不到的路径。
    [center addObserverForName:@"NSWindowDidEnterFullScreenNotification"
                        object:nil
                         queue:[NSOperationQueue mainQueue]
                    usingBlock:^(NSNotification *note) {
        pg_hide_native_buttons_now();
    }];
    [center addObserverForName:@"NSWindowDidExitFullScreenNotification"
                        object:nil
                         queue:[NSOperationQueue mainQueue]
                    usingBlock:^(NSNotification *note) {
        pg_hide_native_buttons_now();
    }];
    [center addObserverForName:@"NSApplicationDidBecomeActiveNotification"
                        object:nil
                         queue:[NSOperationQueue mainQueue]
                    usingBlock:^(NSNotification *note) {
        pg_hide_native_buttons_now();
    }];
    // 从托盘把窗口放回来时也补藏一次：这条路径不一定经过"拿到焦点"。
    [center addObserverForName:@"NSApplicationDidUnhideNotification"
                        object:nil
                         queue:[NSOperationQueue mainQueue]
                    usingBlock:^(NSNotification *note) {
        pg_hide_native_buttons_now();
    }];
}

// 隐藏系统交通灯：原生那套在透明标题栏窗口里始终会被画出来
//（失焦时是很淡的灰影，聚焦时是实心红黄绿），和界面自绘的那套叠在一起
// 就是"两层灯"。这里把原生那层藏掉，只留自绘那套。
static void pg_hide_native_buttons(void) {
    // 窗口操作必须在主线程：Wails 的 startup 回调不在主线程上，
    // 直接 setHidden: 会抛 "NSWindow geometry should only be modified on the main thread!"。
    // 先排一轮主队列：启动那会儿窗口可能还没建好/还没显示。
    dispatch_async(dispatch_get_main_queue(), ^{
        pg_hide_native_buttons_now();
    });
    // 再补一轮延迟的：等窗口真正出现。
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.4 * NSEC_PER_SEC)),
                   dispatch_get_main_queue(), ^{
        pg_hide_native_buttons_now();
    });
    pg_install_button_watcher();
}

// 收进托盘：与系统关闭按钮在 HideWindowOnClose 下的行为一致（隐藏应用，后台继续跑网关）。
// 读系统外观（深色 / 浅色）。
// NSUserDefaults 的 AppleInterfaceStyle 里存在 "Dark" 就是深色；没有这个键就是浅色。
// 不起 defaults 子进程：NSUserDefaults 直接读，省一次进程启动。
static int pg_system_is_dark(void) {
    NSUserDefaults *defaults = [NSUserDefaults standardUserDefaults];
    NSString *style = [defaults stringForKey:@"AppleInterfaceStyle"];
    return style != nil && [style caseInsensitiveCompare:@"Dark"] == NSOrderedSame ? 1 : 0;
}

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

// systemIsDark 系统当前是不是深色外观。
// 窗口底色要在 webview 出图前就定下来，所以只能在启动时读一次；
// 运行中切换系统外观时界面内的 CSS 会立刻跟随（matchMedia 监听），
// 窗口底色要等下次启动才同步 —— 但 webview 铺满整窗，底色基本看不见。
func systemIsDark() bool {
	return C.pg_system_is_dark() != 0
}

// hideNativeWindowButtons 隐藏系统交通灯，界面里改用自绘的窗口按钮。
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
