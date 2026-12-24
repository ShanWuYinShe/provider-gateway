package registry

import "testing"

func TestParsePriceTag(t *testing.T) {
	cases := []struct {
		billing map[string]any
		want    string
		free    bool
	}{
		{map[string]any{"credits": "x0.15", "free": false}, "x0.15", false},
		{map[string]any{"credits": "x0.29 credits", "free": false}, "x0.29", false},
		{map[string]any{"credits": "x0.7", "free": false}, "x0.7", false},
		{map[string]any{"credits": "x0.00", "free": true}, "免费", true},
		{map[string]any{"credits": "x0.00", "badges": []any{"限时免费"}, "free": true}, "免费", true},
		{map[string]any{"credits": "x0.00", "free": false}, "免费", true},
		{map[string]any{"credits": 0.08, "free": false}, "x0.08", false},
		{map[string]any{"free": true}, "免费", true},
		{map[string]any{"free": false}, "", false},
		{nil, "", false},
		{map[string]any{"credits": "x1.33 credits"}, "x1.33", false},
	}
	for _, tc := range cases {
		tag := ParsePriceTag(tc.billing)
		if tag.Display() != tc.want || tag.Free != tc.free {
			t.Fatalf("ParsePriceTag(%v) = %+v display=%q, want %q free=%v", tc.billing, tag, tag.Display(), tc.want, tc.free)
		}
	}
}

func TestPublicIDWithPriceAndResolve(t *testing.T) {
	r := New(nil)
	r.Add(Model{
		Provider: "workbuddy-ai", ID: "glm-5.3", Format: FormatOpenAI,
		Price: ParsePriceTag(map[string]any{"credits": "x0.69", "free": false}),
	})
	r.Add(Model{
		Provider: "workbuddy", ID: "hy4flash-free", Format: FormatOpenAI,
		Price: ParsePriceTag(map[string]any{"credits": "x0.00", "free": true}),
	})
	r.Add(Model{Provider: "deepseek", ID: "deepseek-flash", Format: FormatOpenAI})

	byID := map[string]*Model{}
	for _, m := range r.Models() {
		byID[m.PublicID()] = m
	}
	if got := byID["workbuddy-ai/glm-5.3"].DisplayName(); got != "workbuddy-ai/glm-5.3 (x0.69)" {
		t.Fatalf("priced public id = %q", got)
	}
	if got := byID["workbuddy/hy4flash-free"].DisplayName(); got != "workbuddy/hy4flash-free (免费)" {
		t.Fatalf("free public id = %q", got)
	}
	if got := byID["deepseek/deepseek-flash"].DisplayName(); got != "deepseek/deepseek-flash" {
		t.Fatalf("unpriced public id = %q", got)
	}
	if m, err := r.Resolve("workbuddy-ai/glm-5.3 (x0.69)"); err == nil {
		t.Fatalf("display name must not resolve as model id: %+v", m)
	}
	if _, err := r.Resolve("workbuddy-ai/glm-5.3"); err != nil {
		t.Fatalf("canonical id must resolve: %v", err)
	}
}

func TestDisplayNameWithDisplayAliasKeepsPriceSuffix(t *testing.T) {
	m := Model{
		Provider:     "workbuddy-ai",
		ID:           "glm-5.3",
		Price:        ParsePriceTag(map[string]any{"credits": "x0.69", "free": false}),
		DisplayAlias: "  主力模型  ",
	}
	if got := m.DisplayName(); got != "主力模型 (x0.69)" {
		t.Fatalf("DisplayName = %q", got)
	}
	if got := m.PublicID(); got != "workbuddy-ai/glm-5.3" {
		t.Fatalf("PublicID changed: %q", got)
	}
	free := Model{
		Provider:     "workbuddy",
		ID:           "hy4flash-free",
		Price:        ParsePriceTag(map[string]any{"credits": "x0.00", "free": true}),
		DisplayAlias: "免费快闪",
	}
	if got := free.DisplayName(); got != "免费快闪 (免费)" {
		t.Fatalf("free DisplayName = %q", got)
	}
}
