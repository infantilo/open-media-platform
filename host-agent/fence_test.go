package main

import (
	"testing"
	"time"
)

func TestFenceAfterFromEnv(t *testing.T) {
	cases := map[string]time.Duration{"": 30 * time.Second, "0": 0, "off": 0, "10s": 30 * time.Second, "unsinn": 30 * time.Second, "30s": 30 * time.Second, "2m": 2 * time.Minute}
	for in, want := range cases {
		if got := fenceAfterFromEnv(in); got != want {
			t.Errorf("fenceAfterFromEnv(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestFencerSparesHostsWhenTheBusItselfIsDown(t *testing.T) {
	start := time.Unix(1000, 0)
	down := false
	f := &fencer{after: 30 * time.Second, busDown: func() bool { return down }}
	at := func(s int) bool { return f.check(start.Add(time.Duration(s)*time.Second), false) }
	if at(0) || at(29) {
		t.Fatal("too early")
	}
	if !at(30) {
		t.Fatal("isolated host must fence after 30s")
	}
	f.lostSince = time.Time{}
	down = true
	if at(100) || at(125) || at(200) {
		t.Fatal("bus outage must not stop the host")
	}
	down = false
	if at(205) {
		t.Fatal("needs time to reconnect after the bus returns")
	}
	if !at(211) {
		t.Fatal("still not connected although the bus is back: fence")
	}
	if f.check(start.Add(300*time.Second), true) || !f.lostSince.IsZero() {
		t.Fatal("reconnect resets")
	}
}
