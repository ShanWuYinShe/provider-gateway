package providers

// 本文件由 pi-ai@1.9.0 内置目录 opencode-go.json 生成（脚本提取 id/api/baseUrl/contextWindow/maxTokens/input/reasoning）。
// google-generative-ai 原生模型改走网关 openai 入口（官方文档：每个文本模型也可经其他 API 调用，网关负责转换）。
// typesafe-system-one 分类模型与图片模型不在聊天目录内，未收录。

import "providergateway/internal/registry"

func opencodeGoModels(providerName string, rt *Runtime) []registry.Model {
	_ = rt
	return []registry.Model{
		{Provider: providerName, ID: "beam-contributor", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 131072, Input: []string{"text"}, Reasoning: true},
		{Provider: providerName, ID: "claude-haiku-5-5", Format: registry.FormatAnthropic, BaseURL: "https://opencode.ai/inference/go/anthropic", ContextWindow: 1000000, MaxTokens: 128000, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "deepseek-v4-pro", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1000000, MaxTokens: 384000, Input: []string{"text"}, Reasoning: true},
		{Provider: providerName, ID: "deepseek-v4.1-flash", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1000000, MaxTokens: 384000, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "gemini-4-argon", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 65536, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "glm-5.3", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1000000, MaxTokens: 131072, Input: []string{"text"}, Reasoning: true},
		{Provider: providerName, ID: "glm-5.3-flash", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1000000, MaxTokens: 131072, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "glm-5.4", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1000000, MaxTokens: 131072, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "gpt-5.6-luna", Format: registry.FormatResponses, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1050000, MaxTokens: 128000, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "gpt-6-luna", Format: registry.FormatResponses, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1050000, MaxTokens: 128000, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "grok-4.7", Format: registry.FormatResponses, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 500000, MaxTokens: 500000, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "hy4", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 65536, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "hy4-flash", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 65536, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "iceman-contributor-free", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 262144, MaxTokens: 131072, Input: []string{"text"}, Reasoning: true},
		{Provider: providerName, ID: "kimi-k3", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 1048576, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "kimi-k3.1-pro", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 1048576, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "longcat-2.5", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1000000, MaxTokens: 262144, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "mimo-v2.6-flash", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 131072, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "mimo-v2.6-pro", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 131072, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "minimax-m3", Format: registry.FormatAnthropic, BaseURL: "https://opencode.ai/inference/go/anthropic", ContextWindow: 1000000, MaxTokens: 131072, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "minimax-m3.1-flash", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1000000, MaxTokens: 524288, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "minimax-m4", Format: registry.FormatAnthropic, BaseURL: "https://opencode.ai/inference/go/anthropic", ContextWindow: 1000000, MaxTokens: 262144, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "muse-ember-1.1-free", Format: registry.FormatResponses, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 270000, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "muse-spark-1.2-contributor", Format: registry.FormatResponses, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 131072, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "muse-spark-1.3-contributor", Format: registry.FormatResponses, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1048576, MaxTokens: 131072, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "qwen3.7-plus", Format: registry.FormatAnthropic, BaseURL: "https://opencode.ai/inference/go/anthropic", ContextWindow: 1000000, MaxTokens: 65536, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "qwen3.8-flash", Format: registry.FormatAnthropic, BaseURL: "https://opencode.ai/inference/go/anthropic", ContextWindow: 1000000, MaxTokens: 131072, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "qwen3.8-max", Format: registry.FormatAnthropic, BaseURL: "https://opencode.ai/inference/go/anthropic", ContextWindow: 1000000, MaxTokens: 131072, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "qwen4-max", Format: registry.FormatAnthropic, BaseURL: "https://opencode.ai/inference/go/anthropic", ContextWindow: 1000000, MaxTokens: 262144, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "step-5", Format: registry.FormatOpenAI, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 1000000, MaxTokens: 65536, Input: []string{"text", "image"}, Reasoning: true},
		{Provider: providerName, ID: "subq-savant-1.4-free", Format: registry.FormatResponses, BaseURL: "https://opencode.ai/inference/go/openai/v1", ContextWindow: 4194304, MaxTokens: 4194304, Input: []string{"text", "image"}, Reasoning: true},
	}
}
