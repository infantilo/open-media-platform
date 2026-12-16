#!/usr/bin/env bash
# Virtual IP for an orchestrator cluster (keepalived, VRRP). Run on EVERY orchestrator machine.
# The browser and the host agents use the virtual IP; it moves to another machine when the local orchestrator stops answering.
#
#   OMP_VIP_PASSWORD=<1-8 chars> deploy/keepalived/setup-vip.sh --vip 192.168.0.100/24 --peers 192.168.0.60,192.168.0.61
#
#   --vip ADDR/PREFIX     the virtual IPv4 address (free address in the same subnet as all orchestrators)
#   --peers IP,IP[,..]    the addresses of ALL orchestrator machines (this machine's own address may be included)
#   --interface NAME      network interface (default: the one that routes to the first other peer)
#   --priority N          1-254, higher wins the first election (default 100)
#   --router-id N         1-255, must be unique per virtual IP in the network (default 51)
#   --port N              HTTP port of the orchestrator (default 8000)
#   --no-enable           write the files only, do not enable/start the service
#   --dry-run             print the configuration, change nothing
#   --yes                 no confirmation prompts
#   --remove              stop keepalived and remove this configuration
set -euo pipefail

SRC_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CONF="${OMP_KEEPALIVED_CONF:-/etc/keepalived/keepalived.conf}"
CHECK=/usr/libexec/keepalived/omp-vip-check
MARK="# managed-by: omp setup-vip"
VIP=""; PEERS=""; IFACE=""; PRIO=100; VRID=51; PORT=8000; ENABLE=1; DRY=0; YES=0; REMOVE=0

die() { echo "setup-vip: $*" >&2; exit 1; }
have() { command -v "$1" >/dev/null 2>&1; }
while [ $# -gt 0 ]; do
  a="$1"; shift
  case "$a" in
    --vip) VIP="${1:-}"; shift || true ;;
    --peers) PEERS="${1:-}"; shift || true ;;
    --interface) IFACE="${1:-}"; shift || true ;;
    --priority) PRIO="${1:-}"; shift || true ;;
    --router-id) VRID="${1:-}"; shift || true ;;
    --port) PORT="${1:-}"; shift || true ;;
    --no-enable) ENABLE=0 ;;
    --dry-run) DRY=1 ;;
    --yes|-y) YES=1 ;;
    --remove) REMOVE=1 ;;
    -h|--help) sed -n '2,18p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "unknown option: $a (see --help)" ;;
  esac
done

SUDO=""; [ "$(id -u)" = 0 ] || SUDO="sudo"
confirm() {
  [ "$YES" = 1 ] && return 0
  local r; read -r -p "$1 [y/N] " r || return 1
  [[ "$r" =~ ^[yYjJ] ]]
}

if [ "$REMOVE" = 1 ]; then
  $SUDO grep -qF "$MARK" "$CONF" 2>/dev/null || die "$CONF was not written by this script, leaving it alone"
  [ "$DRY" = 1 ] && { echo "[dry-run] would stop keepalived and remove $CONF and $CHECK"; exit 0; }
  have systemctl && $SUDO systemctl disable --now keepalived || true
  $SUDO rm -f "$CONF" "$CHECK"
  echo "Virtual IP configuration removed."
  exit 0
fi

# ---- Input --------------------------------------------------------------------
is_ipv4() {
  local IFS=. o
  [[ "$1" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || return 1
  for o in $1; do [ "$((10#$o))" -le 255 ] || return 1; done
}
is_num() { [[ "$1" =~ ^[0-9]+$ ]] && [ "$1" -ge "$2" ] && [ "$1" -le "$3" ]; }
[[ "$VIP" == */* ]] && is_ipv4 "${VIP%/*}" && is_num "${VIP#*/}" 1 32 || die "--vip ADDR/PREFIX is required, e.g. 192.168.0.100/24"
is_num "$PRIO" 1 254 || die "--priority must be 1-254"
is_num "$VRID" 1 255 || die "--router-id must be 1-255"
is_num "$PORT" 1 65535 || die "--port must be 1-65535"
[ -n "$PEERS" ] || die "--peers is required (addresses of all orchestrator machines)"
PASS="${OMP_VIP_PASSWORD:-}"
[[ "$PASS" =~ ^[A-Za-z0-9_.-]{1,8}$ ]] || die "set OMP_VIP_PASSWORD (1-8 characters A-Z a-z 0-9 _ . -, the same on every machine)"
have ip || die "the command 'ip' (iproute2) is missing"

mapfile -t LOCAL_IPS < <(ip -o -4 addr show | awk '{split($4,a,"/"); print a[1]}')
is_local() { local x; for x in "${LOCAL_IPS[@]}"; do [ "$x" = "$1" ] && return 0; done; return 1; }
OTHERS=()
IFS=, read -r -a ALL <<<"$PEERS"
for p in "${ALL[@]}"; do
  is_ipv4 "$p" || die "not an IPv4 address in --peers: $p"
  [ "$p" != "${VIP%/*}" ] || die "the virtual IP must not be one of the machine addresses"
  is_local "$p" || OTHERS+=("$p")
done
[ "${#OTHERS[@]}" -ge 1 ] || die "--peers contains no other machine"

ROUTE="$(ip -4 -o route get "${OTHERS[0]}")" || die "no route to ${OTHERS[0]}"
[ -n "$IFACE" ] || IFACE="$(sed -n 's/.* dev \([^ ]*\).*/\1/p' <<<"$ROUTE")"
SRC_IP="$(ip -o -4 addr show dev "$IFACE" | awk '{split($4,a,"/"); print a[1]}' | grep -vx "${VIP%/*}" | head -n1)"
[ -n "$SRC_IP" ] || die "interface $IFACE has no IPv4 address"

# ---- Configuration ------------------------------------------------------------
render() {
  cat <<CFG
$MARK
global_defs {
    router_id omp_$(uname -n | tr -c 'A-Za-z0-9\n' '_')
    enable_script_security
    script_user nobody
}
vrrp_script omp_health {
    script "$CHECK $PORT"
    interval 2
    timeout 3
    fall 3
    rise 2
}
vrrp_instance omp_vip {
    # all BACKUP + nopreempt: a returning machine does not take the address back (no second interruption)
    state BACKUP
    nopreempt
    interface $IFACE
    virtual_router_id $VRID
    priority $PRIO
    advert_int 1
    unicast_src_ip $SRC_IP
    unicast_peer {
$(printf '        %s\n' "${OTHERS[@]}")
    }
    authentication {
        auth_type PASS
        auth_pass $PASS
    }
    virtual_ipaddress {
        $VIP dev $IFACE
    }
    track_script {
        omp_health
    }
}
CFG
}

if [ "$DRY" = 1 ]; then render | sed 's/auth_pass .*/auth_pass ********/'; exit 0; fi

# ---- Install ------------------------------------------------------------------
if ! have keepalived && ! [ -x /usr/sbin/keepalived ]; then
  if   have apt-get; then cmd="apt-get install -y keepalived"
  elif have dnf;     then cmd="dnf install -y keepalived"
  else die "keepalived is not installed; install it with your package manager and run again"; fi
  confirm "keepalived is not installed. Run '$SUDO $cmd' now?" || die "aborted"
  $SUDO $cmd || die "installing keepalived failed (offline machine: it is part of the offline bundle, run the offline installer first)"
fi
have curl || die "curl is missing (needed by the health check)"

if $SUDO test -s "$CONF" && ! $SUDO grep -qF "$MARK" "$CONF"; then
  confirm "$CONF exists and was not written by this script. Replace it (a copy is kept as $CONF.before-omp)?" || die "aborted"
  $SUDO cp -p "$CONF" "$CONF.before-omp"
fi
$SUDO install -d -m 755 "$(dirname "$CHECK")" "$(dirname "$CONF")"
$SUDO install -m 755 "$SRC_DIR/omp-vip-check" "$CHECK"
tmp="$(mktemp)"; trap 'rm -f "$tmp"' EXIT
render >"$tmp"
$SUDO install -m 600 "$tmp" "$CONF"

# SELinux (Rocky/RHEL): without this boolean the health check may not connect to the orchestrator port.
if have getenforce && [ "$(getenforce)" = Enforcing ] && getsebool keepalived_connect_any >/dev/null 2>&1; then
  $SUDO setsebool -P keepalived_connect_any 1
fi
# firewalld: VRRP is IP protocol 112, not a TCP/UDP port.
if have firewall-cmd && systemctl is-active --quiet firewalld; then
  if confirm "firewalld is active. Allow VRRP (IP protocol 112) from the other orchestrators?"; then
    for p in "${OTHERS[@]}"; do
      $SUDO firewall-cmd --permanent --add-rich-rule="rule family=ipv4 source address=$p protocol value=vrrp accept" >/dev/null
    done
    $SUDO firewall-cmd --reload >/dev/null
  else
    echo "Note: without this rule every machine takes the virtual IP at the same time."
  fi
fi

if [ "$ENABLE" = 1 ]; then
  $SUDO systemctl enable keepalived
  $SUDO systemctl restart keepalived
fi

echo "Done: virtual IP ${VIP%/*} on $IFACE (this machine $SRC_IP, peers ${OTHERS[*]})."
echo "Browser:     http://${VIP%/*}:$PORT"
echo "Host agents: OMP_ORCHESTRATOR_URL=http://${VIP%/*}:$PORT"
echo "Keep OMP_ORCHESTRATOR_URL of the orchestrators themselves on their OWN address."
"$CHECK" "$PORT" 2>/dev/null || echo "Note: no orchestrator answers on port $PORT yet; this machine will not take the address until one does."
