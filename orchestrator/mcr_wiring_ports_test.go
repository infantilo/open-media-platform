package main

import (
	"testing"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

func TestFindReceiverNachTagStattBezeichnung(t *testing.T) {
	nodes := []registry.NodeView{
		{Online: true, Receivers: []registry.ReceiverView{{ID: "alt", Label: "Programm 2"}}},
		{Online: true, Receivers: []registry.ReceiverView{{ID: "fremd", Label: "Eingang X", PortRole: "program-in", PortIndex: 2}}},
	}
	if id, ok := findReceiver(nodes, "program-in", 2, "Programm 2"); !ok || id != "fremd" {
		t.Fatalf("Tag muss vor der Bezeichnung gelten: %q %v", id, ok)
	}
}

func TestFindReceiverRueckfallAufBezeichnung(t *testing.T) {
	nodes := []registry.NodeView{{Online: true, Receivers: []registry.ReceiverView{{ID: "r1", Label: "omp-intercom Programm 1"}}}}
	if id, ok := findReceiver(nodes, "program-in", 1, "Programm 1"); !ok || id != "r1" {
		t.Fatalf("Rückfall: %q %v", id, ok)
	}
	// Anschluss mit gesetzter, anderer Rolle wird nicht über die Bezeichnung gefunden.
	nodes = []registry.NodeView{{Online: true, Receivers: []registry.ReceiverView{{ID: "r2", Label: "Programm 1", PortRole: "audio-in", PortIndex: 1}}}}
	if _, ok := findReceiver(nodes, "program-in", 1, "Programm 1"); ok {
		t.Fatal("getaggter Anschluss anderer Rolle darf nicht über den Text gefunden werden")
	}
}

func TestFindSenderOfflineUndKeinTreffer(t *testing.T) {
	nodes := []registry.NodeView{{Online: false, Senders: []registry.SenderView{{ID: "s", PortRole: "mix-out", PortIndex: 1}}}}
	if _, ok := findSender(nodes, "mix-out", 1, "Intercom Mix 1"); ok {
		t.Fatal("Offline-Node darf nicht gefunden werden")
	}
	nodes[0].Online = true
	if id, ok := findSender(nodes, "mix-out", 1, "Intercom Mix 1"); !ok || id != "s" {
		t.Fatalf("%q %v", id, ok)
	}
	if _, ok := findSender(nodes, "mix-out", 2, "Intercom Mix 2"); ok {
		t.Fatal("falsche Nummer")
	}
}
