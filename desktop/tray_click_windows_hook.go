//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	advapi32                     = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW            = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW         = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey              = advapi32.NewProc("RegCloseKey")
	procGetWindowLongPtrW        = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW        = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW          = user32.NewProc("CallWindowProcW")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetCurrentProcessId      = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentProcessId")

	originalTrayWndProc uintptr
)

const (
	HKEY_CURRENT_USER = 0x80000001
	KEY_READ          = 0x20019
	GWL_WNDPROC       = ^uintptr(3) // -4
	WM_RBUTTONUP      = 0x0205
	WM_LBUTTONUP      = 0x0202
)

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func windowClassName(hwnd uintptr) string {
	var buf [256]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

// findTrayWindow 通过 Explorer 的 TrayNotifyWnd 与当前进程 PID 定位通知区域隐藏窗口。
func findTrayWindow() uintptr {
	var hShell uintptr
	_, _, _ = procRegOpenKeyExW.Call(HKEY_CURRENT_USER,
		uintptr(unsafe.Pointer(utf16Ptr(`Software\Microsoft\Windows\CurrentVersion\Explorer\TrayNotify`))),
		0, KEY_READ, uintptr(unsafe.Pointer(&hShell)))
	if hShell != 0 {
		defer procRegCloseKey.Call(hShell)
		var buf [512]byte
		size := uint32(len(buf))
		_, _, _ = procRegQueryValueExW.Call(hShell, uintptr(unsafe.Pointer(utf16Ptr("TrayNotifyWnd"))), 0, 0,
			uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if v := parseUTF16Z(buf[:size]); v != "" {
			if hwnd := parseHexUint(v); hwnd != 0 {
				return hwnd
			}
		}
	}
	var pid uint32
	_, _, _ = procGetCurrentProcessId.Call()
	return findWindowByPID(uint32(pid))
}

func findWindowByPID(pid uint32) uintptr {
	found := uintptr(0)
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var wpid uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
		if wpid == pid && windowClassName(hwnd) == "SystrayClass" {
			found = hwnd
			return 0
		}
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	return found
}

func parseUTF16Z(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		v := uint16(b[i]) | uint16(b[i+1])<<8
		if v == 0 {
			break
		}
		u = append(u, v)
	}
	return syscall.UTF16ToString(u)
}

func parseHexUint(s string) uintptr {
	var v uintptr
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			v = v*16 + uintptr(c-'0')
		case c >= 'a' && c <= 'f':
			v = v*16 + uintptr(c-'a'+10)
		case c >= 'A' && c <= 'F':
			v = v*16 + uintptr(c-'A'+10)
		default:
			if v != 0 {
				return v
			}
			v = 0
		}
	}
	return v
}

// installTrayWndProcHook 替换通知区域隐藏窗口的消息过程，拦截 WM_RBUTTONUP /
// WM_LBUTTONUP 发给托盘控制器，阻止 systray 默认左键弹菜单。
func installTrayWndProcHook() {
	hwnd := findTrayWindow()
	if hwnd == 0 {
		return
	}
	orig, _, _ := procGetWindowLongPtrW.Call(hwnd, GWL_WNDPROC)
	if orig == 0 {
		return
	}
	originalTrayWndProc = orig
	cb := syscall.NewCallback(func(h uintptr, msg uintptr, wParam uintptr, lParam uintptr) uintptr {
		switch msg {
		case WM_RBUTTONUP, WM_LBUTTONUP:
			select {
			case trayClicks <- trayMouseMessage{lParam: lParam}:
			default:
			}
			return 0
		default:
			// WM_COMMAND 等其余消息（含托盘菜单点击）继续交给 systray 默认处理。
		}
		res, _, _ := procCallWindowProcW.Call(originalTrayWndProc, h, msg, wParam, lParam)
		return res
	})
	procSetWindowLongPtrW.Call(hwnd, GWL_WNDPROC, cb)
}
