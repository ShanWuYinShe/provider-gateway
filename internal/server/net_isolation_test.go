package server

import (
	"testing"

	"providergateway/internal/testutil"
)

// 测试进程不允许访问公网（原因见 main_test.go）。
//
// 目录发现是后台 goroutine，渠道配置一旦带上真实上游的 ModelsURL 就会直连出去；
// 线上目录自己还在变，断言碰上就会飘。这条断言锁住那道隔离。
func TestUpstreamCannotReachPublicInternet(t *testing.T) {
	testutil.AssertNoPublicNetwork(t, "https://api.deepseek.com/models")
}
