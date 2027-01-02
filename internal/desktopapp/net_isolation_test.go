package desktopapp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"providergateway/internal/upstream"
)

// 测试进程不允许访问公网（原因见 main_test.go 里设置代理环境变量那段注释）。
//
// 这条断言是那道隔离的唯一证据：隔离一旦失效，目录发现就会重新直连 opencode.ai
// 与 api.openai.com，把线上目录拉进单测。线上目录自己还在变（同一小时内从 44 个
// 模型变成 40 个），断言一旦碰上它就会飘；CI 也会跟着第三方端点的可用性而红。
func TestUpstreamCannotReachPublicInternet(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://opencode.ai/inference/go/openai/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "application/json")
	// 用应用自己发上游请求的那个 client：走的是同一条链路，隔离失效时它一定出得去。
	resp, err := upstream.Client.Do(req)
	if err == nil {
		resp.Body.Close()
		t.Fatal("测试进程仍能访问公网：内置渠道的目录发现会直连上游，断言会飘")
	}
}
