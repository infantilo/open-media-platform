#!/usr/bin/env bash
# LÄUFT IM ROCKY-BUILD-CONTAINER: Rocky liefert in gst-plugins-bad weder webrtcbin noch srtsink/srtsrc noch decklink. Hier werden genau diese
# Plugins aus den GStreamer-Quellen in DERSELBEN Version wie das Distributionspaket gebaut und als RPM "omp-gst-plugins" verpackt
# (sauber installier- und entfernbar, keine Umgebungsvariablen nötig). Voraussetzung: EPEL + CRB aktiv.
#   build-gst-plugins.sh AUSGABEVERZEICHNIS
set -euo pipefail
OUT="${1:?Ausgabeverzeichnis angeben}"; mkdir -p "$OUT"; OUT="$(cd "$OUT" && pwd)"
dnf -y -q install --setopt=install_weak_deps=False gcc gcc-c++ libatomic meson ninja-build pkgconf-pkg-config xz curl rpm-build \
  gstreamer1-devel gstreamer1-plugins-base-devel gstreamer1-plugins-bad-free-devel libnice-devel libsrtp-devel glib2-devel srt-devel openssl-devel
V="$(rpm -q --qf '%{version}' gstreamer1-plugins-bad-free)"
W="$(mktemp -d)"; trap 'rm -rf "$W"' EXIT; cd "$W"
URL="https://gstreamer.freedesktop.org/src/gst-plugins-bad/gst-plugins-bad-$V.tar.xz"
curl -fsSL --retry 3 -O "$URL"
curl -fsSL --retry 3 "$URL.sha256sum" | sha256sum -c -
tar xf "gst-plugins-bad-$V.tar.xz"; cd "gst-plugins-bad-$V"
meson setup b -Dauto_features=disabled -Dwebrtc=enabled -Ddtls=enabled -Dsrtp=enabled -Dsctp=enabled -Dsrt=enabled -Ddecklink=enabled >meson.log 2>&1 || { tail -30 meson.log; exit 1; }
ninja -C b -j "${OMP_BUILD_JOBS:-2}" >ninja.log 2>&1 || { tail -30 ninja.log; exit 1; }
S="$W/files"; mkdir -p "$S"
cp b/ext/webrtc/libgstwebrtc.so b/ext/srt/libgstsrt.so b/sys/decklink/libgstdecklink.so "$S/"
cp -a b/gst-libs/gst/webrtc/nice/libgstwebrtcnice-1.0.so.0* "$S/"; rm -rf "$S"/*.p
cp COPYING "$S/COPYING"
cat > "$W/omp-gst-plugins.spec" <<SPEC
Name:     omp-gst-plugins
Version:  $V
Release:  1%{?dist}
Summary:  GStreamer WebRTC, SRT and DeckLink plugins for OpenMediaPlatform
License:  LGPL-2.0-or-later
URL:      https://gstreamer.freedesktop.org
Requires: gstreamer1-plugins-bad-free%{?_isa} >= $V
Requires: libnice-gstreamer1%{?_isa}
Requires: srt-libs%{?_isa}
%global debug_package %{nil}
%description
webrtcbin, srtsrc, srtsink and the decklink elements (need Blackmagic Desktop Video at runtime), built from the unmodified gst-plugins-bad $V sources.
%install
mkdir -p %{buildroot}%{_libdir}/gstreamer-1.0 %{buildroot}%{_datadir}/licenses/%{name}
cp $S/libgstwebrtc.so $S/libgstsrt.so $S/libgstdecklink.so %{buildroot}%{_libdir}/gstreamer-1.0/
cp -a $S/libgstwebrtcnice-1.0.so.0* %{buildroot}%{_libdir}/
cp $S/COPYING %{buildroot}%{_datadir}/licenses/%{name}/
%files
%{_libdir}/gstreamer-1.0/libgstwebrtc.so
%{_libdir}/gstreamer-1.0/libgstsrt.so
%{_libdir}/gstreamer-1.0/libgstdecklink.so
%{_libdir}/libgstwebrtcnice-1.0.so.0*
%license %{_datadir}/licenses/%{name}/COPYING
SPEC
rpmbuild -bb --define "_topdir $W/rpmbuild" "$W/omp-gst-plugins.spec" >rpm.log 2>&1 || { tail -30 rpm.log; exit 1; }
cp "$W"/rpmbuild/RPMS/*/omp-gst-plugins-*.rpm "$OUT/"
ls -1 "$OUT"
