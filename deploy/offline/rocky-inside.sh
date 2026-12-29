#!/usr/bin/env bash
# LÄUFT IM WEGWERF-CONTAINER (Rocky Linux 9 oder 10), gestartet von make-rocky-bundle.sh oder der CI (rocky10.yml) — nicht von Hand ausführen.
# Baut OMP gegen die Rocky-Bibliotheken (Rocky-glibc und -GStreamer) und erzeugt das Offline-Paket.
# Eingänge (read-only): /in/repo (Quellen, git), /in/ui-dist (gebautes UI), /in/images (save-images.sh-Ausgabe)
# Ausgang: /out  Arbeitsplatz: /work (benanntes Volume, vom Host danach gelöscht)
set -euo pipefail
J="${OMP_BUILD_JOBS:-2}"
say() { printf '\n\033[1m==> [build] %s\033[0m\n' "$*"; }
RPMFUSION="${OMP_RPMFUSION:-0}"

if [ -f /etc/debian_version ]; then # nur für Update-Pakete der CI (OMP_UPDATE_VERSION), nicht fürs Offline-Paket
say "Debian: Entwicklungspakete"
export DEBIAN_FRONTEND=noninteractive
apt-get -o Acquire::Retries=5 update -qq
apt-get -o Acquire::Retries=5 install -y -qq --no-install-recommends \
  build-essential cmake ninja-build bison flex clang libclang-dev pkg-config git curl ca-certificates zip unzip tar xz-utils python3 \
  autoconf automake libtool libssl-dev zlib1g-dev libglib2.0-dev libgstreamer1.0-dev libgstreamer-plugins-base1.0-dev \
  libgstreamer-plugins-bad1.0-dev libnice-dev libopus-dev libasound2-dev >/dev/null
export HOME=/work; mkdir -p /work; cd /work # MXL-Preset erwartet vcpkg unter $HOME/vcpkg
export CARGO_HOME=/work/cargo RUSTUP_HOME=/work/rustup
else

say "Rocky: Entwicklungspakete (BaseOS/AppStream + CRB + EPEL)"
dnf -y -q install epel-release dnf-plugins-core
dnf config-manager --set-enabled crb
if [ "$RPMFUSION" = 1 ]; then
  dnf -y -q install "https://mirrors.rpmfusion.org/free/el/rpmfusion-free-release-$(rpm -E %rhel).noarch.rpm"
fi
dnf -y -q install --setopt=install_weak_deps=False \
  gcc gcc-c++ make pkgconf-pkg-config cmake ninja-build bison flex clang clang-devel git curl zip unzip tar xz findutils which \
  openssl-devel zlib-devel createrepo_c rpm-sign \
  gstreamer1-devel gstreamer1-plugins-base-devel gstreamer1-plugins-bad-free-devel libnice-devel glib2-devel libfabric-devel rdma-core-devel \
  python3 zstd
# alle Repository-Schlüssel importieren: make-offline-bundle.sh prüft damit die Signatur jedes geladenen RPMs
rpm --import /etc/pki/rpm-gpg/RPM-GPG-KEY-* 2>/dev/null || true

export HOME=/work; mkdir -p /work; cd /work

say "Fehlende GStreamer-Plugins (webrtc, srt) als RPM bauen und alle benötigten Elemente prüfen"
bash /in/repo/deploy/offline/build-gst-plugins.sh /work/extra-rpms
OMP_RPMFUSION="$RPMFUSION" bash /in/repo/deploy/offline/check-gst-elements.sh /work/extra-rpms
export CARGO_HOME=/work/cargo RUSTUP_HOME=/work/rustup
fi
if ! command -v cargo >/dev/null; then
  say "Rust-Toolchain (rustup)"
  curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | RUSTUP_INIT_SKIP_PATH_CHECK=yes HOME=/root sh -s -- -y --profile minimal
fi
export PATH="$CARGO_HOME/bin:/work/go/bin:$PATH"
GOVER="$(sed -n 's/^go \([0-9.]*\).*/\1/p' /in/repo/orchestrator/go.mod | head -1)"
if [ ! -x /work/go/bin/go ]; then
  say "Go $GOVER"
  curl -fsSL "https://go.dev/dl/go${GOVER}.linux-amd64.tar.gz" | tar -C /work -xzf -
fi

say "Quellen nach /work/src (Repo-Stand inkl. ungetrackter Dateien, ohne Build-Ausgaben)"
git config --global --add safe.directory /in/repo
mkdir -p /work/src
(cd /in/repo && git ls-files -z --cached --others --exclude-standard | tar --null -T - -cf -) | tar -C /work/src -xf -
cp -a /in/repo/.git /work/src/.git
git config --global --add safe.directory /work/src # Kopie gehört in der CI einem anderen Benutzer
mkdir -p /work/src/ui && cp -a /in/ui-dist /work/src/ui/dist
cd /work/src

say "MXL (libmxl) bauen — portables CPU-Ziel x86-64-v2"
export VCPKG_ROOT=/work/vcpkg MXL_TARGET_ARCH=x86-64-v2 MXL_BUILD_JOBS="$J"
# Debian 12 hat nur libfabric 1.17, libmxl-fabrics braucht 2.x. Das Update-Paket liefert die Bibliothek nicht mit (der
# Gateway-Node lädt die auf dem Server vorhandene), deshalb dort nicht bauen.
[ -f /etc/debian_version ] || export MXL_FABRICS=1
nice -n 19 bash deploy/dev/install-mxl.sh
[ -z "${MXL_FABRICS:-}" ] || [ -e third_party/mxl/build/Linux-GCC-Release/lib/fabrics/ofi/libmxl-fabrics.so ] || { echo "FEHLER: libmxl-fabrics.so nicht gebaut (Fabrics-Gateways liefen nicht)" >&2; exit 1; }

if [ -n "${OMP_UPDATE_VERSION:-}" ]; then # Build-Stempel der Node-Binaries
  export OMP_BUILD_VERSION="$OMP_UPDATE_VERSION" OMP_BUILD_COMMIT OMP_BUILD_AT
  OMP_BUILD_COMMIT="$(git -C /work/src rev-parse --short HEAD)"; OMP_BUILD_AT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
fi

say "Go-Binaren"
[ ! -d /in/gomod ] || export GOPROXY="file:///in/gomod,https://proxy.golang.org,direct"
mkdir -p bin
# Modul-Downloads mit Wiederholung (kurze Netzabbrüche kippen sonst den stundenlangen Lauf)
for d in orchestrator supervisor host-agent mcp; do
  for t in 1 2 3 4 5; do (cd "$d" && go mod download) && break || { echo "go mod download ($d) Versuch $t fehlgeschlagen"; sleep 10; }; done
done
(cd orchestrator && nice -n 19 go build -ldflags "$(bash ../deploy/offline/go-ldflags.sh .. orchestrator)" -o ../bin/omp-orchestrator .)
(cd supervisor && nice -n 19 go build -o ../bin/omp-supervisor .)
(cd host-agent && nice -n 19 go build -ldflags "$(bash ../deploy/offline/go-ldflags.sh .. host-agent)" -o ../bin/omp-host-agent .)
(cd mcp && CGO_ENABLED=0 nice -n 19 go build -trimpath -o ../bin/omp-mcp .)

say "Rust-/Go-Nodes (make nodes; ohne Debug-Info und ohne inkrementelle Zwischenstände: spart Platz)"
export CARGO_PROFILE_DEV_DEBUG=0 CARGO_INCREMENTAL=0 CARGO_BUILD_JOBS="$J"
# deploy/dev/mxl.env liefert LD_LIBRARY_PATH für die Build-Schritte, die libmxl brauchen
# shellcheck disable=SC1091
. deploy/dev/mxl.env
# Das Paket braucht ALLE Binaries als Release (make nodes baut die Nicht-Medien-Nodes nur als Debug): ganzer Workspace in einem Lauf
(cd nodes && nice -n 19 cargo build --release --workspace --bins)
mkdir -p nodes/target/release
# Liste aus dem Makefile, damit ein neuer Go-Node hier nicht vergessen wird (22.12.: omp-newscut fehlte, Bau brach ab)
GO_NODES="$(sed -n 's/^GO_NODES := //p' Makefile)"
[ -n "$GO_NODES" ] || { echo "GO_NODES im Makefile nicht gefunden" >&2; exit 1; }
for n in $GO_NODES; do (cd "nodes/$n" && nice -n 19 go build -o "../target/release/$n" .); done

if [ -n "${OMP_UPDATE_VERSION:-}" ]; then # Update-Paket OHNE Signatur; signiert wird lokal (make update-sign)
  say "Update-Paket $OMP_UPDATE_VERSION (unsigniert, $OMP_DISTRO)"
  # Zwei Pakete: erst das Basispaket (Version V, ohne Nodes; nimmt auch ein alter Supervisor an), dann das volle (V.1).
  # Das volle verlangt per -min-from mindestens den ersten Stand mit nachsichtigem Supervisor.
  pack() { # Version, Namenszusatz, UPDATE_BASE, weitere Argumente
    make -o ui -o nodes update-bundle UPDATE_VERSION="$1" UPDATE_UNSIGNED=1 UPDATE_BASE="$3" \
      UPDATE_BUNDLE_ARGS="-distro $OMP_DISTRO $4 ${OMP_ROLLING_SAFE:+-rolling-safe}"
    name="omp-update-$1$2-$OMP_DISTRO"
    cp "dist/omp-update-$1.tar.gz" "/out/$name-unsigned.tar.gz"
    cp "dist/omp-update-$1.sbom.cdx.json" "/out/$name.sbom.cdx.json"
    (cd /out && sha256sum "$name-unsigned.tar.gz" > "$name-unsigned.tar.gz.sha256")
  }
  pack "$OMP_UPDATE_VERSION" -basis 1 ""
  pack "$OMP_UPDATE_VERSION.1" "" "" "-min-from $(cat deploy/update/min-from-version)"
  exit 0
fi

if [ "${OMP_BUILD_ONLY:-0}" = 1 ]; then # CI (.github/workflows/rocky10.yml): nur prüfen, dass alles baut
  say "Nur Build geprüft (OMP_BUILD_ONLY=1), kein Paket"
  exit 0
fi

say "Offline-Paket"
OMP_COMMIT="$(git -C /in/repo rev-parse --short HEAD)"; export OMP_COMMIT
[ -z "$(git -C /in/repo status --porcelain --untracked-files=no)" ] || export OMP_DIRTY=-dirty
args=(--skip-build --images-dir /in/images --out /out --no-plugin --extra-rpms /work/extra-rpms)
[ "$RPMFUSION" != 1 ] || args+=(--with-rpmfusion)
nice -n 19 bash deploy/offline/make-offline-bundle.sh "${args[@]}"
