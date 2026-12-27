#!/bin/sh
# NDM netfilter hook: restore ATS_PROXY NAT/FORWARD rules after Keenetic firewall reloads.
[ -f /opt/etc/atsproxy/enabled ] || exit 0
[ -x /opt/etc/atsproxy/firewall.sh ] || exit 0
/opt/etc/atsproxy/firewall.sh ensure >/dev/null 2>&1
exit 0
