#!/opt/bin/sh
# Установка / обновление proxy-keenetic на роутер Keenetic с Entware (mipsle).
#
# Использование на роутере (от root):
#   sh /opt/tmp/install.sh                 # скачать релиз с GitHub и установить
#   sh /opt/tmp/install.sh /path/to/proxy-keenetic-1.2.0.tar.gz   # локальный архив
#
# Переменные:
#   PROXY_VERSION=1.2.0       версия релиза
#   PROXY_DOWNLOAD_URL=...    прямая ссылка на tar.gz (если GitHub недоступен напрямую)
#
# Скрипт не перезаписывает client.json, settings.json, exclude-devices.txt и enabled.
# При обновлении со старой установки atsproxy (v1.1.x) настройки из /opt/etc/atsproxy
# переносятся в /opt/etc/proxy, старые службы и правила iptables удаляются.

set -eu

REPO="SDeJaVu/proxy-keenetic"
VERSION="${PROXY_VERSION:-1.2.0}"
ASSET="proxy-keenetic-${VERSION}.tar.gz"
PATH="/opt/sbin:/opt/bin:/opt/usr/sbin:/opt/usr/bin:/usr/sbin:/usr/bin:/sbin:/bin:$PATH"
export PATH

fail() {
    echo "proxy install: $*" >&2
    exit 1
}

[ "$(id -u)" = "0" ] || fail "запустите скрипт от root (ssh root@192.168.1.1 -p 222)."
[ -d /opt ] || fail "не найден каталог /opt — сначала установите Entware (пакет OPKG)."
[ -x /opt/sbin/iptables ] || fail "не найден /opt/sbin/iptables. Установите пакеты: opkg update && opkg install iptables curl ca-certificates"

TMP="/opt/tmp/proxy-install.$$"
mkdir -p "$TMP"
trap 'rm -rf "$TMP"' EXIT

if [ "${1:-}" != "" ]; then
    [ -f "$1" ] || fail "файл не найден: $1"
    cp "$1" "$TMP/$ASSET"
else
    CURL="$(command -v curl || true)"
    [ -n "$CURL" ] || fail "нет curl. Установите: opkg install curl ca-certificates"
    URL="${PROXY_DOWNLOAD_URL:-https://github.com/${REPO}/releases/download/v${VERSION}/${ASSET}}"
    echo "Скачиваю $URL ..."
    "$CURL" -fsSL --connect-timeout 20 --max-time 180 -o "$TMP/$ASSET" "$URL" || fail "не удалось скачать ${ASSET}. Проверьте интернет на роутере или скачайте архив на ПК и передайте путь параметром."

    # Необязательная проверка SHA-256, если рядом лежит SHA256SUMS и есть sha256sum.
    SUMS_URL="${URL%/*}/SHA256SUMS"
    if "$CURL" -fsSL --connect-timeout 10 --max-time 30 -o "$TMP/SHA256SUMS" "$SUMS_URL" 2>/dev/null; then
        want=""
        while read -r sum name; do
            if [ "$name" = "$ASSET" ]; then want="$sum"; fi
        done < "$TMP/SHA256SUMS"
        if [ -n "$want" ] && command -v sha256sum >/dev/null 2>&1; then
            got="$(sha256sum "$TMP/$ASSET")"
            got="${got%% *}"
            [ "$got" = "$want" ] || fail "контрольная сумма SHA-256 не совпала: скачанный архив повреждён."
            echo "SHA-256 проверена."
        fi
    fi
fi

echo "Останавливаю старые службы (если были установлены)..."
[ -x /opt/etc/init.d/S92redirect ] && /opt/etc/init.d/S92redirect stop >/dev/null 2>&1 || true
[ -x /opt/etc/init.d/S91proxy ] && /opt/etc/init.d/S91proxy stop >/dev/null 2>&1 || true
if [ -x /opt/etc/proxy/firewall.sh ]; then
    /opt/etc/proxy/firewall.sh stop >/dev/null 2>&1 || true
fi

# --- Миграция со старой установки atsproxy (v1.1.x) ---
LEGACY_DIR=/opt/etc/atsproxy
if [ -d "$LEGACY_DIR" ] || [ -x /opt/etc/init.d/S91atsproxy ] || [ -x /opt/sbin/atsproxy ]; then
    echo "Обнаружена старая установка atsproxy — переношу настройки и удаляю старые файлы..."
    [ -x /opt/etc/init.d/S92atsredirect ] && /opt/etc/init.d/S92atsredirect stop >/dev/null 2>&1 || true
    [ -x /opt/etc/init.d/S91atsproxy ] && /opt/etc/init.d/S91atsproxy stop >/dev/null 2>&1 || true
    [ -x "$LEGACY_DIR/firewall.sh" ] && "$LEGACY_DIR/firewall.sh" stop >/dev/null 2>&1 || true
    # добить старые цепочки iptables, если firewall.sh не смог их снять
    IPT="/opt/sbin/iptables -w"
    while $IPT -t nat -D PREROUTING -i br0 -p tcp -j ATS_PROXY_NAT 2>/dev/null; do :; done
    $IPT -t nat -F ATS_PROXY_NAT 2>/dev/null || true
    $IPT -t nat -X ATS_PROXY_NAT 2>/dev/null || true
    while $IPT -D FORWARD -i br0 -j ATS_PROXY_FWD 2>/dev/null; do :; done
    $IPT -F ATS_PROXY_FWD 2>/dev/null || true
    $IPT -X ATS_PROXY_FWD 2>/dev/null || true

    rm -f /opt/sbin/atsproxy /opt/sbin/atsredirect \
          /opt/etc/init.d/S91atsproxy /opt/etc/init.d/S92atsredirect \
          /opt/etc/ndm/netfilter.d/90-atsproxy.sh /opt/etc/cron.1min/atsproxy-watchdog \
          /opt/var/run/atsproxy.pid /opt/var/run/atsredirect.pid \
          /opt/var/log/atsproxy.log /opt/var/log/atsredirect.log
    if [ -d "$LEGACY_DIR" ]; then
        if [ ! -d /opt/etc/proxy ]; then
            mv "$LEGACY_DIR" /opt/etc/proxy
            echo "Настройки перенесены: $LEGACY_DIR -> /opt/etc/proxy"
        else
            for f in client.json settings.json exclude-devices.txt; do
                if [ -f "$LEGACY_DIR/$f" ] && [ ! -f "/opt/etc/proxy/$f" ]; then
                    cp -p "$LEGACY_DIR/$f" "/opt/etc/proxy/$f"
                fi
            done
            rm -rf "$LEGACY_DIR"
        fi
    fi
fi

mkdir -p /opt/sbin /opt/etc/init.d /opt/etc/proxy \
         /opt/etc/ndm/netfilter.d /opt/etc/cron.1min /opt/var/log /opt/var/run

echo "Распаковываю архив в /opt ..."
tar -xzf "$TMP/$ASSET" -C /opt || fail "не удалось распаковать архив."

# остатки прежних имён в каталоге настроек (если он перенесён из atsproxy)
rm -f /opt/etc/proxy/run-atsproxy.sh /opt/etc/proxy/run-atsredirect.sh /opt/etc/proxy/proxy.env

chmod 755 /opt/sbin/proxy /opt/sbin/proxy-redirect \
          /opt/etc/init.d/S91proxy /opt/etc/init.d/S92redirect \
          /opt/etc/proxy/firewall.sh \
          /opt/etc/proxy/run-proxy.sh /opt/etc/proxy/run-redirect.sh \
          /opt/etc/ndm/netfilter.d/90-proxy.sh \
          /opt/etc/cron.1min/proxy-watchdog
chmod 700 /opt/etc/proxy
for f in client.json settings.json exclude-devices.txt; do
    [ -f "/opt/etc/proxy/$f" ] && chmod 600 "/opt/etc/proxy/$f" || true
done
if [ ! -f /opt/etc/proxy/exclude-devices.txt ]; then
    cp /opt/etc/proxy/exclude-devices.txt.example /opt/etc/proxy/exclude-devices.txt
    chmod 600 /opt/etc/proxy/exclude-devices.txt
fi

if [ -f /opt/etc/proxy/client.json ]; then
    echo "Запускаю службы..."
    /opt/etc/init.d/S91proxy start || fail "proxy не запустился, смотрите /opt/var/log/proxy.log"
    /opt/etc/init.d/S92redirect start || fail "proxy-redirect не запустился, смотрите /opt/var/log/proxy-redirect.log и /opt/etc/proxy/firewall.sh"
    /opt/sbin/proxy status || true
    echo
    echo "Готово. Веб-панель Kproxy: http://192.168.1.1:13129/"
    echo "Если LAN-IP роутера не 192.168.1.1, поправьте PROXY_UI_BIND в /opt/etc/init.d/S91proxy и перезапустите службу."
else
    echo
    echo "Файлы установлены, но не найден /opt/etc/proxy/client.json — службы не запущены."
    echo "Положите конфигурацию (из панели вашего прокси-сервера или по шаблону из /opt/etc/proxy/client.json.*.example):"
    echo "  cat > /opt/etc/proxy/client.json <<'EOF'"
    echo "  { ... }"
    echo "  EOF"
    echo "  chmod 600 /opt/etc/proxy/client.json"
    echo "Затем запустите:"
    echo "  /opt/etc/init.d/S91proxy start"
    echo "  /opt/etc/init.d/S92redirect start"
fi
