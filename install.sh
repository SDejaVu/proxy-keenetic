#!/opt/bin/sh
# Установка / обновление atsproxy-keenetic на роутер Keenetic с Entware (mipsle).
#
# Использование на роутере (от root):
#   sh /opt/tmp/install.sh                 # скачать релиз с GitHub и установить
#   sh /opt/tmp/install.sh /path/to/atsproxy-keenetic-1.1.1.tar.gz   # локальный архив
#
# Переменные:
#   ATSPROXY_VERSION=1.1.1   версия релиза
#   ATSPROXY_DOWNLOAD_URL=... прямая ссылка на tar.gz (если GitHub недоступен напрямую)
#
# Скрипт не перезаписывает client.json, settings.json, exclude-devices.txt и enabled.

set -eu

REPO="SDeJaVu/atsproxy-keenetic"
VERSION="${ATSPROXY_VERSION:-1.1.1}"
ASSET="atsproxy-keenetic-${VERSION}.tar.gz"
PATH="/opt/sbin:/opt/bin:/opt/usr/sbin:/opt/usr/bin:/usr/sbin:/usr/bin:/sbin:/bin:$PATH"
export PATH

fail() {
    echo "atsproxy install: $*" >&2
    exit 1
}

[ "$(id -u)" = "0" ] || fail "запустите скрипт от root (ssh root@192.168.1.1 -p 222)."
[ -d /opt ] || fail "не найден каталог /opt — сначала установите Entware (пакет OPKG)."
[ -x /opt/sbin/iptables ] || fail "не найден /opt/sbin/iptables. Установите пакеты: opkg update && opkg install iptables curl ca-certificates"

TMP="/opt/tmp/atsproxy-install.$$"
mkdir -p "$TMP"
trap 'rm -rf "$TMP"' EXIT

if [ "${1:-}" != "" ]; then
    [ -f "$1" ] || fail "файл не найден: $1"
    cp "$1" "$TMP/$ASSET"
else
    CURL="$(command -v curl || true)"
    [ -n "$CURL" ] || fail "нет curl. Установите: opkg install curl ca-certificates"
    URL="${ATSPROXY_DOWNLOAD_URL:-https://github.com/${REPO}/releases/download/v${VERSION}/${ASSET}}"
    echo "Скачиваю $URL ..."
    "$CURL" -fsSL --connect-timeout 20 --max-time 180 -o "$TMP/$ASSET" "$URL" || fail "не удалось скачать ${ASSET}. Проверьте интернет на роутере или скачайте архив на ПК и передайте путь параметром."

    # Необязательная проверка SHA-256, если рядом лежит SHA256SUMS и есть sha256sum.
    SUMS_URL="${URL%/*}/SHA256SUMS"
    if "$CURL" -fsSL --connect-timeout 10 --max-time 30 -o "$TMP/SHA256SUMS" "$SUMS_URL" 2>/dev/null; then
        want=""
        while read -r sum name; do
            [ "$name" = "$ASSET" ] && want="$sum"
        done < "$TMP/SHA256SUMS"
        if [ -n "$want" ] && command -v sha256sum >/dev/null 2>&1; then
            got="$(sha256sum "$TMP/$ASSET" | while read -r h rest; do echo "$h"; done)"
            [ "$got" = "$want" ] || fail "контрольная сумма SHA-256 не совпала: скачанный архив повреждён."
            echo "SHA-256 проверена."
        fi
    fi
fi

echo "Останавливаю старые службы (если были установлены)..."
[ -x /opt/etc/init.d/S92atsredirect ] && /opt/etc/init.d/S92atsredirect stop >/dev/null 2>&1 || true
[ -x /opt/etc/init.d/S91atsproxy ] && /opt/etc/init.d/S91atsproxy stop >/dev/null 2>&1 || true

mkdir -p /opt/sbin /opt/etc/init.d /opt/etc/atsproxy \
         /opt/etc/ndm/netfilter.d /opt/etc/cron.1min /opt/var/log /opt/var/run

echo "Распаковываю архив в /opt ..."
tar -xzf "$TMP/$ASSET" -C /opt || fail "не удалось распаковать архив."

chmod 755 /opt/sbin/atsproxy /opt/sbin/atsredirect \
          /opt/etc/init.d/S91atsproxy /opt/etc/init.d/S92atsredirect \
          /opt/etc/atsproxy/firewall.sh \
          /opt/etc/atsproxy/run-atsproxy.sh /opt/etc/atsproxy/run-atsredirect.sh \
          /opt/etc/ndm/netfilter.d/90-atsproxy.sh \
          /opt/etc/cron.1min/atsproxy-watchdog
chmod 700 /opt/etc/atsproxy
for f in client.json settings.json exclude-devices.txt; do
    [ -f "/opt/etc/atsproxy/$f" ] && chmod 600 "/opt/etc/atsproxy/$f" || true
done
if [ ! -f /opt/etc/atsproxy/exclude-devices.txt ]; then
    cp /opt/etc/atsproxy/exclude-devices.txt.example /opt/etc/atsproxy/exclude-devices.txt
    chmod 600 /opt/etc/atsproxy/exclude-devices.txt
fi

if [ -f /opt/etc/atsproxy/client.json ]; then
    echo "Запускаю службы..."
    /opt/etc/init.d/S91atsproxy start || fail "atsproxy не запустился, смотрите /opt/var/log/atsproxy.log"
    /opt/etc/init.d/S92atsredirect start || fail "atsredirect не запустился, смотрите /opt/var/log/atsredirect.log и /opt/etc/atsproxy/firewall.sh"
    /opt/sbin/atsproxy status || true
    echo
    echo "Готово. Веб-панель Kproxy: http://192.168.1.1:13129/"
    echo "Если LAN-IP роутера не 192.168.1.1, поправьте ATSPROXY_UI_BIND в /opt/etc/init.d/S91atsproxy и перезапустите службу."
else
    echo
    echo "Файлы установлены, но не найден /opt/etc/atsproxy/client.json — службы не запущены."
    echo "Положите конфигурацию (из панели вашего прокси-сервера или по шаблону из /opt/etc/atsproxy/client.json.*.example):"
    echo "  cat > /opt/etc/atsproxy/client.json <<'EOF'"
    echo "  { ... }"
    echo "  EOF"
    echo "  chmod 600 /opt/etc/atsproxy/client.json"
    echo "Затем запустите:"
    echo "  /opt/etc/init.d/S91atsproxy start"
    echo "  /opt/etc/init.d/S92atsredirect start"
fi
