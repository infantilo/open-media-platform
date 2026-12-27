#!/usr/bin/env bash
# Netzwerk-Übersicht für Netzwerk/IT: welche Freischaltungen braucht DIESER Rechner, von wo nach wo.
# Liest den tatsächlichen Stand (Einstellungen, laufende Nodes und Container). Aufruf: make ports
# Ändert nichts, öffnet keine Ports.
set -uo pipefail

IP="$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -1)"
IP="${OMP_PUBLIC_HOST:-${IP:-<IP dieses Rechners>}}"
SS="$(ss -ltnpH 2>/dev/null)"
open_on_all() { printf '%s\n' "$SS" | awk '{print $4}' | grep -Eq "^(0\.0\.0\.0|\*|\[::\]):$1$"; }
ports_of_pid() { printf '%s\n' "$SS" | grep "pid=$1," | awk '{n=split($4,a,":"); if ($4 !~ /^127\./) print a[n]}' | sort -un | paste -sd, -; }
env_of() { tr '\0' '\n' <"/proc/$1/environ" 2>/dev/null | sed -n "s/^$2=//p" | head -1; }
# Nur echte Programme (nicht Shells, in deren Befehlszeile der Name vorkommt).
pids_of() { for e in /proc/[0-9]*/exe; do x="$(readlink "$e" 2>/dev/null)" || continue; x="${x% (deleted)}"; [[ "${x##*/}" =~ ^($1)$ ]] && { x="${e%/exe}"; echo "${x#/proc/}"; }; done; }
row() { printf '  %-26s %-34s %s\n' "$1" "$2" "$3"; }
head_() { printf '\n%s\n' "$1"; row "PORT" "VON → NACH" "WOZU"; }

ORCH_PID="$(pids_of omp-orchestrator | head -1)"
listen="${ORCH_PID:+$(env_of "$ORCH_PID" OMP_LISTEN)}"; listen="${listen:-${OMP_LISTEN:-:8000}}"; HTTP="${listen##*:}"

echo "=================================================================================="
echo " OpenMediaPlatform — Freischaltungen für Netzwerk/IT.  Dieser Rechner: $IP"
echo "=================================================================================="

head_ "1) IMMER (sonst kann niemand arbeiten)"
row "TCP $HTTP" "Bedienplätze → $IP" "Oberfläche und API (http://$IP:$HTTP)"
podman ps --format '{{.Names}}' 2>/dev/null | grep -qx omp-caddy &&
  row "TCP 8443, 9441" "Bedienplätze/Handy → $IP" "HTTPS (Caddy); dann 8443 statt $HTTP freigeben"
ui="${ORCH_PID:+$(env_of "$ORCH_PID" OMP_UI_ORIGIN_LISTEN)}"
[ -n "$ui" ] && row "TCP ${ui##*:}" "Bedienplätze → $IP" "zweiter Ursprung für Node-Oberflächen"

found=0
section() { [ "$found" = 1 ] || { head_ "2) FÜR LAUFENDE FUNKTIONEN (nach dem Starten weiterer Nodes erneut: make ports)"; found=1; }; }

# HTTPS-Port eines Nodes: der feste aus dem Katalog; ist er belegt (zweite Instanz), nimmt der Node einen freien.
https_ports() {
  local fixed all; fixed="$(env_of "$1" OMP_HTTPS_PORT)"; all="$(ports_of_pid "$1")"
  if [ -n "$fixed" ] && [[ ",$all," == *",$fixed,"* ]]; then echo "$fixed"; else echo "$all"; fi
}
# KI-Zugang über das Netz (omp-mcp, nur wenn ausdrücklich eingeschaltet und nicht nur lokal gebunden).
for pid in $(pids_of omp-mcp); do
  l="$(env_of "$pid" OMP_MCP_HTTP_LISTEN)"
  case "$l" in "" | 127.* | localhost:* | "[::1]"*) continue ;; esac
  section; row "TCP ${l##*:}" "KI-Client → $IP" "MCP über HTTPS (omp-mcp)"
done
# Handy-Kamera / -Monitor (WebRTC): Seite per HTTPS (TCP), Bild und Ton per UDP.
for pid in $(pids_of omp-webrtc-gateway); do
  section; tcp="$(https_ports "$pid")"; udp="$(env_of "$pid" OMP_WEBRTC_ICE_PORTS)"; [ -n "$udp" ] || udp="$(env_of "$pid" OMP_WEBRTC_ICE_PORT)"
  [ -n "$tcp" ] && row "TCP $tcp" "Handy → $IP" "Handy-Seite (https://$IP:${tcp%%,*})"
  if [ -n "$udp" ] && [ "$udp" != 0 ]; then row "UDP $udp" "Handy ↔ $IP" "Bild und Ton vom/zum Handy"
  else row "UDP zufällig!" "Handy ↔ $IP" "nicht freischaltbar: Option OMP_WEBRTC_ICE_PORTS setzen"; fi
done
for c in $(podman ps --format '{{.Names}}' 2>/dev/null | grep '^omp-phone-https-'); do
  section; p="${c##*-}"; row "TCP $((p + 1000))" "Handy → $IP" "HTTPS vor der Handy-Seite (Node-Port $p)"
done
for pid in $(pids_of omp-intercom); do
  section; tcp="$(https_ports "$pid")"; r="$(env_of "$pid" OMP_WEBRTC_ICE_PORTS)"
  [ -n "$tcp" ] && row "TCP $tcp" "Sprechstellen → $IP" "Intercom-Seite (HTTPS)"
  if [ -n "$r" ]; then row "UDP $r" "Sprechstellen ↔ $IP" "Intercom-Ton"
  else row "UDP zufällig!" "Sprechstellen ↔ $IP" "nicht freischaltbar: Option OMP_WEBRTC_ICE_PORTS=min-max setzen"; fi
done
# ST 2110 / AES67 / SRT: Ports stehen in der Umgebung des laufenden Gateways.
for pid in $(pids_of 'omp-2110-gateway.*|omp-aes67-gateway.*|omp-srt-gateway.*|omp-contribution.*'); do
  name="$(basename "$(readlink "/proc/$pid/exe" 2>/dev/null)")"
  while IFS='=' read -r k v; do
    [ -n "$v" ] && [ "$v" != 0 ] || continue; section
    case "$k" in *DEST*) dir="$IP → Empfänger" ;; *) dir="Sender → $IP" ;; esac
    row "UDP $v" "$dir" "$name ($k)"
  done < <(tr '\0' '\n' <"/proc/$pid/environ" 2>/dev/null | grep -E '^OMP_(2110|AES67|SRT)_[A-Z_]*PORT=')
  uri="$(env_of "$pid" OMP_CONTRIB_URI)"; [ -n "$uri" ] && { section; row "UDP ${uri##*:}" "Gegenstelle ↔ $IP" "$name (SRT/RIST-Leitung)"; }
done
# Fremdfunktionen (Container im Host-Netz): der Browser lädt ihre Oberfläche DIREKT von ihrem Port.
for c in $(podman ps --format '{{.Names}}' 2>/dev/null); do
  e="$(podman inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$c" 2>/dev/null)"
  web="$(printf '%s\n' "$e" | sed -n 's/^WEB_PORT=//p')"; [ -n "$web" ] || continue; section
  row "TCP $web" "Bedienplätze → $IP" "Oberfläche der Fremdfunktion $c"
  srt="$(printf '%s\n' "$e" | sed -n 's/^SRT_PORT_RANGE=//p')"
  [ -n "$srt" ] && row "UDP $srt" "SRT-Gegenstellen ↔ $IP" "SRT ($c)"
done

head_ "3) NUR wenn weitere Rechner (Host-Agent, Cluster) angeschlossen werden — nur intern, nie Internet"
range="$(awk '{print $1"-"$2}' /proc/sys/net/ipv4/ip_local_port_range 2>/dev/null)"
row "TCP $HTTP, 8010" "weitere Hosts → $IP" "Anmeldung des Agenten, NMOS-Registry"
row "TCP 4222-4224" "weitere Hosts → $IP" "NATS (Befehle, Tally)"
row "TCP ${range:-32768-60999}" "$IP → weitere Hosts" "Steuerung der Nodes dort"
row "TCP 8300, 6222-6224" "zwischen Hauptrechnern" "nur beim Orchestrator-/NATS-Cluster"

printf '\n4) VON AUSSEN SPERREN (lauschen auf allen Netzwerkkarten, in der Grundeinstellung ohne Anmeldung)\n'
warn=""
for p in 4222 4223 4224 8222 8223 8224 8010 8011 6222 6223 6224; do open_on_all "$p" && warn="$warn $p"; done
echo "  TCP${warn:- (derzeit keiner)}   → Absichern: docs/betrieb/ABSICHERN.md"

printf '\nWO EINTRAGEN\n'
echo "  - Firewall dieses Rechners, z. B. (Netz anpassen):"
if command -v firewall-cmd >/dev/null 2>&1; then echo "      sudo firewall-cmd --permanent --add-port=$HTTP/tcp && sudo firewall-cmd --reload"
else echo "      sudo ufw allow from 192.168.1.0/24 to any port $HTTP proto tcp"; fi
echo "  - Firewall zwischen den Netzen (Bedienplätze, WLAN der Handys, Rechner) und bei Zugriff von außen der Router."
case "$IP" in 100.115.92.*) echo "  - ACHTUNG ChromeOS-Linux: zusätzlich unter Einstellungen → Linux → Portweiterleitung eintragen (Adresse = WLAN-IP des Geräts)." ;; esac
command -v systemd-detect-virt >/dev/null 2>&1 && v="$(systemd-detect-virt 2>/dev/null)" && [ "$v" != none ] &&
  echo "  - Dieser Rechner läuft virtualisiert ($v): ist er per NAT angebunden, die Ports auch am Gastgeber weiterleiten."
echo
echo "HANDY ALS KAMERA/MONITOR: Der Node liefert die Handy-Seite selbst per HTTPS (Kamera TCP 9443, Monitor TCP 9444)."
echo "  Dazu je Instanz UDP-Ports festlegen (OMP_WEBRTC_ICE_PORTS). Ausführlich: docs/INSTALLATION.md, Abschnitt 4a."
