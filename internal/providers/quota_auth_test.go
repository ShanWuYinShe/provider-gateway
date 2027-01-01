package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"providergateway/internal/config"
)

// quotaAuthRuntime 造一个走自定义额度查询的运行时，auth 决定鉴权头写法。
func quotaAuthRuntime(t *testing.T, h http.HandlerFunc, qf *config.QuotaFormat, auth string) *Runtime {
	t.Helper()
	up := httptest.NewServer(h)
	t.Cleanup(up.Close)
	return &Runtime{Name: "acme", Type: "custom", Cfg: config.ProviderConfig{
		Type: "custom", Protocols: []string{"openai"}, QuotaURL: up.URL, QuotaFormat: qf, APIKey: "k", QuotaAuth: auth,
	}}
}

func TestCustomQuotaAuthRawSendsPlainKey(t *testing.T) {
	var got atomic.Value
	rt := quotaAuthRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("Authorization"))
		io.WriteString(w, `{"data":{"remaining":12}}`)
	}, &config.QuotaFormat{Remaining: "data.remaining"}, "raw")
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK {
		t.Fatalf("result = %+v", res)
	}
	if v, _ := got.Load().(string); v != "k" {
		t.Fatalf("authorization = %q, want raw key", v)
	}
}

func TestCustomQuotaAuthDefaultsToBearer(t *testing.T) {
	var got atomic.Value
	rt := quotaAuthRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("Authorization"))
		io.WriteString(w, `{"data":{"remaining":12}}`)
	}, &config.QuotaFormat{Remaining: "data.remaining"}, "")
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK {
		t.Fatalf("result = %+v", res)
	}
	if v, _ := got.Load().(string); v != "Bearer k" {
		t.Fatalf("authorization = %q, want bearer key", v)
	}
}

// auto 模式：Bearer 被拒后改用裸 key 重试一次。
func TestCustomQuotaAuthAutoFallsBackToRaw(t *testing.T) {
	var calls atomic.Int32
	rt := quotaAuthRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "k" {
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{"code":1000,"msg":"身份验证失败。","success":false}`)
			return
		}
		io.WriteString(w, `{"data":{"remaining":12}}`)
	}, &config.QuotaFormat{Remaining: "data.remaining"}, "auto")
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK {
		t.Fatalf("auto fallback should succeed: %+v", res)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("calls = %d, want 2 (bearer then raw)", n)
	}
}

// auto 模式不能把一次成功的查询变成失败：响应体里出现 code:1000、msg 含 token 等
// 「像鉴权失败」的特征时，只要这次请求本身是成功的（有额度、没有 success:false），
// 就必须直接用这次结果，不能换写法重发一次。
func TestCustomQuotaAutoKeepsSuccessfulResponse(t *testing.T) {
	var calls atomic.Int32
	rt := quotaAuthRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"code":1000,"msg":"token bucket ok","data":{"remaining":12}}`)
	}, &config.QuotaFormat{Remaining: "data.remaining"}, "auto")
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK {
		t.Fatalf("successful response must not fail: %+v", res)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("calls = %d, want 1 (no retry on success)", n)
	}
	q := res.Details.(*CustomQuotaDetails).Quota
	if q == nil || q.Remaining == nil || *q.Remaining != 12 {
		t.Fatalf("quota = %+v", q)
	}
}

// HTTP 200 + success:false 也要算失败，不能当成「查到了但没额度」。
func TestCustomQuotaBusinessErrorIsReported(t *testing.T) {
	rt := quotaAuthRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"code":1000,"msg":"身份验证失败。","success":false}`)
	}, &config.QuotaFormat{Remaining: "data.remaining", Optional: true}, "raw")
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusError {
		t.Fatalf("business error should fail: %+v", res)
	}
	if !strings.Contains(res.Error, "quota endpoint error") || !strings.Contains(res.Error, "身份验证失败。") {
		t.Fatalf("error = %q", res.Error)
	}
	d, ok := res.Details.(*CustomQuotaDetails)
	if !ok || d.Body == nil {
		t.Fatalf("business error should keep body for debugging: %#v", res.Details)
	}
}
