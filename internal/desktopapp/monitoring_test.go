package desktopapp

import (
	"context"
	"testing"
	"time"
)

func TestRunPeriodicRefreshesUntilContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ticks := make(chan struct{}, 2)
	done := make(chan struct{})
	go func() {
		runPeriodic(ctx, 5*time.Millisecond, func() {
			select {
			case ticks <- struct{}{}:
			default:
			}
		})
		close(done)
	}()
	for i := 0; i < 2; i++ {
		select {
		case <-ticks:
		case <-time.After(time.Second):
			t.Fatal("periodic callback did not fire")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("periodic loop did not stop after cancellation")
	}
}

func TestStateExposesMonitoringAndQuotaInterval(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PROVIDER_GATEWAY_HOME", dir+"/state")
	t.Setenv("CODEX_HOME", dir+"/codex")
	app, err := New(dir + "/config.json")
	if err != nil {
		t.Fatal(err)
	}
	st := app.GetState()
	if st.QuotaRefreshIntervalSeconds != int(quotaAutoRefreshInterval/time.Second) {
		t.Fatalf("quota refresh interval = %d", st.QuotaRefreshIntervalSeconds)
	}
	if st.Monitoring.RecentLimit != 100 || st.Monitoring.TotalRequests != 0 {
		t.Fatalf("monitoring snapshot = %+v", st.Monitoring)
	}
}
