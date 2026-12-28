package registry

import "testing"

func testModel(provider, id string) Model {
	return Model{Provider: provider, ID: id, Format: FormatOpenAI, BaseURL: "https://example.com",
		AltBase:       map[Format]string{FormatAnthropic: "https://example.com/anthropic"},
		ContextWindow: 1000, MaxTokens: 100, Input: []string{"text"}}
}

func TestResolveAliasFullBareAmbiguous(t *testing.T) {
	r := New(map[string]string{"flash": "deepseek/deepseek-flash"})
	r.Add(testModel("deepseek", "deepseek-flash"))
	r.Add(testModel("deepseek", "deepseek-v4-pro"))
	r.Add(testModel("opencode-go", "deepseek-v4-pro"))
	for name, want := range map[string]string{
		"flash":                       "deepseek/deepseek-flash",
		"deepseek/deepseek-flash":     "deepseek/deepseek-flash",
		"deepseek-flash":              "deepseek/deepseek-flash",
		"opencode-go/deepseek-v4-pro": "opencode-go/deepseek-v4-pro",
	} {
		m, err := r.Resolve(name)
		if err != nil || m.PublicID() != want {
			t.Fatalf("Resolve(%q) = %v, %v want %s", name, m, err, want)
		}
	}
	if _, err := r.Resolve("deepseek-v4-pro"); err == nil {
		t.Fatal("ambiguous bare id must error")
	}
	if _, err := r.Resolve("nope"); err == nil {
		t.Fatal("unknown model must error")
	}
}

func TestAliasesAreCopiedAndReplaceable(t *testing.T) {
	aliases := map[string]string{"flash": "deepseek/deepseek-flash"}
	r := New(aliases)
	r.Add(testModel("deepseek", "deepseek-flash"))
	delete(aliases, "flash")
	if _, err := r.Resolve("flash"); err != nil {
		t.Fatalf("registry retained caller's mutable map: %v", err)
	}
	r.SetAliases(map[string]string{"main": "deepseek/deepseek-flash"})
	if _, err := r.Resolve("flash"); err == nil {
		t.Fatal("replaced alias still resolves")
	}
	if _, err := r.Resolve("main"); err != nil {
		t.Fatalf("replacement alias missing: %v", err)
	}
}

func TestReplaceProviderReportsChange(t *testing.T) {
	r := New(nil)
	r.Add(testModel("deepseek", "deepseek-flash"))
	r.Add(testModel("opencode-go", "glm-5.3"))
	same := []Model{testModel("deepseek", "deepseek-flash")}
	if r.ReplaceProvider("deepseek", same) {
		t.Fatal("identical replacement must report no change")
	}
	changedModel := testModel("deepseek", "deepseek-flash")
	changedModel.ContextWindow = 2000
	if !r.ReplaceProvider("deepseek", []Model{changedModel}) {
		t.Fatal("field change must be reported")
	}
	if !r.ReplaceProvider("deepseek", []Model{testModel("deepseek", "deepseek-v4-pro")}) {
		t.Fatal("id change must be reported")
	}
	if !r.ReplaceProvider("deepseek", nil) {
		t.Fatal("removal must be reported")
	}
	if r.ReplaceProvider("deepseek", nil) {
		t.Fatal("second empty replacement must report no change")
	}
	m, err := r.Resolve("opencode-go/glm-5.3")
	if err != nil || m.ID != "glm-5.3" {
		t.Fatalf("other provider must be untouched: %v %v", m, err)
	}
}

func TestDisplayAliasesSurviveRegistrationAndReplacement(t *testing.T) {
	r := New(nil)
	r.SetDisplayAliases(map[string]string{"deepseek/deepseek-flash": "  主力快闪  "})
	r.Add(testModel("deepseek", "deepseek-flash"))

	m, err := r.Resolve("deepseek/deepseek-flash")
	if err != nil {
		t.Fatal(err)
	}
	if m.PublicID() != "deepseek/deepseek-flash" || m.DisplayName() != "主力快闪" {
		t.Fatalf("registered model = id %q display %q", m.PublicID(), m.DisplayName())
	}
	if _, err := r.Resolve("主力快闪"); err == nil {
		t.Fatal("display alias must not become a routing name")
	}

	replacement := testModel("deepseek", "deepseek-flash")
	replacement.ContextWindow = 2000
	if !r.ReplaceProvider("deepseek", []Model{replacement}) {
		t.Fatal("catalog refresh must be reported")
	}
	m, err = r.Resolve("deepseek/deepseek-flash")
	if err != nil {
		t.Fatal(err)
	}
	if m.DisplayAlias != "主力快闪" || m.DisplayName() != "主力快闪" {
		t.Fatalf("alias lost after replacement: %+v", m)
	}

	r.SetDisplayAliases(nil)
	m, err = r.Resolve("deepseek/deepseek-flash")
	if err != nil {
		t.Fatal(err)
	}
	if m.DisplayAlias != "" || m.DisplayName() != "deepseek/deepseek-flash" {
		t.Fatalf("alias not cleared: %+v", m)
	}
}

func TestSupportedFormatsOrder(t *testing.T) {
	m := testModel("deepseek", "deepseek-flash")
	got := m.SupportedFormats()
	want := []Format{FormatOpenAI, FormatAnthropic}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("SupportedFormats = %v want %v", got, want)
	}
	if _, ok := m.BaseFor(FormatResponses); ok {
		t.Fatal("unsupported format must not return a base")
	}
}
