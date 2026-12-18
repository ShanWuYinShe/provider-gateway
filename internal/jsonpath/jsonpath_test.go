package jsonpath

import (
	"reflect"
	"testing"
)

func TestLookup(t *testing.T) {
	root := map[string]any{
		"data": map[string]any{
			"total":     float64(20),
			"balance":   "12.5",
			"items":     []any{map[string]any{"name": "a", "used": float64(3)}, map[string]any{"name": "b"}},
			"a.b":       float64(7),
			"strange-к": true,
		},
	}
	cases := map[string]any{
		"data.total":             float64(20),
		"$.data.balance":         "12.5",
		"data.items[1].name":     "b",
		"data.items.0.used":      float64(3),
		`data["a.b"]`:            float64(7),
		`$['data']['strange-к']`: true,
		"data.items[0]":          root["data"].(map[string]any)["items"].([]any)[0],
	}
	for path, want := range cases {
		got, ok, err := Lookup(root, path)
		if err != nil || !ok {
			t.Fatalf("Lookup(%q) ok=%v err=%v", path, ok, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Lookup(%q) = %#v, want %#v", path, got, want)
		}
	}
	for _, path := range []string{"data.missing", "data.items[9].name", "data.items[1].used", "data.total.x"} {
		if _, ok, err := Lookup(root, path); ok || err != nil {
			t.Fatalf("missing Lookup(%q) ok=%v err=%v", path, ok, err)
		}
	}
}

func TestValidate(t *testing.T) {
	for _, path := range []string{"data.balance", "$.data.balance", "data.items[0].x", `data["a.b"]`, `$['x']`, "$", "x"} {
		if err := Validate(path); err != nil {
			t.Fatalf("Validate(%q) = %v", path, err)
		}
	}
	for _, path := range []string{"", "data..x", "data.", "data[foo]", "data[", "data[]", "data[0]x", `data["x]`, "$x"} {
		if err := Validate(path); err == nil {
			t.Fatalf("Validate(%q) must fail", path)
		}
	}
}
