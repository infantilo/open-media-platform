# Ein Orchestrator-Modul schreiben

Domänenfunktionen (Playout, Audio-Ausgabe, Cloud, …) sind **Module**: Sie melden sich bei einer Registry im Orchestrator an, statt
dass der Kern sie beim Namen kennt (`ARCHITECTURE.md` §28, `docs/entwuerfe/ENTWURF-MODULE.md`). Dieses Dokument zeigt, wie man eines schreibt.
Vorbilder im Repo: `internal/modules/cloud` (Routen, Hintergrundjob, Konfiguration), `internal/modules/audiorules` (kleines Modul mit
Admin-Untertab), `internal/modules/playout` (großes Modul mit eigenen Stores, Metriken und Beobachter).

## 1. Das Gerüst (Go)

```go
package mymodule

type Module struct{}

func (*Module) Name() string { return "mymodule" }           // [a-z0-9-], eindeutig; steht in OMP_MODULES_DISABLE

func (*Module) Mount(r module.Routes, d module.Deps) error {
    // Rechtepflicht je Route ausschreiben — nicht über Variablen (auch das Routentabellen-Werkzeug liest sie so)
    r.Handle("GET /api/v1/mymodule/items", module.Authenticated(), listItems(d.DB))
    r.Handle("POST /api/v1/mymodule/items", module.Verb(authz.VerbConfigure), createItem(d.DB, d.Audit))
    return nil
}
```

Anmelden: ein Eintrag in `registerModules` (`orchestrator/modules.go`). Ein Modul **weglassen** heißt, diese Zeile zu entfernen; **zur Laufzeit
abschalten** geht mit `OMP_MODULES_DISABLE=mymodule` (Routen antworten dann 404, der Tab fehlt, der Kern läuft unverändert).

Rechtepflicht: `module.Anonymous()` (nur für bewusst offene Endpunkte), `module.Authenticated()`, `module.Verb(v)` (global), `module.VerbOnNode(v)`.
Den angemeldeten Nutzer liefert `module.User(r)` / `module.Actor(r)`.

## 2. Optionale Fähigkeiten (implementieren, was man braucht)

| Schnittstelle | Zweck |
|---|---|
| `Migrator` (`Migrations() []Migration`) | eigene Tabellen; Versionen lückenlos ab 1, einmalig angewendet (`module_migrations`), nie nachträglich ändern |
| `Starter` (`Start(ctx, d) error`) | Hintergrundjobs; läuft **nur auf dem Raft-Leader** und wird bei Führungsverlust abgebrochen (`ctx`) |
| `UIProvider` (`UI() []UITab`) | Oberfläche: Tab der Hauptleiste (`placement: "main"`) oder Admin-Untertab (`"admin:<gruppe>"`) |
| `MetricsProvider` (`WriteMetrics(w)`) | Zeilen für `GET /metrics` |

Fehler im Modul sind **isoliert**: scheitert `Mount`/`Start`/die Migration (auch durch Panik), steht das Modul als `failed` in
`GET /api/v1/modules`, der Kern läuft weiter.

## 3. Was ein Modul vom Kern bekommt (`module.Deps`)

`DB`, `Audit` (Domänen-Audit), `Settings` (Schlüssel/Wert), `Actor`, `Hosts`, `HostMetrics`, `Instances`, `Placement`, `Hooks`.
Braucht ein Modul mehr, wächst `Deps` **nicht** um den halben Kern: Dienste, die nur dieses Modul braucht, übergibt `main.go` dem
Konstruktor (`playout.New(&Services{…})`), jeweils als schmale Schnittstelle im Modul.

**Beobachtungspunkte** statt Sonderfällen im Kern: `d.Hooks.OnNodeMethod(namen, fn)` ruft `fn` nach einem erfolgreichen
Methodenaufruf an einer Node (der Kern liest den Körper nur, wenn ein Beobachter den Namen kennt; ein Beobachter kann den Aufruf nie
beeinflussen). Der Workflow-Dienst hat `RegisterRoleEnvHook` und `RegisterControlPlaneType` (siehe `playout.Register`).

## 4. Oberfläche (TypeScript)

```
ui/modules/mymodule/
  index.ts          // import "./register.ts"; import "./my-view.ts";   — Reihenfolge wichtig
  register.ts       // addMessages("de", messages.de); addMessages("en", messages.en);
  messages.ts       // Texte des Moduls (nicht im Kern-Wörterbuch)
  my-view.ts        // Custom Element; importiert NUR aus "../host.ts" (t, apiFetch, whoami, showToast, confirmDialog, …)
  my-logic.ts, my-logic_test.ts, test-setup.ts
```

`make ui` bündelt jedes `ui/modules/*/index.ts` zu `ui/dist/modules/<name>.js`. Das Go-Modul nennt es im Manifest
(`UITab{Element: "omp-my-view", Bundle: "/dist/modules/mymodule.js", Label: {de, en}, After: "hosts"}`); die Shell lädt es dynamisch.
`host.ts` greift auf die Singletons der Shell (`globalThis.__omp`) zu — ein Bundle bündelt **keine** zweite Kopie von Sprache oder
Verbindungsüberwachung. Tests: `test-setup.ts` ruft `installHost(messages)` aus `ui/modules/testing.ts` und wird **zuerst** importiert
(manche Logik übersetzt schon beim Laden).

## 5. Absicherung beim Umzug / bei neuen Routen

`go test ./cmd/routetable` vergleicht alle Routen (Methode, Pfad, Rechtepflicht, Domäne) gegen
`cmd/routetable/testdata/routes.golden.json`. Eine **absichtlich** neue Route aktualisiert die Datei:

```
cd orchestrator && go run ./cmd/routetable -strip-source > cmd/routetable/testdata/routes.golden.json
```

Beim Verschieben bestehender Funktionen muss die Tabelle **unverändert** bleiben — das ist der Nachweis „kein Verhaltensunterschied“.
Außerdem prüfen: `go list -deps ./internal/httpapi | grep modules` darf nichts liefern (der Kern kennt keine Module).

## 6. Grenzen (Stufe 1)

Module laufen im selben Prozess und derselben Datenbank wie der Orchestrator; es gibt kein Laden zur Laufzeit (Go kann das nicht
brauchbar). Soll eine Funktion außerhalb dieses Prozesses laufen, ist sie ein Dienst (Abschnitt 7).

## 7. Dienst statt Modul (Kapitel 48)

Ein Modul läuft im Orchestrator-Prozess. Soll eine Fachfunktion **nicht** dort laufen (eigener Release, eigene Abhängigkeiten,
Absturz-Isolation), ist sie ein **Dienst in einem Node**; das Modul `extsvc` ist das generische Gateway davor. Beispiel:
`nodes/omp-intercom` (`src/service.rs`, `src/admin.rs`).

1. **Manifest:** `GET /service.json` am Node (ohne Anmeldung): `name`, `base` (Pfadpräfix, z. B. `/service`), `features`
   (IDs müssen mit `<name>.` beginnen), `routes` (`method`, `path` mit `{platzhalter}`, `features` — eines genügt; ohne Recht
   ist die Route ungültig), optional `ui` (Admin-Tabs, wie `UITab`), `tiles`, `metrics`, `import`, `backup`. Ein ungültiges
   Manifest wird abgelehnt. Für Medien und Vollmacht (Kap. 121, `docs/contracts/CONTRACT-NEWSCUT.md` §4): je Route `maxBody`
   (Upload-Streaming; bei GET `-1` = Antwort ohne Zeitgrenze) und `delegate` (Plattform-Routen, die der Dienst im Namen der Person
   aufrufen will, nur aus der Freigabeliste der Plattform). Teilabrufe (`Range`) laufen immer durch; für `<video>`/`<img>` stellt
   `POST /api/v1/ext/<name>/_media-url` eine befristete Adresse aus.
2. **Aufruf:** Browser → `/api/v1/ext/<name>/<pfad>` → Gateway prüft Anmeldung und Funktionsrecht → Node `<base><pfad>` mit den
   Headern `X-OMP-Service-Token`, `X-OMP-User`, `X-OMP-Groups`, `X-OMP-Features` (die Rechte der Person aus den Rechten des
   Dienstes), `X-OMP-Request-Host`, `X-OMP-Node-Base`. **Der Node vertraut ihnen nur bei richtigem Token** (`OMP_SERVICE_TOKEN`,
   vom Launcher gesetzt) und gibt sonst 401/403.
   Routen dürfen am Ende einen Rest-Pfad fangen: `GET /media/{name...}` passt auf `/media/a/b/c` (nur als letztes Segment).
3. **Audit:** Antwort-Header `X-OMP-Audit` = URL-kodiertes JSON `{"object","action","details"}`; das Gateway schreibt den Eintrag
   mit dem Nutzernamen (nur bei Erfolg).
4. **Daten:** der Dienst hält seine Daten selbst (Datei). Mit `backup` holt das Gateway regelmäßig eine Kopie in die Datenbank
   (Datensicherung des Orchestrators); meldet der Dienst `import.importable` (leer), spielt es die Kopie per `import.path` ein,
   sonst einmalig die Altdaten unter `import.settings_key`.
5. **Oberfläche:** das Bundle bleibt in `ui/modules/<name>` (gebaut nach `ui/dist/modules`) und ruft `/api/v1/ext/<name>/…`.
6. **Grenzen:** je Dienstname wird der erste laufende Node (nach ID) benutzt; ohne laufenden Node antwortet das Gateway 503, Rechte,
   Tabs und Kacheln bleiben aber bekannt. Anfragekörper sind auf 1 MiB begrenzt, außer die Route erlaubt mit `maxBody` mehr (bis 2 GiB, gestreamt).

### Typ und Rollen (Kapitel 49)

Damit ein Dienst **austauschbar** ist, meldet er im Manifest `kind` (Diensttyp, z. B. `intercom`) und je Route eine `role`. Die
Tabelle der Typen steht in `orchestrator/internal/modules/extsvc/contracts.go`, die Beschreibung in `docs/contracts/CONTRACT-<TYP>.md`
(z. B. `CONTRACT-INTERCOM.md`). Für eigene Bild-/Tonmischer gilt `CONTRACT-MIXER-SETUP.md` (Einrichten aus den Channel-Vorgaben, Zustandssicherung). Das Manifest wird gegen den Vertrag geprüft; Clients suchen über `GET /api/v1/ext` (Typ, Rollen) und
kennen keinen Produktnamen. Eigene Oberfläche: Bundle-Name ohne `/` = Datei, die der Dienst unter `<base>/ui/<datei>` ausliefert.
Prüfen: `go run ./cmd/serviceconformance -node … -token …`.

## 8. Plätze und Anbieter

Austauschbare Fachfunktionen sind **Plätze** (Typ, z. B. `intercom`, `normalizer`): Beschriftung, Rechte der Kachel, Profile und
Anschluss-Rollen legt die Plattform fest (`orchestrator/internal/slots/defs.go`), ein **Anbieter** füllt den Platz. Anbieter sind
(a) ein eingebautes Modul, das `module.SlotProvider` (`Provides() []slots.Provision`) implementiert, (b) ein Dienst hinter dem Gateway
mit `kind` im Manifest (seine Profile werden aus den gemeldeten Rollen abgeleitet) und (c) ein Katalog-Node-Typ mit optionalem
Feld `provides` in `deploy/catalog.json`. `GET /api/v1/slots` zeigt Plätze, Anbieter und den abgeleiteten wirksamen Anbieter
(lesend). Bei mehreren Diensten eines Typs wählt der Betreiber mit `PUT /api/v1/slots/{type}/binding` den wirksamen (Speicher: Einstellung `slots.bindings`); `CallRole` und `/api/v1/slot/{type}/…` folgen der Wahl, ein nicht laufender gewählter Dienst ist ein Fehler, kein Ausweichen. Einen neuen Platz fügt man in `slots.Defs()` ein, der Sammler
bleibt unverändert.


### Einstellungen des Platzes

Platz-Einstellungen (Kern) stehen in `slots.Def.Settings` (`orchestrator/internal/slots/defs.go`); das Standardformular entsteht daraus ohne
eigenen UI-Code. Ein Dienst meldet die Rolle `settings.apply` (`PUT /settings`) und lehnt feldgenau mit `400 {"fields":{…}}` ab.
Eigene Felder tragen das Präfix `x-<name>` und werden vom Dienst geprüft. Ausführlich: `docs/contracts/CONTRACT-INTERCOM.md` §10.
