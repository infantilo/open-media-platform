package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client fragt die Standard-IS-04-Query-API einer NMOS-Registry ab. Er
// kennt keine nmos-cpp-Spezifika, nur die Standard-REST-Pfade
// (ARCHITECTURE.md §2/§5: "kein Orchestrator-Sonderwissen").
type Client struct {
	baseURL    string
	httpClient *http.Client

	// emptyChecked merkt sich Devices, deren gezielte Nachfrage (s.
	// fillSuspiciouslyEmptyDevices) leer blieb — Control-Plane-Nodes haben
	// dauerhaft weder Sender noch Receiver und wurden sonst in JEDEM Poll
	// mit zwei Zusatzrequests abgefragt.
	emptyMu sync.Mutex
	// apiBase ersetzt die API-Adresse von Nodes, für die der Orchestrator den Node-Contract selbst nachbildet (Fremdfunktionen): Parameter
	// instanceID → Adresse, leer = unverändert.
	apiBase      func(instanceID string) string
	emptyChecked map[string]time.Time

	// Unveränderte Antworten nicht erneut auswerten (Last im Leerlauf: der Poller fragt alle 2 s dasselbe ab). Nur für
	// die stabilen Adressen der Sammelabfragen, damit die Merker nicht wachsen. Die gemerkten Werte sind nur zu lesen.
	cacheMu sync.Mutex
	pages   map[string]cachedPage
	decoded map[string]cachedResource

	// mirror: Abbild aus den Abos (s. subscribe.go); nil = nur abfragen.
	mirror *mirror
}

type cachedPage struct {
	body  []byte
	items []json.RawMessage
}

type cachedResource struct {
	raw   []byte
	value reflect.Value
}

// maxCachedPages begrenzt die gemerkten Antwortseiten (veraltete Adressen bleiben sonst liegen).
const maxCachedPages = 128

// emptyRecheckAfter: wie lange ein als leer bestätigtes Device nicht erneut
// gezielt abgefragt wird.
const emptyRecheckAfter = 10 * time.Second

// fetchParallelism begrenzt gleichzeitige Query-API-Requests je Poll.
const fetchParallelism = 8

// NewClient erstellt einen Client für die Query-API unter baseURL (z. B.
// "http://127.0.0.1:8010"), Version v1.3.
// SetAPIBaseResolver setzt die Auflösung für Nodes mit Instanz-Tag (s. Feld apiBase).
func (c *Client) SetAPIBaseResolver(f func(instanceID string) string) { c.apiBase = f }

func NewClient(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{baseURL: baseURL, httpClient: httpClient}
}

// FetchSnapshot holt Nodes, Devices, Senders, Receivers und Flows von der
// Query-API und aggregiert sie zu einer normalisierten Node-Liste.
func (c *Client) FetchSnapshot(ctx context.Context) ([]NodeView, error) {
	var nodes []is04Node
	var devices []is04Device
	var senders []is04Sender
	var receivers []is04Receiver
	var flows []is04Flow

	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for _, f := range []struct {
		path string
		dst  any
	}{
		{"nodes", &nodes},
		{"devices", &devices},
		{"senders", &senders},
		{"receivers", &receivers},
		{"flows", &flows},
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.getJSON(ctx, f.path, f.dst); err != nil {
				errs <- fmt.Errorf("fetch %s: %w", f.path, err)
			}
		}()
	}
	// sources parallel zu den fünf Pflichtlisten (nicht fatal, s. u.).
	var sources []is04Source
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = c.getJSON(ctx, "sources", &sources)
	}()
	wg.Wait()
	close(errs)
	if err := <-errs; err != nil {
		return nil, err
	}

	flowFormat := make(map[string]string, len(flows))
	for _, fl := range flows {
		flowFormat[fl.ID] = fl.Format
	}

	// Kapitel 27 / P4: Audio-Kanalanzahl je Sender über Flow → Source. Nicht
	// fatal: ohne Sources bleibt ChannelCount 0 (nur abgeleitete Tags fehlen).
	views := buildSnapshot(nodes, devices, senders, receivers, flows)
	if c.apiBase != nil {
		for i := range views {
			if views[i].InstanceID == "" {
				continue
			}
			if base := c.apiBase(views[i].InstanceID); base != "" {
				views[i].APIBaseURL = base
			}
		}
	}
	applyChannelCounts(views, flows, sources)

	// Nutzerfund 2026-07-28 (Regieplatz-1-Start scheiterte mit "role
	// omp-video-mixer-me has no sender", docs/decisions.md — Fortsetzung
	// des am 2026-07-24 dokumentierten, bis dahin ungelösten Bugs): die
	// ungefilterte Bulk-Liste `GET .../senders` (bzw. `/receivers`) der
	// nmos-cpp-Registry lässt reproduzierbar, dauerhaft (nicht nur kurz
	// transient) einzelne real vorhandene Ressourcen aus, während
	// `GET .../senders?device_id=<id>` dieselbe Ressource korrekt
	// liefert (live verifiziert: ein Mixer-Sender fehlte über mehrere
	// aufeinanderfolgende Poll-Zyklen konsequent in der Bulk-Antwort,
	// eine gezielte Device-gescopte Abfrage fand ihn sofort). Fix: für
	// jedes Device, das im Bulk-Ergebnis mit null Sendern UND null
	// Empfängern dasteht (der einzige beobachtete Verdachtsfall — ein
	// Device mit tatsächlich mindestens einer Ressource verhält sich
	// nicht so), eine gezielte Nachfrage genau für dieses Device. Bewusst
	// nicht pauschal für jedes Device (unnötige Zusatzlast pro Poll-
	// Zyklus für reine Control-Plane-Devices ohne jede Medien-Ressource,
	// z. B. omp-playout-automation).
	c.fillSuspiciouslyEmptyDevices(ctx, views, flowFormat)

	return views, nil
}

// fillSuspiciouslyEmptyDevices ergänzt Sender/Receiver für Devices, die im
// Bulk-Ergebnis leer erscheinen, per gezielter Device-gescopter Nachfrage
// (s. FetchSnapshot-Doku). Mutiert views in place. Fehler bei der
// Nachfrage sind nicht fatal (der Poll insgesamt bleibt gültig, das
// betroffene Device bleibt dann wie zuvor leer) — best effort, kein
// zusätzlicher Fehlerpfad für den ohnehin schon dokumentiert unzuverlässigen
// Bulk-Endpunkt.
func (c *Client) fillSuspiciouslyEmptyDevices(ctx context.Context, views []NodeView, flowFormat map[string]string) {
	type target struct{ ni, di int }
	type extra struct {
		senders   []is04Sender
		receivers []is04Receiver
		sOK, rOK  bool
	}

	now := time.Now()
	var targets []target
	present := map[string]bool{}
	c.emptyMu.Lock()
	for ni := range views {
		for di := range views[ni].Devices {
			deviceID := views[ni].Devices[di].ID
			present[deviceID] = true
			if hasSenderOrReceiverFor(views[ni], deviceID) {
				delete(c.emptyChecked, deviceID)
				continue
			}
			if at, ok := c.emptyChecked[deviceID]; ok && now.Sub(at) < emptyRecheckAfter {
				continue
			}
			targets = append(targets, target{ni, di})
		}
	}
	for id := range c.emptyChecked {
		if !present[id] {
			delete(c.emptyChecked, id)
		}
	}
	c.emptyMu.Unlock()
	if len(targets) == 0 {
		return
	}

	results := make([]extra, len(targets))
	sem := make(chan struct{}, fetchParallelism)
	var wg sync.WaitGroup
	for i, t := range targets {
		deviceID := views[t.ni].Devices[t.di].ID
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			r := &results[i]
			r.sOK = c.getJSON(ctx, "senders?device_id="+deviceID, &r.senders) == nil
			r.rOK = c.getJSON(ctx, "receivers?device_id="+deviceID, &r.receivers) == nil
		}()
	}
	wg.Wait()

	c.emptyMu.Lock()
	defer c.emptyMu.Unlock()
	if c.emptyChecked == nil {
		c.emptyChecked = map[string]time.Time{}
	}
	for i, t := range targets {
		deviceID := views[t.ni].Devices[t.di].ID
		r := results[i]
		for _, s := range r.senders {
			format := ""
			if s.FlowID != nil {
				format = flowFormat[*s.FlowID]
			}
			views[t.ni].Senders = append(views[t.ni].Senders, newSenderView(s, format))
		}
		for _, rc := range r.receivers {
			rv := ReceiverView{
				ID: rc.ID, Label: rc.Label, DeviceID: rc.DeviceID, Format: rc.Format, Transport: rc.Transport, DiscoveredTags: rc.Tags[OMPTagsTag], AcceptedMediaTypes: rc.acceptedMediaTypes(),
			}
			rv.PortRole, rv.PortIndex = portOf(rc.Tags)
			views[t.ni].Receivers = append(views[t.ni].Receivers, rv)
		}
		if r.sOK && r.rOK && len(r.senders) == 0 && len(r.receivers) == 0 {
			c.emptyChecked[deviceID] = now
		} else {
			delete(c.emptyChecked, deviceID)
		}
	}
}

func hasSenderOrReceiverFor(view NodeView, deviceID string) bool {
	for _, s := range view.Senders {
		if s.DeviceID == deviceID {
			return true
		}
	}
	for _, r := range view.Receivers {
		if r.DeviceID == deviceID {
			return true
		}
	}
	return false
}

// getJSON liest eine IS-04-Query-Collection vollständig. Die Query-API
// pagniert (nmos-cpp-Default: paging.limit=10, live gefunden 2026-09-21:
// bei 12 Sendern lieferte eine einzelne Abfrage nur 10, welche zwei
// fehlten, wechselte von Abfrage zu Abfrage) — deshalb wird mit
// paging.limit=100 gefragt und dem `rel="next"`-Link bis zur leeren Seite
// gefolgt.
func (c *Client) getJSON(ctx context.Context, resource string, dst any) error {
	if c.mirror != nil {
		if raw, ok := c.mirror.list(resource); ok {
			return c.decode(resource, raw, dst)
		}
	}
	sep := "?"
	if strings.Contains(resource, "?") {
		sep = "&"
	}
	url := fmt.Sprintf("%s/x-nmos/query/v1.3/%s%spaging.limit=100", c.baseURL, resource, sep)
	var all []json.RawMessage
	prev := ""
	for page := 0; url != "" && page < 1000; page++ {
		items, next, pv, err := c.getPage(ctx, url)
		if err != nil {
			return err
		}
		if page == 0 {
			prev = pv
		}
		if len(items) == 0 {
			break
		}
		all = append(all, items...)
		url = next
	}
	// Lastfund 2026-11-12 (tools/loadtest/fakenodes.go): nmos-cpp liefert ohne paging.since die JUENGSTEN 100 Ressourcen; der
	// next-Link zeigt dahinter ins Leere. Bei mehr als 100 Nodes/Sendern/Flows blieben so alle aelteren unsichtbar. Deshalb
	// zusaetzlich den rel="prev"-Links der ersten Seite rueckwaerts bis zur leeren Seite folgen.
	for page := 0; prev != "" && page < 1000; page++ {
		items, _, pv, err := c.getPage(ctx, prev)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			break
		}
		all = append(all, items...)
		if pv == prev {
			break // Schutz gegen eine Registry, die immer denselben prev-Link liefert
		}
		prev = pv
	}
	if prev != "" || len(all) > 100 {
		all = dedupeByID(all)
	}
	// Seiten direkt zu einem JSON-Array zusammensetzen (statt die RawMessages
	// erst neu zu marshalen).
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, it := range all {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.Write(it)
	}
	buf.WriteByte(']')
	return c.decode(resource, buf.Bytes(), dst)
}

// decode ist json.Unmarshal in ein leeres Ziel; bei bytegleicher Sammelantwort wird das frühere Ergebnis übernommen.
func (c *Client) decode(resource string, raw []byte, dst any) error {
	target := reflect.ValueOf(dst).Elem()
	if strings.Contains(resource, "?") {
		return json.Unmarshal(raw, dst)
	}
	key := resource + " " + target.Type().String()
	c.cacheMu.Lock()
	hit, ok := c.decoded[key]
	c.cacheMu.Unlock()
	if ok && bytes.Equal(hit.raw, raw) {
		target.Set(hit.value)
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return err
	}
	value := reflect.New(target.Type()).Elem()
	value.Set(target)
	c.cacheMu.Lock()
	if c.decoded == nil {
		c.decoded = map[string]cachedResource{}
	}
	c.decoded[key] = cachedResource{raw: raw, value: value}
	c.cacheMu.Unlock()
	return nil
}

// pageItems zerlegt eine Seite in ihre Einträge, bei unverändertem Inhalt ohne erneutes Auswerten.
func (c *Client) pageItems(url string, body []byte) ([]json.RawMessage, error) {
	// Auch die Folgeseiten merken; ihre Adressen ändern sich mit dem Bestand, deshalb ist die Menge begrenzt.
	stable := !strings.Contains(url, "device_id=")
	if stable {
		c.cacheMu.Lock()
		hit, ok := c.pages[url]
		c.cacheMu.Unlock()
		if ok && bytes.Equal(hit.body, body) {
			return hit.items, nil
		}
	}
	var items []json.RawMessage
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, err
	}
	if stable {
		c.cacheMu.Lock()
		if c.pages == nil || len(c.pages) >= maxCachedPages {
			c.pages = map[string]cachedPage{}
		}
		c.pages[url] = cachedPage{body: body, items: items}
		c.cacheMu.Unlock()
	}
	return items, nil
}

var linkNextRe = regexp.MustCompile(`<([^>]+)>\s*;\s*rel="next"`)
var linkPrevRe = regexp.MustCompile(`<([^>]+)>\s*;\s*rel="prev"`)

// dedupeByID entfernt doppelte Ressourcen (eine waehrend des Seitenwechsels aktualisierte Ressource kann auf zwei Seiten
// auftauchen); die erste Fundstelle gewinnt. Die ID wird per Byte-Scan ohne vollstaendiges Dekodieren gelesen
// (Lastfund 2026-11-12: Unmarshal je Eintrag kostete bei 500 Nodes 11 % der Orchestrator-CPU).
func dedupeByID(in []json.RawMessage) []json.RawMessage {
	seen := make(map[string]struct{}, len(in))
	out := in[:0:0]
	for _, it := range in {
		id, ok := topLevelID(it)
		if !ok {
			out = append(out, it)
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, it)
	}
	return out
}

// topLevelID liest den String-Wert des Schluessels "id" auf oberster Ebene eines JSON-Objekts.
func topLevelID(b []byte) (string, bool) {
	depth := 0
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		case '"':
			j := i + 1
			for j < len(b) && b[j] != '"' {
				if b[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(b) {
				return "", false
			}
			if depth == 1 && j+1 < len(b) && b[j+1] == ':' && string(b[i+1:j]) == "id" {
				k := j + 2
				for k < len(b) && (b[k] == ' ' || b[k] == '\n' || b[k] == '\t') {
					k++
				}
				if k >= len(b) || b[k] != '"' {
					return "", false
				}
				e := k + 1
				for e < len(b) && b[e] != '"' {
					if b[e] == '\\' {
						e++
					}
					e++
				}
				if e >= len(b) {
					return "", false
				}
				return string(b[k+1 : e]), true
			}
			i = j
		}
	}
	return "", false
}

func (c *Client) getPage(ctx context.Context, url string) ([]json.RawMessage, string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", "", err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("unexpected status %d from %s", resp.StatusCode, url)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", "", err
	}
	items, err := c.pageItems(url, body)
	if err != nil {
		return nil, "", "", err
	}
	next := ""
	if m := linkNextRe.FindStringSubmatch(resp.Header.Get("Link")); m != nil {
		next = m[1]
	}
	prev := ""
	if m := linkPrevRe.FindStringSubmatch(resp.Header.Get("Link")); m != nil {
		prev = m[1]
	}
	return items, next, prev, nil
}

// buildSnapshot ordnet die flachen IS-04-Listen den jeweiligen Nodes zu.
// Reines In-Memory-Mapping ohne weitere Registry-Aufrufe, daher unabhängig
// testbar (siehe client_test.go).
func buildSnapshot(nodes []is04Node, devices []is04Device, senders []is04Sender, receivers []is04Receiver, flows []is04Flow) []NodeView {
	flowFormat := make(map[string]string, len(flows))
	for _, f := range flows {
		flowFormat[f.ID] = f.Format
	}

	devicesByNode := make(map[string][]is04Device)
	for _, d := range devices {
		devicesByNode[d.NodeID] = append(devicesByNode[d.NodeID], d)
	}

	sendersByDevice := make(map[string][]is04Sender)
	for _, s := range senders {
		sendersByDevice[s.DeviceID] = append(sendersByDevice[s.DeviceID], s)
	}

	receiversByDevice := make(map[string][]is04Receiver)
	for _, r := range receivers {
		receiversByDevice[r.DeviceID] = append(receiversByDevice[r.DeviceID], r)
	}

	views := make([]NodeView, 0, len(nodes))
	for _, n := range nodes {
		view := NodeView{
			ID:         n.ID,
			Label:      n.Label,
			Online:     true, // Präsenz in der Registry == online; Expiry entfernt tote Nodes serverseitig (siehe registration_expiry_interval).
			Devices:    []DeviceView{},
			Senders:    []SenderView{},
			Receivers:  []ReceiverView{},
			APIBaseURL: apiBaseURL(n),
			InstanceID: instanceID(n),
			Build:      buildInfo(n),
		}

		for _, d := range devicesByNode[n.ID] {
			view.Devices = append(view.Devices, DeviceView{ID: d.ID, Label: d.Label, ConnectionAPIs: connectionAPIs(d, nodeHost(n))})

			for _, s := range sendersByDevice[d.ID] {
				format := ""
				if s.FlowID != nil {
					format = flowFormat[*s.FlowID]
				}
				view.Senders = append(view.Senders, newSenderView(s, format))
			}

			for _, r := range receiversByDevice[d.ID] {
				rv := ReceiverView{
					ID:                 r.ID,
					Label:              r.Label,
					DeviceID:           r.DeviceID,
					Format:             r.Format,
					Transport:          r.Transport,
					AcceptedMediaTypes: r.acceptedMediaTypes(),
					DiscoveredTags:     r.Tags[OMPTagsTag],
				}
				rv.PortRole, rv.PortIndex = portOf(r.Tags)
				view.Receivers = append(view.Receivers, rv)
			}
		}

		views = append(views, view)
	}

	return views
}

// apiBaseURL konstruiert die Basis-URL für das Node-eigene HTTP-API aus
// dem ersten IS-04-"api.endpoints"-Eintrag (Standardfeld jeder Node-
// Resource) — Grundlage für den generischen Parameter-/Methoden-Proxy
// (A8), ohne dass der Orchestrator etwas über den Node-Typ wüsste.
// connectionVersions sind die IS-05-Versionen, die is05.Client spricht,
// bevorzugte zuerst. Die PATCH- und GET-Bodies sind in beiden gleich
// (docs/decisions.md Nachtrag 189); Geräte anderer Hersteller bieten oft
// nur v1.1 an (z. B. Blackmagic 2110 IP Mini BiDirect: v1.0 und v1.1).
var connectionVersions = []string{"v1.2", "v1.1"}

// connectionAPIs wählt aus den "controls" eines Device die IS-05-Wurzeln
// der höchsten Version, die is05.Client spricht. Mehrere Einträge einer
// Version (z. B. je Netzwerkschnittstelle) bleiben alle erhalten, die
// Adresse auf demselben Rechner wie der Node-API-Endpoint zuerst — der
// Client weicht der Reihe nach aus. Leer, wenn das Device keine brauchbare
// meldet.
func connectionAPIs(d is04Device, nodeHost string) []string {
	for _, version := range connectionVersions {
		var preferred, others []string
		for _, c := range d.Controls {
			if c.Type != "urn:x-nmos:control:sr-ctrl/"+version {
				continue
			}
			href, host, ok := controlHref(c.Href)
			if !ok {
				continue
			}
			if host == nodeHost {
				preferred = append(preferred, href)
			} else {
				others = append(others, href)
			}
		}
		if found := append(preferred, others...); len(found) > 0 {
			return found
		}
	}
	return nil
}

// controlHref prüft eine vom Device gemeldete Adresse: absolut, http oder
// https, ohne Zugangsdaten, Query und Fragment — an sie wird ein Pfad
// angehängt, "?" oder "#" würden ihn abschneiden. Liefert sie ohne
// abschließenden Schrägstrich, dazu den Rechnernamen.
func controlHref(href string) (string, string, bool) {
	u, err := url.Parse(href)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(href, "?#") {
		return "", "", false
	}
	return strings.TrimRight(href, "/"), u.Hostname(), true
}

// nodeHost ist der Rechnername des ersten Node-API-Endpoints ("" ohne Endpoint).
func nodeHost(n is04Node) string {
	if len(n.API.Endpoints) == 0 {
		return ""
	}
	return n.API.Endpoints[0].Host
}

func apiBaseURL(n is04Node) string {
	if len(n.API.Endpoints) == 0 {
		return ""
	}
	ep := n.API.Endpoints[0]
	return fmt.Sprintf("%s://%s:%d", ep.Protocol, ep.Host, ep.Port)
}

// instanceTagName ist der IS-04-Tag-Name, den omp-node-sdk aus
// OMP_INSTANCE_ID setzt (UMSETZUNG.md C8, nodes/omp-node-sdk/src/is04.rs
// INSTANCE_TAG) — dieselbe Konstante lässt sich zwischen Go und Rust
// nicht teilen, daher hier als String-Literal dupliziert.
const instanceTagName = "urn:x-omp:instance"

// buildTagName: Gegenstück zu omp_node_sdk::buildinfo::BUILD_TAG.
const buildTagName = "urn:x-omp:build"

// buildInfo liest den Build-Stempel aus dem Tag (nil, wenn er fehlt).
func buildInfo(n is04Node) *BuildInfo {
	v := n.Tags[buildTagName]
	if len(v) == 0 || v[0] == "" {
		return nil
	}
	b := &BuildInfo{Version: v[0]}
	if len(v) > 1 {
		b.Commit = v[1]
	}
	if len(v) > 2 {
		b.BuiltAt = v[2]
	}
	if len(v) > 3 {
		if n, err := strconv.Atoi(v[3]); err == nil {
			b.Contract = n
		}
	}
	return b
}

// instanceID liest den ersten Wert von n.Tags["urn:x-omp:instance"],
// leer wenn der Tag fehlt (manuell gestartete Nodes, alle vor C8).
func instanceID(n is04Node) string {
	values := n.Tags[instanceTagName]
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// newSenderView baut die normalisierte Sender-Sicht (gemeinsam für den
// Bulk-Pfad und die Device-gescopte Nachfrage).
func newSenderView(s is04Sender, format string) SenderView {
	v := SenderView{ID: s.ID, Label: s.Label, DeviceID: s.DeviceID, Format: format, Transport: s.Transport, GroupHint: s.groupHint(), DiscoveredTags: s.Tags[OMPTagsTag]}
	v.PortRole, v.PortIndex = portOf(s.Tags)
	if s.FlowID != nil {
		v.FlowID = *s.FlowID
	}
	return v
}

// applyChannelCounts setzt SenderView.ChannelCount aus Flow → Source → channels.
func applyChannelCounts(views []NodeView, flows []is04Flow, sources []is04Source) {
	channelsBySource := make(map[string]int, len(sources))
	for _, s := range sources {
		channelsBySource[s.ID] = len(s.Channels)
	}
	sourceByFlow := make(map[string]string, len(flows))
	flowByID := make(map[string]is04Flow, len(flows))
	for _, f := range flows {
		sourceByFlow[f.ID] = f.SourceID
		flowByID[f.ID] = f
	}
	for ni := range views {
		for si := range views[ni].Senders {
			if fid := views[ni].Senders[si].FlowID; fid != "" {
				sv := &views[ni].Senders[si]
				sv.ChannelCount = channelsBySource[sourceByFlow[fid]]
				if f, ok := flowByID[fid]; ok {
					sv.MediaType = f.MediaType
					sv.Width, sv.Height = f.FrameWidth, f.FrameHeight
					if f.GrainRate != nil {
						sv.RateNum, sv.RateDen = f.GrainRate.Numerator, f.GrainRate.Denominator
						if sv.RateDen == 0 {
							sv.RateDen = 1
						}
					}
					if f.SampleRate != nil {
						sv.SampleRate = f.SampleRate.Numerator
					}
				}
			}
		}
	}
}
