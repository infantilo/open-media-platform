package jobrun

import (
	"strconv"
	"strings"
	"time"
)

// jobSettle: erst eine Messung, die so lange nach dem Start liegt, enthält den Job.
const jobSettle = 5 * time.Second

// jobCores schätzt den Kernbedarf eines gerade gestarteten Jobs aus seinen Argumenten: die Vorgabe -threads, bei reinem
// Umpacken (alle Codecs „copy“) fast nichts, sonst zwei Kerne (ffmpeg rechnet beim Umkodieren mehrfädig).
func jobCores(args []string) float64 {
	copies, encodes := 0, 0
	for i := 0; i+1 < len(args); i++ {
		a, next := args[i], args[i+1]
		switch {
		case a == "-threads":
			if n, err := strconv.Atoi(next); err == nil && n > 0 {
				return float64(n)
			}
		case a == "-c" || a == "-codec" || a == "-vcodec" || a == "-acodec" || strings.HasPrefix(a, "-c:") || strings.HasPrefix(a, "-codec:"):
			if next == "copy" {
				copies++
			} else {
				encodes++
			}
		}
	}
	if copies > 0 && encodes == 0 {
		return 0.25
	}
	return 2
}

// jobCPUPercent ist der Bedarf in Prozent des ganzen Hosts mit cores Kernen.
func jobCPUPercent(spec Spec, cores float64) float64 {
	if cores <= 0 {
		cores = 4
	}
	return 100 * min(jobCores(spec.Args), cores) / cores
}
