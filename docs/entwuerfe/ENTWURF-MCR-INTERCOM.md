# Entwurf: Intercom an MCR-Events koppeln (Kapitel 114)

Stand 2026-12-02: **gebaut** (Kapitel 114, Stand und Grenzen in `UMSETZUNG.md`).

## 1. Ausgangslage

Ein MCR-Event kennt vom Intercom nur den **Rückweg je Leitung** (Kapitel 106.12/113). Kanäle, Sprechstellen und
Gruppen werden getrennt unter *Administration → Produktion → Intercom* gepflegt. Wer an einem Event arbeitet,
muss dort von Hand zugeordnet und danach wieder entfernt werden.

## 2. Idee: Das Event bringt seine Sprechwege mit

Am Event (und an der Vorlage) gibt es einen Abschnitt **Intercom** mit beliebig vielen Verknüpfungen. Jede sagt:
**welcher Sprechweg**, **wer** daran teilnimmt, **wie** (sprechen, hören, beides).

| Sprechweg | Bedeutung |
|---|---|
| Bestehender Kanal | eine vorhandene Party-Line wird dem Event zugeordnet |
| Event-Kanal | wird mit dem Event angelegt („<Event> Produktion“) und danach entfernt |
| Kanal je Leitung | Koordinationsweg zu einer Leitung; optional mit dem Ton der Leitung als Quelle und dem Kanal-Mix auf ihrer Rückleitung |

| Teilnehmer | Auflösung |
|---|---|
| Event-Rolle (Leitung, Technik, Kommentar, Zuschauer) | folgt der Mitgliederliste des Events, auch bei Änderungen im laufenden Betrieb |
| Gruppe oder Person | wie bei den Sprechstellen heute |
| Feste Sprechstelle / Rollenplatz / Anbindung | z. B. „Regie 1“, „Tonplatz“ |
| Sendender Workflow | wer die Leitung gerade auf Sendung nimmt (derselbe Anbieter wie beim dynamischen Rückweg), wandert mit |

Der letzte Fall braucht je Workflow-Ausgang die Angabe, welche Sprechstellen dazugehören (analog zur
Rückweg-Angabe an der Schnittstelle).

## 3. Grundsatz: Überlagerung statt Änderung

Der Intercom-Dienst speichert die Zuordnungen eines Events **getrennt** von der Handkonfiguration. Wirksam ist
die Summe aus beiden. Damit gilt:

- Die Handkonfiguration wird nie überschrieben.
- Mit dem Ende des Events verschwindet genau das, was das Event gebracht hat.
- Überlappen sich Events, addieren sich ihre Zuordnungen.
- Entzogen wird durch ein Event nie etwas.

## 4. Ablauf

1. Die Zuordnungen werden mit dem Start des Tests wirksam (optional mit Vorlauf vor dem geplanten Beginn).
2. Jede Änderung am Event, an seinen Mitgliedern oder am sendenden Workflow gleicht neu ab (gleicher Aufruf,
   beliebig oft wiederholbar). Der Abgleich läuft auch nach einem Neustart des Intercoms.
3. „Beendet“ oder „abgesagt“ räumt ab.
4. Läuft kein Intercom oder lehnt es ab, steht eine **Warnung am Event**; das Event läuft weiter.

## 5. Schnittstelle

Zwei neue, optionale Vertragsrollen des Intercom-Typs: `event.links.set` (`PUT /event-links/{event}`, ersetzt den
ganzen Satz eines Events) und `event.links.delete`. Ein Dienst ohne diese Rollen führt zu einer Warnung. Die
Auflösung von Event-Rollen und sendendem Workflow geschieht im MCR; das Intercom bekommt nur Kanäle, Personen,
Gruppen und Sprechstellen.

## 6. Schritte

| Schritt | Inhalt | Prüfung |
|---|---|---|
| 114.1 | Intercom: Überlagerung (Kanäle, Zuordnungen), wirksame Konfiguration, Schnittstelle | Rust-Tests: Handkonfiguration unverändert, Abbau vollständig, Überlappung |
| 114.2 | MCR: Datenmodell, Auflösung, Abgleich, Abbau | Go-Tests mit Attrappe, Mitgliederwechsel |
| 114.3 | Oberfläche am Event und an der Vorlage, Anzeige in der Wand | Deno-Tests, Klicktest |
| 114.4 | Kanal je Leitung mit Ton und Rückleitung | begrenzt durch die Zahl der Programmeingänge und Mix-Ausgänge |
| 114.5 | Folgt dem sendenden Workflow | Tally-Wechsel im Test |

## 7. Offen und zu prüfen

- Eigene Panel-Layouts: Erscheinen neue Kanäle dort von selbst, oder braucht es einen Event-Bereich?
- Dürfen Event-Leitungen ohne Intercom-Verwaltungsrecht Kanäle zuordnen? (Vorschlag: ja, nur am eigenen Event.)
- Sollen Rufe und Kurzwahlen (Gruppenruf an alle am Event) mitkommen? (Vorschlag: später.)

## 8. Entschieden beim Bau (2026-12-02)

- Eigene Panel-Layouts: Eine Sprechstelle mit Layout bekommt für die Dauer des Events eine zusätzliche Seite.
- Event-Leitungen dürfen die Sprechwege am eigenen Event ändern (Recht „Event bearbeiten“); der Abgleich ruft das Intercom als System.
- Personen und Gruppen ohne Sprechstelle: Warnung, es wird keine Sprechstelle angelegt.
- Rufe und Kurzwahlen: nicht gebaut.
