package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/graph"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/mxldomains"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/registry"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/tracing"
	"github.com/infantilo/openmediaplatform/podmanrun"
)

const bridgeType = "omp-mxl-bridge"

// Wartezeit auf die Anmeldung einer neu gestarteten Brücke (Tests verkürzen sie).
var (
	bridgeRegisterTimeout = 20 * time.Second
	bridgeRegisterPoll    = 300 * time.Millisecond
)

// domainBridges verbindet einen Sender mit einem Empfänger in einer anderen MXL-Domain über omp-mxl-bridge
// (Kap. 103 Teil 6): vorhandene passende Brücke nutzen, sonst eine im Format der Quelle starten.
type domainBridges struct {
	gs    GraphService
	ls    LauncherService
	ds    MXLDomainStore
	nodes NodeLister
	maint MaintenanceService
	audit DomainAuditLogger
	mu    sync.Mutex // nacheinander: zwei Verbindungen (Bild + Ton) sollen sich eine Brücke teilen
}

type bridgeError struct {
	status int
	msg    string
}

func (e bridgeError) Error() string { return e.msg }

func refuse(status int, format string, a ...any) error {
	return bridgeError{status, fmt.Sprintf(format, a...)}
}

type bridgeResult struct {
	Bridge  string `json:"bridge"` // Instanz-ID der Brücke
	Created bool   `json:"created"`
}

// handlePostDomainBridge liefert POST /api/v1/graph/domain-bridges {"from":"<senderId>","to":"<receiverId>"}.
func handlePostDomainBridge(b *domainBridges) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}
		ctx := tracing.FromRequest(r)
		w.Header().Set(tracing.HeaderTraceID, tracing.TraceID(ctx))
		res, err := b.connect(ctx, body.From, body.To)
		if err != nil {
			var be bridgeError
			if errors.As(err, &be) {
				http.Error(w, be.msg, be.status)
				return
			}
			writeGraphError(w, err)
			return
		}
		logDomainAudit(b.audit, actorFromRequest(r), "instance", res.Bridge, "connect-across-mxl-domains",
			map[string]any{"from": body.From, "to": body.To, "created": res.Created})
		writeJSON(w, http.StatusOK, res)
	}
}

func findSender(nodes []registry.NodeView, id string) (registry.NodeView, registry.SenderView, bool) {
	for _, n := range nodes {
		for _, s := range n.Senders {
			if s.ID == id {
				return n, s, true
			}
		}
	}
	return registry.NodeView{}, registry.SenderView{}, false
}

func findReceiver(nodes []registry.NodeView, id string) (registry.NodeView, registry.ReceiverView, bool) {
	for _, n := range nodes {
		for _, r := range n.Receivers {
			if r.ID == id {
				return n, r, true
			}
		}
	}
	return registry.NodeView{}, registry.ReceiverView{}, false
}

func mediumOf(format string) string {
	switch {
	case strings.HasSuffix(format, ":video"):
		return "video"
	case strings.HasSuffix(format, ":audio"):
		return "audio"
	}
	return ""
}

func senderOfMedium(n registry.NodeView, medium string) (registry.SenderView, bool) {
	for _, s := range n.Senders {
		if mediumOf(s.Format) == medium {
			return s, true
		}
	}
	return registry.SenderView{}, false
}

func receiverOfMedium(n registry.NodeView, medium string) (registry.ReceiverView, bool) {
	for _, r := range n.Receivers {
		if mediumOf(r.Format) == medium {
			return r, true
		}
	}
	return registry.ReceiverView{}, false
}

func (b *domainBridges) hostOf(instanceID string) string {
	if in, ok := b.ls.Get(instanceID); ok {
		return in.HostID
	}
	return ""
}

// bridgeFormat liefert das Format der Brücke als Start-Umgebung: das des verbundenen Signals, ergänzt um das zweite
// Medium desselben Nodes, damit Bild und Ton einer Quelle durch dieselbe Brücke passen.
func bridgeFormat(source registry.NodeView, sender registry.SenderView) (map[string]string, error) {
	video, hasVideo := senderOfMedium(source, "video")
	audio, hasAudio := senderOfMedium(source, "audio")
	switch mediumOf(sender.Format) {
	case "video":
		video, hasVideo = sender, true
		if sender.Width <= 0 || sender.Height <= 0 || sender.RateNum <= 0 {
			return nil, refuse(http.StatusConflict, "the picture format of the source is not known yet (flow not registered) — try again in a few seconds")
		}
	case "audio":
		audio, hasAudio = sender, true
		if sender.SampleRate != 0 && sender.SampleRate != 48000 {
			return nil, refuse(http.StatusConflict, "the bridge carries 48 kHz audio only, the source has %d Hz", sender.SampleRate)
		}
	}
	env := map[string]string{}
	if hasVideo && video.Width > 0 && video.Height > 0 && video.RateNum > 0 {
		den := max(video.RateDen, 1)
		env["OMP_WIDTH"], env["OMP_HEIGHT"] = strconv.Itoa(video.Width), strconv.Itoa(video.Height)
		env["OMP_FRAMERATE_NUM"], env["OMP_FRAMERATE_DEN"] = strconv.Itoa(video.RateNum), strconv.Itoa(den)
	}
	if hasAudio && audio.ChannelCount > 0 {
		env["OMP_AUDIO_CHANNELS"] = strconv.Itoa(audio.ChannelCount)
	}
	return env, nil
}

// formatFits: passt eine laufende Brücke (ihre Start-Umgebung, sonst die Vorgaben des Nodes) zum Signal?
func formatFits(env map[string]string, sender registry.SenderView) bool {
	val := func(key string, def int) int {
		if n, err := strconv.Atoi(env[key]); err == nil && n > 0 {
			return n
		}
		return def
	}
	if mediumOf(sender.Format) == "audio" {
		return sender.ChannelCount <= 0 || sender.ChannelCount == val("OMP_AUDIO_CHANNELS", 2)
	}
	return sender.Width == val("OMP_WIDTH", 640) && sender.Height == val("OMP_HEIGHT", 480) &&
		sender.RateNum*val("OMP_FRAMERATE_DEN", 1) == val("OMP_FRAMERATE_NUM", 25)*max(sender.RateDen, 1)
}

// reusable sucht eine laufende Brücke derselben Richtung: entweder liest ihr Eingang schon diese Quelle, oder er ist frei,
// niemand hört an ihrem Ausgang, ihr anderer Eingang gehört (wenn belegt) derselben Quelle und das Format passt.
func (b *domainBridges) reusable(g graph.Graph, views []registry.NodeView, source registry.NodeView, sender registry.SenderView, host, inDom, outDom string) (string, registry.NodeView, bool, bool) {
	medium := mediumOf(sender.Format)
	feeding := map[string]string{} // Empfänger → Sender
	listened := map[string]bool{}
	for _, e := range g.Edges {
		feeding[e.ToReceiver] = e.FromSender
		listened[e.FromSender] = true
	}
	var freeID string
	var free registry.NodeView
	for _, in := range b.ls.List() {
		if in.Type != bridgeType || in.HostID != host || portDomain(b.ls, in.ID, false) != inDom || portDomain(b.ls, in.ID, true) != outDom {
			continue
		}
		for _, n := range views {
			if n.InstanceID != in.ID {
				continue
			}
			rcv, ok := receiverOfMedium(n, medium)
			out, ok2 := senderOfMedium(n, medium)
			if !ok || !ok2 {
				continue
			}
			if feeding[rcv.ID] == sender.ID {
				return in.ID, n, true, true
			}
			if feeding[rcv.ID] != "" || listened[out.ID] || !formatFits(in.ExtraEnv, sender) {
				continue
			}
			foreign := false
			for _, other := range n.Receivers {
				if from := feeding[other.ID]; from != "" {
					if owner, _, found := findSender(views, from); !found || owner.ID != source.ID {
						foreign = true
					}
				}
			}
			if !foreign && freeID == "" {
				freeID, free = in.ID, n
			}
		}
	}
	return freeID, free, false, freeID != ""
}

// start startet eine Brücke und wartet, bis sie angemeldet ist.
func (b *domainBridges) start(host, inDom, outDom string, format map[string]string) (string, registry.NodeView, error) {
	env := map[string]string{}
	for k, v := range format {
		env[k] = v
	}
	if inDom != mxldomains.DefaultName {
		env[podmanrun.DomainNameKey] = inDom
	}
	env[podmanrun.TargetDomainNameKey] = outDom // auch "default": sonst wüsste die Brücke kein Ziel
	for _, d := range []string{inDom, outDom} {
		if d == mxldomains.DefaultName {
			continue
		}
		if _, err := b.ds.Resolve(d); err != nil {
			return "", registry.NodeView{}, refuse(http.StatusNotFound, "MXL domain %q: %v", d, err)
		}
		if b.ds.Isolated(d) {
			env[podmanrun.SandboxKey] = "1"
		}
	}
	inst, err := b.ls.StartLabeled(bridgeType, "", host, "Bridge "+inDom+" → "+outDom, env)
	if err != nil {
		if errors.Is(err, launcher.ErrUnknownType) {
			return "", registry.NodeView{}, refuse(http.StatusConflict, "the node type %s is not in the catalog of this system", bridgeType)
		}
		return "", registry.NodeView{}, refuse(http.StatusBadGateway, "starting the bridge failed: %v", err)
	}
	for deadline := time.Now().Add(bridgeRegisterTimeout); ; {
		for _, n := range b.nodes.List() {
			if n.InstanceID == inst.ID && len(n.Receivers) >= 2 && len(n.Senders) >= 2 {
				return inst.ID, n, nil
			}
		}
		if time.Now().After(deadline) {
			_ = b.ls.Stop(inst.ID)
			return "", registry.NodeView{}, refuse(http.StatusBadGateway, "the bridge did not register in time — see the log of the instance")
		}
		time.Sleep(bridgeRegisterPoll)
	}
}

func (b *domainBridges) connect(ctx context.Context, from, to string) (bridgeResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	views := b.nodes.List()
	source, sender, ok := findSender(views, from)
	if !ok {
		return bridgeResult{}, refuse(http.StatusNotFound, "graph: unknown sender")
	}
	sink, receiver, ok := findReceiver(views, to)
	if !ok {
		return bridgeResult{}, refuse(http.StatusNotFound, "graph: unknown receiver")
	}
	inDom, outDom := portDomain(b.ls, source.InstanceID, true), portDomain(b.ls, sink.InstanceID, false)
	if inDom == outDom {
		return bridgeResult{}, refuse(http.StatusConflict, "sender and receiver are in the same MXL domain — connect them directly")
	}
	medium := mediumOf(sender.Format)
	if medium == "" || mediumOf(receiver.Format) != medium {
		return bridgeResult{}, refuse(http.StatusConflict, "a domain bridge carries picture or sound only, and both ends must be of the same kind")
	}
	host := b.hostOf(source.InstanceID)
	if host != b.hostOf(sink.InstanceID) {
		return bridgeResult{}, refuse(http.StatusConflict, "sender and receiver run on different hosts — an MXL domain bridge only works on one machine")
	}
	if b.maint != nil && host != "" {
		if _, on := b.maint.Status(host); on {
			return bridgeResult{}, refuse(http.StatusConflict, "target host is in maintenance mode")
		}
	}

	g := b.gs.Graph(ctx)
	id, node, fed, found := b.reusable(g, views, source, sender, host, inDom, outDom)
	created := false
	if !found {
		format, err := bridgeFormat(source, sender)
		if err != nil {
			return bridgeResult{}, err
		}
		if id, node, err = b.start(host, inDom, outDom, format); err != nil {
			return bridgeResult{}, err
		}
		created = true
	}
	in, ok := receiverOfMedium(node, medium)
	out, ok2 := senderOfMedium(node, medium)
	if !ok || !ok2 {
		return bridgeResult{}, refuse(http.StatusBadGateway, "the bridge offers no %s port", medium)
	}
	undo := func() {
		if created {
			_ = b.ls.Stop(id)
		}
	}
	if !fed {
		if err := b.gs.Connect(ctx, from, in.ID); err != nil {
			undo()
			return bridgeResult{}, err
		}
	}
	if err := b.gs.Connect(ctx, out.ID, to); err != nil {
		if !fed && !created {
			_ = b.gs.Disconnect(ctx, in.ID)
		}
		undo()
		return bridgeResult{}, err
	}
	return bridgeResult{Bridge: id, Created: created}, nil
}
