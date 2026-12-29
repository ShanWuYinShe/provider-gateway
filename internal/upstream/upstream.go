package upstream

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"providergateway/internal/config"
)

func newTransport(proxy func(*http.Request) (*url.URL, error)) *http.Transport {
	return &http.Transport{
		Proxy:                 proxy,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 120 * time.Second,
	}
}

// switchableTransport 通过原子指针切换底层 Transport，
// 让代理热更新与进行中的流式请求无数据竞争。
type switchableTransport struct {
	current atomic.Pointer[http.Transport]
}

func (t *switchableTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.current.Load().RoundTrip(req)
}

func (t *switchableTransport) CloseIdleConnections() {
	t.current.Load().CloseIdleConnections()
}

var activeTransport = &switchableTransport{}

// Client 是上游 HTTP 客户端。不设总超时：流式请求以 context 控制生命周期。
var Client = &http.Client{
	Transport: activeTransport,
}

func init() {
	activeTransport.current.Store(newTransport(http.ProxyFromEnvironment))
}

var (
	proxyStrMu sync.RWMutex
	proxyStr   string
)

// SetProxy 统一设置所有上游请求使用的 HTTP 代理；raw 为空表示走系统环境代理。
// 热切换时保留进行中的流式请求，只关闭旧 transport 的空闲连接。
func SetProxy(raw string) error {
	clean, _, err := config.ValidateProxyURL(raw)
	if err != nil {
		return err
	}
	proxy := http.ProxyFromEnvironment
	if clean != "" {
		u, _ := url.Parse(clean)
		parsed := u
		proxy = func(*http.Request) (*url.URL, error) { return parsed, nil }
	}
	old := activeTransport.current.Swap(newTransport(proxy))
	if old != nil {
		old.CloseIdleConnections()
	}
	proxyStrMu.Lock()
	proxyStr = clean
	proxyStrMu.Unlock()
	return nil
}

// ProxyURL 返回当前生效的显式代理配置（仅用于状态展示）。
func ProxyURL() string {
	proxyStrMu.RLock()
	defer proxyStrMu.RUnlock()
	return proxyStr
}

func Do(ctx context.Context, method, url string, headers map[string]string, body []byte) (*http.Response, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return Client.Do(req)
}
