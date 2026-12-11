# Entwurf: Kubernetes als zusätzliche Betriebsart

Stand 2026-12-11. **Nicht umgesetzt.** Prozess-, Podman- und Quadlet-Betrieb bleiben unverändert und der Standard. Kubernetes kommt
als weitere Möglichkeit dazu, Hosts bereitzustellen und darauf Nodes zu starten.

## 1. Ziel und Grenze

Ziel: Rechenleistung durch zusätzliche Cluster-Knoten (x86_64 oder ARM64) erweitern.

Die Grenze setzt MXL: Shared Memory gibt es nur innerhalb eines Hosts. Verteilt werden deshalb **Verbünde** (über MXL verbundene
Nodes, `ARCHITECTURE.md` §31), nicht beliebige einzelne Pods. Ein Verbund, der auf einen Knoten nicht passt, braucht zwischen den
Knoten ein Gateway (Fabrics, ST 2110, SRT). Ein einzelner Node (etwa ein Mischer) wird durch Kubernetes nicht schneller.

## 2. Vorschlag: der Host-Agent startet Pods

`omp-host-agent` läuft als **DaemonSet**, ein Agent je Cluster-Knoten. Jeder Knoten erscheint im Orchestrator als gewöhnlicher Host.
Neu ist nur eine dritte Startart im Agenten neben Prozess und Podman: Er legt über die Kubernetes-API einen Pod mit `nodeName` des
eigenen Knotens an, stoppt ihn und übernimmt nach einem Neustart die laufenden Pods (Label mit Instanz-ID).

Unverändert bleiben Orchestrator, Platzierung, Verbünde, Umzug, Failover, Telemetrie, Kommando-Signaturen und der agent-lokale
Katalog als Sicherheitsgrenze.

Abweichung von `ARCHITECTURE.md` §18.6: Dort spricht der Orchestrator auf k3s-Hosts direkt die k3s-API. Das wäre ein zweiter
Steuerweg mit eigener Platzierung und eigenem Failover. Bei Annahme dieses Entwurfs wird §18.6 angepasst.

Verworfen:
- **Eigener Operator mit CRDs:** viel neuer Code, und Kubernetes-Scheduler und OMP-Platzierung entschieden gegeneinander.
- **Agent startet Prozesse im eigenen Pod:** ein Neustart des Agenten beendete alle Nodes.

## 3. Festlegungen je Pod

| Thema | Festlegung |
|---|---|
| Image | ein gemeinsames Image mit allen Node-Binaries, GStreamer und libmxl, je Architektur (amd64, arm64); Zusatzimages (OGraf, Intercom, ASR) bleiben eigene |
| Netz | `hostNetwork` — Nodes wählen freie Ports und melden ihre Adresse in NMOS, wie heute; ST-2110-Multicast braucht es ohnehin |
| MXL-Domain | `hostPath` auf ein Verzeichnis unter `/dev/shm`, vom Agenten angelegt, nur die Domain des Nodes eingehängt |
| Rechte | gleiche UID für alle Nodes einer Domain, nicht privilegiert; Echtzeitpriorität nur mit `SYS_NICE` auf Anforderung |
| CPU/RAM | `requests` aus den gemessenen Lastprofilen; keine CPU-Limits (Drosseln erzeugt Bildaussetzer) |
| Neustart | `restartPolicy` entsprechend der heutigen Neustart-Regel des Launchers, nicht zusätzlich dazu |
| Knoten | inotify-Grenzen wie im Installer; Karten (SDI/ST 2110) nur über Knoten-Label und Device-Plugin |

Steuerdienste (Orchestrator, PostgreSQL, NATS, Registry) bleiben, wo sie sind, auch außerhalb des Clusters.

## 4. Stufen

1. **Gemeinsames Image** für amd64 und arm64, in der CI gebaut. Nützt auch ohne Kubernetes.
2. **Startart „Pod“** im Host-Agent und Manifeste (DaemonSet, ServiceAccount mit Rechten nur auf Pods im eigenen Namespace).
   Prüfung: k3s in der CI, Quelle und Viewer starten, MXL-Flow zwischen zwei Pods lesen, Agent neu starten, Pods laufen weiter.
3. **Zwei Knoten:** Platzierung, Umzug und Failover mit Verbünden.
4. **Knotenübergreifende Signale** über die vorhandenen Gateways.
5. **Elastik** (Knoten bei Bedarf zu- und abschalten): erst nach 3, siehe offene Fragen.

## 5. Offene Fragen

- **Cluster-Autoscaler:** Mit `nodeName` am Scheduler vorbei entstehen keine wartenden Pods, also auch kein automatisches Wachsen.
  Entweder fordert OMP Knoten selbst an, oder der Scheduler bekommt die Wahl und OMP gibt nur Affinitäten vor.
- **Registry der Images:** eigene im Haus oder öffentliche; offline wie beim Offline-Paket als Archiv.
- **Wer darf `hostPath` und `hostNetwork`?** In verwalteten Clustern oft durch Richtlinien gesperrt; Zielumgebung klären.
- **ARM64:** Bau und Tests laufen in der CI. Leistung je Signal und damit der Preisvorteil sind **nicht gemessen**.
