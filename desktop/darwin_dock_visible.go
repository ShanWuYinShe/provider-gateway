//go:build !darwin

package main

// 非 macOS 平台无需调整 Dock 激活策略。
func hideDockIconOnDarwin() {}
