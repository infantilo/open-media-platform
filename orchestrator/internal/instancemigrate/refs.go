package instancemigrate

// Referenzen anderer Nodes auf die migrierte Instanz mitführen (Nutzerfund 2026-10-09:
// "beim Verschieben der Quelle TEST2 hat der Video-Mixer die Quelle verloren").
//
// Ein Umzug/Neustart einer eigenständigen Instanz vergibt neue Sender- und Node-IDs. Mischer
// merken sich ihre Quellen aber über genau diese IDs (Kreuzschiene, Pinnings, PiP-Presets) —
// nach dem Umzug zeigten sie ins Leere. Wie bei Workflow-Rollen (workflows/state.go) werden
// deshalb vor dem Stop die /state-Blobs aller anderen Nodes erfasst, die eine alte ID
// enthalten, die IDs gegen stabile Aliasse (Port-Index) getauscht und nach der
// Registrierung der neuen Instanz gegen deren neue IDs aufgelöst zurückgespielt.
// Zusätzlich wandern die schreibbaren Parameter der migrierten Instanz selbst mit
// (z. B. das Testbild einer Quelle).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

const (
	aliasSenderPrefix = "@@omp-migrate-sender:"
	aliasNodePrefix   = "@@omp-migrate-node"
	maxStateBytes     = 1 << 20
	callTimeout       = 3 * time.Second
)

// restoreRetries/restoreRetryDelay: wie workflows.restoreStateRetries — ein Mischer löst die
// neue Quelle erst auf, wenn Registry und MXL-Flow sichtbar sind.
var (
	restoreRetries    = 8
	restoreRetryDelay = 2 * time.Second
)

type consumerState struct {
	apiBaseURL string
	aliased    json.RawMessage
}

type carried struct {
	consumers []consumerState
	// oldIDs: alte Node-/Sender-ID → Alias.
	oldIDs map[string]string
	// oldSenders: Sender der alten Instanz in der Reihenfolge der Aliasse.
	oldSenders []registry.SenderView
	ownParams  map[string]json.RawMessage
	// ownState: der eigene /state der migrierten Instanz (z. B. Quellenwahl eines Switchers,
	// Programm/Preset eines Mixers) — Werte, die nicht als schreibbarer Parameter existieren.
	ownState json.RawMessage
	// oldBridges: Instanzen der Brücken, die zur alten Instanz gehörten (Kap. 108) — nach dem Umzug zu stoppen.
	oldBridges []string
}

func (s *Service) client() *http.Client {
	if s.httpClient != nil {
		return s.httpClient
	}
	return http.DefaultClient
}

// captureCarried liest (VOR dem Stop) die Referenzen anderer Nodes und — mit own — die eigenen Parameter und den
// eigenen Zustand (own=false bei einer verlorenen Instanz: ihre Node-API antwortet nicht mehr).
func (s *Service) captureCarried(oldNode registry.NodeView, own bool) carried {
	var c carried
	toAlias := map[string]string{oldNode.ID: aliasNodePrefix}
	for i, sn := range oldNode.Senders {
		toAlias[sn.ID] = fmt.Sprintf("%s%d", aliasSenderPrefix, i)
	}
	c.oldIDs, c.oldSenders = toAlias, oldNode.Senders
	for _, n := range s.nodes.List() {
		if n.ID == oldNode.ID || n.APIBaseURL == "" {
			continue
		}
		raw, err := getJSON(s.client(), n.APIBaseURL+"/state")
		if err != nil {
			continue // Node ohne /state
		}
		references := false
		for id := range toAlias {
			if strings.Contains(string(raw), id) {
				references = true
				break
			}
		}
		if !references {
			continue
		}
		aliased, err := mapStrings(raw, toAlias)
		if err != nil {
			continue
		}
		c.consumers = append(c.consumers, consumerState{apiBaseURL: n.APIBaseURL, aliased: aliased})
	}
	if own && oldNode.APIBaseURL != "" {
		c.ownParams = s.captureParams(oldNode.APIBaseURL)
		if raw, err := getJSON(s.client(), oldNode.APIBaseURL+"/state"); err == nil {
			// Eigene IDs aliasieren (z. B. ein Mixer, der seine eigenen Ebenen referenziert).
			if aliased, err := mapStrings(raw, toAlias); err == nil {
				c.ownState = aliased
			}
		}
	}
	return c
}

// restoreOwnState spielt den eigenen Zustand der neuen Instanz VOR dem Verkabeln zurück: Nodes mit
// dynamischen Receivern (Viewer-Audio-Eingänge, Mischerkanäle) legen diese erst dadurch an, und die
// Kanten referenzieren sie per Index. Liefert den danach aktuellen Node (mit allen Receivern).
func (s *Service) restoreOwnState(c carried, newNode registry.NodeView) registry.NodeView {
	if len(c.ownState) == 0 || newNode.APIBaseURL == "" {
		return newNode
	}
	fromAlias := c.successors(newNode)
	resolved, err := mapStrings(c.ownState, fromAlias)
	if err != nil {
		return newNode
	}
	if err := s.postStateVerified(newNode.APIBaseURL, resolved); err != nil {
		slog.Warn("instancemigrate: eigener Zustand nicht wiederhergestellt", "node", newNode.APIBaseURL, "error", err)
	}
	return newNode
}

// successors liefert Alias → ID an der neuen Instanz. Zugeordnet wird nach Format und Label: die Registry liefert die Sender in
// wechselnder Reihenfolge (zuletzt Gemeldetes zuerst), nach der Position gerieten die Tongruppen durcheinander.
func (c carried) successors(newNode registry.NodeView) map[string]string {
	out := map[string]string{aliasNodePrefix: newNode.ID}
	for _, p := range workflows.SenderPairs(c.oldSenders, newNode.Senders) {
		out[c.oldIDs[p[0]]] = p[1]
	}
	return out
}

// awaitSenders wartet (bis 10 s), bis der Node so viele Sender gemeldet hat.
func (s *Service) awaitSenders(node registry.NodeView, want int) registry.NodeView {
	if want <= 0 {
		return node
	}
	return s.awaitEdgePorts(node, []edgeRef{{side: "output", index: want - 1}})
}

// awaitEdgePorts wartet (bis 10 s), bis der neue Node so viele Sender/Receiver registriert hat, wie
// die zu verkabelnden Kanten per Index brauchen — dynamisch angelegte Ports (Geräte eines
// Device-Hubs, Viewer-Audio-Eingänge) erscheinen erst nach der Registrierung. Liefert den
// aktuellen Node.
func (s *Service) awaitEdgePorts(newNode registry.NodeView, edges []edgeRef) registry.NodeView {
	needOut, needIn := 0, 0
	for _, e := range edges {
		if e.side == "output" && e.index+1 > needOut {
			needOut = e.index + 1
		}
		if e.side == "input" && e.index+1 > needIn {
			needIn = e.index + 1
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if n, ok := s.findNodeByInstance(newNode.InstanceID); ok {
			newNode = n
		}
		if len(newNode.Senders) >= needOut && len(newNode.Receivers) >= needIn {
			break
		}
		time.Sleep(registrationPollInterval)
	}
	return newNode
}

// restoreCarried spielt Parameter und Referenzen gegen die IDs der neuen Instanz zurück.
func (s *Service) restoreCarried(c carried, newNode registry.NodeView) {
	if newNode.APIBaseURL != "" {
		for name, value := range c.ownParams {
			if err := s.patchParam(newNode.APIBaseURL, name, value); err != nil {
				slog.Warn("instancemigrate: Parameter nicht übertragen", "param", name, "error", err)
			}
		}
	}
	// Ein Node meldet sich, bevor alle seine Sender da sind (die Tongruppen eines Players kommen nach dem Bild): auf die alte
	// Anzahl warten, sonst behielten die Nachbarn für die noch fehlenden ihre toten IDs (Kap. 127).
	if len(c.consumers) > 0 {
		newNode = s.awaitSenders(newNode, len(c.oldIDs)-1)
	}
	fromAlias := c.successors(newNode)
	for _, cs := range c.consumers {
		if err := s.restoreConsumer(cs, c.oldIDs, fromAlias); err != nil {
			slog.Warn("instancemigrate: Referenzen im Nachbar-Node nicht wiederhergestellt", "node", cs.apiBaseURL, "error", err)
		}
	}
}

// restoreConsumer trägt die neuen IDs in den AKTUELLEN Zustand eines laufenden Nachbarn ein. Bis Kap. 127 wurde der vor dem
// Stopp erfasste Zustand komplett zurückgespielt: hatte die Sendeautomation inzwischen geschnitten, nahm das den Schnitt zurück.
func (s *Service) restoreConsumer(cs consumerState, oldIDs, fromAlias map[string]string) error {
	var captured interface{}
	if err := json.Unmarshal(cs.aliased, &captured); err != nil {
		return err
	}
	var lastErr error
	for attempt := 1; attempt <= restoreRetries; attempt++ {
		if attempt > 1 {
			time.Sleep(restoreRetryDelay)
		}
		current, done, err := s.mergeIntoConsumer(cs.apiBaseURL, captured, oldIDs, fromAlias)
		if err != nil {
			lastErr = err
			continue
		}
		if done {
			return unresolvedRefs(captured, current, oldIDs, fromAlias)
		}
		lastErr = fmt.Errorf("neue Quelle noch nicht übernommen (Registry-/Flow-Verzögerung)")
		time.Sleep(200 * time.Millisecond)
		if raw, err := getJSON(s.client(), cs.apiBaseURL+"/state"); err == nil && json.Unmarshal(raw, &current) == nil &&
			reflect.DeepEqual(mergeRefs(captured, current, oldIDs, fromAlias), current) {
			return unresolvedRefs(captured, current, oldIDs, fromAlias)
		}
	}
	return lastErr
}

// consumerMu: Lesen, Ändern und Zurückschreiben eines Nachbar-Zustands gehören zusammen. Werden zwei seiner Quellen gleichzeitig
// neu gestartet, trüge die eine sonst die tote ID der anderen wieder ein.
var consumerMu sync.Mutex

// mergeIntoConsumer liefert den gelesenen Zustand und ob darin nichts mehr zu ändern war.
func (s *Service) mergeIntoConsumer(apiBaseURL string, captured interface{}, oldIDs, fromAlias map[string]string) (interface{}, bool, error) {
	consumerMu.Lock()
	defer consumerMu.Unlock()
	raw, err := getJSON(s.client(), apiBaseURL+"/state")
	if err != nil {
		return nil, false, err
	}
	var current interface{}
	if err := json.Unmarshal(raw, &current); err != nil {
		return nil, false, err
	}
	merged := mergeRefs(captured, current, oldIDs, fromAlias)
	if reflect.DeepEqual(merged, current) {
		return current, true, nil
	}
	body, err := json.Marshal(merged)
	if err != nil {
		return nil, false, err
	}
	return current, false, s.send(http.MethodPost, apiBaseURL+"/state", body)
}

// unresolvedRefs meldet Referenzen auf Sender, für die es an der neuen Instanz keinen Nachfolger gibt.
func unresolvedRefs(captured, current interface{}, oldIDs, fromAlias map[string]string) error {
	same := make(map[string]string, len(oldIDs))
	for _, alias := range oldIDs {
		same[alias] = alias
	}
	raw, err := json.Marshal(mergeRefs(captured, current, oldIDs, same))
	if err != nil {
		return err
	}
	open := 0
	for alias := range same {
		if _, ok := fromAlias[alias]; !ok && bytes.Contains(raw, []byte(`"`+alias+`"`)) {
			open++
		}
	}
	if open > 0 {
		return fmt.Errorf("%d Quelle(n) ohne Nachfolger: die neue Instanz meldet weniger Sender als die alte", open)
	}
	return nil
}

// mergeRefs liefert current mit den neuen IDs: überall, wo noch eine alte ID steht, und dort, wo vor dem Stopp eine stand und
// der Node die verschwundene Quelle inzwischen fallen ließ (leer). Alles andere bleibt, wie es jetzt ist.
func mergeRefs(captured, current interface{}, oldIDs, fromAlias map[string]string) interface{} {
	resolve := func(alias string) (string, bool) {
		id, ok := fromAlias[alias]
		return id, ok
	}
	if was, ok := captured.(string); ok {
		if id, isRef := resolve(was); isRef && (current == nil || current == "") {
			return id
		}
	}
	switch cur := current.(type) {
	case string:
		if alias, ok := oldIDs[cur]; ok {
			if id, ok := resolve(alias); ok {
				return id
			}
		}
		return cur
	case []interface{}:
		was, _ := captured.([]interface{})
		out := make([]interface{}, len(cur))
		for i, e := range cur {
			var w interface{}
			if len(was) == len(cur) {
				w = was[i]
			}
			out[i] = mergeRefs(w, e, oldIDs, fromAlias)
		}
		return out
	case map[string]interface{}:
		was, _ := captured.(map[string]interface{})
		out := make(map[string]interface{}, len(cur))
		for k, e := range cur {
			out[k] = mergeRefs(was[k], e, oldIDs, fromAlias)
		}
		return out
	default:
		return current
	}
}

func (s *Service) postStateVerified(apiBaseURL string, state json.RawMessage) error {
	var lastErr error
	for attempt := 1; attempt <= restoreRetries; attempt++ {
		if attempt > 1 {
			time.Sleep(restoreRetryDelay)
		}
		if err := s.send(http.MethodPost, apiBaseURL+"/state", state); err != nil {
			lastErr = err
			continue
		}
		time.Sleep(200 * time.Millisecond)
		after, err := getJSON(s.client(), apiBaseURL+"/state")
		if err != nil {
			lastErr = err
			continue
		}
		if jsonEqual(after, state) {
			return nil
		}
		lastErr = fmt.Errorf("zurückgelesener Zustand weicht ab (Registry-/Flow-Verzögerung)")
	}
	return lastErr
}

func (s *Service) captureParams(apiBaseURL string) map[string]json.RawMessage {
	raw, err := getJSON(s.client(), apiBaseURL+"/descriptor.json")
	if err != nil {
		return nil
	}
	var d struct {
		Parameters []struct {
			Name     string `json:"name"`
			ReadOnly bool   `json:"readonly"`
		} `json:"parameters"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return nil
	}
	out := map[string]json.RawMessage{}
	for _, p := range d.Parameters {
		if p.ReadOnly {
			continue
		}
		v, err := getJSON(s.client(), apiBaseURL+"/params/"+p.Name)
		if err != nil {
			continue
		}
		var body struct {
			Value json.RawMessage `json:"value"`
		}
		if json.Unmarshal(v, &body) == nil && len(body.Value) > 0 {
			out[p.Name] = body.Value
		}
	}
	return out
}

func (s *Service) patchParam(apiBaseURL, name string, value json.RawMessage) error {
	payload, _ := json.Marshal(struct {
		Value json.RawMessage `json:"value"`
	}{value})
	return s.send(http.MethodPatch, apiBaseURL+"/params/"+name, payload)
}

func (s *Service) send(method, url string, body []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s: status %d", method, url, resp.StatusCode)
	}
	return nil
}

func getJSON(client *http.Client, url string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: status %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxStateBytes))
	if err != nil {
		return nil, err
	}
	if !json.Valid(body) {
		return nil, fmt.Errorf("GET %s: kein gültiges JSON", url)
	}
	return body, nil
}

func jsonEqual(a, b json.RawMessage) bool {
	var x, y interface{}
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// mapStrings ersetzt rekursiv jeden String-Wert, der in lookup vorkommt (schemafrei).
func mapStrings(raw json.RawMessage, lookup map[string]string) (json.RawMessage, error) {
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return json.Marshal(substitute(v, lookup))
}

func substitute(v interface{}, lookup map[string]string) interface{} {
	switch val := v.(type) {
	case string:
		if r, ok := lookup[val]; ok {
			return r
		}
		return val
	case []interface{}:
		out := make([]interface{}, len(val))
		for i, e := range val {
			out[i] = substitute(e, lookup)
		}
		return out
	case map[string]interface{}:
		out := make(map[string]interface{}, len(val))
		for k, e := range val {
			out[k] = substitute(e, lookup)
		}
		return out
	default:
		return val
	}
}
