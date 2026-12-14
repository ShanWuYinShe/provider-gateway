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
	if inbound == upstream {
		return req, nil
	}
	switch [2]registry.Format{inbound, upstream} {
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatAnthropic}:
		return chatToAnthropic(req, m)
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatOpenAI}:
		return anthropicToChat(req, m)
	case [2]registry.Format{registry.FormatResponses, registry.FormatOpenAI}:
		return responsesToChat(req, m)
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatResponses}:
		return chatToResponses(req, m)
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatResponses}:
		chatReq, err := anthropicToChat(req, m)
		if err != nil {
			return nil, err
		}
		return chatToResponses(chatReq, m)
	case [2]registry.Format{registry.FormatResponses, registry.FormatAnthropic}:
		chatReq, err := responsesToChat(req, m)
		if err != nil {
			return nil, err
		}
		return chatToAnthropic(chatReq, m)
	}
	return nil, fmt.Errorf("unsupported conversion %s -> %s", inbound, upstream)
}

// ConvertResponse 把 upstream 非流式响应转换成 inbound 格式。clientModel 为客户端请求的原始模型名。
func ConvertResponse(inbound, upstream registry.Format, resp map[string]any, m *registry.Model, clientModel string) (map[string]any, error) {
	if inbound == upstream {
		return resp, nil
	}
	switch [2]registry.Format{inbound, upstream} {
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatAnthropic}:
		return anthropicRespToChat(resp, m, clientModel)
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatOpenAI}:
		return chatRespToAnthropic(resp, m, clientModel)
	case [2]registry.Format{registry.FormatResponses, registry.FormatOpenAI}:
		return chatRespToResponses(resp, m, clientModel)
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
	switch [2]registry.Format{inbound, upstream} {
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatAnthropic}:
		return newAnthropicToChatStream(m, clientModel), nil
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatOpenAI}:
		return newChatToAnthropicStream(m, clientModel), nil
	case [2]registry.Format{registry.FormatResponses, registry.FormatOpenAI}:
		return newChatToResponsesStream(m, clientModel), nil
	case [2]registry.Format{registry.FormatOpenAI, registry.FormatResponses}:
		return newResponsesToChatStream(m, clientModel), nil
	case [2]registry.Format{registry.FormatAnthropic, registry.FormatResponses}:
		return &chainConverter{first: newResponsesToChatStream(m, clientModel), second: newChatToAnthropicStream(m, clientModel)}, nil
	case [2]registry.Format{registry.FormatResponses, registry.FormatAnthropic}:
		return &chainConverter{first: newAnthropicToChatStream(m, clientModel), second: newChatToResponsesStream(m, clientModel)}, nil
	}
	return nil, fmt.Errorf("unsupported stream conversion %s -> %s", inbound, upstream)
}
