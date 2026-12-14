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
	mu   sync.Mutex
	last map[string]any
	auth string
	path string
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
