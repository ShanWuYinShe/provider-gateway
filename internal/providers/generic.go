package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/registry"
	"providergateway/internal/upstream"
)

// genericProvider 是通用 OpenAI 兼容渠道（如 OpenRouter）与 type=custom 端点的运行时：
// 静态目录条目优先，启动后自动拉取 modelsUrl（缺省 {baseUrl}/models）发现更多模型（失败保留现有目录）。
type genericProvider struct {
	name            string
	cfg             config.ProviderConfig
	baseURL         string
	modelsURL       string // "-" 表示内置精确静态目录，不做自动发现合并
	providerType    string
	protocols       []registry.Format // type=custom 时：按 openai/anthropic/responses 顺序的受支持协议
	catalogMu       sync.RWMutex
	staticCatalog   []registry.Model
	replacePreset   bool
	catalog         []registry.Model
	catalogFetched  bool
	reg             *registry.Registry
	enabledFn       func() bool
	modelsFn        func() []string
	keyFn           func() string
	onCatalogChange func() error
	stopCh          chan struct{}
	applyMu         sync.Mutex
	stopped         bool
}

func newGenericProvider(name string, pc config.ProviderConfig, providerType string) *genericProvider {
	p := &genericProvider{name: name, cfg: pc, baseURL: strings.TrimRight(pc.BaseURL, "/"), providerType: providerType}
	if providerType == "custom" {
		p.protocols = customProtocolFormats(pc.Protocols)
	}
	catalogEntries := pc.Catalog
	// 内置 provider 的目录来自代码（预设），用户显式 catalog 优先。
	// 只有未配置 ModelsURL 且自带静态目录的预设才禁止发现；OpenRouter 等
	// 显式提供 ModelsURL 的预设需要继续从上游刷新并合并新模型。
	if preset, isPreset := config.PresetForConfig(name, pc); isPreset && preset.Type == "custom" {
		if catalogEntries == nil {
			catalogEntries = config.PresetCatalog(preset)
			p.replacePreset = len(catalogEntries) > 0
		}
		if len(catalogEntries) > 0 && strings.TrimSpace(preset.ModelsURL) == "" && strings.TrimSpace(pc.ModelsURL) == "" {
			p.modelsURL = "-"
		}
	}
	for _, e := range catalogEntries {
		p.catalog = append(p.catalog, p.catalogModel(e))
	}
	p.staticCatalog = append([]registry.Model(nil), p.catalog...)
	return p
}

// fetchedCatalog 用本次成功取得的列表决定最终目录。用户显式配置的静态条目
// 会继续保留；仅来自内置预设的初始条目在成功刷新后由上游列表替换，只为仍存在
// 的同 id 模型提供优先元数据。
func (p *genericProvider) fetchedCatalog(discovered []registry.Model) []registry.Model {
	staticByID := make(map[string]registry.Model, len(p.staticCatalog))
	for _, m := range p.staticCatalog {
		staticByID[m.ID] = m
	}
	merged := make([]registry.Model, 0, len(p.staticCatalog)+len(discovered))
	seen := make(map[string]bool, len(p.staticCatalog)+len(discovered))
	if !p.replacePreset {
		for _, m := range p.staticCatalog {
			merged = append(merged, m)
			seen[m.ID] = true
		}
	}
	for _, m := range discovered {
		if static, ok := staticByID[m.ID]; ok {
			m = static
		}
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		merged = append(merged, m)
	}
	return merged
}

func customProtocolFormats(names []string) []registry.Format {
	set := map[registry.Format]bool{}
	for _, n := range names {
		set[registry.Format(n)] = true
	}
	var out []registry.Format
	for _, f := range []registry.Format{registry.FormatOpenAI, registry.FormatAnthropic, registry.FormatResponses} {
		if set[f] {
			out = append(out, f)
		}
	}
	return out
}

func (p *genericProvider) protocolBase(f registry.Format) string {
	if raw := strings.TrimSpace(p.cfg.ProtocolURLs[string(f)]); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	return p.baseURL
}

// catalogModel 把静态目录条目转成模型：条目显式 format/baseUrl 优先，
// 否则按 custom 的 protocols 补齐主协议与其余协议基址。
func (p *genericProvider) catalogModel(e config.ModelCatalogEntry) registry.Model {
	m := genericEntryModel(p.name, p.baseURL, e)
	if p.providerType != "custom" || len(p.protocols) == 0 {
		return m
	}
	// 条目显式声明 Format 时，就是它的原生协议；否则取 protocols 中的首个协议。
	primary := p.protocols[0]
	if e.Format != "" {
		primary = m.Format
	}
	m.Format = primary
	// 条目自带 BaseURL 时优先使用，否则按主协议基址。
	if e.BaseURL == "" {
		m.BaseURL = p.protocolBase(primary)
	}
	alt := map[registry.Format]string{}
	for _, f := range p.protocols {
		if f != primary {
			alt[f] = p.protocolBase(f)
		}
	}
	m.AltBase = alt
	return m
}

func genericEntryModel(providerName, providerBase string, e config.ModelCatalogEntry) registry.Model {
	format := registry.FormatOpenAI
	switch e.Format {
	case "anthropic":
		format = registry.FormatAnthropic
	case "responses":
		format = registry.FormatResponses
	}
	base := e.BaseURL
	if base == "" {
		base = providerBase
	}
	input := e.Input
	if len(input) == 0 {
		input = []string{"text"}
	}
	levels := config.NormalizeReasoningLevels(e.ReasoningLevels)
	// 静态目录条目可以声明多个上下文档位；只声明 contextWindow 时只有一档。
	ctxLimit, ctxWindows := resolveContextWindows(e.ContextWindow, e.ContextWindows)
	return registry.Model{
		Provider:        providerName,
		ID:              e.ID,
		Format:          format,
		BaseURL:         strings.TrimRight(base, "/"),
		ContextWindow:   ctxLimit,
		ContextWindows:  ctxWindows,
		MaxTokens:       e.MaxTokens,
		Input:           input,
		Reasoning:       e.Reasoning || len(levels) > 0,
		ReasoningLevels: levels,
		// 只有显式写了 nonReasoning 才算「明确声明非推理」；
		// 光是没写推理档位只能说明「没说」，导出时要省略声明。
		NonReasoning: e.NonReasoning && len(levels) == 0,
	}
}

func (p *genericProvider) liveEnabled() bool {
	if p.enabledFn != nil {
		return p.enabledFn()
	}
	return p.cfg.IsEnabled()
}

func (p *genericProvider) liveModels() []string {
	if p.modelsFn != nil {
		return p.modelsFn()
	}
	return p.cfg.Models
}

func (p *genericProvider) models() []registry.Model {
	p.catalogMu.RLock()
	defer p.catalogMu.RUnlock()
	return append([]registry.Model(nil), p.catalog...)
}

func (p *genericProvider) discoveryURL() string {
	if p.modelsURL == "-" {
		return ""
	}
	if p.cfg.ModelsURL != "" {
		return p.cfg.ModelsURL
	}
	if p.baseURL == "" {
		return ""
	}
	return p.baseURL + "/models"
}

func (p *genericProvider) startRefresh(reg *registry.Registry) {
	p.reg = reg
	if p.discoveryURL() == "" {
		return
	}
	p.stopCh = make(chan struct{})
	go func() {
		if _, err := p.refreshOnce(false); err != nil {
			log.Printf("generic %s: %v", p.name, err)
		}
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if _, err := p.refreshOnce(false); err != nil {
					log.Printf("generic %s: %v", p.name, err)
				}
			case <-p.stopCh:
				return
			}
		}
	}()
}

// stopRefresh 停止后台刷新，并等待正在进行的结果应用完成。
// 旧 runtime 被编辑/删除后不能再回写共享 registry。
func (p *genericProvider) stopRefresh() {
	p.applyMu.Lock()
	defer p.applyMu.Unlock()
	if p.stopped {
		return
	}
	p.stopped = true
	if p.stopCh != nil {
		close(p.stopCh)
	}
}

func (p *genericProvider) refreshOnce(force bool) (int, error) {
	p.applyMu.Lock()
	stopped := p.stopped
	p.applyMu.Unlock()
	if stopped || (!force && !p.liveEnabled()) {
		return 0, nil
	}
	if p.discoveryURL() == "" {
		return len(p.models()), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	discovered, err := p.fetchDiscovery(ctx)
	if err != nil {
		return 0, err
	}
	p.applyMu.Lock()
	if p.stopped {
		p.applyMu.Unlock()
		return 0, nil
	}
	merged := p.fetchedCatalog(discovered)
	p.catalogMu.Lock()
	p.catalog = merged
	p.catalogFetched = true
	hook := p.onCatalogChange
	p.catalogMu.Unlock()
	if p.reg != nil && p.liveEnabled() {
		p.reg.ReplaceProvider(p.name, FilterModels(merged, p.liveModels()))
	}
	p.applyMu.Unlock()
	log.Printf("generic %s: catalog discovered, %d models", p.name, len(merged))
	if hook != nil {
		if err := hook(); err != nil {
			return len(merged), err
		}
	}
	return len(merged), nil
}

func (p *genericProvider) setModelsForTest(models []registry.Model) {
	p.catalogMu.Lock()
	defer p.catalogMu.Unlock()
	p.catalog = models
}

func (p *genericProvider) catalogWasFetched() bool {
	p.catalogMu.RLock()
	defer p.catalogMu.RUnlock()
	return p.catalogFetched
}

func (p *genericProvider) setCatalogChangeHook(fn func() error) {
	p.catalogMu.Lock()
	p.onCatalogChange = fn
	p.catalogMu.Unlock()
}

type discoveredModelsDoc struct {
	Data []struct {
		ID            string `json:"id"`
		ContextLength int    `json:"context_length"`
		ContextWindow int    `json:"context_window"`
		Architecture  struct {
			Modality        string   `json:"modality"`
			InputModalities []string `json:"input_modalities"`
		} `json:"architecture"`
		Modalities struct {
			Input []string `json:"input"`
		} `json:"modalities"`
		SupportedParameters []string `json:"supported_parameters"`
		// supported_reasoning_levels 是 Provider Gateway 的 OpenAI 形扩展；
		// reasoning_levels 兼容部分第三方目录字段。
		SupportedReasoningLevels []string `json:"supported_reasoning_levels"`
		ReasoningLevels          []string `json:"reasoning_levels"`
		TopProvider              struct {
			ContextLength       int `json:"context_length"`
			MaxCompletionTokens int `json:"max_completion_tokens"`
		} `json:"top_provider"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
		MaxTokens           int `json:"max_tokens"`
	} `json:"data"`
}

func (p *genericProvider) applyAuxAuth(req *http.Request) {
	if p.keyFn == nil {
		return
	}
	key := p.keyFn()
	if key == "" {
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if p.providerType != "custom" {
		return
	}
	for _, f := range p.protocols {
		if f == registry.FormatAnthropic {
			req.Header.Set("x-api-key", key)
			req.Header.Set("anthropic-version", "2023-06-01")
			break
		}
	}
}

func (p *genericProvider) fetchDiscovery(ctx context.Context) ([]registry.Model, error) {
	url := p.discoveryURL()
	if url == "" {
		return nil, fmt.Errorf("generic %s: models URL is empty", p.name)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	p.applyAuxAuth(req)
	resp, err := upstream.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("generic %s: catalog discovery transport: %w", p.name, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != http.StatusOK {
		snippet := strings.TrimSpace(string(data))
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		return nil, fmt.Errorf("generic %s: catalog discovery HTTP_%d: %s", p.name, resp.StatusCode, snippet)
	}
	var doc discoveredModelsDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("generic %s: catalog discovery parse: %w", p.name, err)
	}
	var out []registry.Model
	for _, d := range doc.Data {
		if d.ID == "" {
			continue
		}
		ctxWin := d.ContextLength
		if ctxWin == 0 {
			ctxWin = d.ContextWindow
		}
		if ctxWin == 0 {
			ctxWin = d.TopProvider.ContextLength
		}
		maxTok := d.TopProvider.MaxCompletionTokens
		if maxTok == 0 {
			maxTok = d.MaxCompletionTokens
		}
		if maxTok == 0 {
			maxTok = d.MaxTokens
		}
		input := []string{"text"}
		hasImage := strings.Contains(d.Architecture.Modality, "image")
		for _, m := range d.Architecture.InputModalities {
			if strings.Contains(m, "image") {
				hasImage = true
			}
		}
		for _, m := range d.Modalities.Input {
			if strings.Contains(m, "image") {
				hasImage = true
			}
		}
		if hasImage {
			input = []string{"text", "image"}
		}
		levels := config.NormalizeReasoningLevels(d.SupportedReasoningLevels)
		if len(levels) == 0 {
			levels = config.NormalizeReasoningLevels(d.ReasoningLevels)
		}
		reasoning := len(levels) > 0
		for _, param := range d.SupportedParameters {
			if param == "reasoning" || param == "reasoning_effort" {
				reasoning = true
			}
		}
		m := registry.Model{
			Provider:        p.name,
			ID:              d.ID,
			Format:          registry.FormatOpenAI,
			BaseURL:         p.baseURL,
			ContextWindow:   ctxWin,
			ContextWindows:  normalizeContextWindows([]int{ctxWin}, 0),
			MaxTokens:       maxTok,
			Input:           input,
			Reasoning:       reasoning,
			ReasoningLevels: levels,
		}
		if p.providerType == "custom" && len(p.protocols) > 0 {
			m.Format = p.protocols[0]
			m.BaseURL = p.protocolBase(m.Format)
			alt := map[registry.Format]string{}
			for _, f := range p.protocols[1:] {
				alt[f] = p.protocolBase(f)
			}
			m.AltBase = alt
		}
		out = append(out, m)
	}
	return out, nil
}
