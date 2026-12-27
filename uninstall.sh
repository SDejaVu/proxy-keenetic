#!/opt/bin/sh
# Удаление proxy-keenetic с роутера Keenetic.
#   sh uninstall.sh          — удалить программу и автозагрузку, настройки оставить
#   sh uninstall.sh --purge  — удалить также /opt/etc/proxy (client.json, settings.json, списки)
set -eu

PURGE=0
[ "${1:-}" = "--purge" ] && PURGE=1

PATH="/opt/sbin:/opt/bin:/opt/usr/sbin:/opt/usr/bin:/usr/sbin:/usr/bin:/sbin:/bin:$PATH"
export PATH

[ "$(id -u)" = "0" ] || { echo "Запустите от root." >&2; exit 1; }

if [ -x /opt/etc/init.d/S92redirect ]; then
    /opt/etc/init.d/S92redirect stop >/dev/null 2>&1 || true
fi
if [ -x /opt/etc/init.d/S91proxy ]; then
    /opt/etc/init.d/S91proxy stop >/dev/null 2>&1 || true
fi
if [ -x /opt/etc/proxy/firewall.sh ]; then
    /opt/etc/proxy/firewall.sh stop >/dev/null 2>&1 || true
fi

rm -f /opt/sbin/proxy /opt/sbin/proxy-redirect
rm -f /opt/etc/init.d/S91proxy /opt/etc/init.d/S92redirect
rm -f /opt/etc/ndm/netfilter.d/90-proxy.sh
rm -f /opt/etc/cron.1min/proxy-watchdog
rm -f /opt/etc/proxy/firewall.sh
rm -f /opt/etc/proxy/run-proxy.sh /opt/etc/proxy/run-redirect.sh
rm -f /opt/var/run/proxy.pid /opt/var/run/proxy-redirect.pid

if [ "$PURGE" = "1" ]; then
    rm -rf /opt/etc/proxy
    echo "Удалено полностью, включая настройки."
else
    echo "Программа и автозагрузка удалены. Настройки оставлены в /opt/etc/proxy."
    echo "Для полного удаления: rm -rf /opt/etc/proxy"
fi
