package placement

import (
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
)

// Zwei Starts nacheinander verteilen sich, obwohl die Telemetrie den ersten noch nicht zeigt.
func TestReservationSpreadsConsecutiveStarts(t *testing.T) {
	p := fakeProfiles{{"big", "h1"}: {CPUAvg: 50}, {"big", "h2"}: {CPUAvg: 50}}
	e := groupEngine(fakeMetrics{"h1": {CPUPercent: 10}, "h2": {CPUPercent: 20}}, p, "h1", "h2")
	req := PlacementRequest{NodeType: "big"}
	if got := e.SelectHost(req, emptyOcc()).HostID; got != "h1" {
		t.Fatalf("erster Start: %q", got)
	}
	e.Reserve("h1", "big", "i1")
	if got := e.SelectHost(req, emptyOcc()).HostID; got != "h2" {
		t.Fatalf("zweiter Start: %q", got)
	}
	e.Release("i1")
	if got := e.SelectHost(req, emptyOcc()).HostID; got != "h1" {
		t.Fatalf("nach Aufheben: %q", got)
	}

	// Erscheint die Instanz nach der Anlaufzeit in der Messung, zählt sie nicht doppelt; alte Vormerkungen verfallen.
	e.Reserve("h1", "big", "i2")
	seen := hosts.Metrics{Instances: []hosts.InstanceMetrics{{InstanceID: "i2"}}}
	if e.reservedLoad("h1", seen).CPUAvg != 50 {
		t.Fatal("während der Anlaufzeit zählt die Vormerkung")
	}
	e.reservations["i2"] = reservation{hostID: "h1", nodeType: "big", at: time.Now().Add(-reservationSettle)}
	if e.reservedLoad("h1", seen).CPUAvg != 0 || len(e.reservations) != 0 {
		t.Fatal("gemessene Instanz doppelt gezählt")
	}
	e.reservations["i3"] = reservation{hostID: "h1", nodeType: "big", at: time.Now().Add(-reservationTTL)}
	if e.reservedLoad("h1", hosts.Metrics{}).CPUAvg != 0 {
		t.Fatal("alte Vormerkung nicht verfallen")
	}
}

// Geplant wird mit dem 95. Perzentil, wenn es über dem Mittel liegt.
func TestProfilePlanningValueUsesP95(t *testing.T) {
	e := groupEngine(fakeMetrics{}, fakeProfiles{{"t", "h1"}: {CPUAvg: 20, CPUP95: 60}}, "h1")
	if got := e.ProjectedLoad("t", "h1").CPUAvg; got != 60 {
		t.Fatalf("%v", got)
	}
}
