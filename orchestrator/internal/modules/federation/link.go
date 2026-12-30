package federation

// Strecke zu einer zugesagten Buchung (AP8). Der Abnehmer empfängt und wartet (SRT-Listener), der Anbieter sendet und ruft an.
// Jede Seite baut ihr Ende als gewöhnlichen Workflow auf und ab. Die Passphrase erzeugt die wartende Seite je Buchung; sie geht
// einmal über die Partner-Verbindung und liegt danach nur als Datei (0600) beim Node — nie in Datenbank, Dokument oder Protokoll.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	linkLead  = 2 * time.Minute // so früh wird aufgebaut
	linkGrace = 5 * time.Minute // Nachlauf nach Buchungsende (E5)

	RoleSender   = "sender"
	RoleReceiver = "receiver"

	// LinkDescription kennzeichnet die Workflows der Strecken; dahinter steht "<Partner>/<Buchung>".
	LinkDescription = "federation-link:"
)

// LinkConfig: ohne Zielnetze baut der Anbieter nichts auf, ohne Adresse und Ports empfängt der Abnehmer nichts.
type LinkConfig struct {
	MediaHost  string // OMP_FEDERATION_MEDIA_HOST: IP, unter der Partner die wartenden Eingänge erreichen
	PortFrom   int    // OMP_FEDERATION_MEDIA_PORTS, z. B. "9710-9729"
	PortTo     int
	Nets       []netip.Prefix // OMP_FEDERATION_MEDIA_NETS: Netze, in die gesendet werden darf
	SecretsDir string         // OMP_FEDERATION_SECRETS_DIR
}

func LinkConfigFromEnv() LinkConfig {
	c := LinkConfig{MediaHost: os.Getenv("OMP_FEDERATION_MEDIA_HOST"), SecretsDir: os.Getenv("OMP_FEDERATION_SECRETS_DIR")}
	if c.SecretsDir == "" {
		c.SecretsDir = ".run/federation/secrets"
	}
	if abs, err := filepath.Abs(c.SecretsDir); err == nil {
		c.SecretsDir = abs // die Nodes laufen in einem anderen Verzeichnis
	}
	from, to, _ := strings.Cut(os.Getenv("OMP_FEDERATION_MEDIA_PORTS"), "-")
	c.PortFrom, _ = strconv.Atoi(strings.TrimSpace(from))
	c.PortTo, _ = strconv.Atoi(strings.TrimSpace(to))
	for _, n := range strings.Split(os.Getenv("OMP_FEDERATION_MEDIA_NETS"), ",") {
		if p, err := netip.ParsePrefix(strings.TrimSpace(n)); err == nil {
			c.Nets = append(c.Nets, p.Masked())
		}
	}
	return c
}

// checkMediaURI: nur `srt://IP:Port` in ein freigegebenes Netz. Namen sind nicht erlaubt (sie könnten woanders hin auflösen).
func (c LinkConfig) checkMediaURI(uri string) error {
	rest, ok := strings.CutPrefix(uri, "srt://")
	host, port, err := net.SplitHostPort(rest)
	if !ok || err != nil {
		return errors.New("Adresse ist nicht srt://IP:Port")
	}
	ip, err := netip.ParseAddr(host)
	n, perr := strconv.Atoi(port)
	if err != nil || perr != nil || n < 1024 || n > 65535 {
		return errors.New("Adresse ist nicht srt://IP:Port")
	}
	for _, p := range c.Nets {
		if p.Contains(ip.Unmap()) {
			return nil
		}
	}
	return errors.New("Ziel liegt in keinem freigegebenen Netz (OMP_FEDERATION_MEDIA_NETS)")
}

// LinkSpec beschreibt den Workflow eines Streckenendes.
type LinkSpec struct {
	Name        string
	Description string
	Role        string // sender | receiver
	// sender und return-send: der speisende Ausgang
	SourceWorkflow string
	SourceOutput   string
}

// Links baut die Workflows der Streckenenden.
type Links interface {
	Create(ctx context.Context, spec LinkSpec) (workflowID string, err error)
	Remove(ctx context.Context, workflowID string) error
	// State: idle | ready | running | fault.
	State(ctx context.Context, workflowID string) string
	// ReturnSources: eigene Ausgänge, die als N-1-Bus angegeben sind.
	ReturnSources(ctx context.Context) ([]ReturnSource, error)
	// ProveReturn: nil, wenn der Ausgang ein N-1-Bus ist, dessen herausgenommener Kanal direkt das Signal eines der
	// Empfangs-Workflows trägt und es auf keinem anderen Kanal liegt. Legt den N-1-Bus bei Bedarf an.
	ProveReturn(ctx context.Context, src SourceRef, programWorkflows []string) error
}

type link struct {
	PartnerID, BookingID, Role, WorkflowID, URI, State, Error string
	Ends                                                      time.Time
	MaxBitrate                                                int
	OnAir                                                     bool
}

func (s *Store) links(ctx context.Context) (map[string]link, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT partner_id, booking_id, role, workflow_id, uri, state, error, ends, max_bitrate_kbps, on_air FROM federation_links`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]link{}
	for rows.Next() {
		var l link
		if err := rows.Scan(&l.PartnerID, &l.BookingID, &l.Role, &l.WorkflowID, &l.URI, &l.State, &l.Error, &l.Ends, &l.MaxBitrate, &l.OnAir); err != nil {
			return nil, err
		}
		out[l.PartnerID+"/"+l.BookingID] = l
	}
	return out, rows.Err()
}

func (s *Store) putLink(ctx context.Context, l link) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO federation_links (partner_id, booking_id, role, workflow_id, uri, state, error, ends, max_bitrate_kbps) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (partner_id, booking_id) DO UPDATE SET workflow_id=$4, uri=$5, state=$6, error=$7, ends=$8, max_bitrate_kbps=$9`,
		l.PartnerID, l.BookingID, l.Role, l.WorkflowID, l.URI, l.State, cleanText(l.Error, 300), l.Ends.UTC(), l.MaxBitrate)
	return err
}

func (s *Store) link(ctx context.Context, partnerID, bookingID string) (link, error) {
	l := link{PartnerID: partnerID, BookingID: bookingID}
	err := s.db.QueryRowContext(ctx, `SELECT role, workflow_id, uri, state, error, ends, max_bitrate_kbps, on_air FROM federation_links WHERE partner_id=$1 AND booking_id=$2`, partnerID, bookingID).
		Scan(&l.Role, &l.WorkflowID, &l.URI, &l.State, &l.Error, &l.Ends, &l.MaxBitrate, &l.OnAir)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

// secretFile liegt je Buchung; die Kennung ist fremde Eingabe und wird deshalb gehasht.
func (p *Peering) secretFile(partnerID, bookingID string) string {
	return filepath.Join(p.links.SecretsDir, tokenHash(partnerID + "/" + bookingID)[:32])
}

func removeFile(path string) error { return os.Remove(path) }

func writeSecret(path, value string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(value), 0o600)
}

// media ist das, was die wartende Seite der rufenden einmalig sagt.
type media struct {
	BookingID  string `json:"bookingId"`
	URI        string `json:"uri,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
	// Rückton (AP10): nur vom Abnehmer, solange sein Mix-minus belegt ist.
	ReturnURI        string `json:"returnUri,omitempty"`
	ReturnPassphrase string `json:"returnPassphrase,omitempty"`
}

// LinkEnv ist die Startumgebung des Leitungs-Nodes einer Strecke (Aufruf über den Rollen-Env-Haken).
func (p *Peering) LinkEnv(ctx context.Context, ref string) map[string]string {
	partnerID, bookingID, _ := strings.Cut(ref, "/")
	l, err := p.st.link(ctx, partnerID, bookingID)
	if err != nil || l.URI == "" {
		return nil
	}
	env := map[string]string{"OMP_CONTRIB_PASSPHRASE_FILE": p.secretFile(partnerID, bookingID), "OMP_CONTRIB_LATENCY_MS": "200"}
	if l.Role == RoleReceiver || l.Role == RoleReturnSend {
		env["OMP_CONTRIB_URI"], env["OMP_CONTRIB_MODE"] = "srt://:"+l.URI[strings.LastIndex(l.URI, ":")+1:], "listener"
		if l.Role == RoleReturnSend {
			env["OMP_CONTRIB_VIDEO_ENABLED"] = "0"
		}
		return env
	}
	if l.Role == RoleReturnRecv {
		env["OMP_CONTRIB_URI"], env["OMP_CONTRIB_MODE"] = l.URI, "caller"
		return env
	}
	kbps := 8000
	if l.MaxBitrate > 0 && l.MaxBitrate < kbps {
		kbps = l.MaxBitrate
	}
	env["OMP_CONTRIB_URI"], env["OMP_CONTRIB_MODE"] = l.URI, "caller"
	env["OMP_CONTRIB_VIDEO_ENABLED"], env["OMP_CONTRIB_VIDEO_BITRATE_KBPS"] = "1", strconv.Itoa(kbps)
	return env
}

// listenerLink legt für das wartende Ende Port, Passphrase und Zeile an (idempotent).
func (p *Peering) listenerLink(ctx context.Context, partnerID, bookingID, role string, ends time.Time) (link, error) {
	l, err := p.st.link(ctx, partnerID, bookingID)
	if err == nil {
		if _, serr := os.Stat(p.secretFile(partnerID, bookingID)); serr == nil {
			return l, nil
		}
		// Die Datei fehlt (Leaderwechsel auf einen anderen Rechner): neue Passphrase, der Workflow wird neu aufgebaut.
		if l.WorkflowID != "" {
			if err := p.wf.Remove(ctx, l.WorkflowID); err != nil {
				return l, err
			}
			l.WorkflowID = ""
		}
	} else if !errors.Is(err, ErrNotFound) {
		return l, err
	} else {
		if p.links.MediaHost == "" || p.links.PortFrom == 0 {
			return l, errors.New("kein Empfang eingerichtet (OMP_FEDERATION_MEDIA_HOST, …_MEDIA_PORTS)")
		}
		all, err := p.st.links(ctx)
		if err != nil {
			return l, err
		}
		used := map[string]bool{}
		for _, x := range all {
			if x.Role == RoleReceiver || x.Role == RoleReturnSend {
				used[x.URI[strings.LastIndex(x.URI, ":")+1:]] = true
			}
		}
		port := p.links.PortFrom
		for port <= p.links.PortTo && used[strconv.Itoa(port)] {
			port++
		}
		if port > p.links.PortTo {
			return l, errors.New("kein freier Empfangs-Port")
		}
		l = link{PartnerID: partnerID, BookingID: bookingID, Role: role, State: EndIdle, Ends: ends,
			URI: "srt://" + net.JoinHostPort(p.links.MediaHost, strconv.Itoa(port))}
	}
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return l, err
	}
	if err := writeSecret(p.secretFile(partnerID, bookingID), base64.RawURLEncoding.EncodeToString(b[:])); err != nil {
		return l, err
	}
	return l, p.st.putLink(ctx, l)
}

// acceptMedia übernimmt Programm- und Rückton-Angaben des Abnehmers. Fehlt der Rückton, wird er abgebaut.
func (p *Peering) acceptMedia(ctx context.Context, pa Partner, m media) error {
	if err := p.acceptProgram(ctx, pa, m); err != nil {
		return err
	}
	program, err := p.st.link(ctx, pa.ID, m.BookingID)
	if err != nil {
		return err
	}
	key := m.BookingID + returnSuffix
	l, err := p.st.link(ctx, pa.ID, key)
	exists := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if m.ReturnURI == "" {
		if exists && p.wf != nil {
			return p.dropLink(ctx, l)
		}
		return nil
	}
	if !exists {
		l = link{PartnerID: pa.ID, BookingID: key, Role: RoleReturnRecv, State: EndIdle, Ends: program.Ends}
	} else if l.Role != RoleReturnRecv {
		return ErrNotFound
	}
	if err := p.links.checkMediaURI(m.ReturnURI); err != nil {
		l.State, l.Error, l.URI = EndFault, err.Error(), ""
		return p.st.putLink(ctx, l)
	}
	if !validPassphrase(m.ReturnPassphrase) {
		return ErrInput
	}
	file := p.secretFile(pa.ID, key)
	old, _ := os.ReadFile(file)
	if l.URI == m.ReturnURI && string(old) == m.ReturnPassphrase {
		return nil
	}
	if l.WorkflowID != "" {
		if err := p.wf.Remove(ctx, l.WorkflowID); err != nil {
			return err
		}
		l.WorkflowID = ""
	}
	if err := writeSecret(file, m.ReturnPassphrase); err != nil {
		return err
	}
	l.URI, l.State, l.Error = m.ReturnURI, EndIdle, ""
	return p.st.putLink(ctx, l)
}

func validPassphrase(s string) bool {
	return len(s) >= 16 && len(s) <= 79 && !strings.ContainsFunc(s, func(r rune) bool { return r < 33 || r > 126 })
}

// acceptMedia: die rufende Seite übernimmt Adresse und Passphrase der wartenden (nur für eine eigene Zusage).
func (p *Peering) acceptProgram(ctx context.Context, pa Partner, m media) error {
	decided, err := p.st.Decisions(ctx, pa.ID)
	if err != nil {
		return err
	}
	if d, ok := decided[m.BookingID]; !ok || !d.Accepted {
		return ErrNotFound
	}
	st, err := p.st.PeerState(ctx, pa.ID)
	if err != nil || st.Doc == nil {
		return ErrNotFound
	}
	var booking *Booking
	for i := range st.Doc.Bookings {
		if st.Doc.Bookings[i].ID == m.BookingID {
			booking = &st.Doc.Bookings[i]
		}
	}
	if booking == nil {
		return ErrNotFound
	}
	l, err := p.st.link(ctx, pa.ID, m.BookingID)
	if errors.Is(err, ErrNotFound) {
		l = link{PartnerID: pa.ID, BookingID: m.BookingID, Role: RoleSender, State: EndIdle, Ends: booking.To}
	} else if err != nil || l.Role != RoleSender {
		return ErrNotFound
	}
	if err := p.links.checkMediaURI(m.URI); err != nil {
		l.State, l.Error = EndFault, err.Error()
		return p.st.putLink(ctx, l)
	}
	if !validPassphrase(m.Passphrase) {
		return ErrInput
	}
	file := p.secretFile(pa.ID, m.BookingID)
	old, _ := os.ReadFile(file)
	if l.URI == m.URI && string(old) == m.Passphrase {
		return nil
	}
	if l.WorkflowID != "" { // Gegenstelle hat Adresse oder Passphrase gewechselt
		if err := p.wf.Remove(ctx, l.WorkflowID); err != nil {
			return err
		}
		l.WorkflowID = ""
	}
	if err := writeSecret(file, m.Passphrase); err != nil {
		return err
	}
	l.URI, l.State, l.Error = m.URI, EndIdle, ""
	offers, err := p.st.Offers(ctx)
	if err != nil {
		return err
	}
	for _, o := range offers {
		if len(booking.OfferIDs) > 0 && o.ID == booking.OfferIDs[0] {
			l.MaxBitrate = o.MaxBitrateKbps
		}
	}
	return p.st.putLink(ctx, l)
}

// ourMedia: was die wartende Seite für diese eigene Buchung nennt.
func (p *Peering) ourMedia(ctx context.Context, partnerID, bookingID string) (media, bool) {
	l, err := p.st.link(ctx, partnerID, bookingID)
	if err != nil || l.Role != RoleReceiver || l.State == EndEnded {
		return media{}, false
	}
	secret, err := os.ReadFile(p.secretFile(partnerID, bookingID))
	if err != nil {
		return media{}, false
	}
	out := media{BookingID: bookingID, URI: l.URI, Passphrase: string(secret)}
	if r, err := p.st.link(ctx, partnerID, bookingID+returnSuffix); err == nil && r.Role == RoleReturnSend && r.WorkflowID != "" {
		if rs, err := os.ReadFile(p.secretFile(partnerID, r.BookingID)); err == nil {
			out.ReturnURI, out.ReturnPassphrase = r.URI, string(rs)
		}
	}
	return out, true
}

// exchangeMedia: die Seite, die die andere erreicht, bringt (Empfänger) oder holt (Sender) die Angaben.
func (p *Peering) exchangeMedia(ctx context.Context, pa Partner, v BookingView) error {
	req := media{BookingID: v.ID}
	if v.Direction == "out" {
		m, ok := p.ourMedia(ctx, pa.ID, v.ID)
		if !ok {
			return nil
		}
		req = m
	}
	var res media
	if _, err := p.post(ctx, pa.URLs, []string{pa.Fingerprint, pa.NextFingerprint}, "/federation/v1/media", req, &res); err != nil {
		return err
	}
	if v.Direction == "in" && res.URI != "" {
		res.BookingID = v.ID
		return p.acceptMedia(ctx, pa, res)
	}
	return nil
}

// Reconcile baut fällige Strecken auf und nicht mehr fällige ab.
func (p *Peering) Reconcile(ctx context.Context) {
	if p.wf == nil {
		return
	}
	now := p.now()
	views, err := p.st.BookingViews(ctx, now)
	if err != nil {
		slog.Warn("federation: Buchungen nicht lesbar", "error", err)
		return
	}
	partners, err := p.st.Partners(ctx)
	if err != nil {
		return
	}
	byID := map[string]Partner{}
	for _, pa := range partners {
		byID[pa.ID] = pa
	}
	all, err := p.st.links(ctx)
	if err != nil {
		slog.Warn("federation: Strecken nicht lesbar", "error", err)
		return
	}
	due := map[string]BookingView{}
	over := map[string]bool{}
	for _, v := range views {
		key := v.PartnerID + "/" + v.ID
		switch {
		case v.State == StateCancelled || v.State == StateRejected || !v.Accepted:
			over[key] = true
		case v.State != StateEnded && !now.Before(v.From.Add(-linkLead)) && now.Before(v.To.Add(linkGrace)):
			due[key] = v
		case v.State == StateEnded && now.Before(v.To.Add(linkGrace)) && !now.Before(v.To):
			due[key] = v // Nachlauf
		}
	}
	// Abbauen: getrennt, abgesagt oder abgelaufen. Ein nicht erreichbarer Partner beendet nichts.
	for key, l := range all {
		pa := byID[l.PartnerID]
		main := strings.TrimSuffix(key, returnSuffix)
		if _, ok := due[main]; (ok || !(over[main] || !now.Before(l.Ends.Add(linkGrace)))) && pa.RevokedAt == nil {
			continue
		}
		if l.WorkflowID != "" {
			if err := p.wf.Remove(ctx, l.WorkflowID); err != nil {
				slog.Warn("federation: Strecke nicht abgebaut", "booking", l.BookingID, "error", err)
				continue
			}
		}
		_ = os.Remove(p.secretFile(l.PartnerID, l.BookingID))
		if _, err := p.st.db.ExecContext(ctx, `DELETE FROM federation_links WHERE partner_id=$1 AND booking_id=$2`, l.PartnerID, l.BookingID); err != nil {
			slog.Warn("federation: Strecke nicht gelöscht", "error", err)
		}
		delete(all, key)
		p.Kick()
	}
	for key, v := range due {
		pa := byID[v.PartnerID]
		if pa.RevokedAt != nil {
			continue
		}
		if v.Direction == "out" {
			if _, err := p.listenerLink(ctx, v.PartnerID, v.ID, RoleReceiver, v.To); err != nil {
				slog.Warn("federation: Empfang nicht vorbereitet", "booking", v.ID, "error", err)
				continue
			}
		}
		if pa.Active() && len(pa.URLs) > 0 {
			if err := p.exchangeMedia(ctx, pa, v); err != nil {
				slog.Debug("federation: Streckenangaben nicht ausgetauscht", "booking", v.ID, "error", err)
			}
		}
		ret := p.reconcileReturnRecv
		if v.Direction == "out" {
			ret = p.reconcileReturnSend
		}
		if err := ret(ctx, v); err != nil {
			slog.Warn("federation: Rückton", "booking", v.ID, "error", err)
		}
		l, err := p.st.link(ctx, v.PartnerID, v.ID)
		if err != nil || l.URI == "" {
			continue
		}
		before := l
		switch {
		case l.WorkflowID == "" && l.State != EndFault:
			l.WorkflowID, err = p.build(ctx, key, l, v)
			if err != nil {
				l.State, l.Error = EndFault, err.Error()
			} else {
				l.State, l.Error = EndReady, ""
			}
		case l.WorkflowID != "":
			l.State = p.wf.State(ctx, l.WorkflowID)
		}
		if l != before {
			if err := p.st.putLink(ctx, l); err != nil {
				slog.Warn("federation: Streckenzustand", "error", err)
			}
			if l.State != before.State {
				p.Kick()
			}
		}
	}
}

func (p *Peering) build(ctx context.Context, ref string, l link, v BookingView) (string, error) {
	spec := LinkSpec{Name: "partner-" + tokenHash(ref)[:8], Description: LinkDescription + ref, Role: l.Role}
	if l.Role == RoleSender {
		offers, err := p.st.Offers(ctx)
		if err != nil {
			return "", err
		}
		st, err := p.st.PeerState(ctx, l.PartnerID)
		if err != nil || st.Doc == nil {
			return "", errors.New("Buchung nicht lesbar")
		}
		for _, b := range st.Doc.Bookings {
			for _, o := range offers {
				if b.ID == l.BookingID && len(b.OfferIDs) > 0 && o.ID == b.OfferIDs[0] {
					spec.SourceWorkflow, spec.SourceOutput = o.WorkflowID, o.Output
				}
			}
		}
		if spec.SourceWorkflow == "" {
			return "", errors.New("das Angebot gibt es nicht mehr")
		}
	}
	id, err := p.wf.Create(ctx, spec)
	if err != nil {
		return "", fmt.Errorf("Workflow: %w", err)
	}
	return id, nil
}

// linkEnds: die eigenen Enden für das Dokument an diesen Partner.
func (p *Peering) linkEnds(ctx context.Context, partnerID string) ([]LinkEnd, error) {
	all, err := p.st.links(ctx)
	if err != nil {
		return nil, err
	}
	var out []LinkEnd
	for _, k := range sortedKeys(all) {
		if l := all[k]; l.PartnerID == partnerID {
			out = append(out, LinkEnd{BookingID: l.BookingID, Role: l.Role, State: l.State, OnAir: l.OnAir})
		}
	}
	return out, nil
}

// CheckTally übernimmt, ob empfangene Signale hier auf Sendung sind (AP10); true = etwas hat sich geändert.
func (p *Peering) CheckTally(ctx context.Context) bool {
	if p.onAir == nil {
		return false
	}
	all, err := p.st.links(ctx)
	if err != nil {
		return false
	}
	changed := false
	for _, l := range all {
		if l.Role != RoleReceiver || l.WorkflowID == "" {
			continue
		}
		if on := p.onAir(ctx, l.WorkflowID); on != l.OnAir {
			if _, err := p.st.db.ExecContext(ctx, `UPDATE federation_links SET on_air=$3 WHERE partner_id=$1 AND booking_id=$2`, l.PartnerID, l.BookingID, on); err == nil {
				changed = true
			}
		}
	}
	return changed
}
