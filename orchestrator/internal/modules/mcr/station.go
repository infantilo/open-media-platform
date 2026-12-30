package mcr

import (
	"context"
	"net/http"
	"time"
)

// Gemeinsamer Abhörplatz (MCR-Durchsicht F13): eine Station für alle Arbeitsplätze, mit sichtbarer Belegung. Abhören und Messgerät
// sind zwei Geräte der Station und werden getrennt belegt. Wer eine fremde Belegung ablöst, muss das bestätigen; eine offene Ansicht
// verlängert die Nutzung, „Freigeben“ beendet sie. Die Belegung steht nur im Speicher: nach einem Neustart des Orchestrators gilt die
// Station als frei und wird nach `stationIdle` abgebaut.

// Occupancy sagt, wer gerade welche Leitung auf einem Gerät der Station hat.
type Occupancy struct {
	Action    string    `json:"action"`
	EventID   string    `json:"eventId,omitempty"`
	LineID    string    `json:"lineId,omitempty"`
	EventName string    `json:"eventName,omitempty"`
	LineName  string    `json:"lineName,omitempty"`
	By        string    `json:"by"`
	Since     time.Time `json:"since"`
}

// occupy trägt die Belegung ein. Hat eine andere Person dort eine andere Leitung, braucht es `takeover`.
func (rt *Runtime) occupy(o Occupancy, takeover bool) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	cur, busy := rt.station[o.Action]
	if busy && cur.By != o.By && (cur.EventID != o.EventID || cur.LineID != o.LineID) && !takeover && time.Since(rt.stationUsed) <= stationIdle {
		e := opErr("station_busy", "Der Abhörplatz ist belegt: %s · %s (%s)", cur.EventName, cur.LineName, cur.By)
		e.Data = map[string]any{"eventId": cur.EventID, "lineId": cur.LineID, "eventName": cur.EventName, "lineName": cur.LineName, "by": cur.By, "since": cur.Since}
		return e
	}
	if rt.station == nil {
		rt.station = map[string]Occupancy{}
	}
	if busy && cur.By == o.By && cur.EventID == o.EventID && cur.LineID == o.LineID {
		o.Since = cur.Since
	}
	rt.station[o.Action] = o
	rt.stationUsed = time.Now()
	return nil
}

// restore nimmt eine Belegung zurück, deren Weiterleitung gescheitert ist.
func (rt *Runtime) restoreOccupancy(action string, prev Occupancy, had bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if had {
		rt.station[action] = prev
	} else {
		delete(rt.station, action)
	}
}

// StationState liefert die aktuellen Belegungen (Abhören zuerst).
func (rt *Runtime) StationState() []Occupancy {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	out := []Occupancy{}
	for _, a := range []string{StationActListen, StationActMeter} {
		if o, ok := rt.station[a]; ok {
			out = append(out, o)
		}
	}
	return out
}

// TouchStation verlängert die Nutzung, solange eine Ansicht die Station offen hat.
func (rt *Runtime) TouchStation() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.station) > 0 {
		rt.stationUsed = time.Now()
	}
}

// ReleaseStation gibt ein Gerät frei; ist danach keines mehr belegt, wird die Station gestoppt.
func (rt *Runtime) ReleaseStation(ctx context.Context, action string) error {
	rt.mu.Lock()
	delete(rt.station, action)
	free := len(rt.station) == 0
	rt.mu.Unlock()
	if !free {
		return nil
	}
	w, ok := rt.stationWorkflow()
	if !ok || w.Status == "stopped" || w.Status == "" {
		return nil
	}
	return rt.Wf.Stop(ctx, w.ID, true)
}

// ---- HTTP ----

func (a *api) stationState() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me := actorOf(r)
		out := []Occupancy{}
		if a.svc.Run != nil {
			who := a.actor(r)
			for _, o := range a.svc.Run.StationState() {
				// Namen eines Events, das die Person nicht sehen darf, bleiben verborgen.
				if e, err := a.svc.GetEvent(r.Context(), o.EventID); err != nil || !Allowed(who, e, ActView) {
					o.EventID, o.LineID, o.EventName, o.LineName = "", "", "", ""
				}
				out = append(out, o)
			}
		}
		writeJSON(w, 200, map[string]any{"occupancy": out, "me": me, "idleSeconds": int(stationIdle.Seconds())})
	}
}

func (a *api) stationKeepalive() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.svc.Run != nil {
			a.svc.Run.TouchStation()
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// releaseStation: freigeben darf, wer die Belegung selbst gesetzt hat oder das Event bedienen darf.
func (a *api) releaseStation() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.noRuntime(w) {
			return
		}
		action := r.PathValue("action")
		for _, o := range a.svc.Run.StationState() {
			if o.Action != action {
				continue
			}
			if o.By != actorOf(r) {
				if _, ok := a.authorize(w, r, o.EventID, ActTest); !ok {
					return
				}
			}
		}
		if err := a.svc.Run.ReleaseStation(r.Context(), action); err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
