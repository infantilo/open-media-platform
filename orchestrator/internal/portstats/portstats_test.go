package portstats

import (
	"fmt"
	"testing"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/sse"
)

func TestIncreaseWindowRestartAndExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	tr := NewTracker()
	tr.now = func() time.Time { return now }
	send := func(units, missed int) {
		tr.Observe(sse.Event{Type: "omp.health.n", Data: []byte(fmt.Sprintf(`{"ports":[{"dir":"in","flow":"f","units":%d,"missed":%d}]}`, units, missed))})
	}
	lost := func() uint64 { n, _ := tr.Lost("n", "in", "f"); return n }
	losing := func() bool { _, now := tr.Lost("n", "in", "f"); return now }
	send(100, 7) // Stand seit Start zählt nicht
	if lost() != 0 {
		t.Fatal(lost())
	}
	now = now.Add(5 * time.Second)
	send(200, 57)
	if lost() != 50 || !losing() {
		t.Fatal(lost())
	}
	now = now.Add(20 * time.Second)
	send(200, 57) // nichts Neues: Summe bleibt, Verlust dauert nicht an
	if lost() != 50 || losing() {
		t.Fatal(lost(), losing())
	}
	send(10, 3) // Neustart: neu ansetzen
	send(20, 4)
	if lost() != 51 {
		t.Fatal(lost())
	}
	now = now.Add(2 * time.Minute)
	send(30, 4)
	if lost() != 0 {
		t.Fatal(lost())
	}
	now = now.Add(time.Minute)
	if len(tr.All()) != 0 {
		t.Fatal("verfallen")
	}
}

func TestOverloadNeedsTwoReportsInARow(t *testing.T) {
	tr := NewTracker()
	send := func(p99 int) {
		tr.Observe(sse.Event{Type: "omp.health.n", Data: []byte(fmt.Sprintf(`{"work":[{"name":"render","budgetMs":40,"wallP99":%d}]}`, p99))})
	}
	send(60)
	if len(tr.Overloaded("n")) != 0 {
		t.Fatal("einmal reicht nicht")
	}
	send(61)
	if len(tr.Overloaded("n")) != 1 {
		t.Fatal("zweimal in Folge")
	}
	send(20)
	if len(tr.Overloaded("n")) != 0 {
		t.Fatal("wieder im Budget")
	}
}
