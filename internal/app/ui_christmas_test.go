package app

import (
	"testing"
	"time"
)

func TestChristmasThemeAutoExpiryAndOverride(t *testing.T) {
	var s settings
	before := time.Date(2026, time.December, 25, 20, 0, 0, 0, time.Local)
	lastSec := time.Date(2027, time.January, 3, 23, 59, 59, 0, time.Local)
	after := time.Date(2027, time.January, 4, 0, 0, 0, 0, time.Local)

	if !s.christmasEnabled(before) {
		t.Fatal("expected Christmas theme ON on Dec 25, 2026")
	}
	if !s.christmasEnabled(lastSec) {
		t.Fatal("expected Christmas theme ON through Jan 3, 2027 23:59:59")
	}
	if s.christmasEnabled(after) {
		t.Fatal("expected Christmas theme OFF starting Jan 4, 2027 00:00:00")
	}

	off := false
	s.ChristmasTheme = &off
	if s.christmasEnabled(before) {
		t.Fatal("manual OFF should override default active window")
	}
	on := true
	s.ChristmasTheme = &on
	if !s.christmasEnabled(after) {
		t.Fatal("manual ON should override expiry date")
	}
}
