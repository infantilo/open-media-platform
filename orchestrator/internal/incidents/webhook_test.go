package incidents

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWebhookSignsAndSendsEachChangeOnce(t *testing.T) {
	if NewWebhook("http://x", "") != nil || NewWebhook("", "s") != nil {
		t.Fatal("ohne Geheimnis oder Adresse aus")
	}
	ok := false
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ok = r.Header.Get("X-OMP-Signature") == Sign("geheim", r.Header.Get("X-OMP-Timestamp"), body)
	}))
	defer srv.Close()
	w := NewWebhook(srv.URL, "geheim")
	open := Incident{ID: 1, State: Open}
	m := w.Due([]Incident{open, {ID: 2, State: Recovering}})
	if len(m) != 1 || m[0].Event != "opened" || len(w.Due([]Incident{open})) != 0 {
		t.Fatal(m)
	}
	w.Send(context.Background(), m[0])
	if !ok {
		t.Fatal("Signatur")
	}
	open.State = Closed
	if m := w.Due([]Incident{open}); len(m) != 1 || m[0].Event != "closed" {
		t.Fatal(m)
	}
}
