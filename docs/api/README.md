# Stabile API

`openapi.json` beschreibt die Routen, für die eine Zusage gelten soll (Stufe `stable`). Sie wird aus den Go-Typen
erzeugt, die die Handler lesen und schreiben. Alle anderen Routen sind `internal` und dürfen sich jederzeit ändern.

**Zusage:** Eine stabile Route oder ein Feld darin entfällt oder heißt anders frühestens 12 Monate nach der
Ankündigung. Der Zeitraum ist je Anlage mit `OMP_API_STABILITY_MONTHS` einstellbar (Vorgabe 12, 0 = keine Zusage);
`GET /api/v1/info` nennt ihn als `apiStabilityMonths`. Ergänzungen sind jederzeit möglich; Clients müssen unbekannte
Felder übergehen. Die Einstellung sagt, was gilt; kein Mechanismus zählt Fristen oder markiert auslaufende Routen.

- Neu erzeugen: `cd orchestrator && go test ./internal/httpapi -run StableAPI -update-api`
- Eine unverträgliche Änderung (entfernt, umbenannt, anderer Typ) lässt den Test auch mit `-update-api` scheitern.
  Wer sie bewusst will, ändert `openapi.json` von Hand und begründet es im Commit.
- Stufe und tatsächliches Recht jeder Route: `orchestrator/cmd/routetable/testdata/routes.golden.json`.

Anmelden mit `POST /api/v1/auth/login`, danach `Authorization: Bearer <token>`.

Weitere Dateien: [REFERENZ.md](REFERENZ.md) (alle Routen mit Recht, erzeugt), [INTEGRATION.md](INTEGRATION.md)
(Anbindung externer Systeme). Der Orchestrator liefert die Beschreibung unter `GET /api/v1/openapi.json`.

Grenzen: Pflichtfelder sind nur dort markiert, wo sie im Code gekennzeichnet sind; Fehlerantworten sind nach Statuscode
beschrieben, ohne Schema. Die Ereignisarten im Datenstrom fehlen.
