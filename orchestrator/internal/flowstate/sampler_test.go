package flowstate

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const testID = "11111111-2222-4333-8444-555555555555"

type fake struct {
	dir  string
	lock *os.File
}

// newFake baut einen Bild-Flow mit 5 Ringplätzen, 25 Bildern/s; `access` ohne Leserecht: wer die Datei öffnet, scheitert.
func newFake(t *testing.T) (*fake, string) {
	t.Helper()
	// Wie die echten Flows im tmpfs: nur dort passt die Gerätenummer in /proc/locks sicher zur Datei.
	root, err := os.MkdirTemp("/dev/shm", "omp-flowstate-test-")
	if err != nil {
		t.Skip("kein /dev/shm")
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	f := &fake{dir: filepath.Join(root, testID+".mxl-flow")}
	if err := os.MkdirAll(filepath.Join(f.dir, "grains"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.head(t, headVersion, 0)
	if err := os.WriteFile(filepath.Join(f.dir, "access"), nil, 0o000); err != nil {
		t.Fatal(err)
	}
	fd, err := os.Open(filepath.Join(f.dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(fd.Fd()), syscall.LOCK_SH); err != nil {
		t.Fatal(err)
	}
	f.lock = fd
	t.Cleanup(func() { fd.Close() })
	return f, root
}

func (f *fake) head(t *testing.T, version uint32, index uint64) {
	t.Helper()
	b := make([]byte, 2048)
	le := binary.LittleEndian
	le.PutUint32(b[0:], version)
	le.PutUint32(b[4:], headSize)
	id, _ := hex.DecodeString(strings.ReplaceAll(testID, "-", ""))
	copy(b[8:], id)
	le.PutUint32(b[24:], FormatVideo)
	le.PutUint64(b[32:], 25)
	le.PutUint64(b[40:], 1)
	le.PutUint32(b[152:], 5)
	le.PutUint64(b[200:], index)
	// In die vorhandene Datei schreiben: die Sperre hängt an der Inode.
	w, err := os.OpenFile(filepath.Join(f.dir, "data"), os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
}

// read setzt den Zeitpunkt des letzten Lesens.
func (f *fake) read(t *testing.T, v uint64) {
	t.Helper()
	w, err := os.OpenFile(filepath.Join(f.dir, "data"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.WriteAt(binary.LittleEndian.AppendUint64(nil, v), 216); err != nil {
		t.Fatal(err)
	}
}

// ring schreibt die 5 jüngsten Plätze bis index; nur jeder `every`-te Index ist gültig.
func (f *fake) ring(t *testing.T, index, every uint64) {
	t.Helper()
	for k := uint64(0); k < 5; k++ {
		i := index - k
		b := make([]byte, grainHeadBytes)
		le := binary.LittleEndian
		le.PutUint32(b[0:], 1)
		le.PutUint64(b[8:], i)
		if i%every != 0 {
			le.PutUint32(b[16:], grainInvalid)
		}
		le.PutUint16(b[24:], 10)
		le.PutUint16(b[26:], 10)
		if err := os.WriteFile(filepath.Join(f.dir, "grains", fmt.Sprintf("data.%d", i%5)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type clock struct{ at time.Time }

func setup(t *testing.T) (*fake, *clock, *Sampler) {
	f, root := newFake(t)
	c := &clock{at: time.Unix(1000, 0)}
	return f, c, &Sampler{Domains: func(context.Context) map[string]string { return map[string]string{"default": root} }, Now: func() time.Time { return c.at }}
}

// step tastet n-mal ab; vor jeder Abtastung läuft die Uhr 2 s und feed schreibt.
func step(s *Sampler, c *clock, n int, feed func()) Media {
	for range n {
		c.at = c.at.Add(Interval)
		if feed != nil {
			feed()
		}
		s.Sample(context.Background())
	}
	m, _ := s.Media(testID)
	return m
}

func TestStates(t *testing.T) {
	f, c, s := setup(t)
	if m := step(s, c, 1, nil); m.State != Waiting {
		t.Fatalf("leer: %v", m.State)
	}
	index := uint64(100)
	run := func(every uint64) func() {
		return func() { index += 50; f.head(t, headVersion, index); f.read(t, index); f.ring(t, index, every) }
	}
	if m := step(s, c, 4, run(1)); m.State != Flowing || m.Rate == nil || m.Rate.Effective != 25 {
		t.Fatalf("läuft: %+v %+v", m, m.Rate)
	}
	if m := step(s, c, 5, run(5)); m.State != Degraded || m.Reason != ReasonRateLow || m.Rate.Effective != 5 {
		t.Fatalf("jedes fünfte: %+v %+v", m, m.Rate)
	}
	if m := step(s, c, 2, nil); m.State != Degraded {
		t.Fatalf("4 s ohne Bild sind noch kein Stillstand: %v", m.State)
	}
	if m := step(s, c, 1, nil); m.State != Stalled {
		t.Fatalf("steht: %v", m.State)
	}
	if m := step(s, c, 2, run(1)); m.State != Stalled {
		t.Fatalf("Besserung zu früh: %v", m.State)
	}
	if m := step(s, c, 1, run(1)); m.State != Flowing {
		t.Fatalf("läuft wieder: %v", m.State)
	}
	// Wenige Bilder und niemand liest: absichtlich gedrosselt, kein Verlust.
	idle := func() { index += 50; f.head(t, headVersion, index); f.ring(t, index, 5) }
	if m := step(s, c, 8, idle); m.State != Idle || m.Reason != ReasonNoReader {
		t.Fatalf("ohne Leser: %+v", m)
	}
	f.lock.Close()
	if m := step(s, c, 2, nil); m.State != NoWriter {
		t.Fatalf("ohne Schreiber: %v", m.State)
	}
}

func TestUnknownLayoutIsNotGuessed(t *testing.T) {
	f, c, s := setup(t)
	f.head(t, 2, 7)
	if m := step(s, c, 1, nil); m.State != Unmeasured || m.Reason != ReasonLayout {
		t.Fatalf("%+v", m)
	}
	if _, ok := s.Media("unbekannt"); ok {
		t.Fatal("unbekannter Flow")
	}
}

func TestRemoteProbesAreEvaluatedLikeLocalOnes(t *testing.T) {
	now := time.Unix(1000, 0)
	index := uint64(100)
	s := &Sampler{Domains: func(context.Context) map[string]string { return nil }, Now: func() time.Time { return now }, Proc: t.TempDir()}
	s.Remote = func() []Probe {
		return []Probe{{ID: "r", Domain: "default@h1", Writer: true, Head: Head{Format: FormatAudio, RateNum: 48000, RateDen: 1, Index: index}}}
	}
	for range 3 {
		index += 960
		now = now.Add(Interval)
		s.Sample(context.Background())
	}
	if m, ok := s.Media("r"); !ok || m.State != Flowing {
		t.Fatalf("%+v %v", m, ok)
	}
	for range 5 {
		now = now.Add(Interval)
		s.Sample(context.Background())
	}
	if m, _ := s.Media("r"); m.State != Stalled {
		t.Fatalf("%+v", m)
	}
}
