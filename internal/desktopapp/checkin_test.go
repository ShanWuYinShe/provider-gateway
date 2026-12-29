package desktopapp

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"providergateway/internal/checkin"
	"providergateway/internal/config"
	"providergateway/internal/providers"
)

func TestCheckinTargetsIncludeOnlyEnabledWorkBuddyChannels(t *testing.T) {
	app, _ := setupApp(t)
	enabled := true
	disabled := false
	app.mu.Lock()
	wb := app.cfg.Providers["workbuddy"]
	wb.Enabled = &enabled
	wb.DailyCheckin = &config.DailyCheckinConfig{At: "08:30"}
	app.cfg.Providers["workbuddy"] = wb
	ai := app.cfg.Providers["workbuddy-ai"]
	ai.Enabled = &enabled
	ai.DailyCheckin = &config.DailyCheckinConfig{Enabled: &disabled}
	app.cfg.Providers["workbuddy-ai"] = ai
	app.mu.Unlock()

	targets := app.checkinTargets()
	if len(targets) != 2 {
		t.Fatalf("targets = %+v", targets)
	}
	byName := map[string]struct {
		enabled bool
		at      string
	}{}
	for _, target := range targets {
		byName[target.Provider] = struct {
			enabled bool
			at      string
		}{target.Enabled, target.At}
		if target.Run == nil {
			t.Fatalf("target %s has no runner", target.Provider)
		}
	}
	if got := byName["workbuddy"]; !got.enabled || got.at != "08:30" {
		t.Fatalf("workbuddy target = %+v", got)
	}
	if got := byName["workbuddy-ai"]; got.enabled || got.at != config.DefaultDailyCheckinAt {
		t.Fatalf("workbuddy-ai target = %+v", got)
	}
}

func TestWorkBuddyDailyCheckinSettingsAndView(t *testing.T) {
	app, cfgPath := setupApp(t)
	if err := app.SetWorkBuddyDailyCheckin("workbuddy", true, "08:30"); err != nil {
		t.Fatal(err)
	}
	view := findProvider(t, app.GetState(), "workbuddy").DailyCheckin
	if view == nil || !view.Enabled || view.At != "08:30" || view.Runnable {
		t.Fatalf("disabled channel checkin view = %+v", view)
	}
	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Providers["workbuddy"].DailyCheckin; got == nil || !got.IsEnabled() || got.At != "08:30" {
		t.Fatalf("persisted dailyCheckin = %+v", got)
	}

	if err := app.SetProviderEnabled("workbuddy", true); err != nil {
		t.Fatal(err)
	}
	view = findProvider(t, app.GetState(), "workbuddy").DailyCheckin
	if view == nil || !view.Runnable {
		t.Fatalf("enabled channel checkin view = %+v", view)
	}
	if err := app.SetWorkBuddyDailyCheckin("workbuddy", true, "25:00"); err == nil || !strings.Contains(err.Error(), "HH:MM") {
		t.Fatalf("invalid time err = %v", err)
	}
	if err := app.SetWorkBuddyDailyCheckin("deepseek", true, "09:00"); err == nil {
		t.Fatal("non-workbuddy provider must be rejected")
	}

	calls := 0
	app.checkinSvc = checkin.New(func() []checkin.Target {
		return []checkin.Target{{
			Provider: "workbuddy",
			Enabled:  true,
			At:       "08:30",
			Run: func(context.Context) (providers.CheckinResult, error) {
				calls++
				return providers.CheckinResult{
					Status:     providers.CheckinStatusClaimed,
					Credit:     100,
					StreakDays: 3,
				}, nil
			},
		}}
	}, filepath.Join(t.TempDir(), "checkin-state.json"))
	if _, err := app.checkinSvc.RunOnce(context.Background(), "workbuddy"); err != nil {
		t.Fatal(err)
	}
	view = findProvider(t, app.GetState(), "workbuddy").DailyCheckin
	if calls != 1 || view == nil || view.Status != providers.CheckinStatusClaimed || view.Credit != 100 || view.StreakDays != 3 || view.CanRun {
		t.Fatalf("calls=%d checkin view=%+v", calls, view)
	}
	// 今日已领取后，立即签到按钮必须保持禁用，且重复点击不会再请求上游。
	if _, err := app.RunWorkBuddyCheckin("workbuddy"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("claimed checkin reran upstream: calls=%d", calls)
	}
}

func TestRunWorkBuddyCheckinReturnsFailureInView(t *testing.T) {
	app, _ := setupApp(t)
	calls := 0
	app.checkinSvc = checkin.New(func() []checkin.Target {
		return []checkin.Target{{
			Provider: "workbuddy",
			Enabled:  true,
			At:       "09:00",
			Run: func(context.Context) (providers.CheckinResult, error) {
				calls++
				if calls == 1 {
					return providers.CheckinResult{}, errors.New("upstream boom")
				}
				return providers.CheckinResult{Status: providers.CheckinStatusAlready}, nil
			},
		}}
	}, filepath.Join(t.TempDir(), "checkin-state.json"))
	view, err := app.RunWorkBuddyCheckin("workbuddy")
	if err == nil || !strings.Contains(err.Error(), "upstream boom") {
		t.Fatalf("run error = %v", err)
	}
	if view.Status != "failed" || !strings.Contains(view.Error, "upstream boom") {
		t.Fatalf("failure view = %+v", view)
	}
	if !view.CanRun {
		t.Fatalf("failed checkin must remain runnable: %+v", view)
	}
	// 立即签到时上游返回 already（例如其他客户端已签到），应禁用按钮并刷新额度。
	view, err = app.RunWorkBuddyCheckin("workbuddy")
	if err != nil {
		t.Fatalf("already checkin err = %v", err)
	}
	if view.Status != providers.CheckinStatusAlready || view.CanRun || calls != 2 {
		t.Fatalf("already checkin view = %+v, calls=%d", view, calls)
	}
	stateView := findProvider(t, app.GetState(), "workbuddy").DailyCheckin
	if stateView == nil || stateView.Status != providers.CheckinStatusAlready || stateView.CanRun {
		t.Fatalf("state after already = %+v", stateView)
	}
	if _, err := app.RunWorkBuddyCheckin("workbuddy"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("already checkin reran upstream: calls=%d", calls)
	}
}
