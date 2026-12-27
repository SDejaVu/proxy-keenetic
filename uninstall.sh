#!/opt/bin/sh
# Удаление atsproxy-keenetic с роутера Keenetic.
#   sh uninstall.sh          — удалить программу и автозагрузку, настройки оставить
#   sh uninstall.sh --purge  — удалить также /opt/etc/atsproxy (client.json, settings.json, списки)
set -eu

PURGE=0
[ "${1:-}" = "--purge" ] && PURGE=1

PATH="/opt/sbin:/opt/bin:/opt/usr/sbin:/opt/usr/bin:/usr/sbin:/usr/bin:/sbin:/bin:$PATH"
export PATH

[ "$(id -u)" = "0" ] || { echo "Запустите от root." >&2; exit 1; }

if [ -x /opt/etc/init.d/S92atsredirect ]; then
    /opt/etc/init.d/S92atsredirect stop >/dev/null 2>&1 || true
fi
if [ -x /opt/etc/init.d/S91atsproxy ]; then
    /opt/etc/init.d/S91atsproxy stop >/dev/null 2>&1 || true
fi
if [ -x /opt/etc/atsproxy/firewall.sh ]; then
    /opt/etc/atsproxy/firewall.sh stop >/dev/null 2>&1 || true
fi

rm -f /opt/sbin/atsproxy /opt/sbin/atsredirect
rm -f /opt/etc/init.d/S91atsproxy /opt/etc/init.d/S92atsredirect
rm -f /opt/etc/ndm/netfilter.d/90-atsproxy.sh
rm -f /opt/etc/cron.1min/atsproxy-watchdog
rm -f /opt/etc/atsproxy/firewall.sh
rm -f /opt/etc/atsproxy/run-atsproxy.sh /opt/etc/atsproxy/run-atsredirect.sh
rm -f /opt/var/run/atsproxy.pid /opt/var/run/atsredirect.pid

if [ "$PURGE" = "1" ]; then
    rm -rf /opt/etc/atsproxy
    echo "Удалено полностью, включая настройки."
else
    echo "Программа и автозагрузка удалены. Настройки оставлены в /opt/etc/atsproxy."
    echo "Для полного удаления: rm -rf /opt/etc/atsproxy"
fi
