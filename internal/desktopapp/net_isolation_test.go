package desktopapp

import (
	"testing"

	"providergateway/internal/testutil"
)

// 测试进程不允许访问公网（原因见 main_test.go 里设置代理环境变量那段注释）。
//
// 这条断言是那道隔离的唯一证据：隔离一旦失效，目录发现就会重新直连 opencode.ai
// 与 api.openai.com，把线上目录拉进单测。线上目录自己还在变（几小时内从 44 个
// 模型变成 40 个），断言一旦碰上它就会飘；CI 也会跟着第三方端点的可用性而红。
func TestUpstreamCannotReachPublicInternet(t *testing.T) {
	testutil.AssertNoPublicNetwork(t, "https://opencode.ai/inference/go/openai/v1/models")
}
