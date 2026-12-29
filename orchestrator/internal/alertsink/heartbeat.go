package alertsink

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

// Heartbeat meldet sich regelmäßig bei einem System außerhalb der Anlage (Kap. 148): bleibt die Meldung aus, ist der
// Orchestrator ausgefallen — das kann er selbst nicht alarmieren. url leer: aus.
func Heartbeat(ctx context.Context, url string, every time.Duration) {
	if url == "" || every <= 0 {
		return
	}
	s := &Sink{URL: url, Client: &http.Client{Timeout: 10 * time.Second}}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		body, _ := json.Marshal(map[string]string{"kind": "heartbeat", "source": "OpenMediaPlatform", "time": time.Now().UTC().Format(time.RFC3339)})
		if err := s.post(ctx, body); err != nil && ctx.Err() == nil {
			slog.Warn("alertsink: Lebensmeldung nicht zugestellt", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
