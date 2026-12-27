# Installation

Ziel: von einem frischen Linux-Rechner zur laufenden Oberfläche in **zwei Befehlen**.

```sh
git clone <repo-url> OpenMediaPlatform && cd OpenMediaPlatform
./install.sh --media --start        # alles installieren, bauen, starten
```

Danach im Browser **http://localhost:8000** öffnen. Fertig.

| Variante | Befehl | Dauer | Was du bekommst |
|---|---|---|---|
| **Grundsystem** | `./install.sh --start` | ca. 10 min | Orchestrator, Oberfläche, Datenbank, Nachrichtenbus, Geräte-Registry. Keine Video-/Audio-Bausteine. |
| **Komplett** | `./install.sh --media --start` | 20–60 min (einmalig, kompiliert) | zusätzlich alle Medien-Bausteine (Quelle, Mischer, Multiviewer, Player, WebRTC …). |

`./install.sh --dry-run` zeigt vorab, was getan würde. `./install.sh --yes` stellt keine Rückfragen.
Das Skript ist mehrfach aufrufbar (Vorhandenes wird übersprungen), braucht `sudo` nur für Systempakete
und Go, öffnet **keine** Firewall-Ports und läuft **nicht** als root.

Nach `./install.sh` ohne `--start`: `source ~/.bashrc` (damit `go`, `deno`, `cargo` im Pfad sind), dann `make start`.

**Inhalt:** [1 Voraussetzungen](#1-was-muss-installiert-sein) · [2 Erster Start](#2-erster-start-und-anmeldung) ·
[3 Aufbau](#3-wer-redet-mit-wem-aufbau) · [4 Ports](#4-welche-ports-müssen-offen-sein) · [4a Netzwerk und Handy](#4a-netzwerk-übersicht-für-die-it-und-handy-als-kamera) ·
[4b Zusatzfunktionen](#4b-zusatzfunktionen) · [4c Einstellungen](#4c-einstellungen-variablen-und-zertifikate) · [4d Stream Deck](#4d-stream-deck-am-bedienplatz-optional) ·
[5 Fernzugriff](#5-zugriff-von-anderen-rechnern--aus-dem-internet) · [5a Autostart](#5a-autostart-beim-boot-systemd) · [6 Probleme](#6-häufige-probleme) ·
[7 Manuell](#7-manuelle-installation-ohne-installsh) · [8 Deinstallieren](#8-deinstallieren--zurücksetzen) · [9 Plugin avvideofilter](#9-optional-blend-bildratenwandlung-plugin-avvideofilter)

Ohne Internet auf dem Zielrechner: [Offline-Installation](betrieb/OFFLINE-INSTALLATION.md).

---

## 1. Was muss installiert sein?

Das Installationsskript erledigt das (apt, dnf, pacman, zypper). Zum Nachlesen oder für die manuelle Installation:

**Immer nötig**

| Was | Wozu | Hinweis |
|---|---|---|
| Linux x86_64 (aarch64: wird in der CI gebaut und getestet, noch nie auf echter Hardware betrieben) | Betriebssystem | getestet: Debian 12 |
| **Podman** (rootless) | startet NATS, NMOS-Registry, etcd, PostgreSQL als Container | kein Docker nötig; `subuid`/`subgid` für den Nutzer (Skript richtet sie ein) |
| **Go** ≥ 1.26 (Version steht in `orchestrator/go.mod`) | baut Orchestrator, Supervisor, Host-Agent | zu alte Version: Go lädt die passende Toolchain selbst nach (Internet nötig) |
| **Deno** | baut die Weboberfläche (kein Node/npm) | `curl -fsSL https://deno.land/install.sh \| sh` |
| `make`, `curl`, `openssl`, `git`, `ss` (iproute2) | Start-Skripte | |

**Zusätzlich nur für Medien-Bausteine (`--media`)**

| Was | Wozu |
|---|---|
| **Rust** ≥ 1.85 (rustup) | baut die Nodes (`make nodes`) |
| **GStreamer** inkl. Entwicklungspakete und Plugins base/good/bad/ugly/libav (+ libnice für WebRTC) | Video-/Audio-Verarbeitung |
| **MXL-Bibliothek** (`deploy/dev/install-mxl.sh`) | gemeinsamer Speicher-Austausch der Medien zwischen den Nodes; braucht cmake, ninja, clang, bison, flex, vcpkg (Skript holt vcpkg selbst) |
| `ffmpeg`/`ffprobe` | optional, nur für den ffmpeg-Assistenten |
| `/dev/shm` ≥ 1 GB | MXL legt die Medienpuffer im RAM ab |

**Hardware (Richtwerte)**: Grundsystem ≥ 2 GB RAM; mit Medien-Bausteinen 8 GB und 4+ Kerne;
≥ 10 GB freier Plattenplatz (Container-Images, Rust-Build).
**Internet** wird beim ersten Start und Build gebraucht (Container-Images, Go-/Rust-Abhängigkeiten, MXL-Quellen).
**Ohne Internet** auf dem Zielrechner: fertig gebautes Offline-Paket — `docs/betrieb/OFFLINE-INSTALLATION.md` (auch für das optionale Plugin `avvideofilter`, §9).

**Prüfen**: `make preflight` kontrolliert alles (Werkzeuge, Podman, Images, belegte Ports, GStreamer, MXL) und nennt zu
jedem Problem den Befehl zur Behebung. `make start` ruft die Kurzform selbst auf.

---

## 2. Erster Start und Anmeldung

`make start` startet nacheinander: NATS-Cluster + NMOS-Registry + PostgreSQL-Cluster
(Podman) → Supervisor → baut Oberfläche und Orchestrator → startet den Orchestrator. Der allererste Start lädt Images
und baut das Postgres-Image — das dauert einige Minuten. Die Datenbank-Tabellen legt der Orchestrator selbst an.

**Anmeldung**: Auf einer frischen Installation gibt es noch **keinen Nutzer**. Bis zum ersten Nutzer ist die API
*ohne* Anmeldung offen, aber **nur für den Rechner selbst** (`http://localhost:8000`); von anderen Rechnern zeigt die
Oberfläche nur einen Hinweis (Wege von außen: Abschnitt 5a, „Erst-Administrator“). **Lege sofort einen Admin an**
(Administration → Nutzer). Sobald der erste Nutzer existiert, ist die Anmeldung Pflicht. (`admin`/`adminpass123` in
älteren Anleitungen ist nur ein Nutzer auf der Entwicklungsmaschine, nicht Teil einer Neuinstallation.)

```sh
make status        # läuft alles?
make stop          # nur den Orchestrator stoppen (Container bleiben)
make start         # wieder starten
```

Die Instanzen (Quellen, Mischer …) startest du danach in der Oberfläche; der Orchestrator startet sie als eigene Prozesse.

---

## 3. Wer redet mit wem? (Aufbau)

```
 Browser ──HTTP 8000──▶ ┌────────────────────┐ ──HTTP, zufälliger Port──▶ Nodes (Quelle, Mischer, …)
 (Bediener)             │    Orchestrator    │ ◀──IS-04 Registrierung──── (jeder Node meldet sich selbst an)
                        └─┬────┬───────┬─────┘
            SQL 5432/5442 │    │ NATS  │ HTTP 8010 (Registry abfragen, alle 2 s)
                          ▼    │ 4222… ▼
                   PostgreSQL  │    NMOS-Registry (8010 HTTP / 8011 WebSocket)
                   (Patroni)   ▼
                          NATS-Cluster ◀── Nodes (Tally, Zustand) ◀── Host-Agent (weitere Rechner)
 Supervisor 8091 (nur lokal): Backup/Restore/System-Update, überlebt Orchestrator-Neustarts

 Medien selbst fließen NICHT über den Orchestrator:
   gleicher Rechner:   Node ──MXL (gemeinsamer RAM /dev/shm)──▶ Node
   anderer Rechner:    Node ──ST 2110/RTP, SRT, MXL-Fabrics, WebRTC──▶ Node/Gerät
```

| Verbindung | Protokoll / Port | Wozu |
|---|---|---|
| Browser → Orchestrator | HTTP **8000** | Oberfläche und API; auch Vorschaubilder und Node-Oberflächen laufen über den Orchestrator (Proxy) — der Browser spricht in der Regel **nicht direkt** mit einem Node* |
| Orchestrator → Node | HTTP, pro Node ein **zufälliger freier Port** (Betriebssystem wählt, `OMP_PORT=0`) | Parameter lesen/setzen, Methoden aufrufen, Oberfläche des Nodes holen |
| Node → NMOS-Registry | HTTP **8010** | Selbstanmeldung (AMWA IS-04) samt Herzschlag; Orchestrator liest daraus das Gerätebild |
| Orchestrator ↔ NATS | TCP **4222** (4223, 4224 als Ausweichknoten) | Ereignisse: Tally, Zustandsänderungen, Befehle an Host-Agents |
| Node → NATS | TCP 4222–4224 | Tally, Audio-Follow-Video, Meldungen |
| Orchestrator → PostgreSQL | TCP **5432** (5442, 5452 Replikate; Patroni wählt den schreibbaren) | Nutzer, Rechte, Layouts, Workflows, Audit |
| Orchestrator → Supervisor | HTTP 127.0.0.1:**8091** | Backup, Restore, System-Update |
| Host-Agent → Orchestrator | HTTP 8000 (Registrierung), danach NATS | weiterer Rechner meldet sich an und führt Start-/Stopp-Befehle aus |
| Orchestrator ↔ Orchestrator | TCP **8300** (Raft) | nur bei Orchestrator-Cluster (optional) |

\* Ausnahme: **WebRTC-Gateway** (Handy-Kamera/-Monitor) — das Handy öffnet die Sendeseite des Nodes direkt, siehe Abschnitt 4.

---

## 4. Welche Ports müssen offen sein?

### Einzelner Rechner (Normalfall): nur **eine** Port-Freigabe

| Port | Offen für | Wozu |
|---|---|---|
| **TCP 8000** | Bediener-Rechner / Netz | Oberfläche + API. **Das ist der einzige Port, den Anwender brauchen.** |
| TCP 8443 (oder 443) | Bediener, optional | nur falls du `make proxy-up` (Caddy, HTTPS) benutzt — dann **statt** 8000 freigeben |

Alles andere bleibt auf dem Rechner. **Achtung**: NATS (4222–4224, 6222–6224, 8222–8224) und die NMOS-Registry (8010/8011)
lauschen standardmäßig auf *allen* Netzwerkkarten und sind in der Standardeinstellung **ohne Anmeldung** — in einer
Firewall von außen **sperren**, solange du keinen zweiten Rechner anbindest. PostgreSQL, etcd, Patroni (5432…, 2379…, 8008…)
und der Supervisor (8091) lauschen nur auf `127.0.0.1`.

### Mehrere Rechner (Host-Agents, Cluster)

Zwischen den beteiligten Rechnern (nicht ins Internet!) freigeben:

| Richtung | Port | Wozu |
|---|---|---|
| Weitere Hosts → Hauptrechner | TCP **8000** | Host-Agent-Registrierung, API |
| Weitere Hosts → Hauptrechner | TCP **8010** | Nodes melden sich in der Registry an |
| Weitere Hosts → Hauptrechner | TCP **4222–4224** | NATS (Tally, Befehle) |
| Hauptrechner → weitere Hosts | TCP **32768–60999** (Linux-Standardbereich für zufällige Ports; einschränkbar mit `sysctl net.ipv4.ip_local_port_range`) | Orchestrator spricht die Nodes auf dem Host an |
| NATS-Knoten untereinander | TCP 6222–6224 | nur bei NATS-Knoten auf getrennten Rechnern |
| Orchestrator-Cluster | TCP 8300 | Raft zwischen Orchestratoren |
| Orchestrator-Cluster mit virtueller IP | **IP-Protokoll 112** (VRRP) | keepalived zwischen den Orchestratoren |
| Postgres-Cluster auf getrennten Rechnern | TCP 5432/5442/5452, 8008/8018/8028, 2379–2400 | nur bei verteiltem Datenbank-Cluster (siehe `deploy/patroni`, ARCHITECTURE.md §19.3) |

### Medien zwischen Rechnern und zu Geräten (je nach genutzten Bausteinen)

| Baustein | Port | Hinweis |
|---|---|---|
| **MXL** (Rechner-intern) | keiner — gemeinsamer Speicher `/dev/shm/omp-mxl` | gilt nur für Nodes auf **demselben** Rechner |
| MXL-Fabrics (Rechner ↔ Rechner) | frei wählbar, TCP oder RDMA (`OMP_FABRICS_PROVIDER`) | Sender/Empfänger-Gateway |
| **ST 2110 / AES67** | UDP, Ports und Multicast-Gruppen aus den Parametern des Gateways (`OMP_2110_GATEWAY_*`, `OMP_AES67_GATEWAY_*`); PTP: UDP 319/320 | Netz muss Multicast/IGMP und ggf. PTP erlauben |
| **SRT** | UDP, vom Anwender je Gateway gewählt | |
| **WebRTC-Gateway** (Handy) | TCP: HTTPS **9443** (Kamera) / **9444** (Monitor); **UDP**: ICE-Ports per `OMP_WEBRTC_ICE_PORTS` (ein Port je Zuschauer), öffentliche Adresse per `OMP_WEBRTC_PUBLIC_IP` | Handy im selben WLAN: nichts weiter nötig. Handy übers Internet: beide Ports am Router weiterleiten und beide Variablen setzen. Zugang nur mit Einladungs-Token. |

### Firewall-Beispiele (nur wenn du eine aktive Firewall hast)

```sh
# ufw (Ubuntu/Debian): Oberfläche für das lokale Netz
sudo ufw allow from 192.168.1.0/24 to any port 8000 proto tcp
# firewalld (Fedora/openSUSE):
sudo firewall-cmd --permanent --add-port=8000/tcp && sudo firewall-cmd --reload
```

---

## 4a. Netzwerk-Übersicht für die IT und Handy als Kamera

**`make ports`** zeigt für genau diesen Rechner, welcher Port **von wo nach wo** freizuschalten ist, was von außen zu
sperren ist und wo man es einträgt. `make start` gibt dieselbe Übersicht aus und legt sie in
`.run/netzwerk-freischaltungen.txt` ab (zum Weiterleiten). Ports laufender Nodes (Handy, Intercom, Gateways,
Fremdfunktionen) stehen erst darin, wenn die Nodes laufen: **nach dem Starten erneut `make ports`**.

**Handy als Kamera oder Monitor**, Schritt für Schritt (die Nodes bringen HTTPS selbst mit, ein Zusatzprogramm ist nicht nötig):

1. Im Node-Katalog „WebRTC Gateway“ (Kamera bzw. Monitor) starten und im Startdialog **`OMP_WEBRTC_ICE_PORTS`** setzen
   (z. B. 9450 Kamera, 9452-9460 Monitor). Sonst sind die UDP-Ports zufällig und nicht freischaltbar.
2. Freischalten (Handy ↔ Rechner): **TCP 9443** (Kamera) bzw. **TCP 9444** (Monitor) und den gewählten **UDP-Port**.
   `make ports` zeigt die tatsächlich benutzten; läuft eine zweite Instanz, weicht deren HTTPS-Port aus.
3. Im Panel der Instanz eine Einladung anlegen. Die Basis-URL ist mit `https://…` vorbelegt; steht dort eine Adresse, die
   das Handy nicht erreicht (VM, ChromeOS), die richtige IP eintragen. QR-Code scannen, die einmalige Zertifikatswarnung
   bestätigen (selbst signiertes Zertifikat, liegt unter `.run/https/`).

Handy über das Internet: beide Ports am Router weiterleiten und zusätzlich `OMP_WEBRTC_PUBLIC_IP` setzen.
Intercom-Sprechstellen: **TCP 9445** und der Bereich `OMP_WEBRTC_ICE_PORTS` (z. B. `9460-9490`).
Einzelheiten: `docs/BENUTZERHANDBUCH.md`, WebRTC-Gateway.

**Kommentarplätze und andere Gäste von außen** (Benutzerhandbuch, „Kommentarplatz“):

* **Zertifikat:** Ein selbst signiertes reicht nur im eigenen Haus. Für externe Gäste ein vertrauenswürdiges Zertifikat
  für den Rechnernamen als `<name>.crt`/`<name>.key` in das Verzeichnis `OMP_HTTPS_CERT_DIR` legen (oder einen
  Reverse-Proxy davor setzen) und den Gästen Links mit diesem Namen geben.
* **Ports:** TCP 9444 (Bild) und 9445 (Ton), UDP die Bereiche `OMP_WEBRTC_ICE_PORTS` beider Nodes; hinter NAT zusätzlich
  `OMP_WEBRTC_PUBLIC_IP`.
* **TURN** (nur für Netze, die UDP sperren): z. B. coturn mit `use-auth-secret` und `static-auth-secret=<Geheimnis>`,
  TLS auf Port 443; in den Node-Optionen von Intercom und Gateway `OMP_TURN_URLS`
  (`turns:turn.example.org:443?transport=tcp`) und `OMP_TURN_SECRET`. Über ein Relais steigt die Verzögerung.

## 4b. Zusatzfunktionen

| Funktion | Was tun |
|---|---|
| Grafik (OGraf) | Debian/Ubuntu: mit `./install.sh --media` dabei. RHEL-artige Systeme haben kein WPE-Plugin: Container-Paket (`deploy/offline/ograf-container.sh`). |
| Automatische Untertitel | Nicht im Standardbau (Engine und Modelle sind groß). Nach `make nodes`: `make subtitles` (braucht Internet, einige GB, Zeit), dann bei laufendem System `OMP_USER=<admin> OMP_PASSWORD=<passwort> sh deploy/subtitle-asr/import.sh`. Danach steht „Auto-Untertitel“ im Node-Katalog. Entfernen: `sh deploy/subtitle-asr/uninstall.sh`. |

## 4c. Einstellungen (Variablen) und Zertifikate

Eigene Variablen gehören bei `make start` in **`deploy/dev/omp.env`** (`NAME=wert`, je Zeile eine), beim systemd-Dienst in
eine `EnvironmentFile`. Danach neu starten. Welche Variablen für den Betrieb nötig sind (Datenbank-Passwort, NATS-TLS,
mTLS, Metrics-Token, Sicherungs-Passphrase), **wohin die Zertifikate gehören** und was die Warnungen im Log bedeuten:
**`docs/betrieb/ABSICHERN.md`**.

---

## 4d. Stream Deck am Bedienplatz (optional)

Ein **Stream Deck** wird vom **Browser** am Bedienplatz-Rechner gesteuert (WebHID, Chrome/Edge, `localhost` oder `https://`) — nicht vom OMP-Server. Unter
Linux braucht der Benutzer dort Zugriff auf das HID-Gerät: `./install.sh --streamdeck-udev` (oder `make streamdeck-udev`, Vorschau mit
`ARGS=--dry-run`, entfernen mit `ARGS=--remove`) legt dafür eine udev-Regel an (sudo); danach das Gerät einmal abziehen und wieder anstecken, die
Herstellersoftware **schließen**. Verbinden und Belegung: `docs/BENUTZERHANDBUCH.md` §10g.

---

## 5. Zugriff von anderen Rechnern / aus dem Internet

Der Orchestrator spricht Klartext-HTTP. Im lokalen Netz reicht `http://<rechner>:8000`. Für Zugriff von außerhalb
**immer HTTPS** davorsetzen: `make proxy-up` (Caddy, siehe `docs/HANDBUCH.md` §6). Zugangstoken liegen sonst im Klartext
im Netz.

---

## 5a. Autostart beim Boot (systemd)

```bash
./install.sh --systemd                         # Hauptrechner: Container, Supervisor, Orchestrator starten beim Boot
./install.sh --host-agent-service --orchestrator <IP-Hauptrechner> [--label NAME] [--token TOKEN]
                                               # weiterer Rechner als Host (Dienst omp-host-agent)
```

- `--systemd` legt den Dienst `omp` an (Vorlage `deploy/systemd/omp.service`, Platzhalter werden ersetzt) und
  aktiviert `loginctl enable-linger` für rootless Podman. Beim Kaltstart ist Postgres anfangs noch nicht bereit;
  der Dienst wiederholt den Start selbst. Er baut nichts neu — nach Codeänderungen einmal `make start`.
- Der Host-Agent braucht beim **ersten** Start ein Bootstrap-Token (UI → Hosts → Host hinzufügen), danach nicht mehr. Mit der Registrierung erhält er einen eigenen Schlüssel für signierte Kommandos (`state.json`, nicht löschen — sonst Host neu registrieren oder `cmdKey` entfernen, siehe Handbuch Abschnitt 8).
- **Erst-Administrator von einem anderen Rechner:** Solange kein Nutzer existiert, ist die API nur für den Rechner selbst offen. Von außen entweder per SSH-Tunnel auf `localhost:8000` arbeiten oder vorübergehend `OMP_BOOTSTRAP_OPEN=1` (bzw. `OMP_BOOTSTRAP_TOKEN` + Kopfzeile `X-Bootstrap-Token`) setzen.
  Auf dem Host vorher `./install.sh --media`, sonst gibt es keine Medien-Nodes.
- Instanzen (Source, Viewer …), die vor einem Neustart liefen, werden nach dem Start automatisch wiederhergestellt.
- Zweiter Orchestrator (Raft-Cluster, 2 Knoten = kein Quorum bei Ausfall!): Vorlagen `deploy/systemd/omp-orchestrator-peer.service`
  und `omp-pg-proxy@.socket` (Postgres nur für den Peer freigeben); Adressen sind standortspezifisch und von Hand anzupassen.
- Virtuelle IP für den Cluster (Browser und Host-Agents finden nach einem Ausfall den anderen Orchestrator):
  `OMP_VIP_PASSWORD=… ./install.sh --vip 192.168.0.100/24 --vip-peers 192.168.0.60,192.168.0.61` auf jedem
  Orchestrator-Rechner; Einzelheiten und Grenzen: Benutzerhandbuch, Abschnitt „Cluster“.

## 5b. Aufräumen (Logs, Datenbank, Medien)

Unter **Administration → Aufräumen** (Handbuch, Abschnitt „Aufräumen“). Ohne Zutun gilt: Logdateien in `.run` werden ab 50 MB
komprimiert archiviert (5 Archive), alte Datenbankeinträge stündlich gelöscht. Vorbelegung per Umgebung:
`OMP_LOG_FILE_MAX_MB`, `OMP_LOG_FILE_KEEP`, `OMP_LOG_DIR`, `OMP_ASRUN_RETENTION_DAYS` (90),
`OMP_PLAYOUT_JOURNAL_RETENTION_DAYS` (30), `OMP_JOB_RETENTION_DAYS` (90); 0 = nie löschen. **Nach einem Update** werden
Job-Verläufe und Playout-Journal erstmals gekürzt. Medien werden nur gelöscht, wenn jemand eine Regel anlegt.

## 6. Häufige Probleme

| Meldung / Symptom | Ursache und Abhilfe |
|---|---|
| `make start` bricht mit Preflight-Fehler ab | Die Meldung nennt den Befehl zur Behebung; Details mit `make preflight`. |
| „Port … is in use" (Preflight-Meldungen sind englisch) | Ein früherer Lauf oder anderes Programm: `ss -ltnp \| grep :<port>`; eigener Altlauf: `make stop`. |
| Podman: „cannot find UID/GID" / rootless-Fehler | `sudo usermod --add-subuids 100000-165535 --add-subgids 100000-165535 $USER && podman system migrate` |
| Dienst `omp`/`omp-host-agent`: Container starten nicht (`mount proc … Operation not permitted`), von Hand geht es | Units aus älteren Versionen setzen `ProtectKernelLogs=yes`. `sudo systemctl edit omp`, darin `[Service]` und `ProtectKernelLogs=no`, dann `sudo systemctl restart omp` (auf weiteren Hosts `omp-host-agent`). |
| Images lassen sich nicht laden | Internet/Proxy prüfen, oder auf anderem Rechner `podman save` / hier `podman load`. |
| Nodes starten nicht: `libmxl.so … cannot open shared object file` | MXL fehlt: `./install.sh --media` (oder `deploy/dev/install-mxl.sh`). |
| Node-Liste in der Oberfläche leer | Medien-Nodes nicht gebaut: `make nodes` (oder `./install.sh --media`). |
| Oberfläche zeigt Seite, aber leer / alte Version | Browser-Cache leeren; nach UI-Änderungen `make start` (baut neu). |
| Node-Start: `Illegal instruction` (SIGILL), Crash-Loop | CPU ohne AVX2 (z. B. generisches QEMU-CPU-Modell): libmxl wurde für AVX2 gebaut. `deploy/dev/install-mxl.sh` erneut ausführen (wählt die Ziel-CPU nach `/proc/cpuinfo`, Override `MXL_TARGET_ARCH`), oder in der VM den CPU-Typ `host` wählen. |
| Orchestrator sieht keine Nodes, `registry poll failed … connection reset` | `localhost` löst zu `::1` auf, Podman 5 (pasta) setzt diese Verbindungen zurück. Standard ist jetzt `http://127.0.0.1:8010`; eigene `OMP_REGISTRY_URL` ebenfalls mit `127.0.0.1`. `make preflight` meldet den Fall. |
| Kein Raft-Leader (`state: Candidate`), nichts startet | Zweiter Orchestrator als Voter eingetragen, aber nicht erreichbar bzw. Leader lauscht nur auf `127.0.0.1:8300`. Für Cluster `OMP_RAFT_LISTEN=<IP>:8300` setzen; der Beitritt wird sonst abgelehnt. |
| Host-Agent: `unknown catalog type … on this host` | Katalog nicht gefunden: Agent aus dem Repo starten (`./bin/omp-host-agent`) oder `OMP_HOST_AGENT_CATALOG_PATH=…/deploy/catalog.json` setzen. |
| Node auf entferntem Host: UI zeigt 502 | Node meldete sich mit `127.0.0.1`. Der Host-Agent setzt `OMP_HOST` jetzt automatisch; Override: `OMP_HOST_AGENT_ADVERTISE_HOST`. |
| Handy: Kamera lässt sich nicht freigeben (Seite ist `http://`) | Gateway-Nodes bieten HTTPS an (`OMP_HTTPS=1`, im Katalog gesetzt); im Einladungs-Panel ist die Basis-URL dann `https://…` vorbelegt. Instanz nach dem Update neu starten, Zertifikatswarnung am Handy einmal bestätigen. |
| Weitere Hosts erscheinen nicht | Ports aus Abschnitt 4 (Mehrere Rechner) prüfen, Host-Agent-Log ansehen. |

Logs: `.run/orchestrator.log`, `.run/supervisor.log`; Container: `podman logs omp-nats-1`, `podman logs omp-nmos-registry`.
Weitere Fehlerbilder: `docs/HANDBUCH.md` §8.

---

## 7. Manuelle Installation (ohne `install.sh`)

```sh
# Debian/Ubuntu — für andere Distributionen: Paketnamen in install.sh nachlesen
sudo apt-get install -y podman make curl openssl git unzip iproute2 uidmap slirp4netns
curl -fsSL https://deno.land/install.sh | sh                  # Deno
# Go ≥ 1.26 von https://go.dev/dl/ nach /usr/local/go
export PATH=/usr/local/go/bin:$HOME/.deno/bin:$HOME/.cargo/bin:$PATH
make preflight                      # prüft alles, nennt Abhilfen
make start                          # Grundsystem

# nur für Medien-Bausteine:
sudo apt-get install -y build-essential pkg-config cmake ninja-build bison flex clang libclang-dev ffmpeg \
  libgstreamer1.0-dev libgstreamer-plugins-base1.0-dev gstreamer1.0-plugins-{base,good,bad,ugly} gstreamer1.0-x gstreamer1.0-libav gstreamer1.0-tools
curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh   # Rust
./deploy/dev/install-mxl.sh         # MXL (lange)
make nodes                          # Medien-Nodes bauen
```

## 8. Deinstallieren / Zurücksetzen

```sh
make stop ARGS=--all   # ACHTUNG: stoppt auch NATS/Registry/Postgres und löscht die Postgres-Daten (kein Volume-Mount)
make down              # entfernt die Container — ebenfalls inkl. Postgres-Daten (Nutzer, Layouts, Workflows)
```

Vorher sichern: Oberfläche → Administration → Backup (siehe `docs/HANDBUCH.md` §5).

---

## 9. Optional: Blend-Bildratenwandlung (Plugin `avvideofilter`)

Normalerweise wandelt OMP Bildraten mit GStreamers `videorate`: Bilder werden **verworfen oder verdoppelt**
(z. B. 25 → 30 fps: jedes sechste Bild doppelt, was bei Schwenks ruckelt). Mit dem optionalen Plugin
**`avvideofilter`** (Fremdprojekt von emcodem, <https://github.com/emcodem/avvideofilter>, LGPL-2.1+, bringt ein
eigenes FFmpeg mit) kann ein Node stattdessen **überblenden** (FFmpeg-Filter `framerate`).
Plugin und die ursprüngliche Integration stammen von **emcodem** (Vorschlag im Issue `pipeline-controller#2`); Lizenz- und
Herkunftsangaben: `THIRD-PARTY-NOTICES.md`.

**Wo es wirkt:** aktuell im **Scaler** (`omp-scaler`), Einstellung **Bildratenwandlung** = `blend`
(Umgebungsvariable `OMP_FRAMERATE_CONVERSION=blend`). Bei gleicher Quell- und Zielrate bleibt das Bild unverändert.
Preview, Multiviewer und alle anderen Nodes behalten `videorate`.

**Kosten (Richtwerte, 720p, gemessen):** beim Herunterrechnen (60→25, 30→25) praktisch gleich teuer wie `videorate`;
beim Hochrechnen (25→30) etwa doppelte CPU. **Latenz** (gemessen, Blitzbild-Laufzeit gegenüber `videorate`, `nodes/omp-scaler/examples/rate_check.rs`): 30→25 fps +9 ms,
60→25 fps +13 ms, 25→50 fps +43 ms — der Filter braucht ein Eingangsbild Vorlauf. Bei **gleicher** Quell- und Zielrate
wird die Stufe ausgelassen (+0 ms). Der Scaler meldet dem Latenzbudget bei `blend` als Obergrenze `1 + ⌈Zielrate/24⌉` Bilder
(25 fps: 3, 50 fps: 4).

**Ohne das Plugin ändert sich nichts:** Ist es nicht installiert oder auf dem System nicht ladbar, schreibt der Node
einmal eine Warnung ins Log und läuft mit `videorate` weiter; der Parameter `frameRateConversion` zeigt, was wirklich
läuft.

**Voraussetzungen:** Linux x86_64, glibc ≥ 2.35 (Debian 12+, Ubuntu 22.04+), GStreamer ≥ 1.20.

### 9.1 Mit Internet

`./install.sh --media` installiert das Plugin automatisch mit (Version und SHA256 sind in
`deploy/dev/avvideofilter.version` fest angepinnt; `--no-avvideofilter` lässt es weg). Nachträglich oder einzeln:

```sh
./deploy/dev/install-avvideofilter.sh           # lädt, prüft SHA256, installiert
./deploy/dev/install-avvideofilter.sh --check   # wird es geladen?
```

Ziel ist `~/.local/share/gstreamer-1.0/plugins` — dort findet GStreamer es ohne weitere Einstellung. Nodes, die vor
der Installation liefen, müssen **neu gestartet** werden (Plugin-Prüfung einmal je Prozess).

### 9.2 Rechner ohne Internetzugang

Das Plugin ist ein einzelnes, rund 10 MB großes Archiv. Auf einem Rechner **mit** Internet (oder Datenträger):

1. Archiv holen (Dateiname und Version stehen in `deploy/dev/avvideofilter.version`):

   ```sh
   curl -fLO https://github.com/emcodem/avvideofilter/releases/download/v0.1.2/avvideofilter-linux-amd64-glibc2.35-gst1.20.tar.gz
   sha256sum avvideofilter-linux-amd64-glibc2.35-gst1.20.tar.gz
   # muss 5a0a128d1033d9e8f76756c1840a7be08e1da94db04b14230bfcd9fed6d2d5ea ergeben
   ```

2. Per USB-Stick/`scp` auf den Zielrechner bringen.
3. Dort **eine** der drei Möglichkeiten:

   ```sh
   # a) Archiv beim Installieren angeben
   ./install.sh --media --avvideofilter-archive /pfad/avvideofilter-linux-amd64-glibc2.35-gst1.20.tar.gz
   # b) nachträglich, nur das Plugin
   ./deploy/dev/install-avvideofilter.sh --archive /pfad/avvideofilter-linux-amd64-glibc2.35-gst1.20.tar.gz
   # c) Archiv nur ablegen — wird automatisch gefunden (auch von install.sh)
   mkdir -p deploy/dev/vendor && cp avvideofilter-*.tar.gz deploy/dev/vendor/
   ```

4. Prüfen: `./deploy/dev/install-avvideofilter.sh --check` (oder `make preflight`), dann die betroffenen Nodes
   neu starten und im Scaler **Bildratenwandlung = blend** einstellen; der Parameter `frameRateConversion`
   muss `blend` zeigen (steht dort `videorate`, fehlt das Plugin oder ist nicht ladbar).

Das Archiv wird **immer** gegen den angepinnten SHA256 geprüft; bei Abweichung wird nichts installiert (Exit 2).
Beim Hash-Test wird auch eine ältere/neuere Version abgelehnt — für ein Update erst `avvideofilter.version` anpassen.
Ohne Internet braucht das Plugin sonst nichts nach (kein Nachladen zur Laufzeit). Die Offline-Installation des
**gesamten Systems** (Container-Images, Systempakete, fertige Binaries, dieses Plugin inklusive) steht in
`docs/betrieb/OFFLINE-INSTALLATION.md`; dort wird das Plugin automatisch aus dem Paket installiert.

**Lizenz-Hinweis:** Plugin und das enthaltene FFmpeg sind LGPL-2.1-or-later; die Lizenztexte liegen im Archiv
(`COPYING`, `avvideofilter-ffmpeg/`) und werden mit installiert. OMP selbst linkt das Plugin nicht, sondern lädt es
zur Laufzeit über GStreamer.

**Entfernen:** `rm -rf ~/.local/share/gstreamer-1.0/plugins/{libgstavvideofilter.so,avvideofilter-ffmpeg}`;
GStreamer-Registry bei Bedarf mit `rm ~/.cache/gstreamer-1.0/registry.*.bin` neu aufbauen lassen.
