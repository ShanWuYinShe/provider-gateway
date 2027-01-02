package server

import (
	"context"
	"net/http"
	"testing"
	"time"

	"providergateway/internal/upstream"
)

// 测试进程不允许访问公网（原因见 main_test.go）。
//
// 目录发现是后台 goroutine，渠道配置一旦带上真实上游的 ModelsURL 就会直连出去；
// 线上目录自己还在变，断言碰上就会飘。这条断言锁住那道隔离。
func TestUpstreamCannotReachPublicInternet(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.deepseek.com/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := upstream.Client.Do(req)
	if err == nil {
		resp.Body.Close()
		t.Fatal("测试进程仍能访问公网：目录发现会直连上游，断言会飘")
	}
}
