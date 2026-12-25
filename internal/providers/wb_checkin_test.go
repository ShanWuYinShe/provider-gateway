package providers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"providergateway/internal/config"
)

func checkinTestRuntime(t *testing.T, name, base string, cred *wbCredential) *Runtime {
	t.Helper()
	t.Setenv("PROVIDER_GATEWAY_HOME", t.TempDir())
	pc := config.ProviderConfig{Type: "workbuddy", BaseURL: base}
	p := &workBuddyProvider{
		name:                name,
		cfg:                 pc,
		cred:                cred,
		meta:                map[string]wbModelMeta{},
		checkinBaseOverride: base,
	}
	return &Runtime{Name: name, Type: "workbuddy", BaseURL: base, Cfg: pc, wb: p}
}

func validCNCredential() *wbCredential {
	return &wbCredential{
		AccessToken:  "wb-token",
		RefreshToken: "rt-1",
		ExpiresAtMs:  time.Now().Add(time.Hour).UnixMilli(),
		Domain:       "www.workbuddy.cn",
		UID:          "uid-1",
		EnterpriseID: "ent-1",
	}
}

func TestWorkBuddyCheckinClaimsWithBillingHeaders(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	var headers http.Header
	var bodies []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		paths = append(paths, r.URL.Path)
		if headers == nil {
			headers = r.Header.Clone()
		}
		bodies = append(bodies, string(body))
		mu.Unlock()
		switch r.URL.Path {
		case "/v2/billing/meter/checkin-activity-status":
			io.WriteString(w, `{"code":0,"msg":"OK","data":{"active":true,"today_checked_in":false,"streak_days":4,"daily_credit":100,"today_credit":0}}`)
		case "/v2/billing/meter/daily-checkin":
			io.WriteString(w, `{"credit":100,"streak_days":5,"is_streak_day":false,"message":"签到成功"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()

	rt := checkinTestRuntime(t, "workbuddy", up.URL, validCNCredential())
	res, err := rt.Checkin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Provider != "workbuddy" || res.Status != CheckinStatusClaimed || res.Credit != 100 || res.StreakDays != 5 || res.DailyCredit != 100 {
		t.Fatalf("checkin result = %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	wantPaths := []string{"/v2/billing/meter/checkin-activity-status", "/v2/billing/meter/daily-checkin"}
	if strings.Join(paths, ",") != strings.Join(wantPaths, ",") {
		t.Fatalf("paths = %v, want %v", paths, wantPaths)
	}
	for _, body := range bodies {
		if body != "{}" {
			t.Fatalf("checkin body = %q, want {}", body)
		}
	}
	if headers.Get("Authorization") != "Bearer wb-token" || headers.Get("X-User-Id") != "uid-1" ||
		headers.Get("X-Enterprise-Id") != "ent-1" || headers.Get("X-Tenant-Id") != "ent-1" ||
		headers.Get("X-Domain") != "www.workbuddy.cn" || headers.Get("Content-Type") != "application/json" ||
		headers.Get("User-Agent") == "" {
		t.Fatalf("checkin headers = %#v", headers)
	}
}

func TestWorkBuddyCheckinSkipsClaimWhenAlreadyOrInactive(t *testing.T) {
	cases := []struct {
		name       string
		status     string
		wantStatus string
	}{
		{
			name:       "already",
			status:     `{"code":0,"data":{"active":true,"today_checked_in":true,"today_credit":100,"daily_credit":100,"streak_days":6}}`,
			wantStatus: CheckinStatusAlready,
		},
		{
			name:       "inactive",
			status:     `{"code":0,"data":{"active":false,"today_checked_in":false,"daily_credit":100}}`,
			wantStatus: CheckinStatusInactive,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var paths []string
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				if r.URL.Path != "/v2/billing/meter/checkin-activity-status" {
					t.Errorf("unexpected write request %s", r.URL.Path)
				}
				io.WriteString(w, tc.status)
			}))
			defer up.Close()
			rt := checkinTestRuntime(t, "workbuddy", up.URL, validCNCredential())
			res, err := rt.Checkin(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if res.Status != tc.wantStatus || len(paths) != 1 {
				t.Fatalf("result=%+v paths=%v", res, paths)
			}
		})
	}
}

func TestWorkBuddyCheckinClassifiesClaimRefusals(t *testing.T) {
	cases := []struct {
		name       string
		statusCode int
		body       string
		wantStatus string
	}{
		{
			name:       "already from 400 envelope",
			statusCode: http.StatusBadRequest,
			body:       `{"code":10001,"msg":"今天已签到，请明天再来","requestId":"r1"}`,
			wantStatus: CheckinStatusAlready,
		},
		{
			name:       "pending from 429",
			statusCode: http.StatusTooManyRequests,
			body:       `{"code":10001,"msg":"请求处理中，请勿重复操作"}`,
			wantStatus: CheckinStatusPending,
		},
		{
			name:       "ineligible",
			statusCode: http.StatusOK,
			body:       `{"code":1002,"msg":"当前账号不符合参与条件"}`,
			wantStatus: CheckinStatusIneligible,
		},
		{
			name:       "inactive",
			statusCode: http.StatusOK,
			body:       `{"code":1003,"msg":"活动已结束"}`,
			wantStatus: CheckinStatusInactive,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v2/billing/meter/checkin-activity-status":
					io.WriteString(w, `{"code":0,"data":{"active":true,"today_checked_in":false}}`)
				case "/v2/billing/meter/daily-checkin":
					w.WriteHeader(tc.statusCode)
					io.WriteString(w, tc.body)
				default:
					http.NotFound(w, r)
				}
			}))
			defer up.Close()
			rt := checkinTestRuntime(t, "workbuddy", up.URL, validCNCredential())
			res, err := rt.Checkin(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if res.Status != tc.wantStatus {
				t.Fatalf("status = %q, want %q (%+v)", res.Status, tc.wantStatus, res)
			}
		})
	}
}

func TestWorkBuddyCheckinSchemaDriftFailsBeforeClaim(t *testing.T) {
	var paths []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		io.WriteString(w, `{"code":0,"data":{"active":true}}`)
	}))
	defer up.Close()
	rt := checkinTestRuntime(t, "workbuddy", up.URL, validCNCredential())
	if _, err := rt.Checkin(context.Background()); err == nil || !strings.Contains(err.Error(), "today_checked_in") {
		t.Fatalf("schema drift err = %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("must not claim after incomplete status, paths = %v", paths)
	}
}

func TestWorkBuddyCheckinRefreshesUnauthorizedAndRetriesOnce(t *testing.T) {
	var mu sync.Mutex
	var authHeaders []string
	var refreshes int
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/billing/meter/checkin-activity-status":
			mu.Lock()
			authHeaders = append(authHeaders, r.Header.Get("Authorization"))
			mu.Unlock()
			if r.Header.Get("Authorization") == "Bearer wb-token" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			io.WriteString(w, `{"code":0,"data":{"active":false,"today_checked_in":false}}`)
		case "/v2/plugin/auth/token/refresh":
			mu.Lock()
			refreshes++
			mu.Unlock()
			if r.Header.Get("X-Refresh-Token") != "rt-1" {
				t.Errorf("refresh token header = %q", r.Header.Get("X-Refresh-Token"))
			}
			io.WriteString(w, `{"code":0,"data":{"accessToken":"fresh-token","refreshToken":"rt-2","expiresIn":3600}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	cred := validCNCredential()
	rt := checkinTestRuntime(t, "workbuddy", up.URL, cred)
	res, err := rt.Checkin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != CheckinStatusInactive {
		t.Fatalf("result = %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if refreshes != 1 || len(authHeaders) != 2 || authHeaders[0] != "Bearer wb-token" || authHeaders[1] != "Bearer fresh-token" {
		t.Fatalf("refresh=%d auth=%v", refreshes, authHeaders)
	}
	if got := rt.wb.cachedCredential(); got == nil || got.AccessToken != "fresh-token" || got.RefreshToken != "rt-2" {
		t.Fatalf("credential not updated: %+v", got)
	}
}

func TestWorkBuddyCheckinGlobalFallsBackWithoutV2(t *testing.T) {
	var paths []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.HasPrefix(r.URL.Path, "/v2/") {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case "/billing/meter/checkin-activity-status":
			io.WriteString(w, `{"code":0,"data":{"active":true,"today_checked_in":false,"daily_credit":100}}`)
		case "/billing/meter/daily-checkin":
			io.WriteString(w, `{"code":0,"data":{"credit":100,"streak_days":2}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	cred := &wbCredential{
		AccessToken: "ai-token",
		ExpiresAtMs: time.Now().Add(time.Hour).UnixMilli(),
		Domain:      "www.workbuddy.ai",
		UID:         "ai-uid",
	}
	rt := checkinTestRuntime(t, "workbuddy-ai", up.URL, cred)
	res, err := rt.Checkin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != CheckinStatusClaimed || res.Credit != 100 || res.StreakDays != 2 {
		t.Fatalf("result = %+v", res)
	}
	want := []string{
		"/v2/billing/meter/checkin-activity-status",
		"/billing/meter/checkin-activity-status",
		"/v2/billing/meter/daily-checkin",
		"/billing/meter/daily-checkin",
	}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
}

func TestWorkBuddyCheckinMissingClaimCreditRechecksStatus(t *testing.T) {
	var statusCalls int
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/billing/meter/checkin-activity-status":
			statusCalls++
			if statusCalls == 1 {
				io.WriteString(w, `{"code":0,"data":{"active":true,"today_checked_in":false}}`)
			} else {
				io.WriteString(w, `{"code":0,"data":{"active":true,"today_checked_in":true,"today_credit":100,"daily_credit":100,"streak_days":8}}`)
			}
		case "/v2/billing/meter/daily-checkin":
			json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	rt := checkinTestRuntime(t, "workbuddy", up.URL, validCNCredential())
	res, err := rt.Checkin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != CheckinStatusClaimed || res.Credit != 100 || res.StreakDays != 8 || statusCalls != 2 {
		t.Fatalf("result=%+v statusCalls=%d", res, statusCalls)
	}
}

func TestWorkBuddyCheckinRejectsNonWorkBuddyRuntime(t *testing.T) {
	rt := &Runtime{Name: "deepseek", Type: "custom"}
	if _, err := rt.Checkin(context.Background()); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Fatalf("unsupported err = %v", err)
	}
}
