package translate

import (
	"encoding/json"
	"strings"
	"testing"

	"providergateway/internal/registry"
)

func mustMap(t *testing.T, s string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return m
}

func testModel() *registry.Model {
	return &registry.Model{Provider: "deepseek", ID: "deepseek-flash", Format: registry.FormatOpenAI, BaseURL: "https://api.deepseek.com", ContextWindow: 1000000, MaxTokens: 384000}
}

func TestChatToAnthropicBasic(t *testing.T) {
	req := mustMap(t, `{"model": "deepseek/deepseek-flash", "max_tokens": 100000, "reasoning_effort": "high", "tools": [{"type": "function", "function": {"name": "get_weather", "description": "weather", "parameters": {"type": "object", "properties": {"city": {"type": "string"}}}}}], "messages": [{"role": "system", "content": "Be helpful."}, {"role": "user", "content": "hi"}, {"role": "assistant", "content": "", "tool_calls": [{"id": "call_1", "type": "function", "function": {"name": "get_weather", "arguments": "{\"city\": \"SF\"}"}}]}, {"role": "tool", "tool_call_id": "call_1", "content": "sunny"}]}`)
	out, err := chatToAnthropic(req, testModel())
	if err != nil {
		t.Fatal(err)
	}
	if out["system"] != "Be helpful." {
		t.Fatalf("system = %v", out["system"])
	}
	msgs, _ := out["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages len = %d: %v", len(msgs), out["messages"])
	}
	first := msgs[0].(map[string]any)
	if first["role"] != "user" {
		t.Fatalf("first role = %v", first["role"])
	}
	second := msgs[1].(map[string]any)
	blocks, _ := second["content"].([]any)
	if len(blocks) != 1 {
		t.Fatalf("second blocks = %v", blocks)
	}
	toolUse := blocks[0].(map[string]any)
	if toolUse["type"] != "tool_use" || toolUse["name"] != "get_weather" {
		t.Fatalf("tool_use = %v", toolUse)
	}
	if th, ok := out["thinking"].(map[string]any); !ok || th["type"] != "enabled" {
		t.Fatalf("thinking = %v", out["thinking"])
	}
	if out["max_tokens"] == nil {
		t.Fatal("max_tokens missing")
	}
}

func TestAnthropicToChatBasic(t *testing.T) {
	req := mustMap(t, `{"model":"x","system":"Be helpful.","max_tokens":500,"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]},{"role":"assistant","content":[{"type":"thinking","thinking":"ponder","signature":"sig"},{"type":"text","text":"hello"}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"result!"}]}]}`)
	out, err := anthropicToChat(req, testModel())
	if err != nil {
		t.Fatal(err)
	}
	msgs, _ := out["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("messages len = %d: %v", len(msgs), out["messages"])
	}
	if msgs[0].(map[string]any)["role"] != "system" {
		t.Fatalf("first = %v", msgs[0])
	}
	assistant := msgs[2].(map[string]any)
	if assistant["reasoning_content"] != "ponder" {
		t.Fatalf("reasoning = %v", assistant["reasoning_content"])
	}
	tool := msgs[3].(map[string]any)
	if tool["role"] != "tool" || tool["content"] != "result!" {
		t.Fatalf("tool msg = %v", tool)
	}
}

func TestResponsesToChatAndBack(t *testing.T) {
	req := mustMap(t, `{"model":"x","instructions":"sys","reasoning":{"effort":"low"},"max_output_tokens":200,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]},{"type":"function_call","call_id":"c1","name":"f","arguments":"{}"},{"type":"function_call_output","call_id":"c1","output":"done"}]}`)
	out, err := responsesToChat(req, testModel())
	if err != nil {
		t.Fatal(err)
	}
	msgs, _ := out["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("messages len = %d: %v", len(msgs), out["messages"])
	}
	if out["reasoning_effort"] != "low" {
		t.Fatalf("reasoning_effort = %v", out["reasoning_effort"])
	}
	back, err := chatToResponses(out, testModel())
	if err != nil {
		t.Fatal(err)
	}
	input, _ := back["input"].([]any)
	foundCall, foundOut := false, false
	for _, iv := range input {
		im, _ := iv.(map[string]any)
		if im["type"] == "function_call" {
			foundCall = true
		}
		if im["type"] == "function_call_output" {
			foundOut = true
		}
	}
	if !foundCall || !foundOut {
		t.Fatalf("round trip lost calls: %v", input)
	}
	if back["instructions"] != "sys" {
		t.Fatalf("instructions = %v", back["instructions"])
	}
}

func TestResponsesToChatAdditionalContextAndDeferredSystem(t *testing.T) {
	req := mustMap(t, `{"model":"x","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},{"type":"function_call","call_id":"c1","name":"f","arguments":"{}"},{"type":"message","role":"developer","content":[{"type":"input_text","text":"notice"}]},{"type":"function_call_output","id":"fco_1","name":"goal_objective","namespace":"agent","output":"keep going"},{"type":"function_call_output","call_id":"c1","output":"done"}]}`)
	out, err := responsesToChat(req, testModel())
	if err != nil {
		t.Fatal(err)
	}
	msgs := sgetArr(out, "messages")
	wantRoles := []string{"user", "assistant", "tool", "developer", "user"}
	if len(msgs) != len(wantRoles) {
		t.Fatalf("messages len = %d, want %d: %#v", len(msgs), len(wantRoles), msgs)
	}
	for i, want := range wantRoles {
		if got := sgetStr(smap(msgs[i]), "role"); got != want {
			t.Fatalf("messages[%d].role = %q, want %q: %#v", i, got, want, msgs)
		}
	}
	if got := sgetStr(smap(msgs[2]), "tool_call_id"); got != "c1" {
		t.Fatalf("tool_call_id = %q, want c1", got)
	}
	if got := textOfContent(smap(msgs[3])["content"]); got != "notice" {
		t.Fatalf("deferred developer content = %q", got)
	}
	if got := textOfContent(smap(msgs[4])["content"]); got != "keep going" {
		t.Fatalf("additional context content = %q", got)
	}
}

func TestStreamAnthropicToChat(t *testing.T) {
	conv := newAnthropicToChatStream(testModel(), "deepseek/deepseek-flash")
	evts := []struct {
		name string
		data string
	}{
		{"message_start", `{"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":10,"output_tokens":0}}}`},
		{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`},
		{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hmm"}}`},
		{"content_block_stop", `{"type":"content_block_stop","index":0}`},
		{"content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{}}}`},
		{"content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"city\":\"SF\"}"}}`},
		{"content_block_stop", `{"type":"content_block_stop","index":1}`},
		{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`},
		{"message_stop", `{"type":"message_stop"}`},
	}
	var content, reasoning, argText strings.Builder
	finish := ""
	done := false
	for _, e := range evts {
		outs, err := conv.Push(e.name, mustMap(t, e.data))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range outs {
			if o.Raw == "[DONE]" {
				done = true
				continue
			}
			for _, cv := range sgetArr(o.Data, "choices") {
				ch := smap(cv)
				delta := sgetMap(ch, "delta")
				content.WriteString(sgetStr(delta, "content"))
				reasoning.WriteString(sgetStr(delta, "reasoning_content"))
				for _, tv := range sgetArr(delta, "tool_calls") {
					if fn := sgetMap(smap(tv), "function"); fn != nil {
						argText.WriteString(sgetStr(fn, "arguments"))
					}
				}
				if fr := sgetStr(ch, "finish_reason"); fr != "" {
					finish = fr
				}
			}
		}
	}
	if reasoning.String() != "hmm" {
		t.Fatalf("reasoning = %q", reasoning.String())
	}
	if argText.String() != `{"city":"SF"}` {
		t.Fatalf("args = %q", argText.String())
	}
	if finish != "tool_calls" || !done {
		t.Fatalf("finish=%q done=%v", finish, done)
	}
}

func TestStreamChatToAnthropicAndResponses(t *testing.T) {
	chunks := []string{
		`{"id":"x","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"think"}}]}`,
		`{"id":"x","choices":[{"index":0,"delta":{"reasoning_content":"ing"}}]}`,
		`{"id":"x","choices":[{"index":0,"delta":{"content":"Hel"}}]}`,
		`{"id":"x","choices":[{"index":0,"delta":{"content":"lo"}}]}`,
		`{"id":"x","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`{"id":"x","choices":[],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`,
	}
	convA := newChatToAnthropicStream(testModel(), "public/model")
	var names []string
	var text, think strings.Builder
	for _, c := range chunks {
		outs, err := convA.Push("", mustMap(t, c))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range outs {
			names = append(names, o.Name)
			if d := sgetMap(o.Data, "delta"); d != nil {
				text.WriteString(sgetStr(d, "text"))
				think.WriteString(sgetStr(d, "thinking"))
			}
		}
	}
	fin, _ := convA.Finish()
	for _, o := range fin {
		names = append(names, o.Name)
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "message_start") || !strings.Contains(joined, "message_delta") || !strings.Contains(joined, "message_stop") {
		t.Fatalf("anthropic events = %s", joined)
	}
	if text.String() != "Hello" || think.String() != "thinking" {
		t.Fatalf("text=%q think=%q", text.String(), think.String())
	}
	convR := newChatToResponsesStream(testModel(), "public/model")
	var rtext strings.Builder
	completed := false
	for _, c := range chunks {
		outs, err := convR.Push("", mustMap(t, c))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range outs {
			if o.Name == "response.output_text.delta" {
				rtext.WriteString(sgetStr(o.Data, "delta"))
			}
		}
	}
	finR, _ := convR.Finish()
	for _, o := range finR {
		if o.Name == "response.completed" {
			completed = true
		}
	}
	if rtext.String() != "Hello" || !completed {
		t.Fatalf("responses text=%q completed=%v", rtext.String(), completed)
	}
}

func TestCollectorAggregates(t *testing.T) {
	c := NewChatCollector()
	c.Push(mustMap(t, `{"id":"chatcmpl-1","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`))
	c.Push(mustMap(t, `{"id":"chatcmpl-1","choices":[{"index":0,"delta":{"content":"Hel"}}]}`))
	c.Push(mustMap(t, `{"id":"chatcmpl-1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_9","type":"function","function":{"name":"f","arguments":"{\"a\":"}}]}}]}`))
	c.Push(mustMap(t, `{"id":"chatcmpl-1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"1}"}}]},"finish_reason":"tool_calls"}]}`))
	res := c.Result("public/model")
	choice := smap(sgetArr(res, "choices")[0])
	msg := sgetMap(choice, "message")
	if msg["content"] != "Hel" {
		t.Fatalf("content = %v", msg["content"])
	}
	tcs := sgetArr(msg, "tool_calls")
	if len(tcs) != 1 {
		t.Fatalf("tool_calls = %v", tcs)
	}
	fn := sgetMap(smap(tcs[0]), "function")
	if sgetStr(fn, "arguments") != `{"a":1}` {
		t.Fatalf("args = %v", fn["arguments"])
	}
}

func TestResponseConversions(t *testing.T) {
	anth := mustMap(t, `{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[{"type":"thinking","thinking":"why","signature":"s"},{"type":"text","text":"answer"},{"type":"tool_use","id":"t1","name":"f","input":{"a":1}}],"stop_reason":"tool_use","usage":{"input_tokens":5,"output_tokens":6}}`)
	chatResp, err := anthropicRespToChat(anth, testModel(), "public/model")
	if err != nil {
		t.Fatal(err)
	}
	choice := smap(sgetArr(chatResp, "choices")[0])
	if sgetStr(choice, "finish_reason") != "tool_calls" {
		t.Fatalf("finish = %v", choice["finish_reason"])
	}
	msg := sgetMap(choice, "message")
	if msg["content"] != "answer" || msg["reasoning_content"] != "why" {
		t.Fatalf("message = %v", msg)
	}
	back, err := chatRespToAnthropic(chatResp, testModel(), "public/model")
	if err != nil {
		t.Fatal(err)
	}
	if back["stop_reason"] != "tool_use" {
		t.Fatalf("stop_reason = %v", back["stop_reason"])
	}
	respResp, err := chatRespToResponses(chatResp, testModel(), "public/model")
	if err != nil {
		t.Fatal(err)
	}
	output := sgetArr(respResp, "output")
	kinds := ""
	for _, iv := range output {
		kinds += sgetStr(smap(iv), "type") + ","
	}
	if kinds != "reasoning,message,function_call," {
		t.Fatalf("output kinds = %s (%v)", kinds, output)
	}
	chat2, err := responsesRespToChat(respResp, testModel(), "public/model")
	if err != nil {
		t.Fatal(err)
	}
	choice2 := smap(sgetArr(chat2, "choices")[0])
	if sgetStr(choice2, "finish_reason") != "tool_calls" {
		t.Fatalf("roundtrip finish = %v", choice2["finish_reason"])
	}
}

func TestConvertResponseDirections(t *testing.T) {
	m := testModel()
	anthResp := mustMap(t, `{"id":"msg_1","type":"message","content":[{"type":"text","text":"answer"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":2}}`)
	chatResp := mustMap(t, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`)
	respResp := mustMap(t, `{"id":"resp_1","object":"response","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"answer"}]}],"usage":{"input_tokens":1,"output_tokens":2}}`)
	cases := []struct {
		inbound, upstream registry.Format
		resp              map[string]any
		wantObject        string
		wantType          string
	}{
		{registry.FormatOpenAI, registry.FormatAnthropic, anthResp, "chat.completion", ""},
		{registry.FormatAnthropic, registry.FormatOpenAI, chatResp, "", "message"},
		{registry.FormatResponses, registry.FormatOpenAI, chatResp, "response", ""},
		{registry.FormatOpenAI, registry.FormatResponses, respResp, "chat.completion", ""},
		{registry.FormatAnthropic, registry.FormatResponses, respResp, "", "message"},
		{registry.FormatResponses, registry.FormatAnthropic, anthResp, "response", ""},
	}
	for _, c := range cases {
		out, err := ConvertResponse(c.inbound, c.upstream, c.resp, m, "public/model")
		if err != nil {
			t.Fatalf("%s<-%s: %v", c.inbound, c.upstream, err)
		}
		if c.wantObject != "" && out["object"] != c.wantObject {
			t.Fatalf("%s<-%s object=%v want %s", c.inbound, c.upstream, out["object"], c.wantObject)
		}
		if c.wantType != "" && out["type"] != c.wantType {
			t.Fatalf("%s<-%s type=%v want %s", c.inbound, c.upstream, out["type"], c.wantType)
		}
	}
}

func TestStreamChainDirections(t *testing.T) {
	m := testModel()
	conv, err := NewStreamConverter(registry.FormatAnthropic, registry.FormatResponses, m, "public/model")
	if err != nil {
		t.Fatal(err)
	}
	evts := []struct{ name, data string }{
		{"response.created", `{"type":"response.created","response":{"id":"resp_1"}}`},
		{"response.output_text.delta", `{"type":"response.output_text.delta","delta":"answer"}`},
		{"response.completed", `{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":1,"output_tokens":2}}}`},
	}
	var names []string
	var textOut strings.Builder
	for _, e := range evts {
		outs, err := conv.Push(e.name, mustMap(t, e.data))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range outs {
			names = append(names, o.Name)
			if d := sgetMap(o.Data, "delta"); d != nil {
				textOut.WriteString(sgetStr(d, "text"))
			}
		}
	}
	fin, _ := conv.Finish()
	for _, o := range fin {
		names = append(names, o.Name)
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "message_start") || !strings.Contains(joined, "message_stop") {
		t.Fatalf("chain events = %s", joined)
	}
	if textOut.String() != "answer" {
		t.Fatalf("chain text = %q", textOut.String())
	}
	conv2, err := NewStreamConverter(registry.FormatResponses, registry.FormatAnthropic, m, "public/model")
	if err != nil {
		t.Fatal(err)
	}
	evts2 := []struct{ name, data string }{
		{"message_start", `{"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":1,"output_tokens":0}}}`},
		{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`},
		{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"answer"}}`},
		{"content_block_stop", `{"type":"content_block_stop","index":0}`},
		{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`},
		{"message_stop", `{"type":"message_stop"}`},
	}
	completed := false
	for _, e := range evts2 {
		outs, err := conv2.Push(e.name, mustMap(t, e.data))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range outs {
			if o.Name == "response.completed" {
				completed = true
			}
		}
	}
	fin2, _ := conv2.Finish()
	for _, o := range fin2 {
		if o.Name == "response.completed" {
			completed = true
		}
	}
	if !completed {
		t.Fatal("chain2 missing response.completed")
	}
}

func TestResponseFormatConversions(t *testing.T) {
	schema := `{"type":"object","properties":{"city":{"type":"string"}},"required":["city"],"additionalProperties":false}`
	// Responses text.format(json_schema) -> Chat response_format
	req := mustMap(t, `{"model":"x","input":"hi","text":{"format":{"type":"json_schema","name":"weather","schema":`+schema+`,"strict":true}}}`)
	out, err := responsesToChat(req, testModel())
	if err != nil {
		t.Fatal(err)
	}
	rf, ok := out["response_format"].(map[string]any)
	if !ok || rf["type"] != "json_schema" {
		t.Fatalf("response_format = %v", out["response_format"])
	}
	js, _ := rf["json_schema"].(map[string]any)
	if js["name"] != "weather" || js["schema"] == nil || js["strict"] != true {
		t.Fatalf("json_schema = %v", js)
	}
	// Chat response_format -> Responses text.format（往返保住 name/schema/strict）
	back, err := chatToResponses(out, testModel())
	if err != nil {
		t.Fatal(err)
	}
	textMap, _ := back["text"].(map[string]any)
	format, _ := textMap["format"].(map[string]any)
	if format["type"] != "json_schema" || format["name"] != "weather" || format["schema"] == nil || format["strict"] != true {
		t.Fatalf("responses text.format = %v", back["text"])
	}
	// json_object 双向
	req = mustMap(t, `{"model":"x","input":"hi","text":{"format":{"type":"json_object"}}}`)
	out, _ = responsesToChat(req, testModel())
	if rf, _ := out["response_format"].(map[string]any); rf["type"] != "json_object" {
		t.Fatalf("json_object to chat = %v", out["response_format"])
	}
	req = mustMap(t, `{"model":"x","messages":[{"role":"user","content":"hi"}],"response_format":{"type":"json_object"}}`)
	back, _ = chatToResponses(req, testModel())
	if format, _ := back["text"].(map[string]any)["format"].(map[string]any); format["type"] != "json_object" {
		t.Fatalf("json_object to responses = %v", back["text"])
	}
	// 普通 text 格式不产生 response_format
	req = mustMap(t, `{"model":"x","input":"hi","text":{"format":{"type":"text"}}}`)
	out, _ = responsesToChat(req, testModel())
	if _, exists := out["response_format"]; exists {
		t.Fatalf("text format must not produce response_format: %v", out["response_format"])
	}
	// Anthropic output_config.format -> Chat response_format -> Anthropic output_config
	req = mustMap(t, `{"model":"x","max_tokens":100,"messages":[{"role":"user","content":"hi"}],"output_config":{"format":{"type":"json_schema","schema":`+schema+`}}}`)
	out, err = anthropicToChat(req, testModel())
	if err != nil {
		t.Fatal(err)
	}
	if rf, _ := out["response_format"].(map[string]any); rf["type"] != "json_schema" {
		t.Fatalf("anthropic output_config to chat = %v", out["response_format"])
	}
	backAnthropic, err := chatToAnthropic(out, testModel())
	if err != nil {
		t.Fatal(err)
	}
	oc, _ := backAnthropic["output_config"].(map[string]any)
	format2, _ := oc["format"].(map[string]any)
	if format2["type"] != "json_schema" || format2["schema"] == nil {
		t.Fatalf("chat to anthropic output_config = %v", backAnthropic["output_config"])
	}
	// Chat json_object 转 Anthropic 无等价写法：不产生 output_config
	req = mustMap(t, `{"model":"x","messages":[{"role":"user","content":"hi"}],"response_format":{"type":"json_object"}}`)
	backAnthropic, _ = chatToAnthropic(req, testModel())
	if _, exists := backAnthropic["output_config"]; exists {
		t.Fatalf("json_object must not produce output_config: %v", backAnthropic["output_config"])
	}
}

func TestStripResponseFencesShapes(t *testing.T) {
	fence := "```json\n{\"a\":1}\n```"
	openaiResp := map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": fence}}}}
	StripResponseFences(openaiResp, registry.FormatOpenAI)
	gotOpenAI := openaiResp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)["content"]
	if gotOpenAI != `{"a":1}` {
		t.Fatalf("openai strip = %q", gotOpenAI)
	}
	anthResp := map[string]any{"content": []any{map[string]any{"type": "text", "text": "```\n{\"b\":2}\n```"}}}
	StripResponseFences(anthResp, registry.FormatAnthropic)
	if got := anthResp["content"].([]any)[0].(map[string]any)["text"]; got != `{"b":2}` {
		t.Fatalf("anthropic strip = %q", got)
	}
	respResp := map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": fence + "\n some trailing note"}}}}}
	StripResponseFences(respResp, registry.FormatResponses)
	gotResp := respResp["output"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	if gotResp != `{"a":1}` {
		t.Fatalf("responses strip = %q", gotResp)
	}
	plain := map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "  hello  "}}}}
	StripResponseFences(plain, registry.FormatOpenAI)
	if got := plain["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)["content"]; got != "  hello  " {
		t.Fatalf("non-fence text must be untouched, got %q", got)
	}
}

type seqConverter struct {
	pushEvents   []OutEvent
	finishEvents []OutEvent
	pushed       bool
}

func (s *seqConverter) Push(name string, data map[string]any) ([]OutEvent, error) {
	if s.pushed {
		return nil, nil
	}
	s.pushed = true
	return s.pushEvents, nil
}

func (s *seqConverter) Finish() ([]OutEvent, error) { return s.finishEvents, nil }

func TestFenceStripStreamWrapperResponses(t *testing.T) {
	inner := &seqConverter{pushEvents: []OutEvent{
		{Name: "response.reasoning_summary_text.delta", Data: map[string]any{"type": "response.reasoning_summary_text.delta", "delta": "think"}},
		{Name: "response.output_text.delta", Data: map[string]any{"type": "response.output_text.delta", "delta": "``"}},
		{Name: "response.output_text.delta", Data: map[string]any{"type": "response.output_text.delta", "delta": "`json\n{\"a\":"}},
		{Name: "response.output_text.delta", Data: map[string]any{"type": "response.output_text.delta", "delta": "1}\n```"}},
	}, finishEvents: []OutEvent{{Name: "response.completed", Data: map[string]any{"type": "response.completed"}}}}
	wrapped := WrapFenceStrip(inner, registry.FormatResponses)
	outs, err := wrapped.Push("", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var joined string
	for _, o := range outs {
		if o.Name == "response.output_text.delta" {
			joined += o.Data["delta"].(string)
		}
	}
	fin, err := wrapped.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range fin {
		if o.Name == "response.output_text.delta" {
			joined += o.Data["delta"].(string)
		}
	}
	if joined != `{"a":1}` {
		t.Fatalf("joined stripped text = %q", joined)
	}
	inner2 := &seqConverter{pushEvents: []OutEvent{
		{Name: "response.output_text.delta", Data: map[string]any{"type": "response.output_text.delta", "delta": "hel"}},
		{Name: "response.output_text.delta", Data: map[string]any{"type": "response.output_text.delta", "delta": "lo"}},
	}}
	wrapped2 := WrapFenceStrip(inner2, registry.FormatResponses)
	outs2, _ := wrapped2.Push("", map[string]any{})
	if len(outs2) != 2 {
		t.Fatalf("non-fence events must pass through untouched, got %d events", len(outs2))
	}
	inner3 := &seqConverter{pushEvents: []OutEvent{
		{Name: "content_block_start", Data: map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}}},
		{Name: "content_block_delta", Data: map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "```json\n{\"x\":2}\n```"}}},
		{Name: "content_block_stop", Data: map[string]any{"type": "content_block_stop", "index": 0}},
	}}
	wrapped3 := WrapFenceStrip(inner3, registry.FormatAnthropic)
	outs3, _ := wrapped3.Push("", map[string]any{})
	var joined3 string
	for _, o := range outs3 {
		if o.Name == "content_block_delta" {
			joined3 += o.Data["delta"].(map[string]any)["text"].(string)
		}
	}
	if joined3 != `{"x":2}` {
		t.Fatalf("anthropic stripped text = %q (events=%v)", joined3, outs3)
	}
}

func TestChatThinkingOmitsEmptySignature(t *testing.T) {
	resp := mustMap(t, `{"id":"x","choices":[{"message":{"content":"hi","reasoning_content":"ponder"}}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`)
	out, err := chatRespToAnthropic(resp, testModel(), "deepseek/deepseek-flash")
	if err != nil {
		t.Fatal(err)
	}
	blocks, _ := out["content"].([]any)
	for _, bv := range blocks {
		bm, _ := bv.(map[string]any)
		if bm["type"] == "thinking" {
			if _, has := bm["signature"]; has {
				t.Fatalf("empty signature must be omitted, block=%v", bm)
			}
		}
	}
	conv := newChatToAnthropicStream(testModel(), "deepseek/deepseek-flash")
	chunk := mustMap(t, `{"choices":[{"delta":{"reasoning_content":"ponder"}}]}`)
	outs, err := conv.Push("", chunk)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range outs {
		if o.Name == "content_block_start" {
			block := o.Data["content_block"].(map[string]any)
			if block["type"] == "thinking" {
				if _, has := block["signature"]; has {
					t.Fatalf("stream thinking block must omit empty signature: %v", block)
				}
			}
		}
	}
}

func TestResponsesToChatCustomNamespaceToolsAndReasoning(t *testing.T) {
	req := mustMap(t, `{
		"model":"x",
		"instructions":"sys",
		"input":[
			{"type":"message","role":"user","content":[{"type":"input_text","text":"fix it"}]},
			{"type":"reasoning","summary":[{"type":"summary_text","text":"think"}]},
			{"type":"message","role":"assistant","content":[{"type":"output_text","text":"working"}]},
			{"type":"custom_tool_call","call_id":"c1","name":"apply_patch","input":"*** Begin Patch\n*** End Patch"},
			{"type":"custom_tool_call_output","call_id":"c1","output":"ok"},
			{"type":"function_call","call_id":"c2","namespace":"mcp","name":"search","arguments":"{\"q\":\"x\"}"},
			{"type":"function_call_output","call_id":"c2","output":"found"}
		],
		"tools":[
			{"type":"function","name":"exec_command","description":"run","parameters":{"type":"object"}},
			{"type":"custom","name":"apply_patch","description":"patch","format":{"grammar":"*** Begin Patch"}},
			{"type":"namespace","name":"mcp","tools":[
				{"type":"function","name":"search","description":"search","parameters":{"type":"object"}},
				{"type":"custom","name":"patch","description":"ns patch"}
			]}
		],
		"tool_choice":{"type":"custom","name":"apply_patch"}
	}`)
	out, ctx, err := responsesToChatWithContext(req, testModel())
	if err != nil {
		t.Fatal(err)
	}
	if ctx == nil {
		t.Fatal("missing request context")
	}
	for _, tc := range []struct {
		name, kind, origName, namespace string
	}{
		{"exec_command", toolKindFunction, "exec_command", ""},
		{"apply_patch", toolKindCustom, "apply_patch", ""},
		{"mcp__search", toolKindNamespace, "search", "mcp"},
		{"mcp__patch", toolKindCustom, "patch", "mcp"},
	} {
		meta, ok := ctx.Tools[tc.name]
		if !ok || meta.Kind != tc.kind || meta.Name != tc.origName || meta.Namespace != tc.namespace {
			t.Fatalf("tool meta %q = %+v (ok=%v)", tc.name, meta, ok)
		}
	}
	tools := sgetArr(out, "tools")
	if len(tools) != 4 {
		t.Fatalf("tools len = %d: %v", len(tools), tools)
	}
	var patchTool map[string]any
	for _, tv := range tools {
		tm := smap(tv)
		fn := sgetMap(tm, "function")
		if sgetStr(fn, "name") == "apply_patch" {
			patchTool = fn
		}
	}
	if patchTool == nil {
		t.Fatalf("apply_patch tool missing: %v", tools)
	}
	if desc := sgetStr(patchTool, "description"); !strings.Contains(desc, "Input format:") {
		t.Fatalf("custom tool format not preserved in description: %q", desc)
	}
	params := sgetMap(patchTool, "parameters")
	inputProp := sgetMap(sgetMap(params, "properties"), "input")
	if sgetStr(inputProp, "type") != "string" {
		t.Fatalf("custom tool input schema = %v", params)
	}
	choice := sgetMap(out, "tool_choice")
	if sgetStr(sgetMap(choice, "function"), "name") != "apply_patch" {
		t.Fatalf("tool_choice = %v", out["tool_choice"])
	}
	msgs := sgetArr(out, "messages")
	wantRoles := []string{"system", "user", "assistant", "tool", "assistant", "tool"}
	if len(msgs) != len(wantRoles) {
		t.Fatalf("messages len = %d, want %d: %#v", len(msgs), len(wantRoles), msgs)
	}
	for i, want := range wantRoles {
		if got := sgetStr(smap(msgs[i]), "role"); got != want {
			t.Fatalf("messages[%d].role = %q, want %q: %#v", i, got, want, msgs)
		}
	}
	assistant := smap(msgs[2])
	if got := textOfContent(assistant["content"]); got != "working" {
		t.Fatalf("assistant content = %q", got)
	}
	if got := sgetStr(assistant, "reasoning_content"); got != "think" {
		t.Fatalf("assistant reasoning_content = %q", got)
	}
	calls := sgetArr(assistant, "tool_calls")
	if len(calls) != 1 {
		t.Fatalf("assistant tool_calls = %v", calls)
	}
	call := smap(calls[0])
	if sgetStr(call, "id") != "c1" || sgetStr(sgetMap(call, "function"), "name") != "apply_patch" {
		t.Fatalf("custom tool call = %v", call)
	}
	var customArgs map[string]any
	if err := json.Unmarshal([]byte(sgetStr(sgetMap(call, "function"), "arguments")), &customArgs); err != nil {
		t.Fatal(err)
	}
	if customArgs["input"] != "*** Begin Patch\n*** End Patch" {
		t.Fatalf("custom tool input = %#v", customArgs["input"])
	}
	nsCalls := sgetArr(smap(msgs[4]), "tool_calls")
	if len(nsCalls) != 1 || sgetStr(sgetMap(smap(nsCalls[0]), "function"), "name") != "mcp__search" {
		t.Fatalf("namespace tool calls = %#v", nsCalls)
	}
}

func TestResponsesResponseRestoresCustomAndNamespaceTools(t *testing.T) {
	req := mustMap(t, `{"model":"x","tools":[
		{"type":"custom","name":"apply_patch"},
		{"type":"namespace","name":"mcp","tools":[{"type":"function","name":"search","parameters":{"type":"object"}}]}
	]}`)
	_, ctx, err := responsesToChatWithContext(req, testModel())
	if err != nil {
		t.Fatal(err)
	}
	resp := mustMap(t, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"done","tool_calls":[{"id":"call_p","type":"function","function":{"name":"apply_patch","arguments":"{\"input\":\"*** Begin Patch\"}"}},{"id":"call_s","type":"function","function":{"name":"mcp__search","arguments":"{\"q\":\"x\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`)
	out, err := ConvertResponseWithContext(registry.FormatResponses, registry.FormatOpenAI, resp, testModel(), "x", ctx)
	if err != nil {
		t.Fatal(err)
	}
	output := sgetArr(out, "output")
	if len(output) != 3 {
		t.Fatalf("output len = %d: %#v", len(output), output)
	}
	custom := smap(output[1])
	if sgetStr(custom, "type") != "custom_tool_call" || sgetStr(custom, "name") != "apply_patch" || sgetStr(custom, "input") != "*** Begin Patch" || sgetStr(custom, "call_id") != "call_p" {
		t.Fatalf("custom tool item = %#v", custom)
	}
	ns := smap(output[2])
	if sgetStr(ns, "type") != "function_call" || sgetStr(ns, "name") != "search" || sgetStr(ns, "namespace") != "mcp" || sgetStr(ns, "call_id") != "call_s" {
		t.Fatalf("namespace tool item = %#v", ns)
	}
}

func TestChatToResponsesStreamCustomToolsErrorsAndTruncation(t *testing.T) {
	req := mustMap(t, `{"model":"x","tools":[
		{"type":"custom","name":"apply_patch"},
		{"type":"namespace","name":"mcp","tools":[{"type":"function","name":"search","parameters":{"type":"object"}}]}
	]}`)
	_, ctx, err := responsesToChatWithContext(req, testModel())
	if err != nil {
		t.Fatal(err)
	}
	conv, err := NewStreamConverterWithContext(registry.FormatResponses, registry.FormatOpenAI, testModel(), "x", ctx)
	if err != nil {
		t.Fatal(err)
	}
	chunks := []string{
		`{"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_p","type":"function","function":{"name":"apply_patch","arguments":"{\"input\":"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"abc\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"call_s","type":"function","function":{"name":"mcp__search","arguments":"{\"q\":\"x\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
	}
	var events []OutEvent
	for _, chunk := range chunks {
		outs, err := conv.Push("", mustMap(t, chunk))
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, outs...)
	}
	fin, err := conv.Finish()
	if err != nil {
		t.Fatal(err)
	}
	events = append(events, fin...)
	foundCustomDone := false
	foundCustomAdded := false
	foundNamespaceDone := false
	completed := false
	for _, ev := range events {
		switch ev.Name {
		case "response.output_item.added":
			item := sgetMap(ev.Data, "item")
			if sgetStr(item, "type") == "custom_tool_call" && sgetStr(item, "name") == "apply_patch" && sgetStr(item, "input") == "" {
				foundCustomAdded = true
			}
		case "response.custom_tool_call_input.done":
			if sgetStr(ev.Data, "input") == "abc" {
				foundCustomDone = true
			}
		case "response.output_item.done":
			item := sgetMap(ev.Data, "item")
			if sgetStr(item, "type") == "custom_tool_call" && sgetStr(item, "input") == "abc" {
				foundCustomDone = true
			}
			if sgetStr(item, "type") == "function_call" && sgetStr(item, "name") == "search" && sgetStr(item, "namespace") == "mcp" {
				foundNamespaceDone = true
			}
		case "response.completed":
			completed = true
			output := sgetArr(sgetMap(ev.Data, "response"), "output")
			if len(output) != 2 {
				t.Fatalf("completed output len = %d: %#v", len(output), output)
			}
			if sgetStr(smap(output[0]), "type") != "custom_tool_call" || sgetStr(smap(output[1]), "namespace") != "mcp" {
				t.Fatalf("completed output = %#v", output)
			}
		}
	}
	if !foundCustomAdded || !foundCustomDone || !foundNamespaceDone || !completed {
		t.Fatalf("stream events missing custom/namespace output: added=%v customDone=%v nsDone=%v completed=%v events=%#v", foundCustomAdded, foundCustomDone, foundNamespaceDone, completed, events)
	}

	// 上游在 HTTP 200 SSE 里返回错误：转成 response.failed，且不伪造 completed。
	errConv, _ := NewStreamConverterWithContext(registry.FormatResponses, registry.FormatOpenAI, testModel(), "x", ctx)
	outs, err := errConv.Push("", mustMap(t, `{"error":{"message":"stream exploded"}}`))
	if err != nil {
		t.Fatal(err)
	}
	failed := false
	for _, ev := range outs {
		if ev.Name == "response.completed" {
			t.Fatalf("error stream must not complete: %#v", ev)
		}
		if ev.Name == "response.failed" {
			failed = true
			resp := sgetMap(ev.Data, "response")
			if sgetStr(sgetMap(resp, "error"), "message") != "stream exploded" {
				t.Fatalf("failed response = %#v", resp)
			}
		}
	}
	if !failed {
		t.Fatalf("error stream did not emit response.failed: %#v", outs)
	}
	if rest, _ := errConv.Finish(); len(rest) != 0 {
		t.Fatalf("error stream finish = %#v", rest)
	}

	// 没有 finish_reason 的截断流：Finish 必须报 failed，不能伪造 completed。
	truncConv, _ := NewStreamConverterWithContext(registry.FormatResponses, registry.FormatOpenAI, testModel(), "x", ctx)
	if _, err := truncConv.Push("", mustMap(t, `{"choices":[{"index":0,"delta":{"content":"partial"}}]}`)); err != nil {
		t.Fatal(err)
	}
	fin, err = truncConv.Finish()
	if err != nil {
		t.Fatal(err)
	}
	failed = false
	for _, ev := range fin {
		if ev.Name == "response.completed" {
			t.Fatalf("truncated stream must not complete: %#v", ev)
		}
		if ev.Name == "response.failed" {
			failed = true
		}
	}
	if !failed {
		t.Fatalf("truncated stream did not emit response.failed: %#v", fin)
	}
}

func TestChatToResponsesStreamLateCustomToolName(t *testing.T) {
	req := mustMap(t, `{"model":"x","tools":[{"type":"custom","name":"apply_patch"}]}`)
	_, ctx, err := responsesToChatWithContext(req, testModel())
	if err != nil {
		t.Fatal(err)
	}
	conv, err := NewStreamConverterWithContext(registry.FormatResponses, registry.FormatOpenAI, testModel(), "x", ctx)
	if err != nil {
		t.Fatal(err)
	}
	outs1, err := conv.Push("", mustMap(t, `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_late","type":"function","function":{"name":"","arguments":"{\"input\":\"late\"}"}}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range outs1 {
		if ev.Name == "response.output_item.added" {
			t.Fatalf("tool item added before name was usable: %#v", ev)
		}
	}
	outs2, err := conv.Push("", mustMap(t, `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"apply_patch"}}]},"finish_reason":"tool_calls"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	added := false
	for _, ev := range outs2 {
		if ev.Name == "response.output_item.added" {
			item := sgetMap(ev.Data, "item")
			if sgetStr(item, "type") == "custom_tool_call" && sgetStr(item, "name") == "apply_patch" {
				added = true
			}
		}
	}
	if !added {
		t.Fatalf("custom tool not added after late name: %#v", outs2)
	}
	fin, err := conv.Finish()
	if err != nil {
		t.Fatal(err)
	}
	foundInput := false
	for _, ev := range fin {
		if ev.Name == "response.custom_tool_call_input.done" && sgetStr(ev.Data, "input") == "late" {
			foundInput = true
		}
	}
	if !foundInput {
		t.Fatalf("late custom input missing: %#v", fin)
	}
}

func TestChatCollectorDetectsErrorAndMissingFinish(t *testing.T) {
	errCollector := NewChatCollector()
	errCollector.Push(mustMap(t, `{"error":{"message":"boom"}}`))
	if errCollector.Error() != "boom" {
		t.Fatalf("collector error = %q", errCollector.Error())
	}
	trunc := NewChatCollector()
	trunc.Push(mustMap(t, `{"choices":[{"index":0,"delta":{"content":"hi"}}]}`))
	if trunc.SawFinish() {
		t.Fatal("collector saw finish too early")
	}
	trunc.Push(mustMap(t, `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`))
	if !trunc.SawFinish() {
		t.Fatal("collector did not record finish_reason")
	}
}
