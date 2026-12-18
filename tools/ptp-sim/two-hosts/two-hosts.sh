#!/bin/sh
# Zwei Netz-Namespaces (A Master, B Slave) über veth, ptp4l mit Software-Zeitstempel; nimmt pmc-Ausgaben auf.
# Aufruf: two-hosts.sh <Verzeichnis mit ptp4l und pmc> <Ausgabeverzeichnis>  (linuxptp mit `dpkg -x` entpackt, nicht installiert)
X=${1:?ptp4l-Verzeichnis}; O=${2:?Ausgabeverzeichnis}
unshare -rn sh -c '
  X=$1; O=$2
  unshare -n sleep 90 & S=$!; sleep 0.5
  ip link add va type veth peer name vb; ip link set vb netns $S
  ip addr add 10.9.0.1/24 dev va; ip link set va up; ip link set lo up
  nsenter -t $S -n sh -c "ip addr add 10.9.0.2/24 dev vb; ip link set vb up; ip link set lo up"
  printf "[global]\ntime_stamping software\nnetwork_transport UDPv4\ndomainNumber 0\nuds_address '$O'/%s.sock\n" a > $O/a.cfg
  printf "[global]\ntime_stamping software\nnetwork_transport UDPv4\ndomainNumber 0\nuds_address '$O'/%s.sock\n" b > $O/b.cfg
  $X/ptp4l -i va -f $O/a.cfg -m --priority1 100 > $O/a.log 2>&1 &
  PA=$!
  nsenter -t $S -n $X/ptp4l -i vb -f $O/b.cfg -m --priority1 200 > $O/b.log 2>&1 &
  sleep 50
  for n in a b; do $X/pmc -u -b 0 -d 0 -s $O/$n.sock -i $O/pmc.$n "GET PARENT_DATA_SET" "GET PORT_DATA_SET" "GET CURRENT_DATA_SET" > $O/pmc-$n.txt 2>&1; done
  if [ -n "$FAILOVER" ]; then   # Master A fällt aus: B soll nach dem Announce-Timeout selbst Grandmaster werden
    kill $PA; sleep 25
    $X/pmc -u -b 0 -d 0 -s $O/b.sock -i $O/pmc.b "GET PARENT_DATA_SET" "GET PORT_DATA_SET" "GET CURRENT_DATA_SET" > $O/pmc-b-after.txt 2>&1
  fi
  kill $S; kill 0
' sh $X $O
