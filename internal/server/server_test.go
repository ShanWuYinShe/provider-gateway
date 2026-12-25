package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/providers"
	"providergateway/internal/registry"
)

type fakeUpstream struct {
	mu          sync.Mutex
	last        map[string]any
	auth        string
	path        string
	upstreamURL string
}

func (f *fakeUpstream) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		f.mu.Lock()
		f.last = m
		f.auth = r.Header.Get("Authorization")
		f.path = r.URL.Path
		f.mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/responses") {
			if m["stream"] == true {
				w.Header().Set("Content-Type", "text/event-stream")
				sse(w, "response.created", `{"type":"response.created","response":{"id":"resp_x","status":"in_progress","model":"deepseek-flash"}}`)
				sse(w, "response.output_text.delta", `{"type":"response.output_text.delta","delta":"fake-reply"}`)
				sse(w, "response.completed", `{"type":"response.completed","response":{"id":"resp_x","status":"completed","model":"deepseek-flash","usage":{"input_tokens":3,"output_tokens":2,"total_tokens":5}}}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"resp_x","object":"response","status":"completed","model":"deepseek-flash","output":[{"type":"message","content":[{"type":"output_text","text":"fake-reply"}]}],"usage":{"input_tokens":3,"output_tokens":2,"total_tokens":5}}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/v1/messages") {
			if m["stream"] == true {
				w.Header().Set("Content-Type", "text/event-stream")
				sse(w, "message_start", `{"type":"message_start","message":{"id":"msg_x","type":"message","role":"assistant","model":"deepseek-flash","content":[],"stop_reason":null,"usage":{"input_tokens":3,"output_tokens":0}}}`)
				sse(w, "content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
				sse(w, "content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"fake-reply"}}`)
				sse(w, "content_block_stop", `{"type":"content_block_stop","index":0}`)
				sse(w, "message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`)
				sse(w, "message_stop", `{"type":"message_stop"}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"msg_x","type":"message","role":"assistant","model":"deepseek-flash","content":[{"type":"text","text":"fake-reply"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`)
			return
		}
		if m["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			chunks := []string{
				`{"id":"chatcmpl-fake","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
				`{"id":"chatcmpl-fake","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"fake-"}}]}`,
				`{"id":"chatcmpl-fake","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"reply"}}]}`,
				`{"id":"chatcmpl-fake","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
				`{"id":"chatcmpl-fake","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`,
			}
			for _, c := range chunks {
				io.WriteString(w, "data: "+c+"\n\n")
			}
			io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"chatcmpl-fake","object":"chat.completion","created":1,"model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"fake-reply"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
	}
}

func boolp(b bool) *bool { return &b }

func setupServer(t *testing.T, gwKey string, dsModels ...[]string) (*httptest.Server, *fakeUpstream) {
	t.Helper()
	fake := &fakeUpstream{}
	up := httptest.NewServer(fake.handler())
	t.Cleanup(up.Close)
	t.Setenv("DEEPSEEK_API_KEY", "test-key-123")
	cfg := config.Default()
	cfg.APIKey = gwKey
	ds := cfg.Providers["deepseek"]
	ds.Protocols = config.BuiltinPresets["deepseek"].Protocols
	ds.ProtocolURLs = map[string]string{
		"openai":    up.URL,
		"anthropic": up.URL + "/anthropic",
		"responses": up.URL,
	}
	ds.BaseURL = up.URL
	if len(dsModels) > 0 {
		ds.Models = dsModels[0]
	}
	ds.Enabled = boolp(true)
	cfg.Providers["deepseek"] = ds
	oc := cfg.Providers["opencode-go"]
	oc.Enabled = boolp(false)
	cfg.Providers["opencode-go"] = oc
	for _, n := range []string{"workbuddy", "workbuddy-ai"} {
		w := cfg.Providers[n]
		w.Enabled = boolp(false)
		cfg.Providers[n] = w
	}
	reg, runtimes, err := providers.Build(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fake.upstreamURL = up.URL
	gw := httptest.NewServer(New(cfg, reg, runtimes).Handler())
	t.Cleanup(gw.Close)
	return gw, fake
}

func doPost(t *testing.T, url, body string, headers map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestModelsEndpoint(t *testing.T) {
	gw, _ := setupServer(t, "", nil)
	resp, err := http.Get(gw.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "deepseek/deepseek-flash") {
		t.Fatalf("status=%d body=%s", resp.StatusCode, string(b))
	}
}

func TestChatPassthrough(t *testing.T) {
	gw, fake := setupServer(t, "", nil)
	code, body := doPost(t, gw.URL+"/v1/chat/completions", `{"model":"deepseek/deepseek-flash","messages":[{"role":"user","content":"hi"}],"stream":false}`, nil)
	if code != 200 {
		t.Fatalf("code=%d body=%s", code, body)
	}
	if !strings.Contains(body, "fake-reply") {
		t.Fatalf("body=%s", body)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.last["model"] != "deepseek-flash" {
		t.Fatalf("upstream model = %v", fake.last["model"])
	}
	if fake.auth != "Bearer test-key-123" {
		t.Fatalf("upstream auth = %q", fake.auth)
	}
	if fake.path != "/chat/completions" {
		t.Fatalf("upstream path = %q", fake.path)
	}
}

func TestAnthropicInboundToChatUpstream(t *testing.T) {
	gw, fake := setupServer(t, "", nil)
	code, body := doPost(t, gw.URL+"/v1/messages", `{"model":"deepseek/deepseek-flash","system":"sys","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`, map[string]string{"anthropic-version": "2023-06-01"})
	if code != 200 {
		t.Fatalf("code=%d body=%s", code, body)
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["type"] != "message" {
		t.Fatalf("resp type = %v (%s)", resp["type"], body)
	}
	// DeepSeek 上游同时支持 Anthropic 协议：应同协议直转到 /anthropic/v1/messages，body 原样保留 system。
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if !strings.HasSuffix(fake.path, "/anthropic/v1/messages") {
		t.Fatalf("expected direct anthropic forward, upstream path = %q", fake.path)
	}
	if fake.last["system"] != "sys" {
		t.Fatalf("anthropic body not preserved: %v", fake.last)
	}
}

func TestStreamingConversions(t *testing.T) {
	gw, _ := setupServer(t, "", nil)
	code, body := doPost(t, gw.URL+"/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}],"stream":true}`, nil)
	if code != 200 || !strings.Contains(body, "[DONE]") || !strings.Contains(body, "fake-") {
		t.Fatalf("chat stream code=%d body=%s", code, body)
	}
	code2, body2 := doPost(t, gw.URL+"/v1/messages", `{"model":"deepseek-flash","max_tokens":100,"messages":[{"role":"user","content":"hi"}],"stream":true}`, nil)
	if code2 != 200 || !strings.Contains(body2, "message_start") || !strings.Contains(body2, "message_stop") || !strings.Contains(body2, "fake-") {
		t.Fatalf("anthropic stream code=%d body=%s", code2, body2)
	}
	code3, body3 := doPost(t, gw.URL+"/v1/responses", `{"model":"deepseek-flash","input":"hi","stream":true}`, nil)
	if code3 != 200 || !strings.Contains(body3, "response.completed") || !strings.Contains(body3, "fake-") {
		t.Fatalf("responses stream code=%d body=%s", code3, body3)
	}
}

func TestGatewayAPIKey(t *testing.T) {
	gw, _ := setupServer(t, "gw-secret-1", nil)
	code, _ := doPost(t, gw.URL+"/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 401 {
		t.Fatalf("no key code=%d, want 401", code)
	}
	code2, _ := doPost(t, gw.URL+"/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`, map[string]string{"Authorization": "Bearer gw-secret-1"})
	if code2 != 200 {
		t.Fatalf("with key code=%d, want 200", code2)
	}
	code3, _ := doPost(t, gw.URL+"/v1/messages", `{"model":"deepseek-flash","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`, map[string]string{"x-api-key": "gw-secret-1"})
	if code3 != 200 {
		t.Fatalf("anthropic x-api-key code=%d, want 200", code3)
	}
}

func TestHealthzBypassesAuth(t *testing.T) {
	gw, _ := setupServer(t, "gw-secret-1", nil)
	resp, err := http.Get(gw.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("healthz without key code=%d, want 200", resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), `"status":"ok"`) {
		t.Fatalf("healthz body = %s", string(b))
	}
	code, _ := doPost(t, gw.URL+"/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 401 {
		t.Fatalf("chat without key code=%d, want 401 (auth still enforced elsewhere)", code)
	}
}

func TestDisabledModelNotExposed(t *testing.T) {
	gw, _ := setupServer(t, "", []string{"deepseek-v4-pro"})
	resp, err := http.Get(gw.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(b), "deepseek-flash") {
		t.Fatalf("disabled model still listed: %s", string(b))
	}
	if !strings.Contains(string(b), "deepseek-v4-pro") {
		t.Fatalf("enabled model missing: %s", string(b))
	}
	code, _ := doPost(t, gw.URL+"/v1/chat/completions", `{"model":"deepseek/deepseek-flash","messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 404 {
		t.Fatalf("disabled model code=%d want 404", code)
	}
}

type fakeMulti struct {
	mu       sync.Mutex
	lastPath string
	lastBody map[string]any
}

func (f *fakeMulti) record(r *http.Request, body []byte) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(body, &m)
	f.mu.Lock()
	f.lastPath = r.URL.Path
	f.lastBody = m
	f.mu.Unlock()
	return m
}

func sse(w http.ResponseWriter, event, data string) {
	if event != "" {
		fmt.Fprintf(w, "event: %s\n", event)
	}
	fmt.Fprintf(w, "data: %s\n\n", data)
}

func (f *fakeMulti) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		m := f.record(r, body)
		stream, _ := m["stream"].(bool)
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/messages"):
			if stream {
				w.Header().Set("Content-Type", "text/event-stream")
				sse(w, "message_start", `{"type":"message_start","message":{"id":"msg_x","type":"message","role":"assistant","model":"a-model","content":[],"stop_reason":null,"usage":{"input_tokens":5,"output_tokens":0}}}`)
				sse(w, "content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
				sse(w, "content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"from-anthropic"}}`)
				sse(w, "content_block_stop", `{"type":"content_block_stop","index":0}`)
				sse(w, "message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`)
				sse(w, "message_stop", `{"type":"message_stop"}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"msg_x","type":"message","role":"assistant","model":"a-model","content":[{"type":"text","text":"from-anthropic"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2}}`)
		case strings.HasSuffix(r.URL.Path, "/responses"):
			if stream {
				w.Header().Set("Content-Type", "text/event-stream")
				sse(w, "response.created", `{"type":"response.created","response":{"id":"resp_x","status":"in_progress","model":"r-model"}}`)
				sse(w, "response.output_text.delta", `{"type":"response.output_text.delta","delta":"from-responses"}`)
				sse(w, "response.completed", `{"type":"response.completed","response":{"id":"resp_x","status":"completed","model":"r-model","usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"resp_x","object":"response","status":"completed","model":"r-model","output":[{"type":"message","content":[{"type":"output_text","text":"from-responses"}]}],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}`)
		default:
			if stream {
				w.Header().Set("Content-Type", "text/event-stream")
				sse(w, "", `{"id":"chatcmpl-x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"from-openai"}}]}`)
				sse(w, "", `{"id":"chatcmpl-x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`)
				sse(w, "", "[DONE]")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"chatcmpl-x","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"from-openai"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`)
		}
	}
}

func setupMatrixServer(t *testing.T) (*httptest.Server, *fakeMulti) {
	t.Helper()
	fake := &fakeMulti{}
	up := httptest.NewServer(fake.handler())
	t.Cleanup(up.Close)
	reg := registry.New(nil)
	reg.Add(registry.Model{Provider: "acme", ID: "a-model", Format: registry.FormatAnthropic, BaseURL: up.URL, ContextWindow: 200000, MaxTokens: 32000, Input: []string{"text"}})
	reg.Add(registry.Model{Provider: "acme", ID: "r-model", Format: registry.FormatResponses, BaseURL: up.URL, ContextWindow: 200000, MaxTokens: 32000, Input: []string{"text"}})
	reg.Add(registry.Model{Provider: "acme", ID: "o-model", Format: registry.FormatOpenAI, BaseURL: up.URL, ContextWindow: 200000, MaxTokens: 32000, Input: []string{"text"}})
	reg.Add(registry.Model{Provider: "acme", ID: "m-model", Format: registry.FormatOpenAI, BaseURL: up.URL, AltBase: map[registry.Format]string{registry.FormatAnthropic: up.URL, registry.FormatResponses: up.URL}, ContextWindow: 200000, MaxTokens: 32000, Input: []string{"text"}})
	rt := &providers.Runtime{Name: "acme", Type: "acme", Cfg: config.ProviderConfig{APIKey: "k", Enabled: boolp(true)}}
	cfg := &config.Config{Listen: "127.0.0.1:0", Providers: map[string]config.ProviderConfig{"acme": {Type: "acme", APIKey: "k", Enabled: boolp(true)}}}
	gw := httptest.NewServer(New(cfg, reg, map[string]*providers.Runtime{"acme": rt}).Handler())
	t.Cleanup(gw.Close)
	return gw, fake
}

func TestProtocolMatrix(t *testing.T) {
	gw, fake := setupMatrixServer(t)
	// Anthropic 入站 -> Anthropic 上游（透传）
	code, body := doPost(t, gw.URL+"/v1/messages", `{"model":"acme/a-model","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 200 || !strings.Contains(body, "from-anthropic") {
		t.Fatalf("anthropic passthrough code=%d body=%s", code, body)
	}
	fake.mu.Lock()
	if fake.lastBody["model"] != "a-model" || !strings.HasSuffix(fake.lastPath, "/v1/messages") {
		t.Fatalf("upstream anthropic req path=%s model=%v", fake.lastPath, fake.lastBody["model"])
	}
	fake.mu.Unlock()
	// Chat 入站 -> Anthropic 上游（流式转换）
	code, body = doPost(t, gw.URL+"/v1/chat/completions", `{"model":"acme/a-model","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 200 || !strings.Contains(body, "from-anthropic") || !strings.Contains(body, "[DONE]") {
		t.Fatalf("chat->anthropic stream code=%d body=%s", code, body)
	}
	// Responses 入站 -> Anthropic 上游（非流式转换）
	code, body = doPost(t, gw.URL+"/v1/responses", `{"model":"acme/a-model","input":"hi"}`, nil)
	if code != 200 || !strings.Contains(body, `"object":"response"`) || !strings.Contains(body, "from-anthropic") {
		t.Fatalf("responses->anthropic code=%d body=%s", code, body)
	}
	// Responses 入站 -> Responses 上游（透传）
	code, body = doPost(t, gw.URL+"/v1/responses", `{"model":"acme/r-model","input":"hi"}`, nil)
	if code != 200 || !strings.Contains(body, "from-responses") {
		t.Fatalf("responses passthrough code=%d body=%s", code, body)
	}
	fake.mu.Lock()
	if fake.lastBody["model"] != "r-model" || !strings.HasSuffix(fake.lastPath, "/responses") {
		t.Fatalf("upstream responses req path=%s model=%v", fake.lastPath, fake.lastBody["model"])
	}
	fake.mu.Unlock()
	// Chat 入站 -> Responses 上游（流式转换）
	code, body = doPost(t, gw.URL+"/v1/chat/completions", `{"model":"acme/r-model","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 200 || !strings.Contains(body, "[DONE]") || !strings.Contains(body, "from-responses") {
		t.Fatalf("chat->responses stream code=%d body=%s", code, body)
	}
	// Anthropic 入站 -> Responses 上游（非流式转换）
	code, body = doPost(t, gw.URL+"/v1/messages", `{"model":"acme/r-model","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 200 || !strings.Contains(body, `"type":"message"`) || !strings.Contains(body, "from-responses") {
		t.Fatalf("anthropic->responses code=%d body=%s", code, body)
	}
	// Responses 入站 -> OpenAI 上游（非流式转换）
	code, body = doPost(t, gw.URL+"/v1/responses", `{"model":"acme/o-model","input":"hi"}`, nil)
	if code != 200 || !strings.Contains(body, `"object":"response"`) || !strings.Contains(body, "from-openai") {
		t.Fatalf("responses->openai code=%d body=%s", code, body)
	}
	// Anthropic 入站 -> OpenAI 上游（流式转换）
	code, body = doPost(t, gw.URL+"/v1/messages", `{"model":"acme/o-model","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 200 || !strings.Contains(body, "message_start") || !strings.Contains(body, "from-openai") || !strings.Contains(body, "message_stop") {
		t.Fatalf("anthropic->openai stream code=%d body=%s", code, body)
	}
}

func TestCountTokensAndAnthropicModelShape(t *testing.T) {
	gw, _ := setupMatrixServer(t)
	code, body := doPost(t, gw.URL+"/v1/messages/count_tokens", `{"model":"acme/a-model","messages":[{"role":"user","content":"hello world hello"}]}`, map[string]string{"anthropic-version": "2023-06-01"})
	if code != 200 {
		t.Fatalf("count_tokens code=%d body=%s", code, body)
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	n, ok := resp["input_tokens"].(float64)
	if !ok || n <= 0 || n > 1000 {
		t.Fatalf("input_tokens = %v", resp["input_tokens"])
	}
	req, _ := http.NewRequest(http.MethodGet, gw.URL+"/v1/models/acme/a-model", nil)
	req.Header.Set("anthropic-version", "2023-06-01")
	hresp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer hresp.Body.Close()
	b, _ := io.ReadAll(hresp.Body)
	var mresp map[string]any
	if err := json.Unmarshal(b, &mresp); err != nil {
		t.Fatal(err)
	}
	if mresp["type"] != "model" || mresp["id"] != "acme/a-model" {
		t.Fatalf("anthropic model shape = %v", mresp)
	}
}

func TestDirectForwardWhenUpstreamSupportsInbound(t *testing.T) {
	gw, fake := setupMatrixServer(t)
	// m-model 原生 OpenAI，但上游同时支持 Anthropic：Anthropic 入站应同协议直转到 /v1/messages，而不是先转成 Chat。
	code, body := doPost(t, gw.URL+"/v1/messages", `{"model":"acme/m-model","system":"sys","max_tokens":100,"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}]}`, nil)
	if code != 200 || !strings.Contains(body, "from-anthropic") {
		t.Fatalf("anthropic direct code=%d body=%s", code, body)
	}
	fake.mu.Lock()
	if !strings.HasSuffix(fake.lastPath, "/v1/messages") {
		t.Fatalf("expected direct forward to /v1/messages, got %s", fake.lastPath)
	}
	if fake.lastBody["system"] != "sys" {
		t.Fatalf("anthropic body not preserved (converted?): %v", fake.lastBody)
	}
	fake.mu.Unlock()
	// Responses 入站同样直转到 /responses（不先转 Chat）。
	code, body = doPost(t, gw.URL+"/v1/responses", `{"model":"acme/m-model","input":"hi"}`, nil)
	if code != 200 || !strings.Contains(body, "from-responses") {
		t.Fatalf("responses direct code=%d body=%s", code, body)
	}
	fake.mu.Lock()
	if !strings.HasSuffix(fake.lastPath, "/responses") {
		t.Fatalf("expected direct forward to /responses, got %s", fake.lastPath)
	}
	if _, ok := fake.lastBody["input"]; !ok {
		t.Fatalf("responses body not preserved (converted?): %v", fake.lastBody)
	}
	fake.mu.Unlock()
}

func TestResponsesPersistentModePassthrough(t *testing.T) {
	gw, fake := setupMatrixServer(t)
	body := `{"model":"acme/r-model","background":true,"input":"keep working","tools":[{"type":"clock"}],"reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}}`
	code, resp := doPost(t, gw.URL+"/v1/responses", body, nil)
	if code != 200 || !strings.Contains(resp, "from-responses") {
		t.Fatalf("persistent passthrough code=%d body=%s", code, resp)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.lastBody["background"] != true {
		t.Fatalf("background = %v, want true", fake.lastBody["background"])
	}
	reasoning, _ := fake.lastBody["reasoning"].(map[string]any)
	exp, _ := reasoning["experimental"].(map[string]any)
	persistent, _ := exp["persistent"].(map[string]any)
	if persistent["deadline"] != "24h" {
		t.Fatalf("persistent deadline = %v", persistent["deadline"])
	}
	if _, ok := reasoning["effort"]; ok {
		t.Fatalf("persistent request must not add reasoning.effort: %v", reasoning)
	}
}

func TestModelsEndpointIncludesReasoningLevels(t *testing.T) {
	gw, _ := setupServer(t, "")
	resp, err := http.Get(gw.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range doc.Data {
		if m["id"] != "deepseek/deepseek-flash" {
			continue
		}
		found = true
		if m["reasoning"] != true {
			t.Fatalf("reasoning = %v, want true", m["reasoning"])
		}
		levels, ok := m["supported_reasoning_levels"].([]any)
		if !ok || len(levels) != 3 || levels[0] != "low" || levels[1] != "high" || levels[2] != "max" {
			t.Fatalf("supported_reasoning_levels = %#v, want [low high max]", m["supported_reasoning_levels"])
		}
	}
	if !found {
		t.Fatal("deepseek/deepseek-flash missing from /v1/models")
	}

	single, err := http.Get(gw.URL + "/v1/models/deepseek/deepseek-flash")
	if err != nil {
		t.Fatal(err)
	}
	defer single.Body.Close()
	var one map[string]any
	if err := json.NewDecoder(single.Body).Decode(&one); err != nil {
		t.Fatal(err)
	}
	if levels, ok := one["supported_reasoning_levels"].([]any); !ok || len(levels) != 3 {
		t.Fatalf("single model supported_reasoning_levels = %#v", one["supported_reasoning_levels"])
	}

	obj := modelObject(&registry.Model{Provider: "acme", ID: "plain"})
	if levels, ok := obj["supported_reasoning_levels"].([]string); !ok || len(levels) != 0 {
		t.Fatalf("non-reasoning model levels = %#v, want empty slice", obj["supported_reasoning_levels"])
	}
	if obj["reasoning"] != false {
		t.Fatalf("non-reasoning model reasoning = %v", obj["reasoning"])
	}
}

func TestModelObjectsExposeAliasAndCapabilities(t *testing.T) {
	m := &registry.Model{
		Provider:        "acme",
		ID:              "vision-model",
		ContextWindow:   128000,
		MaxTokens:       16384,
		Input:           []string{"text", "image", "text", "unknown"},
		Reasoning:       true,
		ReasoningLevels: []string{"low", "high", "max"},
		DisplayAlias:    "主力视觉",
	}
	open := modelObject(m)
	if open["id"] != "acme/vision-model" || open["name"] != "主力视觉" || open["display_name"] != "主力视觉" {
		t.Fatalf("openai names = id %v name %v display %v", open["id"], open["name"], open["display_name"])
	}
	for key, want := range map[string]any{
		"context_window":          128000,
		"context_length":          128000,
		"max_output_tokens":       16384,
		"max_completion_tokens":   16384,
		"default_reasoning_level": "high",
	} {
		if open[key] != want {
			t.Fatalf("openai %s = %v, want %v", key, open[key], want)
		}
	}
	if got := open["input_modalities"]; fmt.Sprint(got) != "[text image]" {
		t.Fatalf("input_modalities = %#v", got)
	}
	if got := open["output_modalities"]; fmt.Sprint(got) != "[text]" {
		t.Fatalf("output_modalities = %#v", got)
	}
	if got := open["supported_parameters"]; fmt.Sprint(got) != "[reasoning]" {
		t.Fatalf("supported_parameters = %#v", got)
	}
	architecture := open["architecture"].(map[string]any)
	if fmt.Sprint(architecture["input_modalities"]) != "[text image]" ||
		fmt.Sprint(architecture["output_modalities"]) != "[text]" {
		t.Fatalf("architecture = %#v", architecture)
	}
	topProvider := open["top_provider"].(map[string]any)
	if topProvider["context_length"] != 128000 || topProvider["max_completion_tokens"] != 16384 {
		t.Fatalf("top_provider = %#v", topProvider)
	}

	anth := anthropicModelObject(m)
	if anth["type"] != "model" || anth["id"] != "acme/vision-model" || anth["name"] != "主力视觉" ||
		fmt.Sprint(anth["input_modalities"]) != "[text image]" ||
		fmt.Sprint(anth["supported_reasoning_levels"]) != "[low high max]" {
		t.Fatalf("anthropic model object = %#v", anth)
	}
}

func TestPassthroughModelNameRewritten(t *testing.T) {
	gw, _ := setupServer(t, "", nil)
	code, body := doPost(t, gw.URL+"/v1/chat/completions", `{"model":"deepseek/deepseek-flash","messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 200 || !strings.Contains(body, `"model":"deepseek/deepseek-flash"`) || strings.Contains(body, `"model":"deepseek-flash"`) {
		t.Fatalf("non-stream passthrough model rewrite failed code=%d body=%s", code, body)
	}
	code, body = doPost(t, gw.URL+"/v1/chat/completions", `{"model":"deepseek/deepseek-flash","messages":[{"role":"user","content":"hi"}],"stream":true}`, nil)
	if code != 200 || !strings.Contains(body, `"model":"deepseek/deepseek-flash"`) || !strings.Contains(body, "[DONE]") {
		t.Fatalf("stream passthrough model rewrite failed code=%d body=%s", code, body)
	}
}

// fenceUpstream 按 Chat 协议返回围栏包裹的 JSON（流式分片切分围栏），模拟不严格遵守 response_format 的上游。
type fenceUpstream struct {
	mu       sync.Mutex
	lastBody map[string]any
}

func (f *fenceUpstream) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		f.mu.Lock()
		f.lastBody = m
		f.mu.Unlock()
		stream, _ := m["stream"].(bool)
		if stream {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, c := range []string{"``", "`json\n{\"reply\":", "\"ok\"}\n```"} {
				chunk, _ := json.Marshal(map[string]any{"id": "chatcmpl-f", "object": "chat.completion.chunk", "model": "o-model", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": c}}}})
				sse(w, "", string(chunk))
			}
			sse(w, "", `{"id":"chatcmpl-f","object":"chat.completion.chunk","model":"o-model","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`)
			sse(w, "", "[DONE]")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, "{\"id\":\"chatcmpl-f\",\"object\":\"chat.completion\",\"model\":\"o-model\",\"choices\":[{\"index\":0,\"message\":{\"role\":\"assistant\",\"content\":\"```json\\n{\\\"reply\\\":\\\"ok\\\"}\\n```\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2,\"total_tokens\":7}}")
	}
}

func setupFenceServer(t *testing.T) (*httptest.Server, *fenceUpstream) {
	t.Helper()
	fake := &fenceUpstream{}
	up := httptest.NewServer(fake.handler())
	t.Cleanup(up.Close)
	reg := registry.New(nil)
	reg.Add(registry.Model{Provider: "acme", ID: "o-model", Format: registry.FormatOpenAI, BaseURL: up.URL, ContextWindow: 200000, MaxTokens: 32000, Input: []string{"text"}})
	rt := &providers.Runtime{Name: "acme", Type: "acme", Cfg: config.ProviderConfig{APIKey: "k"}}
	cfg := &config.Config{Listen: "127.0.0.1:0", Providers: map[string]config.ProviderConfig{"acme": {Type: "acme", APIKey: "k"}}}
	gw := httptest.NewServer(New(cfg, reg, map[string]*providers.Runtime{"acme": rt}).Handler())
	t.Cleanup(gw.Close)
	return gw, fake
}

func TestStructuredFenceStrippedViaConversion(t *testing.T) {
	gw, fake := setupFenceServer(t)
	schema := `"text":{"format":{"type":"json_schema","name":"reply_obj","strict":true,"schema":{"type":"object","properties":{"reply":{"type":"string"}},"required":["reply"],"additionalProperties":false}}}`
	// 非流式：Responses 入站 -> Chat 上游，上游返回围栏 JSON，转换后应去围栏。
	code, body := doPost(t, gw.URL+"/v1/responses", `{"model":"acme/o-model","input":"hi","max_output_tokens":100,`+schema+`}`, nil)
	if code != 200 {
		t.Fatalf("structured non-stream code=%d body=%s", code, body)
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	output, _ := resp["output"].([]any)
	if len(output) == 0 {
		t.Fatalf("no output: %s", body)
	}
	content, _ := output[0].(map[string]any)["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("no content: %s", body)
	}
	if txt := content[0].(map[string]any)["text"]; txt != `{"reply":"ok"}` {
		t.Fatalf("stripped text = %q, want bare JSON", txt)
	}
	fake.mu.Lock()
	rf, _ := fake.lastBody["response_format"].(map[string]any)
	fake.mu.Unlock()
	if rf == nil || rf["type"] != "json_schema" {
		t.Fatalf("upstream did not receive response_format: %v", fake.lastBody)
	}
	// 流式：分片围栏应在转换后的 output_text 增量中被去掉。
	code, body = doPost(t, gw.URL+"/v1/responses", `{"model":"acme/o-model","input":"hi","stream":true,"max_output_tokens":100,`+schema+`}`, nil)
	if code != 200 || strings.Contains(body, "```") {
		t.Fatalf("structured stream fence not stripped code=%d body=%s", code, body)
	}
	var joined strings.Builder
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "data: ") || strings.Contains(line, "[DONE]") {
			continue
		}
		var ev map[string]any
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) == nil {
			if d, ok := ev["delta"].(string); ok && ev["type"] == "response.output_text.delta" {
				joined.WriteString(d)
			}
		}
	}
	if joined.String() != `{"reply":"ok"}` {
		t.Fatalf("stream joined text = %q", joined.String())
	}
}

func TestUpstreamErrorShapeNormalized(t *testing.T) {
	// WorkBuddy 风格嵌套错误形。
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(402)
		io.WriteString(w, `{"error":{"data":{"code":14018,"msg":"Credits exhausted."}}}`)
	}))
	defer up.Close()
	reg := registry.New(nil)
	reg.Add(registry.Model{Provider: "acme", ID: "o-model", Format: registry.FormatOpenAI, BaseURL: up.URL})
	rt := &providers.Runtime{Name: "acme", Type: "acme", Cfg: config.ProviderConfig{APIKey: "k"}}
	cfg := &config.Config{Listen: "127.0.0.1:0", Providers: map[string]config.ProviderConfig{"acme": {Type: "acme", APIKey: "k"}}}
	gw := httptest.NewServer(New(cfg, reg, map[string]*providers.Runtime{"acme": rt}).Handler())
	defer gw.Close()
	code, body := doPost(t, gw.URL+"/v1/chat/completions", `{"model":"acme/o-model","messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 402 || !strings.Contains(body, "Credits exhausted") || !strings.Contains(body, `"code":"14018"`) || !strings.Contains(body, `"type":"upstream_error"`) {
		t.Fatalf("normalized openai error failed code=%d body=%s", code, body)
	}
	code, body = doPost(t, gw.URL+"/v1/messages", `{"model":"acme/o-model","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 402 || !strings.Contains(body, `"type":"error"`) || !strings.Contains(body, "Credits exhausted") {
		t.Fatalf("normalized anthropic error failed code=%d body=%s", code, body)
	}
}

func TestUpstreamStandardErrorPassthrough(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"bad input","type":"invalid_request_error","code":"bad_1"},"request_id":"r1"}`)
	}))
	defer up.Close()
	reg := registry.New(nil)
	reg.Add(registry.Model{Provider: "acme", ID: "o-model", Format: registry.FormatOpenAI, BaseURL: up.URL})
	rt := &providers.Runtime{Name: "acme", Type: "acme", Cfg: config.ProviderConfig{APIKey: "k"}}
	cfg := &config.Config{Listen: "127.0.0.1:0", Providers: map[string]config.ProviderConfig{"acme": {Type: "acme", APIKey: "k"}}}
	gw := httptest.NewServer(New(cfg, reg, map[string]*providers.Runtime{"acme": rt}).Handler())
	defer gw.Close()
	code, body := doPost(t, gw.URL+"/v1/chat/completions", `{"model":"acme/o-model","messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 400 || !strings.Contains(body, `"request_id":"r1"`) {
		t.Fatalf("standard error must passthrough verbatim code=%d body=%s", code, body)
	}
}

func TestResponsesCustomToolRestoreAndStreamFailure(t *testing.T) {
	var lastBody map[string]any
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		lastBody = m
		userText := ""
		if msgs, ok := m["messages"].([]any); ok {
			for _, mv := range msgs {
				mm, _ := mv.(map[string]any)
				if mm != nil && mm["role"] == "user" {
					userText, _ = mm["content"].(string)
				}
			}
		}
		switch userText {
		case "tool":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"done","tool_calls":[{"id":"call_p","type":"function","function":{"name":"apply_patch","arguments":"{\"input\":\"PATCH\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`)
		case "http-error":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"error":{"message":"json exploded"}}`)
		case "stream-error":
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"error\":{\"message\":\"stream exploded\"}}\n\n")
		case "stream-truncated":
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"partial\"}}]}\n\n")
		default:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		}
	}))
	defer up.Close()
	reg := registry.New(nil)
	reg.Add(registry.Model{Provider: "acme", ID: "o-model", Format: registry.FormatOpenAI, BaseURL: up.URL, ContextWindow: 1000, MaxTokens: 1000})
	rt := &providers.Runtime{Name: "acme", Type: "acme", Cfg: config.ProviderConfig{APIKey: "k"}}
	cfg := &config.Config{Listen: "127.0.0.1:0", Providers: map[string]config.ProviderConfig{"acme": {Type: "acme", APIKey: "k"}}}
	gw := httptest.NewServer(New(cfg, reg, map[string]*providers.Runtime{"acme": rt}).Handler())
	defer gw.Close()

	// Responses custom 工具经 Chat 上游调用后，响应必须还原为 custom_tool_call。
	code, body := doPost(t, gw.URL+"/v1/responses", `{"model":"acme/o-model","input":"tool","tools":[{"type":"custom","name":"apply_patch"}]}`, nil)
	if code != 200 || !strings.Contains(body, `"type":"custom_tool_call"`) || !strings.Contains(body, `"input":"PATCH"`) || strings.Contains(body, `"type":"function_call"`) {
		t.Fatalf("custom tool response code=%d body=%s", code, body)
	}
	tools, _ := lastBody["tools"].([]any)
	if len(tools) != 1 || sgetStrForTest(tools[0], "function", "name") != "apply_patch" {
		t.Fatalf("upstream tools = %#v", lastBody["tools"])
	}
	if !strings.Contains(fmt.Sprint(lastBody["tools"]), "string") {
		t.Fatalf("custom tool schema lost input string: %#v", lastBody["tools"])
	}

	// HTTP 200 的 Chat 错误 JSON 不能被当成空成功。
	code, body = doPost(t, gw.URL+"/v1/responses", `{"model":"acme/o-model","input":"http-error"}`, nil)
	if code != 502 || !strings.Contains(body, "json exploded") {
		t.Fatalf("HTTP 200 error body code=%d body=%s", code, body)
	}

	// HTTP 200 SSE 错误帧必须转成 response.failed，不能伪造 response.completed。
	code, body = doPost(t, gw.URL+"/v1/responses", `{"model":"acme/o-model","input":"stream-error","stream":true}`, nil)
	if code != 200 || !strings.Contains(body, "response.failed") || !strings.Contains(body, "stream exploded") || strings.Contains(body, "response.completed") {
		t.Fatalf("stream error code=%d body=%s", code, body)
	}

	// 没有 finish_reason 的截断流同样必须报错。
	code, body = doPost(t, gw.URL+"/v1/responses", `{"model":"acme/o-model","input":"stream-truncated","stream":true}`, nil)
	if code != 200 || !strings.Contains(body, "response.failed") || strings.Contains(body, "response.completed") {
		t.Fatalf("truncated stream code=%d body=%s", code, body)
	}
}

func sgetStrForTest(v any, keys ...string) string {
	cur := v
	for _, k := range keys {
		m, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = m[k]
	}
	s, _ := cur.(string)
	return s
}

func TestReadSSEMultipleJSONObjectsPerFrame(t *testing.T) {
	var got []string
	err := readSSE(strings.NewReader("data: {\"a\":1}{\"a\":2}\n\n"), func(name string, data map[string]any, raw string) error {
		got = append(got, fmt.Sprint(data["a"]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "1,2" {
		t.Fatalf("decoded objects = %v", got)
	}
}

func TestPricedModelExposedAndRoutable(t *testing.T) {
	_, fake := setupServer(t, "")
	// 给已启用的 deepseek-flash 附加费率，模拟 WorkBuddy 这类按模型计价的渠道。
	// id 必须保持稳定供 harness 路由，display_name 才带费率后缀。
	cfg := config.Default()
	cfg.APIKey = ""
	ds := cfg.Providers["deepseek"]
	ds.Protocols = config.BuiltinPresets["deepseek"].Protocols
	ds.BaseURL = fake.upstreamURL
	ds.ProtocolURLs = map[string]string{"openai": fake.upstreamURL, "anthropic": fake.upstreamURL, "responses": fake.upstreamURL}
	ds.Enabled = boolp(true)
	ds.Catalog = []config.ModelCatalogEntry{
		{ID: "deepseek-flash", Reasoning: true, ReasoningLevels: []string{"low", "high", "max"}},
	}
	cfg.Providers["deepseek"] = ds
	for _, n := range []string{"opencode-go", "workbuddy", "workbuddy-ai"} {
		p := cfg.Providers[n]
		p.Enabled = boolp(false)
		cfg.Providers[n] = p
	}
	reg := registry.New(nil)
	runtimes := map[string]*providers.Runtime{}
	rt, err := providers.NewRuntime(cfg, "deepseek", ds, reg)
	if err != nil {
		t.Fatal(err)
	}
	runtimes["deepseek"] = rt
	// 用带费率标签的条目替换注册表（模拟上游目录解析出的 Price）。
	reg.ReplaceProvider("deepseek", []registry.Model{{
		Provider: "deepseek", ID: "deepseek-flash", Format: registry.FormatOpenAI,
		BaseURL: fake.upstreamURL, Reasoning: true, ReasoningLevels: []string{"low", "high", "max"},
		Price: registry.ParsePriceTag(map[string]any{"credits": "x0.15", "free": false}),
	}})
	gw2 := httptest.NewServer(New(cfg, reg, runtimes).Handler())
	defer gw2.Close()

	resp, err := http.Get(gw2.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Data) != 1 || doc.Data[0]["id"] != "deepseek/deepseek-flash" ||
		doc.Data[0]["display_name"] != "deepseek/deepseek-flash (x0.15)" {
		t.Fatalf("priced model list = %+v", doc.Data)
	}
	if _, ok := doc.Data[0]["price"]; ok {
		t.Fatalf("unexpected price field: %+v", doc.Data[0])
	}
	single, err := http.Get(gw2.URL + "/v1/models/deepseek/deepseek-flash")
	if err != nil {
		t.Fatal(err)
	}
	defer single.Body.Close()
	var one map[string]any
	if err := json.NewDecoder(single.Body).Decode(&one); err != nil ||
		one["id"] != "deepseek/deepseek-flash" || one["display_name"] != "deepseek/deepseek-flash (x0.15)" {
		t.Fatalf("single priced model = %+v, %v", one, err)
	}
	if _, ok := one["price"]; ok {
		t.Fatalf("unexpected price field in single model: %+v", one)
	}
	anthropicReq, _ := http.NewRequest(http.MethodGet, gw2.URL+"/v1/models", nil)
	anthropicReq.Header.Set("anthropic-version", "2023-06-01")
	anthropicResp, err := http.DefaultClient.Do(anthropicReq)
	if err != nil {
		t.Fatal(err)
	}
	defer anthropicResp.Body.Close()
	var anthropicDoc struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.NewDecoder(anthropicResp.Body).Decode(&anthropicDoc); err != nil {
		t.Fatal(err)
	}
	if len(anthropicDoc.Data) != 1 || anthropicDoc.Data[0]["id"] != "deepseek/deepseek-flash" ||
		anthropicDoc.Data[0]["display_name"] != "deepseek/deepseek-flash (x0.15)" {
		t.Fatalf("anthropic model list = %+v", anthropicDoc.Data)
	}
	code, body := doPost(t, gw2.URL+"/v1/chat/completions", `{"model":"deepseek/deepseek-flash","messages":[{"role":"user","content":"hi"}]}`, nil)
	if code != 200 || !strings.Contains(body, "fake-reply") {
		t.Fatalf("priced chat code=%d body=%s", code, body)
	}
	fake.mu.Lock()
	upModel := fake.last["model"]
	fake.mu.Unlock()
	if upModel != "deepseek-flash" {
		t.Fatalf("upstream model = %v, want bare deepseek-flash", upModel)
	}
}
