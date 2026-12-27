#!/opt/bin/sh
PATH=/opt/sbin:/opt/bin:/opt/usr/sbin:/opt/usr/bin:/usr/sbin:/usr/bin:/sbin:/bin
# iptables rules for transparent AtsProxy on Keenetic.
# Devices listed in exclude-devices.txt bypass the proxy completely.
IPT=/opt/sbin/iptables
CH_NAT=ATS_PROXY_NAT
CH_FWD=ATS_PROXY_FWD
REDIR_PORT=13200
EXCL=/opt/etc/atsproxy/exclude-devices.txt

list_excl() {
    [ -f "$EXCL" ] || return 0
    grep -v '^[[:space:]]*#' "$EXCL" 2>/dev/null | tr -d '\r' | while read -r mac rest; do
        [ -n "$mac" ] && echo "$mac"
    done
}

add_nat() {
    $IPT -t nat -N "$CH_NAT" 2>/dev/null
    $IPT -t nat -F "$CH_NAT" 2>/dev/null
    for net in 0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/4 240.0.0.0/4; do
        $IPT -t nat -A "$CH_NAT" -d "$net" -j RETURN
    done
    for mac in $(list_excl); do
        $IPT -t nat -A "$CH_NAT" -m mac --mac-source "$mac" -j RETURN
    done
    $IPT -t nat -A "$CH_NAT" -p tcp --dport 443 -j REDIRECT --to-ports "$REDIR_PORT"
    $IPT -t nat -A "$CH_NAT" -p tcp --dport 80 -j REDIRECT --to-ports "$REDIR_PORT"
    $IPT -t nat -C PREROUTING -i br0 -p tcp -j "$CH_NAT" 2>/dev/null || \
        $IPT -t nat -A PREROUTING -i br0 -p tcp -j "$CH_NAT"
}

add_fwd() {
    $IPT -N "$CH_FWD" 2>/dev/null
    $IPT -F "$CH_FWD" 2>/dev/null
    for mac in $(list_excl); do
        $IPT -A "$CH_FWD" -m mac --mac-source "$mac" -j RETURN
    done
    $IPT -A "$CH_FWD" -p udp --dport 443 -j REJECT --reject-with icmp-port-unreachable
    $IPT -C FORWARD -i br0 -j "$CH_FWD" 2>/dev/null || \
        $IPT -I FORWARD 1 -i br0 -j "$CH_FWD"
    # remove legacy direct QUIC rule if still present
    while $IPT -D FORWARD -i br0 -p udp --dport 443 -j REJECT --reject-with icmp-port-unreachable 2>/dev/null; do :; done
}

del_nat() {
    while $IPT -t nat -D PREROUTING -i br0 -p tcp -j "$CH_NAT" 2>/dev/null; do :; done
    $IPT -t nat -F "$CH_NAT" 2>/dev/null
    $IPT -t nat -X "$CH_NAT" 2>/dev/null
}

del_fwd() {
    while $IPT -D FORWARD -i br0 -j "$CH_FWD" 2>/dev/null; do :; done
    while $IPT -D FORWARD -i br0 -p udp --dport 443 -j REJECT --reject-with icmp-port-unreachable 2>/dev/null; do :; done
    $IPT -F "$CH_FWD" 2>/dev/null
    $IPT -X "$CH_FWD" 2>/dev/null
}

case "$1" in
    start|ensure)
        add_nat
        add_fwd
        ;;
    stop)
        del_nat
        del_fwd
        ;;
    *)
        echo "usage: $0 {start|stop|ensure}"
        ;;
esac
