//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procAppendMenu          = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
)

type winPoint struct {
	X, Y int32
}

// startTrayClickHandler 接管 Windows 通知区域图标点击：
// 右键弹出菜单，左键双击显示/隐藏主窗口，左键单击不动作。
func (t *trayController) startTrayClickHandler() {
	installTrayWndProcHook()
	go t.watchTrayClicks()
}

type trayMouseMessage struct {
	lParam uintptr
}

var trayClicks = make(chan trayMouseMessage, 16)

func (t *trayController) watchTrayClicks() {
	var tracker trayDoubleClickTracker
	for msg := range trayClicks {
		switch msg.lParam {
		case WM_RBUTTONUP:
			t.showTrayMenu()
		case WM_LBUTTONUP:
			if tracker.registerLeftClick() {
				t.toggleWindow()
			}
		}
	}
}

func (t *trayController) showTrayMenu() {
	t.menuMu.Lock()
	items := append([]trayMenuItem(nil), t.menuItems...)
	t.menuMu.Unlock()
	if len(items) == 0 {
		return
	}
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	for _, item := range items {
		const MF_STRING = 0x0000
		const MF_SEPARATOR = 0x0800
		const MF_GRAYED = 0x0001
		flags := uintptr(MF_STRING)
		if item.separator {
			flags = MF_SEPARATOR
		} else if item.disabled {
			flags |= MF_GRAYED
		}
		procAppendMenu.Call(menu, flags, uintptr(item.id), uintptr(unsafe.Pointer(utf16Ptr(item.title))))
	}
	var p winPoint
	if res, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); res == 0 {
		return
	}
	hwnd := findTrayWindow()
	if hwnd != 0 {
		procSetForegroundWindow.Call(hwnd)
	}
	const TPM_LEFTALIGN = 0x0000
	const TPM_BOTTOMALIGN = 0x0020
	const TPM_RETURNCMD = 0x0100
	cmd, _, _ := procTrackPopupMenu.Call(menu, TPM_LEFTALIGN|TPM_BOTTOMALIGN|TPM_RETURNCMD,
		uintptr(p.X), uintptr(p.Y), 0, hwnd, 0)
	if cmd != 0 {
		t.dispatchTrayMenu(uint32(cmd))
	}
}
