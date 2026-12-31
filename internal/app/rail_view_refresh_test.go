package app

import "testing"

func TestRailActionsKeepOneRefreshTimer(t *testing.T) {
	v := &railView{}
	if v.nextRefresh() == nil {
		t.Fatal("The first listing did not schedule a refresh.")
	}
	for range 10 {
		if v.nextRefresh() != nil {
			t.Fatal("Another listing scheduled a second refresh.")
		}
	}
	if _, cmd := v.Update(railViewTick{}); cmd == nil {
		t.Fatal("The timer did not request a listing.")
	}
	if v.nextRefresh() == nil {
		t.Fatal("The next listing did not schedule a refresh.")
	}
}
