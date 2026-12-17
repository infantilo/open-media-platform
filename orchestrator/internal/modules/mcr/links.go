package mcr

// Intercom-Verknüpfungen eines Events (UMSETZUNG Kapitel 114.2/114.4/114.5, docs/entwuerfe/ENTWURF-MCR-INTERCOM.md).
//
// Event-/Vorlagen-JSON `intercomLinks`:
//
//	{"leadMinutes": 15, "links": [{"id": "k1",
//	   "channel": {"type": "existing", "channelId": 3} | {"type": "event", "name": "Produktion"}
//	            | {"type": "line", "lineId": "…", "lineAudio": true, "lineReturn": true},
//	   "members": [{"type": "role", "role": "lead", "mode": "both"|"talk"|"listen"} | {"type": "user"|"group", "name": "…"}
//	               | {"type": "party", "partyId": 3} | {"type": "sender"}]}]}
//
// Aufgelöst wird hier (Event-Rollen, sendender Workflow); der Intercom-Dienst bekommt nur Kanäle, Personen, Gruppen und
// Sprechstellen und überlagert sie seiner Handkonfiguration. Der Abgleich ist wiederholbar und läuft im Takt des Leaders:
// damit sind Mitgliederwechsel, Änderungen am Event, Tally-Wechsel und Neustarts ohne Sonderwege abgedeckt.

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/ref"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

const (
	LinkExisting = "existing"
	LinkEvent    = "event"
	LinkLine     = "line"

	maxLinks = 24
	// linkRefresh: auch ohne Änderung wird der Satz so oft erneut geschickt (Neustart/Datenverlust des Intercoms).
	linkRefresh = 10 * time.Second
	// linkWarnPrefix kennzeichnet die Warnungen dieses Abgleichs unter den Warnungen des Events.
	linkWarnPrefix = "Intercom: "
)

type LinkMember struct {
	Type    string  `json:"type"` // role | user | group | party | sender
	Role    string  `json:"role,omitempty"`
	Name    string  `json:"name,omitempty"`
	PartyID ref.Ref `json:"partyId,omitempty"`
	Mode    string  `json:"mode,omitempty"` // both (Standard) | talk | listen
}

type LinkTarget struct {
	Type       string  `json:"type"`
	ChannelID  ref.Ref `json:"channelId,omitempty"`
	Name       string  `json:"name,omitempty"`
	LineID     string  `json:"lineId,omitempty"`
	LineAudio  bool    `json:"lineAudio,omitempty"`
	LineReturn bool    `json:"lineReturn,omitempty"`
}

type Link struct {
	ID      string       `json:"id"`
	Channel LinkTarget   `json:"channel"`
	Members []LinkMember `json:"members"`
}

type LinkSet struct {
	LeadMinutes int    `json:"leadMinutes,omitempty"`
	Links       []Link `json:"links"`
}

// ParseLinks liest den Satz; leer bzw. null = keiner.
func ParseLinks(raw json.RawMessage) (LinkSet, error) {
	var s LinkSet
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return s, nil
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, bad("Intercom: ungültiges JSON")
	}
	return s, nil
}

// ValidateLinks prüft den Satz gegen die Leitungen.
func ValidateLinks(raw json.RawMessage, lines []Line) error {
	s, err := ParseLinks(raw)
	if err != nil {
		return err
	}
	if len(s.Links) > maxLinks {
		return bad("Intercom: höchstens %d Sprechwege", maxLinks)
	}
	if s.LeadMinutes < 0 || s.LeadMinutes > 24*60 {
		return bad("Intercom: Vorlauf 0 bis 1440 Minuten")
	}
	ids := map[string]bool{}
	for i, l := range s.Links {
		at := fmt.Sprintf("Intercom, Sprechweg %d", i+1)
		if l.ID == "" || ids[l.ID] {
			return bad("%s: ID fehlt oder ist doppelt", at)
		}
		ids[l.ID] = true
		switch l.Channel.Type {
		case LinkExisting:
			if l.Channel.ChannelID == "" {
				return bad("%s: kein Kanal gewählt", at)
			}
		case LinkEvent:
			if strings.TrimSpace(l.Channel.Name) == "" || len(l.Channel.Name) > 40 {
				return bad("%s: Name (bis 40 Zeichen) fehlt", at)
			}
		case LinkLine:
			if !slices.ContainsFunc(lines, func(x Line) bool { return x.ID == l.Channel.LineID }) {
				return bad("%s: Leitung nicht gefunden", at)
			}
		default:
			return bad("%s: Art „%s“ unbekannt (existing, event, line)", at, l.Channel.Type)
		}
		for _, m := range l.Members {
			switch m.Mode {
			case "", "both", "talk", "listen":
			default:
				return bad("%s: Betriebsart „%s“ unbekannt", at, m.Mode)
			}
			ok := false
			switch m.Type {
			case "role":
				ok = eventRoles[m.Role]
			case "user", "group":
				ok = strings.TrimSpace(m.Name) != ""
			case "party":
				ok = m.PartyID != ""
			case "sender":
				ok = true
			}
			if !ok {
				return bad("%s: unvollständiger Teilnehmer (%s)", at, m.Type)
			}
		}
	}
	return nil
}

// wire-Formen der Vertragsrolle `event.links.set`.
type wireMember struct {
	Users   []string  `json:"users,omitempty"`
	Groups  []string  `json:"groups,omitempty"`
	Parties []ref.Ref `json:"parties,omitempty"`
	Talk    bool      `json:"talk"`
	Listen  bool      `json:"listen"`
}

type wireChannel struct {
	Key      string       `json:"key"`
	Existing ref.Ref      `json:"existing,omitempty"`
	Name     string       `json:"name,omitempty"`
	Program  bool         `json:"program,omitempty"`
	Output   bool         `json:"output,omitempty"`
	Members  []wireMember `json:"members"`
}

type wireLinks struct {
	Name     string        `json:"name"`
	Channels []wireChannel `json:"channels"`
}

type wireReply struct {
	Channels []struct {
		Key    string `json:"key"`
		RetIn  int    `json:"ret_in"`
		MixOut int    `json:"mix_out"`
	} `json:"channels"`
	Warnings []string `json:"warnings"`
}

// ResolveLinks löst den Satz zum Auftrag an den Dienst auf. Rein. `senders(lineID)` liefert die Sprechstellen der Workflows,
// die diese Leitung gerade senden (lineID "" = irgendeine Leitung des Events).
func ResolveLinks(e Event, set LinkSet, senders func(lineID string) []ref.Ref) (wireLinks, []string) {
	out := wireLinks{Name: e.Name, Channels: []wireChannel{}}
	var warns []string
	for _, l := range set.Links {
		c := wireChannel{Key: l.ID, Members: []wireMember{}}
		lineID := ""
		switch l.Channel.Type {
		case LinkExisting:
			c.Existing = l.Channel.ChannelID
		case LinkEvent:
			c.Name = e.Name + " " + l.Channel.Name
		case LinkLine:
			i := slices.IndexFunc(e.Lines, func(x Line) bool { return x.ID == l.Channel.LineID })
			if i < 0 {
				warns = append(warns, "Sprechweg zu einer Leitung, die es nicht mehr gibt")
				continue
			}
			lineID = l.Channel.LineID
			c.Name = e.Name + " " + e.Lines[i].Name
			c.Program, c.Output = l.Channel.LineAudio, l.Channel.LineReturn
			// Die Rückleitung gehört schon dem Rückweg der Leitung: nie zwei Quellen auf einem Empfänger.
			if rp := PlanReturn(e.Lines[i], e.Lines); c.Output && rp.Wanted && rp.Mode == "mix" {
				c.Output = false
				warns = append(warns, fmt.Sprintf("Leitung „%s“: die Rückleitung trägt schon den Rückweg, der Kanal-Mix kommt nicht darauf", e.Lines[i].Name))
			}
		}
		for _, m := range l.Members {
			w := wireMember{Talk: m.Mode != "listen", Listen: m.Mode != "talk"}
			switch m.Type {
			case "user":
				w.Users = []string{m.Name}
			case "group":
				w.Groups = []string{m.Name}
			case "party":
				w.Parties = []ref.Ref{m.PartyID}
			case "sender":
				w.Parties = senders(lineID)
			case "role":
				if m.Role == RoleLead {
					if e.Owner != "" {
						w.Users = append(w.Users, e.Owner)
					}
					if e.OwnerGroup != "" {
						w.Groups = append(w.Groups, e.OwnerGroup)
					}
				}
				for _, x := range e.Members {
					if x.Role != m.Role {
						continue
					}
					if x.SubjectType == "group" {
						w.Groups = append(w.Groups, x.Subject)
					} else if !slices.Contains(w.Users, x.Subject) {
						w.Users = append(w.Users, x.Subject)
					}
				}
			}
			if len(w.Users)+len(w.Groups)+len(w.Parties) > 0 {
				c.Members = append(c.Members, w)
			}
		}
		out.Channels = append(out.Channels, c)
	}
	return out, warns
}

type linkRun struct {
	payload string    // zuletzt bestätigter Auftrag
	sent    time.Time // wann
	reply   wireReply
	wired   map[string]string // "<Empfänger>" → "<Sender>"
	warns   []string
	senders map[string][]ref.Ref // letzter bekannter Stand je Leitung (bei unvollständigem Tally gehalten)
}

// linksActive: gelten die Verknüpfungen jetzt? Test und Sendung, mit Vorlauf auch schon vor dem geplanten Beginn.
func linksActive(e Event, set LinkSet, now time.Time) bool {
	switch e.State {
	case StateTesting, StateLive:
		return true
	case StatePlanned:
		if set.LeadMinutes <= 0 || e.PlannedStart == nil {
			return false
		}
		end := e.PlannedStart.Add(12 * time.Hour)
		if e.PlannedEnd != nil {
			end = *e.PlannedEnd
		}
		return !now.Before(e.PlannedStart.Add(-time.Duration(set.LeadMinutes)*time.Minute)) && now.Before(end)
	}
	return false
}

// senderParties: Sprechstellen der Workflows, die gerade eine der Leitungen senden.
func (rt *Runtime) senderParties(s *Service, e Event, lineID string) ([]ref.Ref, bool) {
	if rt.Monitor == nil || rt.Tally == nil || e.WorkflowID == "" {
		return nil, true
	}
	if !rt.Tally.settled() {
		return nil, false
	}
	wf, err := rt.Wf.Get(e.WorkflowID)
	if err != nil {
		return nil, false
	}
	_, roles, err := rt.definitionFor(s, e)
	if err != nil {
		return nil, false
	}
	all, err := rt.listWorkflows()
	if err != nil {
		return nil, false
	}
	var targets []string
	for _, l := range e.Lines {
		if lineID != "" && l.ID != lineID {
			continue
		}
		for _, role := range []string{roles[l.ID].VideoOut(), roles[l.ID].AudioOut()} {
			if inst := instanceOf(wf, role); inst != "" {
				if id, ok := rt.Monitor.NodeID(inst); ok {
					targets = append(targets, id)
				}
			}
		}
	}
	return stationsOf(all, rt.sendingWorkflows(targets)), true
}

// stationsOf: die an den Ausgängen der sendenden Workflows eingetragenen Sprechstellen.
func stationsOf(all []workflows.Workflow, sending map[string]bool) []ref.Ref {
	var out []ref.Ref
	for _, w := range all {
		if !sending[w.ID] || w.Definition.Interface == nil {
			continue
		}
		for _, p := range w.Definition.Interface.Outputs {
			if p.Return != nil {
				out = append(out, p.Return.Stations...)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// reconcileLinks gleicht ein aktives Event ab (wiederholbar).
func (rt *Runtime) reconcileLinks(ctx context.Context, s *Service, e Event, set LinkSet, now time.Time) {
	rt.mu.Lock()
	if rt.links == nil {
		rt.links = map[string]*linkRun{}
	}
	run := rt.links[e.ID]
	if run == nil {
		run = &linkRun{wired: map[string]string{}, senders: map[string][]ref.Ref{}}
		rt.links[e.ID] = run
	}
	rt.mu.Unlock()
	payload, warns := ResolveLinks(e, set, func(lineID string) []ref.Ref {
		p, known := rt.senderParties(s, e, lineID)
		if known {
			run.senders[lineID] = p
		}
		return run.senders[lineID]
	})
	raw, _ := json.Marshal(payload)
	if string(raw) != run.payload || now.Sub(run.sent) >= linkRefresh {
		code, body, err := setLinks(ctx, rt.Intercom.Svc, e, payload)
		if err != nil || code >= 300 {
			run.payload = ""
			rt.setLinkWarnings(ctx, s, e, run, append(warns, fmt.Sprintf("Sprechwege nicht gesetzt: Intercom nicht erreichbar oder lehnt ab (%v %d %s)", err, code, strings.TrimSpace(string(body)))))
			return
		}
		run.reply = wireReply{}
		_ = json.Unmarshal(body, &run.reply)
		run.payload, run.sent = string(raw), now
	}
	warns = append(warns, run.reply.Warnings...)
	warns = append(warns, rt.wireLinks(ctx, s, e, set, run)...)
	rt.setLinkWarnings(ctx, s, e, run, warns)
}

// wireLinks legt den Leitungston auf den Programmeingang und den Kanal-Mix auf die Rückleitung (114.4). Verbunden wird nur
// bei Änderung (Empfänger oder Sender neu, z. B. nach einem Neustart).
func (rt *Runtime) wireLinks(ctx context.Context, s *Service, e Event, set LinkSet, run *linkRun) []string {
	type slots struct{ in, out int }
	byKey := map[string]slots{}
	for _, c := range run.reply.Channels {
		if c.RetIn > 0 || c.MixOut > 0 {
			byKey[c.Key] = slots{c.RetIn, c.MixOut}
		}
	}
	if len(byKey) == 0 || rt.Intercom.Fabric == nil || e.WorkflowID == "" {
		return nil
	}
	wf, err := rt.Wf.Get(e.WorkflowID)
	if err != nil {
		return nil
	}
	_, roles, err := rt.definitionFor(s, e)
	if err != nil {
		return nil
	}
	var warns []string
	connect := func(what, sender, receiver string) {
		if run.wired[receiver] == sender {
			return
		}
		if err := rt.Intercom.Fabric.Connect(ctx, sender, receiver); err != nil {
			warns = append(warns, what+" nicht verbindbar: "+err.Error())
			return
		}
		run.wired[receiver] = sender
	}
	for _, l := range set.Links {
		sl, ok := byKey[l.ID]
		if !ok || l.Channel.Type != LinkLine {
			continue
		}
		lr := roles[l.Channel.LineID]
		name := l.Channel.LineID
		for _, x := range e.Lines {
			if x.ID == l.Channel.LineID {
				name = x.Name
			}
		}
		if sl.in > 0 {
			what := "Leitung „" + name + "“: Ton (Programmeingang " + strconv.Itoa(sl.in) + ")"
			inst := instanceOf(wf, lr.AudioOut())
			snd, ok1 := "", false
			if inst != "" {
				snd, ok1 = rt.Intercom.Fabric.AudioSender(inst, "")
			}
			rcv, ok2 := rt.Intercom.Fabric.IntercomReceiver(sl.in)
			if ok1 && ok2 {
				connect(what, snd, rcv)
			} else {
				warns = append(warns, what+": Sender oder Empfänger fehlt")
			}
		}
		if sl.out > 0 {
			what := "Leitung „" + name + "“: Rückleitung (Mix-Ausgang " + strconv.Itoa(sl.out) + ")"
			inst := instanceOf(wf, lr.Return)
			rcv, ok1 := "", false
			if inst != "" {
				rcv, ok1 = rt.Intercom.Fabric.AudioReceiver(inst)
			}
			snd, ok2 := rt.Intercom.Fabric.IntercomSender(sl.out)
			if ok1 && ok2 {
				connect(what, snd, rcv)
			} else {
				warns = append(warns, what+": keine laufende Rückleitung oder kein Mix-Ausgang")
			}
		}
	}
	return warns
}

// dropLinks baut ab, was das Event gebracht hat. Scheitert der Aufruf, bleibt der Eintrag und wird wiederholt.
func (rt *Runtime) dropLinks(ctx context.Context, eventID string) {
	code, body, err := deleteLinks(ctx, rt.Intercom.Svc, eventID)
	if err != nil || code >= 300 {
		slog.Warn("mcr: Intercom-Verknüpfungen nicht abgebaut", "event", eventID, "code", code, "body", strings.TrimSpace(string(body)), "error", err)
		return
	}
	rt.mu.Lock()
	delete(rt.links, eventID)
	rt.mu.Unlock()
}

func (rt *Runtime) linkWarnings(eventID string) []string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if run := rt.links[eventID]; run != nil {
		return slices.Clone(run.warns)
	}
	return nil
}

func (rt *Runtime) setLinkWarnings(ctx context.Context, s *Service, e Event, run *linkRun, warns []string) {
	for i := range warns {
		warns[i] = linkWarnPrefix + warns[i]
	}
	slices.Sort(warns)
	warns = slices.Compact(warns)
	rt.mu.Lock()
	run.warns = warns
	rt.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(e.Warnings), func(w string) bool { return strings.HasPrefix(w, linkWarnPrefix) })
	next = append(next, warns...)
	if slices.Equal(next, e.Warnings) || s == nil || s.St == nil {
		return
	}
	if err := s.St.SetWarnings(ctx, e.ID, next); err != nil {
		slog.Warn("mcr: Warnungen nicht gespeichert", "event", e.ID, "error", err)
	}
}

// SyncLinks: ein Durchlauf über alle Events (Takt des Leaders).
func (rt *Runtime) SyncLinks(ctx context.Context, s *Service, events []Event, now time.Time) {
	if rt.Intercom == nil || rt.Intercom.Svc == nil {
		return
	}
	active := map[string]bool{}
	for _, e := range events {
		set, err := ParseLinks(e.IntercomLinks)
		if err != nil || len(set.Links) == 0 || !linksActive(e, set, now) {
			continue
		}
		active[e.ID] = true
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		rt.reconcileLinks(c, s, e, set, now)
		cancel()
	}
	rt.mu.Lock()
	var gone []string
	for id := range rt.links {
		if !active[id] {
			gone = append(gone, id)
		}
	}
	rt.mu.Unlock()
	for _, id := range gone {
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		rt.dropLinks(c, id)
		cancel()
	}
}

// remapLinks überträgt die Leitungsverweise einer Vorlage auf die neuen Leitungs-IDs des Events.
func remapLinks(raw json.RawMessage, ids map[string]string) json.RawMessage {
	set, err := ParseLinks(raw)
	if err != nil || len(set.Links) == 0 {
		return raw
	}
	for i := range set.Links {
		if n, ok := ids[set.Links[i].Channel.LineID]; ok {
			set.Links[i].Channel.LineID = n
		}
	}
	out, err := json.Marshal(set)
	if err != nil {
		return raw
	}
	return out
}

// linkNames: kurze Namen der Sprechwege für die Anzeige.
func linkNames(e Event) []string {
	set, err := ParseLinks(e.IntercomLinks)
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range set.Links {
		switch l.Channel.Type {
		case LinkExisting:
			out = append(out, "#"+string(l.Channel.ChannelID))
		case LinkEvent:
			out = append(out, l.Channel.Name)
		case LinkLine:
			for _, x := range e.Lines {
				if x.ID == l.Channel.LineID {
					out = append(out, x.Name)
				}
			}
		}
	}
	return out
}

// setLinks schickt den Satz an den Intercom-Dienst: als Bedarf (`intercom/event-links@2`), wenn er das Profil meldet, sonst als
// Befehl (`event.links.set`, Version 1). Die Antwort kommt in beiden Fällen in der Form von Version 1 zurück.
func setLinks(ctx context.Context, svc IntercomAPI, e Event, payload wireLinks) (int, []byte, error) {
	if !hasRole(svc, "event.demand.put") {
		return svc.CallRole(ctx, "intercom", "event.links.set", []string{e.ID}, payload, "mcr")
	}
	code, body, err := svc.CallRole(ctx, "intercom", "event.demand.put", []string{e.ID}, demandOf(e, payload), "mcr")
	if err != nil || code >= 300 {
		return code, body, err
	}
	return code, demandReplyAsLinks(body), nil
}

// deleteLinks nimmt den Satz zurück (beide Rollen, soweit gemeldet; beide sind wiederholbar).
func deleteLinks(ctx context.Context, svc IntercomAPI, eventID string) (int, []byte, error) {
	role := "event.links.delete"
	if hasRole(svc, "event.demand.delete") {
		role = "event.demand.delete"
	}
	return svc.CallRole(ctx, "intercom", role, []string{eventID}, nil, "mcr")
}

// Bedarf (Profil event-links@2, docs/contracts/CONTRACT-INTERCOM.md §9).
type demandMember struct {
	Ref    string `json:"ref"`
	Talk   bool   `json:"talk"`
	Listen bool   `json:"listen"`
}
type demandWant struct {
	Want bool `json:"want"`
}
type demandGroup struct {
	Key       string         `json:"key"`
	Label     string         `json:"label,omitempty"`
	Existing  ref.Ref        `json:"existing,omitempty"`
	Members   []demandMember `json:"members"`
	ProgramIn demandWant     `json:"program_in"`
	MixOut    demandWant     `json:"mix_out"`
}
type demandDoc struct {
	Profile string        `json:"profile"`
	Owner   string        `json:"owner"`
	Label   string        `json:"label"`
	LeaseS  int           `json:"lease_s"`
	Groups  []demandGroup `json:"groups"`
}

// demandLeaseS: Lebensdauer des Bedarfs; der Abgleich erneuert ihn alle linkRefresh, hier das Mehrfache davon.
const demandLeaseS = 60

func demandOf(e Event, w wireLinks) demandDoc {
	d := demandDoc{Profile: "intercom/event-links@2", Owner: "mcr", Label: e.Name, LeaseS: demandLeaseS, Groups: []demandGroup{}}
	for _, c := range w.Channels {
		g := demandGroup{Key: c.Key, Label: c.Name, Existing: c.Existing, Members: []demandMember{}, ProgramIn: demandWant{c.Program}, MixOut: demandWant{c.Output}}
		for _, m := range c.Members {
			add := func(prefix string, v string) {
				g.Members = append(g.Members, demandMember{Ref: prefix + v, Talk: m.Talk, Listen: m.Listen})
			}
			for _, u := range m.Users {
				add("user:", u)
			}
			for _, x := range m.Groups {
				add("group:", x)
			}
			for _, p := range m.Parties {
				add("station:", string(p))
			}
		}
		d.Groups = append(d.Groups, g)
	}
	return d
}

// demandReplyAsLinks bildet die Antwort des Bedarfs auf die Form der Version 1 ab (Anschlüsse als Nummern, Warnungen).
func demandReplyAsLinks(body []byte) []byte {
	var in struct {
		Groups []struct {
			Key       string `json:"key"`
			State     string `json:"state"`
			ProgramIn *struct {
				Port int `json:"port"`
			} `json:"program_in"`
			MixOut *struct {
				Port int `json:"port"`
			} `json:"mix_out"`
			Members []struct {
				Ref    string `json:"ref"`
				Reason string `json:"reason"`
			} `json:"members"`
			Ignored []string `json:"hints_ignored"`
		} `json:"groups"`
		Warnings []string `json:"warnings"`
	}
	if json.Unmarshal(body, &in) != nil {
		return body
	}
	out := wireReply{Warnings: in.Warnings}
	for _, g := range in.Groups {
		var c struct {
			Key    string `json:"key"`
			RetIn  int    `json:"ret_in"`
			MixOut int    `json:"mix_out"`
		}
		c.Key = g.Key
		if g.ProgramIn != nil {
			c.RetIn = g.ProgramIn.Port
		}
		if g.MixOut != nil {
			c.MixOut = g.MixOut.Port
		}
		out.Channels = append(out.Channels, struct {
			Key    string `json:"key"`
			RetIn  int    `json:"ret_in"`
			MixOut int    `json:"mix_out"`
		}(c))
		if g.State == "failed" {
			out.Warnings = append(out.Warnings, "Gruppe „"+g.Key+"“ nicht erfüllt")
		}
		for _, m := range g.Members {
			out.Warnings = append(out.Warnings, "Teilnehmer „"+m.Ref+"“ abgelehnt ("+m.Reason+")")
		}
	}
	b, _ := json.Marshal(out)
	return b
}
