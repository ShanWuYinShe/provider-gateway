package main

import "testing"

func TestTrayDoubleClickTracker(t *testing.T) {
	var tracker trayDoubleClickTracker
	if tracker.registerLeftClick() {
		t.Fatal("first click must not count as double click")
	}
	if !tracker.registerLeftClick() {
		t.Fatal("second quick click must toggle window")
	}
	if tracker.registerLeftClick() {
		t.Fatal("click after a double click must reset the tracker")
	}
}
