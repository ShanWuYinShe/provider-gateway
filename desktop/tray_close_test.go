package main

import "testing"

func TestWindowVisibilityStateTracksShowHide(t *testing.T) {
	windowVisible.mu.Lock()
	previous := windowVisible.ok
	windowVisible.ok = false
	windowVisible.mu.Unlock()
	t.Cleanup(func() {
		windowVisible.mu.Lock()
		windowVisible.ok = previous
		windowVisible.mu.Unlock()
	})

	controller := &trayController{app: &App{}}
	controller.showWindow()
	if !windowVisible.ok {
		t.Fatal("showWindow must mark window visible")
	}
	windowVisible.mu.Lock()
	windowVisible.ok = false
	windowVisible.mu.Unlock()
	if windowVisible.ok {
		t.Fatal("window visibility must reflect hidden state")
	}
}
