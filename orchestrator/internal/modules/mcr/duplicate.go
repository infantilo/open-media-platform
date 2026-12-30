package mcr

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Event duplizieren und als Vorlage speichern (MCR-Durchsicht U12).

// replaceIDs setzt in einem JSON-Wert die alten Leitungskennungen auf die neuen (nur ganze Zeichenketten).
func replaceIDs(raw json.RawMessage, ids map[string]string) json.RawMessage {
	if len(raw) == 0 || len(ids) == 0 {
		return raw
	}
	s := string(raw)
	for old, nu := range ids {
		s = strings.ReplaceAll(s, `"`+old+`"`, `"`+nu+`"`)
	}
	return json.RawMessage(s)
}

// copyLines gibt jeder Leitung eine neue Kennung und zieht Verweise aufeinander (Rückweg aus einer Leitung) nach.
func copyLines(lines []Line) ([]Line, map[string]string) {
	ids := map[string]string{}
	out := make([]Line, len(lines))
	for i, l := range lines {
		id := newID()
		ids[l.ID] = id
		l.ID, l.RoleBase = id, ""
		out[i] = l
	}
	for i := range out {
		out[i].Intercom = replaceIDs(out[i].Intercom, ids)
	}
	return out, ids
}

// Duplicate legt aus einem Event ein neues an: Leitungen, Einstellungen, Sprechwege und Mitglieder; nicht Zustand, Workflow,
// Alarme oder Aufzeichnungen.
func (s *Service) Duplicate(ctx context.Context, id, name string, start, end *time.Time, actor string) (Event, error) {
	src, err := s.St.GetEvent(ctx, id)
	if err != nil {
		return src, err
	}
	lines, ids := copyLines(src.Lines)
	return s.CreateEvent(ctx, NewEventInput{Name: name, PlannedStart: start, PlannedEnd: end, Owner: src.Owner, OwnerGroup: src.OwnerGroup, HouseFormat: src.HouseFormat,
		Chain: src.Chain, Monitoring: replaceIDs(src.Monitoring, ids), Lines: lines, Members: src.Members, IntercomLinks: remapLinks(src.IntercomLinks, ids), Slots: src.Slots}, actor)
}

// SaveAsTemplate übernimmt Leitungen und Einstellungen eines Events in eine neue Vorlage.
func (s *Service) SaveAsTemplate(ctx context.Context, id, name, description, actor string) (Template, error) {
	e, err := s.St.GetEvent(ctx, id)
	if err != nil {
		return Template{}, err
	}
	var slots json.RawMessage
	if len(e.Slots) > 0 {
		slots = e.Slots
	}
	t := Template{Name: strings.TrimSpace(name), Description: strings.TrimSpace(description), Lines: e.Lines, HouseFormat: e.HouseFormat,
		IntercomLinks: e.IntercomLinks, Monitoring: e.Monitoring, Chain: e.Chain, Slots: slots}
	if err := s.ValidateTemplate(&t); err != nil {
		return t, err
	}
	return s.St.CreateTemplate(ctx, t, actor)
}

func (a *api) duplicateEvent() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name         string     `json:"name"`
			PlannedStart *time.Time `json:"plannedStart"`
			PlannedEnd   *time.Time `json:"plannedEnd"`
		}
		if err := readBody(r, &in); err != nil {
			writeErr(w, err)
			return
		}
		if _, ok := a.authorize(w, r, r.PathValue("id"), ActView); !ok {
			return
		}
		out, err := a.svc.Duplicate(r.Context(), r.PathValue("id"), in.Name, in.PlannedStart, in.PlannedEnd, actorOf(r))
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 201, out)
	}
}

func (a *api) eventAsTemplate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if err := readBody(r, &in); err != nil {
			writeErr(w, err)
			return
		}
		if _, ok := a.authorize(w, r, r.PathValue("id"), ActView); !ok {
			return
		}
		out, err := a.svc.SaveAsTemplate(r.Context(), r.PathValue("id"), in.Name, in.Description, actorOf(r))
		if err != nil {
			writeErr(w, err)
			return
		}
		a.svc.audit(actorOf(r), out.ID, "template.create", map[string]any{"name": out.Name, "fromEvent": r.PathValue("id")})
		writeJSON(w, 201, out)
	}
}
