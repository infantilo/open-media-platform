.PHONY: compat-check cluster-drill sbom image-pins-check streamdeck-udev preflight doctor update-keygen update-bundle build test check check-ci up down ci ui nodes contract start hosts stop status mtls-up mtls-down mtls-issue-certs nmos-registry-tls-up nmos-registry-tls-down nats-tls-up nats-tls-down backup restore proxy-up proxy-down soak clean-cache

# Container-Images mit Digest (Audit 2026-10-23): eine Quelle für Makefile und Skripte, s. deploy/images.env.
include deploy/images.env
# Offline-Installationen laden die Images per `podman load`, dabei bleibt der Digest nicht erhalten — dort gilt nur das Tag.
ifneq ($(wildcard .run/images-unpinned),)
img = $(firstword $(subst @, ,$(1)))
else
img = $(1)
endif

.DEFAULT_GOAL := build

# Prüft, ob die Digests in deploy/images.env (und Quadlets/CI/Dockerfile) noch zu den Tags passen; Aktualisieren: ./deploy/dev/update-image-pins.sh
image-pins-check:
	./deploy/dev/update-image-pins.sh --check

GO_MODULES := orchestrator nodes/mock nodes/omp-vfa nodes/omp-vfa-vision tools/contract-check tools/segue-check tools/nmos-conformance-check tools/update-bundle host-agent supervisor update nodeoptions jobwire podmanrun functiondirectory mcp nodes/omp-newscut

build: ui
	$(foreach m,$(GO_MODULES),cd $(m) && go build ./... && cd $(CURDIR) &&) true
	cd nodes && cargo build --workspace --examples

# Bundelt die Shell (Engineering-/Console-Ansicht, UMSETZUNG.md C13) zu
# browserlauffähigem JS (ui/dist, nicht versioniert). ui/shell/shell.ts
# ist seit C13 der einzige Einstiegspunkt (importiert flow-canvas.ts
# selbst) — Browser können kein .ts ausführen; `deno bundle` übernimmt
# das Stripping der Typen ohne Node/npm-Build-Toolchain.
ui:
	mkdir -p ui/dist/modules
	deno bundle ui/shell/shell.ts -o ui/dist/shell.js
	# Kit-Elemente (omp-confirm/-prompt/-toast) für isolierte Node-Oberflächen auf dem zweiten Ursprung (internal/uiorigin)
	deno bundle ui/shell/node-ui-kit.ts -o ui/dist/node-ui-kit.js
	# Modul-Oberflächen (Kapitel 36.3): je ui/modules/<name>/index.ts ein eigenständiges Bundle ui/dist/modules/<name>.js
	for f in ui/modules/*/index.ts; do n=$$(basename $$(dirname $$f)); deno bundle $$f -o ui/dist/modules/$$n.js || exit 1; done
	# Intercom (Kapitel 49): Einrichtung/Kachel und Panel-Element liefert der Intercom-Node selbst aus (Dienst-Oberfläche) —
	# die gebauten Bundles liegen als eingecheckte Kopien im Node (`include_str!`), damit `cargo build` ohne deno läuft.
	cp ui/dist/modules/intercom.js nodes/omp-intercom/ui/admin.js
	deno bundle ui/modules/intercom/panel.ts -o nodes/omp-intercom/ui/bundle.js
	# News Cut (Fachdienste N5): Oberfläche liefert der Dienst selbst aus (`go:embed`), gebaute Kopie im Node.
	cp ui/dist/modules/newscut.js nodes/omp-newscut/ui/newscut.js
	# Segue-Editor (RB7.3): gebaute Kopie im Radio-Automation-Node (`include_str!`), vom Panel per Import geladen.
	deno bundle ui/modules/segue-editor/element.ts -o nodes/omp-radio-automation/ui/segue-editor.js
	deno bundle ui/modules/asrun-timeline/radio.ts -o nodes/omp-radio-automation/ui/asrun-timeline.js
	# Mehrkanal-Platz (Kapitel 96): gebaute Kopie im Node (`include_str!`).
	deno bundle ui/modules/channel-desk/panel.ts -o nodes/omp-channel-desk/ui/bundle.js
	# Audio-Matrix (Kapitel 107.3): gebaute Kopie im Node (`include_str!`).
	deno bundle ui/modules/matrix-editor/panel.ts -o nodes/omp-audio-matrix/ui/bundle.js
	# Raumhall (ENTWURF-RAUMHALL R5): gebaute Kopie im Node (`include_str!`).
	deno bundle ui/modules/reverb/panel.ts -o nodes/omp-audio-reverb/ui/bundle.js
	# Plugin-Host (Kapitel 139): gebaute Kopie im Node (`include_str!`).
	deno bundle ui/modules/plugin-host/panel.ts -o nodes/omp-plugin-host/ui/bundle.js
	# Klare Sprache: gebaute Kopie im Node (`include_str!`).
	deno bundle ui/modules/dialog-clarity/panel.ts -o nodes/omp-dialog-clarity/ui/bundle.js
	# Normalizer-Panel: gebaute Kopie im Node (`include_str!`).
	deno bundle ui/modules/normalizer/panel.ts -o nodes/omp-normalizer/ui/bundle.js
	# OGraf-Editor (Kapitel 90.4): gebaute Kopie im Node (`include_str!`), hängt hinter dem Panel-Bundle.
	deno bundle ui/modules/ograf-editor/library.ts -o nodes/omp-ograf/ui/library.js

# Baut die per deploy/catalog.json vom Instanz-Launcher startbaren Node-
# Binaries (UMSETZUNG.md C8) — separates Target von `build`, weil der
# Launcher vorgebaute Binaries erwartet, kein `cargo run` pro Start.
#
# Alles, was deploy/catalog.json aus target/release startet, wird auch dort
# gebaut (Liste wird aus dem Katalog abgeleitet — eine handgepflegte Liste
# liess neue Nodes still veralten), dazu EXTRA_RELEASE_NODES (nicht als
# Katalog-Kommando verdrahtet). Der Rest des Workspace entsteht im Debug-Profil.
# Erwartung realistisch halten: die Frame-Verarbeitung läuft in GStreamers
# C-Code, Release betrifft nur die Rust-Schicht (docs/decisions.md Nachtrag 163).
GO_NODES := omp-vfa omp-vfa-vision omp-newscut
# Helfer, die ein Node neben seinem eigenen Binary sucht: kein Katalog-Eintrag, gehören aber in Update- und Offline-Paket.
HELPER_BINS := omp-dialog-worker omp-plugin-worker
EXTRA_RELEASE_NODES := omp-subtitle-asr $(HELPER_BINS)
CATALOG_NODES := $(shell sed -n 's|.*nodes/target/release/\([a-z0-9-]*\)".*|\1|p' deploy/catalog.json)
RELEASE_NODES := $(sort $(filter-out $(GO_NODES),$(CATALOG_NODES)) $(EXTRA_RELEASE_NODES))
# Übersicht der nötigen Firewall-Freischaltungen (für Netzwerk/IT).
.PHONY: ports
ports:
	@./deploy/dev/ports.sh

# Auto-Untertitel als Node-Typ: Engine (whisper.cpp) samt Modellen laden und bauen, Container-Image erzeugen. Danach bei
# laufendem System importieren (braucht Internet, einige GB und Zeit). Braucht vorher `make nodes`.
.PHONY: subtitles
subtitles:
	sh tools/asr-engine/install.sh small base
	sh deploy/subtitle-asr/build.sh
	@echo "Jetzt bei laufendem System importieren: OMP_USER=<admin> OMP_PASSWORD=<passwort> sh deploy/subtitle-asr/import.sh"

# Personen-Netz für omp-virtual-studio (Betriebsart ohne Farbwand), 250 KB, einmal mit Internet.
.PHONY: studio-model
studio-model:
	sh deploy/virtual-studio/fetch-model.sh

# Sprachmodell für omp-dialog-clarity (Klare Sprache), 8 MB, einmal mit Internet.
.PHONY: clarity-model
clarity-model:
	sh deploy/dialog-clarity/fetch-model.sh

nodes:
	cd nodes && cargo build --workspace --bins $(foreach n,$(RELEASE_NODES),--exclude $(n))
	cd nodes && cargo build --release $(foreach n,$(RELEASE_NODES),-p $(n))
	# Go-Nodes (Video folgt Audio, Kapitel 46): reines Go, landen neben den Rust-Binaries
	mkdir -p nodes/target/release
	cd nodes/omp-vfa && go build -o ../target/release/omp-vfa .
	cd nodes/omp-vfa-vision && go build -o ../target/release/omp-vfa-vision .
	cd nodes/omp-newscut && go build -o ../target/release/omp-newscut .

# Prüft, ob dieser Rechner alles hat, was OpenMediaPlatform braucht
# (Werkzeuge, Podman, Container-Images, Ports, GStreamer/MXL für die Medien-
# Nodes) und nennt zu jedem Problem den Befehl zur Behebung. `make start`
# ruft die Kurzform selbst auf. Optionen: PREFLIGHT_ARGS="--for=start|nodes
# --quiet --strict --json".
preflight doctor:
	@./deploy/dev/preflight.sh $(PREFLIGHT_ARGS)

# ---- System-Update-Pakete (docs/entwuerfe/ENTWURF-SYSTEM-UPDATE.md) ----------------
# `make update-keygen` einmalig: erzeugt das Ed25519-Schlüsselpaar. Den
# PRIVATEN Schlüssel (UPDATE_KEY) geheim halten und nicht auf den Server
# legen; die Datei update-trusted.pub kommt auf jeden Server nach
# .run/update-trusted.pub (Vertrauensanker).
#
# `make update-bundle` baut fertige Binaries (Orchestrator mit
# Versionsstempel, Supervisor, Host-Agent, UI-Bundle, alle im Katalog
# referenzierten Node-Binaries aus nodes/target/<NODES_PROFILE>) und packt
# sie SIGNIERT nach dist/omp-update-<UPDATE_VERSION>.tar.gz — im Browser
# unter Admin → System-Update hochladen. UPDATE_VERSION muss numerisch
# aufsteigen (Default: Datum + Uhrzeit).
UPDATE_KEY ?= $(HOME)/.omp-update/update-signing.key
UPDATE_VERSION ?= $(shell date +%Y.%-m.%-d.%H%M)
NODES_PROFILE ?= release
VERSION_PKG := github.com/infantilo/openmediaplatform/orchestrator/internal/version

# In GitHub Actions gebaute Pakete holen, lokal signieren, prüfen (PUBLISH=1: als Release-Entwurf hochladen).
update-sign:
	UPDATE_KEY="$(UPDATE_KEY)" RUN="$(RUN)" PUBLISH="$(PUBLISH)" sh deploy/update/sign-ci-packages.sh

update-keygen:
	cd tools/update-bundle && go run . keygen -out $(dir $(UPDATE_KEY))

# Build-Stempel für die Node-Binaries (nodes/omp-node-sdk/build.rs, Kapitel 28) —
# als Target-Variable, gilt damit auch für die Voraussetzung `nodes`.
update-bundle: export OMP_BUILD_VERSION := $(UPDATE_VERSION)
update-bundle: export OMP_BUILD_COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null)
update-bundle: export OMP_BUILD_AT := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
update-bundle: ui nodes
	@[ -n "$(UPDATE_UNSIGNED)" ] || [ -f "$(UPDATE_KEY)" ] || (echo "Signaturschlüssel $(UPDATE_KEY) fehlt — 'make update-keygen' oder UPDATE_KEY=... setzen." >&2; exit 1)
	mkdir -p dist/update
	cd orchestrator && go build -ldflags "-X $(VERSION_PKG).Version=$(UPDATE_VERSION) -X $(VERSION_PKG).Commit=$$(git rev-parse --short HEAD) -X $(VERSION_PKG).BuiltAt=$$(date -u +%Y-%m-%dT%H:%M:%SZ)" -o ../dist/update/omp-orchestrator .
	cd supervisor && go build -o ../dist/update/omp-supervisor .
	cd host-agent && go build -ldflags "-X github.com/infantilo/openmediaplatform/host-agent/internal/version.Version=$(UPDATE_VERSION) -X github.com/infantilo/openmediaplatform/host-agent/internal/version.Commit=$$(git rev-parse --short HEAD) -X github.com/infantilo/openmediaplatform/host-agent/internal/version.BuiltAt=$$(date -u +%Y-%m-%dT%H:%M:%SZ)" -o ../dist/update/omp-host-agent .
	rm -rf dist/update/legal && cd tools/update-bundle && go run . notices -root ../.. -out ../../dist/update/legal
	cd tools/update-bundle && go run . pack -version "$(UPDATE_VERSION)" $(if $(UPDATE_UNSIGNED),-unsigned,-key "$(UPDATE_KEY)") \
		-commit "$$(git rev-parse --short HEAD)" -out ../../dist/omp-update-$(UPDATE_VERSION).tar.gz \
		-orchestrator ../../dist/update/omp-orchestrator -supervisor ../../dist/update/omp-supervisor \
		-host-agent ../../dist/update/omp-host-agent -ui-dir ../../ui/dist \
		-legal-dir ../../dist/update/legal $(if $(UPDATE_BASE),,-catalog ../../deploy/catalog.json) -nodes-dir ../../nodes/target/$(NODES_PROFILE) $(if $(UPDATE_BASE),,$(foreach h,$(HELPER_BINS),-node $(h)=../../nodes/target/release/$(h))) $(UPDATE_BUNDLE_ARGS)
	@echo "Paket: dist/omp-update-$(UPDATE_VERSION).tar.gz"
	@$(MAKE) --no-print-directory sbom UPDATE_VERSION=$(UPDATE_VERSION) SBOM_OUT=dist/omp-update-$(UPDATE_VERSION).sbom.cdx.json

# Software-Stückliste (CycloneDX 1.6 JSON, HAERTUNG-PLAN.md 98.2): Rust-Crates (aus Cargo.lock, mit Prüfsumme und Graph) und Go-Module der
# ausgelieferten Programme. Liegt als Begleitdatei neben dem Update-Paket, NICHT darin: ein zusätzliches Ziel im signierten Paket würde
# die Prüfung bereits ausgelieferter Supervisor-Versionen verwerfen ("Ziel nicht erlaubt"). Systembibliotheken: Support-Paket, system/libraries.txt.
SBOM_OUT ?= dist/omp.sbom.cdx.json
sbom:
	mkdir -p $(dir $(SBOM_OUT))
	cd tools/update-bundle && go run . sbom -root ../.. -version "$(UPDATE_VERSION)" -commit "$$(git rev-parse --short HEAD 2>/dev/null)" -out ../../$(SBOM_OUT)

# KI-Zugang (UMSETZUNG.md Kap. 119): der MCP-Server für KI-Clients und sein Prüfclient.
.PHONY: mcp
mcp:
	mkdir -p bin
	cd mcp && CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$$(git -C .. describe --tags --always 2>/dev/null || echo dev)" -o ../bin/omp-mcp . && CGO_ENABLED=0 go build -trimpath -o ../bin/mcp-check ./cmd/mcp-check

# Prüft den Node-Contract (ARCHITECTURE.md §5) gegen einen laufenden
# Node (UMSETZUNG.md C9). NODE_URL erforderlich, z. B.:
#   make contract NODE_URL=http://localhost:9320
# OMP_REGISTRY_URL optional (Default http://127.0.0.1:8010) — falls
# gebraucht, vor dem Aufruf exportieren, nicht hier setzen (sonst würde
# ein leerer Wert den Go-seitigen Fallback überschreiben).
contract:
	cd tools/contract-check && NODE_URL=$(NODE_URL) go run .

# Konformität eines laufenden Segue-Players (docs/contracts/CONTRACT-SEGUE-PLAYER.md); mit FILE=… auch das Verhalten
segue-check:
	cd tools/segue-check && NODE_URL=$(NODE_URL) FILE=$(FILE) go run .

# OMP_POSTGRES_URL wird hier explizit exportiert (Nachtrag 108,
# docs/decisions.md): die DB-Store-Tests (workflows/snapshots/hosts/…)
# verbinden sich seit Nachtrag 108 NICHT mehr implizit mit der lokalen
# Dev-Postgres, wenn die Variable fehlt — sie überspringen sich dann
# nur noch. `make test`/`check`/`check-ci` sind bewusste, vom Nutzer
# aufgerufene Vollverifikationen (anders als ein ad-hoc `go test ./...`
# für ein einzelnes Paket) und sollen die DB-Tests weiterhin real gegen
# die per `make up` gestartete Dev-Postgres laufen lassen — deshalb hier
# explizit gesetzt, nicht dem Zufall/der Shell-Umgebung überlassen.
# Multi-Host-DSN + target_session_attrs=read-write statt eines einzelnen
# Ports seit D15 (ARCHITECTURE.md §19.3, Postgres-HA via Patroni) — der
# `pgx`-Treiber verbindet sich automatisch mit dem Knoten, der gerade
# beschreibbar ist (Patronis aktueller Primary), unabhängig von Failover.
DEV_POSTGRES_URL := postgres://omp:omp@localhost:5432,localhost:5442,localhost:5452/omp?sslmode=disable&target_session_attrs=read-write

test:
	./deploy/dev/preflight_test.sh
	$(foreach m,$(GO_MODULES),cd $(m) && OMP_POSTGRES_URL="$(DEV_POSTGRES_URL)" go test ./... && cd $(CURDIR) &&) true
	cd nodes && cargo test --workspace

check:
	$(foreach m,$(GO_MODULES),cd $(m) && go vet ./... && OMP_POSTGRES_URL="$(DEV_POSTGRES_URL)" go test ./... && cd $(CURDIR) &&) true
	deno check ui/**/*.ts
	deno test --allow-read=ui ui/
	cd nodes && cargo test --workspace && cargo deny check && cargo audit

# CI-Variante von `check`: identische Go/Deno-Schritte, aber OHNE den
# Cargo-Teil (Nutzerentscheidung 2026-07-27, docs/decisions.md) —
# GitHub-Actions-Runner haben third_party/mxl nicht gevendort
# (gitignored, lokal per install-mxl.sh gebaut) und können den
# Rust-Workspace deshalb gar nicht erst manifest-auflösen (`mxl`/
# `mxl-sys` sind PATH-Dependencies von omp-mediaio, Cargo lädt deren
# Manifest workspace-weit auch dann, wenn das jeweilige Feature nicht
# aktiv ist). Rust/MXL-Code bleibt wie bisher Pflicht zur echten
# lokalen Live-Verifikation vor jedem Commit (`make check`, s. Historie
# in docs/decisions.md) — nur nicht Teil des automatisierten
# GitHub-Actions-Gates. OMP_POSTGRES_URL wird hier NICHT gesetzt: ohne die
# Variable überspringen sich die DB-Tests (lokal ein `go test` ohne DSN). Die
# CI (.github/workflows/ci.yml) startet seit 2026-10-25 einen Postgres-Dienst
# und setzt die Variable für diesen Schritt, die DB-Tests laufen dort also real.
check-ci:
	$(foreach m,$(GO_MODULES),cd $(m) && go vet ./... && go test -race ./... && cd $(CURDIR) &&) true
	deno check ui/**/*.ts
	deno test --allow-read=ui ui/

# Dev-Fallback statt systemd-Quadlets: die auf dieser Maschine verfügbare
# Podman-Version (Debian bookworm, 4.3.1) unterstützt Quadlets erst ab 4.4+
# (siehe docs/decisions.md). deploy/quadlets/*.container bleibt als
# Referenz für spätere On-Prem-Produktion (ARCHITECTURE.md §4.3) erhalten.
#
# NATS-Clustering (ARCHITECTURE.md §19.3 Punkt 7, UMSETZUNG.md D14):
# drei Knoten statt einem — ein Einzelknoten überlebt seinen eigenen
# Ausfall nicht, egal wie viele Clients verbunden sind. --network=host
# statt eines eigenen Podman-Netzwerks (wie schon bei `proxy-up`/Caddy):
# rootless Podmans Default-Bridge bietet keine zuverlässige Container-
# Namensauflösung für die --routes-Adressen zwischen den drei Knoten;
# mit Host-Networking erreicht jeder Knoten die anderen zwei einfach
# über 127.0.0.1:<eigener Port>, drei disjunkte Portsätze statt
# Container-DNS. Client-Ports 4222/4223/4224 (orchestrator/internal/
# config.go defaultNatsURL und host-agent/main.go defaultNatsURL
# erwarten exakt diese drei) — ein einzelner NATS-Client braucht dafür
# KEINEN Code-Unterschied zum früheren Ein-Knoten-Setup: `nats.Connect`/
# `async-nats` bekommen einfach eine kommagetrennte Drei-Adressen-Liste
# statt einer einzelnen und failen bei Verbindungsverlust selbst auf
# einen der beiden anderen Knoten um.
up:
	@if podman container exists omp-nats-1; then \
		podman start omp-nats-1; \
	else \
		podman run -d --name omp-nats-1 --restart=always --network=host \
			$(call img,$(NATS_IMAGE)) -js --server_name omp-nats-1 -p 4222 -m 8222 \
			--cluster_name OMP --cluster nats://127.0.0.1:6222 \
			--routes nats://127.0.0.1:6223,nats://127.0.0.1:6224; \
	fi
	@if podman container exists omp-nats-2; then \
		podman start omp-nats-2; \
	else \
		podman run -d --name omp-nats-2 --restart=always --network=host \
			$(call img,$(NATS_IMAGE)) -js --server_name omp-nats-2 -p 4223 -m 8223 \
			--cluster_name OMP --cluster nats://127.0.0.1:6223 \
			--routes nats://127.0.0.1:6222,nats://127.0.0.1:6224; \
	fi
	@if podman container exists omp-nats-3; then \
		podman start omp-nats-3; \
	else \
		podman run -d --name omp-nats-3 --restart=always --network=host \
			$(call img,$(NATS_IMAGE)) -js --server_name omp-nats-3 -p 4224 -m 8224 \
			--cluster_name OMP --cluster nats://127.0.0.1:6224 \
			--routes nats://127.0.0.1:6222,nats://127.0.0.1:6223; \
	fi
	@if podman container exists omp-nmos-registry; then \
		podman start omp-nmos-registry; \
	else \
		podman run -d --name omp-nmos-registry --restart=always \
			-p 8010:8010 -p 8011:8011 \
			-v $(CURDIR)/deploy/nmos/registry.json:/home/registry.json:ro,Z \
			-e RUN_NODE=FALSE \
			$(call img,$(NMOS_REGISTRY_IMAGE)); \
	fi
	@$(MAKE) postgres-up

# Postgres-HA (ARCHITECTURE.md §19.3, UMSETZUNG.md D15) — ersetzt den
# bisherigen Einzelknoten-omp-postgres-Container: etcd-Dreiknoten-Cluster
# (Zeitwerte für eine VM mit langsamen Platten-Syncs: Heartbeat 500 ms / Wahl-Timeout 5 s statt 100 ms / 1 s — sonst meldet der Leader
# „Heartbeat zu spät, Platte zu langsam“ und es kommt zu unnötigen Wahlen; Daten in benannten Volumes statt in der Container-Schicht; stündliche Verdichtung, sonst wächst die Versionshistorie unbegrenzt)
# (Patronis DCS/Failover-Koordinator, gleiche Rolle wie Raft bei D12, aber
# ein eigenständiges, für genau diesen Zweck gebautes Tool statt
# Marke-Eigenbau) + Patroni-verwaltetes Postgres (1 Primary + 2 Replikate,
# Streaming-Replikation, automatische Promotion bei Primary-Ausfall).
# Eigenes Target statt Teil von `up` direkt, weil der Erstlauf eine
# Reihenfolge braucht (s. u.), die eine einzelne flache `up`-Befehlsliste
# nicht sauber ausdrücken kann.
#
# Bootstrap-Reihenfolge nur beim ALLERERSTEN Start nötig (kein Container
# existiert noch): Knoten 1 muss `initdb` abgeschlossen und sich selbst
# als Primary in etcd eingetragen haben, BEVOR Knoten 2/3 starten — alle
# drei gleichzeitig zu starten lässt sie alle unendlich auf "waiting for
# leader to bootstrap" hängen (live gefunden, 2026-08-18, s.
# docs/decisions.md D15: jeder Knoten sieht in der Race-Situation bereits
# Mitgliedseinträge der anderen in etcd, aber keinen erfolgreich
# gesetzten Initialize-Schlüssel, und hält sich deshalb selbst für nicht
# bootstrap-berechtigt). Bei einem Neustart bereits bestehender Container
# (Normalfall nach dem ersten `make up`) entfällt das: jeder Knoten kennt
# seine Rolle bereits aus eigenem Datenverzeichnis + etcd, `podman start`
# in beliebiger Reihenfolge reicht.
# Dev-Cluster auf einem Rechner: lange Platten-/Speicherhänger (etcd fdatasync bis 15 s gemessen) sollen Postgres nicht
# ausfallen lassen. Bedingung: loop_wait + 2 * retry_timeout <= ttl. Preis: ein echter Leader-Ausfall fällt erst nach bis zu
# 120 s auf. Gleiche Werte in deploy/patroni/bootstrap.yml.
PATRONI_TIMEOUTS := -s ttl=120 -s loop_wait=10 -s retry_timeout=40 -s failsafe_mode=true

postgres-up:
	@podman image exists localhost/omp-patroni:latest || \
		podman build -t localhost/omp-patroni:latest -f deploy/patroni/Dockerfile deploy/patroni
	@for n in 1 2 3; do \
		case $$n in \
			1) PEER=2380; CLI=2379 ;; \
			2) PEER=2390; CLI=2389 ;; \
			3) PEER=2400; CLI=2399 ;; \
		esac; \
		if podman container exists omp-etcd-$$n; then \
			podman start omp-etcd-$$n; \
		else \
			podman run -d --name omp-etcd-$$n --restart=always --network=host \
				-v omp-etcd-$$n-data:/etcd-data \
				$(call img,$(ETCD_IMAGE)) etcd \
				--name etcd-$$n --data-dir /etcd-data \
				--heartbeat-interval=1000 --election-timeout=15000 \
				--auto-compaction-mode=periodic --auto-compaction-retention=1h \
				--initial-advertise-peer-urls http://127.0.0.1:$$PEER --listen-peer-urls http://127.0.0.1:$$PEER \
				--listen-client-urls http://127.0.0.1:$$CLI --advertise-client-urls http://127.0.0.1:$$CLI \
				--initial-cluster-token omp-etcd-cluster \
				--initial-cluster etcd-1=http://127.0.0.1:2380,etcd-2=http://127.0.0.1:2390,etcd-3=http://127.0.0.1:2400 \
				--initial-cluster-state new; \
		fi; \
	done
	@FRESH=false; \
	podman container exists omp-patroni-1 || FRESH=true; \
	if podman container exists omp-patroni-1; then \
		podman start omp-patroni-1; \
	else \
		podman run -d --name omp-patroni-1 --restart=always --network=host \
			-e PATRONI_NAME=omp-patroni-1 -e PATRONI_SCOPE=omp-postgres \
			-e PATRONI_ETCD3_HOSTS=127.0.0.1:2379,127.0.0.1:2389,127.0.0.1:2399 \
			-e PATRONI_RESTAPI_LISTEN=127.0.0.1:8008 -e PATRONI_RESTAPI_CONNECT_ADDRESS=127.0.0.1:8008 \
			-e PATRONI_POSTGRESQL_LISTEN=127.0.0.1:5432 -e PATRONI_POSTGRESQL_CONNECT_ADDRESS=127.0.0.1:5432 \
			-e PATRONI_POSTGRESQL_DATA_DIR=/home/postgres/pgdata \
			-e PATRONI_SUPERUSER_USERNAME=postgres -e PATRONI_SUPERUSER_PASSWORD=omp-superuser-dev \
			-e PATRONI_REPLICATION_USERNAME=replicator -e PATRONI_REPLICATION_PASSWORD=omp-replicator-dev \
			localhost/omp-patroni:latest; \
	fi; \
	if [ "$$FRESH" = "true" ]; then \
		echo "Warte auf Erst-Bootstrap von omp-patroni-1 (initdb)..."; \
		for i in $$(seq 1 30); do \
			ROLE=$$(curl -s http://127.0.0.1:8008/patroni 2>/dev/null | grep -o '"role": *"[^"]*"' | cut -d'"' -f4); \
			[ "$$ROLE" = "primary" ] && break; \
			sleep 2; \
		done; \
	fi
	@for n in 2 3; do \
		if podman container exists omp-patroni-$$n; then \
			podman start omp-patroni-$$n; \
		else \
			case $$n in 2) PGPORT=5442; RESTPORT=8018 ;; 3) PGPORT=5452; RESTPORT=8028 ;; esac; \
			podman run -d --name omp-patroni-$$n --restart=always --network=host \
				-e PATRONI_NAME=omp-patroni-$$n -e PATRONI_SCOPE=omp-postgres \
				-e PATRONI_ETCD3_HOSTS=127.0.0.1:2379,127.0.0.1:2389,127.0.0.1:2399 \
				-e PATRONI_RESTAPI_LISTEN=127.0.0.1:$$RESTPORT -e PATRONI_RESTAPI_CONNECT_ADDRESS=127.0.0.1:$$RESTPORT \
				-e PATRONI_POSTGRESQL_LISTEN=127.0.0.1:$$PGPORT -e PATRONI_POSTGRESQL_CONNECT_ADDRESS=127.0.0.1:$$PGPORT \
				-e PATRONI_POSTGRESQL_DATA_DIR=/home/postgres/pgdata \
				-e PATRONI_SUPERUSER_USERNAME=postgres -e PATRONI_SUPERUSER_PASSWORD=omp-superuser-dev \
				-e PATRONI_REPLICATION_USERNAME=replicator -e PATRONI_REPLICATION_PASSWORD=omp-replicator-dev \
				localhost/omp-patroni:latest; \
		fi; \
	done
	@# bootstrap.yml gilt nur beim ersten Anlegen; bestehende Cluster bekommen die Zeitlimits hier.
	@for i in $$(seq 1 30); do \
		podman exec omp-patroni-1 patronictl edit-config --force $(PATRONI_TIMEOUTS) >/dev/null 2>&1 && exit 0; \
		sleep 2; \
	done; \
	echo "Warnung: Patroni-Zeitlimits nicht gesetzt (patronictl edit-config)"

down:
	-podman stop omp-nats-1 omp-nats-2 omp-nats-3
	-podman rm omp-nats-1 omp-nats-2 omp-nats-3
	-podman stop omp-nmos-registry
	-podman rm omp-nmos-registry
	-podman stop omp-patroni-1 omp-patroni-2 omp-patroni-3
	-podman rm omp-patroni-1 omp-patroni-2 omp-patroni-3
	-podman stop omp-etcd-1 omp-etcd-2 omp-etcd-3
	-podman rm omp-etcd-1 omp-etcd-2 omp-etcd-3

# Einfacher Einstiegspunkt für die ganze Dev-Umgebung (docs/HANDBUCH.md):
# NATS + NMOS-Registry (make up) + UI-Bundle + Orchestrator-Binary bauen,
# Orchestrator im Hintergrund starten, auf /healthz warten.
start:
	@./deploy/dev/start-omp.sh

# Stream Deck per WebHID (Kapitel 40): udev-Regel auf dem Rechner, an dem das Gerät steckt (sudo).
# `make streamdeck-udev ARGS=--dry-run` zeigt nur an; `ARGS=--remove` entfernt die Regel.
streamdeck-udev:
	@./deploy/dev/streamdeck-udev.sh $(ARGS)

# Simulierte Multi-Host-Konfiguration (Nutzerfrage 2026-08-14, "wie
# starte ich das nächste Mal in der aktuellen Multi-Host-Konfiguration"):
# zwei omp-host-agent-Prozesse ("Regie-Host-A"/"Regie-Host-B") auf
# derselben Maschine, docs/HANDBUCH.md §2.2. Bewusst NICHT Teil von
# `make start` (Opt-in, wie der Supervisor kein eigenes `make`-Target
# für den Start braucht — hier trotzdem eins, weil zwei Prozesse statt
# einem gestartet werden). `make stop ARGS=--all` stoppt sie wieder mit.
hosts:
	@./deploy/dev/start-hosts.sh

# Stoppt nur den Orchestrator-Prozess (Container laufen weiter, schnelles
# Neustarten). `make stop ARGS=--all` stoppt zusätzlich Supervisor,
# simulierte Host-Agents (falls per `make hosts` gestartet) und
# NATS/Registry/Postgres.
stop:
	@./deploy/dev/stop-omp.sh $(ARGS)

status:
	@if [ -f .run/orchestrator.pid ] && kill -0 "$$(cat .run/orchestrator.pid)" 2>/dev/null; then \
		echo "Orchestrator: läuft (PID $$(cat .run/orchestrator.pid)), http://localhost:8000"; \
	else \
		echo "Orchestrator: nicht gestartet (make start)"; \
	fi
	@for n in 1 2 3; do \
		[ "$$(podman inspect -f '{{.State.Running}}' omp-nats-$$n 2>/dev/null)" = true ] && echo "NATS-Knoten $$n: läuft" || echo "NATS-Knoten $$n: gestoppt"; \
	done
	@[ "$$(podman inspect -f '{{.State.Running}}' omp-nmos-registry 2>/dev/null)" = true ] && echo "NMOS-Registry: läuft" || echo "NMOS-Registry: gestoppt"
	@for n in 1 2 3; do \
		[ "$$(podman inspect -f '{{.State.Running}}' omp-etcd-$$n 2>/dev/null)" = true ] && echo "etcd-Knoten $$n: läuft" || echo "etcd-Knoten $$n: gestoppt"; \
	done
	@for n in 1 2 3; do \
		if [ "$$(podman inspect -f '{{.State.Running}}' omp-patroni-$$n 2>/dev/null)" = true ]; then \
			case $$n in 1) PORT=8008 ;; 2) PORT=8018 ;; 3) PORT=8028 ;; esac; \
			ROLE=$$(curl -s http://127.0.0.1:$$PORT/patroni 2>/dev/null | grep -o '"role": *"[^"]*"' | cut -d'"' -f4); \
			echo "Postgres-Knoten $$n: läuft (Rolle: $${ROLE:-unbekannt})"; \
		else \
			echo "Postgres-Knoten $$n: gestoppt"; \
		fi; \
	done
	@[ "$$(podman inspect -f '{{.State.Running}}' omp-step-ca 2>/dev/null)" = true ] && echo "step-ca: läuft" || echo "step-ca: gestoppt (optional, siehe 'make mtls-up')"
	@[ "$$(podman inspect -f '{{.State.Running}}' omp-caddy 2>/dev/null)" = true ] && echo "Caddy-Reverse-Proxy: läuft, https://localhost:8443" || echo "Caddy-Reverse-Proxy: gestoppt (optional, siehe 'make proxy-up')"
	@[ "$$(podman inspect -f '{{.State.Running}}' omp-s3 2>/dev/null)" = true ] && echo "S3 (SeaweedFS): running, http://localhost:9000" || echo "S3 (SeaweedFS): stopped (optional, see 'make s3-up')"
	@if [ -f .run/supervisor.pid ] && kill -0 "$$(cat .run/supervisor.pid)" 2>/dev/null; then \
		echo "Supervisor (Backup/Restore): läuft (PID $$(cat .run/supervisor.pid))"; \
	else \
		echo "Supervisor (Backup/Restore): nicht gestartet"; \
	fi
	@if [ -f .run/host1/pid ] && kill -0 "$$(cat .run/host1/pid)" 2>/dev/null; then \
		echo "Host-Agent Regie-Host-A: läuft (PID $$(cat .run/host1/pid))"; \
	else \
		echo "Host-Agent Regie-Host-A: nicht gestartet (optional, siehe 'make hosts')"; \
	fi
	@if [ -f .run/host2/pid ] && kill -0 "$$(cat .run/host2/pid)" 2>/dev/null; then \
		echo "Host-Agent Regie-Host-B: läuft (PID $$(cat .run/host2/pid))"; \
	else \
		echo "Host-Agent Regie-Host-B: nicht gestartet (optional, siehe 'make hosts')"; \
	fi

# Backup/Restore (S9, docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) —
# .backups/omp-<timestamp>.sql.gz, Rotation N=14. `make restore
# ARGS=.backups/omp-<timestamp>.sql.gz` (verlangt gestoppten
# Orchestrator + interaktive Bestätigung, s. restore-omp.sh).
backup:
	@./deploy/dev/backup-omp.sh

restore:
	@./deploy/dev/restore-omp.sh $(ARGS)

# step-ca (UMSETZUNG.md D3, ARCHITECTURE.md §4.6) — bewusst NICHT Teil von
# `make up`: mTLS ist opt-in (OMP_MTLS_ENABLED, s. orchestrator/internal/
# config.go), der normale Dev-Workflow ohne mTLS soll unverändert ohne
# CA-Container auskommen. `.run/step-ca` persistiert die CA über
# Neustarts hinweg (wie bei Postgres/D1: ephemer über `make mtls-down`,
# das ist für Dev ausreichend, s. docs/decisions.md D3).
mtls-up:
	@mkdir -p .run/step-ca
	@[ -f .run/step-ca/password.txt ] || openssl rand -base64 32 > .run/step-ca/password.txt
	@if podman container exists omp-step-ca; then \
		podman start omp-step-ca; \
	else \
		podman run -d --name omp-step-ca --restart=always \
			--userns=keep-id \
			-p 9000:9000 \
			-v $(CURDIR)/.run/step-ca:/home/step:Z \
			-e DOCKER_STEPCA_INIT_NAME="OpenMediaPlatform Dev CA" \
			-e DOCKER_STEPCA_INIT_DNS_NAMES="localhost,127.0.0.1" \
			-e DOCKER_STEPCA_INIT_PROVISIONER_NAME="omp-dev" \
			-e DOCKER_STEPCA_INIT_PASSWORD_FILE=/home/step/password.txt \
			$(call img,$(STEP_CA_IMAGE)); \
	fi
	@echo "Warte auf step-ca-Initialisierung..."
	@for i in $$(seq 1 20); do \
		[ -f .run/step-ca/certs/root_ca.crt ] && break; \
		sleep 1; \
	done
	@[ -f .run/step-ca/certs/root_ca.crt ] || (echo "step-ca nicht rechtzeitig initialisiert, 'podman logs omp-step-ca' prüfen" >&2; exit 1)
	@echo "step-ca bereit: https://localhost:9000, Root-CA .run/step-ca/certs/root_ca.crt"

mtls-down:
	-podman stop omp-step-ca
	-podman rm omp-step-ca

# Stellt Dev-Zertifikate für Orchestrator + Mock-Node + NMOS-Registry aus
# (braucht 'make mtls-up' zuerst). Danach: OMP_MTLS_ENABLED=true beim
# Start beider Prozesse setzen (deploy/dev/mtls-issue-cert.sh dokumentiert
# die Pfade); für die Registry-TLS-Strecke (BCP-003-01, UMSETZUNG.md D16)
# zusätzlich 'make nmos-registry-tls-up' + OMP_REGISTRY_TLS_ENABLED=true
# + OMP_REGISTRY_URL=https://localhost:8010 beim Orchestrator.
mtls-issue-certs:
	@./deploy/dev/mtls-issue-cert.sh orchestrator .run/mtls/orchestrator.crt .run/mtls/orchestrator.key
	@./deploy/dev/mtls-issue-cert.sh mock-node .run/mtls/mock-node.crt .run/mtls/mock-node.key localhost 127.0.0.1
	@./deploy/dev/mtls-issue-cert.sh nmos-registry .run/mtls/nmos-registry.crt .run/mtls/nmos-registry.key localhost 127.0.0.1
	@./deploy/dev/mtls-issue-cert.sh nats-server .run/mtls/nats-server.crt .run/mtls/nats-server.key localhost 127.0.0.1
	@./deploy/dev/mtls-issue-cert.sh nats-client .run/mtls/nats-client.crt .run/mtls/nats-client.key

# NMOS-Registry mit BCP-003-01-Transport-TLS statt Klartext (UMSETZUNG.md
# D16) — bewusst NICHT Teil von `make up`, gleiches Opt-in-Muster wie
# mtls-up: der normale Dev-Workflow (Klartext-Registry, s. `up`-Target)
# bleibt unverändert. Braucht 'make mtls-up' + 'make mtls-issue-certs'
# zuerst (liefert .run/mtls/nmos-registry.{crt,key} + root_ca.crt). Ersetzt
# den laufenden omp-nmos-registry-Container durch dieselbe Registry mit
# deploy/nmos/registry-tls.json (server_secure/ca_certificate_file/
# server_certificates, s. dort) statt registry.json — derselbe Container-
# Name, damit Orchestrator/Nodes unverändert "die NMOS-Registry" sehen,
# nur über https:// statt http:// erreichbar.
nmos-registry-tls-up:
	@[ -f .run/mtls/nmos-registry.crt ] || (echo "Registry-Zertifikat fehlt — zuerst 'make mtls-up' und 'make mtls-issue-certs' ausführen." >&2; exit 1)
	-podman stop omp-nmos-registry
	-podman rm omp-nmos-registry
	podman run -d --name omp-nmos-registry --restart=always \
		-p 8010:8010 -p 8011:8011 \
		-v $(CURDIR)/deploy/nmos/registry-tls.json:/home/registry.json:ro,Z \
		-v $(CURDIR)/.run/mtls:/home/certs:ro,z \
		-e RUN_NODE=FALSE \
		$(call img,$(NMOS_REGISTRY_IMAGE))
	@echo "NMOS-Registry jetzt per BCP-003-01-TLS erreichbar: https://localhost:8010 (Root-CA: .run/mtls/root_ca.crt)"

# Zurück zur Klartext-Registry (registry.json) — gleicher Container-Name,
# einfach per 'make up' erneut mit der alten Konfiguration gestartet.
nmos-registry-tls-down:
	-podman stop omp-nmos-registry
	-podman rm omp-nmos-registry
	@echo "Klartext-Registry wieder mit 'make up' starten."

# NATS mit Client-TLS (mTLS, ARCHITECTURE.md §20.4 Restlücke "NATS-
# Verschlüsselung") statt Klartext — gleiches Opt-in-Muster wie
# nmos-registry-tls-up: der normale Dev-Workflow ('make up', Klartext)
# bleibt unverändert. Braucht 'make mtls-up' + 'make mtls-issue-certs'
# zuerst (liefert .run/mtls/nats-{server,client}.{crt,key} +
# root_ca.crt). Nur der CLIENT-Port (4222/4223/4224) bekommt TLS —
# `--tls`/`--tlsverify` ohne zusätzliche `cluster: {tls: ...}`-Config
# lässt die Drei-Knoten-Cluster-Routen (6222-6224, `--cluster`/
# `--routes`) unverändert Klartext; Cluster-Route-TLS ist eine eigene,
# hier bewusst nicht mitgelöste Entscheidung (die drei Knoten laufen
# ohnehin alle auf demselben Host über 127.0.0.1, kein Netzwerk-Hop).
# `--tlsverify` verlangt zusätzlich ein gültiges Client-Zertifikat (also
# echtes mTLS, nicht nur Server-TLS) — Orchestrator/host-agent/jede
# Rust-Node-Instanz nutzen dafür EIN gemeinsames `nats-client`-
# Zertifikat (Scope-Vereinfachung: eine geteilte Fleet-Identität statt
# echter Pro-Instanz-Zertifikate, s. ARCHITECTURE.md §20.4).
nats-tls-up:
	@[ -f .run/mtls/nats-server.crt ] || (echo "NATS-Zertifikat fehlt — zuerst 'make mtls-up' und 'make mtls-issue-certs' ausführen." >&2; exit 1)
	-podman stop omp-nats-1 omp-nats-2 omp-nats-3
	-podman rm omp-nats-1 omp-nats-2 omp-nats-3
	podman run -d --name omp-nats-1 --restart=always --network=host \
		-v $(CURDIR)/.run/mtls:/certs:ro,z \
		$(call img,$(NATS_IMAGE)) -js --server_name omp-nats-1 -p 4222 -m 8222 \
		--cluster_name OMP --cluster nats://127.0.0.1:6222 \
		--routes nats://127.0.0.1:6223,nats://127.0.0.1:6224 \
		--tls --tlscert=/certs/nats-server.crt --tlskey=/certs/nats-server.key --tlscacert=/certs/root_ca.crt --tlsverify
	podman run -d --name omp-nats-2 --restart=always --network=host \
		-v $(CURDIR)/.run/mtls:/certs:ro,z \
		$(call img,$(NATS_IMAGE)) -js --server_name omp-nats-2 -p 4223 -m 8223 \
		--cluster_name OMP --cluster nats://127.0.0.1:6223 \
		--routes nats://127.0.0.1:6222,nats://127.0.0.1:6224 \
		--tls --tlscert=/certs/nats-server.crt --tlskey=/certs/nats-server.key --tlscacert=/certs/root_ca.crt --tlsverify
	podman run -d --name omp-nats-3 --restart=always --network=host \
		-v $(CURDIR)/.run/mtls:/certs:ro,z \
		$(call img,$(NATS_IMAGE)) -js --server_name omp-nats-3 -p 4224 -m 8224 \
		--cluster_name OMP --cluster nats://127.0.0.1:6224 \
		--routes nats://127.0.0.1:6222,nats://127.0.0.1:6223 \
		--tls --tlscert=/certs/nats-server.crt --tlskey=/certs/nats-server.key --tlscacert=/certs/root_ca.crt --tlsverify
	@echo "NATS jetzt per mTLS erreichbar (4222-4224). Orchestrator/host-agent/Nodes brauchen OMP_NATS_TLS_ENABLED=true + _CERT_FILE/_KEY_FILE/_CA_FILE (s. ARCHITECTURE.md §20.4)."

# Zurück zu Klartext-NATS — gleiche Container-Namen, per 'make up'
# erneut ohne TLS-Flags gestartet.
nats-tls-down:
	-podman stop omp-nats-1 omp-nats-2 omp-nats-3
	-podman rm omp-nats-1 omp-nats-2 omp-nats-3
	@echo "Klartext-NATS wieder mit 'make up' starten."

# Caddy-Reverse-Proxy mit TLS-Terminierung (S7, docs/REVIEW-2026-07-17-
# SKALIERUNG-24-7.md) — bewusst NICHT Teil von `make up`: Remote-Zugriff
# ist opt-in, der normale lokale Dev-Workflow (Bearer-Token übers
# Klartext-http://localhost:8000) bleibt unverändert. `--network=host`
# statt einer Podman-Bridge, damit der Container 127.0.0.1:8000 (den
# bare-Prozess-Orchestrator auf dem Host, kein eigener Container)
# direkt erreicht, ohne einen Host-Gateway-Alias zu brauchen — für den
# reinen Dev-Anwendungsfall ausreichend. `.run/caddy` persistiert
# Caddys lokale CA über Neustarts hinweg (gleiches Muster wie
# `.run/step-ca` bei mtls-up), sonst müsste der Browser das
# selbstsignierte Zertifikat bei jedem `make proxy-up` neu akzeptieren.
proxy-up:
	@mkdir -p .run/caddy
	@if podman container exists omp-caddy; then \
		podman start omp-caddy; \
	else \
		podman run -d --name omp-caddy --restart=always \
			--network=host \
			-e OMP_PUBLIC_HOST=$${OMP_PUBLIC_HOST:-localhost} \
			-v $(CURDIR)/deploy/dev/Caddyfile:/etc/caddy/Caddyfile:ro,Z \
			-v $(CURDIR)/deploy/dev/webrtc-static:/srv/webrtc-static:ro,Z \
			-v $(CURDIR)/.run/caddy:/data:Z \
			$(call img,$(CADDY_IMAGE)); \
	fi
	@echo "Reverse-Proxy bereit: https://localhost:8443 (selbstsigniertes Caddy-Zertifikat, s. docs/HANDBUCH.md)"
	@echo "Handy Kamera+Monitor kombiniert (omp-webrtc-gateway, Nachtrag 246): https://$${OMP_PUBLIC_HOST:-localhost}:9441"

proxy-down:
	-podman stop omp-caddy
	-podman rm omp-caddy

# S3-Objektspeicher für Storage-Uploads (Kapitel 21 B5): SeaweedFS (Apache-2.0)
# mit S3-Gateway, ersetzt MinIO — MinIO verteilt keine Community-Images mehr
# (docs/decisions.md, 2026-10-23). Der Orchestrator spricht nur die generische
# S3-API (Bucket anlegen, Presigned PUT/GET, Löschen); die Zugangsdaten stehen
# in deploy/s3/seaweedfs-s3.json und passen zu den OMP_MINIO_*-Defaults
# (Endpoint 127.0.0.1:9000). Opt-in wie mtls-up/proxy-up, NICHT Teil von `up`.
# `.run/s3-data` persistiert Objekte über Neustarts. Port 9000 = S3-API.
s3-up:
	@mkdir -p .run/s3-data
	@if podman container exists omp-s3; then \
		podman start omp-s3; \
	else \
		podman run -d --name omp-s3 --restart=always --network=host --userns=keep-id \
			-v $(CURDIR)/.run/s3-data:/data:Z \
			-v $(CURDIR)/deploy/s3/seaweedfs-s3.json:/etc/seaweedfs/s3.json:ro,Z \
			$(call img,$(SEAWEEDFS_IMAGE)) server -dir=/data -ip=127.0.0.1 \
			-master.volumeSizeLimitMB=256 -s3 -s3.port=9000 -s3.config=/etc/seaweedfs/s3.json; \
	fi
	@echo "S3 ready: API http://127.0.0.1:9000 (SeaweedFS)"
	@echo "Dev credentials (DEV ONLY): omp-minio-dev / omp-minio-dev-pass"

s3-down:
	-podman stop omp-s3
	-podman rm omp-s3

# Alte Namen (bis MinIO ersetzt wurde) bleiben als Alias erhalten.
minio-up: s3-up
minio-down: s3-down

# S8 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md) — startet den Stack
# (falls nicht bereits gestartet) + 2 Test-Nodes, sammelt /metrics alle
# 60s über 1h in eine CSV (.run/soak/). `make soak ARGS="1800 30"` für
# abweichende Dauer/Intervall (Sekunden). Strg+C bricht früher ab, die
# CSV bis dahin bleibt gültig.
soak:
	@./deploy/dev/soak-omp.sh $(ARGS)

# Ausfallprobe für den Orchestrator-Cluster (Kap. 150): eigene Ports, Verzeichnisse und Container, die Entwicklungsumgebung
# bleibt unberührt. ARGS z. B. "--only maintenance". Protokolle: .run/cluster-drill/logs
cluster-drill:
	@python3 tools/cluster-drill/drill.py $(ARGS)

# Läuft die letzte Version (Tag v*) noch gegen das Schema dieses Stands? (Kap. 153; Voraussetzung für „rollierend sicher“)
compat-check:
	@python3 tools/cluster-drill/compat.py $(ARGS)

# Gibt Plattenplatz frei: Cargo-Inkrementalstände (reine Build-Caches,
# regenerierbar; meist der größte Posten) und ungetaggte Podman-Images.
# Berührt weder Container, Volumes noch getaggte Images. Der nächste
# Build ist einmalig etwas langsamer. Tieferes Aufräumen: `cargo clean`.
clean-cache:
	@df -h / | tail -1
	rm -rf nodes/target/debug/incremental nodes/target/release/incremental
	-podman image prune -f
	@df -h / | tail -1

ci: check
