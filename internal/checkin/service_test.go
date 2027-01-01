package checkin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"providergateway/internal/providers"
)

func testTime(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, beijing)
}

func quietService(targets func() []Target, statePath string, now *time.Time) *Service {
	s := New(targets, statePath)
	s.now = func() time.Time { return *now }
	s.logf = func(string, ...any) {}
	return s
}

func claimedTarget(provider string, runs *int) Target {
	return Target{
		Provider: provider,
		Enabled:  true,
		At:       "09:00",
		Run: func(context.Context) (providers.CheckinResult, error) {
			*runs++
			return providers.CheckinResult{
				Status:      providers.CheckinStatusClaimed,
				Credit:      100,
				DailyCredit: 100,
				StreakDays:  5,
			}, nil
		},
	}
}

func TestServiceRunsOncePerBeijingDayAndCatchesUp(t *testing.T) {
	now := testTime(2026, time.December, 25, 8, 59)
	runs := 0
	targets := []Target{claimedTarget("workbuddy", &runs)}
	statePath := filepath.Join(t.TempDir(), "checkin-state.json")
	s := quietService(func() []Target { return targets }, statePath, &now)

	s.runDue(context.Background())
	if runs != 0 {
		t.Fatalf("ran before scheduled time: %d", runs)
	}

	now = testTime(2026, time.December, 25, 9, 0)
	s.runDue(context.Background())
	if runs != 1 {
		t.Fatalf("runs at scheduled time = %d, want 1", runs)
	}
	if rec := s.record("workbuddy"); rec.Day != "2026-12-25" || rec.Status != providers.CheckinStatusClaimed || rec.Credit != 100 {
		t.Fatalf("record = %+v", rec)
	}
	info, err := os.Stat(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("state file mode = %v, want 0600", info.Mode().Perm())
	}

	s.runDue(context.Background())
	if runs != 1 {
		t.Fatalf("same-day rerun = %d, want 1", runs)
	}

	// 进程重启后读取持久化状态，当天不会重复领取。
	restarted := quietService(func() []Target { return targets }, statePath, &now)
	restarted.runDue(context.Background())
	if runs != 1 {
		t.Fatalf("restart reran same day: %d", runs)
	}

	now = testTime(2026, time.December, 26, 9, 0)
	restarted.runDue(context.Background())
	if runs != 2 {
		t.Fatalf("next day runs = %d, want 2", runs)
	}
}

func TestServiceHonorsDisabledAndCustomSchedule(t *testing.T) {
	now := testTime(2026, time.December, 25, 7, 59)
	runs := 0
	target := Target{
		Provider: "workbuddy",
		Enabled:  true,
		At:       "08:00",
		Run: func(context.Context) (providers.CheckinResult, error) {
			runs++
			return providers.CheckinResult{Status: providers.CheckinStatusAlready}, nil
		},
	}
	s := quietService(func() []Target { return []Target{target} }, "", &now)
	s.runDue(context.Background())
	if runs != 0 {
		t.Fatal("ran before custom time")
	}
	now = testTime(2026, time.December, 25, 8, 0)
	s.runDue(context.Background())
	if runs != 1 {
		t.Fatalf("custom-time runs = %d, want 1", runs)
	}

	target.Enabled = false
	s = quietService(func() []Target { return []Target{target} }, "", &now)
	s.runDue(context.Background())
	if runs != 1 {
		t.Fatalf("disabled target ran: %d", runs)
	}
}

func TestServiceRetriesFailureWithBackoff(t *testing.T) {
	now := testTime(2026, time.December, 25, 9, 0)
	runs := 0
	target := Target{
		Provider: "workbuddy",
		Enabled:  true,
		At:       "09:00",
		Run: func(context.Context) (providers.CheckinResult, error) {
			runs++
			if runs == 1 {
				return providers.CheckinResult{}, errors.New("network unavailable")
			}
			return providers.CheckinResult{Status: providers.CheckinStatusClaimed, Credit: 100}, nil
		},
	}
	s := quietService(func() []Target { return []Target{target} }, "", &now)
	s.runDue(context.Background())
	rec := s.record("workbuddy")
	if rec.Status != "failed" || rec.Attempts != 1 || rec.Error != "network unavailable" {
		t.Fatalf("first failure record = %+v", rec)
	}
	retry := nextRetryAt(rec)
	if !retry.Equal(now.Add(15 * time.Minute)) {
		t.Fatalf("retry at = %s, want %s", retry, now.Add(15*time.Minute))
	}

	now = now.Add(14 * time.Minute)
	s.runDue(context.Background())
	if runs != 1 {
		t.Fatalf("retried too early: %d", runs)
	}
	now = now.Add(time.Minute)
	s.runDue(context.Background())
	if runs != 2 {
		t.Fatalf("did not retry at deadline: %d", runs)
	}
	rec = s.record("workbuddy")
	if rec.Status != providers.CheckinStatusClaimed || rec.Attempts != 2 || rec.NextRetryAt != "" {
		t.Fatalf("recovered record = %+v", rec)
	}
}

func TestServicePendingUsesShortRetryAndFailureDoesNotBlockOtherProvider(t *testing.T) {
	now := testTime(2026, time.December, 25, 9, 0)
	aRuns, bRuns := 0, 0
	targets := []Target{
		{
			Provider: "workbuddy-ai",
			Enabled:  true,
			At:       "09:00",
			Run: func(context.Context) (providers.CheckinResult, error) {
				bRuns++
				return providers.CheckinResult{Status: providers.CheckinStatusPending}, nil
			},
		},
		{
			Provider: "workbuddy",
			Enabled:  true,
			At:       "09:00",
			Run: func(context.Context) (providers.CheckinResult, error) {
				aRuns++
				return providers.CheckinResult{}, errors.New("boom")
			},
		},
	}
	s := quietService(func() []Target { return targets }, "", &now)
	s.runDue(context.Background())
	if aRuns != 1 || bRuns != 1 {
		t.Fatalf("runs a=%d b=%d, want both 1", aRuns, bRuns)
	}
	pending := s.record("workbuddy-ai")
	if pending.Status != providers.CheckinStatusPending || !nextRetryAt(pending).Equal(now.Add(5*time.Minute)) {
		t.Fatalf("pending record = %+v", pending)
	}
	failed := s.record("workbuddy")
	if failed.Status != "failed" || failed.Error != "boom" {
		t.Fatalf("failed record = %+v", failed)
	}
	now = now.Add(5 * time.Minute)
	s.runDue(context.Background())
	if bRuns != 2 {
		t.Fatalf("pending target did not retry at 5m: %d", bRuns)
	}
}

func TestServiceTreatsUnknownSuccessStatusAsFailure(t *testing.T) {
	now := testTime(2026, time.December, 25, 9, 0)
	target := Target{
		Provider: "workbuddy",
		Enabled:  true,
		At:       "09:00",
		Run: func(context.Context) (providers.CheckinResult, error) {
			return providers.CheckinResult{Status: "ok"}, nil
		},
	}
	s := quietService(func() []Target { return []Target{target} }, "", &now)
	s.runDue(context.Background())
	if rec := s.record("workbuddy"); rec.Status != "failed" || rec.Error == "" {
		t.Fatalf("unknown status record = %+v", rec)
	}
}

func TestServiceDayUsesBeijingCalendarDay(t *testing.T) {
	utc := time.Date(2026, time.December, 25, 16, 30, 0, 0, time.UTC)
	if got := Day(utc); got != "2026-12-26" {
		t.Fatalf("Beijing day = %q, want 2026-12-26", got)
	}
}

func TestServiceRunOnceBypassesScheduleAndReturnsResult(t *testing.T) {
	now := testTime(2026, time.December, 25, 8, 0)
	runs := 0
	target := Target{
		Provider: "workbuddy",
		Enabled:  false,
		At:       "09:00",
		Run: func(context.Context) (providers.CheckinResult, error) {
			runs++
			return providers.CheckinResult{Status: providers.CheckinStatusClaimed, Credit: 100, StreakDays: 3}, nil
		},
	}
	s := quietService(func() []Target { return []Target{target} }, "", &now)
	rec, err := s.RunOnce(context.Background(), "workbuddy")
	if err != nil {
		t.Fatal(err)
	}
	if runs != 1 || rec.Status != providers.CheckinStatusClaimed || rec.Credit != 100 || rec.StreakDays != 3 {
		t.Fatalf("RunOnce runs=%d rec=%+v", runs, rec)
	}
	if _, err := s.RunOnce(context.Background(), "missing"); err == nil {
		t.Fatal("RunOnce must reject unknown provider")
	}
}

func TestServiceRunOnceSkipsTerminalSameDayRecord(t *testing.T) {
	now := testTime(2026, time.December, 29, 8, 0)
	runs := 0
	target := Target{
		Provider: "workbuddy",
		Enabled:  false,
		At:       "09:00",
		Run: func(context.Context) (providers.CheckinResult, error) {
			runs++
			return providers.CheckinResult{Status: providers.CheckinStatusAlready}, nil
		},
	}
	s := quietService(func() []Target { return []Target{target} }, "", &now)
	rec, err := s.RunOnce(context.Background(), "workbuddy")
	if err != nil {
		t.Fatal(err)
	}
	// 用测试时钟判断：CanRunToday 取真实当前日期，写死日期的用例会随运行日失效。
	if rec.Status != providers.CheckinStatusAlready || runs != 1 || canRunToday(rec, now) {
		t.Fatalf("first RunOnce = %+v, runs=%d", rec, runs)
	}
	rec, err = s.RunOnce(context.Background(), "workbuddy")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != providers.CheckinStatusAlready || runs != 1 {
		t.Fatalf("repeat RunOnce = %+v, runs=%d", rec, runs)
	}
	now = testTime(2026, time.December, 30, 8, 0)
	if !canRunToday(rec, now) {
		t.Fatal("next day record should allow running")
	}
}

func TestServiceDeleteClearsRecordAndState(t *testing.T) {
	now := testTime(2026, time.December, 25, 9, 0)
	statePath := filepath.Join(t.TempDir(), "checkin-state.json")
	s := quietService(func() []Target { return nil }, statePath, &now)
	runs := 0
	s.runTarget(context.Background(), claimedTarget("workbuddy", &runs), Day(now), Record{})
	if _, ok := s.Lookup("workbuddy"); !ok {
		t.Fatal("claimed record missing")
	}
	if err := s.Delete("workbuddy"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Lookup("workbuddy"); ok {
		t.Fatal("deleted record still in memory")
	}
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "workbuddy") {
		t.Fatalf("deleted record still persisted: %s", raw)
	}
}
