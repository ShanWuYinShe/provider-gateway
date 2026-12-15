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

// genericProvider 是通用 OpenAI 兼容渠道（如 OpenRouter）的运行时：
// 静态目录条目优先，启动后自动拉取 {baseUrl}/models 发现更多模型（失败保留现有目录）。
type genericProvider struct {
	name      string
	cfg       config.ProviderConfig
	baseURL   string
	catalogMu sync.RWMutex
	catalog   []registry.Model
	reg       *registry.Registry
	enabledFn func() bool
	modelsFn  func() []string
	keyFn     func() string
}

func newGenericProvider(name string, pc config.ProviderConfig) *genericProvider {
	p := &genericProvider{name: name, cfg: pc, baseURL: strings.TrimRight(pc.BaseURL, "/")}
	for _, e := range pc.Catalog {
		p.catalog = append(p.catalog, genericEntryModel(name, p.baseURL, e))
	}
	return p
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
	return registry.Model{
		Provider:      providerName,
		ID:            e.ID,
		Format:        format,
		BaseURL:       strings.TrimRight(base, "/"),
		ContextWindow: e.ContextWindow,
		MaxTokens:     e.MaxTokens,
		Input:         input,
		Reasoning:     e.Reasoning,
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

func (p *genericProvider) startRefresh(reg *registry.Registry) {
	p.reg = reg
	if p.baseURL == "" {
		return
	}
	go func() {
		if _, err := p.refreshOnce(); err != nil {
			log.Printf("generic %s: %v", p.name, err)
		}
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if _, err := p.refreshOnce(); err != nil {
				log.Printf("generic %s: %v", p.name, err)
			}
		}
	}()
}

func (p *genericProvider) refreshOnce() (int, error) {
	if !p.liveEnabled() {
		return 0, nil
	}
	if p.baseURL == "" {
		return len(p.models()), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	discovered, err := p.fetchDiscovery(ctx)
	if err != nil {
		return 0, err
	}
	merged := p.models()
	seen := map[string]bool{}
	for _, m := range merged {
		seen[m.ID] = true
	}
	for _, m := range discovered {
		if !seen[m.ID] {
			merged = append(merged, m)
			seen[m.ID] = true
		}
	}
	p.catalogMu.Lock()
	p.catalog = merged
	p.catalogMu.Unlock()
	if p.reg != nil && p.liveEnabled() {
		p.reg.ReplaceProvider(p.name, FilterModels(merged, p.liveModels()))
	}
	log.Printf("generic %s: catalog discovered, %d models", p.name, len(merged))
	return len(merged), nil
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
		TopProvider         struct {
			ContextLength       int `json:"context_length"`
			MaxCompletionTokens int `json:"max_completion_tokens"`
		} `json:"top_provider"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
		MaxTokens           int `json:"max_tokens"`
	} `json:"data"`
}

func (p *genericProvider) fetchDiscovery(ctx context.Context) ([]registry.Model, error) {
	url := p.baseURL + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if p.keyFn != nil {
		if key := p.keyFn(); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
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
		reasoning := false
		for _, param := range d.SupportedParameters {
			if param == "reasoning" || param == "reasoning_effort" {
				reasoning = true
			}
		}
		out = append(out, registry.Model{
			Provider:      p.name,
			ID:            d.ID,
			Format:        registry.FormatOpenAI,
			BaseURL:       p.baseURL,
			ContextWindow: ctxWin,
			MaxTokens:     maxTok,
			Input:         input,
			Reasoning:     reasoning,
		})
	}
	return out, nil
}
