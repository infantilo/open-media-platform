package feed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/feed"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/playout"
)

// Services sind die Kerndienste des Moduls.
type Services struct {
	// NodeCall ruft die Playout-Automation eines Kanals auf (mit Dienst-Token).
	NodeCall func(ctx context.Context, ch playout.Channel, method, path string, body []byte) ([]byte, int, error)
	// Alert meldet eine seit Längerem hängende Zustellung.
	Alert func(channelName, message string)
}

const (
	tick = 2 * time.Second
	// verify: so oft wird ein zugestellter Stand beim Node nachgeprüft (Neustart ohne gespeicherten Stand).
	verify     = 15 * time.Second
	maxBackoff = 30 * time.Second
	alertAfter = 60 * time.Second
)

type channelState struct {
	nextTry, checked, failingSince time.Time
	backoff                        time.Duration
	alerted                        bool
}

// deliverer stellt die wirksame Liste jedes Kanals zu.
type deliverer struct {
	store    *feed.Store
	svc      *Services
	channels interface {
		GetChannel(id string) (playout.Channel, error)
	}
	now   func() time.Time
	state map[string]*channelState
}

// Start läuft nur auf dem Leader.
func (m *Module) Start(ctx context.Context, d module.Deps) error {
	if m.svc == nil || m.svc.NodeCall == nil {
		return nil
	}
	dl := &deliverer{store: m.store, svc: m.svc, channels: playout.NewStore(d.DB), now: time.Now, state: map[string]*channelState{}}
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if err := dl.round(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("feed: delivery round failed", "error", err)
			}
		}
	}
}

func (d *deliverer) round(ctx context.Context) error {
	all, err := d.store.Channels(ctx)
	if err != nil {
		return err
	}
	for id, st := range all {
		ch, err := d.channels.GetChannel(id)
		if errors.Is(err, playout.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		cs := d.state[id]
		if cs == nil {
			cs = &channelState{}
			d.state[id] = cs
		}
		if err := d.channel(ctx, ch, st, cs); err != nil {
			d.failed(ctx, ch, cs, err)
		}
	}
	return nil
}

func (d *deliverer) channel(ctx context.Context, ch playout.Channel, st feed.State, cs *channelState) error {
	now := d.now()
	if now.Before(cs.nextTry) {
		return nil
	}
	if st.Seq <= st.DeliveredSeq {
		if now.Sub(cs.checked) < verify {
			return nil
		}
		cs.checked = now
		seq, err := d.nodeSeq(ctx, ch)
		// Nicht erreichbar: nichts offen; die nächste Prüfung holt es nach.
		if err != nil || seq >= st.Seq {
			return nil
		}
	}
	_, err := d.deliver(ctx, ch, st)
	if err != nil {
		return err
	}
	if st, err = d.store.State(ctx, ch.ID); err == nil && st.DeliveredSeq >= st.Seq {
		*cs = channelState{checked: now}
	}
	return err
}

// deliver liefert den Stand einmal; liefert die Werbeblöcke, die die Automation als gesperrt unverändert ließ.
func (d *deliverer) deliver(ctx context.Context, ch playout.Channel, st feed.State) ([]string, error) {
	list, err := d.store.List(ctx, ch.ID)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{"seq": st.Seq, "list": list})
	if err != nil {
		return nil, err
	}
	raw, code, err := d.svc.NodeCall(ctx, ch, http.MethodPost, "/feed/apply", body)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Code   string   `json:"code"`
		Error  string   `json:"error"`
		Seq    int64    `json:"seq"`
		Errors []string `json:"errors"`
		Locked []string `json:"lockedBlocks"`
	}
	_ = json.Unmarshal(raw, &answer)
	switch {
	case code == http.StatusOK:
		if len(answer.Errors) > 0 {
			slog.Warn("feed: playout automation reported problems", "channel", ch.Name, "errors", answer.Errors)
		}
		if len(answer.Locked) > 0 {
			expired, err := d.store.Expire(ctx, ch.ID, answer.Locked, st.DeliveredSeq)
			if err != nil {
				return nil, err
			}
			if len(expired) > 0 {
				slog.Warn("feed: replacement came too late, default stays", "channel", ch.Name, "replacements", expired)
			}
		}
		return answer.Locked, d.store.Delivered(ctx, ch.ID, st.Seq)
	case answer.Code == "feed.stale":
		return nil, d.store.Ahead(ctx, ch.ID, answer.Seq)
	case answer.Error != "":
		return nil, fmt.Errorf("%s: %s", answer.Code, answer.Error)
	}
	return nil, fmt.Errorf("playout automation answered HTTP %d", code)
}

func (d *deliverer) nodeSeq(ctx context.Context, ch playout.Channel) (int64, error) {
	raw, code, err := d.svc.NodeCall(ctx, ch, http.MethodGet, "/feed/state", nil)
	if err != nil {
		return 0, err
	}
	var v struct {
		Seq       int64 `json:"seq"`
		Accepting bool  `json:"accepting"`
	}
	if code != http.StatusOK || json.Unmarshal(raw, &v) != nil || !v.Accepting {
		return 0, fmt.Errorf("feed state unavailable (HTTP %d)", code)
	}
	return v.Seq, nil
}

func (d *deliverer) failed(ctx context.Context, ch playout.Channel, cs *channelState, err error) {
	now := d.now()
	if cs.failingSince.IsZero() {
		cs.failingSince = now
		slog.Warn("feed: delivery failed, retrying", "channel", ch.Name, "error", err)
	}
	cs.backoff = min(max(cs.backoff*2, tick), maxBackoff)
	cs.nextTry = now.Add(cs.backoff)
	if serr := d.store.Failed(ctx, ch.ID, err.Error()); serr != nil {
		slog.Warn("feed: could not record delivery error", "error", serr)
	}
	if !cs.alerted && now.Sub(cs.failingSince) >= alertAfter && d.svc.Alert != nil {
		cs.alerted = true
		d.svc.Alert(ch.Name, "Sendeliste nicht zugestellt: "+err.Error())
	}
}
