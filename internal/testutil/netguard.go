// Package testutil 放测试专用的公共助手。
//
// 这里的助手只被 _test.go 引用，不会进入任何产物二进制。
package testutil

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"providergateway/internal/upstream"
)

// AssertNoPublicNetwork 断言当前测试进程访问不了公网。
//
// 用例为什么需要它：目录发现、额度抓取都是后台 goroutine，渠道配置一旦带上真实
// 上游的地址，单测就会连公网。线上目录自己还在变（几小时内从 44 个模型变成 40 个），
// 断言碰上它就会飘；CI 也会跟着第三方端点的可用性而红。
//
// 为什么要有正向对照：只断言「访问公网失败」的话，机器没网、客户端坏了、上游
// transport 被别的用例切成坏代理，都会同样通过 —— 那是假通过。所以先要求同一个
// client 能访问本地 httptest 服务器，确认客户端本身是好的，再断言公网够不着。
func AssertNoPublicNetwork(t *testing.T, publicURL string) {
	t.Helper()

	// 别的用例可能把上游 transport 切到显式代理（比如代理相关的用例）。这里先恢复
	// 默认的「走环境代理」，否则这条断言测的是上一个用例留下的状态。
	if err := upstream.SetProxy(""); err != nil {
		t.Fatalf("恢复默认代理失败: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer local.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, local.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := upstream.Client.Do(req)
	if err != nil {
		t.Fatalf("本地服务器都访问不了，「访问不了公网」不能算作隔离生效: %v", err)
	}
	resp.Body.Close()

	extReq, err := http.NewRequestWithContext(ctx, http.MethodGet, publicURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	extResp, err := upstream.Client.Do(extReq)
	if err == nil {
		extResp.Body.Close()
		t.Fatalf("测试进程仍能访问公网（%s）：渠道发现/额度抓取会直连上游，断言会飘", publicURL)
	}
}
