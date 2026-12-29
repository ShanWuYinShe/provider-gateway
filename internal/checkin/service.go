package checkin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"providergateway/internal/config"
	"providergateway/internal/providers"
)

const (
	stateVersion     = 1
	defaultTick      = time.Minute
	defaultAttempt   = 45 * time.Second
	defaultRetryBase = 15 * time.Minute
	defaultRetryMax  = 60 * time.Minute
	defaultRetryPend = 5 * time.Minute
)

// 两项 WorkBuddy 产品的签到活动都按北京时间（UTC+8）的自然日重置。
var beijing = time.FixedZone("UTC+8", 8*60*60)

// Day 返回 t 所在的北京时间自然日（YYYY-MM-DD）。
func Day(t time.Time) string { return t.In(beijing).Format("2006-01-02") }

// Target 是一个参与每日自动签到的 WorkBuddy 渠道。
type Target struct {
	Provider string
	Enabled  bool
	At       string
	Run      func(context.Context) (providers.CheckinResult, error)
}

// Record 保存某个渠道最近一次签到尝试，不含任何凭据或令牌。
type Record struct {
	Day         string  `json:"day,omitempty"`
	Status      string  `json:"status"`
	Credit      float64 `json:"credit,omitempty"`
	DailyCredit float64 `json:"dailyCredit,omitempty"`
	StreakDays  int     `json:"streakDays,omitempty"`
	Message     string  `json:"message,omitempty"`
	Error       string  `json:"error,omitempty"`
	CheckedAt   string  `json:"checkedAt,omitempty"`
	Attempts    int     `json:"attempts,omitempty"`
	NextRetryAt string  `json:"nextRetryAt,omitempty"`
}

type stateFile struct {
	Version   int               `json:"version"`
	Providers map[string]Record `json:"providers"`
}

// Service 按北京时间每天自动触发 WorkBuddy 签到。
type Service struct {
	targets        func() []Target
	statePath      string
	now            func() time.Time
	interval       time.Duration
	retryBase      time.Duration
	retryMax       time.Duration
	retryPending   time.Duration
	attemptTimeout time.Duration
	logf           func(string, ...any)

	runMu   sync.Mutex
	mu      sync.Mutex
	records map[string]Record
	wake    chan struct{}
}

// New 创建每日签到服务并读取持久化状态；状态文件损坏时记录告警并从空状态继续，
// 不会因为历史状态不可读而阻止今天的签到。
func New(targets func() []Target, statePath string) *Service {
	s := &Service{
		targets:        targets,
		statePath:      statePath,
		now:            time.Now,
		interval:       defaultTick,
		retryBase:      defaultRetryBase,
		retryMax:       defaultRetryMax,
		retryPending:   defaultRetryPend,
		attemptTimeout: defaultAttempt,
		logf:           log.Printf,
		records:        map[string]Record{},
		wake:           make(chan struct{}, 1),
	}
	records, err := readState(statePath)
	if err != nil {
		s.logf("daily check-in state: %v", err)
		return s
	}
	s.records = records
	return s
}

// Run 立即检查一次当日计划，之后每分钟检查一次，直到 ctx 被取消。
func (s *Service) Run(ctx context.Context) {
	if s == nil || s.targets == nil {
		return
	}
	s.runDue(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			s.runDue(ctx)
		case <-ticker.C:
			s.runDue(ctx)
		}
	}
}

// Wake 让调度循环立即重新检查一次计划（配置修改后由桌面端调用）。
func (s *Service) Wake() {
	if s == nil || s.wake == nil {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) runDue(ctx context.Context) {
	s.runMu.Lock()
	defer s.runMu.Unlock()

	now := s.now().In(beijing)
	day := Day(now)
	targets := s.targets()
	sort.Slice(targets, func(i, j int) bool { return targets[i].Provider < targets[j].Provider })

	for _, target := range targets {
		if ctx.Err() != nil {
			return
		}
		if target.Provider == "" || target.Run == nil || !target.Enabled {
			continue
		}
		dueMinute, ok := parseClock(target.At)
		if !ok {
			s.logf("daily check-in: %s has invalid at %q; using %s", target.Provider, target.At, config.DefaultDailyCheckinAt)
			dueMinute, _ = parseClock(config.DefaultDailyCheckinAt)
		}
		dueAt := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, beijing).
			Add(time.Duration(dueMinute) * time.Minute)
		if now.Before(dueAt) {
			continue
		}

		prev := s.record(target.Provider)
		if prev.Day == day && terminalStatus(prev.Status) {
			continue
		}
		if prev.Day == day && !nextRetryAt(prev).IsZero() && now.Before(nextRetryAt(prev)) {
			continue
		}

		s.runTarget(ctx, target, day, prev)
	}
}

// RunOnce 立即执行某个渠道的签到（用户点击「立即签到」），不受当日计划时间或自动开关限制。
// 若今日已有终态记录（含签到发现已签到），直接返回该记录，不重复请求上游。
func (s *Service) RunOnce(ctx context.Context, provider string) (Record, error) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	if s.targets == nil {
		return Record{}, fmt.Errorf("check-in service is not configured")
	}
	prev := s.record(provider)
	if prev.Day == Day(s.now()) && terminalStatus(prev.Status) {
		return prev, nil
	}
	var target Target
	found := false
	for _, candidate := range s.targets() {
		if candidate.Provider == provider && candidate.Run != nil {
			target, found = candidate, true
			break
		}
	}
	if !found {
		return Record{}, fmt.Errorf("provider %q does not support WorkBuddy daily check-in", provider)
	}
	return s.runTarget(ctx, target, Day(s.now()), prev)
}

func (s *Service) runTarget(ctx context.Context, target Target, day string, prev Record) (Record, error) {
	timeout := s.attemptTimeout
	if timeout <= 0 {
		timeout = defaultAttempt
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	res, err := target.Run(runCtx)
	cancel()
	if err != nil && ctx.Err() != nil {
		// 进程退出导致的中断不是上游失败，不写入今日失败状态。
		return Record{}, ctx.Err()
	}

	at := s.now()
	rec := Record{
		Day:       day,
		CheckedAt: at.UTC().Format(time.RFC3339),
		Attempts:  1,
	}
	var resultErr error
	if prev.Day == day {
		rec.Attempts = prev.Attempts + 1
	}
	if err != nil {
		resultErr = err
		rec.Status = "failed"
		rec.Error = cleanMessage(err.Error())
		rec.NextRetryAt = at.Add(s.retryDelay(rec.Attempts)).UTC().Format(time.RFC3339)
	} else {
		rec.Status = res.Status
		rec.Credit = res.Credit
		rec.DailyCredit = res.DailyCredit
		rec.StreakDays = res.StreakDays
		rec.Message = cleanMessage(res.Message)
		switch res.Status {
		case providers.CheckinStatusClaimed, providers.CheckinStatusAlready,
			providers.CheckinStatusInactive, providers.CheckinStatusIneligible:
		case providers.CheckinStatusPending:
			rec.NextRetryAt = at.Add(s.retryPending).UTC().Format(time.RFC3339)
		default:
			rec.Status = "failed"
			rec.Error = fmt.Sprintf("unknown check-in result status %q", res.Status)
			rec.NextRetryAt = at.Add(s.retryDelay(rec.Attempts)).UTC().Format(time.RFC3339)
			resultErr = errors.New(rec.Error)
		}
	}

	s.mu.Lock()
	s.records[target.Provider] = rec
	s.mu.Unlock()
	if saveErr := s.persist(); saveErr != nil {
		s.logf("daily check-in state: %v", saveErr)
	}
	s.logRecord(target.Provider, rec)
	return rec, resultErr
}

func (s *Service) record(provider string) Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.records[provider]
}

// Lookup 返回渠道最近一次签到记录（只读副本）。
func (s *Service) Lookup(provider string) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[provider]
	return rec, ok
}

// Delete 清除已删除渠道的签到状态并持久化，避免重新添加时继承旧进度。
func (s *Service) Delete(provider string) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	_, exists := s.records[provider]
	if !exists {
		s.mu.Unlock()
		return nil
	}
	delete(s.records, provider)
	s.mu.Unlock()
	return s.persist()
}

func (s *Service) persist() error {
	if s.statePath == "" {
		return nil
	}
	s.mu.Lock()
	records := make(map[string]Record, len(s.records))
	for k, v := range s.records {
		records[k] = v
	}
	s.mu.Unlock()
	return writeState(s.statePath, records)
}

func (s *Service) retryDelay(attempts int) time.Duration {
	delay := s.retryBase
	for i := 1; i < attempts && delay < s.retryMax; i++ {
		delay *= 2
	}
	if delay > s.retryMax {
		delay = s.retryMax
	}
	return delay
}

func (s *Service) logRecord(provider string, rec Record) {
	switch rec.Status {
	case providers.CheckinStatusClaimed:
		if rec.StreakDays > 0 {
			s.logf("daily check-in: %s claimed %g credits (%d-day streak)", provider, rec.Credit, rec.StreakDays)
		} else {
			s.logf("daily check-in: %s claimed %g credits", provider, rec.Credit)
		}
	case providers.CheckinStatusAlready:
		s.logf("daily check-in: %s already checked in today", provider)
	case providers.CheckinStatusInactive:
		s.logf("daily check-in: %s activity is not active; skipped today", provider)
	case providers.CheckinStatusIneligible:
		s.logf("daily check-in: %s account is not eligible; skipped today", provider)
	case providers.CheckinStatusPending:
		s.logf("daily check-in: %s upstream is still processing; retry at %s", provider, displayRetry(rec.NextRetryAt))
	default:
		s.logf("daily check-in: %s failed: %s; retry at %s", provider, rec.Error, displayRetry(rec.NextRetryAt))
	}
}

func parseClock(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = config.DefaultDailyCheckinAt
	}
	t, err := time.Parse("15:04", raw)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

func terminalStatus(status string) bool {
	switch status {
	case providers.CheckinStatusClaimed, providers.CheckinStatusAlready,
		providers.CheckinStatusInactive, providers.CheckinStatusIneligible:
		return true
	}
	return false
}

// CanRunToday 判断某条签到记录是否还允许今天执行「立即签到」。
// 已领取、已签到、活动未开启、不符合资格都属于终态，不应重复签到。
func CanRunToday(rec Record) bool { return canRunToday(rec, time.Now()) }

func canRunToday(rec Record, now time.Time) bool {
	return rec.Status == "" || rec.Day != Day(now) || !terminalStatus(rec.Status)
}

func nextRetryAt(rec Record) time.Time {
	if rec.NextRetryAt == "" {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339, rec.NextRetryAt)
	return t
}

func displayRetry(raw string) string {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	return t.In(beijing).Format("2006-01-02 15:04 MST")
}

func cleanMessage(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

func readState(path string) (map[string]Record, error) {
	out := map[string]Record{}
	if path == "" {
		return out, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var doc stateFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if doc.Version != stateVersion || doc.Providers == nil {
		return nil, fmt.Errorf("parse %s: unsupported or incomplete state document", path)
	}
	for k, v := range doc.Providers {
		out[k] = v
	}
	return out, nil
}

func writeState(path string, records map[string]Record) error {
	doc := stateFile{Version: stateVersion, Providers: records}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err == nil {
		return nil
	}
	// Windows 上目标文件被其他程序以不共享删除的方式打开时 Rename 会失败；
	// 状态文件不含秘密，退回原地覆盖可避免丢失当天去重状态。
	return os.WriteFile(path, raw, 0600)
}
