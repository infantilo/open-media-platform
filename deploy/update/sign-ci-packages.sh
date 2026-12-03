#!/bin/sh
# Holt die in GitHub Actions gebauten, UNSIGNIERTEN Update-Pakete, signiert sie lokal und prüft sie.
# Der private Schlüssel verlässt diesen Rechner nicht. Aufruf: make update-sign [RUN=<Lauf-ID>] [PUBLISH=1]
set -eu
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"
KEY="${UPDATE_KEY:-$HOME/.omp-update/update-signing.key}"
PUB="$(dirname "$KEY")/update-trusted.pub"
die() { echo "FEHLER: $*" >&2; exit 1; }
command -v gh >/dev/null || die "gh (GitHub CLI) fehlt"
[ -f "$KEY" ] || die "Signaturschlüssel $KEY fehlt"
[ -f "$PUB" ] || die "öffentlicher Schlüssel $PUB fehlt"

RUN="${RUN:-}"
[ -n "$RUN" ] || RUN="$(gh run list --workflow update-bundle.yml --status success --limit 1 --json databaseId -q '.[0].databaseId')"
[ -n "$RUN" ] || die "kein erfolgreicher Lauf von update-bundle.yml gefunden"
info="$(gh run view "$RUN" --json headSha,headBranch,conclusion,workflowName -q '[.headSha,.headBranch,.conclusion,.workflowName]|@tsv')"
SHA="$(printf '%s' "$info" | cut -f1)"; BRANCH="$(printf '%s' "$info" | cut -f2)"
[ "$(printf '%s' "$info" | cut -f3)" = success ] || die "Lauf $RUN war nicht erfolgreich"
[ "$(printf '%s' "$info" | cut -f4)" = "Update-Paket" ] || die "Lauf $RUN ist kein Update-Paket-Lauf"
# Signiert wird nur, was aus main dieses Repositorys stammt und lokal bekannt ist.
[ "$BRANCH" = main ] || die "Lauf $RUN kommt vom Zweig '$BRANCH', nicht von main"
git fetch -q origin main
git merge-base --is-ancestor "$SHA" origin/main || die "Commit $SHA liegt nicht auf origin/main"

DIR="dist/ci/$RUN"
[ ! -e "$DIR" ] || die "$DIR existiert schon (dort liegen die Dateien dieses Laufs)"
mkdir -p "$DIR/in" "$DIR/signed"
gh run download "$RUN" --dir "$DIR/in"

echo "Lauf $RUN, Commit: $(git log -1 --format='%h %s' "$SHA")"
printf 'Diesen Stand signieren? [j/N] '
read -r answer
[ "$answer" = j ] || die "abgebrochen"

version=""
for f in "$DIR"/in/*/*-unsigned.tar.gz; do
  [ -f "$f" ] || die "keine Pakete im Lauf"
  (cd "$(dirname "$f")" && sha256sum -c --quiet "$(basename "$f").sha256")
  name="$(basename "$f" -unsigned.tar.gz)"
  out="$ROOT/$DIR/signed/$name.tar.gz"
  (cd tools/update-bundle && go run . sign -key "$KEY" -expect-commit "$SHA" -out "$out" "$ROOT/$f")
  (cd tools/update-bundle && go run . verify -pub "$PUB" "$out" | head -1)
  (cd "$DIR/signed" && sha256sum "$name.tar.gz" > "$name.tar.gz.sha256")
  cp "$(dirname "$f")/$name.sbom.cdx.json" "$DIR/signed/"
  version="${name#omp-update-}"; version="${version%%-*}"
done
echo "Signierte Pakete: $DIR/signed/"
if [ "${PUBLISH:-}" = 1 ]; then
  gh release create "update-$version" --draft --target "$SHA" --title "Update-Paket $version" \
    --notes "Signierte Update-Pakete $version. Das Paket passend zur Distribution des Servers wählen." "$DIR"/signed/*
  echo "Release-ENTWURF angelegt; veröffentlicht wird er erst von dir (GitHub → Releases)."
fi
