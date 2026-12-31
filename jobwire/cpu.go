package jobwire

import (
	"os"
	"strconv"
	"strings"
)

// GroupCPUSeconds summiert die bisher verbrauchte CPU-Zeit aller Prozesse einer Prozessgruppe (samt beendeter Kinder)
// aus /proc. 0, wenn nichts lesbar ist (kein Linux, Prozesse schon weg).
func GroupCPUSeconds(pgid int) float64 {
	const ticksPerSecond = 100 // USER_HZ, unter Linux fest
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	var ticks uint64
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		// Feld 2 (Name) darf Leerzeichen und Klammern enthalten: erst nach der letzten ")" zählen.
		s := string(b)
		f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
		if len(f) < 15 {
			continue
		}
		if g, err := strconv.Atoi(f[2]); err != nil || g != pgid {
			continue
		}
		for _, i := range []int{11, 12, 13, 14} { // utime, stime, cutime, cstime
			v, _ := strconv.ParseUint(f[i], 10, 64)
			ticks += v
		}
	}
	return float64(ticks) / ticksPerSecond
}
