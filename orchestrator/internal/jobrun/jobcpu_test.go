package jobrun

import (
	"strings"
	"testing"
)

func TestJobCores(t *testing.T) {
	for args, want := range map[string]float64{
		"-i a -c copy b":                 0.25,
		"-i a -c:v libx264 -c:a copy b":  2,
		"-i a -threads 6 -c:v libx264 b": 6,
		"-i a b":                         2,
	} {
		if got := jobCores(strings.Fields(args)); got != want {
			t.Errorf("%q: %v", args, got)
		}
	}
}
