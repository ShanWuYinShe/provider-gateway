package server

import (
	"os"
	"testing"
)

// TestMain 让测试进程不许访问公网。
//
// 这个包里有用例会真的建 providers.NewRuntime —— 它会起目录发现的后台 goroutine，
// 建 runtime 的那一刻就立刻发一次请求。只要渠道配置带上真实上游的 ModelsURL
// （内置预设里就有好几个），单测就会连公网：线上目录自己还在变，断言碰上就会飘，
// CI 也会跟着第三方端点的抖动而红。
//
// 做法：把代理环境变量指向一个死端口。Go 的 http.ProxyFromEnvironment 不代理环回地址，
// 所以 httptest 的本地服务器照常可用，公网请求则立刻连接失败。
func TestMain(m *testing.M) {
	_ = os.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	_ = os.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	os.Exit(m.Run())
}
