package providers

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"providergateway/internal/config"
)

func newTestWB(t *testing.T, name string) *workBuddyProvider {
	t.Helper()
	p, err := newWorkBuddyProvider(name, config.ProviderConfig{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPrepareBodyShapesUpstream(t *testing.T) {
	p := newTestWB(t, "workbuddy")
	p.catalogMu.Lock()
	p.meta["m-only"] = wbModelMeta{OnlyReasoning: true, DefaultEffort: "high"}
	p.meta["m-free"] = wbModelMeta{OnlyReasoning: false}
	p.catalogMu.Unlock()
	body := map[string]any{
		"model": "m-only", "stream": false,
		"messages": []any{
			map[string]any{"role": "developer", "content": "sys"},
			map[string]any{"role": "user", "content": "hi"},
		},
		"tools":       []any{map[string]any{"type": "function"}},
		"tool_choice": map[string]any{"type": "function", "function": map[string]any{"name": "get_weather"}},
	}
	if err := p.prepareBody(body); err != nil {
		t.Fatal(err)
	}
	if body["stream"] != true {
		t.Fatalf("stream = %v", body["stream"])
	}
	msgs := body["messages"].([]any)
	first := msgs[0].(map[string]any)
	if first["role"] != "system" {
		t.Fatalf("developer not rewritten: %v", first)
	}
	if body["tool_choice"] != "get_weather" {
		t.Fatalf("tool_choice = %v", body["tool_choice"])
	}
	if body["reasoning_effort"] != "high" {
		t.Fatalf("onlyReasoning default = %v", body["reasoning_effort"])
	}
	body2 := map[string]any{
		"model": "m-free", "reasoning_effort": "off",
		"tools":       []any{map[string]any{"type": "function"}},
		"tool_choice": "none",
		"messages":    []any{map[string]any{"role": "user", "content": "hi"}},
	}
	if err := p.prepareBody(body2); err != nil {
		t.Fatal(err)
	}
	if _, ok := body2["reasoning_effort"]; ok {
		t.Fatalf("off reasoning_effort must be dropped: %v", body2["reasoning_effort"])
	}
	if _, ok := body2["tool_choice"]; ok {
		t.Fatalf("none tool_choice must be dropped")
	}
	if _, ok := body2["tools"]; ok {
		t.Fatalf("none must suppress tools")
	}
}

func TestEnvelopeDecryptRoundTrip(t *testing.T) {
	p := newTestWB(t, "workbuddy")
	secretBytes := make([]byte, 32)
	for i := range secretBytes {
		secretBytes[i] = byte(i + 1)
	}
	secret := base64.StdEncoding.EncodeToString(secretBytes)
	p.secret = secret
	key := sha256.Sum256([]byte(secret))
	sum := sha256.Sum256(key[:])
	keyID := hex.EncodeToString(sum[:])[:16]
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, 12)
	for i := range nonce {
		nonce[i] = byte(i)
	}
	plain := "test-access-token-123"
	ct := gcm.Seal(nil, nonce, []byte(plain), buildWbAAD(keyID, 1))
	tag := ct[len(ct)-16:]
	ciphertext := ct[:len(ct)-16]
	inner := map[string]any{
		"suite": 1, "keyId": keyID,
		"nonce":      base64.StdEncoding.EncodeToString(nonce),
		"authTag":    base64.StdEncoding.EncodeToString(tag),
		"ciphertext": base64.StdEncoding.EncodeToString(ciphertext),
	}
	rawInner, _ := json.Marshal(inner)
	envelope := base64.StdEncoding.EncodeToString(rawInner)
	got, err := p.decryptEnvelope(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if got != plain {
		t.Fatalf("decrypted = %q, want %q", got, plain)
	}
}

func TestParseModelRowInternationalClamp(t *testing.T) {
	row := map[string]any{
		"id": "gpt-x", "maxInputTokens": float64(200000), "maxOutputTokens": float64(32000),
		"supportsImages": true, "supportsReasoning": true, "onlyReasoning": true,
		"contextWindow": map[string]any{"defaultLength": float64(128000), "supportedLengths": []any{float64(128000), float64(500000)}},
		"reasoning":     map[string]any{"supportedEfforts": []any{"low", "high", "bogus"}, "defaultEffort": "high"},
	}
	m, meta, ok := parseWbModelRow("workbuddy-ai", "https://example.com/v2", row, true)
	if !ok {
		t.Fatal("row rejected")
	}
	if m.ContextWindow != 200000 {
		t.Fatalf("contextWindow = %d, want clamped 200000", m.ContextWindow)
	}
	if m.MaxTokens != 32000 || len(m.Input) != 2 {
		t.Fatalf("model = %+v", m)
	}
	if !meta.OnlyReasoning || meta.DefaultEffort != "high" || len(meta.SupportedEfforts) != 2 {
		t.Fatalf("meta = %+v", meta)
	}
	bad := map[string]any{"id": "x", "disabled": true, "maxInputTokens": float64(10), "maxOutputTokens": float64(10)}
	if _, _, ok := parseWbModelRow("workbuddy", "https://example.com/v2", bad, false); ok {
		t.Fatal("disabled row must be rejected")
	}
}

func TestRegionDetection(t *testing.T) {
	cases := map[string]string{
		"":                         "cn",
		"codebuddy.cn":             "cn",
		"workbuddy.ai":             "global",
		"eu.workbuddy.ai":          "global",
		"WORKBUDDY.AI":             "global",
		"notworkbuddy.ai.evil.com": "cn",
	}
	for domain, want := range cases {
		c := &wbCredential{Domain: domain}
		if c.region() != want {
			t.Fatalf("domain %q region=%s want %s", domain, c.region(), want)
		}
	}
}

func TestPrepareBodyDropsEmptyContentMessages(t *testing.T) {
	p := newTestWB(t, "workbuddy")
	msgs := []any{
		map[string]any{"role": "system", "content": "sys"},
		map[string]any{"role": "user", "content": "hi"},
		map[string]any{"role": "assistant", "content": ""},
		map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": ""}}},
		map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": "get_weather", "arguments": "{}"}}}},
		map[string]any{"role": "tool", "tool_call_id": "call_1", "content": "sunny"},
		map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}}}},
		map[string]any{"role": "user", "content": "again"},
	}
	body := map[string]any{"model": "kimi-k3.2-flash", "messages": msgs}
	if err := p.prepareBody(body); err != nil {
		t.Fatal(err)
	}
	got := body["messages"].([]any)
	want := []any{
		map[string]any{"role": "system", "content": "sys"},
		map[string]any{"role": "user", "content": "hi"},
		msgs[4],
		msgs[5],
		msgs[6],
		map[string]any{"role": "user", "content": "again"},
	}
	if len(got) != len(want) {
		t.Fatalf("messages len = %d, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if fmt.Sprint(got[i]) != fmt.Sprint(want[i]) {
			t.Fatalf("messages[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
}

func TestPrepareBodyKeepsToolResultsAndDefersSystem(t *testing.T) {
	p := newTestWB(t, "workbuddy")
	msgs := []any{
		map[string]any{"role": "user", "content": "hi"},
		map[string]any{"role": "assistant", "content": nil, "reasoning_content": "think", "tool_calls": []any{
			map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": "f", "arguments": "{}"}},
			map[string]any{"id": "call_2", "type": "function", "function": map[string]any{"name": "g", "arguments": "{}"}},
		}},
		map[string]any{"role": "developer", "content": []any{map[string]any{"type": "input_text", "text": "notice"}}},
		map[string]any{"role": "tool", "tool_call_id": "call_1", "content": ""},
		map[string]any{"role": "tool", "tool_call_id": "", "content": "附加目标"},
		map[string]any{"role": "tool", "tool_call_id": "call_2", "content": "ok"},
		map[string]any{"role": "user", "content": "after"},
	}
	body := map[string]any{"model": "kimi-k3.2-flash", "messages": msgs}
	if err := p.prepareBody(body); err != nil {
		t.Fatal(err)
	}
	got := body["messages"].([]any)
	wantRoles := []string{"user", "assistant", "tool", "tool", "system", "user", "user"}
	if len(got) != len(wantRoles) {
		t.Fatalf("messages len = %d, want %d: %#v", len(got), len(wantRoles), got)
	}
	for i, want := range wantRoles {
		if role := strField(asStringMap(got[i]), "role"); role != want {
			t.Fatalf("messages[%d].role = %q, want %q: %#v", i, role, want, got)
		}
	}
	if got := strField(asStringMap(got[1]), "reasoning_content"); got != "think" {
		t.Fatalf("assistant reasoning_content = %q, want think", got)
	}
	if got := strField(asStringMap(got[2]), "tool_call_id"); got != "call_1" {
		t.Fatalf("empty tool result dropped or reordered: %#v", got)
	}
	if got := testContentText(asStringMap(got[2])["content"]); got != "(empty)" {
		t.Fatalf("empty tool result content = %q, want (empty)", got)
	}
	if got := strField(asStringMap(got[3]), "tool_call_id"); got != "call_2" {
		t.Fatalf("tool_call_id = %q, want call_2", got)
	}
	if got := testContentText(asStringMap(got[4])["content"]); got != "notice" {
		t.Fatalf("deferred system content = %q", got)
	}
	if got := testContentText(asStringMap(got[5])["content"]); got != "附加目标" {
		t.Fatalf("additional context content = %q", got)
	}
	if _, ok := asStringMap(got[5])["tool_call_id"]; ok {
		t.Fatalf("converted context message still has tool_call_id: %#v", got[5])
	}
}

func testContentText(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, pv := range c {
			if pm := asStringMap(pv); pm != nil {
				b.WriteString(strField(pm, "text"))
			}
		}
		return b.String()
	}
	return ""
}
