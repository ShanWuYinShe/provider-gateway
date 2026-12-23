package main

import "testing"

func TestShowWindowAlwaysShows(t *testing.T) {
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
		t.Fatal("first click must show the window")
	}
	controller.showWindow()
	if !windowVisible.ok {
		t.Fatal("subsequent click must keep the window visible")
	}
}
