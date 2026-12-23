//go:build windows

package main

import (
	"testing"

	"github.com/wailsapp/go-webview2/webviewloader"
)

// 确保 Windows 构建使用新的 Go WebView2Loader，而不是已废弃的
// native_webview2loader（内嵌 Microsoft WebView2Loader.dll）。
func TestGoWebView2LoaderSelected(t *testing.T) {
	if !webviewloader.UsingGoWebview2Loader {
		t.Fatal("expected new Go WebView2Loader; native_webview2loader tag must not be set")
	}
}
