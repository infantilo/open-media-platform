package netstat

import (
	"testing"
	"time"
)

func TestServiceAlarm(t *testing.T) {
	var a ServiceAlarm
	t0 := time.Unix(1000, 0)
	read := func(at time.Duration, fresh bool, s *PTPService) []ServiceEdge {
		return a.Evaluate(t0.Add(at), []ServiceReading{{HostID: "h", Host: "H", Fresh: fresh, Service: s}})
	}
	bad, good := &PTPService{Error: "no-answer"}, &PTPService{Synced: true}
	if len(read(0, true, bad)) != 0 || len(read(ServiceHold-time.Second, true, bad)) != 0 {
		t.Fatal("vor der Haltezeit")
	}
	if e := read(ServiceHold, true, bad); len(e) != 1 || !e[0].Raised || e[0].Error != "no-answer" {
		t.Fatalf("auslösen: %+v", e)
	}
	if len(read(2*ServiceHold, true, bad)) != 0 || len(read(3*ServiceHold, false, nil)) != 0 {
		t.Fatal("nur einmal; stiller Host ändert nichts")
	}
	if e := read(4*ServiceHold, true, good); len(e) != 1 || e[0].Raised {
		t.Fatalf("Ende: %+v", e)
	}
	// kurzer Ausfall ohne Alarm; Abschalten der Abfrage beendet einen offenen Alarm
	read(5*ServiceHold, true, bad)
	if len(read(5*ServiceHold+time.Second, true, good)) != 0 {
		t.Fatal("kurzer Ausfall")
	}
	read(6*ServiceHold, true, bad)
	read(7*ServiceHold, true, bad)
	if e := read(8*ServiceHold, true, nil); len(e) != 1 || e[0].Raised {
		t.Fatalf("abgeschaltet: %+v", e)
	}
}
