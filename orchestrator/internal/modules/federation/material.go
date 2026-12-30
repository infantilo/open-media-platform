package federation

// Material übergeben (AP11): Der Anbieter gibt eine Datei aus seinem Ausgangsordner ausdrücklich an einen Partner; der Partner holt
// sie in seinen Eingangsordner — fortsetzbar, mit SHA-256 geprüft, in der Bandbreite begrenzt. Erreichbar ist nur, was übergeben
// wurde, und nur für diesen Partner.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const schemaV6 = `
ALTER TABLE federation_links ADD COLUMN IF NOT EXISTS on_air BOOLEAN NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS federation_material (
	partner_id TEXT NOT NULL REFERENCES federation_partners(id) ON DELETE CASCADE,
	id         TEXT NOT NULL,
	name       TEXT NOT NULL,
	size       BIGINT NOT NULL,
	sha256     TEXT NOT NULL DEFAULT '',
	error      TEXT NOT NULL DEFAULT '',
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (partner_id, id)
);
CREATE TABLE IF NOT EXISTS federation_fetches (
	partner_id TEXT NOT NULL REFERENCES federation_partners(id) ON DELETE CASCADE,
	id         TEXT NOT NULL,
	name       TEXT NOT NULL,
	size       BIGINT NOT NULL,
	sha256     TEXT NOT NULL,
	state      TEXT NOT NULL,
	error      TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (partner_id, id)
);
`

const (
	FetchRunning = "fetching"
	FetchDone    = "done"
	FetchFailed  = "failed"

	maxMaterial = 200
)

// MaterialConfig: ohne Ausgangsordner wird nichts übergeben, ohne Eingangsordner nichts geholt.
type MaterialConfig struct {
	Outbox string // OMP_FEDERATION_OUTBOX
	Inbox  string // OMP_FEDERATION_INBOX, z. B. ein Eingangsordner des Ingest
	MBps   int    // OMP_FEDERATION_MATERIAL_MBPS: Grenze beim Ausliefern, Megabit je Sekunde und Partner
	MaxGB  int    // OMP_FEDERATION_MATERIAL_MAX_GB: größte Datei, die geholt wird
}

func MaterialConfigFromEnv() MaterialConfig {
	n, _ := strconv.Atoi(os.Getenv("OMP_FEDERATION_MATERIAL_MBPS"))
	if n <= 0 {
		n = 200
	}
	max, _ := strconv.Atoi(os.Getenv("OMP_FEDERATION_MATERIAL_MAX_GB"))
	if max <= 0 {
		max = 100
	}
	return MaterialConfig{Outbox: os.Getenv("OMP_FEDERATION_OUTBOX"), Inbox: os.Getenv("OMP_FEDERATION_INBOX"), MBps: n, MaxGB: max}
}

// Material ist eine übergebene Datei, wie sie im Dokument an den Partner steht.
type Material struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
	Error  string `json:"error,omitempty"`
}

// MaterialView ist der Stand für die Oberfläche.
type MaterialView struct {
	Material
	PartnerID string `json:"partnerId"`
	Partner   string `json:"partner"`
	Direction string `json:"direction"`       // out = wir geben | in = der Partner gibt uns
	State     string `json:"state,omitempty"` // hashing | ready (out), offered | fetching | done | failed (in)
	Done      int64  `json:"done,omitempty"`
}

// plainName: nur eine Datei direkt im Ordner, keine Verzeichnisteile, nichts Verstecktes.
func plainName(name string) bool {
	return name != "" && len(name) <= 200 && name == filepath.Base(name) && !strings.HasPrefix(name, ".") &&
		!strings.ContainsAny(name, "/\\") && !strings.ContainsFunc(name, func(r rune) bool { return r < 32 || r == 127 })
}

// outboxFile öffnet eine Datei des Ausgangsordners; Verknüpfungen nach außen zählen nicht.
func (c MaterialConfig) outboxFile(name string) (*os.File, os.FileInfo, error) {
	if c.Outbox == "" || !plainName(name) {
		return nil, nil, ErrNotFound
	}
	path := filepath.Join(c.Outbox, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, ErrNotFound
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	return f, info, nil
}

// OutboxFiles sind die Dateien, die übergeben werden können.
func (c MaterialConfig) OutboxFiles() []Material {
	out := []Material{}
	entries, err := os.ReadDir(c.Outbox)
	if c.Outbox == "" || err != nil {
		return out
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && plainName(e.Name()) {
			out = append(out, Material{Name: e.Name(), Size: info.Size()})
		}
	}
	return out
}

// HandOver merkt eine Datei für einen Partner vor; die Prüfsumme entsteht im Hintergrund, erst dann sieht er sie.
func (p *Peering) HandOver(ctx context.Context, partnerID, name string) (Material, error) {
	pa, err := p.st.Partner(ctx, partnerID)
	if err != nil {
		return Material{}, err
	}
	if !pa.Active() {
		return Material{}, fmt.Errorf("%w: die Kopplung ist nicht aktiv", ErrConflict)
	}
	f, info, err := p.material.outboxFile(name)
	if err != nil {
		return Material{}, err
	}
	m := Material{ID: newID(), Name: name, Size: info.Size()}
	if _, err := p.st.db.ExecContext(ctx, `INSERT INTO federation_material (partner_id, id, name, size) VALUES ($1,$2,$3,$4)`, partnerID, m.ID, m.Name, m.Size); err != nil {
		f.Close()
		return Material{}, err
	}
	go func() {
		defer f.Close()
		h := sha256.New()
		n, err := io.Copy(h, f)
		sum, msg := hex.EncodeToString(h.Sum(nil)), ""
		if err != nil || n != m.Size {
			sum, msg = "", "Datei beim Lesen verändert oder unlesbar"
		}
		if _, err := p.st.db.ExecContext(context.WithoutCancel(ctx), `UPDATE federation_material SET sha256=$3, error=$4 WHERE partner_id=$1 AND id=$2`, partnerID, m.ID, sum, msg); err != nil {
			slog.Warn("federation: Prüfsumme nicht gespeichert", "error", err)
		}
		p.Kick()
	}()
	return m, nil
}

func (p *Peering) Withdraw(ctx context.Context, partnerID, id string) error {
	res, err := p.st.db.ExecContext(ctx, `DELETE FROM federation_material WHERE partner_id=$1 AND id=$2`, partnerID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	p.Kick()
	return nil
}

func (s *Store) handed(ctx context.Context, partnerID string) ([]Material, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, size, sha256, error FROM federation_material WHERE partner_id=$1 ORDER BY created_at, id LIMIT $2`, partnerID, maxMaterial)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Material
	for rows.Next() {
		var m Material
		if err := rows.Scan(&m.ID, &m.Name, &m.Size, &m.SHA256, &m.Error); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (p *Peering) offeredBy(ctx context.Context, partnerID string) []Material {
	st, err := p.st.PeerState(ctx, partnerID)
	if err != nil || st.Doc == nil {
		return nil
	}
	return st.Doc.Material
}

// throttled begrenzt das Ausliefern und schiebt die Schreibfrist der Verbindung mit.
type throttled struct {
	http.ResponseWriter
	rc        *http.ResponseController
	perSecond int
	start     time.Time
	sent      int
}

func (t *throttled) Write(b []byte) (int, error) {
	if t.start.IsZero() {
		t.start = time.Now()
	}
	_ = t.rc.SetWriteDeadline(time.Now().Add(30 * time.Second))
	n, err := t.ResponseWriter.Write(b)
	t.sent += n
	if wait := time.Duration(float64(t.sent)/float64(t.perSecond)*float64(time.Second)) - time.Since(t.start); wait > 0 {
		time.Sleep(wait)
	}
	return n, err
}

// serveMaterial liefert eine an genau diesen Partner übergebene Datei (mit Range für die Fortsetzung).
func (p *Peering) serveMaterial(w http.ResponseWriter, r *http.Request, pa Partner) {
	list, err := p.st.handed(r.Context(), pa.ID)
	i := slices.IndexFunc(list, func(m Material) bool { return m.ID == r.PathValue("id") && m.SHA256 != "" })
	if err != nil || i < 0 {
		http.NotFound(w, r)
		return
	}
	f, info, err := p.material.outboxFile(list[i].Name)
	if err != nil || info.Size() != list[i].Size {
		if err == nil {
			f.Close()
		}
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	// Eine Auslieferung je Partner: sonst gälte die Bandbreitengrenze nur je Verbindung.
	if _, busy := p.serving.LoadOrStore(pa.ID, true); busy {
		http.Error(w, "busy", http.StatusTooManyRequests)
		return
	}
	defer p.serving.Delete(pa.ID)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(&throttled{ResponseWriter: w, rc: http.NewResponseController(w), perSecond: p.material.MBps * 125_000}, r, "", time.Time{}, f)
}

// Fetch beginnt (oder wiederholt) das Holen einer angebotenen Datei.
func (p *Peering) Fetch(ctx context.Context, partnerID, id string) error {
	if p.material.Inbox == "" {
		return fmt.Errorf("%w: kein Eingangsordner eingerichtet (OMP_FEDERATION_INBOX)", ErrConflict)
	}
	list := p.offeredBy(ctx, partnerID)
	i := slices.IndexFunc(list, func(m Material) bool { return m.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	m := list[i]
	if !plainName(m.Name) || len(m.SHA256) != 64 || m.Size < 0 {
		return fmt.Errorf("%w: der Partner nennt unbrauchbare Angaben", ErrInput)
	}
	if p.material.MaxGB > 0 && m.Size > int64(p.material.MaxGB)<<30 {
		return fmt.Errorf("%w: die Datei ist größer als %d GB (OMP_FEDERATION_MATERIAL_MAX_GB)", ErrConflict, p.material.MaxGB)
	}
	_, err := p.st.db.ExecContext(ctx, `INSERT INTO federation_fetches (partner_id, id, name, size, sha256, state) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (partner_id, id) DO UPDATE SET state=$6, error=''`, partnerID, m.ID, m.Name, m.Size, m.SHA256, FetchRunning)
	if err == nil {
		p.Kick()
	}
	return err
}

func (p *Peering) partFile(partnerID, id string) string {
	return filepath.Join(p.material.Inbox, ".fed-"+tokenHash(partnerID + "/" + id)[:32]+".part")
}

// ResumeFetches startet jeden offenen Abruf, der gerade nicht läuft (auch nach einem Neustart).
func (p *Peering) ResumeFetches(ctx context.Context) {
	rows, err := p.st.db.QueryContext(ctx, `SELECT partner_id, id, name, size, sha256 FROM federation_fetches WHERE state=$1`, FetchRunning)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var partnerID string
		var m Material
		if rows.Scan(&partnerID, &m.ID, &m.Name, &m.Size, &m.SHA256) != nil {
			return
		}
		// Je Partner nacheinander.
		if _, running := p.fetching.LoadOrStore(partnerID, true); running {
			continue
		}
		go func() {
			defer p.Kick() // der nächste wartende Abruf beginnt sofort
			defer p.fetching.Delete(partnerID)
			err := p.fetch(ctx, partnerID, m)
			state, msg := FetchDone, ""
			if errors.Is(err, errChecksum) || errors.Is(err, errGone) {
				state, msg = FetchFailed, err.Error()
			} else if err != nil {
				state, msg = FetchRunning, err.Error() // nächste Runde setzt fort
			}
			if ctx.Err() == nil {
				if _, err := p.st.db.ExecContext(ctx, `UPDATE federation_fetches SET state=$3, error=$4 WHERE partner_id=$1 AND id=$2`, partnerID, m.ID, state, cleanText(msg, 300)); err != nil {
					slog.Warn("federation: Abrufstand", "error", err)
				}
			}
		}()
	}
}

var (
	errChecksum = errors.New("Prüfsumme stimmt nicht — die Datei wurde verworfen")
	errGone     = errors.New("der Partner gibt die Datei nicht mehr heraus")
)

func (p *Peering) fetch(ctx context.Context, partnerID string, m Material) error {
	pa, err := p.st.Partner(ctx, partnerID)
	if err != nil {
		return err
	}
	if !pa.Active() {
		return errGone
	}
	if err := os.MkdirAll(p.material.Inbox, 0o750); err != nil {
		return err
	}
	part := p.partFile(partnerID, m.ID)
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	defer f.Close()
	have, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if have > m.Size {
		have = 0
		if err := f.Truncate(0); err != nil {
			return err
		}
	}
	if have < m.Size {
		if err := p.download(ctx, pa, m, have, f); err != nil {
			return err
		}
	}
	r, err := os.Open(part)
	if err != nil {
		return err
	}
	defer r.Close()
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != m.SHA256 {
		_ = os.Remove(part)
		return errChecksum
	}
	// Nichts überschreiben: bei gleichem Namen eine Nummer anhängen.
	ext := filepath.Ext(m.Name)
	for n := 0; n < 1000; n++ {
		name := m.Name
		if n > 0 {
			name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(m.Name, ext), n, ext)
		}
		target := filepath.Join(p.material.Inbox, name)
		if err := os.Link(part, target); err == nil {
			return os.Remove(part)
		} else if !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	return errors.New("kein freier Dateiname")
}

func (p *Peering) download(ctx context.Context, pa Partner, m Material, offset int64, w io.Writer) error {
	tr := &http.Transport{TLSClientConfig: clientTLS(p.cert, pa.Fingerprint, pa.NextFingerprint), DisableKeepAlives: true, ResponseHeaderTimeout: 15 * time.Second}
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	err := errors.New("keine Adresse des Partners bekannt")
	for _, base := range checkURLs(pa.URLs) {
		// Bleiben 60 s lang keine Daten aus, wird abgebrochen und später fortgesetzt.
		cctx, cancel := context.WithCancel(ctx)
		idle := time.AfterFunc(time.Minute, cancel)
		err = func() error {
			req, err := http.NewRequestWithContext(cctx, http.MethodGet, base+"/federation/v1/material/"+m.ID, nil)
			if err != nil {
				return err
			}
			if offset > 0 {
				req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
			}
			res, err := client.Do(req)
			if err != nil {
				return err
			}
			defer res.Body.Close()
			switch {
			case res.StatusCode == http.StatusNotFound:
				return errGone
			case offset > 0 && res.StatusCode != http.StatusPartialContent, offset == 0 && res.StatusCode != http.StatusOK:
				return fmt.Errorf("Partner antwortet %d", res.StatusCode)
			}
			n, err := io.Copy(w, io.LimitReader(&alive{r: res.Body, t: idle}, m.Size-offset))
			offset += n
			if err == nil && offset < m.Size {
				err = io.ErrUnexpectedEOF
			}
			return err
		}()
		idle.Stop()
		cancel()
		if err == nil || errors.Is(err, errGone) {
			return err
		}
	}
	return err
}

type alive struct {
	r io.Reader
	t *time.Timer
}

func (a *alive) Read(b []byte) (int, error) {
	n, err := a.r.Read(b)
	a.t.Reset(time.Minute)
	return n, err
}

// MaterialViews: was wir gegeben haben und was uns Partner geben.
func (p *Peering) MaterialViews(ctx context.Context) ([]MaterialView, error) {
	partners, err := p.st.Partners(ctx)
	if err != nil {
		return nil, err
	}
	out := []MaterialView{}
	for _, pa := range partners {
		if pa.RevokedAt != nil {
			continue
		}
		mine, err := p.st.handed(ctx, pa.ID)
		if err != nil {
			return nil, err
		}
		for _, m := range mine {
			v := MaterialView{Material: m, PartnerID: pa.ID, Partner: pa.Name, Direction: "out", State: "hashing"}
			if m.SHA256 != "" {
				v.State = "ready"
			} else if m.Error != "" {
				v.State = FetchFailed
			}
			out = append(out, v)
		}
		for _, m := range p.offeredBy(ctx, pa.ID) {
			v := MaterialView{Material: m, PartnerID: pa.ID, Partner: pa.Name, Direction: "in", State: "offered"}
			err := p.st.db.QueryRowContext(ctx, `SELECT state, error FROM federation_fetches WHERE partner_id=$1 AND id=$2`, pa.ID, m.ID).Scan(&v.State, &v.Error)
			if err == nil && v.State == FetchRunning {
				if info, err := os.Stat(p.partFile(pa.ID, m.ID)); err == nil {
					v.Done = info.Size()
				}
			}
			out = append(out, v)
		}
	}
	return out, nil
}
