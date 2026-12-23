package providers

import (
	"strings"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func TestDeepSeekSupportsOpenAIAndAnthropic(t *testing.T) { // 三协议全支持（2026-12-14 核实）
	rt := &Runtime{Name: "deepseek", Type: "custom"}
	models := newGenericProvider("deepseek", config.ApplyPreset("deepseek", config.ProviderConfig{Type: "custom"}), "custom").models()
	found := false
	for _, m := range models {
		if m.ID != "deepseek-flash" {
			continue
		}
		found = true
		if !m.Supports(registry.FormatOpenAI) || !m.Supports(registry.FormatAnthropic) {
			t.Fatalf("%s should support openai+anthropic, got %v", m.ID, m.SupportedFormats())
		}
		if !m.Supports(registry.FormatResponses) {
			t.Fatalf("%s should support responses (official Responses API)", m.ID)
		}
		base, ok := m.BaseFor(registry.FormatAnthropic)
		if !ok || !strings.HasSuffix(base, "/anthropic") {
			t.Fatalf("anthropic base = %q ok=%v", base, ok)
		}
		url := rt.URLForFormat(&m, registry.FormatAnthropic)
		if !strings.HasSuffix(url, "/anthropic/v1/messages") {
			t.Fatalf("anthropic url = %q", url)
		}
	}
	if !found {
		t.Fatal("deepseek-flash missing from built-in catalog")
	}
}

func TestOpenCodeGoAllFormatsSupported(t *testing.T) {
	models := newGenericProvider("opencode-go", config.ApplyPreset("opencode-go", config.ProviderConfig{Type: "custom"}), "custom").models()
	if len(models) == 0 {
		t.Fatal("no opencode-go models")
	}
	for _, m := range models {
		for _, f := range []registry.Format{registry.FormatOpenAI, registry.FormatAnthropic, registry.FormatResponses} {
			if !m.Supports(f) {
				t.Fatalf("model %s missing support for %s", m.ID, f)
			}
		}
	}
}

func TestWorkBuddyOnlyOpenAI(t *testing.T) {
	p := newTestWB(t, "workbuddy")
	models := p.staticFallbackModels()
	if len(models) == 0 {
		t.Fatal("no static models")
	}
	for _, m := range models {
		if !m.Supports(registry.FormatOpenAI) {
			t.Fatalf("%s should support openai", m.ID)
		}
		if m.Supports(registry.FormatAnthropic) || m.Supports(registry.FormatResponses) {
			t.Fatalf("%s must only support openai, got %v", m.ID, m.SupportedFormats())
		}
	}
}

func TestOpenCodeGoCatalogSanity(t *testing.T) {
	models := newGenericProvider("opencode-go", config.ApplyPreset("opencode-go", config.ProviderConfig{Type: "custom"}), "custom").models()
	if len(models) < 25 {
		t.Fatalf("opencode-go catalog too small: %d models", len(models))
	}
	seen := map[string]bool{}
	geminiFound := false
	for _, m := range models {
		if m.ID == "" || seen[m.ID] {
			t.Fatalf("empty or duplicate model id %q", m.ID)
		}
		seen[m.ID] = true
		if m.ContextWindow <= 0 || m.MaxTokens <= 0 {
			t.Fatalf("model %s missing context/max tokens: %+v", m.ID, m)
		}
		switch m.Format {
		case registry.FormatAnthropic:
			if !strings.HasSuffix(m.BaseURL, "/anthropic") {
				t.Fatalf("model %s anthropic base = %q", m.ID, m.BaseURL)
			}
		case registry.FormatOpenAI, registry.FormatResponses:
			if !strings.HasSuffix(m.BaseURL, "/openai/v1") {
				t.Fatalf("model %s openai-family base = %q", m.ID, m.BaseURL)
			}
		default:
			t.Fatalf("model %s unknown format %q", m.ID, m.Format)
		}
		if m.ID == "gemini-4-argon" {
			geminiFound = true
			if m.Format != registry.FormatOpenAI {
				t.Fatalf("gemini-4-argon must go via gateway openai entry, got %s", m.Format)
			}
		}
	}
	if !geminiFound {
		t.Fatal("gemini-4-argon missing from catalog (google-generative-ai mapping broken?)")
	}
}
