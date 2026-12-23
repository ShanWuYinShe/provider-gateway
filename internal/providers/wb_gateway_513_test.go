package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"providergateway/internal/config"
)

func TestWorkBuddyCnGatewayDetectionAndBases(t *testing.T) {
	cases := []struct {
		domain  string
		current bool
		base    string
	}{
		{"www.workbuddy.cn", true, wbCNGatewayBase},
		{"workbuddy.cn", true, wbCNGatewayBase},
		{"staging.workbuddy.cn", true, "https://staging.workbuddy.cn"},
		{"www.codebuddy.cn", false, wbCNBillingBase},
		{"", false, wbCNBillingBase},
		{"www.workbuddy.ai", false, wbGlobalBase},
	}
	p := newTestWB(t, "workbuddy")
	for _, tc := range cases {
		c := &wbCredential{Domain: tc.domain}
		if got := c.usesCnGateway(); got != tc.current {
			t.Fatalf("domain %q usesCnGateway=%v want %v", tc.domain, got, tc.current)
		}
		wantChatBase, wantBillingBase := tc.base, tc.base
		if !tc.current && tc.domain != "www.workbuddy.ai" {
			wantChatBase = wbCNChatBase
			wantBillingBase = wbCNBillingBase
		}
		if got := p.chatBaseFor(c); got != wantChatBase {
			t.Fatalf("domain %q chatBase=%q want %q", tc.domain, got, wantChatBase)
		}
		if got := p.billingBaseFor(c); got != wantBillingBase {
			t.Fatalf("domain %q billingBase=%q want %q", tc.domain, got, wantBillingBase)
		}
	}
}

func TestWorkBuddy513CatalogHeadersAndAppDocument(t *testing.T) {
	var gotPath, gotUA, gotIDE, gotProduct, gotDomain, gotPrivate string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUA = r.Header.Get("User-Agent")
		gotIDE = r.Header.Get("X-IDE-Type")
		gotProduct = r.Header.Get("X-Product")
		gotDomain = r.Header.Get("X-Domain")
		gotPrivate = r.Header.Get("X-Private-Data")
		io.WriteString(w, `{"code":0,"msg":"ok","data":{
			"models":[{"id":"hy4std","maxInputTokens":960000,"maxOutputTokens":64000,"contextWindow":{"defaultLength":300000,"supportedLengths":[300000,600000,960000]}}],
			"agents":[{"name":"cli","models":["hy4std"]}],
			"modelPromotions":[] } }`)
	}))
	defer up.Close()
	p, err := newWorkBuddyProvider("workbuddy", config.ProviderConfig{BaseURL: up.URL})
	if err != nil {
		t.Fatal(err)
	}
	cred := &wbCredential{AccessToken: "tok", Domain: "www.workbuddy.cn", UID: "u1"}
	models, _, err := p.fetchCatalog(context.Background(), cred)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v3/config" || gotUA != wbCNClientUA || gotIDE != "WorkBuddy" || gotProduct != "SaaS" || gotDomain != "www.workbuddy.cn" || gotPrivate != "true" {
		t.Fatalf("headers path=%q ua=%q ide=%q product=%q domain=%q private=%q", gotPath, gotUA, gotIDE, gotProduct, gotDomain, gotPrivate)
	}
	if len(models) != 1 || models[0].ContextWindow != 960000 {
		t.Fatalf("app document catalog = %+v", models)
	}
}

func TestWorkBuddy513ChatHeaders(t *testing.T) {
	p := newTestWB(t, "workbuddy")
	p.cred = &wbCredential{AccessToken: "tok", Domain: "www.workbuddy.cn", UID: "u1"}
	req, _ := http.NewRequest(http.MethodPost, "https://www.workbuddy.cn/v2/chat/completions", nil)
	p.applyHeaders(req, "s1", nil)
	for k, want := range map[string]string{
		"User-Agent":          wbCNClientUA,
		"X-IDE-Type":          "WorkBuddy",
		"X-IDE-Version":       wbCNAppVersion,
		"X-User-Id":           "u1",
		"X-Domain":            "www.workbuddy.cn",
		"X-Private-Data":      "true",
		"X-Codebuddy-Request": "1",
		"Origin":              wbCNGatewayBase,
		"Authorization":       "Bearer tok",
	} {
		if got := req.Header.Get(k); got != want {
			t.Fatalf("header %s = %q, want %q", k, got, want)
		}
	}
}

func TestWorkBuddy513RefreshHeadersAndBody(t *testing.T) {
	var gotSource, gotRefresh, gotUA, gotDomain, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSource = r.Header.Get("X-Auth-Refresh-Source")
		gotRefresh = r.Header.Get("X-Refresh-Token")
		gotUA = r.Header.Get("User-Agent")
		gotDomain = r.Header.Get("X-Domain")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		io.WriteString(w, `{"code":0,"msg":"ok","data":{"accessToken":"new-tok","refreshToken":"rt2","expiresIn":3600}}`)
	}))
	defer srv.Close()
	p, _ := newWorkBuddyProvider("workbuddy", config.ProviderConfig{BaseURL: srv.URL})
	cred := &wbCredential{AccessToken: "old", RefreshToken: "rt1", Domain: "www.workbuddy.cn", UID: "u1"}
	if err := p.doRefresh(cred, false); err != nil {
		t.Fatal(err)
	}
	if gotSource != "plugin" || gotRefresh != "rt1" || gotUA != wbCNClientUA || gotDomain != "www.workbuddy.cn" || gotBody != "{}" {
		t.Fatalf("refresh source=%q token=%q ua=%q domain=%q body=%q", gotSource, gotRefresh, gotUA, gotDomain, gotBody)
	}
	if cred.AccessToken != "new-tok" {
		t.Fatalf("access token not updated: %+v", cred)
	}
}

func TestWorkBuddy401ForcesRefreshAndReplaysOnce(t *testing.T) {
	var catalogCalls, refreshCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3/config":
			atomic.AddInt32(&catalogCalls, 1)
			if r.Header.Get("Authorization") == "Bearer stale-at" {
				w.WriteHeader(http.StatusUnauthorized)
				io.WriteString(w, "<html>401 Unauthorized</html>")
				return
			}
			io.WriteString(w, `{"code":0,"msg":"ok","data":{"models":[{"id":"hy4std","maxInputTokens":960000,"maxOutputTokens":64000}],"agents":[{"name":"cli","models":["hy4std"]}]}}`)
		case "/v2/plugin/auth/token/refresh":
			atomic.AddInt32(&refreshCalls, 1)
			if r.Header.Get("X-Refresh-Token") != "rt-1" || r.Header.Get("X-Auth-Refresh-Source") != "plugin" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			io.WriteString(w, `{"code":0,"msg":"ok","data":{"accessToken":"fresh-at","refreshToken":"rt-2","expiresIn":3600}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	p, _ := newWorkBuddyProvider("workbuddy", config.ProviderConfig{BaseURL: srv.URL})
	now := time.Now().UnixMilli()
	p.cred = &wbCredential{AccessToken: "stale-at", RefreshToken: "rt-1", ExpiresAtMs: now + 60*60*1000, Domain: "www.workbuddy.cn"}
	models, _, err := p.fetchCatalogWithRefresh(context.Background(), p.cred)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || atomic.LoadInt32(&catalogCalls) != 2 || atomic.LoadInt32(&refreshCalls) != 1 {
		t.Fatalf("models=%d catalogCalls=%d refreshCalls=%d", len(models), catalogCalls, refreshCalls)
	}
	if p.cred.AccessToken != "fresh-at" || p.cred.RefreshToken != "rt-2" {
		t.Fatalf("credential not rotated: %+v", p.cred)
	}
}

func TestWorkBuddy401RefreshFailureFailsLoudly(t *testing.T) {
	var refreshCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "refresh") {
			atomic.AddInt32(&refreshCalls, 1)
			io.WriteString(w, `{"code":40103,"msg":"refresh token revoked","data":{}}`)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	p, _ := newWorkBuddyProvider("workbuddy", config.ProviderConfig{BaseURL: srv.URL})
	now := time.Now().UnixMilli()
	p.cred = &wbCredential{AccessToken: "stale-at", RefreshToken: "rt-1", ExpiresAtMs: now + 60*60*1000, Domain: "www.workbuddy.cn"}
	for i := 0; i < 2; i++ {
		_, err := p.refreshAfterUnauthorized("stale-at")
		if err == nil || !strings.Contains(err.Error(), "sign in again") {
			t.Fatalf("attempt %d err = %v", i, err)
		}
	}
	if atomic.LoadInt32(&refreshCalls) != 1 {
		t.Fatalf("refresh failure must be throttled, calls=%d", refreshCalls)
	}
}
