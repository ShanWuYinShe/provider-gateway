package desktopapp

import (
	"context"
	"path/filepath"

	"providergateway/internal/checkin"
	"providergateway/internal/providers"
)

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
			Enabled:  pc.DailyCheckinEnabled(),
			At:       pc.DailyCheckinAt(),
			Run:      runtime.Checkin,
		})
	}
	return targets
}

// RunDailyCheckins 在桌面应用存活期间执行 WorkBuddy 每日自动签到。
// 它不依赖 HTTP 网关是否启动；窗口隐藏到托盘时仍会按北京时间触发。
func (a *App) RunDailyCheckins(ctx context.Context) {
	svc := checkin.New(a.checkinTargets, filepath.Join(providers.StateDir(), "checkin-state.json"))
	svc.Run(ctx)
}
