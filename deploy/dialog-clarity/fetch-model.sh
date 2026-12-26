#!/bin/sh
# Lädt das Sprachmodell (DeepFilterNet 3, rund 8 MB, MIT oder Apache-2.0, THIRD-PARTY-NOTICES.md) für den Node
# omp-dialog-clarity nach data/dialog-clarity/. Feste Fassung mit Prüfsumme. Ohne Netz: die Datei von Hand ablegen.
# Ohne Modell arbeitet der Node mit getrennten Spuren und dem Filterweg.
#
#   sh deploy/dialog-clarity/fetch-model.sh [Zielordner]
set -eu
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
DIR="${1:-$ROOT/data/dialog-clarity}"
FILE="$DIR/DeepFilterNet3_onnx.tar.gz"
SHA=c94d91f70911001c946e0fabb4aa9adc37045f45a03b56008cb0c8244cb63616
ok() { [ -s "$1" ] && [ "$(sha256sum "$1" | cut -d' ' -f1)" = "$SHA" ]; }

if ok "$FILE"; then echo "Modell schon vorhanden: $FILE"; exit 0; fi
mkdir -p "$DIR"
trap 'rm -f "$FILE.part"' EXIT
url="https://raw.githubusercontent.com/Rikorose/DeepFilterNet/7b14b895fe7fc42cab72b4a4c1e49c982bd6404b/models/DeepFilterNet3_onnx.tar.gz"
if curl -fsSL --retry 2 --max-filesize 20000000 -o "$FILE.part" "$url" && ok "$FILE.part"; then
  mv "$FILE.part" "$FILE"
  echo "Modell abgelegt: $FILE"
  exit 0
fi
echo "nicht geladen oder falsche Prüfsumme: $url" >&2
exit 1
