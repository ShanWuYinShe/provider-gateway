package providers

import "sort"

// normalizeContextWindows 归一化渠道声明的上下文档位：去重、升序，并丢弃超过 limit 的值。
// limit<=0 时不做上限裁剪。
func normalizeContextWindows(values []int, limit int) []int {
	out := make([]int, 0, len(values))
	seen := make(map[int]bool, len(values))
	for _, v := range values {
		if v <= 0 || seen[v] {
			continue
		}
		if limit > 0 && v > limit {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Ints(out)
	return out
}

// resolveContextWindows 归一化某模型声明的上下文大小：
// limit 是模型自身上限，values 是渠道声明的候选档位（可为空）。
// 返回（模型上限，候选档位列表）：values 为空时只有 limit 一档；
// values 里超过 limit 的值按 limit 裁剪；limit 本身始终出现在列表里。
func resolveContextWindows(limit int, values []int) (int, []int) {
	opts := normalizeContextWindows(values, 0)
	if limit <= 0 {
		if len(opts) == 0 {
			return 0, nil
		}
		return opts[len(opts)-1], opts
	}
	opts = normalizeContextWindows(opts, limit)
	if len(opts) == 0 {
		return limit, []int{limit}
	}
	if opts[len(opts)-1] != limit {
		opts = append(opts, limit)
	}
	return limit, opts
}
