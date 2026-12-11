package telemetry

// CPUMeter mittelt die CPU-Auslastung über den ganzen Abstand zwischen zwei Aufrufen. Take misst nur 200 ms — bei einer
// Meldung alle 5 s sieht das Placement damit 4 % der Zeit und hält je nach Zufall eine Lastspitze oder -lücke für den Zustand.
type CPUMeter struct {
	prev cpuTimes
	has  bool
}

// Percent liefert die mittlere Auslastung seit dem letzten Aufruf; beim ersten Aufruf (und bei Lesefehlern) fallback.
func (m *CPUMeter) Percent(fallback float64) float64 {
	cur, err := readCPUTimes()
	if err != nil {
		m.has = false
		return fallback
	}
	prev, had := m.prev, m.has
	m.prev, m.has = cur, true
	if !had {
		return fallback
	}
	if v, ok := busyPercent(prev, cur); ok {
		return v
	}
	return fallback
}

func busyPercent(a, b cpuTimes) (float64, bool) {
	if b.total <= a.total {
		return 0, false
	}
	idle := float64(b.idle) - float64(a.idle)
	return min(max((1-idle/float64(b.total-a.total))*100, 0), 100), true
}
