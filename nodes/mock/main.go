package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/infantilo/openmediaplatform/nodes/mock/internal/connection"
	"github.com/infantilo/openmediaplatform/nodes/mock/internal/descriptor"
	"github.com/infantilo/openmediaplatform/nodes/mock/internal/health"
	"github.com/infantilo/openmediaplatform/nodes/mock/internal/idgen"
	"github.com/infantilo/openmediaplatform/nodes/mock/internal/is04"
	"github.com/infantilo/openmediaplatform/nodes/mock/internal/mtls"
	"github.com/infantilo/openmediaplatform/nodes/mock/internal/uibundle"
)

// heartbeatInterval gilt sowohl für den IS-04-Heartbeat als auch für die
// NATS-Health-Publikation (UMSETZUNG.md A7: "alle 5s"), deutlich unter
// registration_expiry_interval (12s, deploy/nmos/registry.json).
const heartbeatInterval = 5 * time.Second

// withCORS ergänzt jede Antwort um `Access-Control-Allow-Origin: *` —
// alle NMOS-APIs (IS-04, IS-05) müssen laut AMWA-Spezifikation CORS für
// Browser-basierte Controller unterstützen. Live am echten AMWA-IS-05-01-
// Tool-Lauf gefunden (UMSETZUNG.md D9, docs/decisions.md): ohne diesen
// Header schlugen elf Tests mit "'Access-Control-Allow-Origin' not in
// CORS headers" fehl. Global statt pro Handler-Paket (`descriptor`/
// `connection`/`uibundle`), weil die Anforderung API-übergreifend gilt,
// nicht IS-05-spezifisch ist.
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		next.ServeHTTP(w, r)
	})
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	label := flag.String("label", getEnv("OMP_LABEL", "Mock Node"), "Label der simulierten Node")
	senders := flag.Int("senders", 1, "Anzahl simulierter Sender")
	receivers := flag.Int("receivers", 1, "Anzahl simulierter Receiver")
	envPort, err := strconv.Atoi(getEnv("OMP_PORT", "9001"))
	if err != nil {
		envPort = 9001
	}
	port := flag.Int("port", envPort, "Port des Mock-Node-HTTP-API (descriptor.json, params)")
	uiBundle := flag.Bool("ui-bundle", false, "Beispiel-Node-UI-Bundle servieren (/ui/manifest.json, /ui/bundle.js) statt des generischen Descriptor-Panels")
	flag.Parse()

	registryURL := getEnv("OMP_REGISTRY_URL", "http://127.0.0.1:8010")
	natsURL := getEnv("OMP_NATS_URL", "nats://localhost:4222")
	host := getEnv("OMP_MOCK_HOST", "127.0.0.1")

	// mTLS (UMSETZUNG.md D3, ARCHITECTURE.md §4.6) — opt-in, Default aus
	// (siehe orchestrator/internal/config.go für dieselben Variablennamen
	// auf der Orchestrator-Seite). tlsConfig ist nil, wenn deaktiviert —
	// der Node startet dann unverändert per http.ListenAndServe wie vor D3.
	mtlsEnabled := getEnv("OMP_MTLS_ENABLED", "false") == "true"
	tlsConfig, err := mtls.ServerTLSConfig(mtls.Config{
		Enabled:  mtlsEnabled,
		CertFile: getEnv("OMP_MTLS_CERT_FILE", "../../.run/mtls/mock-node.crt"),
		KeyFile:  getEnv("OMP_MTLS_KEY_FILE", "../../.run/mtls/mock-node.key"),
		CAFile:   getEnv("OMP_MTLS_CA_FILE", "../../.run/mtls/root_ca.crt"),
	})
	if err != nil {
		slog.Error("mtls config failed", "error", err)
		os.Exit(1)
	}
	protocol := "http"
	if tlsConfig != nil {
		protocol = "https"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	nodeID := idgen.NewV4()
	deviceID := idgen.NewV4()

	senderIDs := make([]string, *senders)
	for i := range senderIDs {
		senderIDs[i] = idgen.NewV4()
	}
	receiverIDs := make([]string, *receivers)
	for i := range receiverIDs {
		receiverIDs[i] = idgen.NewV4()
	}

	// Erst lauschen, dann registrieren: der Launcher gibt OMP_PORT=0 vor, der echte Port steht erst danach fest.
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		slog.Error("mock node listen failed", "error", err)
		os.Exit(1)
	}
	*port = listener.Addr().(*net.TCPAddr).Port

	node := is04.NewNode(nodeID, *label, host, *port, protocol)
	// Instanz-Korrelation für den Launcher (UMSETZUNG.md C8/D6 Teil 2/D7
	// Teil 1): omp-node-sdk-basierte Rust-Nodes setzen diesen Tag aus
	// OMP_INSTANCE_ID automatisch (registry.instanceID() im
	// Orchestrator liest ihn) — dem Go-Mock fehlte das bisher komplett,
	// weil er bislang nur von Hand mit expliziten Flags gestartet wurde,
	// nie über den Launcher. Ohne den Tag bleibt registry.NodeView.
	// InstanceID leer und jede launcher-/workflow-gestartete Mock-Instanz
	// ist für den Orchestrator nicht von einer manuell gestarteten zu
	// unterscheiden (per Live-Test bei D7 Teil 1 gefunden: ein Workflow
	// mit zwei Mock-Rollen lief nie aus "starting" heraus).
	if instanceID := getEnv("OMP_INSTANCE_ID", ""); instanceID != "" {
		node.Tags["urn:x-omp:instance"] = []string{instanceID}
	}
	device := is04.NewDevice(deviceID, *label+" Device", nodeID, senderIDs, receiverIDs)

	senderResources := make([]is04.Sender, len(senderIDs))
	for i, id := range senderIDs {
		senderResources[i] = is04.NewSender(id, fmt.Sprintf("%s Sender %d", *label, i+1), deviceID)
	}
	receiverResources := make([]is04.Receiver, len(receiverIDs))
	for i, id := range receiverIDs {
		receiverResources[i] = is04.NewReceiver(id, fmt.Sprintf("%s Receiver %d", *label, i+1), deviceID)
	}

	registryClient := is04.NewClient(registryURL)

	registerAll := func(ctx context.Context) error {
		if err := registryClient.Register(ctx, "node", node); err != nil {
			return err
		}
		if err := registryClient.Register(ctx, "device", device); err != nil {
			return err
		}
		for _, s := range senderResources {
			if err := registryClient.Register(ctx, "sender", s); err != nil {
				return err
			}
		}
		for _, r := range receiverResources {
			if err := registryClient.Register(ctx, "receiver", r); err != nil {
				return err
			}
		}
		return nil
	}

	store := descriptor.NewStore(*label)
	receiverConnStore := connection.NewReceiverStore(receiverIDs)
	senderConnStore := connection.NewSenderStore(senderIDs)

	mux := http.NewServeMux()
	mux.Handle("/", descriptor.Handler(store))
	// Nachtrag 194: `GET /x-nmos` (die node-globale Liste der hier
	// implementierten NMOS-API-Familien) fehlte komplett — live an
	// AMWA-`auto_connection_1` gefunden ("Incorrect response code: 404"),
	// der erste der beiden `basics()`-Basis-Discovery-Checks
	// (`GenericTest.do_test_base_path`), unabhängig von Sendern/
	// Receivern. Dieser Mock-Node implementiert nur die Connection-API
	// selbst als HTTP-Server (IS-04 läuft als Registration-Client, keine
	// eigene abfragbare Node-API-Oberfläche), daher nur `["connection/"]`.
	// Nur die exakte, nicht auf "/" endende Form registriert (kein
	// zusätzliches "GET /x-nmos/"): ein Go-1.22-`ServeMux` verbietet ein
	// methodenloses `Handle("/x-nmos/connection/", ...)` UNTER einem
	// methodenspezifischen `"GET /x-nmos/"`-Teilbaum-Muster (Panic bei
	// Programmstart: "matches more methods ... but has a more specific
	// path pattern", live gefunden) — die getestete Form ist ohnehin nur
	// die bare "/x-nmos" (kein Trailing-Slash), s. o.
	mux.HandleFunc("GET /x-nmos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode([]string{"connection/"})
	})
	mux.Handle("/x-nmos/connection/", connection.Handler(receiverConnStore, senderConnStore))
	if *uiBundle {
		mux.Handle("/ui/", uibundle.Handler())
	}
	handler := withCORS(requireNodeToken(mux))

	go func() {
		addr := fmt.Sprintf(":%d", *port)
		var serveErr error
		if tlsConfig != nil {
			slog.Info("mock node https (mTLS) api listening", "addr", addr)
			srv := &http.Server{Addr: addr, Handler: handler, TLSConfig: tlsConfig}
			// Zertifikat/Key sind bereits in tlsConfig geladen
			// (mtls.ServerTLSConfig) — leere Pfade weisen
			// ListenAndServeTLS an, ausschließlich srv.TLSConfig zu
			// verwenden statt selbst erneut von Datei zu laden.
			serveErr = srv.ServeTLS(listener, "", "")
		} else {
			slog.Info("mock node http api listening", "addr", addr)
			serveErr = http.Serve(listener, handler)
		}
		if serveErr != nil {
			slog.Error("mock node http api stopped", "error", serveErr)
		}
	}()

	publisher, err := health.Connect(natsURL)
	if err != nil {
		slog.Error("nats connect failed, continuing without health publishing", "error", err)
	} else {
		defer publisher.Close()
	}

	slog.Info("registering mock node",
		"node_id", nodeID, "label", *label, "senders", *senders, "receivers", *receivers)

	registerWithRetry(ctx, registerAll)

	slog.Info("mock node registered", "node_id", nodeID)

	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			slog.Info("mock node shutting down", "node_id", nodeID)
			return
		case <-ticker.C:
			if err := registryClient.Heartbeat(ctx, nodeID); err != nil {
				slog.Warn("heartbeat failed", "error", err)
				if err == is04.ErrNotRegistered {
					registerWithRetry(ctx, registerAll)
				}
			}
			if publisher != nil {
				status := health.Status{
					NodeID:     nodeID,
					Label:      *label,
					Status:     "ok",
					Senders:    *senders,
					Receivers:  *receivers,
					MediaReady: true,
				}
				if err := publisher.Publish(status); err != nil {
					slog.Warn("health publish failed", "error", err)
				}
			}
		}
	}
}

// registerWithRetry versucht register bis zum Erfolg oder bis ctx endet;
// verhindert, dass eine kurzzeitig nicht erreichbare Registry den
// Mock-Node abstürzen lässt (Resilienz-Linie wie internal/registry.Poller
// im Orchestrator).
func registerWithRetry(ctx context.Context, register func(context.Context) error) {
	for {
		if err := register(ctx); err == nil {
			return
		} else {
			slog.Warn("registration failed, retrying", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
