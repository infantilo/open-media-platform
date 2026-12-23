#!/usr/bin/env bash
# go-ldflags.sh <Repo-Verzeichnis> <orchestrator|host-agent>: Build-Stempel (Release/Commit/Bauzeit) als -ldflags-Wert.
# Version bleibt "dev" — sie hat für das System-Update eine eigene Bedeutung (internal/version).
set -u
vp="github.com/infantilo/openmediaplatform/$2/internal/version"
rel="$(git -C "$1" describe --tags --long 2>/dev/null | sed -E 's/-0-g[0-9a-f]+$//; s/-([0-9]+)-g[0-9a-f]+$/+\1/' || true)"
out="-X $vp.Commit=${OMP_COMMIT:-$(git -C "$1" rev-parse --short HEAD 2>/dev/null || true)} -X $vp.BuiltAt=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
[ "$2" != orchestrator ] || out="$out -X $vp.Release=$rel"
echo "$out"
