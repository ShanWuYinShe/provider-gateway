package monitor

import (
	"strings"
	"testing"
	"time"
)

func TestStoreKeepsBoundedRecentHistoryAndProviderTotals(t *testing.T) {
	store := New(3)
	base := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	clients := []string{"Codex", "Claude Code", "Codex", "Claude Code", "Codex"}
	statuses := []int{200, 200, 500, 200, 200}
	for i := range clients {
		store.Record(Event{
			StartedAt:     base.Add(time.Duration(i) * time.Second),
			Provider:      "deepseek",
			Model:         "deepseek/deepseek-flash",
			Client:        clients[i],
			Protocol:      "openai",
			Status:        statuses[i],
			Duration:      time.Duration(i+1) * 10 * time.Millisecond,
			InputTokens:   10,
			OutputTokens:  5,
			CachedTokens:  5,
			CacheReported: i < 2,
		})
	}

	snap := store.Snapshot()
	if snap.TotalRequests != 5 || len(snap.Recent) != 3 {
		t.Fatalf("snapshot totals/recent = %d/%d, want 5/3", snap.TotalRequests, len(snap.Recent))
	}
	if snap.Recent[0].ID != 5 || snap.Recent[1].ID != 4 || snap.Recent[2].ID != 3 {
		t.Fatalf("recent ids = %v", []uint64{snap.Recent[0].ID, snap.Recent[1].ID, snap.Recent[2].ID})
	}
	if len(snap.Providers) != 1 {
		t.Fatalf("providers = %+v", snap.Providers)
	}
	p := snap.Providers[0]
	if p.Requests != 5 || p.Successful != 4 || p.Errors != 1 || p.SuccessRate != 80 {
		t.Fatalf("provider counters = %+v", p)
	}
	if p.InputTokens != 50 || p.OutputTokens != 25 || p.CachedTokens != 25 {
		t.Fatalf("provider tokens = %+v", p)
	}
	if p.CacheHitRate == nil || *p.CacheHitRate != 50 {
		t.Fatalf("provider cache hit rate = %v", p.CacheHitRate)
	}
	if len(snap.Clients) != 2 || snap.Clients[0].Client != "Codex" || snap.Clients[0].Requests != 2 {
		t.Fatalf("clients = %+v", snap.Clients)
	}
}

func TestStoreTruncatesSensitiveFreeTextFields(t *testing.T) {
	store := New(DefaultRecentLimit)
	store.Record(Event{
		StartedAt: time.Now(),
		Provider:  "provider",
		Client:    strings.Repeat("x", maxFieldRunes+20),
		Status:    502,
		Error:     strings.Repeat("x", maxErrorRunes+20),
	})
	snap := store.Snapshot()
	if got := len([]rune(snap.Recent[0].Client)); got > maxFieldRunes+1 {
		t.Fatalf("client length = %d", got)
	}
	if got := len([]rune(snap.Recent[0].Error)); got > maxErrorRunes+1 {
		t.Fatalf("error length = %d", got)
	}
}
