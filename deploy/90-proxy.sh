#!/bin/sh
# NDM netfilter hook: restore PROXY NAT/FORWARD rules after Keenetic firewall reloads.
[ -f /opt/etc/proxy/enabled ] || exit 0
[ -x /opt/etc/proxy/firewall.sh ] || exit 0
/opt/etc/proxy/firewall.sh ensure >/dev/null 2>&1
exit 0
