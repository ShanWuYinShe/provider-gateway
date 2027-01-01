package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/registry"
	"providergateway/internal/upstream"
)

const (
	wbCNChatBase                = "https://copilot.tencent.com"
	wbCNBillingBase             = "https://www.codebuddy.cn"
	wbCNGatewayBase             = "https://www.workbuddy.cn"
	wbGlobalBase                = "https://www.workbuddy.ai"
	wbCLIVersion                = "2.63.2"
	wbClientUA                  = "CLI/2.63.2 CodeBuddy/2.63.2"
	wbCNAppVersion              = "5.13.2"
	wbCNClientUA                = "WorkBuddy/5.13.2 WorkBuddy/5.13.2 CLI/2.185.0"
	wbInternationalSystemPrompt = "You are a helpful assistant."
	wbGatewayRefreshInterval    = 30 * time.Second
)

var wbEffortOrder = []string{"low", "medium", "high", "xhigh", "max"}

func wbEffortValid(s string) bool {
	for _, e := range wbEffortOrder {
		if e == s {
			return true
		}
	}
	return false
}

type wbModelMeta struct {
	OnlyReasoning      bool
	DefaultEffort      string
	SupportedEfforts   []string
	CanDisableThinking bool
	Billing            registry.PriceTag
}

// wbReasoningLevels 把 WorkBuddy 元数据里的 supportedEfforts 规范化成对外输出的思考等级：
// 按固定顺序去重；目录只给默认档位时退化为仅该档位。
func wbReasoningLevels(reasoning bool, meta wbModelMeta) []string {
	if !reasoning {
		return nil
	}
	seen := make(map[string]bool, len(meta.SupportedEfforts))
	for _, e := range meta.SupportedEfforts {
		if wbEffortValid(e) {
			seen[e] = true
		}
	}
	levels := make([]string, 0, len(seen))
	for _, e := range wbEffortOrder {
		if seen[e] {
			levels = append(levels, e)
		}
	}
	if len(levels) == 0 && wbEffortValid(meta.DefaultEffort) {
		levels = append(levels, meta.DefaultEffort)
	}
	return levels
}

// workBuddyProvider 负责 WorkBuddy 通道：桌面凭据、目录、渠道头与请求整形。
// 协议细节对齐 dsh-any-connect 插件的 upstream-workbuddy 系列实现（见 README 出处）。
type workBuddyProvider struct {
	name               string
	cfg                config.ProviderConfig
	credMu             sync.Mutex
	cred               *wbCredential
	secretMu           sync.Mutex
	secret             string
	refreshMu          sync.Mutex
	lastRefresh        time.Time
	lastRefreshFailure time.Time
	lifecycleMu        sync.Mutex
	stopCh             chan struct{}
	stopped            bool
	catalogMu          sync.RWMutex
	catalog            []registry.Model
	catalogFetched     bool
	meta               map[string]wbModelMeta
	reg                *registry.Registry
	enabledFn          func() bool
	modelsFn           func() []string
	onCatalogChange    func() error

	// quotaBaseOverride 仅测试用：替换 billingBase，生产为空。
	quotaBaseOverride string
	// checkinBaseOverride 仅测试用：替换每日签到的 billingBase，生产为空。
	checkinBaseOverride string
}

func (p *workBuddyProvider) liveEnabled() bool {
	if p.enabledFn != nil {
		return p.enabledFn()
	}
	return p.cfg.IsEnabled()
}

func (p *workBuddyProvider) liveModels() []string {
	if p.modelsFn != nil {
		return p.modelsFn()
	}
	return p.cfg.Models
}

func newWorkBuddyProvider(name string, cfg config.ProviderConfig) (*workBuddyProvider, error) {
	p := &workBuddyProvider{name: name, cfg: cfg, meta: map[string]wbModelMeta{}}
	p.catalog = p.loadInitialCatalog()
	return p, nil
}

func (p *workBuddyProvider) models() []registry.Model {
	p.catalogMu.RLock()
	defer p.catalogMu.RUnlock()
	return append([]registry.Model(nil), p.catalog...)
}

func (p *workBuddyProvider) setModelsForTest(models []registry.Model) {
	p.catalogMu.Lock()
	defer p.catalogMu.Unlock()
	p.catalog = models
}

func (p *workBuddyProvider) metaFor(modelID string) wbModelMeta {
	p.catalogMu.RLock()
	defer p.catalogMu.RUnlock()
	return p.meta[modelID]
}

func (p *workBuddyProvider) variantBase() string {
	if p.cfg.BaseURL != "" {
		return strings.TrimRight(p.cfg.BaseURL, "/")
	}
	if p.name == "workbuddy-ai" {
		return wbGlobalBase
	}
	return wbCNChatBase
}

func (p *workBuddyProvider) loadInitialCatalog() []registry.Model {
	if models := p.loadOwnCatalogCache(); len(models) > 0 {
		return models
	}
	if models := p.loadPluginCatalogCache(); len(models) > 0 {
		return models
	}
	return p.staticFallbackModels()
}

func (p *workBuddyProvider) catalogCachePath() string {
	return filepath.Join(gatewayStateDir(), "catalog-"+p.name+".json")
}

type wbCatalogCacheEntry struct {
	ID            string `json:"id"`
	ContextWindow int    `json:"contextWindow"`
	// ContextWindows 是该模型支持的上下文档位列表（升序）。
	ContextWindows []int    `json:"contextWindows,omitempty"`
	MaxTokens      int      `json:"maxTokens"`
	Input          []string `json:"input"`
	Reasoning      bool     `json:"reasoning"`
	// ReasoningDeclared 表示上游目录明确表过态（支持或不支持推理）。
	// 旧缓存没有这个字段，缺省即「未知」，导出时省略声明。
	ReasoningDeclared bool        `json:"reasoningDeclared,omitempty"`
	BaseURL           string      `json:"baseUrl"`
	Meta              wbModelMeta `json:"meta"`
}

func (p *workBuddyProvider) loadOwnCatalogCache() []registry.Model {
	data, err := os.ReadFile(p.catalogCachePath())
	if err != nil {
		return nil
	}
	var doc struct {
		Models []wbCatalogCacheEntry `json:"models"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	var out []registry.Model
	p.catalogMu.Lock()
	defer p.catalogMu.Unlock()
	for _, e := range doc.Models {
		if e.ID == "" {
			continue
		}
		base := e.BaseURL
		if base == "" {
			base = p.variantBase() + "/v2"
		}
		out = append(out, registry.Model{Provider: p.name, ID: e.ID, Format: registry.FormatOpenAI, BaseURL: base, ContextWindow: e.ContextWindow, ContextWindows: e.ContextWindows, MaxTokens: e.MaxTokens, Input: e.Input, Reasoning: e.Reasoning, ReasoningLevels: wbReasoningLevels(e.Reasoning, e.Meta), NonReasoning: e.ReasoningDeclared && !e.Reasoning, Price: e.Meta.Billing})
		p.meta[e.ID] = e.Meta
	}
	return out
}

// loadPluginCatalogCache 读取 dsh-any-connect 插件的目录缓存（同机复用，取 fetchedAtMs 最新条目）。
func (p *workBuddyProvider) loadPluginCatalogCache() []registry.Model {
	home, _ := os.UserHomeDir()
	file := "workbuddy-catalog.json"
	if p.name == "workbuddy-ai" {
		file = "workbuddy-ai-catalog.json"
	}
	data, err := os.ReadFile(filepath.Join(home, ".dsh", "cache", "dsh-any-connect", file))
	if err != nil {
		return nil
	}
	var doc struct {
		Entries map[string]struct {
			FetchedAtMs int64            `json:"fetchedAtMs"`
			Models      []map[string]any `json:"models"`
		} `json:"entries"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	var best []map[string]any
	var bestAt int64 = -1
	for _, e := range doc.Entries {
		if e.FetchedAtMs > bestAt {
			bestAt = e.FetchedAtMs
			best = e.Models
		}
	}
	if len(best) == 0 {
		return nil
	}
	var out []registry.Model
	p.catalogMu.Lock()
	defer p.catalogMu.Unlock()
	for _, row := range best {
		id := strField(row, "id")
		if id == "" {
			continue
		}
		ctxW, _ := numField(row, "contextWindow")
		maxT, _ := numField(row, "maxTokens")
		input := []string{"text"}
		if row["supportsImages"] == true {
			input = []string{"text", "image"}
		}
		reasoning := false
		// reasoningDeclared：上游有没有对「支不支持推理」表态。
		// 只有 reasoning.supports 这个键出现才算表态；
		// 光有一个 reasoning map（只带档位元数据）说明不了什么，
		// 没表态只能说不知道，导出时必须省略声明而不是写死非推理。
		reasoningDeclared := false
		meta := wbModelMeta{}
		if rm := asStringMap(row["reasoning"]); rm != nil {
			if _, ok := rm["supports"]; ok {
				reasoningDeclared = true
			}
			reasoning = rm["supports"] == true
			meta.OnlyReasoning = rm["onlyReasoning"] == true
			meta.DefaultEffort = strField(rm, "defaultEffort")
			meta.CanDisableThinking = rm["canDisableThinking"] == true
			if arr, ok := rm["supportedEfforts"].([]any); ok {
				for _, v := range arr {
					if s, ok := v.(string); ok && wbEffortValid(s) {
						meta.SupportedEfforts = append(meta.SupportedEfforts, s)
					}
				}
			}
		}
		meta.Billing = registry.ParsePriceTag(asStringMap(row["billing"]))
		out = append(out, registry.Model{Provider: p.name, ID: id, Format: registry.FormatOpenAI, BaseURL: p.variantBase() + "/v2", ContextWindow: int(ctxW), MaxTokens: int(maxT), Input: input, Reasoning: reasoning, ReasoningLevels: wbReasoningLevels(reasoning, meta), NonReasoning: reasoningDeclared && !reasoning, Price: meta.Billing})
		p.meta[id] = meta
	}
	return out
}

func (p *workBuddyProvider) saveOwnCatalogCache(models []registry.Model) {
	dir := gatewayStateDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return
	}
	p.catalogMu.RLock()
	entries := make([]wbCatalogCacheEntry, 0, len(models))
	for _, m := range models {
		meta := p.meta[m.ID]
		if meta.Billing == (registry.PriceTag{}) {
			meta.Billing = m.Price
		}
		entries = append(entries, wbCatalogCacheEntry{ID: m.ID, ContextWindow: m.ContextWindow, ContextWindows: m.ContextWindows, MaxTokens: m.MaxTokens, Input: m.Input, Reasoning: m.Reasoning, ReasoningDeclared: m.Reasoning || m.NonReasoning, BaseURL: m.BaseURL, Meta: meta})
	}
	p.catalogMu.RUnlock()
	doc := map[string]any{"fetchedAtMs": time.Now().UnixMilli(), "models": entries}
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	tmp := p.catalogCachePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return
	}
	_ = os.Rename(tmp, p.catalogCachePath())
}

// startCatalogRefresh 启动后台目录刷新：先拉一次，之后每 30 分钟一次（失败保留旧目录）。
func (p *workBuddyProvider) startCatalogRefresh(reg *registry.Registry) {
	p.reg = reg
	stopCh := make(chan struct{})
	p.lifecycleMu.Lock()
	p.stopCh = stopCh
	p.lifecycleMu.Unlock()
	go func() {
		if _, err := p.refreshCatalogOnce(false); err != nil {
			log.Printf("workbuddy %s: %v", p.name, err)
		}
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if _, err := p.refreshCatalogOnce(false); err != nil {
					log.Printf("workbuddy %s: %v", p.name, err)
				}
			case <-stopCh:
				return
			}
		}
	}()
}

func (p *workBuddyProvider) stopCatalogRefresh() {
	p.lifecycleMu.Lock()
	defer p.lifecycleMu.Unlock()
	if p.stopped {
		return
	}
	p.stopped = true
	if p.stopCh != nil {
		close(p.stopCh)
	}
}

func (p *workBuddyProvider) refreshCatalogOnce(force bool) (int, error) {
	p.lifecycleMu.Lock()
	stopped := p.stopped
	p.lifecycleMu.Unlock()
	if stopped {
		return 0, nil
	}
	if !force && !p.liveEnabled() {
		return 0, nil
	}
	cred, err := p.credential()
	if err != nil {
		return 0, fmt.Errorf("catalog refresh skipped: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	models, metas, err := p.fetchCatalogWithRefresh(ctx, cred)
	if err != nil {
		return 0, fmt.Errorf("catalog refresh failed: %w (keeping %d models)", err, len(p.models()))
	}
	p.lifecycleMu.Lock()
	if p.stopped {
		p.lifecycleMu.Unlock()
		return 0, nil
	}
	p.catalogMu.Lock()
	p.catalog = models
	p.meta = metas
	p.catalogFetched = true
	hook := p.onCatalogChange
	p.catalogMu.Unlock()
	if p.reg != nil {
		var live []registry.Model
		if p.liveEnabled() {
			live = FilterModels(models, p.liveModels())
		}
		p.reg.ReplaceProvider(p.name, live)
	}
	p.lifecycleMu.Unlock()
	p.saveOwnCatalogCache(models)
	log.Printf("workbuddy %s: catalog refreshed, %d models", p.name, len(models))
	if hook != nil {
		if err := hook(); err != nil {
			return len(models), err
		}
	}
	return len(models), nil
}

func (p *workBuddyProvider) catalogWasFetched() bool {
	p.catalogMu.RLock()
	defer p.catalogMu.RUnlock()
	return p.catalogFetched
}

func (p *workBuddyProvider) setCatalogChangeHook(fn func() error) {
	p.catalogMu.Lock()
	p.onCatalogChange = fn
	p.catalogMu.Unlock()
}

func (p *workBuddyProvider) appVersion() string {
	if v := os.Getenv("WORKBUDDY_APP_VERSION"); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	for _, app := range []string{filepath.Join("/Applications", "WorkBuddy AI.app"), filepath.Join(home, "Applications", "WorkBuddy AI.app")} {
		plist := filepath.Join(app, "Contents", "Info.plist")
		out, err := exec.Command("plutil", "-extract", "CFBundleShortVersionString", "raw", plist).Output()
		if err == nil {
			if v := strings.TrimSpace(string(out)); v != "" {
				return v
			}
		}
	}
	return "5.6.2"
}

func (p *workBuddyProvider) fetchCatalog(ctx context.Context, cred *wbCredential) ([]registry.Model, map[string]wbModelMeta, error) {
	international := cred.region() == "global"
	currentCn := cred.usesCnGateway()
	appDocument := international || currentCn
	chatBase := p.chatBaseFor(cred)
	path := "/console/enterprises/personal/models"
	ua := wbClientUA
	ua = p.clientUserAgent(cred)
	if appDocument {
		path = "/v3/config"
		if international {
			ua = "WorkBuddyAI/" + p.appVersion()
		}
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, chatBase+path, nil)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range p.catalogHeaders(cred, ua) {
		httpReq.Header.Set(k, v)
	}
	resp, err := upstream.Client.Do(httpReq)
	if err != nil {
		return nil, nil, fmt.Errorf("catalog transport: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode == 401 || isWbUnauthorized(nil, 0, data) {
		return nil, nil, fmt.Errorf("catalog rejected (HTTP_%d): %s", resp.StatusCode, truncateStr(string(data), 160))
	}
	env, err := parseEnvelope(data)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != 200 || env.Code != 0 {
		return nil, nil, fmt.Errorf("catalog failed (HTTP_%d): %s", resp.StatusCode, truncateStr(env.Msg, 160))
	}
	var rawRows []map[string]any
	if arr, ok := env.Data["models"].([]any); ok {
		for _, item := range arr {
			if m := asStringMap(item); m != nil {
				rawRows = append(rawRows, m)
			}
		}
	}
	// 上游 App 形目录把费率放在行级 credits/tags，另外可能在 modelPromotions 中
	// 附带限时折扣（displayMode=replace）；按 dsh-any-connect 同口径把当前生效的
	// 促销叠加到对应行的 credits/badges/free 上。
	if appDocument {
		applyWbPromotions(rawRows, env.Data["modelPromotions"], time.Now())
	}
	var cliIDs []string
	if agents, ok := env.Data["agents"].([]any); ok {
		for _, item := range agents {
			ag := asStringMap(item)
			if ag == nil || strField(ag, "name") != "cli" {
				continue
			}
			if arr, ok := ag["models"].([]any); ok {
				for _, v := range arr {
					if s, ok := v.(string); ok {
						cliIDs = append(cliIDs, s)
					}
				}
			}
			break
		}
	}
	if len(cliIDs) == 0 {
		return nil, nil, fmt.Errorf("workbuddy catalog lists no cli agent models")
	}
	byID := map[string]registry.Model{}
	metas := map[string]wbModelMeta{}
	for _, row := range rawRows {
		m, meta, ok := parseWbModelRow(p.name, chatBase+"/v2", row, appDocument)
		if ok {
			byID[m.ID] = m
			metas[m.ID] = meta
		}
	}
	var out []registry.Model
	for _, id := range cliIDs {
		if m, ok := byID[id]; ok {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return nil, nil, fmt.Errorf("workbuddy catalog resolved to an empty list")
	}
	return out, metas, nil
}

func parseWbModelRow(provider, baseURL string, row map[string]any, appDocument bool) (registry.Model, wbModelMeta, bool) {
	id := strField(row, "id")
	if id == "" || row["disabled"] == true {
		return registry.Model{}, wbModelMeta{}, false
	}
	inputTok, _ := numField(row, "maxInputTokens")
	outputTok, _ := numField(row, "maxOutputTokens")
	if inputTok <= 0 || outputTok <= 0 {
		return registry.Model{}, wbModelMeta{}, false
	}
	ctxW := int(inputTok)
	// 渠道会声明该模型支持的所有上下文大小（supportedLengths），
	// 这里既取最大档作为模型上限，也保留完整列表供界面逐模型选择。
	var ctxOptions []int
	if appDocument {
		preferred := 0.0
		if cm := asStringMap(row["contextWindow"]); cm != nil {
			if v, ok := numField(cm, "defaultLength"); ok && v > preferred {
				preferred = v
			}
			if arr, ok := cm["supportedLengths"].([]any); ok {
				for _, item := range arr {
					if f, ok := numField(map[string]any{"v": item}, "v"); ok && f > 0 {
						ctxOptions = append(ctxOptions, int(f))
					}
				}
			}
		}
		for _, v := range ctxOptions {
			if float64(v) > preferred {
				preferred = float64(v)
			}
		}
		if preferred > 0 {
			ctxW = int(preferred)
			if ctxW > int(inputTok) {
				ctxW = int(inputTok)
			}
		}
	}
	ctxW, ctxWindows := resolveContextWindows(ctxW, ctxOptions)
	input := []string{"text"}
	if row["supportsImages"] == true && row["disabledMultimodal"] != true {
		input = []string{"text", "image"}
	}
	meta := wbModelMeta{}
	meta.OnlyReasoning = row["onlyReasoning"] == true
	reasoning := row["supportsReasoning"] == true
	// supportsReasoning 才是这个格式里「支不支持推理」的表态；
	// reasoning 那个 map 只带档位元数据，它存在不等于表态。
	reasoningDeclared := row["supportsReasoning"] != nil
	if rm := asStringMap(row["reasoning"]); rm != nil {
		if arr, ok := rm["supportedEfforts"].([]any); ok {
			for _, v := range arr {
				if s, ok := v.(string); ok && wbEffortValid(s) {
					meta.SupportedEfforts = append(meta.SupportedEfforts, s)
				}
			}
		}
		if d := strField(rm, "defaultEffort"); wbEffortValid(d) {
			meta.DefaultEffort = d
		} else if d := strField(rm, "effort"); wbEffortValid(d) {
			meta.DefaultEffort = d
		}
		meta.CanDisableThinking = rm["canDisableThinking"] == true
	}
	billing := asStringMap(row["billing"])
	if billing == nil {
		billing = map[string]any{}
	}
	if _, ok := billing["credits"]; !ok {
		if credits := strField(row, "credits"); credits != "" {
			billing["credits"] = credits
		}
	}
	if tags, ok := row["tags"].([]any); ok {
		for _, t := range tags {
			if tag, ok := t.(string); ok && strings.HasPrefix(strings.ToLower(tag), "badge:") {
				label := strings.SplitN(strings.TrimPrefix(tag, "badge:"), ":", 2)[0]
				if label != "" {
					billing["badges"] = append(asStringSlice(billing["badges"]), label)
				}
			}
		}
	}
	meta.Billing = registry.ParsePriceTag(billing)
	m := registry.Model{Provider: provider, ID: id, Format: registry.FormatOpenAI, BaseURL: baseURL, ContextWindow: ctxW, ContextWindows: ctxWindows, MaxTokens: int(outputTok), Input: input, Reasoning: reasoning, ReasoningLevels: wbReasoningLevels(reasoning, meta), NonReasoning: reasoningDeclared && !reasoning, Price: meta.Billing}
	return m, meta, true
}

// fetchCatalogWithRefresh 在目录请求返回 401 时按官方协议强制刷新并单飞重放一次。
func (p *workBuddyProvider) fetchCatalogWithRefresh(ctx context.Context, cred *wbCredential) ([]registry.Model, map[string]wbModelMeta, error) {
	models, metas, err := p.fetchCatalog(ctx, cred)
	if err == nil || !isWbUnauthorized(err, 0, nil) {
		return models, metas, err
	}
	refreshed, rerr := p.refreshAfterUnauthorized(cred.AccessToken)
	if rerr != nil {
		return nil, nil, rerr
	}
	return p.fetchCatalog(ctx, refreshed)
}

// wbPromotion 对应上游 /v3/config 的 modelPromotions 条目（仅处理
// enabled=true、displayMode=replace 的时间盒折扣，避免猜测展示规则）。
type wbPromotion struct {
	start    int64
	end      int64
	factor   float64
	label    string
	priority float64
}

func parseWbPromotions(raw any, modelID string) []wbPromotion {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []wbPromotion
	for _, item := range arr {
		row := asStringMap(item)
		if row == nil || row["enabled"] != true {
			continue
		}
		ids, ok := row["modelIds"].([]any)
		if !ok {
			continue
		}
		found := false
		for _, id := range ids {
			if s, ok := id.(string); ok && s == modelID {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		sched := asStringMap(row["schedule"])
		discount := asStringMap(row["discount"])
		badge := asStringMap(row["badge"])
		if sched == nil || discount == nil || badge == nil || discount["displayMode"] != "replace" {
			continue
		}
		start, err1 := time.Parse(time.RFC3339, strField(sched, "validFrom"))
		end, err2 := time.Parse(time.RFC3339, strField(sched, "validUntil"))
		factor, ok := numField(discount, "factor")
		if err1 != nil || err2 != nil || !end.After(start) || !ok || factor < 0 {
			continue
		}
		priority, _ := numField(row, "priority")
		out = append(out, wbPromotion{
			start: start.UnixMilli(), end: end.UnixMilli(), factor: factor,
			label: strField(badge, "label"), priority: priority,
		})
	}
	return out
}

func applyWbPromotions(rows []map[string]any, rawPromotions any, now time.Time) {
	if len(rows) == 0 {
		return
	}
	ms := now.UnixMilli()
	for _, row := range rows {
		promos := parseWbPromotions(rawPromotions, strField(row, "id"))
		if len(promos) == 0 {
			continue
		}
		var best *wbPromotion
		for i := range promos {
			p := &promos[i]
			if ms < p.start || ms >= p.end {
				continue
			}
			if best == nil || p.priority > best.priority {
				best = p
			}
		}
		if best == nil {
			continue
		}
		billing := asStringMap(row["billing"])
		if billing == nil {
			billing = map[string]any{}
		} else {
			billing = cloneStringMap(billing)
		}
		// credits 可能带单位后缀（如 "x0.29 credits"），先归一出裸倍率再乘折扣。
		baseRate := 0.0
		known := false
		for _, candidate := range []any{billing["credits"], row["credits"]} {
			switch v := candidate.(type) {
			case string:
				if s := strings.TrimSpace(strings.ToLower(v)); s != "" && s != "credits" && s != "credit" {
					if s = strings.TrimSpace(strings.TrimSuffix(s, "credits")); strings.HasPrefix(s, "x") {
						if f, err := strconv.ParseFloat(strings.TrimSpace(s[1:]), 64); err == nil {
							baseRate, known = f, true
						}
					}
				}
			case float64:
				baseRate, known = v, true
			}
			if known {
				break
			}
		}
		if best.factor != 0 && !known {
			continue
		}
		value := best.factor
		if best.factor != 0 {
			value = baseRate * best.factor
		}
		rate := "x" + strconv.FormatFloat(value, 'f', 2, 64)
		billing["credits"] = rate
		billing["free"] = value == 0
		var badges []any
		if existing, ok := billing["badges"].([]any); ok {
			badges = append(badges, existing...)
		}
		if best.label != "" {
			badges = append(badges, best.label)
		}
		if len(badges) > 0 {
			billing["badges"] = badges
		}
		row["billing"] = billing
	}
}

func cloneStringMap(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func asStringSlice(raw any) []any {
	arr, _ := raw.([]any)
	if arr == nil {
		return []any{}
	}
	return append([]any(nil), arr...)
}
