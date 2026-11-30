#!/bin/sh
# Legt Vorlagen, Positivliste und (optional) zusätzliche Plugin-Dateien in den Build-Kontext.
#   OMP_GST_PLUGINS_DIR=<Ordner mit *.so>  baut sie nach /opt/gst-plugins ein; ihre Elemente müssen zusätzlich erlaubt werden.
set -eu
here="$(dirname "$0")"
mkdir -p "$1/plugins"
cp "$here/entrypoint.sh" "$here/allow.json" "$1/"
cp -R "$here/templates" "$1/"
if [ -n "${OMP_GST_PLUGINS_DIR:-}" ]; then
  cp -a "$OMP_GST_PLUGINS_DIR"/. "$1/plugins/"
fi
