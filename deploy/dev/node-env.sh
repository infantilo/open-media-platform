# Umgebung, die jeder Node braucht (per `.`/source): vom Orchestrator-Start (start-omp.sh) und vom Host-Agent-Dienst.
# Was davon an die Nodes geht, filtern beide gleich (envfilter.go) — Geheimnisse aus omp.env bleiben außen vor.
ROOT_DIR="${ROOT_DIR:-$PWD}"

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
