package providers

import (
	"reflect"
	"testing"

	"providergateway/internal/config"
	"providergateway/internal/registry"
)

func collectReasoningLevels(t *testing.T, models []registry.Model) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, m := range models {
		out[m.ID] = m.ReasoningLevels
	}
	return out
}

func TestBuiltinProviderReasoningLevels(t *testing.T) {
	ds := collectReasoningLevels(t, newGenericProvider("deepseek", config.ApplyPreset("deepseek", config.ProviderConfig{Type: "custom"}), "custom").models())
	if want := []string{"low", "high", "max"}; !reflect.DeepEqual(ds["deepseek-flash"], want) {
		t.Fatalf("deepseek-flash levels = %v, want %v", ds["deepseek-flash"], want)
	}
	if want := []string{"high", "max"}; !reflect.DeepEqual(ds["deepseek-v4-pro"], want) {
		t.Fatalf("deepseek-v4-pro levels = %v, want %v", ds["deepseek-v4-pro"], want)
	}

	oc := collectReasoningLevels(t, newGenericProvider("opencode-go", config.ApplyPreset("opencode-go", config.ProviderConfig{Type: "custom"}), "custom").models())
	cases := map[string][]string{
		"deepseek-v4.1-flash": {"low", "high", "max"},
		"claude-haiku-5-5":    {"minimal", "low", "medium", "high", "xhigh", "max"},
		"hy4":                 {"high"},
		"minimax-m3":          {"minimal", "low", "medium", "high"},
		"kimi-k3":             {"max"},
	}
	for id, want := range cases {
		if got := oc[id]; !reflect.DeepEqual(got, want) {
			t.Fatalf("opencode-go/%s levels = %v, want %v", id, got, want)
		}
	}
}

func TestWorkBuddyReasoningLevels(t *testing.T) {
	cn := newTestWB(t, "workbuddy")
	cnModels := collectReasoningLevels(t, cn.staticFallbackModels())
	if want := []string{"low", "high"}; !reflect.DeepEqual(cnModels["hy3-x"], want) {
		t.Fatalf("workbuddy hy3-x levels = %v, want %v", cnModels["hy3-x"], want)
	}
	if want := []string{"high"}; !reflect.DeepEqual(cnModels["auto"], want) {
		t.Fatalf("workbuddy auto levels = %v, want default fallback %v", cnModels["auto"], want)
	}

	ai := newTestWB(t, "workbuddy-ai")
	aiModels := collectReasoningLevels(t, ai.staticFallbackModels())
	if want := []string{"low", "medium", "high", "xhigh", "max"}; !reflect.DeepEqual(aiModels["gpt-5.6-luna"], want) {
		t.Fatalf("workbuddy-ai gpt-5.6-luna levels = %v, want %v", aiModels["gpt-5.6-luna"], want)
	}
	if got := aiModels["default-model"]; len(got) != 0 {
		t.Fatalf("workbuddy-ai default-model (no reasoning) levels = %v, want empty", got)
	}

	row := map[string]any{
		"id": "hy3-x", "maxInputTokens": float64(192000), "maxOutputTokens": float64(64000),
		"supportsReasoning": true, "onlyReasoning": true,
		"reasoning": map[string]any{"supportedEfforts": []any{"high", "low", "bogus"}, "defaultEffort": "high"},
	}
	m, _, ok := parseWbModelRow("workbuddy", "https://example.com/v2", row, false)
	if !ok {
		t.Fatal("row rejected")
	}
	if want := []string{"low", "high"}; !reflect.DeepEqual(m.ReasoningLevels, want) {
		t.Fatalf("parsed row levels = %v, want %v", m.ReasoningLevels, want)
	}
}
