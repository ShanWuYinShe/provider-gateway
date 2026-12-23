//go:build !windows

package main

// 非 Windows 平台暂不限制多实例。
func acquireSingleInstance() (bool, error) { return true, nil }
