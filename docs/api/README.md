# Stabile API

`openapi.json` beschreibt die Routen, für die eine Zusage gelten soll (Stufe `stable`). Sie wird aus den Go-Typen
erzeugt, die die Handler lesen und schreiben. Alle anderen Routen sind `internal` und dürfen sich jederzeit ändern.

**Vorschlag, noch nicht beschlossen:** Eine stabile Route oder ein Feld darin wird frühestens 12 Monate nach der
Ankündigung entfernt oder umbenannt. Ergänzungen sind jederzeit möglich; Clients müssen unbekannte Felder übergehen.

- Neu erzeugen: `cd orchestrator && go test ./internal/httpapi -run StableAPI -update-api`
- Eine unverträgliche Änderung (entfernt, umbenannt, anderer Typ) lässt den Test auch mit `-update-api` scheitern.
  Wer sie bewusst will, ändert `openapi.json` von Hand und begründet es im Commit.
- Stufe und tatsächliches Recht jeder Route: `orchestrator/cmd/routetable/testdata/routes.golden.json`.

Anmelden mit `POST /api/v1/auth/login`, danach `Authorization: Bearer <token>`.

Grenzen: Die Beschreibung nennt keine Pflichtfelder, keine Fehlerantworten und nicht die Ereignisarten im Datenstrom.
