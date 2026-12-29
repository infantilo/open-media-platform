#!/usr/bin/env bash
# OpenMediaPlatform — installation from the OFFLINE PACKAGE (no internet access needed, nothing is built).
# Started from the EXTRACTED package directory (containing omp/, images.tar, debs/, SHA256SUMS):
#
#   tar -xzf omp-offline-*.tar.gz
#   cd <extracted directory>
#   ./install-offline.sh [options]
#
#   --target DIR           installation directory (default: ~/OpenMediaPlatform; an existing installation = update,
#                          data/settings/secrets are kept)
#   --no-system-packages   do not install .deb/.rpm packages (Podman/GStreamer/make are already present)
#   --no-images            do not load container images
#   --host-agent-service --orchestrator IP [--label NAME] [--token TOKEN]
#   --local-agent --token TOKEN   main machine: a host agent runs the local nodes (they survive an orchestrator restart)
#                          connect this machine as an additional host (service "omp-host-agent", like install.sh)
#   --fence-after 30s|off  additional host: stop its own media processes when it loses the control bus for this long
#                          (protects against double output after relocation; default 30s. Not while the reachable
#                          orchestrator reports that the bus itself is down.)
#   --systemd              start OMP automatically at boot (systemd service "omp", needs sudo)
#   --vip ADDR/PREFIX      virtual IP for an orchestrator cluster (keepalived); needs --vip-peers and OMP_VIP_PASSWORD
#   --vip-peers IP,IP      addresses of all orchestrator machines;  --vip-priority N (default 100)
#   --start                start right afterwards (make start)
#   --force                treat the distribution/architecture/glibc check as a warning only
#   --yes                  no confirmation prompts
#   --dry-run              only show what would be done
#
# What the script does (and only that): verify checksums → check the target machine → install system packages from
# debs/ (apt) or rpms/ (dnf, Rocky/RHEL; local repository, sudo) → copy files to --target → generate mxl.env → load images → install the avvideofilter plugin.
# It NEVER accesses the network, opens no firewall ports and does not run as root.
set -euo pipefail

BUNDLE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET="$HOME/OpenMediaPlatform"; SYSPKG=1; IMAGES=1; SYSTEMD=0; START=0; FORCE=0; YES=0; DRY=0; AGENT_SVC=0; LOCAL_AGENT=0; ORCH_IP=""; AGENT_LABEL=""; AGENT_TOKEN=""; FENCE_AFTER=""; VIP=""; VIP_PEERS=""; VIP_PRIO=100
while [ $# -gt 0 ]; do
  case "$1" in
    --target) TARGET="${2:?--target needs a directory}"; shift 2 ;;
    --no-system-packages) SYSPKG=0; shift ;;
    --no-images) IMAGES=0; shift ;;
    --systemd) SYSTEMD=1; shift ;;
    --vip) VIP="${2:-}"; shift 2 || true ;;
    --vip-peers) VIP_PEERS="${2:-}"; shift 2 || true ;;
    --vip-priority) VIP_PRIO="${2:-}"; shift 2 || true ;;
    --host-agent-service) AGENT_SVC=1; shift ;;
    --local-agent) AGENT_SVC=1; LOCAL_AGENT=1; ORCH_IP=127.0.0.1; shift ;;
    --orchestrator) ORCH_IP="${2:-}"; shift 2 || true ;;
    --label) AGENT_LABEL="${2:-}"; shift 2 || true ;;
    --token) AGENT_TOKEN="${2:-}"; shift 2 || true ;;
    --fence-after) FENCE_AFTER="${2:-}"; shift 2 || true ;;
    --start) START=1; shift ;;
    --force) FORCE=1; shift ;;
    --yes|-y) YES=1; shift ;;
    --dry-run) DRY=1; shift ;;
    -h|--help) sed -n '2,29p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "Unknown option: $1 (see --help)" >&2; exit 2 ;;
  esac
done

say()  { printf '\n\033[1m==> %s\033[0m\n' "$*"; }
have() { command -v "$1" >/dev/null 2>&1; }
run()  { if [ "$DRY" = 1 ]; then echo "    [dry-run] $*"; else eval "$*"; fi; }
die()  { echo "ERROR: $*" >&2; exit 1; }
warn() { echo "Warning: $*" >&2; }
confirm() { [ "$YES" = 1 ] || [ "$DRY" = 1 ] || { read -r -p "$1 [Y/n] " a; case "${a:-Y}" in n|N) return 1 ;; esac; }; }
vge() { [ "$(printf '%s\n%s\n' "$2" "$1" | sort -V | head -1)" = "$2" ]; }   # $1 >= $2
mf() { sed -n "s/^ *\"$1\": *\"\{0,1\}\([^\",]*\)\"\{0,1\},\{0,1\}$/\1/p" "$BUNDLE/MANIFEST.json" | head -1; }

[ "$(uname -s)" = Linux ] || die "Linux only"
[ "$(id -u)" != 0 ] || die "please do NOT run as root (Podman runs rootless; sudo is used by the script itself when needed)"
[ -f "$BUNDLE/MANIFEST.json" ] && [ -d "$BUNDLE/omp" ] || die "$BUNDLE is not an extracted offline package (MANIFEST.json/omp missing) — start the script from the extracted directory"

# ---- 1. Verify the package ----------------------------------------------------------------------------------
say "1/7 Verifying the package"
echo "    Package:  $(mf name)  (commit $(mf gitCommit), built $(mf builtAt))"
if [ -f "$BUNDLE/SHA256SUMS" ]; then
  if (cd "$BUNDLE" && sha256sum --check --quiet SHA256SUMS); then echo "    all files match SHA256SUMS"
  else die "checksums do NOT match — package damaged or modified (repeat the transfer)"; fi
else
  die "SHA256SUMS missing — package incomplete"
fi

# ---- 2. Check the target machine ------------------------------------------------------------------------------
say "2/7 Checking the target machine"
ARCH="$(uname -m)"; # shellcheck disable=SC1091
. /etc/os-release 2>/dev/null || true
GLIBC="$(ldd --version 2>/dev/null | awk 'NR==1 {print $NF}')"; [ -n "$GLIBC" ] || GLIBC=0
problems=0
chk() { # what, is, want
  if [ "$2" = "$3" ]; then echo "    ok   $1: $2"; else
    if [ "$FORCE" = 1 ]; then warn "$1: here $2, package built for $3 (--force)"; else echo "    MISMATCH $1: here $2, package built for $3" >&2; problems=1; fi
  fi
}
chk Architecture "$ARCH" "$(mf arch)"
chk Distribution "${ID:-?}" "$(mf distro)"
if [ "${VERSION_ID:-?}" = "$(mf distroVersion)" ]; then echo "    ok   Release: ${VERSION_ID:-?}"; else warn "release ${VERSION_ID:-?} instead of $(mf distroVersion) — system packages/libraries may not fit"; fi
if [ "$(mf glibc)" != unknown ] && ! vge "$GLIBC" "$(mf glibc)"; then
  if [ "$FORCE" = 1 ]; then warn "glibc $GLIBC is older than at build time ($(mf glibc))"; else echo "    MISMATCH glibc: here $GLIBC, package needs at least $(mf glibc)" >&2; problems=1; fi
fi
[ "$problems" = 0 ] || die "target machine does not match the package. Build a package for exactly this distribution/architecture (make-offline-bundle.sh) — or use --force at your own risk."

# ---- 3. System packages ----------------------------------------------------------------------------------------
say "3/7 System packages"
if [ "$SYSPKG" = 1 ] && [ -d "$BUNDLE/debs" ] && have apt-get; then
  n="$(ls "$BUNDLE/debs"/*.deb 2>/dev/null | wc -l)"
  echo "    $n packages from debs/ (local apt directory, nothing is fetched from the network)"
  confirm "    Install the packages from packages.txt including dependencies now with sudo?" || die "aborted"
  # Only THIS directory as package source (apt resolves alternatives itself; already installed packages are kept).
  APTDIR="$(mktemp -d)"; echo "deb [trusted=yes] file:$BUNDLE/debs ./" > "$APTDIR/local.list"
  AOPTS="-o Dir::Etc::sourcelist=$APTDIR/local.list -o Dir::Etc::sourceparts=/dev/null -o APT::Get::List-Cleanup=0 -o Acquire::Languages=none"
  run "sudo apt-get $AOPTS update"
  run "sudo apt-get $AOPTS install -y --no-install-recommends --no-download $(tr '\n' ' ' < "$BUNDLE/packages.txt")"
  rm -rf "$APTDIR"
elif [ "$SYSPKG" = 1 ] && [ -d "$BUNDLE/rpms" ] && have dnf; then
  n="$(ls "$BUNDLE/rpms"/*.rpm 2>/dev/null | wc -l)"
  echo "    $n packages from rpms/ (local repository, no other repository is used, nothing is fetched from the network)"
  confirm "    Install the packages from packages.txt including dependencies now with sudo?" || die "aborted"
  # --disablerepo='*': ONLY the package directory of this bundle. The signatures were checked when the bundle was built and
  # the files are covered by SHA256SUMS, hence --nogpgcheck for this local repository.
  run "sudo dnf install -y --refresh --disablerepo='*' --repofrompath=omp-offline,file://$BUNDLE/rpms --enablerepo=omp-offline --nogpgcheck --setopt=install_weak_deps=False $(tr '\n' ' ' < "$BUNDLE/packages.txt")"
elif [ "$SYSPKG" = 1 ] && { [ -d "$BUNDLE/debs" ] || [ -d "$BUNDLE/rpms" ]; }; then
  warn "no matching package manager — the packages from packages.txt must be installed beforehand (Podman, make, curl, openssl, GStreamer base/good/bad/ugly/libav)"
else
  echo "    skipped"
fi
missing=""
for t in podman make curl openssl tar gst-inspect-1.0; do have "$t" || missing="$missing $t"; done
[ -z "$missing" ] || [ "$DRY" = 1 ] || die "missing:$missing — install the system packages (without --no-system-packages or from packages.txt)"
# rootless Podman needs subuid/subgid
if ! grep -q "^$(id -un):" /etc/subuid 2>/dev/null; then
  echo "    creating subuid/subgid for $(id -un) (rootless Podman)"
  run "sudo usermod --add-subuids 100000-165535 --add-subgids 100000-165535 $(id -un) && podman system migrate"
fi

# ---- 4. Copy files ----------------------------------------------------------------------------------------------
say "4/7 Files to $TARGET"
if [ -f "$TARGET/.run/orchestrator.pid" ] && kill -0 "$(cat "$TARGET/.run/orchestrator.pid")" 2>/dev/null; then
  die "OMP is running in $TARGET — stop it first (cd $TARGET && make stop), then install again"
fi
if [ -e "$TARGET/Makefile" ]; then
  echo "    existing installation → update (data, .run, .backups, deploy/dev/*.env are kept)"
  if [ "$DRY" != 1 ] && [ -d "$TARGET/bin" ]; then
    bk="$TARGET/.offline-previous"; rm -rf "$bk"; mkdir -p "$bk"
    cp -a "$TARGET/bin" "$bk/bin" 2>/dev/null || true
    echo "    previous bin/ saved to $bk (rollback: copy bin/ back)"
  fi
fi
run "mkdir -p \"$TARGET\" && tar -C \"$BUNDLE/omp\" -cf - . | tar -C \"$TARGET\" -xf -"
# Public update key shipped with the package (lets the browser update page accept packages signed with its private
# counterpart). Never replaces an existing key: .run/ is read by the orchestrator, the target root by a host agent.
if [ -f "$BUNDLE/omp/update-trusted.pub.shipped" ]; then
  for k in "$TARGET/.run/update-trusted.pub" "$TARGET/update-trusted.pub"; do
    if [ ! -f "$k" ]; then
      run "mkdir -p \"$(dirname "$k")\" && cp \"$TARGET/update-trusted.pub.shipped\" \"$k\""
    elif ! cmp -s "$BUNDLE/omp/update-trusted.pub.shipped" "$k"; then
      echo "    note: $k differs from the key in this package — kept"
    fi
  done
fi
# Marker: prebuilt binaries, never build (start-omp.sh/start-supervisor.sh/preflight read it)
run "printf 'offline-package %s\\ninstalled %s\\n' \"$(mf name)\" \"$(date -u +%Y-%m-%dT%H:%M:%SZ)\" > \"$TARGET/.offline-install\""
run "chmod +x \"$TARGET\"/bin/* \"$TARGET\"/deploy/dev/*.sh \"$TARGET\"/deploy/offline/*.sh 2>/dev/null || true"

# Typen, die es hier nur als Container-Paket gibt (z. B. OGraf unter Rocky: kein wpesrc): nativen Katalogeintrag entfernen,
# sonst steht ein nicht lauffähiger Typ im Katalog und der Import unter demselben Namen wird abgelehnt.
if [ "$DRY" != 1 ] && [ -d "$BUNDLE/rpms" ] && [ -f "$BUNDLE/node-images.tar" ] && [ -f "$TARGET/deploy/offline/node-packages.json" ]; then
  python3 -I - "$TARGET/deploy/offline/node-packages.json" "$TARGET/deploy/catalog.json" <<'PY'
import json, sys
drop = {p["type"] for p in json.load(open(sys.argv[1])) if p.get("replacesBuiltin")}
cat = json.load(open(sys.argv[2]))
kept = [e for e in cat if e.get("type") not in drop]
if len(kept) != len(cat):
    with open(sys.argv[2], "w") as f:
        json.dump(kept, f, ensure_ascii=False, indent=2); f.write("\n")
    print("    catalog: replaced by container package:", ", ".join(sorted(drop)))
PY
fi

# ---- 5. mxl.env -----------------------------------------------------------------------------------------------------
say "5/7 MXL environment (deploy/dev/mxl.env)"
MXLB="$TARGET/third_party/mxl/build/Linux-GCC-Release"
if [ "$DRY" != 1 ]; then
  cat > "$TARGET/deploy/dev/mxl.env" <<ENV
# Generated by deploy/offline/install-offline.sh (offline package). Source before every MXL-using node/tool
# (sets LD_LIBRARY_PATH for libmxl.so, which the omp-mediaio mxl module loads at runtime).
export OMP_MXL_DOMAIN="/dev/shm/omp-mxl"
export LD_LIBRARY_PATH="$MXLB/lib:$MXLB/lib/fabrics/ofi:\${LD_LIBRARY_PATH:-}"
export MXL_INFO_BIN="$MXLB/tools/mxl-info/mxl-info"
export MXL_GST_TESTSRC_BIN="$MXLB/tools/mxl-gst/mxl-gst-testsrc"
export MXL_GST_SINK_BIN="$MXLB/tools/mxl-gst/mxl-gst-sink"
ENV
  echo "    written"
else echo "    [dry-run] mxl.env"; fi

# ---- 6. Container images ---------------------------------------------------------------------------------------------
say "6/7 Container images"
if [ "$IMAGES" = 1 ] && [ -f "$BUNDLE/images.tar" ]; then
  run "podman load -i \"$BUNDLE/images.tar\""
  # podman load erhält den Digest nicht: Makefile/Skripte nutzen dann nur das Tag (deploy/images.env)
  run "mkdir -p \"$TARGET/.run\" && touch \"$TARGET/.run/images-unpinned\""
else
  echo "    skipped$([ -f "$BUNDLE/images.tar" ] || echo ' (package contains no images — provide them beforehand: podman load -i …)')"
fi
# Node packages (e.g. Auto-Untertitel: node + speech engine + models in ONE image) — registered in the catalog after the start
if [ "$IMAGES" = 1 ] && [ -f "$BUNDLE/node-images.tar" ]; then
  echo "    node packages (images that carry their models):"
  run "podman load -i \"$BUNDLE/node-images.tar\""
  echo "    → after the start they are registered with: $TARGET/deploy/offline/import-node-packages.sh (install-offline.sh --start does it)"
elif [ ! -f "$BUNDLE/node-images.tar" ]; then
  warn "the package contains NO node packages — Auto-Untertitel (speech recognition) and its models are missing on this machine"
fi

# ---- 7. Plugin avvideofilter -----------------------------------------------------------------------------------------
say "7/7 Plugin avvideofilter (blend frame-rate conversion, optional)"
arc="$(ls "$BUNDLE"/plugins/*.tar.gz 2>/dev/null | head -1 || true)"
if [ -n "$arc" ]; then
  run "\"$TARGET/deploy/dev/install-avvideofilter.sh\" --archive \"$arc\" || true"
else
  echo "    not in the package — nodes use videorate"
fi

# ---- systemd + wrap-up -------------------------------------------------------------------------------------------------
if [ "$SYSTEMD" = 1 ]; then
  say "systemd service: start OMP at boot"
  have systemctl || die "systemd not found"
  run "sed -e 's#@USER@#$(id -un)#g' -e 's#@ROOT@#$TARGET#g' -e 's#@UID@#$(id -u)#g' -e 's#@HOME@#$HOME#g' \"$TARGET/deploy/systemd/omp.service\" | sudo tee /etc/systemd/system/omp.service >/dev/null"
  run "sudo loginctl enable-linger $(id -un) && sudo systemctl daemon-reload && sudo systemctl enable omp"
  echo "    Start now: sudo systemctl start omp   (log: journalctl -u omp, $TARGET/.run/orchestrator.log)"
fi

if [ "$AGENT_SVC" = 1 ]; then
  say "systemd service: host agent (additional host)"
  have systemctl || die "systemd not found"
  [ -n "$ORCH_IP" ] || die "--host-agent-service needs --orchestrator <IP of the main machine>"
  if [ "$LOCAL_AGENT" = 1 ]; then
    [ -n "$AGENT_LABEL" ] || AGENT_LABEL=local
    [ -z "$FENCE_AFTER" ] || die "--local-agent does not allow --fence-after (it would stop the nodes while the orchestrator restarts)"
    [ -n "$AGENT_TOKEN" ] || [ -f "$TARGET/.omp-host-agent-state.json" ] || die "--local-agent needs --token on first use (running OMP: UI -> Hosts -> Add host)"
  fi
  [ -n "$AGENT_LABEL" ] || AGENT_LABEL="$(hostname -s)"
  envfile="OMP_HOST_AGENT_LABEL=$AGENT_LABEL
OMP_ORCHESTRATOR_URL=http://$ORCH_IP:8000
OMP_REGISTRY_URL=http://$ORCH_IP:8010
OMP_NATS_URL=nats://$ORCH_IP:4222,nats://$ORCH_IP:4223,nats://$ORCH_IP:4224"
  [ -z "$AGENT_TOKEN" ] || envfile="$envfile
OMP_HOST_AGENT_BOOTSTRAP_TOKEN=$AGENT_TOKEN"
  [ -z "$FENCE_AFTER" ] || envfile="$envfile
OMP_HOST_AGENT_FENCE_AFTER=$FENCE_AFTER"
  run "printf '%s\\n' \"$envfile\" | sudo tee /etc/omp-host-agent.env >/dev/null && sudo chmod 600 /etc/omp-host-agent.env"
  run "sed -e 's#@USER@#$(id -un)#g' -e 's#@ROOT@#$TARGET#g' -e 's#@UID@#$(id -u)#g' -e 's#@HOME@#$HOME#g' \"$TARGET/deploy/systemd/omp-host-agent.service\" | sudo tee /etc/systemd/system/omp-host-agent.service >/dev/null"
  run "[ ! -d /etc/polkit-1/rules.d ] || sed -e 's#@USER@#$(id -un)#g' \"$TARGET/deploy/systemd/50-omp-reboot.rules\" | sudo tee /etc/polkit-1/rules.d/50-omp-reboot.rules >/dev/null"
  run "sudo systemctl daemon-reload && sudo systemctl enable --now omp-host-agent"
  if [ "$LOCAL_AGENT" = 1 ]; then
    # Kap. 157: der Orchestrator übergibt lokale Nodes diesem Agenten
    run "sed -i '/^OMP_LOCAL_AGENT_HOST=/d' \"$TARGET/deploy/dev/omp.env\" 2>/dev/null; echo 'OMP_LOCAL_AGENT_HOST=$AGENT_LABEL' >> \"$TARGET/deploy/dev/omp.env\""
    echo "    Now restart the orchestrator once (sudo systemctl restart omp, or make stop && make start)."
    echo "    That restart still ends the local nodes; afterwards stop and start running workflows once."
  fi
  echo "    First start: pass a one-time bootstrap token (UI → Hosts → Add host) with --token. Log: journalctl -u omp-host-agent"
fi

if [ -n "$VIP" ]; then
  say "virtual IP $VIP (keepalived)"
  vargs=(--vip "$VIP" --peers "$VIP_PEERS" --priority "$VIP_PRIO")
  [ "$YES" = 0 ] || vargs+=(--yes)
  [ "$DRY" = 0 ] || vargs+=(--dry-run)
  "$TARGET/deploy/keepalived/setup-vip.sh" "${vargs[@]}" || die "setting up the virtual IP failed"
fi

say "Verification (make preflight)"
run "make -C \"$TARGET\" preflight || true"

if [ "$START" = 1 ]; then
  say "Starting (make start)"
  run "make -C \"$TARGET\" start"
  [ ! -f "$BUNDLE/node-images.tar" ] || run "\"$TARGET/deploy/offline/import-node-packages.sh\" --wait 180 || echo 'Node packages not registered yet — run $TARGET/deploy/offline/import-node-packages.sh (set OMP_USER/OMP_PASSWORD if the admin password was changed)'"
  echo; echo "Done: http://localhost:8000"
elif [ "${OMP_FROM_WIZARD:-0}" != 1 ]; then
  cat <<EOM

Installation complete. Next steps:
  cd $TARGET && make start        # then in the browser: http://localhost:8000
  $TARGET/deploy/offline/import-node-packages.sh    # once after the first start: registers Auto-Untertitel etc. (models included)
  First start: create an admin right away (Administration → Users) — docs/INSTALLATION.md §2.
  Guide/troubleshooting: docs/betrieb/OFFLINE-INSTALLATION.md
EOM
fi
