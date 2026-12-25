package translate

import (
	"fmt"

	"providergateway/internal/registry"
)

// OutEvent 是转换后的一条 SSE 事件。Name 为空表示 default 事件（OpenAI 风格）；
// Raw 非空时直接输出 data: <Raw>（用于 [DONE]）。
type OutEvent struct {
	Name string
	Data map[string]any
	Raw  string
}

func Supported(inbound, upstream registry.Format) bool {
	if inbound == upstream {
		return true
	}
	pairs := [][2]registry.Format{
		{registry.FormatOpenAI, registry.FormatAnthropic},
		{registry.FormatAnthropic, registry.FormatOpenAI},
		{registry.FormatOpenAI, registry.FormatResponses},
		{registry.FormatResponses, registry.FormatOpenAI},
		{registry.FormatAnthropic, registry.FormatResponses},
		{registry.FormatResponses, registry.FormatAnthropic},
	}
	for _, p := range pairs {
		if p[0] == inbound && p[1] == upstream {
			return true
		}
	}
	return false
}

// ConvertRequest 把 inbound 格式的请求体转换成 upstream 格式（model 字段由调用方最后写入）。
func ConvertRequest(inbound, upstream registry.Format, req map[string]any, m *registry.Model, clientModel string) (map[string]any, error) {
	out, _, err := ConvertRequestWithContext(inbound, upstream, req, m, clientModel)
	return out, err
}

// ConvertRequestWithContext 与 ConvertRequest 相同，并返回响应翻译所需的上下文。
func ConvertRequestWithContext(inbound, upstream registry.Format, req map[string]any, m *registry.Model, clientModel string) (map[string]any, *RequestContext, error) {
	if inbound == upstream {
		return req, nil, nil
	}
	switch [2]registry.Format{inbound, upstream} {
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatAnthropic}:
		out, err := chatToAnthropic(req, m)
		return out, nil, err
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatOpenAI}:
		out, err := anthropicToChat(req, m)
		return out, nil, err
	case [2]registry.Format{registry.FormatResponses, registry.FormatOpenAI}:
		return responsesToChatWithContext(req, m)
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatResponses}:
		out, err := chatToResponses(req, m)
		return out, nil, err
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatResponses}:
		chatReq, err := anthropicToChat(req, m)
		if err != nil {
			return nil, nil, err
		}
		out, err := chatToResponses(chatReq, m)
		return out, nil, err
	case [2]registry.Format{registry.FormatResponses, registry.FormatAnthropic}:
		chatReq, err := responsesToChat(req, m)
		if err != nil {
			return nil, nil, err
		}
		out, err := chatToAnthropic(chatReq, m)
		return out, nil, err
	}
	return nil, nil, fmt.Errorf("unsupported conversion %s -> %s", inbound, upstream)
}

// ConvertResponse 把 upstream 非流式响应转换成 inbound 格式。clientModel 为客户端请求的原始模型名。
func ConvertResponse(inbound, upstream registry.Format, resp map[string]any, m *registry.Model, clientModel string) (map[string]any, error) {
	return ConvertResponseWithContext(inbound, upstream, resp, m, clientModel, nil)
}

// ConvertResponseWithContext 与 ConvertResponse 相同，并接收请求翻译阶段的上下文。
func ConvertResponseWithContext(inbound, upstream registry.Format, resp map[string]any, m *registry.Model, clientModel string, reqCtx *RequestContext) (map[string]any, error) {
	if inbound == upstream {
		return resp, nil
	}
	switch [2]registry.Format{inbound, upstream} {
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatAnthropic}:
		return anthropicRespToChat(resp, m, clientModel)
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatOpenAI}:
		return chatRespToAnthropic(resp, m, clientModel)
	case [2]registry.Format{registry.FormatResponses, registry.FormatOpenAI}:
		return chatRespToResponsesWithTools(resp, m, clientModel, reqCtx.tools())
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatResponses}:
		return responsesRespToChat(resp, m, clientModel)
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatResponses}:
		chatResp, err := responsesRespToChat(resp, m, clientModel)
		if err != nil {
			return nil, err
		}
		return chatRespToAnthropic(chatResp, m, clientModel)
	case [2]registry.Format{registry.FormatResponses, registry.FormatAnthropic}:
		chatResp, err := anthropicRespToChat(resp, m, clientModel)
		if err != nil {
			return nil, err
		}
		return chatRespToResponses(chatResp, m, clientModel)
	}
	return nil, fmt.Errorf("unsupported conversion %s -> %s", inbound, upstream)
}

// StreamConverter 把上游 SSE 事件逐条转换成 inbound 格式的 SSE 事件。
type StreamConverter interface {
	Push(eventName string, data map[string]any) ([]OutEvent, error)
	Finish() ([]OutEvent, error)
}

func NewStreamConverter(inbound, upstream registry.Format, m *registry.Model, clientModel string) (StreamConverter, error) {
	return NewStreamConverterWithContext(inbound, upstream, m, clientModel, nil)
}

// NewStreamConverterWithContext 与 NewStreamConverter 相同，并接收请求翻译阶段的上下文。
func NewStreamConverterWithContext(inbound, upstream registry.Format, m *registry.Model, clientModel string, reqCtx *RequestContext) (StreamConverter, error) {
	switch [2]registry.Format{inbound, upstream} {
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatAnthropic}:
		return newAnthropicToChatStream(m, clientModel), nil
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatOpenAI}:
		return newChatToAnthropicStream(m, clientModel), nil
	case [2]registry.Format{registry.FormatResponses, registry.FormatOpenAI}:
		return newChatToResponsesStreamWithTools(m, clientModel, reqCtx.tools()), nil
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatResponses}:
		return newResponsesToChatStream(m, clientModel), nil
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatResponses}:
		return &chainConverter{first: newResponsesToChatStream(m, clientModel), second: newChatToAnthropicStream(m, clientModel)}, nil
	case [2]registry.Format{registry.FormatResponses, registry.FormatAnthropic}:
		return &chainConverter{first: newAnthropicToChatStream(m, clientModel), second: newChatToResponsesStream(m, clientModel)}, nil
	}
	return nil, fmt.Errorf("unsupported stream conversion %s -> %s", inbound, upstream)
}

// StreamFailureEvent 生成入站协议可识别的流内错误事件。
func StreamFailureEvent(inbound registry.Format, message string) OutEvent {
	switch inbound {
	case registry.FormatResponses:
		resp := map[string]any{
			"id": genID("resp_"), "object": "response", "status": "failed",
			"error": map[string]any{"code": "upstream_error", "message": message},
		}
		return OutEvent{Name: "response.failed", Data: map[string]any{"type": "response.failed", "response_id": resp["id"], "response": resp}}
	case registry.FormatAnthropic:
		return OutEvent{Name: "error", Data: map[string]any{"type": "error", "error": map[string]any{"type": "api_error", "message": message}}}
	default:
		return OutEvent{Data: map[string]any{"error": map[string]any{"message": message, "type": "upstream_error", "code": "upstream_error"}}}
	}
}
