// Package monitor 为桌面端保存有界的进程内请求监控数据。
package monitor

import (
	"math"
	"sort"
	"sync"
	"time"
)

const (
	DefaultRecentLimit = 100
	maxFieldRunes      = 96
	maxErrorRunes      = 240
)

// Event 是 HTTP 层上报的一次已完成网关请求。
type Event struct {
	StartedAt     time.Time
	Provider      string
	Model         string
	Client        string
	Protocol      string
	Stream        bool
	Status        int
	Duration      time.Duration
	InputTokens   int64
	OutputTokens  int64
	CachedTokens  int64
	CacheReported bool
	Error         string
}

// RequestRecord 是可展示的紧凑最近请求记录。
type RequestRecord struct {
	ID           uint64   `json:"id"`
	StartedAt    string   `json:"startedAt"`
	Provider     string   `json:"provider,omitempty"`
	Model        string   `json:"model,omitempty"`
	Client       string   `json:"client"`
	Protocol     string   `json:"protocol"`
	Stream       bool     `json:"stream"`
	Status       int      `json:"status"`
	DurationMs   int64    `json:"durationMs"`
	InputTokens  int64    `json:"inputTokens"`
	OutputTokens int64    `json:"outputTokens"`
	CachedTokens int64    `json:"cachedTokens"`
	CacheHitRate *float64 `json:"cacheHitRate,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// ProviderMetric 是当前应用进程生命周期内的累计指标。
type ProviderMetric struct {
	Provider      string   `json:"provider"`
	Requests      int64    `json:"requests"`
	Successful    int64    `json:"successful"`
	Errors        int64    `json:"errors"`
	SuccessRate   float64  `json:"successRate"`
	InputTokens   int64    `json:"inputTokens"`
	OutputTokens  int64    `json:"outputTokens"`
	CachedTokens  int64    `json:"cachedTokens"`
	CacheHitRate  *float64 `json:"cacheHitRate,omitempty"`
	AvgDurationMs float64  `json:"avgDurationMs"`
	LastStatus    int      `json:"lastStatus"`
	LastRequestAt string   `json:"lastRequestAt,omitempty"`
	LastError     string   `json:"lastError,omitempty"`
}

// ClientMetric 根据有界最近请求窗口实时派生。
type ClientMetric struct {
	Client       string   `json:"client"`
	Requests     int64    `json:"requests"`
	Successful   int64    `json:"successful"`
	Errors       int64    `json:"errors"`
	SuccessRate  float64  `json:"successRate"`
	InputTokens  int64    `json:"inputTokens"`
	OutputTokens int64    `json:"outputTokens"`
	CachedTokens int64    `json:"cachedTokens"`
	CacheHitRate *float64 `json:"cacheHitRate,omitempty"`
	LastSeenAt   string   `json:"lastSeenAt,omitempty"`
}

// Snapshot 是下发给桌面前端的瞬时快照。
type Snapshot struct {
	RecentLimit   int              `json:"recentLimit"`
	TotalRequests int64            `json:"totalRequests"`
	StartedAt     string           `json:"startedAt"`
	Providers     []ProviderMetric `json:"providers"`
	Clients       []ClientMetric   `json:"clients"`
	Recent        []RequestRecord  `json:"recent"`
}

type totals struct {
	requests      int64
	successful    int64
	errors        int64
	inputTokens   int64
	outputTokens  int64
	cachedTokens  int64
	cacheInput    int64
	cacheCached   int64
	durationMs    int64
	lastStatus    int
	lastRequestAt time.Time
	lastError     string
}

// Store 可安全并发使用。它只长期保存 Provider 累计值和固定大小的最近请求
// 环形缓冲；客户端统计在快照时从该窗口实时派生。
type Store struct {
	mu          sync.Mutex
	recentLimit int
	recent      []RequestRecord
	next        int
	nextID      uint64
	total       int64
	providers   map[string]*totals
	startedAt   time.Time
}

func New(recentLimit int) *Store {
	if recentLimit <= 0 {
		recentLimit = DefaultRecentLimit
	}
	return &Store{
		recentLimit: recentLimit,
		recent:      make([]RequestRecord, 0, recentLimit),
		providers:   map[string]*totals{},
		startedAt:   time.Now().UTC(),
	}
}

func truncateRunes(s string, limit int) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit]) + "…"
}

func hitRate(cached, input int64) *float64 {
	if input <= 0 {
		return nil
	}
	v := float64(cached) * 100 / float64(input)
	v = math.Max(0, math.Min(100, v))
	v = math.Round(v*1000) / 1000
	return &v
}

func addTotals(t *totals, status int, duration time.Duration, input, output, cached int64, cacheReported bool, at time.Time, errText string) {
	t.requests++
	if status >= 200 && status < 400 {
		t.successful++
	} else {
		t.errors++
	}
	t.inputTokens += input
	t.outputTokens += output
	t.cachedTokens += cached
	if cacheReported && input > 0 {
		t.cacheInput += input
		t.cacheCached += cached
	}
	t.durationMs += duration.Milliseconds()
	t.lastStatus = status
	if at.After(t.lastRequestAt) {
		t.lastRequestAt = at
	}
	if errText != "" {
		t.lastError = errText
	}
}

func successRate(successful, requests int64) float64 {
	if requests <= 0 {
		return 0
	}
	return math.Round(float64(successful)*1000/float64(requests)) / 10
}

// Record 保存一次已完成请求。Provider 指标累计统计，最近请求使用固定容量
// 环形缓冲，因此内存占用不会随请求总量增长。
func (s *Store) Record(e Event) {
	at := e.StartedAt.UTC()
	if at.IsZero() {
		at = time.Now().UTC()
	}
	status := e.Status
	if status == 0 {
		status = 500
	}
	durationMs := e.Duration.Milliseconds()
	if e.Duration > 0 && durationMs == 0 {
		durationMs = 1
	}
	rec := RequestRecord{
		StartedAt:    at.Format(time.RFC3339Nano),
		Provider:     truncateRunes(e.Provider, maxFieldRunes),
		Model:        truncateRunes(e.Model, maxFieldRunes),
		Client:       truncateRunes(e.Client, maxFieldRunes),
		Protocol:     truncateRunes(e.Protocol, maxFieldRunes),
		Stream:       e.Stream,
		Status:       status,
		DurationMs:   durationMs,
		InputTokens:  e.InputTokens,
		OutputTokens: e.OutputTokens,
		CachedTokens: e.CachedTokens,
		Error:        truncateRunes(e.Error, maxErrorRunes),
	}
	if e.CacheReported {
		rec.CacheHitRate = hitRate(e.CachedTokens, e.InputTokens)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	rec.ID = s.nextID
	s.total++
	if len(s.recent) < s.recentLimit {
		s.recent = append(s.recent, rec)
		s.next = len(s.recent) % s.recentLimit
	} else {
		s.recent[s.next] = rec
		s.next = (s.next + 1) % s.recentLimit
	}
	if e.Provider == "" {
		return
	}
	t := s.providers[e.Provider]
	if t == nil {
		t = &totals{}
		s.providers[e.Provider] = t
	}
	addTotals(t, status, e.Duration, e.InputTokens, e.OutputTokens, e.CachedTokens, e.CacheReported, at, rec.Error)
}

// Snapshot 返回副本，调用方无法修改 Store 内部状态。
func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	recent := make([]RequestRecord, 0, len(s.recent))
	for i := 0; i < len(s.recent); i++ {
		idx := (s.next - 1 - i + s.recentLimit) % s.recentLimit
		if idx >= len(s.recent) {
			continue
		}
		recent = append(recent, s.recent[idx])
	}

	providers := make([]ProviderMetric, 0, len(s.providers))
	for name, t := range s.providers {
		providers = append(providers, ProviderMetric{
			Provider:      name,
			Requests:      t.requests,
			Successful:    t.successful,
			Errors:        t.errors,
			SuccessRate:   successRate(t.successful, t.requests),
			InputTokens:   t.inputTokens,
			OutputTokens:  t.outputTokens,
			CachedTokens:  t.cachedTokens,
			CacheHitRate:  hitRate(t.cacheCached, t.cacheInput),
			AvgDurationMs: float64(t.durationMs) / float64(t.requests),
			LastStatus:    t.lastStatus,
			LastRequestAt: t.lastRequestAt.Format(time.RFC3339Nano),
			LastError:     t.lastError,
		})
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].Provider < providers[j].Provider })

	clientsByName := map[string]*totals{}
	for i := len(recent) - 1; i >= 0; i-- {
		rec := recent[i]
		t := clientsByName[rec.Client]
		if t == nil {
			t = &totals{}
			clientsByName[rec.Client] = t
		}
		at, _ := time.Parse(time.RFC3339Nano, rec.StartedAt)
		addTotals(t, rec.Status, time.Duration(rec.DurationMs)*time.Millisecond,
			rec.InputTokens, rec.OutputTokens, rec.CachedTokens,
			rec.CacheHitRate != nil, at, rec.Error)
	}
	clients := make([]ClientMetric, 0, len(clientsByName))
	for name, t := range clientsByName {
		lastSeen := ""
		if !t.lastRequestAt.IsZero() {
			lastSeen = t.lastRequestAt.UTC().Format(time.RFC3339Nano)
		}
		clients = append(clients, ClientMetric{
			Client:       name,
			Requests:     t.requests,
			Successful:   t.successful,
			Errors:       t.errors,
			SuccessRate:  successRate(t.successful, t.requests),
			InputTokens:  t.inputTokens,
			OutputTokens: t.outputTokens,
			CachedTokens: t.cachedTokens,
			CacheHitRate: hitRate(t.cacheCached, t.cacheInput),
			LastSeenAt:   lastSeen,
		})
	}
	sort.Slice(clients, func(i, j int) bool {
		if clients[i].Requests != clients[j].Requests {
			return clients[i].Requests > clients[j].Requests
		}
		return clients[i].Client < clients[j].Client
	})

	return Snapshot{
		RecentLimit:   s.recentLimit,
		TotalRequests: s.total,
		StartedAt:     s.startedAt.Format(time.RFC3339Nano),
		Providers:     providers,
		Clients:       clients,
		Recent:        recent,
	}
}
