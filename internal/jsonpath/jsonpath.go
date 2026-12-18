// Package jsonpath implements the small JSON path syntax used by custom quota maps.
// Supported: dotted object keys, numeric array indexes (a[0].b or a.0.b),
// quoted bracket keys (a["key.with.dots"]), and an optional leading "$".
package jsonpath

import (
	"fmt"
	"strconv"
	"strings"
)

type step struct {
	key     string
	index   int
	isIndex bool
}

func parse(path string) ([]step, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("path is empty")
	}
	if path[0] == '$' {
		path = path[1:]
		if path == "" {
			return nil, nil
		}
		if path[0] != '.' && path[0] != '[' {
			return nil, fmt.Errorf("expected . or [ after $")
		}
	}
	var steps []step
	i := 0
	for i < len(path) {
		if path[i] == '.' {
			i++
			if i >= len(path) {
				return nil, fmt.Errorf("trailing dot")
			}
			if path[i] == '.' || path[i] == '[' {
				return nil, fmt.Errorf("empty path segment")
			}
		}
		if path[i] == '[' {
			st, next, err := parseBracket(path, i)
			if err != nil {
				return nil, err
			}
			steps = append(steps, st)
			i = next
			if i < len(path) && path[i] != '.' && path[i] != '[' {
				return nil, fmt.Errorf("expected . or [ after ] at position %d", i)
			}
			continue
		}
		start := i
		for i < len(path) && path[i] != '.' && path[i] != '[' {
			i++
		}
		if i == start {
			return nil, fmt.Errorf("empty field name at position %d", i)
		}
		steps = append(steps, step{key: path[start:i]})
	}
	return steps, nil
}

func parseBracket(path string, i int) (step, int, error) {
	i++ // skip [
	for i < len(path) && (path[i] == ' ' || path[i] == '\t') {
		i++
	}
	if i >= len(path) {
		return step{}, 0, fmt.Errorf("unterminated bracket")
	}
	if path[i] == '"' || path[i] == '\'' {
		quote := path[i]
		i++
		var b strings.Builder
		closed := false
		for i < len(path) {
			c := path[i]
			if c == '\\' {
				i++
				if i >= len(path) {
					return step{}, 0, fmt.Errorf("unterminated escape in bracket")
				}
				b.WriteByte(path[i])
				i++
				continue
			}
			i++
			if c == quote {
				closed = true
				break
			}
			b.WriteByte(c)
		}
		if !closed {
			return step{}, 0, fmt.Errorf("unterminated quoted key")
		}
		for i < len(path) && (path[i] == ' ' || path[i] == '\t') {
			i++
		}
		if i >= len(path) || path[i] != ']' {
			return step{}, 0, fmt.Errorf("expected ] after quoted key")
		}
		return step{key: b.String()}, i + 1, nil
	}
	start := i
	for i < len(path) && path[i] != ']' {
		i++
	}
	if i >= len(path) {
		return step{}, 0, fmt.Errorf("unterminated bracket")
	}
	raw := strings.TrimSpace(path[start:i])
	if raw == "" {
		return step{}, 0, fmt.Errorf("empty bracket expression")
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			return step{}, 0, fmt.Errorf("bracket index %q is not a non-negative integer", raw)
		}
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return step{}, 0, fmt.Errorf("invalid bracket index %q", raw)
	}
	return step{index: n, isIndex: true}, i + 1, nil
}

// Validate checks path syntax without requiring a value.
func Validate(path string) error {
	_, err := parse(path)
	return err
}

// Lookup resolves path against JSON-decoded values (map[string]any, []any, scalars).
// A found value can itself be nil (JSON null); ok reports whether the path exists.
func Lookup(root any, path string) (any, bool, error) {
	steps, err := parse(path)
	if err != nil {
		return nil, false, fmt.Errorf("invalid JSON path %q: %w", path, err)
	}
	cur := root
	for _, st := range steps {
		if st.isIndex {
			arr, ok := cur.([]any)
			if !ok || st.index < 0 || st.index >= len(arr) {
				return nil, false, nil
			}
			cur = arr[st.index]
			continue
		}
		switch v := cur.(type) {
		case map[string]any:
			val, ok := v[st.key]
			if !ok {
				return nil, false, nil
			}
			cur = val
		case []any:
			n, convErr := strconv.Atoi(st.key)
			if convErr != nil || n < 0 || n >= len(v) {
				return nil, false, nil
			}
			cur = v[n]
		default:
			return nil, false, nil
		}
	}
	return cur, true, nil
}
