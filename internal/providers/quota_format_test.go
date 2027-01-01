package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"providergateway/internal/config"
)

func customQuotaRuntime(t *testing.T, body string, qf *config.QuotaFormat) *Runtime {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
	}))
	t.Cleanup(up.Close)
	return &Runtime{Name: "acme", Type: "custom", Cfg: config.ProviderConfig{
		Type: "custom", Protocols: []string{"openai"}, QuotaURL: up.URL, QuotaFormat: qf, APIKey: "k",
	}}
}

func TestCustomQuotaFormatParsesAndDerives(t *testing.T) {
	qf := &config.QuotaFormat{
		Label: "月度额度", Unit: "USD",
		Total: "data.limit", Used: "data.used", ResetsAt: "data.reset_at",
		Unlimited: "data.unlimited",
		Values:    map[string]string{"plan": "data.plan", "window": "data.window.name"},
	}
	rt := customQuotaRuntime(t, `{"data":{"limit":"20.00","used":5.5,"reset_at":"2026-01-01T00:00:00Z","unlimited":false,"plan":"pro","window":{"name":"monthly"}}}`, qf)
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Kind != "custom" || res.Error != "" {
		t.Fatalf("result = %+v", res)
	}
	d, ok := res.Details.(*CustomQuotaDetails)
	if !ok || d.Quota == nil || d.Body == nil {
		t.Fatalf("details = %#v", res.Details)
	}
	q := d.Quota
	if q.Total == nil || *q.Total != 20 || q.Used == nil || *q.Used != 5.5 || q.Remaining == nil || *q.Remaining != 14.5 {
		t.Fatalf("numeric fields = %+v", q)
	}
	if q.Unlimited == nil || *q.Unlimited || q.ResetsAt != "2026-01-01T00:00:00Z" {
		t.Fatalf("bool/time fields = %+v", q)
	}
	if q.Label != "月度额度" || q.Unit != "USD" || q.Values["plan"] != "pro" || q.Values["window"] != "monthly" {
		t.Fatalf("label/values = %+v", q)
	}
	if !strings.Contains(res.Summary, "剩余 14.5 USD") || !strings.Contains(res.Summary, "已用 5.5 / 20 USD") || !strings.Contains(res.Summary, "重置于 2026-01-01T00:00:00Z") {
		t.Fatalf("summary = %q", res.Summary)
	}
}

func TestCustomQuotaFormatRemainingArrayPath(t *testing.T) {
	rt := customQuotaRuntime(t, `{"data":{"balances":[{"remaining":3.25}]}}`, &config.QuotaFormat{
		Unit: "credits", Remaining: "data.balances[0].remaining",
	})
	res := rt.QueryQuota(context.Background())
	d := res.Details.(*CustomQuotaDetails)
	if res.Status != QuotaStatusOK || d.Quota == nil || d.Quota.Remaining == nil || *d.Quota.Remaining != 3.25 {
		t.Fatalf("result = %+v details=%#v", res, res.Details)
	}
	if res.Summary != "剩余 3.25 credits" {
		t.Fatalf("summary = %q", res.Summary)
	}
}

func TestCustomQuotaFormatNullAndDerivation(t *testing.T) {
	rt := customQuotaRuntime(t, `{"data":{"limit":null,"used":5,"remaining":7}}`, &config.QuotaFormat{
		Unit: "USD", Total: "data.limit", Used: "data.used", Remaining: "data.remaining",
	})
	res := rt.QueryQuota(context.Background())
	q := res.Details.(*CustomQuotaDetails).Quota
	if res.Status != QuotaStatusOK || q == nil || q.Total == nil || *q.Total != 12 || q.Used == nil || *q.Used != 5 || q.Remaining == nil || *q.Remaining != 7 {
		t.Fatalf("derived result = %+v quota=%+v", res, q)
	}
}

func TestCustomQuotaFormatUnlimited(t *testing.T) {
	rt := customQuotaRuntime(t, `{"data":{"is_unlimited":true}}`, &config.QuotaFormat{
		Unlimited: "data.is_unlimited",
	})
	res := rt.QueryQuota(context.Background())
	q := res.Details.(*CustomQuotaDetails).Quota
	if res.Status != QuotaStatusOK || q == nil || q.Unlimited == nil || !*q.Unlimited || res.Summary != "无限" {
		t.Fatalf("unlimited result = %+v q=%+v", res, q)
	}
}

func TestCustomQuotaFormatErrors(t *testing.T) {
	cases := []struct {
		name, body string
		qf         *config.QuotaFormat
		want       string
	}{
		{"missing path", `{"data":{}}`, &config.QuotaFormat{Remaining: "data.balance"}, "remaining: JSON path \"data.balance\" not found"},
		{"not a number", `{"data":{"balance":"lots"}}`, &config.QuotaFormat{Remaining: "data.balance"}, "is not a finite number"},
		{"not a bool", `{"data":{"unlimited":"maybe"}}`, &config.QuotaFormat{Unlimited: "data.unlimited"}, "is not a boolean"},
		{"non json", `plain text`, &config.QuotaFormat{Remaining: "data.balance"}, "not valid JSON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt := customQuotaRuntime(t, tc.body, tc.qf)
			res := rt.QueryQuota(context.Background())
			if res.Status != QuotaStatusError || !strings.Contains(res.Error, tc.want) {
				t.Fatalf("result = %+v (want error containing %q)", res, tc.want)
			}
			d, ok := res.Details.(*CustomQuotaDetails)
			if !ok || d.Quota != nil || d.HTTPStatus != 200 {
				t.Fatalf("error should keep raw details for debugging: %#v", res.Details)
			}
			if tc.name == "missing path" && d.Body == nil {
				t.Fatal("error should keep body")
			}
			if tc.name == "non json" && d.Raw != "plain text" {
				t.Fatalf("error should keep raw: %#v", d)
			}
		})
	}
}

// TestCustomQuotaFormatOptionalSkipsMissingFields 验证 optional 模式：
// 响应里没有的字段按「未提供」跳过，而不是让整条额度解析失败（套餐型厂商必备）。
func TestCustomQuotaFormatOptionalSkipsMissingFields(t *testing.T) {
	qf := &config.QuotaFormat{
		Label: "Step Plan 额度", Unit: "Credit", Optional: true,
		Total:     "quota.credit_buckets[0].total",
		Remaining: "quota.credit_buckets[0].remaining",
		Values:    map[string]string{"套餐名": "quota.plan.name"},
	}
	rt := customQuotaRuntime(t, `{"quota":{"credit_buckets":[],"plan":{"name":"pro"}}}`, qf)
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Error != "" {
		t.Fatalf("optional missing path should not fail: %+v", res)
	}
	q := res.Details.(*CustomQuotaDetails).Quota
	if q == nil {
		t.Fatalf("quota = %#v", res.Details)
	}
	if q.Total != nil || q.Remaining != nil {
		t.Fatalf("missing numeric fields should stay nil: %+v", q)
	}
	if q.Values["套餐名"] != "pro" {
		t.Fatalf("present values should survive: %+v", q.Values)
	}
}

// TestCustomQuotaFormatOptionalSkipsMissingWindow 验证 optional 模式下整条缺失的窗口会被跳过。
func TestCustomQuotaFormatOptionalSkipsMissingWindow(t *testing.T) {
	qf := &config.QuotaFormat{
		Label: "GLM 额度", Optional: true,
		Windows: []config.QuotaWindowFormat{
			{Label: "5 小时", Percent: "data.limits[0].percentage", ResetsAt: "data.limits[0].nextResetTime"},
			{Label: "每周", Percent: "data.limits[1].percentage", ResetsAt: "data.limits[1].nextResetTime"},
		},
	}
	rt := customQuotaRuntime(t, `{"data":{"limits":[{"percentage":12.5,"nextResetTime":1790550000000}]}}`, qf)
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK {
		t.Fatalf("optional missing window should not fail: %+v", res)
	}
	if len(res.Metrics) != 1 {
		t.Fatalf("metrics = %+v", res.Metrics)
	}
	m := res.Metrics[0]
	if m.Label != "5 小时" || m.Percent == nil || *m.Percent != 12.5 || m.ResetsAt != "1790550000000" {
		t.Fatalf("window metric = %+v", m)
	}
}

// TestCustomQuotaFormatStrictStillFailsOnMissingPath 保证用户自定义规则默认仍是严格模式：
// 路径写错要报错，方便自查，而不是静默显示「无额度」。
func TestCustomQuotaFormatStrictStillFailsOnMissingPath(t *testing.T) {
	rt := customQuotaRuntime(t, `{"quota":{}}`, &config.QuotaFormat{
		Remaining: "quota.credit_buckets[0].remaining",
	})
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusError || !strings.Contains(res.Error, "not found") {
		t.Fatalf("strict mode should fail: %+v", res)
	}
}

func TestCustomQuotaFormatAbsentKeepsLegacyBodyOnly(t *testing.T) {
	rt := customQuotaRuntime(t, `{"data":{"remaining":1}}`, nil)
	res := rt.QueryQuota(context.Background())
	d := res.Details.(*CustomQuotaDetails)
	if res.Status != QuotaStatusOK || d.Quota != nil || d.Body == nil {
		t.Fatalf("legacy custom quota details = %#v", res.Details)
	}
}

func TestCustomQuotaFormatThroughBuild(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models":
			io.WriteString(w, `{"data":[{"id":"m1"}]}`)
		case "/quota":
			io.WriteString(w, `{"data":{"balance_infos":[{"total_balance":"12.50"}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	cfg := &config.Config{Listen: "127.0.0.1:0", Providers: map[string]config.ProviderConfig{
		"acme": {Type: "custom", BaseURL: up.URL, Protocols: []string{"openai"}, ModelsURL: up.URL + "/models", QuotaURL: up.URL + "/quota",
			QuotaFormat: &config.QuotaFormat{Label: "账户余额", Unit: "CNY", Remaining: "data.balance_infos[0].total_balance"}},
	}}
	reg, runtimes, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	waitForModel(t, reg, "acme/m1")
	res := runtimes["acme"].QueryQuota(context.Background())
	d, ok := res.Details.(*CustomQuotaDetails)
	if res.Status != QuotaStatusOK || !ok || d.Quota == nil || d.Quota.Remaining == nil || *d.Quota.Remaining != 12.5 {
		t.Fatalf("built custom quotaFormat result = %#v details=%#v", res, res.Details)
	}
	if res.Summary != "账户余额：剩余 12.5 CNY" {
		t.Fatalf("summary = %q", res.Summary)
	}
}

func TestCustomQuotaWindowsFormat(t *testing.T) {
	qf := &config.QuotaFormat{
		Label:   "多窗口",
		Compact: true,
		Windows: []config.QuotaWindowFormat{
			{Label: "5 小时", Percent: "limits[0].used", Status: "limits[0].status", ResetsAt: "limits[0].reset"},
			{Label: "每周", Percent: "limits[1].used", Status: "limits[1].status"},
		},
	}
	rt := customQuotaRuntime(t, `{"limits":[{"used":"105","status":"rate-limited","reset":"2026-12-25T06:00:00Z"},{"used":42}]}`, qf)
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || len(res.Metrics) != 2 {
		t.Fatalf("windows result = %+v", res)
	}
	if res.Metrics[0].Percent == nil || *res.Metrics[0].Percent != 100 || res.Metrics[0].Status != "rate-limited" || res.Metrics[0].ResetsAt != "2026-12-25T06:00:00Z" {
		t.Fatalf("clamped/limited window = %+v", res.Metrics[0])
	}
	if res.Metrics[1].Percent == nil || *res.Metrics[1].Percent != 42 || res.Metrics[1].Status != "" {
		t.Fatalf("missing optional window fields = %+v", res.Metrics[1])
	}
}
