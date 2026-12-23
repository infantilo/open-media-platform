#!/bin/sh
# Lädt das Personen-Netz für den Node omp-virtual-studio (Betriebsart „Ohne Wand“) nach data/virtual-studio/. Rund 250 KB, Apache-2.0
# (THIRD-PARTY-NOTICES.md). Feste Fassung mit Prüfsumme; eine andere Datei wird verworfen. Ohne Netz: die Datei von Hand ablegen.
#
#   sh deploy/virtual-studio/fetch-model.sh [Zielordner]
set -eu
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
DIR="${1:-$ROOT/data/virtual-studio}"
FILE="$DIR/selfie_segmenter_landscape.tflite"
SHA=490e9ea734313e0de10fa0cd9e3c6133e36ea4db2b7a49bde9ef019f72796b8e
ok() { [ -s "$1" ] && [ "$(sha256sum "$1" | cut -d' ' -f1)" = "$SHA" ]; }

if ok "$FILE"; then echo "Modell schon vorhanden: $FILE"; exit 0; fi
mkdir -p "$DIR"
trap 'rm -f "$FILE.part"' EXIT
for url in \
  "https://huggingface.co/litert-community/MediaPipe-ImageSegmenter-Selfie-Landscape/resolve/f04c07a5598479d0b03c796c0806329e9fab4082/selfie_segmenter_landscape.tflite" \
  "https://storage.googleapis.com/mediapipe-models/image_segmenter/selfie_segmenter_landscape/float16/1/selfie_segmenter_landscape.tflite"; do
  if curl -fsSL --retry 2 --max-filesize 5000000 -o "$FILE.part" "$url" && ok "$FILE.part"; then
    mv "$FILE.part" "$FILE"
    echo "Modell abgelegt: $FILE"
    exit 0
  fi
  echo "nicht geladen oder falsche Prüfsumme: $url" >&2
done
exit 1
