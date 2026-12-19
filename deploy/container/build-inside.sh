#!/bin/sh
# Baut libmxl und ein Node-Programm in einem Container mit derselben Basis wie die Container-Pakete. Damit hängt das Image nicht
# mehr von der Distribution des Hosts ab. Ergebnis: <Ausgabeordner>/<Node> und <Ausgabeordner>/mxl/libmxl.so*.
#   sh deploy/container/build-inside.sh <Node-Typ> <Ausgabeordner>
# Quellen, vcpkg, MXL und Cargo-Cache liegen im Volume omp-node-builder (erster Lauf 30 Minuten und mehr, etwa 5 GB); entfernen
# mit `podman volume rm omp-node-builder`. Parallelität: OMP_BUILD_JOBS (Standard: halbe Zahl der Kerne).
set -eu
NODE="${1:?Node-Typ angeben}"; OUT="$(mkdir -p "${2:?Ausgabeordner angeben}" && cd "$2" && pwd)"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
JOBS="${OMP_BUILD_JOBS:-$(( ($(nproc) + 1) / 2 ))}"
podman build -f "$ROOT/deploy/container/Containerfile.builder" -t localhost/omp-node-builder:trixie "$ROOT/deploy/container"
# Quellen ohne Bauergebnisse und Laufzeitdaten hineinreichen; der Arbeitsbaum selbst bleibt unberührt.
tar -C "$ROOT" --exclude=target --exclude=node_modules --exclude=ctx -cf - nodes deploy/dev | podman run --rm -i \
  -v omp-node-builder:/work -v "$OUT":/out:Z -e JOBS="$JOBS" -e NODE="$NODE" localhost/omp-node-builder:trixie sh -euc '
  mkdir -p /work/src && rm -rf /work/src/nodes /work/src/deploy && tar -xf - -C /work/src
  cd /work/src
  VCPKG_ROOT=/work/vcpkg MXL_DOMAIN=/tmp/mxl MXL_BUILD_JOBS="$JOBS" nice bash deploy/dev/install-mxl.sh
  cd nodes && CARGO_HOME=/work/cargo CARGO_TARGET_DIR=/work/target nice cargo build -j "$JOBS" --release -p "$NODE"
  mkdir -p /out/mxl && cp "/work/target/release/$NODE" /out/ && cp -a /work/src/third_party/mxl/build/Linux-GCC-Release/lib/libmxl.so* /out/mxl/'
echo "Gebaut: $OUT/$NODE"
