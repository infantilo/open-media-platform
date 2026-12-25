// Package mxlflows liest den Zustand einer MXL-Domain (Verzeichnis unter /dev/shm) direkt von der Platte:
// welche Flows es gibt, ob ein Prozess sie schreibt und welcher. Nur lesend, keine Abhängigkeit zum MXL-SDK.
//
// Layout (third_party/mxl, lib/internal/include/mxl-internal/FlowManager.hpp, PathUtils.hpp):
//
//	<domain>/<flow-id>.mxl-flow/flow_def.json   NMOS-Flow-Resource
//	<domain>/<flow-id>.mxl-flow/data            Shared-Memory-Segment mit dem Flow-Header
//
// Ein Schreiber hält ein flock() auf `data` (SharedMemory.cpp: LockMode::Shared bei CREATE_READ_WRITE; Leser öffnen
// READ_ONLY und sperren nicht). Ein Flow gilt in mxl_is_flow_active als aktiv, wenn sich kein exklusives flock()
// nehmen lässt. Der Halter steht in /proc/locks als `FLOCK ... <pid> <major>:<minor>:<inode>`.
package mxlflows

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const flowSuffix = ".mxl-flow"

// Writer ist ein Prozess, der ein flock() auf dem Datensegment des Flows hält.
type Writer struct {
	PID int `json:"pid"`
	// Cmd: Programmname (/proc/<pid>/comm), leer wenn der Prozess nicht mehr lesbar ist.
	Cmd string `json:"cmd,omitempty"`
	// Container: Container-ID aus /proc/<pid>/cgroup (podman/docker), leer außerhalb eines Containers.
	Container string `json:"container,omitempty"`
}

// Flow ist ein Flow der Domain.
type Flow struct {
	ID     string `json:"id"`
	Label  string `json:"label,omitempty"`
	Format string `json:"format,omitempty"` // urn:x-nmos:format:video|audio|data
	// Active: mindestens ein Prozess hält das Schreibersperre (gleiche Regel wie das MXL-SDK).
	Active  bool     `json:"active"`
	Writers []Writer `json:"writers"`
	// Stale: Flow-Verzeichnis ohne Schreiber, ohne dass das SDK es beim nächsten Start aufräumen würde — also ein
	// Rest eines beendeten oder abgestürzten Schreibers (belegt Speicher, taucht in Listen auf).
	Stale bool `json:"stale"`
	// TimeOrigin: Herkunft der Zeitetiketten, vom Schreiber festgehalten (`origin` übernommen, `pts` eigener Takt,
	// `clock` Uhr beim Schreiben); leer = unbekannt (Schreiber hält es nicht fest).
	TimeOrigin string `json:"timeOrigin,omitempty"`
	// Readers: Reserve und Verspätungen der Leser, die das melden (laufende Prozesse).
	Readers []Reader `json:"readers,omitempty"`
	// SizeBytes: belegter Platz des Flow-Verzeichnisses (ohne Verzeichniseinträge).
	SizeBytes int64 `json:"sizeBytes"`
}

// Options macht die Quellen austauschbar (Tests).
type Options struct {
	ProcRoot string // Standard /proc
}

func (o Options) proc() string {
	if o.ProcRoot == "" {
		return "/proc"
	}
	return o.ProcRoot
}

// Scan liest alle Flows unter domain. Eine fehlende Domain ist kein Fehler (leere Liste).
func Scan(domain string, o Options) ([]Flow, error) {
	entries, err := os.ReadDir(domain)
	if err != nil {
		if os.IsNotExist(err) {
			return []Flow{}, nil
		}
		return nil, err
	}
	holders := lockHolders(o.proc())
	out := []Flow{}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || !strings.HasSuffix(name, flowSuffix) {
			continue
		}
		id := strings.TrimSuffix(name, flowSuffix)
		dir := filepath.Join(domain, name)
		f := Flow{ID: id, Writers: []Writer{}}
		readDef(filepath.Join(dir, "flow_def.json"), &f)
		f.TimeOrigin = readTimeOrigin(domain, id)
		f.Readers = readReaders(domain, id, o.proc())
		f.SizeBytes = dirSize(dir)
		if st, err := os.Stat(filepath.Join(dir, "data")); err == nil {
			if sys, ok := st.Sys().(*syscall.Stat_t); ok {
				for _, pid := range holders[lockKey{dev: uint64(sys.Dev), ino: sys.Ino}] {
					f.Writers = append(f.Writers, describe(o.proc(), pid))
				}
			}
		}
		sort.Slice(f.Writers, func(i, j int) bool { return f.Writers[i].PID < f.Writers[j].PID })
		f.Active = len(f.Writers) > 0
		f.Stale = !f.Active
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// readTimeOrigin liest `<Domain>/.omp-time/<Flow>` (s. omp-mediaio TimeNote); nur bekannte Werte.
func readTimeOrigin(domain, id string) string {
	b, err := os.ReadFile(filepath.Join(domain, ".omp-time", filepath.Base(id)))
	if err != nil {
		return ""
	}
	switch v := strings.TrimSpace(string(b)); v {
	case "origin", "pts", "clock":
		return v
	}
	return ""
}

// Reader: Meldung eines Lesers (s. omp-mediaio `readernote`).
type Reader struct {
	PID int `json:"pid"`
	// Instance: OMP_INSTANCE_ID des Lesers; leer bei fremden oder älteren Nodes. Im Container ist nur sie eindeutig.
	Instance string `json:"instance,omitempty"`
	// ReserveMs: kleinste Reserve im letzten Meldezeitraum; negativ = zu spät.
	ReserveMs int64  `json:"reserveMs"`
	Late      uint64 `json:"late"`
	Dropped   uint64 `json:"dropped"`
	Cmd       string `json:"cmd,omitempty"`
}

// readerStale: ältere Meldungen zählen nicht (Leser steht oder ist weg).
const readerStale = 15 * time.Second

func readReaders(domain, flow, proc string) []Reader {
	matches, _ := filepath.Glob(filepath.Join(domain, ".omp-read", filepath.Base(flow)+".*"))
	var out []Reader
	for _, m := range matches {
		st, err := os.Stat(m)
		if err != nil || time.Since(st.ModTime()) > readerStale {
			continue
		}
		suffix := m[strings.LastIndex(m, ".")+1:]
		pidText, _, _ := strings.Cut(suffix, "-")
		pid, err := strconv.Atoi(pidText)
		if err != nil {
			continue
		}
		b, err := os.ReadFile(m)
		r := Reader{}
		if err != nil || json.Unmarshal(b, &r) != nil {
			continue
		}
		r.PID = pid
		// Mit Instanz kann die PID aus einem Container stammen: dann zählt das Alter der Meldung, und der Name wird nur
		// übernommen, wenn der Host-Prozess mit dieser PID wirklich zu der Instanz gehört.
		if r.Instance == "" {
			if _, err := os.Stat(filepath.Join(proc, pidText)); err != nil {
				continue
			}
			r.Cmd = describe(proc, pid).Cmd
		} else if env, err := os.ReadFile(filepath.Join(proc, pidText, "environ")); err == nil && slices.Contains(strings.Split(string(env), "\x00"), "OMP_INSTANCE_ID="+r.Instance) {
			r.Cmd = describe(proc, pid).Cmd
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ReserveMs < out[j].ReserveMs })
	return out
}

func readDef(path string, f *Flow) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var d struct {
		Label  string `json:"label"`
		Format string `json:"format"`
	}
	if json.Unmarshal(b, &d) == nil {
		f.Label, f.Format = d.Label, d.Format
	}
}

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			n += info.Size()
		}
		return nil
	})
	return n
}

type lockKey struct {
	dev uint64
	ino uint64
}

// lockHolders wertet /proc/locks aus: Zeilen der Form
//
//	1: FLOCK  ADVISORY  READ 1234 00:19:48213 0 EOF
//
// (Feld 6 = major:minor:inode, Major/Minor hexadezimal, Inode dezimal; siehe proc(5)).
// Der Gerätewert wird mit makedev (Linux, glibc-Kodierung) mit st_dev vergleichbar gemacht.
func lockHolders(proc string) map[lockKey][]int {
	res := map[lockKey][]int{}
	f, err := os.Open(filepath.Join(proc, "locks"))
	if err != nil {
		return res
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		// ggf. "->" bei wartenden Sperren (Zeile beginnt mit "->"): überspringen.
		if len(fs) < 6 || fs[0] == "->" || fs[1] != "FLOCK" {
			continue
		}
		pid, err := strconv.Atoi(fs[4])
		if err != nil {
			continue
		}
		parts := strings.Split(fs[5], ":")
		if len(parts) != 3 {
			continue
		}
		maj, e1 := strconv.ParseUint(parts[0], 16, 32)
		min, e2 := strconv.ParseUint(parts[1], 16, 32)
		ino, e3 := strconv.ParseUint(parts[2], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		k := lockKey{dev: makedev(uint32(maj), uint32(min)), ino: ino}
		res[k] = append(res[k], pid)
	}
	return res
}

// makedev entspricht glibc: Dev_t in Stat_t.
func makedev(major, minor uint32) uint64 {
	return (uint64(major&0xfffff000) << 32) | (uint64(major&0x00000fff) << 8) |
		(uint64(minor&0xffffff00) << 12) | uint64(minor&0x000000ff)
}

func describe(proc string, pid int) Writer {
	w := Writer{PID: pid}
	base := filepath.Join(proc, strconv.Itoa(pid))
	if b, err := os.ReadFile(filepath.Join(base, "comm")); err == nil {
		w.Cmd = strings.TrimSpace(string(b))
	}
	if b, err := os.ReadFile(filepath.Join(base, "cgroup")); err == nil {
		w.Container = containerFromCgroup(string(b))
	}
	return w
}

// containerFromCgroup zieht die 64-stellige Container-ID aus einem cgroup-Pfad (libpod-<id>.scope, docker-<id>.scope,
// /docker/<id>, /libpod_parent/libpod-<id>). Kein Treffer → "".
func containerFromCgroup(s string) string {
	for _, line := range strings.Split(s, "\n") {
		for _, seg := range strings.FieldsFunc(line, func(r rune) bool { return r == '/' || r == ':' }) {
			seg = strings.TrimSuffix(seg, ".scope")
			for _, p := range []string{"libpod-", "docker-", "crio-"} {
				seg = strings.TrimPrefix(seg, p)
			}
			if len(seg) == 64 && isHex(seg) {
				return seg[:12]
			}
		}
	}
	return ""
}

func isHex(s string) bool {
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// Locks ist eine Momentaufnahme der flock()-Halter; für Aufrufer, die nur wissen wollen, ob ein Flow einen Schreiber hat.
type Locks map[lockKey][]int

// ReadLocks liest /proc/locks einmal (`proc` leer = /proc).
func ReadLocks(proc string) Locks { return lockHolders(Options{ProcRoot: proc}.proc()) }

// Held: hält ein Prozess eine Sperre auf path?
func (l Locks) Held(path string) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && len(l[lockKey{dev: uint64(sys.Dev), ino: sys.Ino}]) > 0
}
