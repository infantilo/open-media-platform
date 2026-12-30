package federation

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"
)

// Kick stößt den Abgleich nach einer Änderung sofort an.
func (p *Peering) Kick() {
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

// PeerState ist der gemerkte Abgleichstand eines Partners.
type PeerState struct {
	Peer
	Doc      *Document // zuletzt übernommenes Dokument
	Pending  *Document // neuerer Stand, der auf Bestätigung wartet (VerdictRestored)
	Verdict  Verdict
	SyncedAt *time.Time
}

func (s *Store) PeerState(ctx context.Context, partnerID string) (PeerState, error) {
	var st PeerState
	var old, doc, pending []byte
	var rev int64
	var at sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT epoch, old_epochs, revision, doc, pending, verdict, synced_at FROM federation_peers WHERE partner_id=$1`, partnerID).
		Scan(&st.Epoch, &old, &rev, &doc, &pending, &st.Verdict, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	st.Revision = uint64(rev)
	_ = json.Unmarshal(old, &st.OldEpochs)
	for _, x := range []struct {
		raw []byte
		to  **Document
	}{{doc, &st.Doc}, {pending, &st.Pending}} {
		if len(x.raw) > 0 {
			d := &Document{}
			if json.Unmarshal(x.raw, d) == nil {
				*x.to = d
			}
		}
	}
	if st.Doc != nil {
		st.SiteID = st.Doc.Site.ID
	}
	if at.Valid {
		st.SyncedAt = &at.Time
	}
	return st, nil
}

func (s *Store) putPeer(ctx context.Context, partnerID string, st PeerState) error {
	old, _ := json.Marshal(append([]string{}, st.OldEpochs...))
	enc := func(d *Document) any {
		if d == nil {
			return nil
		}
		b, err := json.Marshal(d)
		if err != nil {
			return nil
		}
		return b
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO federation_peers (partner_id, epoch, old_epochs, revision, doc, pending, verdict, synced_at) VALUES ($1,$2,$3,$4,$5,$6,$7,now())
		ON CONFLICT (partner_id) DO UPDATE SET epoch=$2, old_epochs=$3, revision=$4, doc=$5, pending=$6, verdict=$7, synced_at=now()`,
		partnerID, st.Epoch, old, int64(st.Revision), enc(st.Doc), enc(st.Pending), string(st.Verdict))
	return err
}

// AcceptState übernimmt den wartenden Stand (z. B. nach einer Wiederherstellung beim Partner).
func (s *Store) AcceptState(ctx context.Context, partnerID string) error {
	st, err := s.PeerState(ctx, partnerID)
	if err != nil {
		return err
	}
	if st.Pending == nil {
		return ErrNotFound
	}
	st.Peer = Next(st.Peer, *st.Pending)
	st.Doc, st.Pending, st.Verdict = st.Pending, nil, VerdictOK
	return s.putPeer(ctx, partnerID, st)
}

// ownRevision zählt hoch, sobald sich der Inhalt für diesen Partner ändert.
func (s *Store) ownRevision(ctx context.Context, partnerID, hash string) (uint64, error) {
	var rev int64
	err := s.db.QueryRowContext(ctx, `INSERT INTO federation_peers (partner_id, own_rev, own_hash) VALUES ($1,1,$2)
		ON CONFLICT (partner_id) DO UPDATE SET
			own_rev = federation_peers.own_rev + CASE WHEN federation_peers.own_hash=$2 THEN 0 ELSE 1 END,
			own_hash = $2
		RETURNING own_rev`, partnerID, hash).Scan(&rev)
	return uint64(rev), err
}

// document ist, was dieser Partner sehen darf. Ohne aktive Kopplung: nichts.
func (p *Peering) document(ctx context.Context, pa Partner) (Document, error) {
	i, err := p.st.Identity(ctx)
	if err != nil {
		return Document{}, err
	}
	d := Document{Contract: Version{ContractMajor, ContractMinor}, Site: Site{ID: i.ID, Name: i.Name, Epoch: i.Epoch, Clock: i.Clock}}
	if pa.Active() {
		if d.Offers, err = p.offersFor(ctx, pa.ID); err != nil {
			return Document{}, err
		}
		if pa.Level == LevelBook {
			d.Site.Capabilities = []string{"book"}
		}
		if d.Bookings, d.Decisions, err = p.ownEntries(ctx, pa.ID); err != nil {
			return Document{}, err
		}
		handed, err := p.st.handed(ctx, pa.ID)
		if err != nil {
			return Document{}, err
		}
		for _, m := range handed {
			if m.SHA256 != "" {
				d.Material = append(d.Material, m)
			}
		}
		if d.Links, err = p.linkEnds(ctx, pa.ID); err != nil {
			return Document{}, err
		}
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return Document{}, err
	}
	sum := sha256.Sum256(raw)
	if d.Revision, err = p.st.ownRevision(ctx, pa.ID, hex.EncodeToString(sum[:])); err != nil {
		return Document{}, err
	}
	d.SentAt = p.now().UTC()
	return d, nil
}

func (p *Peering) offersFor(ctx context.Context, partnerID string) ([]Offer, error) {
	list, err := p.st.Offers(ctx)
	if err != nil || p.outputs == nil {
		return nil, err
	}
	out := []Offer{}
	for _, o := range list {
		if !slices.Contains(o.Partners, partnerID) || (o.ValidTo != nil && p.now().After(*o.ValidTo)) {
			continue
		}
		ref, ok := p.outputs.Resolve(o.WorkflowID, o.Output)
		out = append(out, Offer{ID: o.ID, Name: o.Name, Media: append([]string{}, ref.Media...), Format: ref.Format, ValidFrom: o.ValidFrom, ValidTo: o.ValidTo, Available: ok && ref.Available})
	}
	return out, nil
}

// ownEntries: eigene Wünsche an diesen Partner und eigene Entscheidungen über seine.
func (p *Peering) ownEntries(ctx context.Context, partnerID string) ([]Booking, []Decision, error) {
	mine, err := p.st.Bookings(ctx, partnerID)
	if err != nil {
		return nil, nil, err
	}
	var bookings []Booking
	for _, b := range mine {
		if p.now().Sub(b.To) < bookingKeep {
			bookings = append(bookings, b.Booking)
		}
	}
	all, err := p.st.Decisions(ctx, partnerID)
	if err != nil {
		return nil, nil, err
	}
	var decisions []Decision
	for _, id := range sortedKeys(all) { // feste Reihenfolge, sonst zählt die Revision bei jedem Lauf
		decisions = append(decisions, all[id])
	}
	return bookings, decisions, nil
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

// sanitize begrenzt fremde Daten, bevor sie gespeichert oder angezeigt werden.
func sanitize(d *Document) {
	d.Extra = nil
	d.Site.Name, d.Site.Extra = cleanText(d.Site.Name, 80), nil
	switch d.Site.Clock {
	case ClockPTP, ClockNTP, ClockFree:
	default:
		d.Site.Clock = ClockUnknown
	}
	if len(d.Offers) > 200 {
		d.Offers = d.Offers[:200]
	}
	caps := []string{}
	if slices.Contains(d.Site.Capabilities, "book") {
		caps = append(caps, "book")
	}
	d.Site.Capabilities = caps
	for i := range d.Offers {
		o := &d.Offers[i]
		o.ID, o.Name, o.Format, o.Extra = cleanText(o.ID, 64), cleanText(o.Name, 80), cleanText(o.Format, 40), nil
		media := []string{}
		for _, m := range o.Media {
			if m == "video" || m == "audio" || m == "data" {
				media = append(media, m)
			}
		}
		o.Media = media
		if len(o.AudioTracks) > 32 {
			o.AudioTracks = o.AudioTracks[:32]
		}
		for j := range o.AudioTracks {
			a := &o.AudioTracks[j]
			a.Label, a.Language = cleanText(a.Label, 40), cleanText(a.Language, 16)
		}
	}
	if len(d.Bookings) > 500 {
		d.Bookings = d.Bookings[:500]
	}
	if len(d.Decisions) > 500 {
		d.Decisions = d.Decisions[:500]
	}
	for i := range d.Bookings {
		b := &d.Bookings[i]
		b.ID, b.Purpose, b.Transport, b.Extra = cleanText(b.ID, 64), cleanText(b.Purpose, 200), cleanText(b.Transport, 16), nil
		if len(b.OfferIDs) > 16 {
			b.OfferIDs = b.OfferIDs[:16]
		}
	}
	for i := range d.Decisions {
		x := &d.Decisions[i]
		x.BookingID, x.Reason, x.Conditions, x.Extra = cleanText(x.BookingID, 64), cleanText(x.Reason, 300), cleanText(x.Conditions, 300), nil
	}
	if len(d.Material) > maxMaterial {
		d.Material = d.Material[:maxMaterial]
	}
	d.Material = slices.DeleteFunc(d.Material, func(m Material) bool {
		return !plainName(m.Name) || len(m.SHA256) != 64 || m.Size < 0 || m.ID == "" || cleanText(m.ID, 64) != m.ID || strings.ContainsAny(m.ID, "/?#%")
	})
	if len(d.Links) > 500 {
		d.Links = d.Links[:500]
	}
	for i := range d.Links {
		l := &d.Links[i]
		l.BookingID, l.Role, l.State, l.Extra = cleanText(l.BookingID, 64), cleanText(l.Role, 16), cleanText(l.State, 16), nil
	}
}

// receive prüft ein eingehendes Dokument und merkt es je nach Befund.
func (p *Peering) receive(ctx context.Context, pa Partner, d Document) error {
	sanitize(&d)
	i, err := p.st.Identity(ctx)
	if err != nil {
		return err
	}
	st, err := p.st.PeerState(ctx, pa.ID)
	if err != nil {
		return err
	}
	peer := st.Peer
	peer.SiteID = pa.SiteID
	v := Judge(i.ID, peer, d)
	if v != st.Verdict && v != VerdictOK {
		slog.Warn("federation: Stand des Partners nicht übernommen", "partner", pa.ID, "verdict", v)
	}
	st.Verdict = v
	before := st.Doc
	switch v {
	case VerdictOK:
		st.Peer, st.Doc, st.Pending = Next(peer, d), &d, nil
	case VerdictRestored:
		st.Pending = &d
	}
	if err := p.st.putPeer(ctx, pa.ID, st); err != nil {
		return err
	}
	if v == VerdictOK {
		p.received(ctx, pa, before, &d)
	}
	return nil
}

func (p *Peering) sync(ctx context.Context, pa Partner) error {
	// Frisch lesen: Seen hat gerade die Bestätigung der Gegenseite gespeichert.
	pa, err := p.st.Partner(ctx, pa.ID)
	if err != nil || !pa.Active() {
		return err
	}
	mine, err := p.document(ctx, pa)
	if err != nil {
		return err
	}
	var theirs Document
	if _, err := p.post(ctx, pa.URLs, []string{pa.Fingerprint, pa.NextFingerprint}, "/federation/v1/sync", mine, &theirs); err != nil {
		return err
	}
	return p.receive(ctx, pa, theirs)
}
