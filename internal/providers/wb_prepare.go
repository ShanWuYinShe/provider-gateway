package providers

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"

	"providergateway/internal/registry"
)

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}
	return formatUUID(b)
}

func uuidFromSeed(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	var b [16]byte
	copy(b[:], sum[:16])
	return formatUUID(b)
}

func formatUUID(b [16]byte) string {
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	hexStr := hex.EncodeToString(b[:])
	return hexStr[0:8] + "-" + hexStr[8:12] + "-" + hexStr[12:16] + "-" + hexStr[16:20] + "-" + hexStr[20:32]
}

func randomHexID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// applyHeaders 设置 WorkBuddy 渠道校验头全套（Authorization 由 ApplyAuth 先行设置）。
func (p *workBuddyProvider) applyHeaders(req *http.Request, sessionID string, body map[string]any) {
	cred := p.cachedCredential()
	if cred == nil {
		c, err := p.credential()
		if err == nil {
			cred = c
		}
	}
	for k, v := range p.commonHeaders(cred) {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept", "text/event-stream")
	if cred != nil {
		for k, v := range p.identityHeaders(cred) {
			req.Header.Set(k, v)
		}
		req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	}
	req.Header.Set("X-Product", "SaaS")
	req.Header.Set("X-Agent-Type", "chat")
	req.Header.Set("X-Agent-Intent", "craft")
	ideName := "cli"
	ideVersion := wbCLIVersion
	currentCn := cred != nil && cred.usesCnGateway()
	if currentCn {
		ideName = "WorkBuddy"
		ideVersion = wbCNAppVersion
	}
	req.Header.Set("X-IDE-Type", ideName)
	req.Header.Set("X-IDE-Name", ideName)
	req.Header.Set("X-IDE-Version", ideVersion)
	if currentCn {
		req.Header.Set("X-Private-Data", "true")
		req.Header.Set("X-Agent-Purpose", "conversation")
		req.Header.Set("X-Codebuddy-Request", "1")
	}
	convID := ""
	if body != nil {
		if v, ok := body["conversation_id"].(string); ok && strings.TrimSpace(v) != "" {
			convID = strings.TrimSpace(v)
		} else if v, ok := body["conversationId"].(string); ok && strings.TrimSpace(v) != "" {
			convID = strings.TrimSpace(v)
		}
	}
	if convID == "" {
		if sessionID != "" {
			convID = uuidFromSeed(sessionID)
		} else {
			convID = newUUID()
		}
	}
	reqID := randomHexID()
	req.Header.Set("X-Conversation-ID", convID)
	req.Header.Set("X-Session-ID", convID)
	req.Header.Set("X-Request-ID", reqID)
	req.Header.Set("X-Conversation-Request-ID", reqID)
	req.Header.Set("X-Conversation-Message-ID", reqID)
}

var wbFingerprintWord = regexp.MustCompile("(?i)deepseek[[:space:]]+harness")
var wbFingerprintSentence = regexp.MustCompile("(?i)referenced[.][[:space:]]+Relative paths resolve")

func sanitizeWbText(text string) string {
	text = wbFingerprintWord.ReplaceAllString(text, "Harness")
	text = wbFingerprintSentence.ReplaceAllString(text, "referenced.\nRelative paths resolve")
	return text
}

// hasWbMessageContent 判断上游 OpenAI 形消息的 content 是否含非空文本或图片部分。
// WorkBuddy（尤其 kimi-k3.2-flash）会拒绝历史里 content 为空串/空数组的消息，
// 报 "a message has empty content"；仅带 tool_calls 的 assistant 消息是合法的例外。
func hasWbMessageContent(content any) bool {
	switch c := content.(type) {
	case string:
		return c != ""
	case []any:
		for _, pv := range c {
			pm, ok := pv.(map[string]any)
			if !ok {
				continue
			}
			switch pm["type"] {
			case "text", "input_text", "output_text":
				if t, ok := pm["text"].(string); ok && t != "" {
					return true
				}
			case "image_url", "input_image", "image":
				return true
			}
		}
		return false
	}
	return false
}

// sanitizeWbMessage 去掉会让上游拒绝的空内容消息；保留带 tool_calls 的纯工具调用消息。
// tool/function 结果与调用成对存在，不能因空内容被丢弃，否则会触发
// "tool calls and tool results do not match"；空结果改用占位文本。
func sanitizeWbMessage(m map[string]any) (map[string]any, bool) {
	role := strField(m, "role")
	if role == "tool" || role == "function" {
		if !hasWbMessageContent(m["content"]) {
			m["content"] = "(empty)"
		}
		return m, true
	}
	if calls, ok := m["tool_calls"].([]any); ok && len(calls) > 0 {
		return m, true
	}
	if m["function_call"] != nil {
		return m, true
	}
	return m, hasWbMessageContent(m["content"])
}

func (p *workBuddyProvider) prepareBody(body map[string]any) error {
	body["stream"] = true
	if arr, ok := body["messages"].([]any); ok {
		msgs := make([]any, 0, len(arr))
		var deferred []any
		pendingToolCalls := map[string]int{}
		pendingCount := 0
		addPendingToolCall := func(callID string) {
			if strings.TrimSpace(callID) == "" {
				return
			}
			pendingToolCalls[callID]++
			pendingCount++
		}
		releasePendingToolCall := func(callID string) {
			if strings.TrimSpace(callID) == "" {
				return
			}
			if n := pendingToolCalls[callID]; n > 0 {
				if n == 1 {
					delete(pendingToolCalls, callID)
				} else {
					pendingToolCalls[callID] = n - 1
				}
				pendingCount--
			}
		}
		flushDeferred := func() {
			if pendingCount > 0 || len(deferred) == 0 {
				return
			}
			msgs = append(msgs, deferred...)
			deferred = nil
		}
		for _, mv := range arr {
			mm, ok := mv.(map[string]any)
			if !ok {
				continue
			}
			role := strField(mm, "role")
			if role == "developer" {
				mm["role"] = "system"
				role = "system"
			}
			if role == "system" {
				switch c := mm["content"].(type) {
				case string:
					mm["content"] = sanitizeWbText(c)
				case []any:
					for _, pv := range c {
						if pm, ok := pv.(map[string]any); ok {
							if t, ok := pm["text"].(string); ok {
								pm["text"] = sanitizeWbText(t)
							}
						}
					}
				}
			}
			if role == "tool" && strings.TrimSpace(strField(mm, "tool_call_id")) == "" {
				// 无 call_id 的“工具结果”不是工具调用回执（如 Codex 目标扩展的附加上下文输出）；
				// 转为 user 上下文消息，避免上游报 tool calls 与 tool results 不匹配。
				if !hasWbMessageContent(mm["content"]) {
					continue
				}
				mm["role"] = "user"
				delete(mm, "tool_call_id")
				role = "user"
			}
			if pendingCount > 0 && (role == "system" || role == "user") {
				// 严格上游不接受 system/developer 消息夹在未配对的 tool_call 与其结果之间；
				// 暂存到当前工具调用批次全部配对后再插入，内容不变。
				if kept, ok := sanitizeWbMessage(mm); ok {
					deferred = append(deferred, kept)
				}
				continue
			}
			kept, ok := sanitizeWbMessage(mm)
			if !ok {
				continue
			}
			if role == "assistant" {
				if calls, ok := kept["tool_calls"].([]any); ok {
					for _, tv := range calls {
						if tm, ok := tv.(map[string]any); ok {
							addPendingToolCall(strField(tm, "id"))
						}
					}
				}
			}
			msgs = append(msgs, kept)
			if role == "tool" {
				releasePendingToolCall(strField(kept, "tool_call_id"))
				flushDeferred()
			}
		}
		msgs = append(msgs, deferred...)
		body["messages"] = msgs
	}
	normalizeWbToolChoice(body)
	modelID, _ := body["model"].(string)
	meta := p.metaFor(modelID)
	if raw, present := body["reasoning_effort"]; present {
		if s, ok := raw.(string); ok {
			switch strings.ToLower(strings.TrimSpace(s)) {
			case "low", "medium", "high", "xhigh", "max":
				body["reasoning_effort"] = strings.ToLower(strings.TrimSpace(s))
			case "off", "none", "minimal", "":
				if meta.OnlyReasoning {
					body["reasoning_effort"] = pickWbDefaultEffort(meta)
				} else {
					delete(body, "reasoning_effort")
				}
			default:
				delete(body, "reasoning_effort")
			}
		} else {
			delete(body, "reasoning_effort")
		}
	} else if meta.OnlyReasoning {
		body["reasoning_effort"] = pickWbDefaultEffort(meta)
	}
	cred := p.cachedCredential()
	if cred != nil && cred.region() == "global" {
		if arr, ok := body["messages"].([]any); ok {
			needSystem := true
			if len(arr) > 0 {
				if first, ok := arr[0].(map[string]any); ok && first["role"] == "system" {
					needSystem = false
				}
			}
			if needSystem {
				body["messages"] = append([]any{map[string]any{"role": "system", "content": wbInternationalSystemPrompt}}, arr...)
			}
		}
	}
	return nil
}

func pickWbDefaultEffort(meta wbModelMeta) string {
	if wbEffortValid(meta.DefaultEffort) {
		return meta.DefaultEffort
	}
	best := ""
	for _, e := range meta.SupportedEfforts {
		if wbEffortValid(e) {
			best = e
		}
	}
	if best != "" {
		return best
	}
	return "high"
}

func normalizeWbToolChoice(body map[string]any) {
	choice, present := body["tool_choice"]
	if !present {
		return
	}
	suppress := func() {
		delete(body, "tools")
		delete(body, "functions")
	}
	if s, ok := choice.(string); ok {
		if strings.ToLower(strings.TrimSpace(s)) == "none" {
			delete(body, "tool_choice")
			suppress()
		}
		return
	}
	if cm, ok := choice.(map[string]any); ok {
		typ := strings.ToLower(strings.TrimSpace(strField(cm, "type")))
		switch typ {
		case "none":
			delete(body, "tool_choice")
			suppress()
		case "auto", "required":
			body["tool_choice"] = typ
		case "function":
			name := ""
			if fn := asStringMap(cm["function"]); fn != nil {
				name = strField(fn, "name")
			}
			if name == "" {
				name = strField(cm, "name")
			}
			name = strings.TrimSpace(name)
			if name != "" {
				body["tool_choice"] = name
			} else {
				body["tool_choice"] = "auto"
			}
		default:
			delete(body, "tool_choice")
		}
		return
	}
	delete(body, "tool_choice")
}

type wbStaticRow struct {
	id       string
	ctx      int
	maxTok   int
	images   bool
	only     bool
	supports bool
	efforts  []string
	defEff   string
	credits  string // 静态目录里的费率倍率（如 "x0.29"）；空=未知
}

// staticFallbackModels 是抓取失败/离线时的静态目录（对齐插件 catalog.ts 的实测名单）。
func (p *workBuddyProvider) staticFallbackModels() []registry.Model {
	var rows []wbStaticRow
	if p.name == "workbuddy-ai" {
		rows = wbStaticAI
	} else {
		rows = wbStaticCN
	}
	p.catalogMu.Lock()
	defer p.catalogMu.Unlock()
	p.meta = map[string]wbModelMeta{}
	var out []registry.Model
	for _, r := range rows {
		input := []string{"text"}
		if r.images {
			input = []string{"text", "image"}
		}
		meta := wbModelMeta{OnlyReasoning: r.only, DefaultEffort: r.defEff, SupportedEfforts: r.efforts, Billing: registry.ParsePriceTag(map[string]any{"credits": r.credits})}
		out = append(out, registry.Model{Provider: p.name, ID: r.id, Format: registry.FormatOpenAI, BaseURL: p.variantBase() + "/v2", ContextWindow: r.ctx, ContextWindows: []int{r.ctx}, MaxTokens: r.maxTok, Input: input, Reasoning: r.supports, ReasoningLevels: wbReasoningLevels(r.supports, meta), NonReasoning: !r.supports, Price: meta.Billing})
		p.meta[r.id] = meta
	}
	return out
}

var wbStaticCN = []wbStaticRow{
	{id: "auto", ctx: 256000, maxTok: 32000, images: true, only: true, supports: true, defEff: "high"},
	{id: "hy4free", ctx: 960000, maxTok: 64000, images: true, only: true, supports: true, efforts: []string{"high"}, defEff: "high", credits: "x0.00"},
	{id: "hy4std", ctx: 960000, maxTok: 64000, images: true, only: true, supports: true, efforts: []string{"high"}, defEff: "high", credits: "x0.29"},
	{id: "hy3", ctx: 192000, maxTok: 64000, images: true, only: true, supports: true, defEff: "high", credits: "x1.62"},
	{id: "hy3-x", ctx: 192000, maxTok: 64000, images: true, only: true, supports: true, efforts: []string{"low", "high"}, defEff: "high", credits: "x1.62"},
	{id: "deepseek-v4.1-flash", ctx: 1000000, maxTok: 128000, images: true, only: true, supports: true, defEff: "high", credits: "x0.11"},
	{id: "glm-5.3", ctx: 1000000, maxTok: 64000, images: true, only: true, supports: true, efforts: []string{"low", "high", "max"}, defEff: "high", credits: "x0.69"},
	{id: "glm-5.3-flash", ctx: 1000000, maxTok: 32000, images: true, only: true, supports: true, efforts: []string{"low", "high", "max"}, defEff: "high", credits: "x0.08"},
	{id: "glm-5.2", ctx: 1000000, maxTok: 64000, images: true, only: true, supports: true, defEff: "medium", credits: "x0.79"},
	{id: "glm-5.1", ctx: 200000, maxTok: 48000, images: false, only: true, supports: true, defEff: "medium", credits: "x0.79"},
	{id: "glm-5v-turbo", ctx: 200000, maxTok: 64000, images: true, only: true, supports: true, defEff: "medium", credits: "x0.08"},
	{id: "kimi-k3-1", ctx: 1000000, maxTok: 32000, images: true, only: true, supports: true, defEff: "medium", credits: "x1.62"},
	{id: "kimi-k2.8-preview", ctx: 1000000, maxTok: 64000, images: true, only: true, supports: true, efforts: []string{"low", "high", "max"}, defEff: "high", credits: "x0.77"},
	{id: "kimi-k2.7", ctx: 256000, maxTok: 32000, images: true, only: true, supports: true, defEff: "medium", credits: "x0.77"},
	{id: "kimi-k2.6", ctx: 256000, maxTok: 32000, images: true, only: true, supports: true, defEff: "medium", credits: "x0.77"},
	{id: "minimax-m3", ctx: 512000, maxTok: 64000, images: true, only: true, supports: true, defEff: "medium", credits: "x0.35"},
	{id: "deepseek-v4-pro", ctx: 1000000, maxTok: 128000, images: true, only: true, supports: true, defEff: "high", credits: "x0.51"},
}
var wbStaticAI = []wbStaticRow{
	{id: "default-model", ctx: 176000, maxTok: 24000, images: true},
	{id: "fast-model", ctx: 200000, maxTok: 32000, images: true, only: true, supports: true, defEff: "medium", credits: "x0.15"},
	{id: "balanced-model", ctx: 256000, maxTok: 32000, images: true, only: true, supports: true, defEff: "medium", credits: "x0.50"},
	{id: "primary-model", ctx: 272000, maxTok: 72000, images: true, only: true, supports: true, defEff: "high", credits: "x1.33"},
	{id: "deep-model", ctx: 176000, maxTok: 24000, images: true, credits: "x1.00"},
	{id: "hy4free", ctx: 1000000, maxTok: 64000, images: true, only: true, supports: true, efforts: []string{"high"}, defEff: "high", credits: "x0.00"},
	{id: "hy4std", ctx: 1000000, maxTok: 64000, images: true, only: true, supports: true, efforts: []string{"high"}, defEff: "high", credits: "x0.29"},
	{id: "hy3", ctx: 192000, maxTok: 64000, images: true, only: true, supports: true, efforts: []string{"low", "high"}, defEff: "high", credits: "x1.62"},
	{id: "deepseek-v4.1-flash", ctx: 300000, maxTok: 128000, images: true, only: true, supports: true, defEff: "high", credits: "x0.11"},
	{id: "gpt-6-astra", ctx: 400000, maxTok: 128000, images: true, only: true, supports: true, efforts: []string{"low", "medium", "high", "xhigh", "max"}, defEff: "high", credits: "x6.67"},
	{id: "gpt-5.6-sol", ctx: 1000000, maxTok: 128000, images: true, supports: true, efforts: []string{"low", "medium", "high", "xhigh", "max"}, defEff: "high", credits: "x3.47"},
	{id: "gpt-5.6-terra", ctx: 1000000, maxTok: 128000, images: true, supports: true, efforts: []string{"low", "medium", "high", "xhigh", "max"}, defEff: "high", credits: "x1.39"},
	{id: "gpt-5.6-luna", ctx: 1000000, maxTok: 128000, images: true, supports: true, efforts: []string{"low", "medium", "high", "xhigh", "max"}, defEff: "high", credits: "x0.14"},
	{id: "gpt-5.5", ctx: 1000000, maxTok: 128000, images: true, only: true, supports: true, efforts: []string{"low", "medium", "high", "xhigh"}, defEff: "high", credits: "x1.33"},
	{id: "gpt-5.4", ctx: 272000, maxTok: 72000, images: true, only: true, supports: true, efforts: []string{"low", "medium", "high", "xhigh"}, defEff: "high", credits: "x1.33"},
	{id: "gemini-3.5-flash", ctx: 1000000, maxTok: 65536, images: true, only: true, supports: true, defEff: "medium", credits: "x0.69"},
	{id: "glm-5.3", ctx: 1000000, maxTok: 48000, images: true, only: true, supports: true, efforts: []string{"low", "high", "max"}, defEff: "high", credits: "x0.69"},
	{id: "glm-5.2", ctx: 1000000, maxTok: 48000, images: true, supports: true, efforts: []string{"high", "xhigh"}, defEff: "high", credits: "x0.79"},
	{id: "kimi-k3", ctx: 1000000, maxTok: 32000, images: true, only: true, supports: true, defEff: "medium", credits: "x1.62"},
	{id: "kimi-k2.6", ctx: 256000, maxTok: 32000, images: true, only: true, supports: true, defEff: "medium", credits: "x0.77"},
	{id: "kimi-k2.8-preview", ctx: 300000, maxTok: 32000, images: true, only: true, supports: true, defEff: "medium", credits: "x0.77"},
}
