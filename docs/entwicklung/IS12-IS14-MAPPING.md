# IS-12 / IS-14: Abbildung des nativen Formats (Kapitel 122)

Stand 2026-12-21. Umsetzung: `nodes/omp-node-sdk/src/ncp.rs` (Modell, IS-12-Nachrichten, IS-14-REST) und
`nodes/omp-node-sdk/src/wsserver.rs` (WebSocket, RFC 6455). Jeder Node, der das SDK nutzt, spricht beides, ohne eigenen Code.

## Normen und Versionen (Originaltext gelesen, specs.amwa.tv, 2026-12-21)

| Norm | Version | Verwendet für |
|---|---|---|
| AMWA IS-12 NMOS Control Protocol | v1.0.1 (Tag 25.07.2025) | WebSocket-Nachrichten, Abos, Benachrichtigungen |
| AMWA MS-05-02 NMOS Control Framework | v1.0.0 (Tag 12.09.2023) | Objektmodell, Klassen, Datentypen, Status |
| AMWA MS-05-01 NMOS Control Architecture | (nur Regeln für Klassen-Ids, Rollen) | Klassen-Id mit Autorenschlüssel |
| NMOS Control Feature Sets, „Device configuration“ | latest (ohne Versionsangabe) | `NcBulkPropertiesManager` |
| AMWA IS-14 NMOS Device Configuration | v1.0.0 (Tag 26.08.2025) | REST-Sicherung/-Wiederherstellung |
| AMWA BCP-002-01 Natural Grouping + Tag-Register `grouphint` | latest (ohne Versionsangabe) | Grouphint für Sender **und** Empfänger |

IS-14 ersetzt IS-12 nicht: IS-14 kennt keine Abos und keine Benachrichtigungen, es ist die HTTP-Schnittstelle zum Sichern,
Wiederherstellen und Lesen/Schreiben desselben Modells.

## Grundsatz

Das native Format (`descriptor.rs`: `parameters[]`, `methods[]`; HTTP `/descriptor.json`, `/params/…`, `/methods/…`) bleibt die
**einzige Quelle der Wahrheit**. Das MS-05-02-Modell wird bei jeder Anfrage aus Descriptor und `ParamStore` erzeugt. Es gibt
keinen zweiten Speicher, der auseinanderlaufen könnte; Orchestrator, Oberfläche, Stream Deck und MCP ändern nichts.

## Objektbaum

| OID | Rolle | Klasse | Klassen-Id |
|---|---|---|---|
| 1 | `root` | `NcBlock` | `[1,1]` |
| 2 | `DeviceManager` | `NcDeviceManager` | `[1,3,1]` |
| 3 | `ClassManager` | `NcClassManager` | `[1,3,2]` |
| 4 | `BulkPropertiesManager` | `NcBulkPropertiesManager` | `[1,3,3]` |
| 5 | `node` | `OmpNodeWorker` (von `NcWorker`) | `[1,2,0,1]` |

OIDs und Rollen sind fest und ändern sich nie (MS-05-02: Rollen eines Blocks ändern sich nicht). `[1,2,0,1]`: die Null ist der
Autorenschlüssel „ohne Organisations-ID“ (MS-05-02, Klassen-Ids); eine eigene Organisations-ID würde negiert eingetragen.

## Abbildung der Descriptor-Elemente

| Natives Format | MS-05-02 |
|---|---|
| `parameters[i]` (i ab 0) | Eigenschaft `3p(i+1)` von `OmpNodeWorker` |
| `methods[i]` | Methode `3m(i+1)` |
| `type: number`, `range {min,max}` | `NcFloat64` + `NcParameterConstraintsNumber {minimum, maximum}` |
| `type: boolean` / `string` | `NcBoolean` / `NcString` |
| `type: enum`, `range {values}` | erzeugter Enum-Datentyp `OmpEnum_<Name>`; auf dem Draht die **Zahl** (Index in `values`) |
| `readonly: true` | `isReadOnly: true`; `Set` liefert 405 `Readonly` |
| `unit` | **keine Entsprechung** (MS-05-02 hat kein Einheitenfeld); bleibt nur im nativen Descriptor |
| Methodenargument | `NcParameterDescriptor`; Aufruf per `arguments`-Objekt nach Namen |
| Methodenergebnis | `NcMethodResult` (nur Status; das native Format kennt keinen Rückgabewert) |
| Namen mit `.`, `-` usw. (`monitor.connectionStatus`) | `NcName` erlaubt nur Buchstaben, Ziffern, `_`: Sonderzeichen werden zu `_`, Kollisionen bekommen `_2` |

Eigenschafts-Ids hängen von der **Reihenfolge im Descriptor** ab. Ein Controller muss die Beschreibung (`GetControlClass`)
lesen und nicht Ids fest einbauen; ändert ein Node zur Laufzeit seine Parameterliste, verschieben sich die Ids.

Dazu kommen die Standardeigenschaften: `NcObject` 1p1–1p8 (`userLabel` 1p6 ist überall schreibbar, nur im Speicher),
`NcWorker.enabled` 2p1 (schreibbar, **ohne Wirkung** auf den Node), `NcDeviceManager` 3p1–3p10 (Gerätename aus `OMP_LABEL`,
Seriennummer aus `OMP_INSTANCE_ID`, `ncVersion` `v1.0.0`).

## IS-12

- **Anschluss:** `ws://<host>:<port>/x-nmos/ncp/v1.0`. Port frei gewählt, fest per `OMP_NCP_PORT`. Im IS-04-**Device** unter
  `controls[]` mit Typ `urn:x-nmos:control:ncp/v1.0` (IS-12: das Device trägt den Eintrag, nicht der Node).
- **Nachrichten:** `Command` (0) mit `commands[]` (`handle` 1–65535, `oid`, `methodId {level,index}`, `arguments`),
  `CommandResponse` (1) mit `responses[]`, `Notification` (2), `Subscription` (3), `SubscriptionResponse` (4), `Error` (5).
- **Methoden:** `Get`/`Set` (1m1/1m2), `GetSequenceItem`/`GetSequenceLength` (1m3/1m7; Folgen sind alle schreibgeschützt, die
  Schreib-Varianten antworten 405), `NcBlock` 2m1–2m4 (Suche nach Pfad, Rolle, Klasse), `NcClassManager` 3m1/3m2,
  `NcBulkPropertiesManager` 3m1–3m3, dazu die Methoden des Nodes.
- **Abos:** Eine `Subscription` **ersetzt** die bisherige Liste (die Spezifikation sagt dazu nichts Genaueres; OMP wählt Ersetzen).
  Ungültige OIDs werden still verworfen. Änderungen erkennt der Server durch Vergleich im 200-ms-Takt, auch solche, die nicht
  über IS-12 kamen (z. B. Oberfläche oder native HTTP-Aufrufe); Befehle melden ihre Änderung sofort mit.
- **Zuordnung der Statuscodes:** unbekannte OID 404, unbekannte Eigenschaft 502, unbekannte Methode 501, schreibgeschützt 405,
  ungültiger Wert/außerhalb des Bereichs 417, Methode des Nodes schlägt fehl 500, Index außerhalb 414, fehlendes Argument 400.

## IS-14

- **Anschluss:** `http://<node>/x-nmos/configuration/v1.0/` auf dem normalen Node-Port; im Device als
  `urn:x-nmos:control:configuration/v1.0`.
- **Routen:** alle Pfade des RAML (`rolePaths`, `bulkProperties` GET/PATCH/PUT, `descriptor`, `methods`, `properties`
  samt `descriptor` und `value` GET/PUT, OPTIONS). Rollenpfade tragen `.` als Trenner, beginnen bei `root`
  (`root.node`, `root.DeviceManager` …).
- **Sicherung (`GET …/bulkProperties`):** enthält pro Objekt nur **schreibbare** Eigenschaften (OMP-Entscheidung: Messwerte
  gehören nicht in eine Sicherung). `recurse` und `includeDescriptors` gelten als `true`, wenn sie fehlen.
- **Wiederherstellen:** `PATCH` prüft, ohne etwas zu ändern; `PUT` wendet an. Modus `Modify` (0) wird unterstützt; `Rebuild` (1)
  nicht, weil das Modell des Nodes nicht umbaubar ist (`isRebuildable: false`), Antwort Status 400 je Objekt. Ein Objekt mit
  ungültigem Wert wird **gar nicht** angewandt, die anderen schon.
- **Antwortkörper:** Die Schemas in IS-14 v1.0.0 nennen für die Antworten nur den Datentyp (z. B. `NcMethodResultBulkPropertiesHolder`),
  keine Feldlisten. Die Feldnamen sind aus dem Feature Set „Device configuration“ übernommen. **Nicht gegen den AMWA-Testwerkzeug-Lauf
  geprüft.**
- **HTTP-Status:** 200 bei `status 200`, 404 bei unbekanntem Pfad/Objekt, 400 bei ungültiger Anfrage/Wert/Schreibschutz, sonst 500.

## Zugang und Absicherung

Ohne IS-10 (Vorgabe) gilt das Node-Token wie für die übrige Node-API (`OMP_NODE_API_TOKEN`, `nodeauth.rs`):

- IS-12: Header `X-OMP-Node-Token` beim Upgrade oder `?token=…` im Pfad (Browser können keine Header setzen).
- IS-14: Header `X-OMP-Node-Token`. Die Configuration API bleibt **auch für GET** hinter dem Token, weil sie alle Parameterwerte
  liefert. Ohne gesetztes Token (Entwicklung, Tests) ist alles offen.

Mit IS-10 (IS-10 v1.0.x, BCP-003-02 v1.0; HANDBUCH §14) prüfen die Nodes zusätzlich `Authorization: Bearer` (JWT, RS512),
bei IS-12 auch `?access_token=…`; die Rechte aus `x-nmos-ncp` bestimmen Lesen/Schreiben, nach Ablauf des Tokens endet die
Steuerung der Verbindung. Das Node-Token bleibt der Weg der eigenen Plattform.

## Abschalten und Ports

`OMP_NCP=0` schaltet IS-12 und IS-14 ab. Der IS-12-Port ist ein zusätzlicher TCP-Port je Node (frei gewählt, im Bereich der
Node-Ports; in Firewalls zwischen Hosts mit freigeben, `make ports` Abschnitt 3 nennt den Bereich).

## Grouphint (BCP-002-01), im selben Zug geschlossen

Die Spezifikation gilt für Sender **und** Empfänger („Natural groups apply only to NMOS senders and receivers“); Rollen müssen je
Ressourcentyp innerhalb der Gruppe verschieden sein; maßgeblich ist nur der erste Eintrag der Liste.

- Sender: Gruppe = Instanzname gab es schon (Commits 992f3ebb, 0005505f, f5a154d2). **Neu:** Rollen werden jetzt gegen die bereits
  vergebenen Rollen geprüft (vorher konnten zwei gleich benannte Sender dieselbe Rolle bekommen, und nachträglich per `add_sender`
  angelegte Sender zählten nach der Gesamtzahl statt nach Art).
- Empfänger: **neu**, bekommen ohne eigenen Grouphint die Gruppe ihrer Instanz und eine eindeutige Rolle (`Video`, `Audio`, `Data`
  oder das Label ohne Node-Namen, bei Kollision `… #2`).
- Nicht verändert: Nodes mit eigenen Rollen (`high`/`low`/`audio`), Werkzeug-Beispiele (`omp-mediaio/examples`).
- Grenze: Die Werte sind laut Tag-Register **unveränderlich**. Benennt man eine Instanz um, ändert sich die Gruppe erst beim nächsten
  Start des Nodes.

## BCP-008 (Feature Set „Monitoring“)

Ein Monitor des SDK (`bcp008.rs`, Parameter `<Präfix>.overallStatus` usw.) wird erkannt und erscheint als **eigenes Objekt** unter `root`:
Rolle = bereinigtes Präfix (`monitor`, `audioMonitor`), OID ab 6, Klasse `NcReceiverMonitor` `[1,2,2,1]` oder `NcSenderMonitor`
`[1,2,2,2]` (abgeleitet von `NcStatusMonitor` `[1,2,2]`). Seine Parameter fehlen dann beim Arbeiter `node`.

- Eigenschaften nach dem Register: 3p1–3p3 (`overallStatus`, `overallStatusMessage`, `statusReportingDelay`), 4p1–4p14.
  Schreibbar sind nur `statusReportingDelay` und `autoResetCountersAndMessages`.
- **Umrechnungen:** `statusReportingDelay` ist in MS-05-02/Register in **Sekunden**, nativ in Millisekunden. `NcLinkStatus` zählt ab 1
  (AllUp = 1), die native Liste ab 0. Alle anderen Aufzählungen decken sich (Inactive/NotUsed = 0).
- Methoden: Zähler holen (`GetLostPacketCounters`, `GetLatePacketCounters`, bzw. `GetTransmissionErrorCounters`) und
  `ResetCountersAndMessages`. Die Zähler kommen aus den nativen Parametern `<Präfix>.lostPacketCounters` usw., falls der Node sie anbietet,
  sonst leer.
- **Touchpoint** (`NcTouchpointNmos`, Namensraum `x-nmos`): zeigt auf den IS-04-Empfänger bzw. -Sender. Hat der Node genau einen davon, wird er
  automatisch genommen. Bei mehreren setzt der Node ihn mit `ncp::set_touchpoint(präfix, art, id)`:
  Viewer und Recorder zeigen auf den Video-Empfänger (22.12.2026, live über IS-14 geprüft). Gibt es keine passende IS-04-Ressource
  (Video-Mischer ohne IS-04-Empfänger, Netzwerk-Seite der Gateways, SRT-Gateway), bleibt er leer.
- Die Aufzählungswerte folgen dem Feature-Set-Register; das Beispiel in IS-12 („Undefined/Connected/Disconnected/ConnectionError“) weicht
  davon ab und wurde nicht übernommen.
- Die Entprellung (`statusReportingDelay`) bleibt im SDK-Monitor; IS-12 meldet die entprellten Werte.

## Nicht gebaut / offen

- Ein Test gegen einen fremden Controller steht aus (Konformitätslauf s. unten).
- IS-10: keine DNS-SD-Bekanntmachung des Autorisierungsservers; Registry und Go-Nodes ungeschützt.
- **Rebuild** in IS-14 (Modell nicht umbaubar).
- `NcWorker.enabled` und `userLabel` wirken nicht auf den Node.

## Konformitätslauf (21.12.2026)

AMWA `nmos-testing` (Branch main, Suiten IS-12-01 und IS-14-01, `MS05_INVASIVE_TESTING=True`) gegen `hello_node` im Debug-Build, IS-04-Node-API über einen kleinen Stand-in aus der Registry:
IS-12-01: 134 bestanden, 0 Fehler, 14 „Could Not Test“ (keine Touchpoints/Constraints/Sequenzen im Modell, `NcTouchpointNmosChannelMapping` nicht implementiert).
IS-14-01: 153 bestanden, 0 Fehler, 14 „Could Not Test“, 7 deaktiviert (IS-10-Autorisierung; ENABLE_AUTH aus).
Nicht geprüft: BCP-008-Suiten, IS-10, Betrieb mit Node-Token (der Test sendet keinen Header; er lief ohne `OMP_NODE_API_TOKEN`).
Dabei behoben: Rollenpfade/Eigenschafts-/Methodenlisten mit „/“, Fehlerantworten als NcMethodResultError, Vollsicherung inkl. schreibgeschützter Eigenschaften, ClassManager nur mit `includeDescriptors=true`, Rebuild wird angenommen (Hinweise statt Fehler), Typprüfung bei Wiederherstellung, Property-Descriptor-Endpunkt liefert den Datentyp, CORS-Preflight, `/x-nmos/`.

### BCP-008-Suiten (21.12.2026)

`BCP-008-01-01` (Empfänger) und `BCP-008-02-01` (Sender) gegen `omp-srt-gateway` und das Beispiel `hello_monitor` (Monitor + je ein Sender/Empfänger):
Die Modell-, Klassen- und Datentyp-Prüfungen bestehen (86–89 bestanden, keine Fehler in den Klassen-/Eigenschaftstests). Die Verhaltenstests (Status-Verzögerung, Statuswechsel bei Aktivierung, Zähler, Auto-Reset) laufen **nicht**:
- Die Suiten verlangen einen RTP-Sender/-Empfänger mit IS-05 (`transporttype` = `urn:x-nmos:transport:rtp`, Aktivierung per `staged`). OMP-Nodes bedienen MXL (`urn:x-nmos:transport:mxl`); der SRT-Gateway meldet gar keine IS-04-Sender/-Empfänger, sein Monitor hat deshalb keinen Touchpoint. Ergebnis: „Unable to find any testable Monitors“.
- Beim Empfänger-Lauf scheitern 9 Tests am Beispielknoten selbst: `hello_monitor` hat keinen IS-05-Empfängerzugang (404 auf `single/receivers/<id>/staged`). Das ist kein Fund am Monitor.
Die Verhaltenstests setzen also einen Node mit RTP-Ressource voraus.

**Nachtrag 22.12.2026:** `hello_monitor` hat dafür jetzt mit `HELLO_RTP=1` einen RTP-Empfänger bzw. (`HELLO_MONITOR=sender`) RTP-Sender mit IS-05.
Ergebnis: **BCP-008-01-01 95 bestanden, 0 Fehler** (7 nur manuell prüfbar, 3 nicht anwendbar), **BCP-008-02-01 95 bestanden, 0 Fehler** (6 manuell,
3 nicht anwendbar). Belegt sind damit Monitor und Abbildung im SDK (Entprellung, Statuswechsel, Zähler, Auto-Reset); es kommt kein echter
RTP-Strom an, und die Nodes mit MXL-Ressourcen sind mit diesen Suiten weiterhin nicht prüfbar.

### Lauf mit Autorisierung (22.12.2026)

`ENABLE_AUTH=True` mit dem Mock-Autorisierungsserver des Werkzeugs, `hello_node`: **IS-12-01 134 bestanden, 0 Fehler** (14 „Could Not
Test“), **IS-14-01 159 bestanden, 0 Fehler**, 1 Warnung: ein Token eines unbekannten Ausstellers führt nicht zum Nachladen seines
Schlüssels (Absicht, nur eingetragene Aussteller). Dabei behoben: falscher `aud` ergibt 403, Device-`controls[]` tragen
`authorization: true`, der erste WebSocket-Handshake wartet auf die Schlüssel.

Der **eigene Autorisierungsserver** ist nicht mit der AMWA-Suite IS1001 geprüft (sie verlangt noch Passwort-Grant und alte Pfade),
sondern mit eigenen Tests (`orchestrator/internal/is10`) und einem Durchlauf Orchestrator (TLS, Postgres) → Registrierung → Token
beider Grant-Arten → Aufrufe an einem echten Node → Schlüsselwechsel → Löschen.
