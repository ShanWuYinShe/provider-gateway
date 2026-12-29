package desktopapp

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"providergateway/internal/checkin"
	"providergateway/internal/config"
	"providergateway/internal/providers"
)

func newCheckinService(a *App) *checkin.Service {
	return checkin.New(a.checkinTargets, filepath.Join(providers.StateDir(), "checkin-state.json"))
}

func (a *App) checkinTargets() []checkin.Target {
	a.mu.Lock()
	defer a.mu.Unlock()
	targets := make([]checkin.Target, 0, 2)
	for name, rt := range a.runtimes {
		if rt == nil || rt.Type != "workbuddy" {
			continue
		}
		pc := a.cfg.Providers[name]
		runtime := rt
		targets = append(targets, checkin.Target{
			Provider: name,
			Enabled:  pc.DailyCheckinRunnable(),
			At:       pc.DailyCheckinAt(),
			Run:      runtime.Checkin,
		})
	}
	return targets
}

// RunDailyCheckins 在桌面应用存活期间执行 WorkBuddy 每日自动签到。
// 它不依赖 HTTP 网关是否启动；窗口隐藏到托盘时仍会按北京时间触发。
func (a *App) RunDailyCheckins(ctx context.Context) {
	if a.checkinSvc != nil {
		a.checkinSvc.Run(ctx)
	}
}

func (a *App) dailyCheckinViewLocked(name string) *DailyCheckinView {
	rt := a.runtimes[name]
	if rt == nil || rt.Type != "workbuddy" {
		return nil
	}
	pc, ok := a.cfg.Providers[name]
	if !ok {
		return nil
	}
	view := &DailyCheckinView{
		Enabled:  pc.DailyCheckinEnabled(),
		Runnable: pc.DailyCheckinRunnable(),
		At:       pc.DailyCheckinAt(),
	}
	if a.checkinSvc == nil {
		return view
	}
	rec, ok := a.checkinSvc.Lookup(name)
	if !ok || rec.Day != checkin.Day(time.Now()) {
		view.CanRun = true
		return view
	}
	view.Status = rec.Status
	view.Credit = rec.Credit
	view.DailyCredit = rec.DailyCredit
	view.StreakDays = rec.StreakDays
	view.Message = rec.Message
	view.Error = rec.Error
	view.CheckedAt = rec.CheckedAt
	view.NextRetryAt = rec.NextRetryAt
	view.CanRun = checkin.CanRunToday(rec)
	return view
}

// SetWorkBuddyDailyCheckin 保存单个 WorkBuddy 渠道的自动签到开关与北京时间。
func (a *App) SetWorkBuddyDailyCheckin(provider string, enabled bool, at string) error {
	at = strings.TrimSpace(at)
	if at == "" {
		at = config.DefaultDailyCheckinAt
	}
	if !config.ValidDailyCheckinAt(at) {
		return fmt.Errorf("签到时间必须是北京时间 HH:MM")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	rt := a.runtimes[provider]
	if rt == nil || rt.Type != "workbuddy" {
		return fmt.Errorf("provider %q does not support WorkBuddy daily check-in", provider)
	}
	pc, ok := a.cfg.Providers[provider]
	if !ok {
		return fmt.Errorf("unknown provider %q", provider)
	}
	next := pc
	next.DailyCheckin = &config.DailyCheckinConfig{Enabled: &enabled, At: at}
	probe := *a.cfg
	probe.Providers = make(map[string]config.ProviderConfig, len(a.cfg.Providers))
	for name, providerCfg := range a.cfg.Providers {
		probe.Providers[name] = providerCfg
	}
	probe.Providers[provider] = next
	if err := probe.Validate(); err != nil {
		return err
	}
	a.cfg.Providers[provider] = next
	if err := a.saveLocked(); err != nil {
		a.cfg.Providers[provider] = pc
		return err
	}
	if a.checkinSvc != nil {
		a.checkinSvc.Wake()
	}
	return nil
}

// RunWorkBuddyCheckin 立即对指定 WorkBuddy 渠道执行一次签到，并刷新该渠道额度。
func (a *App) RunWorkBuddyCheckin(provider string) (DailyCheckinView, error) {
	if a.checkinSvc == nil {
		return DailyCheckinView{}, fmt.Errorf("check-in service is not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, runErr := a.checkinSvc.RunOnce(ctx, provider)
	a.mu.Lock()
	view := a.dailyCheckinViewLocked(provider)
	if runErr == nil || view != nil && !view.CanRun {
		a.refreshQuotasLocked()
	}
	a.mu.Unlock()
	if view == nil {
		return DailyCheckinView{}, fmt.Errorf("provider %q does not support WorkBuddy daily check-in", provider)
	}
	return *view, runErr
}
