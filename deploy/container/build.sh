#!/bin/sh
# Baut das Image localhost/<Node-Typ>:<Version> für Nodes ohne eigene Zusatzsoftware (Binary + GStreamer-Plugins + MXL-Laufzeit).
# Vorher: `cd nodes && cargo build --release -p <Node-Typ>`. Optional: deploy/<Node-Typ>/prepare.sh <Kontextordner> legt Zusatzdateien ab.
#   sh deploy/container/build.sh omp-ograf
set -eu
NODE="${1:?Node-Typ angeben, z. B. omp-ograf}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"; cd "$ROOT"
VERSION="${VERSION:-$(git describe --tags --always 2>/dev/null || echo dev)}"
BIN="nodes/target/release/$NODE"
MXL="third_party/mxl/build/Linux-GCC-Release/lib"
[ -e "deploy/$NODE/Containerfile" ] || { echo "fehlt: deploy/$NODE/Containerfile" >&2; exit 1; }
# Das Programm vom Host taugt nur, wenn es keine neuere glibc verlangt, als die Image-Basis hat. Sonst (oder ohne Host-Build,
# oder mit OMP_BUILD_IN_CONTAINER=1) wird es samt libmxl im Container gebaut.
HAVE=36; grep -q 'debian:trixie' "deploy/$NODE/Containerfile" && HAVE=41
need() { grep -ao 'GLIBC_2\.[0-9]*' "$1" | sed 's/GLIBC_2\.//' | sort -n | tail -1; }
if [ "${OMP_BUILD_IN_CONTAINER:-0}" = 1 ] || [ ! -e "$BIN" ] || [ ! -e "$MXL/libmxl.so.1.1" ] || [ "$(need "$BIN")" -gt "$HAVE" ] || [ "$(need "$MXL/libmxl.so.1.1")" -gt "$HAVE" ]; then
  [ "$HAVE" = 41 ] || { echo "Bauen im Container gibt es nur für Pakete auf trixie — Programm auf einem passenden System bauen." >&2; exit 1; }
  echo "Baue $NODE im Container (deploy/container/build-inside.sh)"
  sh deploy/container/build-inside.sh "$NODE" ".run/build-inside/$NODE"
  BIN=".run/build-inside/$NODE/$NODE"; MXL=".run/build-inside/$NODE/mxl"
fi
CTX="deploy/$NODE/ctx"; rm -rf "$CTX"; mkdir -p "$CTX/node" "$CTX/mxl" "$CTX/licenses"
cp "$BIN" "$CTX/node/"
cp -a "$MXL"/libmxl.so* "$CTX/mxl/"
[ -d "deploy/$NODE/licenses" ] && cp -a "deploy/$NODE/licenses/." "$CTX/licenses/"
cp LICENSE "$CTX/licenses/OpenMediaPlatform-Apache-2.0" 2>/dev/null || true
cp THIRD-PARTY-NOTICES.md "$CTX/licenses/" 2>/dev/null || true
[ -x "deploy/$NODE/prepare.sh" ] || [ ! -f "deploy/$NODE/prepare.sh" ] || chmod +x "deploy/$NODE/prepare.sh"
[ ! -f "deploy/$NODE/prepare.sh" ] || sh "deploy/$NODE/prepare.sh" "$CTX"
podman build -f "deploy/$NODE/Containerfile" --build-arg VERSION="$VERSION" -t "localhost/$NODE:$VERSION" "$CTX"
rm -rf "$CTX"
echo "Image: localhost/$NODE:$VERSION ($(podman image inspect --format '{{.Size}}' "localhost/$NODE:$VERSION" | awk '{printf "%.0f MB", $1/1048576}'))"
echo "Importieren: sh deploy/container/import.sh $NODE"
