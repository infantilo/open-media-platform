package mcr

// Sendewege: ein Event mit Richtung `distribution` überwacht abgehende Leitungen. Die Eingangsseite jeder Leitung ist das
// Signal, wie es am letzten Übergabepunkt ankommt (Rückholsignal, Empfang, Abgriff); `handover` nennt den Übergabepunkt
// und den sendenden Node, dessen Zustand zusätzlich überwacht wird.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
)

const (
	DirIncoming     = "incoming"
	DirDistribution = "distribution"

	KindSenderDown = "signal-senderDown"
	KindSenderLoss = "signal-senderLoss"

	defaultMaxLossPermille = 20
	// senderStrikes: so viele Abgleiche in Folge muss ein Befund anstehen (Verbindungsaufbau ist kein Ausfall).
	senderStrikes = 2
)

// Handover beschreibt das Ende eines Sendewegs.
type Handover struct {
	Point   string `json:"point,omitempty"`
	Partner string `json:"partner,omitempty"`
	Contact string `json:"contact,omitempty"`
	Note    string `json:"note,omitempty"`
	// Sender: Name der Instanz, die auf diesen Weg sendet (leer = nicht von dieser Plattform).
	Sender          string `json:"sender,omitempty"`
	MaxLossPermille int    `json:"maxLossPermille,omitempty"`
}

// ParseHandover liest und prüft die Angaben (fehlt/null = leer).
func ParseHandover(raw json.RawMessage) (Handover, error) {
	var h Handover
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return h, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&h); err != nil {
		return h, fmt.Errorf("Übergabepunkt: %v", err)
	}
	for name, v := range map[string]string{"point": h.Point, "partner": h.Partner, "contact": h.Contact, "sender": h.Sender} {
		if len(v) > 200 {
			return h, fmt.Errorf("Übergabepunkt: %s ist länger als 200 Zeichen", name)
		}
	}
	if len(h.Note) > 2000 {
		return h, fmt.Errorf("Übergabepunkt: note ist länger als 2000 Zeichen")
	}
	if h.MaxLossPermille < 0 || h.MaxLossPermille > 1000 {
		return h, fmt.Errorf("Übergabepunkt: maxLossPermille liegt zwischen 0 und 1000")
	}
	return h, nil
}

var senderParams = []string{"contrib.state", "contrib.lossPermille", "contrib.lastError"}

// SenderState ist der Befund über den sendenden Node einer Leitung.
type SenderState struct {
	Found  bool           `json:"found"`
	Online bool           `json:"online"`
	Params map[string]any `json:"params,omitempty"`
}

func (rt *Runtime) senderState(ctx context.Context, label string) SenderState {
	var st SenderState
	if rt.Sender == nil {
		return st
	}
	inst, online, found := rt.Sender(label)
	st.Found, st.Online = found, online
	if found && online {
		if p, err := rt.readParams(ctx, inst, senderParams); err == nil {
			st.Params = p
		}
	}
	return st
}

// senderFindings: welche der beiden Alarmarten anstehen (Art → Text).
func senderFindings(h Handover, st SenderState) map[string]string {
	out := map[string]string{}
	switch {
	case !st.Found || !st.Online:
		out[KindSenderDown] = "Sender „" + h.Sender + "“ läuft nicht"
	default:
		if s, ok := st.Params["contrib.state"].(string); ok && s != "playing" {
			text := "Sender „" + h.Sender + "“ sendet nicht (" + s + ")"
			if e := str(st.Params, "contrib.lastError"); e != "" {
				text += ": " + e
			}
			out[KindSenderDown] = text
			return out
		}
		limit := h.MaxLossPermille
		if limit == 0 {
			limit = defaultMaxLossPermille
		}
		if v, ok := st.Params["contrib.lossPermille"].(float64); ok && v > float64(limit) {
			out[KindSenderLoss] = fmt.Sprintf("Sender „%s“: Paketverlust %.0f ‰ (Grenze %d ‰)", h.Sender, v, limit)
		}
	}
	return out
}

// watchSenders führt die Sender-Alarme eines laufenden Sendewegs. Läuft im Abgleich unter der Event-Sperre.
func (rt *Runtime) watchSenders(ctx context.Context, s *Service, e Event) {
	if rt.Sender == nil || e.Direction != DirDistribution || (e.State != StateTesting && e.State != StateLive) {
		return
	}
	for _, l := range e.Lines {
		h, err := ParseHandover(l.Handover)
		if err != nil {
			continue
		}
		found := map[string]string{}
		if h.Sender != "" && !EffectiveMon(e.Monitoring, l.Monitoring).Off() {
			found = senderFindings(h, rt.senderState(ctx, h.Sender))
		}
		for _, kind := range []string{KindSenderDown, KindSenderLoss} {
			key := e.ID + "/" + l.ID + "/" + kind
			text, bad := found[kind]
			rt.mu.Lock()
			if rt.strikes == nil {
				rt.strikes = map[string]int{}
			}
			if bad {
				rt.strikes[key]++
			} else {
				delete(rt.strikes, key)
			}
			n := rt.strikes[key]
			rt.mu.Unlock()
			switch {
			case bad && n >= senderStrikes:
				sev := "warning"
				if kind == KindSenderDown {
					sev = "error"
				}
				a, created, err := s.St.RaiseAlarm(ctx, Alarm{EventID: e.ID, LineID: l.ID, LineName: l.Name, Kind: kind, Severity: sev, Text: l.Name + ": " + text})
				if err != nil {
					slog.Warn("mcr: Sender-Alarm", "event", e.ID, "error", err)
				} else if created {
					rt.onAlarm(ctx, s, e, a, true)
				}
			case !bad:
				if a, ok, err := s.St.ClearAlarm(ctx, e.ID, l.ID, kind); err == nil && ok {
					rt.onAlarm(ctx, s, e, a, false)
				}
			}
		}
	}
}
