package audit

import "log/slog"

// maxBatch: höchstens so viele Einträge pro INSERT.
const maxBatch = 200

type logJob struct {
	username, method, path, nodeID string
	status                         int
	via                            string
}

// AsyncLogger entkoppelt Store.Log vom Request-Pfad: Einträge laufen über eine
// gepufferte Warteschlange und einen einzelnen Schreib-Goroutine (Reihenfolge
// bleibt erhalten). Ist die Warteschlange voll, wird der Eintrag verworfen und
// geloggt, statt Requests an einer langsamen DB zu blockieren.
type AsyncLogger struct {
	store *Store
	jobs  chan logJob
}

// NewAsyncLogger startet den Schreib-Goroutine (läuft bis Prozessende).
func NewAsyncLogger(store *Store, buffer int) *AsyncLogger {
	a := &AsyncLogger{store: store, jobs: make(chan logJob, buffer)}
	go func() {
		batch := make([]logJob, 0, maxBatch)
		for j := range a.jobs {
			batch = append(batch[:0], j)
		drain:
			for len(batch) < maxBatch {
				select {
				case n := <-a.jobs:
					batch = append(batch, n)
				default:
					break drain
				}
			}
			a.store.logBatch(batch)
		}
	}()
	return a
}

// Log erfüllt httpapi.AuditLogger.
func (a *AsyncLogger) Log(username, method, path, nodeID string, status int) {
	select {
	case a.jobs <- logJob{username: username, method: method, path: path, nodeID: nodeID, status: status}:
	default:
		slog.Warn("audit log queue full, entry dropped", "username", username, "method", method, "path", path)
	}
}

// LogVia wie Log, mit dem Zugang, über den die Anfrage kam (KI-Zugang, Kap. 119).
func (a *AsyncLogger) LogVia(username, method, path, nodeID string, status int, via string) {
	select {
	case a.jobs <- logJob{username: username, method: method, path: path, nodeID: nodeID, status: status, via: via}:
	default:
		slog.Warn("audit log queue full, entry dropped", "username", username, "method", method, "path", path, "via", via)
	}
}
