package logbus

import (
	"context"
	"testing"
	"time"
)

func TestRetryDelayGrowsAndIsCapped(t *testing.T) {
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
	for i, w := range want {
		if got := retryDelay(i + 1); got != w {
			t.Fatalf("Fehler %d: %v, will %v", i+1, got, w)
		}
	}
	if retryDelay(0) != time.Second || retryDelay(1000) != 30*time.Second {
		t.Fatal("Ränder")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if sleep(ctx, time.Hour) {
		t.Fatal("abgebrochen")
	}
}
