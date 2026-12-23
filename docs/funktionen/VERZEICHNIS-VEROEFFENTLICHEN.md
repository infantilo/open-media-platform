# Ein Funktionsverzeichnis veröffentlichen

*[English](PUBLISH-A-DIRECTORY.md)*. Für die Betreuer eines öffentlichen, firmeninternen oder privaten Verzeichnisses. Der fertige Inhalt liegt in
[`deploy/function-directory/`](../../deploy/function-directory/README.de.md).

## Öffentlich über GitHub (kostenlos)

Voraussetzung: der Stand von OpenMediaPlatform mit dem Ordner `functiondirectory/` ist auf GitHub gepusht; die Workflows holen das Prüfwerkzeug von dort.

1. Auf GitHub ein leeres **öffentliches** Repository anlegen, Name frei. (GitHub Pages ist im kostenlosen Tarif nur für öffentliche Repositorys verfügbar.)
2. Darin **Settings › Pages › Build and deployment › Source: GitHub Actions** wählen, damit der erste Lauf veröffentlichen kann.
3. Inhalt kopieren (mit dem versteckten Ordner `.github`) und pushen:
   ```
   git clone https://github.com/<owner>/<repository>.git && cd <repository>
   cp -r <openmediaplatform>/deploy/function-directory/. .
   git add -A && git commit -m "Function directory" && git push origin HEAD:main
   ```
4. Eine Lizenz für die Einträge wählen und als `LICENSE` ablegen. Die Entscheidung gilt nur für die Beschreibungen, nicht für die Funktionen.
5. Unter **Settings › Branches** den Branch `main` schützen: Pull Request Pflicht, Prüfung `check` muss bestehen.
6. Nach dem Lauf „Publish directory“ gibt es `https://<owner>.github.io/<repository>/index.json`. Diese Adresse in OMP als Quelle hinzufügen oder am Orchestrator
   mit `OMP_FUNCTION_DIRECTORIES` vorgeben.

Die mitgelieferten Beispiele tragen `confirmedByAuthor: false`. Vor einer Veröffentlichung sollte der Autor gefragt werden, ob er gelistet werden möchte.

## Eigener Webserver, firmenintern oder ohne Internet

```
cd functiondirectory && go build -o omp-directory ./cmd/omp-directory
./omp-directory check -online <ordner>              # -internal für Image-Registries im eigenen Netz
./omp-directory build -o <webordner> <ordner>       # index.json und index.html, beliebiger Webserver
./omp-directory pack  -o <usb-ordner> <ordner>      # zusätzlich die Images, für Standorte ohne Internet
```

Für die Weitergabe der Images gelten die Lizenzen der Autoren (z. B. Quellangebot bei GPL); `pack` schreibt sie in `NOTICE.txt`.
