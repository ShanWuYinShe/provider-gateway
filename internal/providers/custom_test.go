package providers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func TestCustomEndpointProtocolsAndURLs(t *testing.T) {
	var gotPath, gotAuth, gotXKey, gotVersion string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotXKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		if r.URL.Path != "/custom/models" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, `{"data":[{"id":"model-a","context_length":1000}]}`)
	}))
	defer up.Close()
	base := up.URL + "/api/v1"
	anthropicBase := up.URL + "/anthropic"
	responsesBase := up.URL + "/responses"
	cfg := &config.Config{Listen: "127.0.0.1:0", Providers: map[string]config.ProviderConfig{
		"acme": {
			Type: "custom", BaseURL: base, APIKey: "sk-add",
			Protocols:    []string{"responses", "anthropic", "openai"},
			ProtocolURLs: map[string]string{"anthropic": anthropicBase, "responses": responsesBase},
			ModelsURL:    up.URL + "/custom/models",
		},
	}}
	reg, runtimes, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	rt := runtimes["acme"]
	m := waitForModel(t, reg, "acme/model-a")
	if m.Format != registry.FormatOpenAI || m.BaseURL != base {
		t.Fatalf("custom primary/base wrong: %+v", m)
	}
	for _, f := range []registry.Format{registry.FormatOpenAI, registry.FormatAnthropic, registry.FormatResponses} {
		if !m.Supports(f) {
			t.Fatalf("custom model missing protocol %s", f)
		}
	}
	if b, _ := m.BaseFor(registry.FormatAnthropic); b != anthropicBase {
		t.Fatalf("anthropic base = %q", b)
	}
	if b, _ := m.BaseFor(registry.FormatResponses); b != responsesBase {
		t.Fatalf("responses base = %q", b)
	}
	if got := rt.URLForFormat(m, registry.FormatAnthropic); got != anthropicBase+"/v1/messages" {
		t.Fatalf("anthropic url = %q", got)
	}
	if got := rt.URLForFormat(m, registry.FormatResponses); got != responsesBase+"/responses" {
		t.Fatalf("responses url = %q", got)
	}
	if got := rt.URLForFormat(m, registry.FormatOpenAI); got != base+"/chat/completions" {
		t.Fatalf("openai url = %q", got)
	}
	if gotPath != "/custom/models" || gotAuth != "Bearer sk-add" || gotXKey != "sk-add" || gotVersion != "2023-06-01" {
		t.Fatalf("discovery request path=%q auth=%q xkey=%q version=%q", gotPath, gotAuth, gotXKey, gotVersion)
	}
}

func TestCustomEndpointAnthropicOnlyAndCatalog(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":[]}`)
	}))
	defer up.Close()
	base := up.URL + "/anthropic"
	cfg := &config.Config{Listen: "127.0.0.1:0", Providers: map[string]config.ProviderConfig{
		"acme": {
			Type: "custom", BaseURL: base, Protocols: []string{"anthropic"},
			ModelsURL: up.URL + "/models",
			Catalog:   []config.ModelCatalogEntry{{ID: "manual", ContextWindow: 111, MaxTokens: 22, Input: []string{"text"}, Reasoning: true}},
		},
	}}
	reg, _, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m, err := reg.Resolve("acme/manual")
	if err != nil {
		t.Fatal(err)
	}
	if m.Format != registry.FormatAnthropic || m.BaseURL != base || m.Supports(registry.FormatOpenAI) || m.Supports(registry.FormatResponses) {
		t.Fatalf("anthropic-only model wrong: %+v", m)
	}
	if m.ContextWindow != 111 || m.MaxTokens != 22 || !m.Reasoning {
		t.Fatalf("catalog metadata lost: %+v", m)
	}
}

func TestCustomQuotaURL(t *testing.T) {
	var gotPath, gotAuth, gotXKey, gotVersion string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotXKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		io.WriteString(w, `{"balance":{"remaining":12.5},"plan":"pro"}`)
	}))
	defer up.Close()
	rt := &Runtime{Name: "acme", Type: "custom", BaseURL: up.URL, Cfg: config.ProviderConfig{
		Type: "custom", BaseURL: up.URL, Protocols: []string{"openai", "anthropic"},
		QuotaURL: up.URL + "/billing/quota", APIKey: "sk-quota",
	}}
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusOK || res.Kind != "custom" || res.Error != "" {
		t.Fatalf("custom quota result = %+v", res)
	}
	d, ok := res.Details.(*CustomQuotaDetails)
	if !ok || d.HTTPStatus != 200 || d.Raw != "" {
		t.Fatalf("custom quota details = %#v", res.Details)
	}
	body, _ := json.Marshal(d.Body)
	if !strings.Contains(string(body), `"plan":"pro"`) || !strings.Contains(string(body), `"remaining":12.5`) {
		t.Fatalf("quota body = %s", body)
	}
	if gotPath != "/billing/quota" || gotAuth != "Bearer sk-quota" || gotXKey != "sk-quota" || gotVersion != "2023-06-01" {
		t.Fatalf("quota request path=%q auth=%q xkey=%q version=%q", gotPath, gotAuth, gotXKey, gotVersion)
	}
}

func TestCustomQuotaErrorsAndRaw(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		status                   int
		body                     string
		wantStatus, wantContains string
	}{
		{"http error", 429, `{"error":{"message":"slow down"}}`, QuotaStatusError, "429"},
		{"non json", 200, "plain quota text", QuotaStatusOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer up.Close()
			rt := &Runtime{Name: "acme", Type: "custom", Cfg: config.ProviderConfig{Type: "custom", Protocols: []string{"openai"}, QuotaURL: up.URL, APIKey: "k"}}
			res := rt.QueryQuota(context.Background())
			if res.Status != tc.wantStatus {
				t.Fatalf("status = %q, want %q, result %+v", res.Status, tc.wantStatus, res)
			}
			if tc.wantStatus == QuotaStatusOK {
				d, ok := res.Details.(*CustomQuotaDetails)
				if !ok || d.Raw != "plain quota text" || d.Body != nil {
					t.Fatalf("raw details = %#v", res.Details)
				}
			} else if !strings.Contains(res.Error, tc.wantContains) {
				t.Fatalf("error = %q", res.Error)
			}
		})
	}
}

func TestCustomQuotaURLMissingIsUnsupported(t *testing.T) {
	rt := &Runtime{Name: "acme", Type: "custom", Cfg: config.ProviderConfig{Type: "custom", Protocols: []string{"openai"}}}
	res := rt.QueryQuota(context.Background())
	if res.Status != QuotaStatusUnsupported || !strings.Contains(res.Error, "quotaUrl") {
		t.Fatalf("result = %+v", res)
	}
}
func TestCustomEndpointDefaultModelsURLAndKeylessAuth(t *testing.T) {
	var gotPath, gotAuth string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		io.WriteString(w, `{"data":[{"id":"m-default"}]}`)
	}))
	defer up.Close()
	cfg := &config.Config{Listen: "127.0.0.1:0", Providers: map[string]config.ProviderConfig{
		"acme": {Type: "custom", BaseURL: up.URL + "/api/v1", Protocols: []string{"responses"}},
	}}
	reg, runtimes, err := Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m := waitForModel(t, reg, "acme/m-default")
	if m.Format != registry.FormatResponses || gotPath != "/api/v1/models" || gotAuth != "" {
		t.Fatalf("default custom discovery wrong: model=%+v path=%q auth=%q", m, gotPath, gotAuth)
	}
	rt := runtimes["acme"]
	req := httptest.NewRequest(http.MethodPost, "http://example.invalid/", nil)
	if err := rt.ApplyAuth(req, m, registry.FormatOpenAI, nil, "", nil); err != nil {
		t.Fatalf("custom keyless ApplyAuth must succeed: %v", err)
	}
	if req.Header.Get("Authorization") != "" {
		t.Fatalf("keyless custom auth header = %q", req.Header.Get("Authorization"))
	}
	req2 := httptest.NewRequest(http.MethodPost, "http://example.invalid/", nil)
	if err := rt.ApplyAuth(req2, m, registry.FormatAnthropic, nil, "", nil); err != nil {
		t.Fatal(err)
	}
	if req2.Header.Get("anthropic-version") == "" || req2.Header.Get("x-api-key") != "" {
		t.Fatalf("keyless anthropic headers version=%q xkey=%q", req2.Header.Get("anthropic-version"), req2.Header.Get("x-api-key"))
	}
}
