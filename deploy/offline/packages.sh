# Laufzeit-Pakete des Offline-Pakets (OHNE -dev/Compiler) — eine Quelle für make-offline-bundle.sh und rocky-inside.sh.
# shellcheck shell=sh disable=SC2034
RUNTIME_PKGS_apt="bubblewrap liblilv-0-0 podman uidmap slirp4netns make curl openssl ca-certificates tar zip unzip iproute2 netcat-openbsd keepalived
 gstreamer1.0-tools gstreamer1.0-plugins-base gstreamer1.0-x gstreamer1.0-plugins-good gstreamer1.0-plugins-bad gstreamer1.0-plugins-ugly
 gstreamer1.0-libav gstreamer1.0-nice ffmpeg gstreamer1.0-wpe libwpebackend-fdo-1.0-1"

# dnf (Rocky/RHEL): kein "curl" in der Liste — Rocky bringt curl-minimal mit, das mit "curl" kollidiert. Namen aus Rocky AppStream/CRB + EPEL.
# Ohne RPM Fusion fehlen x264/x265/libav. webrtcbin und srtsink/srtsrc liefert Rocky nicht: Paket omp-gst-plugins (build-gst-plugins.sh).
# Das WPE-Plugin (wpesrc) gibt es unter Rocky nicht: OGraf läuft dort als Container-Paket. newt = whiptail (Installationsassistent).
RUNTIME_PKGS_dnf="bubblewrap lilv-libs podman shadow-utils slirp4netns make openssl ca-certificates tar zip unzip zstd iproute nmap-ncat python3 newt chrony linuxptp keepalived
 gstreamer1 gstreamer1-plugins-base gstreamer1-plugins-base-tools gstreamer1-plugins-good gstreamer1-plugins-bad-free gstreamer1-plugins-ugly-free libnice-gstreamer1
 gstreamer1-plugin-openh264 libwpe wpebackend-fdo rdma-core libfabric"
RUNTIME_PKGS_dnf_rpmfusion="gstreamer1-plugin-libav gstreamer1-plugins-ugly gstreamer1-plugins-bad-freeworld ffmpeg x264-libs"
