package main

import _ "embed"

// appIconPNG 是所有桌面窗口图标共同使用的源资源。
//
//go:embed build/appicon.png
var appIconPNG []byte
