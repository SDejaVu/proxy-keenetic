# Пошаговая установка на Keenetic Viva (KN-1913)

Проверено на Keenetic Viva **KN-1913** с KeeneticOS 5.1.10 и Entware на USB-накопителе (`OPKG`). Для других моделей Keenetic с Entware действия те же; бинарники в релизе собраны под `mipsle` (MIPS little-endian, softfloat).

## Что понадобится

- Роутер Keenetic с установленным Entware (каталог `/opt`, команда `opkg`).
- SSH-доступ к роутеру под `root` (в этой инструкции — Entware dropbear на порту 222: `ssh -p 222 root@192.168.1.1`; пароль root — пароль администратора роутера, если вы его не меняли).
- Интернет на роутере (для `opkg` и скачивания релиза) либо архив с релиза, скачанный на ПК.
- Параметры вашего прокси-сервера или готовый `client.json` из панели proxy.
- Команды ниже выполняются в shell Entware (`/opt/bin/sh`), а не в CLI NDM.

## Шаг 1. Подготовка Entware и зависимостей

Подключитесь к роутеру по SSH. Обновите пакеты и установите зависимости:

```sh
opkg update
opkg install iptables curl ca-certificates
```

Для диагностики пригодятся `openssl-util` и `busybox`, но обязательны только `iptables`, `curl`, `ca-certificates`. Проверьте, что `iptables` на месте:

```sh
/opt/sbin/iptables --version
# iptables v1.4.21 или новее
```

> В тестовой конфигурации стояли: `busybox 1.37.0-4`, `iptables 1.4.21-4`, `curl 8.12.1-2`, `ca-certificates 20250419-2`, `dropbear 2024.86-1`.
> Никакие маршруты по умолчанию и Keenetic-подключения «Прокси» не используются и не изменяются.

## Шаг 2. Создайте `client.json`

`proxy` при старте читает `/opt/etc/proxy/client.json`. Папка и файл должны быть защищены:

```sh
mkdir -p /opt/etc/proxy
chmod 700 /opt/etc/proxy
```

Выберите один из вариантов.

### Вариант А. Готовый файл из панели прокси-сервера

В панели proxy для клиента (например, `keenetic-home`) скачайте `client.json`. Если панель даёт ссылку, скачайте её прямо на роутере:

```sh
curl -fsSL -o /opt/etc/proxy/client.json 'https://ваш-сервер/путь/client.json'
chmod 600 /opt/etc/proxy/client.json
```

Если файл уже на ПК, создайте его на роутере через here-doc (вставьте содержимое между `EOF`):

```sh
cat > /opt/etc/proxy/client.json <<'EOF'
{
  "name": "keenetic-home",
  ...
}
EOF
chmod 600 /opt/etc/proxy/client.json
```

### Вариант Б. Вручную по шаблону

Шаблоны лежат в репозитории (`deploy/client.json.*.example`) и попадают в `/opt/etc/proxy/` после установки. Для начала можно скопировать шаблон:

```sh
# HTTP-прокси без авторизации:
cp /opt/etc/proxy/client.json.none.example /opt/etc/proxy/client.json
# или с логином/паролем:
# cp /opt/etc/proxy/client.json.password.example /opt/etc/proxy/client.json
# или mTLS:
# cp /opt/etc/proxy/client.json.cert.example /opt/etc/proxy/client.json
chmod 600 /opt/etc/proxy/client.json
```

Отредактируйте файл (`vi /opt/etc/proxy/client.json`):

- `server` — адрес прокси-сервера (без `http://`);
- `port` — порт прокси-сервера;
- `api` — хост для проверки связи и общих списков (`GET http://<api>/proxy-api/hb`); для обычного прокси можно указать любой доступный HTTP-хост (например, `example.com`), а если heartbeat не нужен — выключите failsafe в панели (см. [CONFIG.md](CONFIG.md));
- `protocol` — `http` или `https` (для `auth: "cert"` всегда TLS);
- `auth` — `cert`, `password` или `none`;
- `ca`, `cert`, `key` — PEM-сертификаты для mTLS (или CA для HTTPS), `username`/`password` — для Basic;
- `local_port` — локальный порт прокси (по умолчанию `13128`).

Проверить синтаксис JSON можно на роутере, например через `python` на ПК или просто визуально; `proxy status` сообщит «Настройки повреждены», если файл некорректен.

> Не используйте один и тот же mTLS-сертификат на нескольких устройствах, если сервер это ограничивает. Приватный ключ из `client.json` не покидает роутер.

## Шаг 3. Установите файлы

### Способ 1: установщик с GitHub (рекомендуется)

```sh
mkdir -p /opt/tmp && cd /opt/tmp
curl -fsSL -O https://raw.githubusercontent.com/SDeJaVu/proxy-keenetic/main/install.sh
chmod +x install.sh
./install.sh
```

Установщик:

1. Проверит, что запущен от root, есть `/opt` и `/opt/sbin/iptables`.
2. Скачает `proxy-keenetic-1.2.0.tar.gz` из GitHub Releases (и проверит SHA-256, если доступен `sha256sum`).
3. Остановит старые `S92redirect`/`S91proxy`, если они уже были.
4. Распакует файлы в `/opt`, выставит права (`755` скриптам и бинарникам, `700` каталогу настроек, `600` конфигам).
5. Если `client.json` уже есть — запустит `S91proxy` и `S92redirect` и покажет `proxy status`.
   Если `client.json` ещё нет — установит файлы и подскажет, что положить и какие команды выполнить.

Если GitHub недоступен напрямую с роутера, скачайте `install.sh` и `proxy-keenetic-1.2.0.tar.gz` на ПК, перенесите на роутер (например, через USB-накопитель в `/opt/tmp/`) и запустите:

```sh
sh /opt/tmp/install.sh /opt/tmp/proxy-keenetic-1.2.0.tar.gz
```

Либо укажите установщику прямую ссылку на зеркало архива:

```sh
PROXY_DOWNLOAD_URL='https://зеркало/proxy-keenetic-1.2.0.tar.gz' ./install.sh
```

### Способ 2: вручную из архива

Скачайте `proxy-keenetic-1.2.0.tar.gz` из раздела Releases и распакуйте в `/opt`:

```sh
mkdir -p /opt/sbin /opt/etc/init.d /opt/etc/proxy /opt/etc/ndm/netfilter.d /opt/etc/cron.1min /opt/var/log /opt/var/run
tar -xzf proxy-keenetic-1.2.0.tar.gz -C /opt
chmod 755 /opt/sbin/proxy /opt/sbin/proxy-redirect \
          /opt/etc/init.d/S91proxy /opt/etc/init.d/S92redirect \
          /opt/etc/proxy/firewall.sh /opt/etc/proxy/run-proxy.sh /opt/etc/proxy/run-redirect.sh \
          /opt/etc/ndm/netfilter.d/90-proxy.sh /opt/etc/cron.1min/proxy-watchdog
chmod 700 /opt/etc/proxy
[ -f /opt/etc/proxy/client.json ] && chmod 600 /opt/etc/proxy/client.json
[ -f /opt/etc/proxy/exclude-devices.txt ] || { cp /opt/etc/proxy/exclude-devices.txt.example /opt/etc/proxy/exclude-devices.txt; chmod 600 /opt/etc/proxy/exclude-devices.txt; }
```

### Куда ставятся файлы

| Путь | Назначение | Права |
|---|---|---|
| `/opt/sbin/proxy` | прокси-клиент + веб-панель Kproxy | `755` |
| `/opt/sbin/proxy-redirect` | прозрачный SNI/Host/GeoIP-редиректор | `755` |
| `/opt/etc/init.d/S91proxy` | запуск `proxy` (`start/stop/restart/status`) | `755` |
| `/opt/etc/init.d/S92redirect` | запуск `proxy-redirect` + правила firewall | `755` |
| `/opt/etc/proxy/firewall.sh` | правила iptables (`start/ensure/stop`) | `755` |
| `/opt/etc/proxy/run-proxy.sh`, `run-redirect.sh` | обёртки для логов | `755` |
| `/opt/etc/proxy/client.json` | настройки подключения к прокси-серверу | `600` |
| `/opt/etc/proxy/settings.json` | создаётся `proxy`: переключатель, списки, токен, порт UI | `600` |
| `/opt/etc/proxy/enabled` | флаг запущенного сервиса (создаёт `S91proxy`) | — |
| `/opt/etc/proxy/exclude-devices.txt` | MAC-адреса, идущие напрямую | `600` |
| `/opt/etc/ndm/netfilter.d/90-proxy.sh` | хук NDM: восстановление правил после reload firewall | `755` |
| `/opt/etc/cron.1min/proxy-watchdog` | cron-watchdog (раз в минуту) | `755` |

## Шаг 4. Запуск и проверка

```sh
/opt/etc/init.d/S91proxy start
/opt/etc/init.d/S92redirect start
```

Ожидаемый вывод: `proxy: started`, `proxy-redirect: started`.

```sh
/opt/sbin/proxy status
ps w | grep -E 'proxy|proxy-redirect' | grep -v grep
```

`status` должен показать строку вида:

```
Kproxy (клиент keenetic-home, сервер proxy.example.com:43128)
Прокси включён
Локальный прокси 127.0.0.1:13128, в системе включён.
```

Проверьте правила iptables:

```sh
/opt/sbin/iptables -t nat -S PROXY_NAT
/opt/sbin/iptables -S PROXY_FWD
```

В `PROXY_NAT` должны быть `REDIRECT --to-ports 13200` для tcp dport 80 и 443 и `RETURN` для частных сетей и MAC из исключений; в `PROXY_FWD` — `REJECT` для udp dport 443. В `PREROUTING -i br0 -p tcp` должна прыгать в `PROXY_NAT`, а в `FORWARD -i br0` — в `PROXY_FWD`.

Проверьте, что LAN-устройство (не из исключений) идёт через прокси: откройте с него `https://api.ipify.org` — IP должен совпадать с внешним IP прокси-сервера. На самом роутере `curl https://api.ipify.org` покажет WAN-IP: трафик самого роутера не перехватывается (как и задумано). Для проверки с ПК в той же LAN:

```sh
curl -sS https://api.ipify.org
```

## Шаг 5. Веб-панель Kproxy

Откройте из LAN-браузера:

```
http://192.168.1.1:13129/
```

Для LAN-запроса панель сама перенаправит на `/?t=<токен>` (токен хранится в `/opt/etc/proxy/settings.json`). Если страница отвечает `403`, откройте URL с токеном:

```sh
cat /opt/etc/proxy/settings.json | grep token
# http://192.168.1.1:13129/?t=<токен>
```

> Если LAN-IP роутера не `192.168.1.1`, измените `export PROXY_UI_BIND=...` в `/opt/etc/init.d/S91proxy` и перезапустите `S91proxy`. Если меняете порт локального прокси, помните, что `proxy-redirect` по умолчанию ходит на `127.0.0.1:13128`.

В панели доступно:

- **Статус и переключатель** «Прокси включён» — зелёная точка (link ok), жёлтая (проверка/нет связи), красная (доступ закрыт сервером).
- **Мои сайты напрямую** и **Мои сайты всегда через прокси** — личные списки (по строке на запись).
- **Перезапустить сервис** — применить настройки.
- **Настройки** — failsafe («Если сервер недоступен, временно выключать прокси...»); пункт автозапуска Windows на роутере скрыт.
- **Настройки прокси-сервера** — сервер, порт, тип авторизации (`Сертификат (mTLS)`, `Логин и пароль`, `Без авторизации (адрес и порт)`), протокол HTTP/HTTPS, логин/пароль или PEM-сертификаты (можно загружать из файлов), «Сохранить и перезапустить». После сохранения `proxy` сам перезапускается.
- **Общие списки от администратора** — `bypass`/`force`, приходят с сервера, пока вы их не отредактировали.

Подробно о полях и форматах — в [CONFIG.md](CONFIG.md).

## Шаг 6. Исключения для отдельных устройств (по MAC)

Устройства из списка не перехватываются совсем: ни TCP 80/443 (NAT), ни QUIC UDP 443 (FORWARD).

```sh
cat /opt/etc/proxy/exclude-devices.txt
# добавьте строку с MAC, например:
echo 'aa:bb:cc:dd:ee:ff' >> /opt/etc/proxy/exclude-devices.txt
/opt/etc/proxy/firewall.sh ensure
```

Чтобы старые соединения устройства оборвались, перезапустите приложение на устройстве или перезагрузите его. MAC смотрите в веб-интерфейсе Keenetic («Список клиентов») или в DHCP-арендах.

## Шаг 7. Автозагрузка и устойчивость

Ничего дополнительно настраивать не нужно:

- `/opt/etc/init.d/S91proxy` и `S92redirect` — стандартные init-скрипты Entware; `rc.unslung` запускает их при загрузке.
- `/opt/etc/ndm/netfilter.d/90-proxy.sh` вызывается NDM после перезагрузки firewall и восстанавливает цепочки, если существует `/opt/etc/proxy/enabled`.
- `/opt/etc/cron.1min/proxy-watchdog` запускается `run-parts` из `/opt/etc/crontab` каждую минуту: поднимает упавшие `proxy`/`proxy-redirect` и вызывает `firewall.sh ensure`.

Проверка после перезагрузки роутера:

```sh
ps w | grep -E 'proxy|proxy-redirect' | grep -v grep
/opt/sbin/iptables -t nat -S PROXY_NAT | head
```

Если что-то не поднялось, смотрите логи `/opt/var/log/proxy.log` и `/opt/var/log/proxy-redirect.log`.

## Обновление

Повторите установку:

```sh
sh /opt/tmp/install.sh
```

или скачайте новый архив и распакуйте его в `/opt`, затем:

```sh
/opt/etc/init.d/S92redirect stop
/opt/etc/init.d/S91proxy stop
/opt/etc/init.d/S91proxy start
/opt/etc/init.d/S92redirect start
```

`client.json`, `settings.json`, `exclude-devices.txt` при обновлении не затрагиваются.

При обновлении со старой установки `atsproxy` (репозиторий `atsproxy-keenetic` v1.1.x) установщик автоматически остановит старые службы, перенесёт настройки из `/opt/etc/atsproxy` в `/opt/etc/proxy`, удалит старые бинарники/скрипты/хук/watchdog и старые цепочки iptables `ATS_PROXY_NAT`/`ATS_PROXY_FWD`.

## Удаление

```sh
# удалить программу и автозагрузку, настройки оставить:
sh /opt/tmp/uninstall.sh
# удалить всё, включая /opt/etc/proxy:
sh /opt/tmp/uninstall.sh --purge
```

Скрипт останавливает службы, снимает правила iptables (`firewall.sh stop`), удаляет бинарники, init-скрипты, хук NDM и cron-watchdog. Если `uninstall.sh` недоступен, выполните вручную:

```sh
/opt/etc/init.d/S92redirect stop
/opt/etc/init.d/S91proxy stop
/opt/etc/proxy/firewall.sh stop
rm -f /opt/sbin/proxy /opt/sbin/proxy-redirect \
      /opt/etc/init.d/S91proxy /opt/etc/init.d/S92redirect \
      /opt/etc/ndm/netfilter.d/90-proxy.sh /opt/etc/cron.1min/proxy-watchdog \
      /opt/etc/proxy/firewall.sh /opt/etc/proxy/run-proxy.sh /opt/etc/proxy/run-redirect.sh
# при необходимости: rm -rf /opt/etc/proxy
```

## Диагностика

| Симптом | Причина и действие |
|---|---|
| `proxy: failed to start` | Проверьте `/opt/var/log/proxy.log`. Часто: нет `client.json`, неверный JSON, нет прав `600`/`700`, занят порт. |
| В Kproxy «Нет связи с сервером, сайты открываются напрямую» | `proxy` не прошёл heartbeat к `http://<api>/proxy-api/hb` через upstream. Проверьте `api`, доступность прокси-сервера, логи. Пока связи нет, при включённом failsafe трафик идёт напрямую. |
| «Доступ закрыт» / `link=denied` | Сервер отверг клиент: 407 (нужны логин/пароль) или 403 `ACCESS_DENIED` (mTLS-сертификат не принят/отозван, нет доступа). Проверьте тип авторизации и сертификаты. |
| Ошибка `first record does not look like a TLS handshake` | В настройках выбран HTTPS, а прокси на самом деле HTTP (или наоборот). В панели: «Настройки прокси-сервера» → протокол HTTP для обычного прокси; HTTPS — только если прокси работает по TLS. |
| Сайты не проксируются, хотя `link=ok` | Проверьте, что клиент не в `exclude-devices.txt`, правила `PROXY_NAT`/`PROXY_FWD` на месте, клиент в сети `br0` (LAN-мост). Перезапустите приложение на клиенте. |
| YouTube/браузер долго грузится или идёт напрямую | QUIC (UDP 443) должен быть `REJECT` в `PROXY_FWD`; проверьте, что клиент не исключён по MAC. Для ECH-трафика без SNI используется GeoIP: RU-IP → напрямую, остальные → через прокси. |
| После перезагрузки firewall Keenetic правила пропали | Убедитесь, что `/opt/etc/ndm/netfilter.d/90-proxy.sh` исполняемый и существует `/opt/etc/proxy/enabled`; перезапустите `S92redirect` или выполните `firewall.sh ensure`. |
| Kproxy отвечает 403 | Откройте с токеном: `http://<IP-роутера>:13129/?t=<токен из settings.json>`. Проверьте, что `PROXY_UI_BIND` совпадает с IP, по которому вы обращаетесь. |
| Не работает сайт в списке «напрямую» | Убедитесь, что формат записи верный (`example.com`, `*.ru`, `1.2.3.4`, `10.0.0.0/8`, без `https://` и пробелов), сохраните список и подождите перезапуск сервиса. |
| Устройство всё ещё через прокси после добавления MAC | Новые правила применяются к новым соединениям: перезапустите приложение/устройство. Проверьте `/opt/sbin/iptables -t nat -S PROXY_NAT`. |
