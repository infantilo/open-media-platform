package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func testSet(t *testing.T) (*cameraSet, string, *atomic.Int64) {
	data, err := os.ReadFile("testdata/sample.jpg")
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	det, err := NewDetector(5)
	if err != nil {
		t.Fatal(err)
	}
	s := newCameraSet(context.Background(), nil, det, "v1", 50*time.Millisecond)
	t.Cleanup(s.stopAll)
	return s, srv.URL, &hits
}

func (s *cameraSet) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, o := range s.owners {
		n += len(o.running)
	}
	return n
}

func msg(owner, vision, active, url string) []byte {
	return []byte(`{"owner":"` + owner + `","vision":"` + vision + `","active":` + active + `,"cameras":[{"id":"cam-1","name":"K","url":"` + url + `"}]}`)
}

// Zwei Studios nennen ihre Kamera beide „cam-1“: früher warfen sie sich gegenseitig alle 5 s hinaus.
func TestOwnersDoNotReplaceEachOther(t *testing.T) {
	s, url, _ := testSet(t)
	s.onConfig(msg("a", "", "true", url+"/a"))
	s.onConfig(msg("b", "v1", "true", url+"/b"))
	first := s.owners["a"].running["cam-1"]
	s.onConfig(msg("a", "", "true", url+"/a"))
	if s.count() != 2 || s.owners["a"].running["cam-1"] != first {
		t.Fatalf("%d Kameras", s.count())
	}
	s.onConfig(msg("b", "v2", "true", url+"/b")) // eine andere Gesichtserkennung ist jetzt zuständig
	if s.count() != 1 {
		t.Fatalf("%d Kameras nach Abgabe", s.count())
	}
}

func TestSilentOwnerExpires(t *testing.T) {
	s, url, _ := testSet(t)
	s.apply("", []camConfig{{ID: "fest", URL: url}}, true, true)
	s.onConfig(msg("a", "", "true", url))
	s.expire(time.Now().Add(10 * time.Second))
	if s.count() != 2 {
		t.Fatal("zu früh beendet")
	}
	s.expire(time.Now().Add(time.Minute))
	if s.count() != 1 || s.owners[""] == nil {
		t.Fatalf("%d Kameras", s.count())
	}
}

func TestIdleRunsSlower(t *testing.T) {
	s, url, hits := testSet(t)
	s.onConfig(msg("a", "", "false", url))
	time.Sleep(700 * time.Millisecond)
	if n := hits.Load(); n > 1 {
		t.Fatalf("Ruhetakt: %d Abrufe in 0,7 s", n)
	}
	s.onConfig(msg("a", "", "true", url))
	time.Sleep(1100 * time.Millisecond)
	if n := hits.Load(); n < 5 {
		t.Fatalf("voller Takt: %d Abrufe", n)
	}
}
