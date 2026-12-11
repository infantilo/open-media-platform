package launcher

import (
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

type timeoutBus struct{ err error }

func (b timeoutBus) RequestBytes(string, []byte, time.Duration) ([]byte, error) { return nil, b.err }

// Antwortet der Agent nicht rechtzeitig, bleibt die Instanz geführt; ein sicherer Fehlschlag nicht.
func TestRemoteStartTimeoutKeepsInstance(t *testing.T) {
	l := newWithStore(sleepyCatalog(), "http://registry", "nats://nats", newFakeInstanceStore(), nil, timeoutBus{err: nats.ErrNoResponders}, nil)
	if _, err := l.startRemote("omp-source", "", "h1", "", nil, ""); err == nil || len(l.instances) != 0 {
		t.Fatalf("ohne Empfänger: err=%v instances=%d", err, len(l.instances))
	}
	l.nc = timeoutBus{err: nats.ErrTimeout}
	inst, err := l.startRemote("omp-source", "", "h1", "", nil, "")
	if err != nil || len(l.instances) != 1 {
		t.Fatalf("Zeitüberschreitung: %v", err)
	}
	for i := 0; i < 2*remoteMissingThreshold; i++ {
		if lost := l.ReconcileRemote("h1", nil); len(lost) != 0 {
			t.Fatalf("in der Frist als verloren gemeldet: %v", lost)
		}
	}
	l.ReconcileRemote("h1", []string{inst.ID})
	if len(l.unconfirmed) != 0 {
		t.Fatal("nach der Meldung des Agents noch unbestätigt")
	}
}
