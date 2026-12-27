# proxy / Kproxy для Keenetic

Прокси-клиент и прозрачный перехватчик трафика для роутеров **Keenetic** с Entware: локальный HTTP/HTTPS-прокси `proxy`, редиректор `proxy-redirect` с анализом SNI/Host и веб-панель управления **Kproxy**.

Проект собран и проверен на **Keenetic Viva (KN-1913)**, KeeneticOS 5.1.10, Entware (`mipsel_24kc`, `linux/mipsle`, softfloat).

> Это клиентская часть. Для работы нужен **совместимый прокси-сервер**: HTTP/HTTPS-прокси с методом `CONNECT`, при необходимости с mTLS или Basic-авторизацией, и (опционально) HTTP-endpoint `/proxy-api/hb` для heartbeat и общих списков. Конфигурация `client.json` выдаётся панелью сервера либо создаётся вручную по шаблону.

## Состав

| Компонент | Назначение |
|---|---|
| `proxy` (`/opt/sbin/proxy`) | Локальный прокси на `127.0.0.1:13128` и веб-панель Kproxy на `:13129`. Ходит вверх через HTTP/HTTPS-прокси (mTLS / логин-пароль / без авторизации), ведёт списки «напрямую» и «всегда через прокси», проверяет связь с сервером (heartbeat), поддерживает failsafe. |
| `proxy-redirect` (`/opt/sbin/proxy-redirect`) | Прозрачный TCP-редиректор на `0.0.0.0:13200`. Забирает соединения из iptables (`REDIRECT`), определяет домен по TLS SNI или HTTP `Host`, для ECH/без SNI решает по GeoIP (встроенный список российских сетей) и передаёт соединение в `proxy` через `CONNECT`. |
| `firewall.sh` | Правила iptables: перехват TCP 80/443 из LAN-моста `br0` в `proxy-redirect`, блокировка QUIC (UDP 443) для перевода браузеров на TCP, исключения по MAC-адресам. |
| `S91proxy`, `S92redirect` | Init-скрипты Entware (`/opt/etc/init.d/`) с автозапуском через `rc.unslung`. |
| `90-proxy.sh` | Хук NDM (`/opt/etc/ndm/netfilter.d/`) — восстанавливает правила после перезагрузки firewall Keenetic. |
| `proxy-watchdog` | Cron-сторож (`/opt/etc/cron.1min/`) — поднимает упавшие процессы и проверяет правила раз в минуту. |

## Как работает

```
LAN-клиенты (br0)
   │  TCP 80/443
   ▼
iptables nat PREROUTING (PROXY_NAT)
   ├─ частные/локальные сети → RETURN (напрямую)
   ├─ MAC из exclude-devices.txt → RETURN (напрямую)
   └─ REDIRECT :13200 → proxy-redirect
                         ├─ есть SNI (TLS) или Host (HTTP) → CONNECT host:port в proxy
                         └─ нет SNI (ECH) / не-TLS:
                              ├─ IP из ru.zone (RU) → напрямую
                              └─ зарубежный IP → CONNECT ip:port в proxy
proxy (127.0.0.1:13128)
   ├─ localhost и частные сети — всегда напрямую
   ├─ «Всегда через прокси» (force) — через прокси даже из списков «напрямую»
   ├─ «Напрямую» (direct) — напрямую (домены разрешаются в IP и для ECH-соединений)
   └─ остальное — в upstream-прокси (CONNECT / absolute HTTP), если прокси включён и связь ok
UDP 443 (QUIC) из br0 → REJECT (кроме исключённых MAC), чтобы браузеры перешли на TCP
```

Подробнее: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Возможности

- **Три режима авторизации на прокси-сервере**:
  1. `cert` — mTLS: клиентский сертификат + приватный ключ, проверка сервера по CA, TLS 1.2+;
  2. `password` — логин/пароль (HTTP Basic `Proxy-Authorization`), протокол HTTP или HTTPS;
  3. `none` — без авторизации, только адрес и порт, HTTP или HTTPS.
- **Прозрачное проксирование** для всех устройств в LAN без настройки браузеров и приложений: перехватываются только TCP 80/443; остальные порты, UDP (кроме QUIC) и трафик самого роутера идут напрямую.
- **Обход по SNI/Host**: домены из списков «напрямую» открываются без прокси, из списков «всегда через прокси» — принудительно через прокси.
- **Поддержка ECH и соединений без SNI**: GeoIP-фолбэк по встроенному списку российских сетей (`ru.zone`); домены из списков разрешаются в IP, поэтому исключения продолжают работать и при ECH.
- **Исключения по MAC**: устройства из `exclude-devices.txt` полностью выводятся из проксирования (и из блокировки QUIC).
- **Веб-панель Kproxy**: состояние связи, переключатель прокси, личные и общие списки, настройка прокси-сервера (с загрузкой PEM из файлов), failsafe, перезапуск сервиса. Тёмная/светлая тема, встроенные иконки.
- **Heartbeat и общие списки от администратора**: `bypass`/`force` с сервера, интервал опроса; локальное редактирование общих списков отключает их автообновление.
- **Failsafe**: при недоступности сервера временно пускать трафик напрямую (включается/выключается в панели).
- **Автозапуск и живучесть**: `rc.unslung`, хук NDM после перезагрузки firewall, cron-watchdog, `enabled`-флаг.
- **Малый размер**: статически собранные Go-бинарники без cgo (≈8,8 МБ `proxy` и ≈4,7 МБ `proxy-redirect` для mipsle).

## Быстрый старт на Keenetic

Подробная пошаговая инструкция — в [docs/INSTALL.md](docs/INSTALL.md). Кратко, на роутере от `root` (Entware уже установлен):

```sh
# 1. Зависимости Entware
opkg update && opkg install iptables curl ca-certificates

# 2. Скачать установщик и запустить
mkdir -p /opt/tmp && cd /opt/tmp
curl -fsSL -O https://raw.githubusercontent.com/SDeJaVu/proxy-keenetic/main/install.sh
chmod +x install.sh
./install.sh
```

Установщик скачает релизный архив `proxy-keenetic-1.2.0.tar.gz` со страницы [Releases](../../releases), проверит (если возможно) SHA-256, разложит файлы в `/opt` и создаст нужные каталоги. **Конфигурация `client.json` не входит в архив** — положите её до запуска:

```sh
mkdir -p /opt/etc/proxy && chmod 700 /opt/etc/proxy
# Вариант 1: готовый client.json из панели вашего прокси-сервера.
# Вариант 2: по шаблону (для режима без авторизации):
cp /opt/etc/proxy/client.json.none.example /opt/etc/proxy/client.json
# отредактируйте server/port/api и при необходимости другие поля:
vi /opt/etc/proxy/client.json
chmod 600 /opt/etc/proxy/client.json

# 3. Запуск (install.sh запускает службы сам, если client.json уже есть)
/opt/etc/init.d/S91proxy start
/opt/etc/init.d/S92redirect start

# 4. Проверка
/opt/sbin/proxy status
```

Веб-панель Kproxy: `http://192.168.1.1:13129/` из LAN (по умолчанию слушает `192.168.1.1`; если LAN-IP роутера другой — поправьте `PROXY_UI_BIND` в `/opt/etc/init.d/S91proxy`).

## Конфигурация

Файлы лежат в `/opt/etc/proxy/` (каталог `700`, файлы `600`):

- `client.json` — адрес прокси-сервера, тип авторизации, сертификаты/пароль, `api` для heartbeat, `local_port`. Поля и примеры: [docs/CONFIG.md](docs/CONFIG.md).
- `settings.json` — создаётся `proxy`: переключатель `enabled`, `failsafe`, личные/общие списки, токен веб-панели, порт UI.
- `exclude-devices.txt` — MAC-адреса устройств, которые всегда идут напрямую (образец: `deploy/exclude-devices.txt.example`).

Форматы записей в списках: `example.com` (включая поддомены), `*.ru` (вся зона), `192.168.5.10`, `10.20.0.0/16`; комментарии после `#`; до 1000 строк на список. «Всегда через прокси» имеет приоритет над «напрямую».

Шаблоны конфигурации: `deploy/client.json.none.example`, `deploy/client.json.password.example`, `deploy/client.json.cert.example`.

## Исключения устройств

```sh
echo 'aa:bb:cc:dd:ee:ff' >> /opt/etc/proxy/exclude-devices.txt
/opt/etc/proxy/firewall.sh ensure
```

Правила `PROXY_NAT` и `PROXY_FWD` пересобираются: для указанных MAC стоит `RETURN` до правил `REDIRECT` и `REJECT`. Чтобы старые соединения устройства закрылись, перезапустите приложение на устройстве или перезагрузите его.

## Управление службами

```sh
/opt/etc/init.d/S91proxy start|stop|restart|status
/opt/etc/init.d/S92redirect start|stop|restart|status
/opt/etc/proxy/firewall.sh start|ensure|stop
/opt/sbin/proxy status|quit|version
```

Логи: `/opt/var/log/proxy.log`, `/opt/var/log/proxy-redirect.log`. PID: `/opt/var/run/proxy.pid`, `/opt/var/run/proxy-redirect.pid`.

- `S91proxy start` создаёт флаг `/opt/etc/proxy/enabled`; `stop` удаляет его.
- `S92redirect` работает только при наличии `enabled`, запускает `proxy-redirect` и вызывает `firewall.sh start`.
- Остановка `S92redirect` снимает правила iptables (`firewall.sh stop`).

## Сборка из исходников

Требования: Go 1.24+ (проверено на Go 1.27), Python 3 с Pillow и numpy — только для пересоздания иконок.

```sh
# Linux/macOS/WSL/Git Bash
sh scripts/build.sh 1.2.0
```

```powershell
# Windows PowerShell
powershell -ExecutionPolicy Bypass -File scripts\build.ps1
```

Скрипты собирают оба бинарника под `GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0` с `-trimpath -ldflags "-s -w"`, пакуют `dist/proxy-keenetic-1.2.0.tar.gz` и `dist/SHA256SUMS`. Ручная сборка:

```sh
cd proxy
CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -trimpath -ldflags "-s -w" -o ../dist/proxy-mipsle .
cd ../proxy-redirect
CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -trimpath -ldflags "-s -w" -o ../dist/proxy-redirect-mipsle .
```

Для другой архитектуры (arm64, mipsel и т.п.) замените `GOARCH`/`GOMIPS`; init-скрипты и firewall от архитектуры не зависят. `proxy-redirect` использует Linux-специфичный `SO_ORIGINAL_DST` (`golang.org/x/sys/unix`).

## Обновление и удаление

- Обновление: повторно запустите `install.sh` (или распакуйте новый архив в `/opt` и перезапустите `S91proxy`/`S92redirect`). `client.json`, `settings.json` и `exclude-devices.txt` сохраняются. При обновлении со старой установки `atsproxy` (репозиторий v1.1.x) установщик сам остановит старые службы, перенесёт настройки из `/opt/etc/atsproxy` в `/opt/etc/proxy` и удалит старые файлы и правила `ATS_PROXY_NAT`/`ATS_PROXY_FWD`.
- Удаление: `sh uninstall.sh` — снимает правила, останавливает и удаляет программу и автозагрузку, настройки оставляет. `sh uninstall.sh --purge` — удаляет и `/opt/etc/proxy`.

## Ограничения и безопасность

- Перехватывается только **IPv4 TCP 80/443** через `br0`. IPv6-трафик, другие порты и UDP (кроме QUIC) идут напрямую. Если в сети используется IPv6, учитывайте это или отключите IPv6 для клиентов.
- DNS-запросы не проксируются: домен определяется по SNI/HTTP Host; для ECH используется GeoIP и разрешение доменов из списков в IP.
- `client.json` содержит приватный ключ и/или пароль, `settings.json` — токен панели. Не публикуйте эти файлы, держите права `600`, не открывайте порты `13129` и `13200` в WAN.
- Веб-панель работает по HTTP в LAN и авторизует запросы токеном из `settings.json`; ссылка с токеном автоматически подставляется только для LAN-запросов на `http://<LAN-IP>:13129/`.
- Используйте только свой прокси-сервер и свои сертификаты.

## Лицензия и данные

- Код: MIT, см. [LICENSE](LICENSE).
- `proxy-redirect/ru.zone` — агрегированный список IPv4-сетей России с [ipdeny.com](https://www.ipdeny.com/ipblocks/data/aggregated/ru-aggregated.zone) (обновляется скриптом `proxy-redirect/update_ru_zone.py`).
- Зависимости Go: `golang.org/x/net/idna`, `golang.org/x/text`, `golang.org/x/sys/unix`.

## Проверено на

- Keenetic Viva **KN-1913**, KeeneticOS 5.1.10, Entware `busybox 1.37.0-4`, `iptables 1.4.21-4`, `curl 8.12.1-2`, `ca-certificates 20250419-2`.
- Контрольные суммы собранных из этого репозитория бинарников совпадают с установленными на роутере: `proxy` 1.2.0 и `proxy-redirect` (сборка 27 декабря 2026 г.).
