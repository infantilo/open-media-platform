# Absichern für den Betrieb

Der Orchestrator meldet beim Start im Log, was noch offen ist. Hier steht zu jedem Punkt, was zu tun ist.

## Wohin mit den Variablen

| Installation | Ort |
| --- | --- |
| Entwicklung / `make start` | `deploy/dev/omp.env` (Zeilen `NAME=wert`; steht in `.gitignore`, Rechte 0600) |
| systemd-Dienst (`omp.service`) | `sudo systemctl edit omp`, darin `[Service]` und `EnvironmentFile=/etc/omp/omp.env` (0600) |
| Host-Agent / Peer-Orchestrator | ebenso, in ihrer Unit |

Danach den Dienst neu starten.

**Warum nicht in der Oberfläche?** Die Datenbankadresse und die Verschlüsselung braucht der Orchestrator, *bevor* es eine
Oberfläche gibt; Einstellungen der Oberfläche liegen in eben dieser Datenbank. Transportverschlüsselung muss auf allen
Rechnern gleichzeitig umgestellt werden — ein Schalter in der Oberfläche würde die Verbindung kappen, über die er bedient
wird. Und die Sicherungs-Passphrase darf nicht in der Datenbank stehen, die sie schützt.

## NATS verschlüsseln und anmelden (`OMP_NATS_TLS_ENABLED`)

**Entwicklung** (Zertifikate aus der eigenen Dev-CA, Anmeldung über das Client-Zertifikat):

```sh
make mtls-up            # startet die Zertifizierungsstelle (step-ca)
make mtls-issue-certs   # schreibt alle Zertifikate nach .run/mtls/
make nats-tls-up        # NATS nimmt nur noch Clients mit gültigem Zertifikat an
echo 'OMP_NATS_TLS_ENABLED=true' >> deploy/dev/omp.env
make stop && make start
```

Dateien dafür (Pfade sind voreingestellt): `.run/mtls/nats-client.crt`, `nats-client.key`, `root_ca.crt`; der Server nutzt
`nats-server.crt`/`.key`. **Diese Dev-Zertifikate gelten nur 23 Stunden** und werden nicht selbst erneuert — für den
Dauerbetrieb nicht geeignet. Zurück: `make nats-tls-down && make up`, Variable entfernen.

**Produktion** (eigene CA, zusätzlich Benutzer und Passwort):

| Wo | Dateien |
| --- | --- |
| jeder NATS-Host | `/etc/omp/nats/certs/server.crt`, `server.key`, `root_ca.crt` |
| Orchestrator und Host-Agenten | beliebig, z. B. `/etc/omp/certs/`; angeben mit `OMP_NATS_TLS_CERT_FILE`, `OMP_NATS_TLS_KEY_FILE`, `OMP_NATS_TLS_CA_FILE` |

Benutzer, Passwörter und die Adresse (`OMP_NATS_URL=tls://orchestrator:<passwort>@host:4222`) beschreibt
`deploy/quadlets/README.md`, Abschnitt „NATS einrichten“.

## Orchestrator ↔ Nodes (`OMP_MTLS_ENABLED`)

`make mtls-up && make mtls-issue-certs`, dann `OMP_MTLS_ENABLED=true`. Dateien: `OMP_MTLS_CERT_FILE`, `OMP_MTLS_KEY_FILE`,
`OMP_MTLS_CA_FILE` (voreingestellt `.run/mtls/orchestrator.crt`, `.key`, `root_ca.crt`). Auch hier gilt die 23-Stunden-Grenze
der Dev-CA.

## Datenbank (`OMP_POSTGRES_URL`)

Eigenes Passwort in Postgres setzen (`ALTER ROLE omp PASSWORD '…'`) und dieselbe Angabe in `OMP_POSTGRES_URL`. Das Passwort
nur aus Buchstaben und Ziffern wählen, sonst muss es in der Adresse kodiert werden.

## `/metrics` (`OMP_METRICS_TOKEN`)

`openssl rand -hex 24` erzeugt ein Token. In Prometheus unter `authorization: { credentials: … }` eintragen.

## Sicherung mit Schlüsseln (`OMP_BACKUP_PASSPHRASE_FILE`)

Passphrase in eine Datei mit Rechten 0600 schreiben und `OMP_BACKUP_PASSPHRASE_FILE=/pfad` setzen (besser als die Variable
`OMP_BACKUP_PASSPHRASE`, die in Prozessansichten auftauchen kann). **Die Passphrase getrennt vom Rechner aufbewahren** —
ohne sie ist das Schlüsselbündel nicht zu öffnen.
