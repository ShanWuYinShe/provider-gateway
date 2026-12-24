package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/monitor"
	"providergateway/internal/providers"
	"providergateway/internal/registry"
)

func setupMonitoredServer(t *testing.T, upstream http.HandlerFunc) (*httptest.Server, *monitor.Store) {
	t.Helper()
	up := httptest.NewServer(upstream)
	t.Cleanup(up.Close)
	t.Setenv("DEEPSEEK_API_KEY", "test-key-monitor")
	cfg := config.Default()
	ds := cfg.Providers["deepseek"]
	ds.Protocols = config.BuiltinPresets["deepseek"].Protocols
	ds.ProtocolURLs = map[string]string{
		"openai":    up.URL,
		"anthropic": up.URL + "/anthropic",
		"responses": up.URL,
	}
	ds.BaseURL = up.URL
	ds.Enabled = boolp(true)
	cfg.Providers["deepseek"] = ds
	for _, name := range []string{"opencode-go", "workbuddy", "workbuddy-ai"} {
		pc := cfg.Providers[name]
		pc.Enabled = boolp(false)
		cfg.Providers[name] = pc
	}
	reg, runtimes, err := providers.Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	store := monitor.New(100)
	gw := httptest.NewServer(NewWithMonitor(cfg, reg, runtimes, store).Handler())
	t.Cleanup(gw.Close)
	return gw, store
}

func TestCompletionMonitoringTracksUsageCacheClientsAndErrors(t *testing.T) {
	gw, store := setupMonitoredServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/messages"):
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"deepseek-flash","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"cache_read_input_tokens":30,"cache_creation_input_tokens":10,"output_tokens":5}}`)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			w.Header().Set("Content-Type", "text/event-stream")
			sse(w, "", `{"id":"chatcmpl_1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"ok"}}]}`)
			sse(w, "", `{"id":"chatcmpl_1","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":40}}}`)
			io.WriteString(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	})

	code, body := doPost(t, gw.URL+"/v1/messages",
		`{"model":"deepseek/deepseek-flash","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"anthropic-version": "2023-06-01", "User-Agent": "claude-cli/2.1.0"})
	if code != http.StatusOK {
		t.Fatalf("anthropic request code=%d body=%s", code, body)
	}
	code, body = doPost(t, gw.URL+"/v1/chat/completions",
		`{"model":"deepseek/deepseek-flash","stream":true,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"User-Agent": "codex_cli_rs/1.2.3"})
	if code != http.StatusOK || !strings.Contains(body, "[DONE]") {
		t.Fatalf("chat stream code=%d body=%s", code, body)
	}
	code, _ = doPost(t, gw.URL+"/v1/chat/completions", `{bad json`,
		map[string]string{"User-Agent": "codex_cli_rs/1.2.3"})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid request code=%d, want 400", code)
	}

	snap := store.Snapshot()
	if snap.TotalRequests != 3 || len(snap.Recent) != 3 {
		t.Fatalf("requests/recent = %d/%d", snap.TotalRequests, len(snap.Recent))
	}
	if snap.Recent[0].Status != 400 || snap.Recent[0].Error == "" || snap.Recent[0].Client != "Codex" {
		t.Fatalf("recent error record = %+v", snap.Recent[0])
	}
	if snap.Recent[1].Stream != true || snap.Recent[1].InputTokens != 100 || snap.Recent[1].CachedTokens != 40 || snap.Recent[1].CacheHitRate == nil || *snap.Recent[1].CacheHitRate != 40 {
		t.Fatalf("recent stream record = %+v", snap.Recent[1])
	}
	if snap.Recent[2].Client != "Claude Code" || snap.Recent[2].Protocol != "anthropic" || snap.Recent[2].InputTokens != 50 || snap.Recent[2].CachedTokens != 30 || snap.Recent[2].CacheHitRate == nil || *snap.Recent[2].CacheHitRate != 60 {
		t.Fatalf("recent anthropic record = %+v", snap.Recent[2])
	}
	if len(snap.Providers) != 1 {
		t.Fatalf("providers = %+v", snap.Providers)
	}
	p := snap.Providers[0]
	if p.Provider != "deepseek" || p.Requests != 2 || p.Successful != 2 || p.InputTokens != 150 || p.OutputTokens != 25 || p.CachedTokens != 70 {
		t.Fatalf("provider metric = %+v", p)
	}
	if p.CacheHitRate == nil || *p.CacheHitRate != 46.667 {
		t.Fatalf("provider cache rate = %v", p.CacheHitRate)
	}
	if len(snap.Clients) != 2 || snap.Clients[0].Client != "Codex" || snap.Clients[0].Requests != 2 || snap.Clients[0].Errors != 1 {
		t.Fatalf("client metrics = %+v", snap.Clients)
	}
}

func TestClientFromRequestNormalizesKnownDesktopClients(t *testing.T) {
	cases := map[string]string{
		"codex_cli_rs/1.0":   "Codex",
		"claude-cli/2.0":     "Claude Code",
		"opencode/0.9":       "OpenCode",
		"Go-http-client/1.1": "Go HTTP Client",
	}
	for ua, want := range cases {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		req.Header.Set("User-Agent", ua)
		if got := clientFromRequest(req); got != want {
			t.Errorf("clientFromRequest(%q) = %q, want %q", ua, got, want)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("X-Client-Name", "My Desktop Client")
	if got := clientFromRequest(req); got != "My Desktop Client" {
		t.Fatalf("explicit client = %q", got)
	}
}

func TestUsageTrackerHandlesAnthropicStreamingAndCacheCreation(t *testing.T) {
	tracker := usageTracker{format: registry.FormatAnthropic}
	tracker.Observe(map[string]any{
		"message": map[string]any{
			"usage": map[string]any{
				"input_tokens":                float64(10),
				"cache_read_input_tokens":     float64(20),
				"cache_creation_input_tokens": float64(5),
			},
		},
	})
	tracker.Observe(map[string]any{
		"usage": map[string]any{"output_tokens": float64(7)},
	})
	input, output, cached, reported := tracker.Result()
	if input != 35 || output != 7 || cached != 20 || !reported {
		t.Fatalf("usage = input:%d output:%d cached:%d reported:%v", input, output, cached, reported)
	}

	creationOnly := usageTracker{format: registry.FormatAnthropic}
	creationOnly.Observe(map[string]any{
		"usage": map[string]any{
			"input_tokens":                float64(10),
			"cache_creation_input_tokens": float64(30),
		},
	})
	input, _, cached, reported = creationOnly.Result()
	if input != 40 || cached != 0 || !reported {
		t.Fatalf("cache-creation-only usage = input:%d cached:%d reported:%v", input, cached, reported)
	}
}

func TestUsageTrackerDoesNotReportZeroRateWithoutInputTotal(t *testing.T) {
	tracker := usageTracker{format: registry.FormatAnthropic}
	tracker.Observe(map[string]any{
		"usage": map[string]any{"cache_read_input_tokens": float64(20)},
	})
	input, _, cached, reported := tracker.Result()
	if input != 0 || cached != 20 || reported {
		t.Fatalf("cache-only usage = input:%d cached:%d reported:%v, want reported=false", input, cached, reported)
	}
}

func TestUsageTrackerReadsWorkBuddyCacheFields(t *testing.T) {
	tracker := usageTracker{format: registry.FormatOpenAI}
	tracker.Observe(map[string]any{
		"usage": map[string]any{
			"prompt_tokens":             float64(90),
			"completion_tokens":         float64(10),
			"prompt_cache_hit_tokens":   float64(30),
			"prompt_cache_miss_tokens":  float64(60),
			"prompt_cache_write_tokens": float64(5),
			"prompt_tokens_details":     map[string]any{"cached_tokens": float64(0)},
		},
	})
	input, output, cached, reported := tracker.Result()
	if input != 90 || output != 10 || cached != 30 || !reported {
		t.Fatalf("workbuddy cache usage = input:%d output:%d cached:%d reported:%v", input, output, cached, reported)
	}
}
