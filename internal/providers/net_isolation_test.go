package providers

import (
	"testing"

	"providergateway/internal/testutil"
)

// 测试进程不允许访问公网（原因见 main_test.go）。
//
// 这个包里有 Build() 建 runtime 的用例，会起目录发现的后台 goroutine；渠道地址一旦
// 是真实域名，单测就会连公网。这条断言锁住那道隔离。
func TestUpstreamCannotReachPublicInternet(t *testing.T) {
	testutil.AssertNoPublicNetwork(t, "https://api.deepseek.com/models")
}
