#!/usr/bin/env bash
# Startet die komplette Dev-Umgebung: NATS + NMOS-Registry (Podman, make up),
# baut die UI und den Orchestrator, startet ihn als Hintergrundprozess und
# wartet auf /healthz. Gegenstück: stop-omp.sh (bzw. `make stop`).
#
# Node-Contract-Nodes (Mock, omp-source/-viewer/-switcher, ...) werden
# bewusst NICHT hier gestartet — das übernimmt der Instanz-Launcher aus der
# GUI (UMSETZUNG.md C8), sobald der Orchestrator läuft.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
RUN_DIR="$ROOT_DIR/.run"
PID_FILE="$RUN_DIR/orchestrator.pid"
LOG_FILE="$RUN_DIR/orchestrator.log"
BIN="$ROOT_DIR/bin/omp-orchestrator"
# Offline-Paket (deploy/offline/install-offline.sh) legt diese Marke an: fertig gebaute Binaries, kein Go/Deno/Rust
# auf diesem Rechner — nie aus dem Quellcode bauen (der Preflight läuft trotzdem).
PREBUILT=0; [ -f "$ROOT_DIR/.offline-install" ] && PREBUILT=1

mkdir -p "$RUN_DIR" "$ROOT_DIR/bin"

# Preflight: prüft vor dem Start, ob Werkzeuge, Podman, Images, Ports und
# Rechte passen — und nennt bei Problemen Ursache + Abhilfe, statt erst nach
# Minuten mit einer kryptischen Meldung abzubrechen. Nur Fehler brechen ab
# (Warnungen werden angezeigt). Übersprungen bei OMP_SKIP_PREFLIGHT=1 und
# beim System-Update (OMP_SKIP_BUILD=1, dort ist alles bereits geprüft).
if [ "${OMP_SKIP_PREFLIGHT:-}" != "1" ] && [ "${OMP_SKIP_BUILD:-}" != "1" ]; then
  if ! "$ROOT_DIR/deploy/dev/preflight.sh" --for=start --quiet; then
    echo "" >&2
    echo "Start aborted. Fix the issues above and run 'make start' again — or skip the check with OMP_SKIP_PREFLIGHT=1 make start." >&2
    exit 1
  fi
fi

# mxl.env (LD_LIBRARY_PATH für libmxl.so, MXL_INFO_BIN, ...) muss VOR dem
# Orchestrator-Start gesourct sein — jeder von ihm gestartete Node-Prozess
# erbt sein Environment (internal/launcher/launcher.go buildEnv nutzt
# os.Environ() als Basis). Bisher musste das jede/r Bedienende von Hand vor
# `make start` in derselben Shell tun (dokumentierter Stolperstein, mehrfach
# vergessen, zuletzt 2026-07-27: alle MXL-Nodes crash-loopten mit
# "libmxl.so: cannot open shared object file") — hier automatisch nachholen,
# damit `make start` allein immer reicht. Kein Fehler, falls die Datei fehlt
# (z. B. MXL noch nicht gebaut) — dann bleibt das bisherige Verhalten
# unverändert (Nodes ohne MXL-Bedarf funktionieren weiterhin).
# Eigene Betriebsvariablen (NATS-TLS, Metrics-Token, Passphrase-Datei …, s. docs/betrieb/ABSICHERN.md). Steht in .gitignore.
OMP_ENV_FILE="$ROOT_DIR/deploy/dev/omp.env"
if [ -f "$OMP_ENV_FILE" ]; then
  set -a
  # shellcheck disable=SC1090
  source "$OMP_ENV_FILE"
  set +a
fi

MXL_ENV_FILE="$ROOT_DIR/deploy/dev/mxl.env"
if [ -f "$MXL_ENV_FILE" ]; then
  # shellcheck disable=SC1090
  source "$MXL_ENV_FILE"
fi
# mxl.env enthält absolute Pfade des Rechners, auf dem MXL gebaut wurde (z. B. Build-Rechner → verschobener/kopierter
# Baum, Offline-Paket): dann findet kein Node libmxl.so. Die Bibliothek dieses Baums deshalb immer vorn anhängen.
for d in "$ROOT_DIR"/third_party/mxl/build/*/lib; do
  [ -f "$d/libmxl.so" ] || continue
  export LD_LIBRARY_PATH="$d:$d/fabrics/ofi${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
  break
done

# VA-API-Elemente des GStreamer-va-Plugins werden beim Verdrahten automatisch gewählt; der VA-Treiber der VM
# (virtio_gpu_drv_video.so) stürzt darin ab (Segfault im Thread videotestsrc0, Player/Mischer sterben). Die Nodes
# rechnen auf der CPU — deshalb diese Elemente nie automatisch wählen (Rang 0; ausdrücklich angefordert bleiben sie nutzbar).
export GST_PLUGIN_FEATURE_RANK="${GST_PLUGIN_FEATURE_RANK:+$GST_PLUGIN_FEATURE_RANK,}vapostproc:0,vacompositor:0,vadeinterlace:0"

# OMP_STORAGE_SECRET_KEY (Kapitel 21, Nutzerauftrag 2026-09-24: super-
# admin-verwaltete Storage-Backends, Nachtrag 286) — verschlüsselt die
# S3/MinIO-Zugangsdaten der Backends in Postgres, muss deshalb bei
# JEDEM Start identisch sein (ein neu generierter Schlüssel macht
# vorhandene Backend-Secrets unentschlüsselbar). Gleiches Muster wie
# mxl.env oben: einmalig automatisch erzeugt (falls noch nicht
# vorhanden) statt eines manuellen Schritts, den man vergisst — anders
# als mxl.env aber ein echtes Geheimnis, deshalb NICHT von
# install-mxl.sh-artigem Tooling, sondern hier direkt per `openssl rand`,
# und in .gitignore (s. dort) statt versehentlich committet zu werden.
STORAGE_SECRET_FILE="$ROOT_DIR/deploy/dev/storage-secret.env"
if [ ! -f "$STORAGE_SECRET_FILE" ]; then
  echo "==> Erzeuge OMP_STORAGE_SECRET_KEY (einmalig, für Storage-Backends)"
  {
    echo "# Auto-generiert von start-omp.sh — NICHT committen (s. .gitignore)."
    echo "# Verschlüsselt die Zugangsdaten der Storage-Backends in Postgres."
    echo "# Ändern/Löschen macht bestehende Backend-Secrets unentschlüsselbar —"
    echo "# vorher in Administration > Storage prüfen, ob welche existieren."
    echo "export OMP_STORAGE_SECRET_KEY=\"$(openssl rand -base64 32)\""
  } > "$STORAGE_SECRET_FILE"
fi
# shellcheck disable=SC1090
source "$STORAGE_SECRET_FILE"

# Cloud-Konfiguration und -Zugangsdaten (Kapitel 35, docs/betrieb/CLOUD-AWS.md): optional, nur wenn die Datei existiert —
# ohne sie bleiben alle Cloud-Funktionen aus. Die Datei enthält Geheimnisse (AWS-Schlüssel): sie steht in der
# .gitignore und sollte nur für den Besitzer lesbar sein (chmod 600). Muster wie mxl.env/storage-secret.env oben;
# `OMP_CLOUD_ENV_FILE` verweist auf einen anderen Ort. Werte, die schon in der Umgebung stehen, bleiben gültig, wenn
# die Datei sie nicht setzt.
CLOUD_ENV_FILE="${OMP_CLOUD_ENV_FILE:-$ROOT_DIR/deploy/dev/cloud.env}"
if [ -f "$CLOUD_ENV_FILE" ]; then
  if [ -n "$(find "$CLOUD_ENV_FILE" -maxdepth 0 -perm /077 2>/dev/null)" ]; then
    echo "WARNUNG: $CLOUD_ENV_FILE ist für Gruppe/Andere lesbar — Zugangsdaten schützen: chmod 600 $CLOUD_ENV_FILE" >&2
  fi
  echo "==> Cloud-Konfiguration aus $CLOUD_ENV_FILE"
  set -a
  # shellcheck disable=SC1090
  source "$CLOUD_ENV_FILE"
  set +a
fi

# /dev/shm ist tmpfs und überlebt einen Neustart/eine Bereinigung nicht
# (docs/decisions.md, 2026-07-17) — ohne dieses Verzeichnis schlägt jeder
# MXL-Node-Start mit "Domain path is not a directory" fehl, bis jemand es
# von Hand anlegt.
mkdir -p "${OMP_MXL_DOMAIN:-/dev/shm/omp-mxl}"

# Medienverzeichnisse, die Container-Nodes mit Katalogfeld mediaRead (z. B. Auto-Untertitel, Datei-SRT) schreibgeschützt und mit
# gleichem Pfad sehen — sonst meldet der Node „Datei nicht gefunden“. Weitere Pfade mit `:` anhängen.
export OMP_MEDIA_MOUNTS="${OMP_MEDIA_MOUNTS:-$ROOT_DIR/data/media:$ROOT_DIR/data/review}"
# podman bindet nur vorhandene Pfade ("statfs ...: no such file or directory" -> Start der Container-Nodes scheitert, z. B. auf frisch eingespielten Rechnern)
_ifs="$IFS"; IFS=:; for _p in $OMP_MEDIA_MOUNTS; do [ -z "$_p" ] || mkdir -p "$_p" 2>/dev/null || true; done; IFS="$_ifs"

if [ -f "$PID_FILE" ] && kill -0 "$(cat "$PID_FILE")" 2>/dev/null; then
  echo "Orchestrator läuft bereits (PID $(cat "$PID_FILE"))." >&2
  echo "Erst stoppen: make stop" >&2
  exit 1
fi

# Port-Check statt nur PID-Datei: ein per Hand oder in einer früheren
# Sitzung gestarteter, vom PID-File nicht mehr erfasster Prozess auf
# Port 8000 würde sonst dazu führen, dass der /healthz-Check unten gegen
# den FREMDEN Prozess "erfolgreich" ist, während der neu gestartete
# eigentlich mit "address already in use" sofort wieder beendet wurde.
if curl -fs http://localhost:8000/healthz > /dev/null 2>&1; then
  echo "Auf Port 8000 antwortet bereits ein Prozess, der nicht über" >&2
  echo "start-omp.sh/PID-Datei bekannt ist (verwaister Prozess?)." >&2
  echo "Prüfen mit: ss -ltnp | grep 8000  — dann gezielt beenden." >&2
  exit 1
fi

echo "==> NATS + NMOS-Registry (Podman, make up)"
make -C "$ROOT_DIR" up

# Backup/Restore-Supervisor (Nutzerwunsch 2026-08-13) — muss den
# Orchestrator-Neustart, den er selbst für einen Restore auslöst,
# unabhängig überleben, deshalb hier gestartet statt Teil des
# Orchestrator-Prozesses unten (gleiche Einordnung wie NATS/Registry
# oben: Infrastruktur, die vor dem eigentlichen Orchestrator steht,
# idempotent bei bereits laufendem Supervisor).
echo "==> Supervisor (Backup/Restore-Unterbau)"
"$ROOT_DIR/deploy/dev/start-supervisor.sh"

# OMP_SKIP_BUILD=1 (gesetzt vom Supervisor beim System-Update, docs/ENTWURF-
# SYSTEM-UPDATE.md): das Update hat fertige Binaries + UI-Bundle
# eingespielt — NICHT aus dem Quellcode neu bauen (das würde den
# eingespielten Stand überschreiben und braucht Go/Deno auf dem Server).
if { [ "${OMP_SKIP_BUILD:-}" = "1" ] || [ "$PREBUILT" = 1 ]; } && [ -x "$BIN" ]; then
  echo "==> Bauen übersprungen (fertige Binaries$([ "$PREBUILT" = 1 ] && echo ", Offline-Paket"))"
else
  echo "==> UI-Bundle bauen"
  make -C "$ROOT_DIR" ui

  echo "==> Orchestrator-Binary bauen"
  # Entwicklungs-Build: Version bleibt "dev" (System-Update), aber Release/Commit/Bauzeit werden für die Anzeige eingetragen.
  REL="$(git -C "$ROOT_DIR" describe --tags --long 2>/dev/null | sed -E 's/-0-g[0-9a-f]+$//; s/-([0-9]+)-g[0-9a-f]+$/+\1/' || true)"
  VP=github.com/infantilo/openmediaplatform/orchestrator/internal/version
  ( cd "$ROOT_DIR/orchestrator" && go build -ldflags "-X $VP.Release=$REL -X $VP.Commit=$(git -C "$ROOT_DIR" rev-parse --short HEAD 2>/dev/null || true) -X $VP.BuiltAt=$(date -u +%Y-%m-%dT%H:%M:%SZ)" -o "$BIN" . )
fi

# Postgres (Patroni) braucht nach `make up` einige Sekunden bis ein Leader läuft; der Orchestrator
# bricht sonst beim Verbinden mit "database system is starting up" ab. Nur warten, wenn Patroni-
# Container existieren (z. B. nicht im Offline-/Einzel-Postgres-Betrieb); nach Timeout nur warnen.
PATRONI_C="$(podman ps --format '{{.Names}}' 2>/dev/null | grep -m1 '^omp-patroni-' || true)"
if [ -n "$PATRONI_C" ]; then
  printf "==> Warte auf Patroni-Leader "
  PATRONI_OK=0
  for _ in $(seq 1 60); do
    if podman exec "$PATRONI_C" patronictl list 2>/dev/null | grep -Eq 'Leader +\| running'; then
      PATRONI_OK=1; break
    fi
    printf "."
    sleep 2
  done
  if [ "$PATRONI_OK" = 1 ]; then echo " OK"; else echo " Timeout" >&2; echo "WARNUNG: kein Patroni-Leader nach 120 s — Orchestrator startet trotzdem." >&2; fi
fi

echo "==> Orchestrator starten"
# Absolute Pfade statt cd+relativer Defaults (orchestrator/internal/config/
# config.go: OMP_UI_DIR=../ui etc. sind relativ zum cwd gedacht) — so kann
# der Prozess ohne umschließende "cd && ..."-Subshell gestartet werden.
# Wichtig für eine korrekte PID: ein backgroundetes "cd X && CMD &" backgroundet
# die GANZE "&&"-Kette in einer eigenen Subshell, wodurch $! auf deren
# Wrapper-PID zeigt statt auf den tatsächlichen Prozess — genau der Fehler,
# der `make stop` vorher den falschen Prozess killen ließ (Log/PID-Datei
# stimmten dann nicht mit dem tatsächlichen Port-Owner überein).
export OMP_UI_DIR="$ROOT_DIR/ui"
export OMP_CATALOG_PATH="$ROOT_DIR/deploy/catalog.json"
# Backup über das Browser-UI (Nutzerwunsch 2026-08-13) — derselbe
# Ordner wie backup-omp.sh/restore-omp.sh, gleicher Grund für den
# absoluten Pfad wie bei OMP_UI_DIR/OMP_CATALOG_PATH oben.
export OMP_BACKUP_DIR="$ROOT_DIR/.backups"
# Paketinstallation: Die Vorgaben des Orchestrators ("../data", "../.run") gelten für den Start aus orchestrator/ und lägen
# hier NEBEN dem Installationsverzeichnis. Deshalb ausdrücklich innerhalb setzen. Eine ältere Installation, deren
# Anmeldegeheimnis schon außerhalb liegt, behält ihren bisherigen Ort.
if [ "$PREBUILT" = 1 ]; then
  DATA_DIR="$ROOT_DIR/data"
  [ -f "$DATA_DIR/auth-jwt-secret" ] || [ ! -f "$ROOT_DIR/../data/auth-jwt-secret" ] || DATA_DIR="$ROOT_DIR/../data"
  mkdir -p "$DATA_DIR"
  export OMP_AUTH_JWT_SECRET_FILE="${OMP_AUTH_JWT_SECRET_FILE:-$DATA_DIR/auth-jwt-secret}"
  export OMP_RAFT_DATA_DIR="${OMP_RAFT_DATA_DIR:-$DATA_DIR/raft/${OMP_NODE_ID:-node-1}}"
  export OMP_GST_TEMPLATE_DIR="${OMP_GST_TEMPLATE_DIR:-$DATA_DIR/gst-templates}"
  export OMP_NODE_VERSIONS_DIR="${OMP_NODE_VERSIONS_DIR:-$ROOT_DIR/.node-versions}"
  export OMP_UPDATE_PUBKEY_FILE="${OMP_UPDATE_PUBKEY_FILE:-$ROOT_DIR/.run/update-trusted.pub}"
fi
# System-Update per Browser-Upload (docs/entwuerfe/ENTWURF-SYSTEM-UPDATE.md): Ablage
# der Pakete + vertrauenswürdige Ed25519-Public-Keys (einer pro Zeile,
# erzeugt mit `make update-keygen`). Ohne Schlüsseldatei wird jedes Paket
# abgelehnt (OMP_UPDATE_ALLOW_UNSIGNED=true nur für die Entwicklung).
export OMP_UPDATE_DIR="${OMP_UPDATE_DIR:-$ROOT_DIR/.updates}"
# Node-Versionierung (Kapitel 28): Versionsspeicher für Node-Binaries.
export OMP_NODE_VERSIONS_DIR="${OMP_NODE_VERSIONS_DIR:-$ROOT_DIR/.node-versions}"
export OMP_UPDATE_PUBKEY_FILE="${OMP_UPDATE_PUBKEY_FILE:-$ROOT_DIR/.run/update-trusted.pub}"
# mTLS (UMSETZUNG.md D3) ist per Default aus (OMP_MTLS_ENABLED unten nur
# gesetzt, falls schon in der aufrufenden Shell exportiert) — die
# Pfad-Variablen selbst müssen trotzdem immer absolut sein, aus demselben
# Grund wie oben (relative Defaults gelten für orchestrator/ als cwd).
export OMP_MTLS_CERT_FILE="${OMP_MTLS_CERT_FILE:-$ROOT_DIR/.run/mtls/orchestrator.crt}"
export OMP_MTLS_KEY_FILE="${OMP_MTLS_KEY_FILE:-$ROOT_DIR/.run/mtls/orchestrator.key}"
export OMP_MTLS_CA_FILE="${OMP_MTLS_CA_FILE:-$ROOT_DIR/.run/mtls/root_ca.crt}"
# NATS-TLS (ARCHITECTURE.md §20.4) ist per Default ebenfalls aus (OMP_NATS_
# TLS_ENABLED unten nur gesetzt, falls schon in der aufrufenden Shell
# exportiert), gleiches Muster wie OMP_MTLS_* oben — eigenes Zertifikat
# (nats-client statt orchestrator), andere Gegenstelle (`make nats-tls-up`).
export OMP_NATS_TLS_CERT_FILE="${OMP_NATS_TLS_CERT_FILE:-$ROOT_DIR/.run/mtls/nats-client.crt}"
export OMP_NATS_TLS_KEY_FILE="${OMP_NATS_TLS_KEY_FILE:-$ROOT_DIR/.run/mtls/nats-client.key}"
export OMP_NATS_TLS_CA_FILE="${OMP_NATS_TLS_CA_FILE:-$ROOT_DIR/.run/mtls/root_ca.crt}"
# >> statt > (Nutzerfund 2026-08-24, Debugging-Sitzung zu einem
# Multiviewer-Bug): ein einfaches `>` leert die Log-Datei bei JEDEM
# `make start` komplett — verlor dabei wiederholt die einzige Spur eines
# gerade untersuchten Vorfalls (Prozess stirbt, Log wird sofort danach
# durch einen Neustart überschrieben, bevor jemand reingesehen hat).
# Wächst dafür unbegrenzt über eine lange Dev-Sitzung — bei diesem
# Log-Volumen (kein Per-Frame-Logging) über Wochen kein reales Problem;
# bei Bedarf einfach `.run/orchestrator.log` von Hand leeren/rotieren.
nohup "$BIN" >> "$LOG_FILE" 2>&1 &
echo $! > "$PID_FILE"

# Der erste Start (leere Datenbank, langsamer Rechner) dauert deutlich länger als ein normaler. Gibt der Prozess auf,
# wird sofort abgebrochen; läuft die Frist ab, wird er beendet — ein halb gestarteter Orchestrator würde sonst jeden
# weiteren Start (auch den Neustart des Dienstes) mit „läuft bereits“ verhindern.
START_TIMEOUT="${OMP_START_TIMEOUT:-180}"
printf "==> Warte auf /healthz "
for _ in $(seq 1 "$START_TIMEOUT"); do
  if curl -fs http://localhost:8000/healthz > /dev/null 2>&1; then
    echo "OK"
    echo ""
    echo "Orchestrator läuft: http://localhost:8000"
    echo "Log:  $LOG_FILE"
    echo "PID:  $(cat "$PID_FILE")"
    echo "Stoppen mit: make stop"
    # Für Netzwerk/IT: nötige Freischaltungen anzeigen und zum Weitergeben ablegen. Ein Fehler hier bricht den Start nicht ab.
    "$ROOT_DIR/deploy/dev/ports.sh" 2>/dev/null | tee "$ROOT_DIR/.run/netzwerk-freischaltungen.txt" || true
    echo ""
    echo "Diese Übersicht liegt in .run/netzwerk-freischaltungen.txt, erneut anzeigen mit: make ports"
    exit 0
  fi
  kill -0 "$(cat "$PID_FILE")" 2>/dev/null || break
  printf "."
  sleep 1
done

echo ""
echo "Orchestrator wurde nicht healthy (Frist ${START_TIMEOUT}s oder Prozess beendet) — siehe $LOG_FILE" >&2
kill "$(cat "$PID_FILE")" 2>/dev/null || true
rm -f "$PID_FILE"
exit 1
