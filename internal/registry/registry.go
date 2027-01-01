package registry

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Format 是上游 wire 格式。
type Format string

const (
	FormatOpenAI    Format = "openai"    // POST {base}/chat/completions
	FormatAnthropic Format = "anthropic" // POST {base}/v1/messages
	FormatResponses Format = "responses" // POST {base}/responses
)

// Model 是一个可路由的模型条目。
type Model struct {
	Provider      string            // 渠道名，如 deepseek
	ID            string            // 上游模型 id，如 deepseek-flash
	Format        Format            // 首选（原生）上游格式
	BaseURL       string            // Format 对应的上游 base（已含版本段，如 .../openai/v1 或 https://api.deepseek.com）
	AltBase       map[Format]string // 额外被真实上游支持的格式 -> 该格式的 base（不含路径后缀）；支持则同协议直转
	ContextWindow int
	// ContextWindows 是该模型支持的上下文大小列表（升序、去重）。
	// 渠道只声明单一上限时长度为 1；为空表示渠道没有声明额外档位。
	ContextWindows []int
	MaxTokens      int
	Input          []string // text / image
	Reasoning      bool
	// ReasoningLevels 是模型支持的思考等级（low/medium/high/xhigh/max/minimal 等），
	// 按上游目录声明顺序输出；Reasoning 为 false 时为空。
	ReasoningLevels []string
	// NonReasoning 表示渠道明确声明该模型不做推理。
	// 只有上游给出结论时才为 true；「上游没报推理档位」不等于非推理模型，
	// 导出时必须省略声明而不是写死非推理。
	NonReasoning bool
	// Price 是可选的按量计费倍率标签（WorkBuddy 等按模型不同费率的渠道提供）。
	// 仅作展示：上游请求仍使用原始 ID，配置中的激活列表也按原始 ID 匹配。
	Price PriceTag
	// DisplayAlias 是可选的自定义展示名称（不含费率后缀），仅影响展示名，
	// 不影响 PublicID、路由、激活列表与直通请求。
	DisplayAlias string
}

func (m *Model) PublicID() string { return m.Provider + "/" + m.ID }

// SupportedContextWindows 返回该模型支持的上下文大小列表（升序、去重）。
// 渠道没有声明额外档位时退化为模型自身的上限。
func (m *Model) SupportedContextWindows() []int {
	out := make([]int, 0, len(m.ContextWindows)+1)
	seen := make(map[int]bool, len(m.ContextWindows)+1)
	for _, v := range m.ContextWindows {
		if v <= 0 || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	if m.ContextWindow > 0 && !seen[m.ContextWindow] {
		seen[m.ContextWindow] = true
		out = append(out, m.ContextWindow)
	}
	sort.Ints(out)
	return out
}

// Supports 判断真实上游是否支持以该格式直接接入。
func (m *Model) Supports(f Format) bool {
	if f == m.Format {
		return true
	}
	_, ok := m.AltBase[f]
	return ok
}

// BaseFor 返回某格式的 base 与是否支持。
func (m *Model) BaseFor(f Format) (string, bool) {
	if f == m.Format {
		return m.BaseURL, true
	}
	base, ok := m.AltBase[f]
	return base, ok
}

// SupportedFormats 返回全部支持格式（原生 + 额外），按 openai/anthropic/responses 的固定顺序。
func (m *Model) SupportedFormats() []Format {
	order := []Format{FormatOpenAI, FormatAnthropic, FormatResponses}
	var out []Format
	for _, f := range order {
		if m.Supports(f) {
			out = append(out, f)
		}
	}
	return out
}

type Registry struct {
	mu             sync.RWMutex
	byPublic       map[string]*Model
	byBare         map[string][]*Model
	aliases        map[string]string
	displayAliases map[string]string
	models         []*Model
}

func New(aliases map[string]string) *Registry {
	r := &Registry{
		byPublic:       map[string]*Model{},
		byBare:         map[string][]*Model{},
		aliases:        copyAliases(aliases),
		displayAliases: map[string]string{},
	}
	return r
}

func copyAliases(aliases map[string]string) map[string]string {
	out := make(map[string]string, len(aliases))
	for name, target := range aliases {
		out[name] = target
	}
	return out
}

// SetAliases 替换请求路由别名。配置热更新后由桌面端调用，避免共享调用方的 map。
func (r *Registry) SetAliases(aliases map[string]string) {
	r.mu.Lock()
	r.aliases = copyAliases(aliases)
	r.mu.Unlock()
}

// SetDisplayAliases 设置按 provider/model 索引的展示别名。
// 展示别名随模型注册与目录刷新自动应用，不影响 PublicID、路由与请求。
func (r *Registry) SetDisplayAliases(aliases map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.displayAliases = make(map[string]string, len(aliases))
	for publicID, alias := range aliases {
		if alias = strings.TrimSpace(alias); alias != "" {
			r.displayAliases[publicID] = alias
		}
	}
	for _, m := range r.models {
		m.DisplayAlias = r.displayAliases[m.PublicID()]
	}
}

func (r *Registry) prepareModelLocked(m Model) Model {
	m.DisplayAlias = r.displayAliases[m.PublicID()]
	return m
}

func (r *Registry) Add(m Model) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addLocked(m)
}

func (r *Registry) addLocked(m Model) {
	mm := r.prepareModelLocked(m)
	r.models = append(r.models, &mm)
	r.byPublic[mm.PublicID()] = &mm
	r.byBare[mm.ID] = append(r.byBare[mm.ID], &mm)
}

// ReplaceProvider 用新列表替换某渠道的全部模型（目录刷新用），返回是否有变化。
func (r *Registry) ReplaceProvider(provider string, models []Model) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	prepared := make([]Model, len(models))
	for i, m := range models {
		prepared[i] = r.prepareModelLocked(m)
	}
	models = prepared
	var old []Model
	kept := make([]*Model, 0, len(r.models))
	for _, m := range r.models {
		if m.Provider != provider {
			kept = append(kept, m)
		} else {
			old = append(old, *m)
		}
	}
	changed := len(old) != len(models)
	if !changed {
		for i := range old {
			if !modelEqual(old[i], models[i]) {
				changed = true
				break
			}
		}
	}
	r.models = kept
	r.byPublic = map[string]*Model{}
	r.byBare = map[string][]*Model{}
	for _, m := range r.models {
		r.byPublic[m.PublicID()] = m
		r.byBare[m.ID] = append(r.byBare[m.ID], m)
	}
	for _, m := range models {
		r.addLocked(m)
	}
	return changed
}

func modelEqual(a, b Model) bool {
	return a.Provider == b.Provider && a.ID == b.ID && a.Format == b.Format &&
		a.BaseURL == b.BaseURL && maps.Equal(a.AltBase, b.AltBase) &&
		a.ContextWindow == b.ContextWindow && slices.Equal(a.ContextWindows, b.ContextWindows) &&
		a.MaxTokens == b.MaxTokens &&
		slices.Equal(a.Input, b.Input) && a.Reasoning == b.Reasoning &&
		slices.Equal(a.ReasoningLevels, b.ReasoningLevels) && a.NonReasoning == b.NonReasoning &&
		a.Price == b.Price &&
		a.DisplayAlias == b.DisplayAlias
}

func (r *Registry) Models() []*Model {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := append([]*Model(nil), r.models...)
	sort.Slice(out, func(i, j int) bool { return out[i].PublicID() < out[j].PublicID() })
	return out
}

// Resolve 按别名、全名 provider/model、或唯一裸 id 解析模型。
func (r *Registry) Resolve(name string) (*Model, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if target, ok := r.aliases[name]; ok {
		name = target
	}
	if m, ok := r.byPublic[name]; ok {
		return m, nil
	}
	if cands := r.byBare[name]; len(cands) == 1 {
		return cands[0], nil
	} else if len(cands) > 1 {
		ids := make([]string, len(cands))
		for i, c := range cands {
			ids[i] = c.PublicID()
		}
		return nil, fmt.Errorf("model %q ambiguous, use full id: %v", name, ids)
	}
	return nil, fmt.Errorf("model %q not found", name)
}
