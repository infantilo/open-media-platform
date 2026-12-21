// Command omp-newscut ist der Schnittdienst News Cut als eigener Node (Fachdienste N5, docs/contracts/CONTRACT-NEWSCUT.md): Er meldet sich
// bei der Registry an, liefert sein Manifest (`/service.json`) und bedient seine Routen unter `/service/…`. Das Dienst-Gateway der Plattform
// (`/api/v1/ext/newscut/…`) prüft Anmeldung und Funktionsrechte und reicht die Anfragen mit dem Dienst-Geheimnis weiter.
package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"

	"github.com/infantilo/openmediaplatform/nodes/omp-newscut/internal/descriptor"
	"github.com/infantilo/openmediaplatform/nodes/omp-newscut/internal/health"
	"github.com/infantilo/openmediaplatform/nodes/omp-newscut/internal/idgen"
	"github.com/infantilo/openmediaplatform/nodes/omp-newscut/internal/is04"
	"github.com/infantilo/openmediaplatform/nodes/omp-newscut/internal/newscut"
)

//go:embed ui
var uiFS embed.FS

const (
	serviceName = "newscut"
	base        = "/service"
	hToken      = "X-OMP-Service-Token"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	label := getEnv("OMP_LABEL", "News Cut")
	registryURL := getEnv("OMP_REGISTRY_URL", "http://127.0.0.1:8010")
	natsURL := getEnv("OMP_NATS_URL", "nats://localhost:4222")
	host := getEnv("OMP_HOST", getEnv("OMP_MOCK_HOST", "127.0.0.1"))
	svcToken := os.Getenv("OMP_SERVICE_TOKEN")
	if svcToken == "" {
		slog.Error("OMP_SERVICE_TOKEN fehlt: der Dienst läuft nur unter dem Orchestrator")
		os.Exit(1)
	}
	platformURL := getEnv("OMP_ORCHESTRATOR_URL", "http://127.0.0.1:8000")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	svc := newscut.New(newscut.Config{DataDir: os.Getenv("OMP_NEWSCUT_DIR"), FFmpeg: os.Getenv("OMP_FFMPEG"), FFprobe: os.Getenv("OMP_FFPROBE"), PlatformURL: platformURL})
	rt := &newscut.MuxRoutes{Mux: http.NewServeMux()}
	if err := newscut.Mount(rt, svc); err != nil {
		slog.Error("Routen", "error", err)
		os.Exit(1)
	}
	if err := svc.Start(ctx); err != nil {
		slog.Error("Start", "error", err)
		os.Exit(1)
	}
	mf := manifest(rt.Routes)

	// Dienst-Routen: nur mit dem Geheimnis des Orchestrators
	guard := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get(hToken)), []byte(svcToken)) != 1 {
				http.Error(w, "Dienst-Geheimnis fehlt", http.StatusUnauthorized)
				return
			}
			h.ServeHTTP(w, r)
		})
	}
	mux := http.NewServeMux()
	nodeID, deviceID := idgen.NewV4(), idgen.NewV4()
	store := descriptor.NewStore(label)
	mux.Handle("/", descriptor.Handler(store))
	mux.HandleFunc("GET /service.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(mf)
	})
	mux.Handle(base+"/", http.StripPrefix(base, guard(rt.Mux)))
	// Oberfläche: das Gateway holt sie unter <base>/ui/<datei> (mit Dienst-Geheimnis)
	mux.Handle("GET "+base+"/ui/{file}", guard(http.HandlerFunc(serveUI)))
	handler := requireNodeToken(mux)

	ln, err := net.Listen("tcp", fmt.Sprintf(":%s", getEnv("OMP_PORT", "0")))
	if err != nil {
		slog.Error("listen", "error", err)
		os.Exit(1)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	go func() {
		slog.Info("omp-newscut lauscht", "port", port)
		if err := http.Serve(ln, handler); err != nil && ctx.Err() == nil {
			slog.Error("http", "error", err)
		}
	}()

	node := is04.NewNode(nodeID, label, host, port, "http")
	if iid := os.Getenv("OMP_INSTANCE_ID"); iid != "" {
		node.Tags["urn:x-omp:instance"] = []string{iid}
	}
	device := is04.NewDevice(deviceID, label+" Device", nodeID, []string{}, []string{})
	reg := is04.NewClient(registryURL)
	registerAll := func(ctx context.Context) error {
		if err := reg.Register(ctx, "node", node); err != nil {
			return err
		}
		return reg.Register(ctx, "device", device)
	}
	pub, err := health.Connect(natsURL)
	if err != nil {
		slog.Warn("NATS nicht erreichbar, ohne Health-Meldung", "error", err)
	} else {
		defer pub.Close()
	}
	registerWithRetry(ctx, registerAll)
	slog.Info("omp-newscut angemeldet", "node_id", nodeID)
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := reg.Heartbeat(ctx, nodeID); err != nil {
				slog.Warn("Heartbeat", "error", err)
				if err == is04.ErrNotRegistered {
					registerWithRetry(ctx, registerAll)
				}
			}
			if pub != nil {
				_ = pub.Publish(health.Status{NodeID: nodeID, Label: label, Status: "ok", MediaReady: true})
			}
		}
	}
}

// serveUI liefert die Oberfläche (Bedienelement `omp-newscut-view`); das Gateway reicht sie unter `/api/v1/ext/newscut/_ui/…` durch.
func serveUI(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if strings.Contains(name, "/") || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	b, err := uiFS.ReadFile(path.Join("ui", name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch path.Ext(name) {
	case ".js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case ".json":
		w.Header().Set("Content-Type", "application/json")
	}
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(b)
}

func manifest(routes []newscut.RouteInfo) map[string]any {
	l := func(de, en string) map[string]string { return map[string]string{"de": de, "en": en} }
	var feats []map[string]any
	for _, f := range newscut.Features() {
		feats = append(feats, map[string]any{"id": f.ID, "group": l("News Cut", "News Cut"), "label": l(f.De, f.En)})
	}
	var rs []map[string]any
	for _, r := range routes {
		m := map[string]any{"method": r.Method, "path": r.Path, "features": r.Features}
		if r.MaxBody != 0 {
			m["maxBody"] = r.MaxBody
		}
		rs = append(rs, m)
	}
	return map[string]any{
		"name": serviceName, "kind": "newscut", "version": 1, "base": base,
		"features": feats, "routes": rs,
		"ui": []map[string]any{{
			"id": "newscut", "placement": "main", "after": "review", "label": l("News Cut", "News Cut"),
			"element": "omp-newscut-view", "bundle": "newscut.js",
		}},
		"tiles": []map[string]any{{
			"id": "cut", "label": l("News Cut", "News Cut"), "needs": []string{"newscut.*"},
			"element": "omp-newscut-view", "bundle": "newscut.js",
		}},
		// Vollmacht (Fachdienste N3/N4): Material lesen und das Ergebnis anmelden — immer im Namen der Person.
		"delegate": []map[string]string{
			{"method": "GET", "path": "/api/v1/material/**"},
			{"method": "POST", "path": "/api/v1/material/result-tickets"},
			{"method": "POST", "path": "/api/v1/material/results"},
		},
	}
}

func registerWithRetry(ctx context.Context, register func(context.Context) error) {
	for {
		err := register(ctx)
		if err == nil {
			return
		}
		slog.Warn("Anmeldung fehlgeschlagen, neuer Versuch", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func getEnv(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}
