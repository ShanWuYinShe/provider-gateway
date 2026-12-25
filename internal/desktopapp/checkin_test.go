package desktopapp

import (
	"testing"

	"providergateway/internal/config"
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
