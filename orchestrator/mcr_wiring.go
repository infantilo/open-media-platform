package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
)

// mcrNodes legt Registry und Node-HTTP-Client hinter die Node-Schnittstelle des MCR-Moduls (106.10).
type mcrNodes struct {
	nodes interface{ List() []registry.NodeView }
	http  *http.Client
}

func (m mcrNodes) BaseURL(instanceID string) (string, bool) {
	for _, n := range m.nodes.List() {
		if n.InstanceID == instanceID && n.Online && n.APIBaseURL != "" {
			return n.APIBaseURL, true
		}
	}
	return "", false
}

func (m mcrNodes) Do(ctx context.Context, method, url string, body any) ([]byte, int, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		rd = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := m.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return b, resp.StatusCode, nil
}

// mcrSecretsDir: Verzeichnis der Passphrase-Dateien (Rechte 0600), je Leitung über den Schlüsselnamen aus der Datenbank gewählt.
func mcrSecretsDir() string { return os.Getenv("OMP_MCR_SECRETS_DIR") }

// mcrFabric verbindet Sender und Empfänger über den Kern-Graphen und findet sie über die Registry (106.12).
type mcrFabric struct {
	nodes interface{ List() []registry.NodeView }
	graph interface {
		Connect(ctx context.Context, fromSender, toReceiver string) error
		Disconnect(ctx context.Context, receiverID string) error
	}
}

const mcrFormatAudio = "urn:x-nmos:format:audio"

func (f mcrFabric) node(instanceID string) (registry.NodeView, bool) {
	for _, n := range f.nodes.List() {
		if n.InstanceID == instanceID && n.Online {
			return n, true
		}
	}
	return registry.NodeView{}, false
}

func (f mcrFabric) AudioSender(instanceID, hint string) (string, bool) {
	return f.sender(instanceID, hint, mcrFormatAudio)
}

// ReturnVideoSender: Bildsender einer Instanz für das Rückbild, Auswahl wie beim Ton.
func (f mcrFabric) ReturnVideoSender(instanceID, hint string) (string, bool) {
	return f.sender(instanceID, hint, mcrFormatVideo)
}

func (f mcrFabric) sender(instanceID, hint, format string) (string, bool) {
	n, ok := f.node(instanceID)
	if !ok {
		return "", false
	}
	first := ""
	for _, s := range n.Senders {
		if s.Format != format {
			continue
		}
		if hint != "" && strings.Contains(s.Label, hint) {
			return s.ID, true
		}
		if first == "" {
			first = s.ID
		}
	}
	if hint != "" {
		return "", false
	}
	return first, first != ""
}

func (f mcrFabric) AudioReceiver(instanceID string) (string, bool) {
	return f.receiver(instanceID, mcrFormatAudio)
}

func (f mcrFabric) ReturnVideoReceiver(instanceID string) (string, bool) {
	return f.receiver(instanceID, mcrFormatVideo)
}

func (f mcrFabric) receiver(instanceID, format string) (string, bool) {
	n, ok := f.node(instanceID)
	if !ok {
		return "", false
	}
	for _, r := range n.Receivers {
		if r.Format == format {
			return r.ID, true
		}
	}
	return "", false
}

// Anschlüsse des Intercoms (Programmeingang, Mix-Ausgang) werden über die Anschluss-Tags `urn:x-omp:port`/`-index` gefunden
// (registry.PortTag). Rückfall für Nodes ohne Tags: das Textende der Bezeichnung („Programm N“, „Intercom Mix N“) mit Warnung (einmal
// je Rolle); der Rückfall entfällt in einer späteren Version.
const (
	portProgramIn = "program-in"
	portMixOut    = "mix-out"
)

var portFallbackWarned sync.Map

func warnPortFallback(role string) {
	if _, seen := portFallbackWarned.LoadOrStore(role, true); !seen {
		slog.Warn("Intercom-Anschluss über die Bezeichnung gefunden statt über den Tag urn:x-omp:port — der Rückfall entfällt in einer späteren Version", "role", role)
	}
}

// findReceiver: Receiver mit Rolle und Nummer; ohne Treffer per Tag der Rückfall über das Textende der Bezeichnung.
func findReceiver(nodes []registry.NodeView, role string, idx int, labelSuffix string) (string, bool) {
	for _, n := range nodes {
		if !n.Online {
			continue
		}
		for _, r := range n.Receivers {
			if r.PortRole == role && r.PortIndex == idx {
				return r.ID, true
			}
		}
	}
	for _, n := range nodes {
		if !n.Online {
			continue
		}
		for _, r := range n.Receivers {
			if r.PortRole == "" && strings.HasSuffix(r.Label, labelSuffix) {
				warnPortFallback(role)
				return r.ID, true
			}
		}
	}
	return "", false
}

// findSender: wie findReceiver für Sender.
func findSender(nodes []registry.NodeView, role string, idx int, labelSuffix string) (string, bool) {
	for _, n := range nodes {
		if !n.Online {
			continue
		}
		for _, s := range n.Senders {
			if s.PortRole == role && s.PortIndex == idx {
				return s.ID, true
			}
		}
	}
	for _, n := range nodes {
		if !n.Online {
			continue
		}
		for _, s := range n.Senders {
			if s.PortRole == "" && strings.HasSuffix(s.Label, labelSuffix) {
				warnPortFallback(role)
				return s.ID, true
			}
		}
	}
	return "", false
}

func (f mcrFabric) IntercomReceiver(slot int) (string, bool) {
	return findReceiver(f.nodes.List(), portProgramIn, slot, fmt.Sprintf("Programm %d", slot))
}

func (f mcrFabric) IntercomSender(slot int) (string, bool) {
	return findSender(f.nodes.List(), portMixOut, slot, fmt.Sprintf("Intercom Mix %d", slot))
}

func (f mcrFabric) Connect(ctx context.Context, fromSender, toReceiver string) error {
	return f.graph.Connect(ctx, fromSender, toReceiver)
}

const mcrFormatVideo = "urn:x-nmos:format:video"

const mcrFormatData = "urn:x-nmos:format:data"

// Link verbindet Bild-, Ton- und Datensender vorhandener Nodes mit dem Normalizer (106.x „vorhandene Quelle“). Bild, Ton und
// Daten dürfen aus verschiedenen Nodes kommen (Existing.VideoNodeID/AudioNodeID/DataNodeID, sonst NodeID).
func (f mcrFabric) Link(ctx context.Context, src mcrmod.Existing, videoInstance, audioInstance string) error {
	normV, ok := f.node(videoInstance)
	if !ok {
		return fmt.Errorf("Instanz %s ist nicht online", videoInstance)
	}
	normA, ok := f.node(audioInstance)
	if !ok {
		return fmt.Errorf("Instanz %s ist nicht online", audioInstance)
	}
	online := f.nodes.List()
	// findNode sucht den Node einer Art: nach ID, nach Sender-ID, sonst nach Bezeichnung.
	findNode := func(id, label, sender string) (registry.NodeView, bool) {
		for _, n := range online {
			if !n.Online {
				continue
			}
			if id != "" && n.ID == id {
				return n, true
			}
			if sender != "" {
				for _, s := range n.Senders {
					if s.ID == sender {
						return n, true
					}
				}
			}
		}
		if id == "" && sender == "" && label != "" {
			for _, n := range online {
				if n.Online && n.Label == label {
					return n, true
				}
			}
		}
		return registry.NodeView{}, false
	}
	pick := func(n registry.NodeView, wanted, format string) string {
		first := ""
		for _, s := range n.Senders {
			if wanted != "" && s.ID == wanted {
				return s.ID
			}
			if first == "" && s.Format == format {
				first = s.ID
			}
		}
		if wanted != "" {
			return ""
		}
		return first
	}
	recv := func(format string) string {
		// Bild: erstes Glied der Kette, das Bild annimmt; Ton: erstes, das Ton annimmt. Daten gehen an das erste dieser beiden
		// Glieder, das einen Daten-Empfänger hat (ein reiner Bild-Skalierer davor hat keinen: dann nimmt der Normalizer sie).
		cands := []registry.NodeView{normV}
		if format == mcrFormatAudio {
			cands = []registry.NodeView{normA}
		} else if format == mcrFormatData {
			cands = []registry.NodeView{normV, normA}
		}
		for _, norm := range cands {
			for _, r := range norm.Receivers {
				if r.Format == format {
					return r.ID
				}
			}
		}
		return ""
	}
	type part struct {
		name, nodeID, nodeLabel, sender, format string
		wanted                                  bool
	}
	first := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	// Eine Art ist gewählt, wenn ein eigener Node/Sender genannt ist oder (ältere Form) die gemeinsame Quelle gilt.
	shared := src.NodeID != "" || src.NodeLabel != ""
	parts := []part{
		{"Bild", first(src.VideoNodeID, src.NodeID), first(src.VideoNodeLabel, src.NodeLabel), src.VideoSenderID, mcrFormatVideo, src.VideoNodeID != "" || src.VideoSenderID != "" || shared},
		{"Ton", first(src.AudioNodeID, src.NodeID), first(src.AudioNodeLabel, src.NodeLabel), src.AudioSenderID, mcrFormatAudio, src.AudioNodeID != "" || src.AudioSenderID != "" || shared},
		{"Daten", src.DataNodeID, src.DataNodeLabel, src.DataSenderID, mcrFormatData, src.DataNodeID != "" || src.DataSenderID != ""},
	}
	linked := 0
	var missing []string
	for _, p := range parts {
		if !p.wanted {
			continue
		}
		n, found := findNode(p.nodeID, p.nodeLabel, p.sender)
		if !found {
			missing = append(missing, fmt.Sprintf("%s: Quelle „%s“ ist nicht online", p.name, first(p.nodeLabel, p.nodeID)))
			continue
		}
		from, to := pick(n, p.sender, p.format), recv(p.format)
		if from == "" || to == "" {
			continue
		}
		if err := f.graph.Connect(ctx, from, to); err != nil {
			return err
		}
		linked++
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s", strings.Join(missing, "; "))
	}
	if linked == 0 {
		return fmt.Errorf("die Quellen haben keinen zum Normalizer passenden Bild-, Ton- oder Datensender")
	}
	return nil
}

// VideoSender: Bild-Sender einer Instanz (Normalizer-Ausgang für die Kachel im Multiviewer).
func (f mcrFabric) VideoSender(instanceID string) (string, bool) {
	n, ok := f.node(instanceID)
	if !ok {
		return "", false
	}
	for _, s := range n.Senders {
		if s.Format == mcrFormatVideo {
			return s.ID, true
		}
	}
	return "", false
}

// LinkInstances verbindet Bild- und Tonsender der ersten mit den passenden Empfängern der zweiten Instanz (Überwachung).
func (f mcrFabric) LinkInstances(ctx context.Context, fromVideo, fromAudio, toInstance string) error {
	to, ok := f.node(toInstance)
	if !ok {
		return fmt.Errorf("Instanz %s ist nicht online", toInstance)
	}
	linked := 0
	for _, format := range []string{mcrFormatVideo, mcrFormatAudio} {
		fromInstance := fromVideo // Bild und Ton können aus verschiedenen Gliedern der Kette kommen
		if format == mcrFormatAudio {
			fromInstance = fromAudio
		}
		from, ok := f.node(fromInstance)
		if !ok {
			continue
		}
		s, r := "", ""
		for _, x := range from.Senders {
			if x.Format == format {
				s = x.ID
				break
			}
		}
		for _, x := range to.Receivers {
			if x.Format == format {
				r = x.ID
				break
			}
		}
		if s == "" || r == "" {
			continue
		}
		if err := f.graph.Connect(ctx, s, r); err != nil {
			return err
		}
		linked++
	}
	if linked == 0 {
		return fmt.Errorf("kein passendes Sender-/Empfängerpaar zu Instanz %s", toInstance)
	}
	return nil
}

// NodeID: IS-04-Node-ID der Instanz (Vorschau-Stream und Bedienoberfläche liegen unter /api/v1/nodes/<id>).
func (f mcrFabric) NodeID(instanceID string) (string, bool) {
	n, ok := f.node(instanceID)
	if !ok {
		return "", false
	}
	return n.ID, true
}

func (f mcrFabric) Disconnect(ctx context.Context, receiver string) error {
	return f.graph.Disconnect(ctx, receiver)
}
