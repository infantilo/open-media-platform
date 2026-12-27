#!/usr/bin/env bash
# OpenMediaPlatform — Installationsassistent / setup wizard (ohne Internet / works offline), Deutsch + English.
#
#   ./setup.sh               Hauptrechner oder weiteren Host einrichten (aus dem entpackten Paket)
#   ./setup.sh add-host      auf dem Hauptrechner: Beitrittscode für einen weiteren Host erzeugen
#   ./setup.sh ports         nur die benötigten Netzwerk-Ports anzeigen (für die Netzwerk-/Firewall-Verwaltung)
#   ./setup.sh --text        ohne Fenster-Dialoge (reine Textfragen)
#
# Ohne Rückfragen (Automatisierung/Tests): OMP_SETUP_UNATTENDED=1 und die Antworten als Umgebungsvariablen:
#   OMP_SETUP_LANG=de|en  OMP_SETUP_ROLE=main|host  OMP_SETUP_TARGET=VERZ  OMP_SETUP_AUTOSTART=yes|no
#   OMP_SETUP_CLUSTER=yes|no (weitere Hosts geplant)  OMP_SETUP_ADMIN_USER  OMP_SETUP_ADMIN_PASSWORD
#   OMP_SETUP_ADDRESS=IP (Adresse des Hauptrechners)  OMP_SETUP_JOIN_CODE  OMP_SETUP_LABEL
#   OMP_SETUP_TIMEZONE=Europe/Vienna  OMP_SETUP_NTP=SERVER  OMP_SETUP_MEDIA_DIR=VERZ  OMP_SETUP_HTTPS=yes|no
#   OMP_SETUP_BROWSERMEDIA=yes|no  OMP_SETUP_RTPBUF=yes|no  OMP_SETUP_NEW_HOST_IP=IP
#   OMP_SETUP_USERS="name:rolle:passwort …" (Rolle: view|operate|configure|admin)
#
# Der Assistent fragt, erklärt, ruft install-offline.sh auf und richtet danach ein (Videospeicher, Uhr, Firewall,
# Start, Konten, Zusatz-Nodes bzw. Anmeldung am Hauptrechner). Technische Ausgaben stehen im Protokoll.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [ -f "$HERE/MANIFEST.json" ]; then BUNDLE="$HERE"; TARGET_DEFAULT="$HOME/OpenMediaPlatform"
else BUNDLE=""; TARGET_DEFAULT="$(cd "$HERE/../.." && pwd)"; fi

MODE=install; TEXT=0
for a in "$@"; do
  case "$a" in
    add-host) MODE=addhost ;;
    ports) MODE=ports ;;
    --text) TEXT=1 ;;
    -h|--help) sed -n '2,19p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "Unbekannte Option / unknown option: $a (--help)" >&2; exit 2 ;;
  esac
done
UNATTENDED="${OMP_SETUP_UNATTENDED:-0}"
UI_LANG="${OMP_SETUP_LANG:-}"
URL="${OMP_URL:-http://localhost:8000}"
TITLE="OpenMediaPlatform"
LOG="${OMP_SETUP_LOG:-$HOME/omp-setup.log}"

have() { command -v "$1" >/dev/null 2>&1; }
t() { if [ "$UI_LANG" = en ]; then printf '%s' "$2"; else printf '%s' "$1"; fi; }
say() { printf '\n\033[1m==> %s\033[0m\n' "$*"; }
NOTES=()
note() { NOTES+=("$*"); printf '    ! %s\n' "$*"; }
die() { printf '\n%s %s\n' "$(t FEHLER: ERROR:)" "$*" >&2; exit 1; }

# ---- Dialoge: whiptail, sonst Textfragen; unbeaufsichtigt: Umgebungsvariable oder Vorgabe --------------------------
# Jede Frage bekommt einen erklärenden Text (was, warum, Empfehlung).
use_tui() { [ "$TEXT" = 0 ] && [ "$UNATTENDED" != 1 ] && have whiptail && [ -t 0 ] && [ -t 2 ]; }
cancelled() { die "$(t 'Abgebrochen.' 'Cancelled.')"; }
dim() { # Text Zusatzzeilen -> setzt H (Höhe), W, SCROLL
  local lines max
  W=78; lines=$(printf '%s\n' "$1" | fold -s -w $((W - 6)) | wc -l); H=$((lines + $2)); SCROLL=()
  max=$(( $(tput lines 2>/dev/null || echo 24) - 2 ))
  if [ "$H" -gt "$max" ]; then H=$max; SCROLL=(--scrolltext); fi
}
box() { # whiptail mit übersetzten Knöpfen
  whiptail --title "$TITLE" --ok-button "$(t Weiter Next)" --cancel-button "$(t Abbrechen Cancel)" \
    --yes-button "$(t Ja Yes)" --no-button "$(t Nein No)" "$@"
}
msg() { # Text
  if use_tui; then dim "$1" 7; box "${SCROLL[@]}" --msgbox "$1" "$H" "$W"
  else printf '\n%s\n' "$1"; [ "$UNATTENDED" = 1 ] || { read -r -p "$(t '[Eingabetaste] weiter ' '[Enter] to continue ')" _ || cancelled; }; fi
}
ask() { # VARNAME Erklärung Vorgabe [Umgebungsvariable]
  local _v _env="${4:-}"
  if [ -n "$_env" ] && [ -n "${!_env:-}" ]; then _v="${!_env}"
  elif [ "$UNATTENDED" = 1 ]; then _v="$3"
  elif use_tui; then dim "$2" 9; _v="$(box --inputbox "$2" "$H" "$W" "$3" 3>&1 1>&2 2>&3)" || cancelled
  else printf '\n%s\n' "$2"; read -r -p "> [$3]: " _v || cancelled; _v="${_v:-$3}"; fi
  printf -v "$1" '%s' "$_v"
}
ask_secret() { # VARNAME Erklärung
  local _v
  if use_tui; then dim "$2" 9; _v="$(box --passwordbox "$2" "$H" "$W" 3>&1 1>&2 2>&3)" || cancelled
  else printf '\n%s\n' "$2"; read -r -s -p "> " _v || cancelled; echo; fi
  printf -v "$1" '%s' "$_v"
}
yesno() { # Erklärung+Frage Vorgabe(yes|no) [Umgebungsvariable]
  local _a _env="${3:-}"
  if [ -n "$_env" ] && [ -n "${!_env:-}" ]; then [ "${!_env}" = yes ]; return; fi
  if [ "$UNATTENDED" = 1 ]; then [ "$2" = yes ]; return; fi
  if use_tui; then
    dim "$1" 7
    local extra=(); [ "$2" = yes ] || extra=(--defaultno)
    box "${SCROLL[@]}" "${extra[@]}" --yesno "$1" "$H" "$W"
  else
    printf '\n%s\n' "$1"
    read -r -p "> [$([ "$2" = yes ] && t J/n Y/n || t j/N y/N)]: " _a || cancelled
    case "${_a:-$2}" in j|J|y|Y|yes|ja) return 0 ;; *) return 1 ;; esac
  fi
}
choose() { # VARNAME Erklärung Umgebungsvariable wert1 text1 [wert2 text2 …]
  local _var="$1" _q="$2" _env="$3" _v _n _i _items; shift 3
  if [ -n "$_env" ] && [ -n "${!_env:-}" ]; then _v="${!_env}"
  elif [ "$UNATTENDED" = 1 ]; then _v="$1"
  elif use_tui; then
    _items=$(($# / 2)); dim "$_q" $((_items + 8))
    _v="$(box --notags --menu "$_q" "$H" "$W" "$_items" "$@" 3>&1 1>&2 2>&3)" || cancelled
  else
    printf '\n%s\n' "$_q"; local _all=("$@")
    for ((_i = 0; _i < ${#_all[@]}; _i += 2)); do printf '  %d) %s\n' $((_i / 2 + 1)) "${_all[_i + 1]}"; done
    while :; do
      read -r -p "$(t 'Nummer' 'Number') [1]: " _n || cancelled; _n="${_n:-1}"
      [[ "$_n" =~ ^[0-9]+$ ]] && [ "$_n" -ge 1 ] && [ $((_n * 2)) -le ${#_all[@]} ] && break
    done
    _v="${_all[(_n - 1) * 2]}"
  fi
  printf -v "$_var" '%s' "$_v"
}

# Ein Arbeitsschritt: verständliche Zeile auf dem Bildschirm, technische Ausgabe ins Protokoll.
step() { # Beschreibung Befehl…
  local text="$1" pid rc=0; shift
  printf '  … %s ' "$text"; printf '\n===== %s: %s =====\n' "$(date +%T)" "$text" >>"$LOG"
  "$@" >>"$LOG" 2>&1 & pid=$!
  while kill -0 "$pid" 2>/dev/null; do sleep 3; [ ! -t 1 ] || printf '.'; done
  wait "$pid" || rc=$?
  if [ "$rc" = 0 ]; then printf ' %s\n' "$(t 'fertig' 'done')"; return 0; fi
  printf ' %s\n' "$(t 'FEHLGESCHLAGEN' 'FAILED')"; echo "-----"; tail -n 25 "$LOG" | cut -c1-200; echo "-----"
  return "$rc"
}

# ---- Netzwerk-Ports --------------------------------------------------------------------------------------------------
port_range() { awk '{print $1"-"$2}' /proc/sys/net/ipv4/ip_local_port_range 2>/dev/null || echo 32768-60999; }
ports_main() { # Adresse
  if [ "$UI_LANG" = en ]; then cat <<EOP
NETWORK PORTS — main computer ($1). Give this list to your network/firewall administrator.

Incoming, from operator PCs:
  8000/tcp        web interface and API (the only port operators need)
  8443/tcp        encrypted web interface (only if set up)
  9441/tcp        encrypted phone page camera+monitor (only with encrypted access)
  9443-9445/tcp   phone camera, phone monitor, intercom stations (HTTPS, directly to the node)
  $(port_range)/udp  audio/video of those browser connections (WebRTC)

Incoming, ONLY from additional hosts:
  8000/tcp        registration of the host
  8010/tcp        node registry (AMWA NMOS IS-04)
  4222-4224/tcp   message bus (NATS)
  123/udp         time (NTP), if this computer provides the time

Outgoing, to additional hosts:
  $(port_range)/tcp  control of the nodes running there

Never open to other networks: 4222-4224, 6222-6224, 8222-8224, 8010, 8011 (internal services, no login).
Only when used (set per gateway): SRT, RIST, ST 2110 / AES67 (UDP multicast, IGMP), PTP 319-320/udp, MXL Fabrics.
EOP
  else cat <<EOP
NETZWERK-PORTS — Hauptrechner ($1). Diese Liste an die Netzwerk-/Firewall-Verwaltung geben.

Eingehend, von den Bediener-Rechnern:
  8000/tcp        Oberfläche und Programmierschnittstelle (der einzige Port, den Bediener brauchen)
  8443/tcp        verschlüsselte Oberfläche (nur falls eingerichtet)
  9441/tcp        verschlüsselte Handy-Seite Kamera+Monitor (nur mit HTTPS-Zugang)
  9443-9445/tcp   Handy-Kamera, Handy-Monitor, Intercom-Sprechstellen (HTTPS, direkt zum Node)
  $(port_range)/udp  Ton und Bild dieser Browser-Verbindungen (WebRTC)

Eingehend, NUR von weiteren Hosts:
  8000/tcp        Anmeldung des Hosts
  8010/tcp        Verzeichnis der Nodes (AMWA NMOS IS-04)
  4222-4224/tcp   Nachrichtendienst (NATS)
  123/udp         Uhrzeit (NTP), falls dieser Rechner die Zeit liefert

Ausgehend, zu weiteren Hosts:
  $(port_range)/tcp  Steuerung der dort laufenden Nodes

Nie für fremde Netze öffnen: 4222-4224, 6222-6224, 8222-8224, 8010, 8011 (interne Dienste ohne Anmeldung).
Nur bei Nutzung (am jeweiligen Gateway eingestellt): SRT, RIST, ST 2110 / AES67 (UDP-Multicast, IGMP), PTP 319-320/udp, MXL Fabrics.
EOP
  fi
}
ports_host() { # Adresse-des-Hauptrechners
  if [ "$UI_LANG" = en ]; then cat <<EOP
NETWORK PORTS — additional host. Give this list to your network/firewall administrator.

Outgoing, to the main computer $1:
  8000/tcp, 8010/tcp, 4222-4224/tcp, 123/udp (time)

Incoming, ONLY from the main computer $1:
  $(port_range)/tcp  control of the nodes running on this host

Incoming, from operator PCs (only if camera/monitor/intercom nodes run here):
  9443-9445/tcp, $(port_range)/udp
Only when used: SRT, RIST, ST 2110 / AES67 (UDP multicast), PTP 319-320/udp, MXL Fabrics.
EOP
  else cat <<EOP
NETZWERK-PORTS — weiterer Host. Diese Liste an die Netzwerk-/Firewall-Verwaltung geben.

Ausgehend, zum Hauptrechner $1:
  8000/tcp, 8010/tcp, 4222-4224/tcp, 123/udp (Uhrzeit)

Eingehend, NUR vom Hauptrechner $1:
  $(port_range)/tcp  Steuerung der Nodes, die auf diesem Host laufen

Eingehend, von Bediener-Rechnern (nur wenn hier Kamera-/Monitor-/Intercom-Nodes laufen):
  9443-9445/tcp, $(port_range)/udp
Nur bei Nutzung: SRT, RIST, ST 2110 / AES67 (UDP-Multicast), PTP 319-320/udp, MXL Fabrics.
EOP
  fi
}

# ---- Hilfen ----------------------------------------------------------------------------------------------------------
# JSON immer über Python und die Umgebung/stdin: Passwörter und Tokens stehen so nie in der Prozessliste.
json_login() { OMP_J_U="$1" OMP_J_P="$2" python3 -I -c 'import json,os;print(json.dumps({"username":os.environ["OMP_J_U"],"password":os.environ["OMP_J_P"]}))'; }
json_get() { python3 -I -c 'import json,sys
try: print(json.load(sys.stdin).get(sys.argv[1],""))
except Exception: pass' "$1"; }
login_token() { json_login "$1" "$2" | curl -sS -X POST "$URL/api/v1/auth/login" -H 'Content-Type: application/json' --data-binary @- | json_get token; }
addresses() { ip -o -4 addr show scope global 2>/dev/null | awk '$2 !~ /^(podman|veth|cni|docker|virbr)/ {split($4,a,"/"); print a[1], $2, $4}'; }
subnet_of() { addresses | awk -v ip="$1" '$1 == ip {print $3; exit}' | python3 -I -c 'import sys,ipaddress
s=sys.stdin.read().strip()
if s:
    n=ipaddress.ip_interface(s).network
    if n.prefixlen < 32: print(n)'; }
pick_address() { # VARNAME Erklärung
  local _list=() _ip _if _c
  while read -r _ip _if _c; do _list+=("$_ip" "$_ip  ($_if)"); done < <(addresses)
  [ ${#_list[@]} -gt 0 ] || die "$(t 'Keine Netzwerkadresse gefunden — bitte erst das Netzwerk einrichten (Kabel, IP-Adresse).' 'No network address found — please set up networking first (cable, IP address).')"
  if [ ${#_list[@]} -eq 2 ]; then printf -v "$1" '%s' "${OMP_SETUP_ADDRESS:-${_list[0]}}"; else choose "$1" "$2" OMP_SETUP_ADDRESS "${_list[@]}"; fi
}
firewall_active() { have firewall-cmd && systemctl is-active --quiet firewalld; }
fw_port() { sudo firewall-cmd --permanent --add-port="$1" >/dev/null; } # 8000/tcp
fw_rule() { # Quelle(CIDR oder IP) Port(-bereich) [Protokoll]
  sudo firewall-cmd --permanent --add-rich-rule="rule family=\"ipv4\" source address=\"$1\" port port=\"$2\" protocol=\"${3:-tcp}\" accept" >/dev/null
}
fw_reload() { sudo firewall-cmd --reload >/dev/null; }
wait_http() { local i; for ((i = 0; i < $2; i++)); do curl -fsS -o /dev/null "$1" 2>/dev/null && return 0; sleep 1; done; return 1; }

SUDO_KEEP=""
need_sudo() {
  say "$(t 'Administratorrechte' 'Administrator rights')"
  printf '%s\n' "$(t 'Für Systempakete, Dienste und Firewall sind Administratorrechte (sudo) nötig. Gegebenenfalls fragt das System jetzt nach IHREM Anmeldepasswort.' 'System packages, services and the firewall need administrator rights (sudo). The system may now ask for YOUR login password.')"
  sudo -v || die "$(t 'Dieser Benutzer darf sudo nicht benutzen. Mit einem Konto der Gruppe wheel/sudo anmelden.' 'This user may not use sudo. Sign in with an account of the group wheel/sudo.')"
  # Zeitstempel offen halten, damit mitten in der Installation nicht erneut gefragt wird
  ( while kill -0 $$ 2>/dev/null; do sudo -n -v 2>/dev/null || true; sleep 50; done ) >/dev/null 2>&1 & SUDO_KEEP=$!
  trap 'kill "${SUDO_KEEP:-0}" 2>/dev/null || true' EXIT
}

# ---- Systemeinrichtung -----------------------------------------------------------------------------------------------
setup_rtpbuffers() { # ST 2110 / AES67: ohne großen UDP-Empfangspuffer gehen Pakete verloren
  local s="$TARGET/deploy/dev/rtp-buffers.sh"
  [ -x "$s" ] && ! "$s" --check || return 0
  if yesno "$(t "NETZEMPFANG

Für den Empfang von Video und Ton über das Netz (ST 2110, AES67) erlaubt das System derzeit nur kleine Empfangspuffer; dabei gehen Pakete verloren.

Größere Puffer erlauben (dauerhaft)? Empfohlen: Ja." "NETWORK RECEPTION

For receiving video and audio over the network (ST 2110, AES67) the system currently allows only small receive buffers; packets get lost.

Allow larger buffers (permanently)? Recommended: yes.")" yes OMP_SETUP_RTPBUF; then
    "$s" || note "$(t 'Einstellung nicht gesetzt (siehe HANDBUCH, UDP-Empfangspuffer).' 'Setting not applied (see MANUAL, UDP receive buffer).')"
  fi
}

setup_inotify() { # jeder MXL-Kontext belegt eine inotify-Instanz; die Vorgabe 128 reicht nur für einige Dutzend Nodes
  local s="$TARGET/deploy/dev/inotify-limit.sh"
  [ -x "$s" ] && ! "$s" --check || return 0
  if yesno "$(t "ANZAHL DER MEDIEN-NODES

Das System begrenzt, wie viele Programme Verzeichnisse überwachen dürfen (inotify). Mit der Vorgabe starten nur einige Dutzend Medien-Nodes.

Grenze anheben (dauerhaft)? Empfohlen: Ja." "NUMBER OF MEDIA NODES

The system limits how many programs may watch directories (inotify). With the default only a few dozen media nodes can start.

Raise the limit (permanently)? Recommended: yes.")" yes OMP_SETUP_INOTIFY; then
    "$s" || note "$(t 'Einstellung nicht gesetzt (siehe HANDBUCH, inotify-Grenze).' 'Setting not applied (see MANUAL, inotify limit).')"
  fi
}

setup_videomemory() { # MXL-Flows liegen in /dev/shm (RAM)
  local ram shm want
  ram=$(awk '/MemTotal/ {printf "%d", $2/1024}' /proc/meminfo); shm=$(df -Pm /dev/shm | awk 'NR==2 {print $2}')
  [ "$ram" -ge 7000 ] || note "$(t "Nur $ram MB Arbeitsspeicher: reicht zum Ausprobieren. Für Bildmischer/Multiviewer werden 8 GB oder mehr empfohlen." "Only $ram MB of memory: enough to try things out. 8 GB or more is recommended for video mixers/multiviewers.")"
  if [ "$ram" -ge 7000 ]; then
    want=$((ram * 3 / 4))
    if [ "$shm" -lt $((want - 256)) ] && yesno "$(t "VIDEOSPEICHER

Die Nodes reichen sich Bild und Ton über den Arbeitsspeicher weiter (Verzeichnis /dev/shm). Derzeit sind dafür $shm MB erlaubt; bei mehreren Videoquellen wird das knapp.

Auf $want MB vergrößern (dauerhaft)? Der Speicher wird nur bei Bedarf belegt. Empfohlen: Ja." "VIDEO MEMORY

The nodes pass picture and sound to each other through main memory (directory /dev/shm). Currently $shm MB are allowed; with several video sources this gets tight.

Increase it to $want MB (permanently)? The memory is only used when needed. Recommended: yes.")" yes; then
      if grep -qE '^[^#]*[[:space:]]/dev/shm[[:space:]]' /etc/fstab; then note "$(t '/dev/shm steht schon in /etc/fstab — Größe bitte dort anpassen.' '/dev/shm is already listed in /etc/fstab — please adjust the size there.')"
      else
        echo "tmpfs /dev/shm tmpfs defaults,size=${want}M 0 0" | sudo tee -a /etc/fstab >/dev/null
        sudo mount -o "remount,size=${want}M" /dev/shm
      fi
    fi
  fi
  # Das Verzeichnis liegt im RAM und muss nach jedem Neustart neu entstehen
  printf 'd /dev/shm/omp-mxl 0755 %s %s -\n' "$(id -un)" "$(id -gn)" | sudo tee /etc/tmpfiles.d/omp.conf >/dev/null
  sudo systemd-tmpfiles --create /etc/tmpfiles.d/omp.conf || true
}
run_installer() { # Zusatzoptionen
  say "$(t 'Installation' 'Installation')"
  step "$(t 'Dateien prüfen, Systempakete, Programme und Container installieren (mehrere Minuten)' 'checking files, installing system packages, programs and containers (several minutes)')" \
    env OMP_FROM_WIZARD=1 "$BUNDLE/install-offline.sh" --yes --target "$TARGET" "$@" \
    || die "$(t "Die Installation ist fehlgeschlagen. Vollständiges Protokoll: $LOG" "The installation failed. Full log: $LOG")"
}
stop_existing() {
  local running=0
  [ ! -f "$TARGET/.run/orchestrator.pid" ] || ! kill -0 "$(cat "$TARGET/.run/orchestrator.pid")" 2>/dev/null || running=1
  systemctl is-active --quiet omp 2>/dev/null && running=1
  if [ "$running" = 1 ]; then
    yesno "$(t "OpenMediaPlatform läuft bereits in $TARGET.

Für das Update muss es jetzt angehalten werden; laufende Nodes werden dabei beendet (kurze Unterbrechung von Bild und Ton). Einstellungen und Daten bleiben erhalten.

Jetzt anhalten?" "OpenMediaPlatform is already running in $TARGET.

For the update it has to be stopped now; running nodes are ended (short interruption of picture and sound). Settings and data are kept.

Stop it now?")" yes || cancelled
  fi
  # auch einen halb gestarteten Dienst und den Supervisor beenden (sonst blockieren sie den Neustart)
  if systemctl cat omp >/dev/null 2>&1; then sudo systemctl stop omp 2>/dev/null || true; fi
  if [ -f "$TARGET/Makefile" ]; then
    make -C "$TARGET" stop >>"$LOG" 2>&1 || true
    [ ! -x "$TARGET/deploy/dev/stop-supervisor.sh" ] || "$TARGET/deploy/dev/stop-supervisor.sh" >>"$LOG" 2>&1 || true
  fi
}
check_ports_free() {
  local p busy=""
  have ss || return 0
  for p in 8000 8091; do [ -z "$(ss -ltnH "sport = :$p" 2>/dev/null)" ] || busy="$busy $p"; done
  [ -z "$busy" ] || die "$(t "Port(s)$busy sind schon belegt — durch ein anderes Programm oder eine ältere OpenMediaPlatform in einem anderen Verzeichnis. Anzeigen mit: ss -ltnp. Programm beenden und den Assistenten erneut starten." "Port(s)$busy are already in use — by another program or an older OpenMediaPlatform in another directory. Show with: ss -ltnp. End that program and run the wizard again.")"
}

# ---- Zeit (beide Rollen) ------------------------------------------------------------------------------------------------
# Eigene Zeilen stehen in einem markierten Block, der bei erneutem Lauf ersetzt wird. chrony erlaubt keine Kommentare
# am Zeilenende.
chrony_conf() { local c=/etc/chrony.conf; [ -f "$c" ] || c=/etc/chrony/chrony.conf; echo "$c"; }
chrony_block() { # Datei Name Zeile…
  local conf="$1" name="$2"; shift 2
  sudo sed -i "/^# BEGIN omp-setup $name\$/,/^# END omp-setup $name\$/d" "$conf"
  printf '%s\n' "# BEGIN omp-setup $name" "$@" "# END omp-setup $name" | sudo tee -a "$conf" >/dev/null
}
ask_time() { # Vorgabe-Zeitserver
  local cur err=""; cur="$(timedatectl show -p Timezone --value 2>/dev/null || echo UTC)"
  while :; do
    ask TIMEZONE "$err$(t "ZEITZONE

Bestimmt die angezeigte Uhrzeit (Sendeplan, Protokolle). Schreibweise: Erdteil/Stadt, z. B. Europe/Vienna, Europe/Berlin, Europe/Zurich, UTC.
Vorgeschlagen ist die aktuelle Einstellung dieses Rechners." "TIME ZONE

Defines the displayed time (schedules, logs). Format: Continent/City, e.g. Europe/Vienna, Europe/London, America/New_York, UTC.
The suggestion is this computer's current setting.")" "$cur" OMP_SETUP_TIMEZONE
    [ -e "/usr/share/zoneinfo/$TIMEZONE" ] && [[ "$TIMEZONE" != *..* ]] && break
    [ -z "${OMP_SETUP_TIMEZONE:-}" ] && [ "$UNATTENDED" != 1 ] || die "$(t 'Unbekannte Zeitzone' 'Unknown time zone'): $TIMEZONE"
    err="$(t 'Unbekannte Zeitzone — bitte die Schreibweise prüfen.' 'Unknown time zone — please check the spelling.')

"
  done
  ask NTP "$(t "ZEITSERVER

Alle Rechner einer Anlage müssen dieselbe Uhr haben, sonst passen Bild, Ton und Schaltzeiten nicht zusammen. Ohne Internet braucht es dafür einen Zeitserver im eigenen Netz.

Name oder IP-Adresse eintragen. Leer lassen = nichts ändern." "TIME SERVER

All computers of an installation need the same clock, otherwise picture, sound and switching times do not match. Without internet this needs a time server in your own network.

Enter its name or IP address. Leave empty = change nothing.")" "$1" OMP_SETUP_NTP
  [[ -z "$NTP" || "$NTP" =~ ^[A-Za-z0-9.:-]+$ ]] || die "$(t 'Zeitserver: ungültiger Name.' 'Time server: invalid name.')"
}
restart_time() {
  local unit=chronyd; systemctl cat chronyd >/dev/null 2>&1 || unit=chrony
  sudo systemctl enable "$unit" >>"$LOG" 2>&1 || true
  sudo systemctl restart "$unit" || note "$(t "Zeitdienst $unit startet nicht: journalctl -u $unit" "Time service $unit does not start: journalctl -u $unit")"
}
apply_time() {
  local conf; conf="$(chrony_conf)"
  [ "$TIMEZONE" = "$(timedatectl show -p Timezone --value 2>/dev/null)" ] || sudo timedatectl set-timezone "$TIMEZONE" || note "$(t 'Zeitzone nicht gesetzt.' 'Time zone not set.')"
  if [ ! -f "$conf" ]; then note "$(t 'chrony nicht gefunden — Zeitabgleich von Hand einrichten.' 'chrony not found — set up time synchronisation manually.')"; return 0; fi
  [ -z "$NTP" ] || chrony_block "$conf" zeitserver "server $NTP iburst prefer"
  restart_time
}
# Der Hauptrechner gibt seine Zeit an die weiteren Hosts im selben Netz weiter
serve_time() { # Netz (CIDR)
  local conf; conf="$(chrony_conf)"
  [ -n "$1" ] && [ -f "$conf" ] || return 0
  chrony_block "$conf" weitergeben "allow $1" "local stratum 10"
  restart_time
  if firewall_active; then fw_rule "$1" 123 udp; fi
}

# ---- Konten, Medienverzeichnis, HTTPS ------------------------------------------------------------------------------------
EXTRA_USERS=()   # name<TAB>rolle<TAB>passwort
password_problem() { # Benutzer Passwort -> Meldung (leer = ok); gleiche Grundregeln wie der Server
  local lower="${2,,}" u="${1,,}"
  [ ${#2} -ge 10 ] || { t 'Das Passwort ist kürzer als 10 Zeichen.' 'The password is shorter than 10 characters.'; return 0; }
  if [ ${#u} -ge 3 ] && [[ "$lower" == *"$u"* ]]; then t 'Das Passwort darf den Benutzernamen nicht enthalten.' 'The password must not contain the user name.'; fi
}
ask_new_admin() {
  local problem="" again
  while :; do
    ask ADMIN_USER "$(t "ADMINISTRATOR-KONTO

Mit diesem Konto melden Sie sich in der Oberfläche an. Es darf alles: Nodes einrichten, Konten verwalten, Datensicherung.
Es hat nichts mit dem Benutzer dieses Rechners zu tun.

Benutzername:" "ADMINISTRATOR ACCOUNT

You sign in to the web interface with this account. It may do everything: set up nodes, manage accounts, backups.
It is independent of the user of this computer.

User name:")" admin OMP_SETUP_ADMIN_USER
    if [ -n "${OMP_SETUP_ADMIN_PASSWORD:-}" ]; then ADMIN_PW="$OMP_SETUP_ADMIN_PASSWORD"
    elif [ "$UNATTENDED" = 1 ]; then die "OMP_SETUP_ADMIN_PASSWORD fehlt / missing"
    else
      ask_secret ADMIN_PW "${problem:+$problem

}$(t "Passwort für „$ADMIN_USER“

Mindestens 10 Zeichen und nicht der Benutzername. Ein langer Satz ist sicherer als wenige Sonderzeichen. Bitte notieren: ohne dieses Passwort kommt niemand in die Verwaltung." "Password for \"$ADMIN_USER\"

At least 10 characters and not the user name. A long phrase is safer than a few special characters. Please write it down: without it nobody can administer the system.")"
      ask_secret again "$(t 'Passwort zur Kontrolle noch einmal eingeben' 'Enter the password again to check it')"
      [ "$ADMIN_PW" = "$again" ] || { problem="$(t 'Die Passwörter stimmen nicht überein.' 'The passwords do not match.')"; continue; }
    fi
    problem="$(password_problem "$ADMIN_USER" "$ADMIN_PW")"
    [ -n "$problem" ] || return 0
    [ -z "${OMP_SETUP_ADMIN_PASSWORD:-}" ] || die "$problem"
  done
}
ask_users() {
  local entry u r p again problem
  if [ -n "${OMP_SETUP_USERS:-}" ]; then
    for entry in $OMP_SETUP_USERS; do IFS=: read -r u r p <<<"$entry"; EXTRA_USERS+=("$u"$'\t'"$r"$'\t'"$p"); done
    return 0
  fi
  [ "$UNATTENDED" != 1 ] || return 0
  while yesno "$(t "WEITERE KONTEN

Damit Bediener nicht mit dem Administrator-Konto arbeiten müssen, kann jetzt ein eigenes Konto angelegt werden. Das geht auch jederzeit später in der Oberfläche (Administration).

Jetzt ein weiteres Konto anlegen?" "FURTHER ACCOUNTS

So that operators do not have to use the administrator account, you can create an own account now. This is also possible at any time later in the web interface (Administration).

Create another account now?")" no; do
    ask u "$(t 'Benutzername (2 bis 64 Zeichen: Buchstaben, Ziffern, Punkt, Unterstrich, Bindestrich)' 'User name (2 to 64 characters: letters, digits, dot, underscore, hyphen)')" ""
    [[ "$u" =~ ^[A-Za-z0-9._-]{2,64}$ ]] || { msg "$(t 'Ungültiger Benutzername.' 'Invalid user name.')"; continue; }
    choose r "$(t "Was darf „$u“? Die Rechte gelten für alle Nodes und lassen sich später feiner einstellen." "What may \"$u\" do? The rights apply to all nodes and can be refined later.")" "" \
      operate "$(t 'Bedienen: Regie, Schalten, Abspielen' 'Operate: production, switching, playout')" \
      view "$(t 'Nur ansehen' 'View only')" \
      configure "$(t 'Einrichten: Workflows und Nodes konfigurieren' 'Configure: workflows and nodes')" \
      admin "$(t 'Administrator: alles' 'Administrator: everything')"
    ask_secret p "$(t "Passwort für „$u“ (mindestens 10 Zeichen, nicht der Benutzername)" "Password for \"$u\" (at least 10 characters, not the user name)")"
    ask_secret again "$(t 'Passwort wiederholen' 'Repeat password')"
    problem="$(password_problem "$u" "$p")"; [ "$p" = "$again" ] || problem="$(t 'Die Passwörter stimmen nicht überein.' 'The passwords do not match.')"
    [ -z "$problem" ] || { msg "$problem $(t 'Konto nicht übernommen.' 'Account not added.')"; continue; }
    EXTRA_USERS+=("$u"$'\t'"$r"$'\t'"$p")
  done
}
create_users() { # API-Token des Administrators
  local entry u r p code reply; reply="$(mktemp)"
  for entry in "${EXTRA_USERS[@]}"; do
    IFS=$'\t' read -r u r p <<<"$entry"
    code="$(json_login "$u" "$p" | curl -sS -K <(printf 'header = "Authorization: Bearer %s"\n' "$1") -o "$reply" -w '%{http_code}' -X POST "$URL/api/v1/auth/users" -H 'Content-Type: application/json' --data-binary @-)"
    case "$code" in 201|409) ;; *) note "$(t "Konto $u nicht angelegt" "Account $u not created"): HTTP $code $(head -c 200 "$reply")"; continue ;; esac
    code="$(OMP_J_U="$u" OMP_J_R="$r" python3 -I -c 'import json,os;print(json.dumps({"subject":os.environ["OMP_J_U"],"nodeId":"*","verb":os.environ["OMP_J_R"]}))' \
      | curl -sS -K <(printf 'header = "Authorization: Bearer %s"\n' "$1") -o "$reply" -w '%{http_code}' -X POST "$URL/api/v1/admin/role-bindings" -H 'Content-Type: application/json' --data-binary @-)"
    case "$code" in 200|201) echo "    $(t 'Konto' 'account') $u ($r)" ;; *) note "$(t "Rechte für $u nicht gesetzt" "Rights for $u not set"): HTTP $code $(head -c 200 "$reply")" ;; esac
  done
  rm -f "$reply"
}
setup_media() { # Verzeichnis
  [ -n "$1" ] && [ "$1" != "$TARGET/data/media" ] || return 0
  mkdir -p "$1" "$TARGET/data" 2>>"$LOG" || { note "$(t "Medienverzeichnis $1 nicht anlegbar (Rechte?)." "Cannot create media directory $1 (permissions?).")"; return 0; }
  if [ -L "$TARGET/data/media" ]; then ln -sfn "$1" "$TARGET/data/media"
  elif [ ! -e "$TARGET/data/media" ] || rmdir "$TARGET/data/media" 2>/dev/null; then ln -s "$1" "$TARGET/data/media"
  else note "$(t "$TARGET/data/media enthält schon Dateien — Verzeichnis nicht umgestellt." "$TARGET/data/media already contains files — directory not changed.")"; fi
}
setup_https() { # Adresse
  step "$(t 'verschlüsselten Zugang starten' 'starting encrypted access')" env OMP_PUBLIC_HOST="$1" make -C "$TARGET" proxy-up \
    || { note "$(t 'HTTPS-Zugang ließ sich nicht starten (make proxy-up).' 'HTTPS access could not be started (make proxy-up).')"; return 0; }
  sudo loginctl enable-linger "$(id -un)"
  systemctl --user enable podman-restart.service >>"$LOG" 2>&1 || note "$(t 'HTTPS-Zugang nach einem Neustart ggf. von Hand starten: make proxy-up' 'Start HTTPS access manually after a reboot if needed: make proxy-up')"
}

# ---- Abschluss -------------------------------------------------------------------------------------------------------
finish() { # Zusammenfassung Portliste
  local text="$1"
  if [ ${#NOTES[@]} -gt 0 ]; then text="$text

$(t 'BITTE BEACHTEN' 'PLEASE NOTE'):
$(printf -- '- %s\n' "${NOTES[@]}")"; fi
  printf '%s\n\n%s\n' "$text" "$2" > "$TARGET/INSTALLATION-INFO.txt" 2>/dev/null || true
  msg "$text

$(t "Diese Angaben und die Port-Liste stehen in $TARGET/INSTALLATION-INFO.txt" "This information and the port list are in $TARGET/INSTALLATION-INFO.txt")"
  # nach Fenster-Dialogen zusätzlich im Terminal stehen lassen
  ! use_tui || printf '\n%s\n' "$text"
  printf '\n%s\n' "$2"
}

# ---- Hauptrechner ----------------------------------------------------------------------------------------------------
install_main() {
  local https=no browsermedia=no MEDIA_DIR TIMEZONE NTP autostart=no cluster=no ADDRESS ADMIN_USER="" ADMIN_PW="" fresh=1 args=()
  [ ! -f "$TARGET/.offline-install" ] || fresh=0
  yesno "$(t "AUTOMATISCHER START

Soll OpenMediaPlatform beim Einschalten des Rechners von selbst starten, auch ohne dass sich jemand anmeldet?

Empfohlen für Geräte im Betrieb: Ja. Bei Nein starten Sie von Hand mit: make start" "AUTOMATIC START

Should OpenMediaPlatform start by itself when the computer is switched on, even without anybody signing in?

Recommended for machines in operation: yes. With no you start it manually: make start")" yes OMP_SETUP_AUTOSTART && autostart=yes
  yesno "$(t "WEITERE RECHNER

Soll später die Rechenleistung auf mehrere Rechner verteilt werden? Dann werden jetzt die Netzwerk-Ports dafür vorbereitet und dieser Rechner kann als Zeitquelle dienen.

Weitere Rechner treten später mit einem Beitrittscode bei. Wenn nur dieser eine Rechner verwendet wird: Nein." "FURTHER COMPUTERS

Will the processing later be spread over several computers? Then the network ports are prepared now and this computer can serve as time source.

Further computers join later with a join code. If only this one computer is used: no.")" no OMP_SETUP_CLUSTER && cluster=yes
  pick_address ADDRESS "$(t "NETZWERKADRESSE

Unter welcher Adresse erreichen die Bediener (und weitere Hosts) diesen Rechner? Wählen Sie die Adresse im Produktionsnetz.

Wichtig: Diese Adresse sollte sich nicht ändern (feste IP oder DHCP-Reservierung)." "NETWORK ADDRESS

Under which address do operators (and further hosts) reach this computer? Choose the address in the production network.

Important: this address should not change (static IP or DHCP reservation).")"
  if [ "$fresh" = 1 ]; then ask_new_admin; ask_users; fi
  ask_time ""
  ask MEDIA_DIR "$(t "MEDIENVERZEICHNIS

Hier liegen Clips, Musik und Aufnahmen. Bei viel Material am besten ein Verzeichnis auf einer großen Festplatte (vorher einbinden).

Voller Pfad ohne Leerzeichen:" "MEDIA DIRECTORY

Clips, music and recordings are stored here. With a lot of material use a directory on a large disk (mount it first).

Full path without spaces:")" "$TARGET/data/media" OMP_SETUP_MEDIA_DIR
  [[ "$MEDIA_DIR" = /* && "$MEDIA_DIR" != *[[:space:]:]* ]] || die "$(t 'Medienverzeichnis: voller Pfad ohne Leerzeichen und Doppelpunkt.' 'Media directory: full path without spaces or colons.')"
  yesno "$(t "VERSCHLÜSSELTER ZUGANG (HTTPS)

Zusätzlich https://$ADDRESS:8443 einrichten? Die Anmeldung wird dann verschlüsselt übertragen. Das Zertifikat ist selbst erstellt: der Browser warnt beim ersten Mal, das ist normal.

Benötigter Port: 8443/tcp." "ENCRYPTED ACCESS (HTTPS)

Also set up https://$ADDRESS:8443? The sign-in is then transmitted encrypted. The certificate is self-made: the browser warns the first time, that is normal.

Port needed: 8443/tcp.")" no OMP_SETUP_HTTPS && https=yes
  if firewall_active; then
    yesno "$(t "HANDY-KAMERA, MONITOR UND INTERCOM

Sollen Browser oder Handys direkt als Kamera, Monitor oder Sprechstelle verwendet werden? Dann gibt die Firewall zusätzlich frei:
  9443-9445/tcp und $(port_range)/udp

Ohne diese Funktionen: Nein (weniger offene Ports)." "PHONE CAMERA, MONITOR AND INTERCOM

Will browsers or phones be used directly as camera, monitor or intercom station? Then the firewall additionally opens:
  9443-9445/tcp and $(port_range)/udp

Without these functions: no (fewer open ports).")" no OMP_SETUP_BROWSERMEDIA && browsermedia=yes
  fi

  yesno "$(t "ZUSAMMENFASSUNG

Hauptrechner, Adresse: $ADDRESS
Verzeichnis:          $TARGET
Automatischer Start:  $autostart
Weitere Rechner:      $cluster
Zeitzone:             $TIMEZONE
Zeitserver:           ${NTP:-unverändert}
Medienverzeichnis:    $MEDIA_DIR
HTTPS:                $https
$([ "$fresh" = 1 ] && echo "Administrator:        $ADMIN_USER
Weitere Konten:       ${#EXTRA_USERS[@]}" || echo "Vorhandene Installation wird aktualisiert (Daten bleiben).")

Jetzt installieren?" "SUMMARY

Main computer, address: $ADDRESS
Directory:              $TARGET
Automatic start:        $autostart
Further computers:      $cluster
Time zone:              $TIMEZONE
Time server:            ${NTP:-unchanged}
Media directory:        $MEDIA_DIR
HTTPS:                  $https
$([ "$fresh" = 1 ] && echo "Administrator:          $ADMIN_USER
Additional accounts:    ${#EXTRA_USERS[@]}" || echo "The existing installation is updated (data is kept).")

Install now?")" yes || cancelled

  need_sudo; stop_existing; check_ports_free
  [ "$autostart" = no ] || args+=(--systemd)
  run_installer "${args[@]}"

  say "$(t 'System einrichten' 'Setting up the system')"
  setup_videomemory; setup_rtpbuffers; setup_inotify; apply_time; setup_media "$MEDIA_DIR"
  local net; net="$(subnet_of "$ADDRESS")"
  [ "$cluster" = no ] || serve_time "$net"
  if firewall_active; then
    fw_port 8000/tcp
    [ "$https" = no ] || { fw_port 8443/tcp; fw_port 9441/tcp; }
    [ "$browsermedia" = no ] || { fw_port 9443-9445/tcp; fw_port "$(port_range)/udp"; }
    if [ "$cluster" = yes ]; then
      if [ -n "$net" ]; then fw_rule "$net" 8010; fw_rule "$net" 4222-4224
      else note "$(t "Netz zu $ADDRESS unbekannt (z. B. VPN): 8010 und 4222-4224/tcp werden je Host beim Erzeugen des Beitrittscodes freigegeben." "Network of $ADDRESS unknown (e.g. VPN): 8010 and 4222-4224/tcp are opened per host when creating the join code.")"; fi
    fi
    fw_reload
    echo "  $(t 'Firewall (firewalld) eingerichtet' 'firewall (firewalld) configured'): 8000/tcp$([ "$https" = no ] || echo ', 8443/tcp, 9441/tcp')$([ "$browsermedia" = no ] || echo ', 9443-9445/tcp, WebRTC/udp')$([ "$cluster" = no ] || [ -z "$net" ] || echo "; 8010, 4222-4224/tcp, 123/udp $(t 'nur aus' 'only from') $net")"
  else
    note "$(t 'Auf diesem Rechner ist keine Firewall aktiv: auch die internen Dienste (4222-4224, 6222-6224, 8222-8224, 8010/tcp) sind ohne Anmeldung im Netz erreichbar. Nur in einem abgeschotteten Netz betreiben oder die Ports an der Netzwerk-Firewall sperren.' 'No firewall is active on this computer: the internal services (4222-4224, 6222-6224, 8222-8224, 8010/tcp) are reachable on the network without login. Operate only in an isolated network or block these ports on the network firewall.')"
  fi

  say "$(t 'Starten' 'Starting')"
  if [ "$autostart" = yes ]; then
    step "$(t 'Dienste starten (beim ersten Mal einige Minuten)' 'starting services (a few minutes the first time)')" sudo systemctl start omp \
      || die "$(t 'Der Start ist fehlgeschlagen. Protokoll: journalctl -u omp' 'Start failed. Log: journalctl -u omp')"
  else
    step "$(t 'Dienste starten (beim ersten Mal einige Minuten)' 'starting services (a few minutes the first time)')" make -C "$TARGET" start \
      || die "$(t "Der Start ist fehlgeschlagen. Protokoll: $TARGET/.run/orchestrator.log" "Start failed. Log: $TARGET/.run/orchestrator.log")"
  fi
  wait_http "$URL/healthz" 300 || die "$(t "OpenMediaPlatform antwortet nicht. Protokoll: $TARGET/.run/orchestrator.log" "OpenMediaPlatform does not answer. Log: $TARGET/.run/orchestrator.log")"

  if [ "$(curl -fsS "$URL/api/v1/auth/whoami" | json_get authRequired)" = False ]; then
    [ -n "$ADMIN_PW" ] || ask_new_admin
    say "$(t 'Konten anlegen' 'Creating accounts')"
    local code reply; reply="$(mktemp)"
    while :; do
      code="$(json_login "$ADMIN_USER" "$ADMIN_PW" | curl -sS -o "$reply" -w '%{http_code}' -X POST "$URL/api/v1/auth/users" -H 'Content-Type: application/json' --data-binary @-)"
      [ "$code" = 201 ] && break
      [ -z "${OMP_SETUP_ADMIN_PASSWORD:-}" ] || die "HTTP $code: $(cat "$reply")"
      msg "$(t 'Der Server lehnt das Konto ab:' 'The server rejects the account:') $(cat "$reply")"; ask_new_admin
    done
    rm -f "$reply"; echo "    $(t 'Administrator' 'administrator') $ADMIN_USER"
    if [ ${#EXTRA_USERS[@]} -gt 0 ]; then
      local tok; tok="$(login_token "$ADMIN_USER" "$ADMIN_PW")"
      if [ -n "$tok" ]; then create_users "$tok"; else note "$(t 'Anmeldung für weitere Konten fehlgeschlagen.' 'Login for additional accounts failed.')"; fi
    fi
  elif [ -z "$ADMIN_PW" ]; then
    if yesno "$(t "ZUSATZ-NODES AKTUALISIEREN

Die mitgelieferten Zusatz-Nodes (Grafik OGraf, Untertitel) in den Katalog übernehmen? Dafür ist die Anmeldung als Administrator nötig." "UPDATE ADD-ON NODES

Add the bundled add-on nodes (OGraf graphics, subtitles) to the catalogue? This needs the administrator sign-in.")" yes; then
      ask ADMIN_USER "$(t 'Benutzername des Administrators' 'Administrator user name')" admin OMP_SETUP_ADMIN_USER
      ADMIN_PW="${OMP_SETUP_ADMIN_PASSWORD:-}"; [ -n "$ADMIN_PW" ] || ask_secret ADMIN_PW "$(t 'Passwort des Administrators' 'Administrator password')"
    fi
  fi
  if [ -n "$ADMIN_PW" ] && [ -f "$TARGET/deploy/offline/node-packages.json" ]; then
    step "$(t 'Zusatz-Nodes registrieren (Grafik, Untertitel)' 'registering add-on nodes (graphics, subtitles)')" \
      env OMP_USER="$ADMIN_USER" OMP_PASSWORD="$ADMIN_PW" "$TARGET/deploy/offline/import-node-packages.sh" --wait 180 \
      || note "$(t "Zusatz-Nodes nicht vollständig registriert — später wiederholen: $TARGET/deploy/offline/import-node-packages.sh" "Add-on nodes not completely registered — repeat later: $TARGET/deploy/offline/import-node-packages.sh")"
  fi
  [ "$https" = no ] || setup_https "$ADDRESS"

  local done_text
  done_text="$(t "FERTIG

Im Browser öffnen:  http://$ADDRESS:8000
Anmelden als:       ${ADMIN_USER:-(vorhandenes Konto)}
Verschlüsselt:      $([ "$https" = yes ] && echo "https://$ADDRESS:8443" || echo "nicht eingerichtet")
Datensicherung:     täglich automatisch nach $TARGET/.backups
                    (bitte regelmäßig auf ein anderes Medium kopieren)
Starten/Anhalten:   $([ "$autostart" = yes ] && echo "sudo systemctl start|stop omp" || echo "make start | make stop  (in $TARGET)")" "DONE

Open in the browser:  http://$ADDRESS:8000
Sign in as:           ${ADMIN_USER:-(existing account)}
Encrypted:            $([ "$https" = yes ] && echo "https://$ADDRESS:8443" || echo "not set up")
Backup:               daily and automatic into $TARGET/.backups
                      (please copy it to another medium regularly)
Start/stop:           $([ "$autostart" = yes ] && echo "sudo systemctl start|stop omp" || echo "make start | make stop  (in $TARGET)")")"
  if [ "$cluster" = yes ]; then done_text="$done_text

$(t "Weiteren Rechner hinzufügen — diesen Befehl HIER ausführen:" "To add another computer run this command HERE:")
  $TARGET/deploy/offline/setup.sh add-host"; fi
  finish "$done_text" "$(ports_main "$ADDRESS")"
}

# ---- Beitrittscode (auf dem Hauptrechner) ------------------------------------------------------------------------------
add_host() {
  have python3 && have curl || die "python3/curl"
  curl -fsS -o /dev/null "$URL/healthz" || die "$(t "OpenMediaPlatform läuft auf diesem Rechner nicht ($URL). Dieser Befehl gehört auf den Hauptrechner." "OpenMediaPlatform is not running on this computer ($URL). Run this command on the main computer.")"
  local ADDRESS ADMIN_USER ADMIN_PW token="" reply newip=""
  pick_address ADDRESS "$(t 'Unter welcher Adresse erreicht der NEUE Rechner diesen Hauptrechner?' 'Under which address does the NEW computer reach this main computer?')"
  if firewall_active; then
    ask newip "$(t "FIREWALL

IP-Adresse des neuen Rechners. Nur für diese Adresse werden hier die Ports 8000, 8010, 4222-4224/tcp und 123/udp freigegeben.
Leer lassen, wenn sie schon freigegeben sind." "FIREWALL

IP address of the new computer. The ports 8000, 8010, 4222-4224/tcp and 123/udp are opened here for this address only.
Leave empty if they are already open.")" "" OMP_SETUP_NEW_HOST_IP
    if [ -n "$newip" ]; then
      [[ "$newip" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || die "$(t 'Keine gültige IP-Adresse.' 'Not a valid IP address.')"
      sudo -v; fw_rule "$newip" 8000; fw_rule "$newip" 8010; fw_rule "$newip" 4222-4224; fw_rule "$newip" 123 udp; fw_reload
      serve_time "$newip/32"; fw_reload
    fi
  fi
  if [ "$(curl -fsS "$URL/api/v1/auth/whoami" | json_get authRequired)" = False ]; then
    reply="$(curl -fsS -X POST "$URL/api/v1/admin/hosts/bootstrap-tokens")"
  else
    ask ADMIN_USER "$(t 'Anmeldung am System: Benutzername des Administrators' 'Sign in to the system: administrator user name')" admin OMP_SETUP_ADMIN_USER
    ADMIN_PW="${OMP_SETUP_ADMIN_PASSWORD:-}"; [ -n "$ADMIN_PW" ] || ask_secret ADMIN_PW "$(t 'Passwort des Administrators' 'Administrator password')"
    token="$(login_token "$ADMIN_USER" "$ADMIN_PW")"
    [ -n "$token" ] || die "$(t 'Anmeldung fehlgeschlagen — Benutzername/Passwort prüfen.' 'Sign-in failed — check user name/password.')"
    reply="$(printf 'header = "Authorization: Bearer %s"\n' "$token" | curl -fsS -K - -X POST "$URL/api/v1/admin/hosts/bootstrap-tokens")" || die "$(t 'Beitrittscode konnte nicht erzeugt werden (Administrator-Recht?).' 'Could not create the join code (administrator right?).')"
  fi
  local code
  code="$(printf '%s' "$reply" | OMP_J_ADDR="$ADDRESS" OMP_J_KEY="$TARGET_DEFAULT/.run/update-trusted.pub" python3 -I -c '
import base64, hashlib, json, os, sys
r = json.load(sys.stdin)
d = {"a": os.environ["OMP_J_ADDR"], "t": r["token"], "e": r["expiresAt"]}
try: d["u"] = open(os.environ["OMP_J_KEY"]).read().strip()
except OSError: pass
p = base64.urlsafe_b64encode(json.dumps(d, separators=(",", ":")).encode()).decode().rstrip("=")
print("OMP1." + p + "." + hashlib.sha256(p.encode()).hexdigest()[:8])')"
  printf '\n%s\n\n%s\n\n%s\n\n' "$(t "BEITRITTSCODE (60 Minuten gültig, nur EINMAL verwendbar, vertraulich behandeln).
Auf dem neuen Rechner das Paket entpacken, ./setup.sh starten, „Weiterer Host“ wählen und diese Zeile einfügen:" "JOIN CODE (valid for 60 minutes, usable only ONCE, treat it as confidential).
On the new computer extract the package, run ./setup.sh, choose \"Additional host\" and paste this line:")" "$code" "$(ports_host "$ADDRESS")"
}

# ---- Weiterer Host ---------------------------------------------------------------------------------------------------
decode_join() { # Code -> setzt MAIN_IP, TOKEN, UPDATE_KEY; 3 = unlesbar, 4 = abgelaufen
  local out
  out="$(OMP_J_CODE="$1" python3 -I -c '
import base64, hashlib, json, os, re, sys, ipaddress, datetime, shlex
c = "".join(os.environ["OMP_J_CODE"].split())
try:
    tag, p, sum_ = c.split(".")
    assert tag == "OMP1" and hashlib.sha256(p.encode()).hexdigest()[:8] == sum_
    d = json.loads(base64.urlsafe_b64decode(p + "=" * (-len(p) % 4)))
    ipaddress.ip_address(d["a"]); assert re.fullmatch(r"[A-Za-z0-9._~+/=-]+", d["t"])
except Exception:
    sys.exit(3)
try:
    e = re.sub(r"\.\d+", "", d["e"]).replace("Z", "+00:00")
    if datetime.datetime.fromisoformat(e) < datetime.datetime.now(datetime.timezone.utc): sys.exit(4)
except (ValueError, KeyError, TypeError):
    pass
for k, v in (("MAIN_IP", d["a"]), ("TOKEN", d["t"]), ("UPDATE_KEY", d.get("u", ""))): print(k + "=" + shlex.quote(v))')" || return $?
  eval "$out"
}

install_host() {
  local code LABEL MAIN_IP="" TOKEN="" UPDATE_KEY="" rc why=""
  while :; do
    ask code "${why:+$why

}$(t "BEITRITTSCODE

Der Code verbindet diesen Rechner mit Ihrem Hauptrechner. Erzeugen Sie ihn DORT mit:
  OpenMediaPlatform/deploy/offline/setup.sh add-host

Die ganze Zeile (beginnt mit OMP1.) hier einfügen:" "JOIN CODE

The code connects this computer to your main computer. Create it THERE with:
  OpenMediaPlatform/deploy/offline/setup.sh add-host

Paste the whole line (starting with OMP1.) here:")" "" OMP_SETUP_JOIN_CODE
    rc=0; decode_join "$code" || rc=$?
    [ "$rc" = 0 ] && break
    if [ "$rc" = 4 ]; then why="$(t 'Der Code ist abgelaufen — bitte einen neuen erzeugen (auch die Uhrzeit dieses Rechners prüfen).' 'The code has expired — please create a new one (also check the clock of this computer).')"
    else why="$(t 'Der Code ist unvollständig oder falsch — bitte die ganze Zeile kopieren.' 'The code is incomplete or wrong — please copy the whole line.')"; fi
    [ "$UNATTENDED" != 1 ] && [ -z "${OMP_SETUP_JOIN_CODE:-}" ] || die "$why"
  done
  # Erreichbarkeit VOR der Installation prüfen (bash /dev/tcp: curl/nc sind vor der Installation nicht sicher da)
  local p bad=""
  for p in 8000 8010 4222; do timeout 5 bash -c "exec 3<>/dev/tcp/$MAIN_IP/$p" 2>/dev/null || bad="$bad $p/tcp"; done
  [ -z "$bad" ] || die "$(t "Der Hauptrechner $MAIN_IP ist nicht erreichbar auf:$bad
Prüfen: Läuft er? Netzwerkkabel/Netz richtig? Firewall: Diese Ports müssen von diesem Rechner zum Hauptrechner offen sein (beim Erzeugen des Codes die IP dieses Rechners angeben)." "The main computer $MAIN_IP is not reachable on:$bad
Check: is it running? Network cable/network correct? Firewall: these ports must be open from this computer to the main computer (enter this computer's IP when creating the code).")"
  ask LABEL "$(t "NAME DIESES RECHNERS

Unter diesem Namen erscheint er in der Oberfläche unter „Hosts“, z. B. regie-2 oder studio-a. Erlaubt: Buchstaben, Ziffern, Punkt, Bindestrich." "NAME OF THIS COMPUTER

It appears under this name in the web interface under \"Hosts\", e.g. control-2 or studio-a. Allowed: letters, digits, dot, hyphen.")" "$(hostname -s)" OMP_SETUP_LABEL
  [[ "$LABEL" =~ ^[A-Za-z0-9._-]{1,63}$ ]] || die "$(t 'Name: nur Buchstaben, Ziffern, Punkt, Bindestrich.' 'Name: only letters, digits, dot, hyphen.')"
  local TIMEZONE NTP; ask_time "$MAIN_IP"
  yesno "$(t "ZUSAMMENFASSUNG

Weiterer Host:  $LABEL
Hauptrechner:   $MAIN_IP
Verzeichnis:    $TARGET
Zeitzone:       $TIMEZONE
Zeitserver:     ${NTP:-unverändert}

Jetzt installieren?" "SUMMARY

Additional host: $LABEL
Main computer:   $MAIN_IP
Directory:       $TARGET
Time zone:       $TIMEZONE
Time server:     ${NTP:-unchanged}

Install now?")" yes || cancelled

  need_sudo
  sudo systemctl stop omp-host-agent 2>/dev/null || true
  # Neuer Beitrittscode = neue Anmeldung: den alten Zustand sichern, sonst meldet sich der Agent nicht neu an
  [ ! -f "$TARGET/.omp-host-agent-state.json" ] || mv "$TARGET/.omp-host-agent-state.json" "$TARGET/.omp-host-agent-state.json.bak"
  run_installer
  say "$(t 'System einrichten' 'Setting up the system')"
  setup_videomemory; setup_rtpbuffers; setup_inotify; apply_time
  sudo loginctl enable-linger "$(id -un)"
  [ -z "$UPDATE_KEY" ] || printf '%s\n' "$UPDATE_KEY" > "$TARGET/update-trusted.pub"
  if firewall_active; then
    fw_rule "$MAIN_IP" "$(port_range)"; fw_reload
    echo "  Firewall: $(port_range)/tcp $(t 'nur für den Hauptrechner' 'for the main computer only') $MAIN_IP"
  fi

  say "$(t 'Am Hauptrechner anmelden' 'Registering at the main computer')"
  # Umgebung (mit Einmal-Token) nur für root lesbar
  sudo install -m 600 /dev/null /etc/omp-host-agent.env
  printf '%s\n' "OMP_HOST_AGENT_LABEL=$LABEL" "OMP_ORCHESTRATOR_URL=http://$MAIN_IP:8000" "OMP_REGISTRY_URL=http://$MAIN_IP:8010" \
    "OMP_NATS_URL=nats://$MAIN_IP:4222,nats://$MAIN_IP:4223,nats://$MAIN_IP:4224" "OMP_HOST_AGENT_BOOTSTRAP_TOKEN=$TOKEN" \
    | sudo tee /etc/omp-host-agent.env >/dev/null
  sed -e "s#@USER@#$(id -un)#g" -e "s#@ROOT@#$TARGET#g" -e "s#@UID@#$(id -u)#g" -e "s#@HOME@#$HOME#g" "$TARGET/deploy/systemd/omp-host-agent.service" \
    | sudo tee /etc/systemd/system/omp-host-agent.service >/dev/null
  if sudo test -d /etc/polkit-1/rules.d; then # Neustart des Rechners aus der Oberfläche (Admin > Hosts)
    sed -e "s#@USER@#$(id -un)#g" "$TARGET/deploy/systemd/50-omp-reboot.rules" | sudo tee /etc/polkit-1/rules.d/50-omp-reboot.rules >/dev/null
  fi
  sudo systemctl daemon-reload && sudo systemctl enable --now omp-host-agent >>"$LOG" 2>&1
  local i ok=0
  for ((i = 0; i < 60; i++)); do
    if [ -s "$TARGET/.omp-host-agent-state.json" ]; then ok=1; break; fi
    sleep 1
  done
  [ "$ok" = 1 ] || die "$(t 'Die Anmeldung ist nicht gelungen. Protokoll:' 'Registration failed. Log:')
$(sudo journalctl -u omp-host-agent -n 15 --no-pager 2>/dev/null)"
  # Das Token ist verbraucht und gehört nicht dauerhaft auf die Platte
  sudo sed -i '/^OMP_HOST_AGENT_BOOTSTRAP_TOKEN=/d' /etc/omp-host-agent.env
  sleep 3
  systemctl is-active --quiet omp-host-agent || die "$(t 'Der Dienst omp-host-agent läuft nicht: journalctl -u omp-host-agent' 'The service omp-host-agent is not running: journalctl -u omp-host-agent')"
  finish "$(t "FERTIG

Dieser Rechner ist als „$LABEL“ angemeldet und erscheint in der Oberfläche des Hauptrechners unter „Hosts“. Er startet nach einem Neustart von selbst.
Oberfläche: http://$MAIN_IP:8000" "DONE

This computer is registered as \"$LABEL\" and appears under \"Hosts\" in the web interface of the main computer. It starts by itself after a reboot.
Web interface: http://$MAIN_IP:8000")" "$(ports_host "$MAIN_IP")"
}

# ---- Ablauf ------------------------------------------------------------------------------------------------------------
[ "$(id -u)" != 0 ] || die "Bitte NICHT als root starten / please do not run as root."
if [ -z "$UI_LANG" ]; then
  if [ "$MODE" != install ]; then case "${LANG:-}" in de*) UI_LANG=de ;; *) UI_LANG=en ;; esac
  else choose UI_LANG "Sprache / Language" "" de Deutsch en English; fi
fi
[ "$UI_LANG" = en ] || UI_LANG=de
TARGET="${OMP_SETUP_TARGET:-$TARGET_DEFAULT}"
if [ "$MODE" = ports ]; then A="${OMP_SETUP_ADDRESS:-$(addresses | awk 'NR==1 {print $1}')}"; ports_main "$A"; echo; ports_host "$A"; exit 0; fi
if [ "$MODE" = addhost ]; then add_host; exit 0; fi

[ -n "$BUNDLE" ] || die "$(t 'Zum Installieren bitte ./setup.sh im entpackten Paket starten.' 'To install, run ./setup.sh inside the extracted package.')"
: >"$LOG"; chmod 600 "$LOG"
msg "$(t "WILLKOMMEN bei der Installation von OpenMediaPlatform

Der Assistent führt Sie Schritt für Schritt durch die Einrichtung. Es wird kein Internet benötigt. Vor der Installation sehen Sie eine Zusammenfassung; bis dahin wird nichts verändert.

Bitte bereithalten:
- Ihr Anmeldepasswort für diesen Rechner (sudo)
- Netzwerk angeschlossen, möglichst mit fester IP-Adresse
- für einen weiteren Host: den Beitrittscode vom Hauptrechner

Bedienung: Pfeiltasten und Tabulator, Eingabetaste bestätigt, Esc bricht ab." "WELCOME to the installation of OpenMediaPlatform

The wizard guides you through the setup step by step. No internet is needed. Before installing you see a summary; nothing is changed until then.

Please have ready:
- your login password for this computer (sudo)
- network connected, preferably with a static IP address
- for an additional host: the join code from the main computer

Controls: arrow keys and Tab, Enter confirms, Esc cancels.")"
ROLE=""
choose ROLE "$(t "ART DES RECHNERS

Hauptrechner: Es gibt genau EINEN. Auf ihm laufen Oberfläche und Datenbank; er kann auch selbst Bild und Ton verarbeiten. Für die erste oder einzige Installation wählen.

Weiterer Host: zusätzliche Rechenleistung für einen vorhandenen Hauptrechner." "TYPE OF COMPUTER

Main computer: there is exactly ONE. It runs the web interface and the database; it can also process picture and sound itself. Choose it for the first or only installation.

Additional host: extra processing power for an existing main computer.")" OMP_SETUP_ROLE \
  main "$(t 'Hauptrechner' 'Main computer')" \
  host "$(t 'Weiterer Host zu einem vorhandenen Hauptrechner' 'Additional host for an existing main computer')"
case "$ROLE" in main|host) ;; *) die "OMP_SETUP_ROLE: main|host" ;; esac
ask TARGET "$(t "INSTALLATIONSVERZEICHNIS

Hierhin werden die Programme und Daten kopiert. Die Vorgabe passt in fast allen Fällen. Bei einem Update dasselbe Verzeichnis wie bisher angeben." "INSTALLATION DIRECTORY

Programs and data are copied here. The default fits almost always. For an update enter the same directory as before.")" "$TARGET" OMP_SETUP_TARGET
[[ "$TARGET" = /* && "$TARGET" != *[[:space:]\'\"\#]* ]] || die "$(t 'Verzeichnis: voller Pfad ohne Leerzeichen und Sonderzeichen.' 'Directory: full path without spaces or special characters.')"
if [ "$ROLE" = main ]; then install_main; else install_host; fi
