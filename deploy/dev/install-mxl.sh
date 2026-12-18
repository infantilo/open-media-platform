#!/usr/bin/env bash
# Baut die EBU/AMWA DMF "Media eXchange Layer" (libmxl, C++-Kern) aus den
# offiziellen Quellen: https://github.com/dmf-mxl/mxl
#
# WICHTIG (Korrektur ggü. einer früheren Annahme, siehe docs/decisions.md
# 2026-07-09 "MXL-GStreamer-Integration richtiggestellt"): MXL bietet
# **kein** installierbares GStreamer-Plugin mit mxlsrc/mxlsink-Elementen.
# `tools/mxl-gst/` enthält stattdessen drei eigenständige Kommandozeilen-
# programme (mxl-gst-testsrc, mxl-gst-sink, mxl-gst-looping-filesrc), die
# selbst appsink/appsrc + die MXL-C-API verwenden — nützlich hier nur als
# Verifikations-/Debug-Werkzeuge (siehe unten), nicht als Baustein für
# omp-mediaio. Die eigentliche Rust-Anbindung läuft über die im MXL-Repo
# mitgelieferten Crates `rust/mxl-sys` + `rust/mxl` (FlowWriter/FlowReader,
# GrainWriter/GrainReader) — Details: omp-mediaio/src/mxl.rs.
#
# Angelehnt an /home/infantilo/PIPELINE CONTROLLER/scripts/install-mxl.sh,
# auf einen festen Tag gepinnt statt einem bewegten Branch zu folgen.
#
# Version-Historie: v1.0.1 → v1.1.0-beta-1 (docs/decisions.md Nachtrag
# 42, 2026-07-19) — Kapitel 16 Teil 0 (MXL-native Fabrics/RDMA-Spike)
# fand heraus, dass v1.0.1s `lib/fabrics/ofi/src/fabrics.cpp` eine reine
# Stub-Implementierung ist (jede öffentliche C-API-Funktion liefert
# bedingungslos MXL_ERR_INTERNAL); v1.1.0-beta-1 ist der nächste Tag
# und hat eine echte Implementierung. Kein isolierter Fabrics-Fix,
# sondern ein projektweiter Kern-Upgrade — vor der Übernahme per echtem
# Rust-Workspace-Rebuild + Live-Regressionstest (omp-source schreibt
# einen echten Flow, mxl-info bestätigt) gegen die bestehenden
# MXL-Pfade abgesichert, nicht nur den neuen Fabrics-Pfad.
#
# v1.1.0-beta-1 → v1.1.0 (docs/decisions.md Nachtrag 227, 2026-09-15) —
# Nutzeranlass: eine herstellerübergreifende DMF/MXL-Interop-Demo auf
# der IBC 2026 zeigte, dass die Industrie inzwischen auf der stabilen
# v1.1.0-GA läuft, nicht mehr auf dem Beta-Tag von Nachtrag 42.
# `deploy/dev/mxl-patches/0001-…diff`
# neu gegen v1.1.0 portiert (Rust-Seite: `gst-mxl-rs/src/mxlsink/
# {imp.rs,state.rs}` haben sich strukturell verschoben — Bug 1 der
# beiden ursprünglichen Fixes, die set_caps-Idempotenz, ist in v1.1.0
# SELBST korrekt behoben und daher aus dem Patch entfernt; Bug 2, der
# DOMAIN_LOCK gegen die GC/create_flow_writer-Race, bleibt offen und
# wurde neu eingehängt). C++-Seite (`FlowManager.cpp`) unverändert
# übernehmbar — Datei zwischen den Tags nicht angefasst.
#
# OMP-eigene Patches (deploy/dev/mxl-patches/, docs/decisions.md
# Nachtrag 116): third_party/mxl ist komplett gitignored — ein
# `git checkout $MXL_VERSION` (unten) auf einen bewegten/neuen Tag
# würde lokale Fixes im vendorten Baum sonst stillschweigend
# zurücksetzen. Deshalb werden hier per `git apply` echte, gegen den
# Original-Tag erzeugte Patches angewendet (gleiches Muster wie
# deploy/pipeline-controller/patches/*.diff für PIPELINE CONTROLLER),
# statt die Fixes nur lokal unversioniert im Checkout zu belassen.
set -euo pipefail

# Wartungszweig release/v1.1: gepinnt ist allein der Commit. Stand 2026-12-18: v1.1.0 (Tag, 2026-09-09) liegt 93 Commits HINTER diesem Pin
# (der Pin enthält alle Fixes seit dem Tag; ein Wechsel auf den Tag wäre ein Rückschritt). Auf dem Zweig sind 5 neuere Commits (Kopf
# 50283a64, nur Fabrics/Build, u. a. Byte-Order-Fix der Fabric-Adressen); unsere Patches in mxl-patches/ passen darauf. Entscheidung:
# Pin erst zum Release v1.1.1 heben, früher nur bei Nutzung der Fabrics-Gateways über Hosts (Neubau libmxl + neues Offline-Paket nötig).
MXL_VERSION="release/v1.1"
# Tags lassen sich verschieben: der Commit ist der eigentliche Pin (HAERTUNG-PLAN.md 98.2). Stimmt er nach dem Holen nicht, bricht das Skript ab.
MXL_COMMIT="d7319476a44d30875c8f104a14fc80568b346403"
# vcpkg bestimmt die Versionen der C++-Abhängigkeiten von MXL (dessen vcpkg.json hat nur Untergrenzen, keine Baseline) — ohne Pin zöge
# jede frische Installation den jeweils neuesten Stand. Frischer Checkout wird auf diesen Commit gesetzt; ein vorhandener Checkout wird
# nicht verschoben, nur gemeldet (ein anderer Stand ändert die gebaute Bibliothek).
VCPKG_COMMIT="40a9bd4ccdf5dc14ff76d4ed47d46a226ce84a83"

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
MXL_SRC_DIR="${MXL_SRC_DIR:-$ROOT_DIR/third_party/mxl}"
MXL_PRESET="${MXL_PRESET:-Linux-GCC-Release}"
MXL_DOMAIN="${MXL_DOMAIN:-/dev/shm/omp-mxl}"
# MXLs CMake-Voreinstellungen lesen VCPKG_ROOT aus der Umgebung (ab release/v1.1 nach v1.1.0).
export VCPKG_ROOT="${VCPKG_ROOT:-$HOME/vcpkg}"

echo "== System-Pakete (cmake, ninja, bison/flex fürs vcpkg-Paket libpcap, libclang fürs Rust-mxl-sys-bindgen, ...) =="
if ! command -v cmake >/dev/null || ! command -v bison >/dev/null || ! command -v clang >/dev/null; then
  sudo apt-get update -y
  sudo apt-get install -y cmake build-essential pkg-config curl git ninja-build bison flex libclang-dev clang
fi
# vcpkg-Bootstrap braucht diese Werkzeuge (sonst „Could not find zip“)
for t in zip unzip tar curl git; do
  command -v "$t" >/dev/null || { echo "Fehler: '$t' fehlt — sudo apt-get install -y curl zip unzip tar git" >&2; exit 1; }
done

if ! command -v cargo >/dev/null; then
  echo "== Rust-Toolchain (rustup) =="
  curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y
  # shellcheck disable=SC1090
  source "$HOME/.cargo/env"
fi

# vcpkg bringt für ARM keine eigenen Werkzeuge mit und verlangt dann diese Variable.
if [ "$(uname -m)" = "aarch64" ]; then export VCPKG_FORCE_SYSTEM_BINARIES=1; fi

echo "== vcpkg (CMake-Preset erwartet \$HOME/vcpkg) =="
if [ ! -x "$VCPKG_ROOT/vcpkg" ]; then
  if [ -d "$VCPKG_ROOT/.git" ]; then
    echo "  vcpkg-Checkout vorhanden (Bootstrap war unvollständig) — nur Bootstrap wiederholen"
  elif [ -e "$VCPKG_ROOT" ] && [ -n "$(ls -A "$VCPKG_ROOT" 2>/dev/null)" ]; then
    echo "Fehler: $VCPKG_ROOT existiert, ist nicht leer und kein vcpkg-Checkout. Entfernen oder VCPKG_ROOT setzen." >&2
    exit 1
  else
    git clone https://github.com/microsoft/vcpkg "$VCPKG_ROOT"
    git -C "$VCPKG_ROOT" checkout --detach "$VCPKG_COMMIT"
  fi
  "$VCPKG_ROOT/bootstrap-vcpkg.sh" --disableMetrics
fi
if [ "$(git -C "$VCPKG_ROOT" rev-parse HEAD 2>/dev/null)" != "$VCPKG_COMMIT" ]; then
  echo "Hinweis: vcpkg in $VCPKG_ROOT steht auf $(git -C "$VCPKG_ROOT" rev-parse --short HEAD 2>/dev/null || echo '?'), gepinnt ist ${VCPKG_COMMIT:0:12} (VCPKG_COMMIT) — C++-Abhängigkeiten können abweichen." >&2
fi

echo "== Clone dmf-mxl/mxl @ $MXL_VERSION =="
# Ein vorhandener Checkout eines anderen Stands mit eigenen Änderungen (unsere Patches) wird beiseitegelegt, nie überschrieben.
if [ -d "$MXL_SRC_DIR/.git" ] && [ "$(git -C "$MXL_SRC_DIR" rev-parse -q --verify "HEAD^{commit}" || true)" != "$MXL_COMMIT" ] &&
  [ -n "$(git -C "$MXL_SRC_DIR" status --porcelain --untracked-files=no)" ]; then
  old="$MXL_SRC_DIR.old-$(git -C "$MXL_SRC_DIR" rev-parse --short HEAD)"
  [ ! -e "$old" ] || { echo "Fehler: $old existiert schon — wegräumen, dann erneut." >&2; exit 1; }
  echo "  alter Checkout mit Änderungen -> $old (löschen, wenn nicht mehr gebraucht)"
  mv "$MXL_SRC_DIR" "$old"
fi
if [ ! -d "$MXL_SRC_DIR/.git" ]; then
  git init -q "$MXL_SRC_DIR"
  git -C "$MXL_SRC_DIR" remote add origin https://github.com/dmf-mxl/mxl
fi
# Über den Commit holen: der Zweig bewegt sich. Ein Checkout mit angewendeten Patches eines anderen Stands bricht hier ab.
if [ "$(git -C "$MXL_SRC_DIR" rev-parse -q --verify "HEAD^{commit}" || true)" != "$MXL_COMMIT" ]; then
  git -C "$MXL_SRC_DIR" fetch --depth 1 origin "$MXL_COMMIT"
  git -C "$MXL_SRC_DIR" checkout -q --detach FETCH_HEAD
fi

if [ "$(git -C "$MXL_SRC_DIR" rev-parse "HEAD^{commit}")" != "$MXL_COMMIT" ]; then
  echo "Fehler: $MXL_SRC_DIR steht auf $(git -C "$MXL_SRC_DIR" rev-parse HEAD), erwartet $MXL_COMMIT ($MXL_VERSION). Tag verschoben oder fremder Checkout." >&2
  echo "Prüfen; nur nach bewusster Entscheidung MXL_COMMIT in diesem Skript und in .github/workflows/ci.yml ändern." >&2
  exit 1
fi

echo "== OMP-eigene Patches anwenden (deploy/dev/mxl-patches/) =="
MXL_PATCHES_DIR="$ROOT_DIR/deploy/dev/mxl-patches"
if [ -d "$MXL_PATCHES_DIR" ]; then
  for p in "$MXL_PATCHES_DIR"/*.diff; do
    [ -e "$p" ] || continue
    if git -C "$MXL_SRC_DIR" apply --check --reverse "$p" 2>/dev/null; then
      echo "  - $(basename "$p") (bereits angewendet, übersprungen)"
    elif git -C "$MXL_SRC_DIR" apply --check "$p" 2>/dev/null; then
      echo "  - $(basename "$p")"
      git -C "$MXL_SRC_DIR" apply "$p"
    else
      echo "  ! $(basename "$p") passt nicht mehr auf $MXL_VERSION — von Hand prüfen (docs/decisions.md Nachtrag 116)." >&2
      exit 1
    fi
  done
fi

echo "== Build libmxl + Tools (CMake Preset: $MXL_PRESET) =="
cd "$MXL_SRC_DIR"
# MXL baut standardmäßig für x86-64-v3 (AVX2). Auf CPUs ohne AVX2 — typisch:
# VMs mit generischem QEMU-CPU-Modell — stürzt libmxl.so dann mit "Illegal
# instruction" ab (Nutzerfund 2026-10-11, DomainWatcher-Konstruktor), jeder
# MXL-Node crash-loopt. Deshalb Ziel-Architektur nach /proc/cpuinfo wählen
# (Überschreiben: MXL_TARGET_ARCH=...).
if [ -z "${MXL_TARGET_ARCH:-}" ] && [ "$(uname -m)" = "x86_64" ]; then
  cpu_flags="$(grep -m1 '^flags' /proc/cpuinfo 2>/dev/null || true)"
  has() { printf '%s\n' "$cpu_flags" | grep -qw "$1"; }
  if has avx2 && has bmi2 && has fma && has movbe; then MXL_TARGET_ARCH="x86-64-v3"
  elif has sse4_2 && has ssse3 && has popcnt; then MXL_TARGET_ARCH="x86-64-v2"
  else MXL_TARGET_ARCH="x86-64"; fi
  echo "  CPU-Ziel für libmxl: $MXL_TARGET_ARCH (nach /proc/cpuinfo)"
fi
# ARM: MXL baut ohne Vorgabe für armv8.5-a. Neoverse N1 (armv8.2) und Cortex-A72 (armv8.0, Raspberry Pi 4) können das nicht
# ("Illegal instruction"), deshalb auch hier nach /proc/cpuinfo wählen.
if [ -z "${MXL_TARGET_ARCH:-}" ] && [ "$(uname -m)" = "aarch64" ]; then
  if grep -m1 '^Features' /proc/cpuinfo 2>/dev/null | grep -qw dcpop; then MXL_TARGET_ARCH="armv8.2-a"
  else MXL_TARGET_ARCH="armv8-a"; fi
  echo "  CPU-Ziel für libmxl: $MXL_TARGET_ARCH (nach /proc/cpuinfo)"
fi
# MXL_FABRICS=1: zusätzlich libmxl-fabrics (Fabrics-Gateways; braucht die libfabric-Entwicklungsdateien)
cmake --preset "$MXL_PRESET" ${MXL_TARGET_ARCH:+-DMXL_TARGET_ARCH="$MXL_TARGET_ARCH"} ${MXL_FABRICS:+-DMXL_ENABLE_FABRICS_OFI=ON}
cmake --build "build/$MXL_PRESET" --parallel "${MXL_BUILD_JOBS:-$(nproc)}"
MXL_BUILD_DIR="$MXL_SRC_DIR/build/$MXL_PRESET"

mkdir -p "$ROOT_DIR/deploy/dev"
cat > "$ROOT_DIR/deploy/dev/mxl.env" <<EOF
# Auto-generiert von deploy/dev/install-mxl.sh.
# Vor jedem MXL-nutzenden Node/Tool sourcen (setzt LD_LIBRARY_PATH für
# libmxl.so, das omp-mediaios mxl-Modul zur Laufzeit per libloading lädt).
# lib/fabrics/ofi zusätzlich (Kapitel 16 Teil 1, docs/decisions.md
# Nachtrag 44): libmxl-fabrics.so ist ein eigenes CMake-Target
# (lib/fabrics/ofi/CMakeLists.txt), nicht Teil von libmxl.so, und liegt
# in einem eigenen Unterverzeichnis — live entdeckt, als omp-mediaios
# fabrics-Feature das Symbol sonst nicht fand.
export OMP_MXL_DOMAIN="$MXL_DOMAIN"
export LD_LIBRARY_PATH="$MXL_BUILD_DIR/lib:$MXL_BUILD_DIR/lib/fabrics/ofi:\${LD_LIBRARY_PATH:-}"
export MXL_INFO_BIN="$MXL_BUILD_DIR/tools/mxl-info/mxl-info"
export MXL_GST_TESTSRC_BIN="$MXL_BUILD_DIR/tools/mxl-gst/mxl-gst-testsrc"
export MXL_GST_SINK_BIN="$MXL_BUILD_DIR/tools/mxl-gst/mxl-gst-sink"
EOF

mkdir -p "$MXL_DOMAIN"

echo "== Verifikation =="
# shellcheck disable=SC1090
source "$ROOT_DIR/deploy/dev/mxl.env"
"$MXL_INFO_BIN" -d "$MXL_DOMAIN" -l || echo "(Domain '$MXL_DOMAIN' noch leer — ok beim ersten Lauf)"

echo
echo "Fertig. Vor jedem MXL-Node: 'source deploy/dev/mxl.env'."
echo "Test-Feed erzeugen (Debug/Verifikation, nicht Teil von omp-source):"
echo "  \$MXL_GST_TESTSRC_BIN -d \$OMP_MXL_DOMAIN -v $MXL_SRC_DIR/lib/tests/data/v210_flow.json -p smpte"
