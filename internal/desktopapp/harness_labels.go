package desktopapp

import "strings"

// DSH 的 profile 名是内部名，用户对不上号。
// 三个都用市面上通行的叫法，用户能直接对上自己用的那个 app：
//
//	web      → DSH 网页版
//	desktop  → DSH 桌面端
//	headless → DSH 命令行版（它就是 dsh 命令行跑一次就退出的那档，市面上通称 CLI）
//
// dshProfileDisplayName 把 profile 名翻成用户认得的名字。
// 只翻已知的这三个；自己建的 profile 原样显示——不猜。
func dshProfileDisplayName(profile string) string {
	switch strings.TrimSpace(profile) {
	case "web":
		return "DSH 网页版"
	case "desktop":
		return "DSH 桌面端"
	case "headless":
		return "DSH 命令行版"
	}
	return strings.TrimSpace(profile)
}

// harnessTargetDisplayName 给一个导出目标取界面上显示的名字。
// 标准 profile 用 app 名；其余（用户自己指过去的路径）仍是路径。
func harnessTargetDisplayName(t harnessTarget) string {
	if t.Kind == "profile" && t.Profile != "" {
		return dshProfileDisplayName(t.Profile)
	}
	return t.Label
}
