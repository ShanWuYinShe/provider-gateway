package upstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSetProxyRoutesUpstreamClient(t *testing.T) {
	t.Cleanup(func() { _ = SetProxy("") })

	var gotPath string
	var gotProxyAuth string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.String()
		gotProxyAuth = r.Header.Get("Proxy-Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer proxy.Close()

	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxyURL.User = url.UserPassword("alice", "secret")
	if err := SetProxy(proxyURL.String()); err != nil {
		t.Fatal(err)
	}
	if ProxyURL() != proxyURL.String() {
		t.Fatalf("ProxyURL() = %q", ProxyURL())
	}

	resp, err := Do(context.Background(), http.MethodGet, "http://upstream.invalid/v1/models", nil, nil)
	if err != nil {
		t.Fatalf("Do through proxy: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if gotPath != "http://upstream.invalid/v1/models" {
		t.Fatalf("proxy received %q", gotPath)
	}
	if !strings.HasPrefix(gotProxyAuth, "Basic ") {
		t.Fatalf("missing Proxy-Authorization: %q", gotProxyAuth)
	}

	if err := SetProxy(""); err != nil {
		t.Fatal(err)
	}
	if ProxyURL() != "" {
		t.Fatalf("cleared ProxyURL() = %q", ProxyURL())
	}
}

func TestSetProxyRejectsInvalidURL(t *testing.T) {
	for _, raw := range []string{
		"ftp://127.0.0.1:1080",
		"http://",
		"http://user@127.0.0.1:1080",
		"://bad",
	} {
		if err := SetProxy(raw); err == nil {
			t.Errorf("SetProxy(%q) should fail", raw)
		}
	}
}

func TestSetProxyHotSwitchConcurrent(t *testing.T) {
	t.Cleanup(func() { _ = SetProxy("") })
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer proxy.Close()

	done := make(chan struct{})
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() {
			for j := 0; j < 20; j++ {
				req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:1/", nil)
				_, _ = Client.Transport.RoundTrip(req)
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 20; i++ {
		if err := SetProxy(proxy.URL); err != nil {
			errs <- err
		}
		if err := SetProxy(""); err != nil {
			errs <- err
		}
	}
	for i := 0; i < 4; i++ {
		<-done
	}
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
