#!/bin/sh
# Eigene Vorlagen, Plugins und eine zusätzliche Positivliste liegen im Datenvolumen (/data); wer dort schreiben kann, ist
# Administrator des Rechners.
set -eu
mkdir -p /data/templates /data/plugins
if [ -f /data/allow.json ]; then
  OMP_GST_ALLOWLIST="${OMP_GST_ALLOWLIST:-}:/data/allow.json"
  export OMP_GST_ALLOWLIST
fi
exec /opt/omp/omp-gst "$@"
