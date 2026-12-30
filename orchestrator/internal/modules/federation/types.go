// Package federation verbindet eigenständige OMP-Anlagen (docs/contracts/CONTRACT-FEDERATION.md). Jede Seite bleibt Herrin über
// ihre Anlage: ausgetauscht werden nur Dokumente, in denen jedes Feld genau einen Eigentümer hat.
package federation

import (
	"encoding/json"
	"reflect"
	"strings"
	"time"
)

// Vertragsversion. Gleiche Hauptversion = verträglich; unbekannte Felder werden ignoriert und erhalten.
const (
	ContractMajor = 1
	ContractMinor = 0
)

type Version struct {
	Major int `json:"major"`
	Minor int `json:"minor"`
}

// Taktquellen einer Anlage. Unbekannt gilt als nicht gekoppelt.
const (
	ClockPTP     = "ptp"
	ClockNTP     = "ntp"
	ClockFree    = "free"
	ClockUnknown = "unknown"
)

// Extra sind Felder, die diese Version nicht kennt. Sie gehen beim Weitergeben nicht verloren.
type Extra map[string]json.RawMessage

// Site beschreibt die sendende Anlage.
type Site struct {
	// ID bleibt über Neustart und Leaderwechsel gleich.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Epoch wechselt, wenn der Datenbestand neu aufgesetzt oder aus einer Sicherung eingespielt wurde.
	Epoch        string   `json:"epoch"`
	Clock        string   `json:"clock"`
	Capabilities []string `json:"capabilities,omitempty"`
	Extra        Extra    `json:"-"`
}

type AudioTrack struct {
	Label    string `json:"label,omitempty"`
	Language string `json:"language,omitempty"`
	Channels int    `json:"channels"`
}

// Offer ist ein freigegebener Ausgang. Workflow und Ausgang bleiben lokal und stehen nie im Dokument.
type Offer struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Media       []string     `json:"media"`
	Format      string       `json:"format,omitempty"`
	AudioTracks []AudioTrack `json:"audioTracks,omitempty"`
	ValidFrom   *time.Time   `json:"validFrom,omitempty"`
	ValidTo     *time.Time   `json:"validTo,omitempty"`
	Available   bool         `json:"available"`
	Extra       Extra        `json:"-"`
}

// Booking gehört dem Abnehmer.
type Booking struct {
	ID        string    `json:"id"`
	OfferIDs  []string  `json:"offerIds"`
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
	Purpose   string    `json:"purpose,omitempty"`
	Transport string    `json:"transport"`
	Cancelled bool      `json:"cancelled,omitempty"`
	Extra     Extra     `json:"-"`
}

// Decision gehört dem Anbieter.
type Decision struct {
	BookingID  string `json:"bookingId"`
	Accepted   bool   `json:"accepted"`
	Reason     string `json:"reason,omitempty"`
	Conditions string `json:"conditions,omitempty"`
	Extra      Extra  `json:"-"`
}

// Zustände eines Streckenendes.
const (
	EndIdle    = "idle"
	EndReady   = "ready"
	EndRunning = "running"
	EndFault   = "fault"
	EndEnded   = "ended"
)

// LinkEnd ist der Zustand des eigenen Endes einer Strecke.
type LinkEnd struct {
	BookingID   string  `json:"bookingId"`
	Role        string  `json:"role"` // sender | receiver
	State       string  `json:"state"`
	BitrateKbps float64 `json:"bitrateKbps,omitempty"`
	LossPercent float64 `json:"lossPercent,omitempty"`
	RTTMs       float64 `json:"rttMs,omitempty"`
	LatencyMs   float64 `json:"latencyMs,omitempty"`
	OnAir       bool    `json:"onAir,omitempty"` // nur Empfänger: das Signal ist dort auf Sendung (AP10)
	Extra       Extra   `json:"-"`
}

// Document ist alles, was eine Seite einem Partner sagt. Jede Änderung erhöht Revision.
type Document struct {
	Contract  Version    `json:"contract"`
	Site      Site       `json:"site"`
	Revision  uint64     `json:"revision"`
	SentAt    time.Time  `json:"sentAt"`
	Offers    []Offer    `json:"offers,omitempty"`
	Bookings  []Booking  `json:"bookings,omitempty"`
	Decisions []Decision `json:"decisions,omitempty"`
	Links     []LinkEnd  `json:"links,omitempty"`
	Material  []Material `json:"material,omitempty"`
	Extra     Extra      `json:"-"`
}

// decode liest `data` in `known` (Zeiger auf eine Struktur) und liefert die unbekannten Felder.
func decode(data []byte, known any) (Extra, error) {
	if err := json.Unmarshal(data, known); err != nil {
		return nil, err
	}
	var all Extra
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, err
	}
	t := reflect.TypeOf(known).Elem()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		for k := range all {
			if strings.EqualFold(k, name) { // wie encoding/json: ohne Groß-/Kleinschreibung zugeordnet
				delete(all, k)
			}
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	return all, nil
}

func encode(known any, extra Extra) ([]byte, error) {
	b, err := json.Marshal(known)
	if err != nil || len(extra) == 0 {
		return b, err
	}
	var all Extra
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, err
	}
	for k, v := range extra {
		if _, ok := all[k]; !ok {
			all[k] = v
		}
	}
	return json.Marshal(all)
}

type (
	siteAlias     Site
	offerAlias    Offer
	bookingAlias  Booking
	decisionAlias Decision
	linkAlias     LinkEnd
	documentAlias Document
)

func (v Site) MarshalJSON() ([]byte, error)     { return encode(siteAlias(v), v.Extra) }
func (v Offer) MarshalJSON() ([]byte, error)    { return encode(offerAlias(v), v.Extra) }
func (v Booking) MarshalJSON() ([]byte, error)  { return encode(bookingAlias(v), v.Extra) }
func (v Decision) MarshalJSON() ([]byte, error) { return encode(decisionAlias(v), v.Extra) }
func (v LinkEnd) MarshalJSON() ([]byte, error)  { return encode(linkAlias(v), v.Extra) }
func (v Document) MarshalJSON() ([]byte, error) { return encode(documentAlias(v), v.Extra) }

func (v *Site) UnmarshalJSON(b []byte) (err error) {
	v.Extra, err = decode(b, (*siteAlias)(v))
	return err
}
func (v *Offer) UnmarshalJSON(b []byte) (err error) {
	v.Extra, err = decode(b, (*offerAlias)(v))
	return err
}
func (v *Booking) UnmarshalJSON(b []byte) (err error) {
	v.Extra, err = decode(b, (*bookingAlias)(v))
	return err
}
func (v *Decision) UnmarshalJSON(b []byte) (err error) {
	v.Extra, err = decode(b, (*decisionAlias)(v))
	return err
}
func (v *LinkEnd) UnmarshalJSON(b []byte) (err error) {
	v.Extra, err = decode(b, (*linkAlias)(v))
	return err
}
func (v *Document) UnmarshalJSON(b []byte) (err error) {
	v.Extra, err = decode(b, (*documentAlias)(v))
	return err
}
