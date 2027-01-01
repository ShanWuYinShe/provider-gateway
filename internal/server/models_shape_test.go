package server

import (
	"encoding/json"
	"net/http"
	"testing"
)

// 网关的 /v1/models 必须保持 OpenAI 形状，不能变成 Codex 的原生目录形状。
//
// Codex 会先试从 provider 拉远程模型目录：它要的是 {"models":[ModelInfo…]}，
// 且每条都要带 base_instructions。我们的 OpenAI 形状它解析不了 →
// 刷新失败后它继续用应用导出到磁盘的那份目录，那份里才有为每个模型选定的
// 上下文窗口。一旦这里改成 Codex 原生形状，Codex 就会优先用远程目录，
// 导出的每模型窗口就白导了。
func TestModelsEndpointStaysOpenAIShaped(t *testing.T) {
	gw, _ := setupServer(t, "")
	resp, err := http.Get(gw.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["models"]; ok {
		t.Fatalf("/v1/models 出现了顶层 models 键：那是 Codex 原生目录形状，Codex 会改用远程目录")
	}
	data, ok := doc["data"].([]any)
	if !ok || len(data) == 0 {
		t.Fatalf("/v1/models 的 data = %#v，want 非空数组", doc["data"])
	}
	for _, raw := range data {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if _, ok := m["id"]; !ok {
			t.Fatalf("模型条目缺少 id：OpenAI 形状靠 id 标识：%v", m)
		}
		if _, ok := m["slug"]; ok {
			t.Fatalf("模型条目出现了 slug：那是 Codex 原生目录的字段名，会让 Codex 改用远程目录：%v", m)
		}
		if _, ok := m["base_instructions"]; ok {
			t.Fatalf("模型条目出现了 base_instructions：Codex 解析远程目录时要求每条都带它：%v", m)
		}
	}
}
