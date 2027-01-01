package providers

import (
	"testing"

	"providergateway/internal/config"
)

// 上游目录里没有 reasoning 字段 ≠ 明确声明不支持推理。
func TestWbModelRowReasoningDeclaration(t *testing.T) {
	base := func() map[string]any {
		return map[string]any{"id": "m1", "maxInputTokens": 100000, "maxOutputTokens": 1000}
	}
	cases := []struct {
		name         string
		row          map[string]any
		wantDeclared bool
	}{
		{name: "什么都没写：只能说不知道", row: base(), wantDeclared: false},
		{name: "只带档位元数据：没说支不支持推理", row: func() map[string]any {
			r := base()
			r["reasoning"] = map[string]any{"supportedEfforts": []any{"low", "high"}}
			return r
		}(), wantDeclared: false},
		{name: "明确声明 supportsReasoning=false", row: func() map[string]any {
			r := base()
			r["supportsReasoning"] = false
			return r
		}(), wantDeclared: true},
		{name: "明确声明 supportsReasoning=true", row: func() map[string]any {
			r := base()
			r["supportsReasoning"] = true
			return r
		}(), wantDeclared: false},
	}
	for _, tc := range cases {
		m, _, ok := parseWbModelRow("workbuddy", "https://example.com/v2", tc.row, false)
		if !ok {
			t.Fatalf("%s: 行被拒绝", tc.name)
		}
		if m.NonReasoning != tc.wantDeclared {
			t.Fatalf("%s: NonReasoning = %v, want %v", tc.name, m.NonReasoning, tc.wantDeclared)
		}
	}
}

// 静态目录条目：没写推理信息就是「没说」，不能替渠道断言非推理。
func TestGenericStaticCatalogNonReasoningDeclaration(t *testing.T) {
	plain := genericEntryModel("custom", "https://example.com/v1", config.ModelCatalogEntry{ID: "plain", ContextWindow: 100000})
	if plain.NonReasoning {
		t.Fatal("没写推理信息的条目不能被断言成非推理")
	}
	declared := genericEntryModel("custom", "https://example.com/v1", config.ModelCatalogEntry{ID: "declared", ContextWindow: 100000, NonReasoning: true})
	if !declared.NonReasoning {
		t.Fatal("显式声明 nonReasoning 的条目应当是非推理")
	}
	// 写了推理档位时不能同时是非推理。
	levels := genericEntryModel("custom", "https://example.com/v1", config.ModelCatalogEntry{ID: "lv", ContextWindow: 100000, NonReasoning: true, ReasoningLevels: []string{"low"}})
	if levels.NonReasoning {
		t.Fatal("有推理档位的条目不能是非推理")
	}
}
