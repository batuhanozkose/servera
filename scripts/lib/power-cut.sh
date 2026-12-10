#!/bin/sh
# Run at boot by scripts/takeover-real-test.sh's power cut, once: keeps this server out of reach of
# the given addresses and of the mesh for SECONDS, then lifts the cut and removes itself.
#
#   power-cut.sh SECONDS ADDRESS...
#
# Docker, and Servera's mesh, put their own rules first in the chains as they start: the cut is put
# back first every second.
secs=$1
shift
systemctl disable servera-test-down.service >/dev/null 2>&1
rm -f /etc/systemd/system/servera-test-down.service
iptables -N SERVERA-TEST-CUT 2>/dev/null || iptables -F SERVERA-TEST-CUT
for ip in "$@"; do
  iptables -A SERVERA-TEST-CUT -s "$ip" -j DROP
  iptables -A SERVERA-TEST-CUT -d "$ip" -j DROP
done
iptables -A SERVERA-TEST-CUT -d 10.127.0.0/16 -j DROP
iptables -A SERVERA-TEST-CUT -s 10.127.0.0/16 -j DROP
end=$(($(date +%s) + secs))
while [ "$(date +%s)" -lt "$end" ]; do
  for c in INPUT OUTPUT FORWARD; do
    [ "$(iptables -S "$c" | sed -n 2p)" = "-A $c -j SERVERA-TEST-CUT" ] && continue
    while iptables -D "$c" -j SERVERA-TEST-CUT 2>/dev/null; do :; done
    iptables -I "$c" 1 -j SERVERA-TEST-CUT
  done
  conntrack -F >/dev/null 2>&1
  sleep 1
done
for c in INPUT OUTPUT FORWARD; do
  while iptables -D "$c" -j SERVERA-TEST-CUT 2>/dev/null; do :; done
done
iptables -F SERVERA-TEST-CUT
iptables -X SERVERA-TEST-CUT
rm -f /usr/local/sbin/servera-test-down
