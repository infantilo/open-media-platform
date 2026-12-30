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

## Partner-Zugang der Föderation (`OMP_FEDERATION_LISTEN`)

Ohne diese Variable (und `OMP_MODULES_ENABLE=federation`) gibt es keinen Partner-Zugang. Er ist ein eigener Port ohne
Oberfläche und ohne `/api/v1/`, nur TLS 1.3, und lässt ausschließlich die Zertifikate gekoppelter Partner zu.

| Variable | Inhalt |
|---|---|
| `OMP_FEDERATION_LISTEN` | z. B. `:8443` |
| `OMP_FEDERATION_URLS` | `https://…`-Adressen, unter denen Partner diese Anlage erreichen (Komma, höchstens 4) |
| `OMP_FEDERATION_CERT_FILE`, `…_KEY_FILE` | Vorgabe `.run/federation/partner.crt`/`.key`, wird beim ersten Start erzeugt (2 Jahre, 0600) |
| `OMP_FEDERATION_NEXT_CERT_FILE`, `…_NEXT_KEY_FILE` | neues Zertifikat während eines Wechsels |

- **Cluster:** dieselben beiden Dateien auf alle Rechner kopieren; ein abweichendes Zertifikat startet den Zugang nicht. Der Port
  ist nur auf dem Leader offen, deshalb alle Rechneradressen oder die gemeinsame Adresse nennen.
- **Firewall:** nur die Netze der Partner zulassen; VPN empfohlen.
- **Wechsel:** neue Dateien als `…_NEXT_…` eintragen, neu starten, warten, bis die Partner Kontakt hatten, dann als
  Hauptdateien eintragen. Ist das alte Zertifikat schon abgelaufen, neu koppeln (vorher
  `POST /api/v1/federation/identity/reset`).
- **Koppeln:** Einladungscode (30 Minuten, einmal) erzeugen, beim Partner einlösen, Fingerabdrücke **telefonisch** vergleichen,
  beide Seiten bestätigen. Erst dann ist die Kopplung aktiv. Trennen wirkt sofort, auch ohne Verbindung.

**Signalstrecke** (nur wenn gebucht wird):

| Variable | Inhalt |
|---|---|
| `OMP_FEDERATION_MEDIA_HOST`, `…_MEDIA_PORTS` | IP und Portbereich (z. B. `9710-9729`), auf denen diese Anlage empfängt (UDP in der Firewall öffnen) |
| `OMP_FEDERATION_MEDIA_NETS` | Netze (CIDR, Komma), in die diese Anlage senden darf. Ohne Angabe wird nichts gesendet |
| `OMP_FEDERATION_SECRETS_DIR` | Passphrase-Dateien je Buchung (Vorgabe `.run/federation/secrets`) |

Läuft ein Leitungs-Node auf einem anderen Host, reist die Passphrase im Start-Kommando mit, verschlüsselt mit dem
Kommando-Schlüssel des Hosts (AES-256-GCM, gebunden an die Instanz). Der Host-Agent legt sie als 0600-Datei ab
(`OMP_HOST_AGENT_SECRETS_DIR`, Vorgabe `secrets/` neben seiner State-Datei) und löscht sie beim Stoppen. Das gilt für die
Verzeichnisse der Föderation und des MCR (`OMP_MCR_SECRETS_DIR`); Host-Agent und Orchestrator müssen dafür aktuell sein.

**Material** (Dateiübergabe):

| Variable | Inhalt |
|---|---|
| `OMP_FEDERATION_OUTBOX` | Nur Dateien, die direkt in diesem Ordner liegen, können übergeben werden |
| `OMP_FEDERATION_INBOX` | Hierhin holt diese Anlage (z. B. ein Eingangsordner des Ingest) |
| `OMP_FEDERATION_MATERIAL_MBPS` | Grenze beim Ausliefern in Mbit/s je Partner (Vorgabe 200) |
| `OMP_FEDERATION_MATERIAL_MAX_GB` | Größte Datei, die geholt wird (Vorgabe 100) |

Bei mehreren Orchestrator-Rechnern müssen beide Ordner auf allen dieselben sein (gemeinsamer Speicher).
