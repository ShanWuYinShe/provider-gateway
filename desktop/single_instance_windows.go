//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const (
	providerGatewayMutexName = "Local\\ProviderGatewaySingleton"
	errorAlreadyExists       = 183 // ERROR_ALREADY_EXISTS
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procFindWindow          = user32.NewProc("FindWindowW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procIsIconic            = user32.NewProc("IsIconic")
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutex         = kernel32.NewProc("CreateMutexW")
)

// acquireSingleInstance 使用命名 Mutex 保证同一用户会话只运行一个桌面实例。
// 若已有实例，则唤起其窗口并返回 false。
func acquireSingleInstance() (bool, error) {
	name, err := syscall.UTF16PtrFromString(providerGatewayMutexName)
	if err != nil {
		return false, err
	}
	handle, _, callErr := procCreateMutex.Call(0, 1, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		return false, callErr
	}
	// syscall.LazyProc.Call 的最后一个返回值是 Win32 GetLastError，仅在 handle==0 时有效。
	if callErr == syscall.Errno(errorAlreadyExists) {
		focusExistingWindow()
		return false, nil
	}
	return true, nil
}

func focusExistingWindow() {
	title, err := syscall.UTF16PtrFromString("Provider Gateway")
	if err != nil {
		return
	}
	hwnd, _, _ := procFindWindow.Call(0, uintptr(unsafe.Pointer(title)))
	if hwnd == 0 {
		return
	}
	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		procShowWindow.Call(hwnd, 9) // SW_RESTORE
	} else {
		procShowWindow.Call(hwnd, 5) // SW_SHOW
	}
	procSetForegroundWindow.Call(hwnd)
}
