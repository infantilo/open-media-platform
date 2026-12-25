package mxlflows

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestProbesReadHeadAndMarkUnknownLayout(t *testing.T) {
	dir := t.TempDir()
	write := func(id string, version uint32) {
		f := filepath.Join(dir, id+flowSuffix)
		b := make([]byte, headBytes)
		le := binary.LittleEndian
		le.PutUint32(b[0:], version)
		le.PutUint32(b[4:], headSize)
		copy(b[8:], []byte{0x11, 0x11, 0x11, 0x11, 0x22, 0x22, 0x33, 0x33, 0x44, 0x44, 0x55, 0x55, 0x55, 0x55, 0x55, 0x55})
		le.PutUint32(b[24:], FormatAudio)
		le.PutUint64(b[32:], 48000)
		le.PutUint64(b[40:], 1)
		le.PutUint64(b[200:], 960)
		if err := os.MkdirAll(f, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f, "data"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("11111111-2222-3333-4444-555555555555", headVersion)
	write("99999999-2222-3333-4444-555555555555", headVersion)
	got := Probes(dir, Options{ProcRoot: t.TempDir()})
	if len(got) != 2 || got[0].Bad || got[0].Head.Index != 960 || got[0].Writer || !got[1].Bad {
		t.Fatalf("%+v", got)
	}
}
