package telemetry

import "testing"

func TestBusyPercent(t *testing.T) {
	if v, ok := busyPercent(cpuTimes{idle: 100, total: 200}, cpuTimes{idle: 175, total: 300}); !ok || v != 25 {
		t.Fatalf("%v %v", v, ok)
	}
	if _, ok := busyPercent(cpuTimes{total: 200}, cpuTimes{total: 200}); ok {
		t.Fatal("ohne Fortschritt kein Wert")
	}
}
