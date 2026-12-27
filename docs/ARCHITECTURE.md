# Архитектура и внутреннее устройство

## Общая схема

```
                      Keenetic Viva (KN-1913, KeeneticOS, Entware)
 ┌──────────────────────────────────────────────────────────────────────────────┐
 │  LAN (br0)                                                                   │
 │   │ TCP 80/443                                                               │
 │   ▼                                                                          │
 │  iptables nat PREROUTING ──► цепочка ATS_PROXY_NAT                           │
 │     ├─ частные/зарезервированные сети → RETURN                              │
 │     ├─ MAC из exclude-devices.txt → RETURN                                  │
 │     └─ tcp dport 80/443 → REDIRECT :13200                                   │
 │                                      │                                       │
 │                                      ▼                                       │
 │                              atsredirect (0.0.0.0:13200)                    │
 │                                 │ SO_ORIGINAL_DST (IP, порт)                │
 │                                 │ sniff TLS ClientHello (SNI) / HTTP Host   │
 │                                 ├─ SNI/Host есть ─────────────┐             │
 │                                 ├─ нет SNI: IP из ru.zone → напрямую        │
 │                                 └─ нет SNI: не-RU IP → host=IP ─┤             │
 │                                                                 ▼            │
 │                                                   CONNECT host:port          │
 │                                                                 │            │
 │                                                                 ▼            │
 │                                            atsproxy (127.0.0.1:13128)       │
 │                                              │ useProxy(host)?              │
 │                                              ├─ нет → напрямую TCP          │
 │                                              └─ да → upstream-прокси        │
 │                                                     (HTTP/HTTPS, mTLS/пароль)│
 │                                                                              │
 │  iptables filter FORWARD ──► ATS_PROXY_FWD                                   │
 │     ├─ MAC из exclude-devices.txt → RETURN                                  │
 │     └─ udp dport 443 → REJECT (QUIC)                                        │
 │                                                                              │
 │  atsproxy web UI / API: 127.0.0.1:<local_port+1> (13129), bind ATSPROXY_UI_BIND │
 └──────────────────────────────────────────────────────────────────────────────┘
```

- Перехватываются только **TCP 80 и 443**, приходящие из LAN-моста `br0`. Остальные порты, UDP (кроме QUIC), трафик самого роутера, гостевая сеть и т.п. не затрагиваются.
- Переменные `local_port` по умолчанию 13128; `atsredirect` ходит на `ATS_UPSTREAM=127.0.0.1:13128`. Веб-панель встаёт на следующий свободный порт (`13129`).
- IPv6 не перехватывается: правила `iptables` IPv4, `atsredirect` слушает IPv4.

## Компоненты

### `atsproxy` (`atsproxy/main.go`, `ui.html`, иконки)

Один статически собранный Go-бинарник (без cgo), внутри:

- **HTTP-прокси** на `127.0.0.1:<local_port>`:
  - обрабатывает `CONNECT host:port` (HTTPS и любые TCP-туннели через локальный прокси) и обычные HTTP-запросы в absolute-form;
  - для каждого запроса вызывает `useProxy(host)`: локальные/петлевые адреса — напрямую; `force`-списки — через прокси; `direct`-списки и частные сети — напрямую; при выключенном прокси, `denied` или (`down` и `failsafe`) — напрямую; иначе — через upstream;
  - **upstream-соединение**: TCP до `server:port`, при необходимости TLS (`auth=cert` всегда TLS; `password`/`none` — если `protocol=https`); для `cert` — клиентский сертификат/ключ и проверка цепочки сервера по CA; для `password` — `Proxy-Authorization: Basic ...`;
  - при `CONNECT` к upstream отправляет `CONNECT host:port HTTP/1.1`, читает ответ и пробрасывает байты в обе стороны; при обычном HTTP — `http.Transport` с `Proxy` на upstream;
  - при ответе upstream `403` с `X-Squid-Error: ACCESS_DENIED` или `407` вызывает `kick()` и переводит связь в `denied`.
- **Матчер списков** (`Matcher`, `Router`):
  - разбирает строки в `domain` (точный домен + поддомены), `suffix` (`*.zone`), `ip`, `cidr`; комментарии `#`, URL/порт/путь отбрасываются; IDN → punycode;
  - асинхронно резолвит домены из списков в IPv4 (таймаут 1,5 с на домен, параллельно) и запоминает результат; при запросе к IP (ECH без SNI) проверяет сначала `force.resolved`, затем `direct.resolved`, затем частные сети/`nets`;
  - `Router.Direct(host)`: `localhost`/loopback → true; `force.listed(host)` → false; иначе `direct.Direct(host)`.
- **Монитор (heartbeat)**:
  - раз в 60 с (или `interval` от сервера 15–600 с; при ошибках 15 с, при серии ошибок 10 с) шлёт `GET http://<api>/proxy-api/hb?...` через upstream;
  - классифицирует результат: `ok`, `down`, `denied`; обновляет `shared`/`shared_force` из ответа, если они не редактировались вручную;
  - `apply()` вычисляет `sys_on` = `enabled && link != denied && link != unknown && !(failsafe && link == down)`; при изменении `sys_on` сервис реагирует (например, спит/просыпается);
  - при сетевой ошибке транспорта `noteNetErr` будит монитор вне очереди.
- **Хранилище настроек** (`Store`): `settings.json` с атомарной записью (`.tmp` + `rename`), мьютекс; `client.json` читается при старте и при сохранении из UI (атомарная запись, права `0600`).
- **Веб-панель / API**:
  - `UI` слушает `ATSPROXY_UI_BIND` (по умолчанию `127.0.0.1`, в `S91atsproxy` — `192.168.1.1`), порт `local_port+1`;
  - проверка токена (`X-Token` или `?t=`) за постоянное время (`subtle.ConstantTimeCompare`); проверка `Host`; для LAN-запроса `GET /` без токена — `302` на `/?t=<token>`;
  - CSP `default-src 'self'`; `X-Frame-Options: DENY`; `Cache-Control: no-store`;
  - встроенные через `go:embed` `ui.html`, `favicon.svg`, `favicon.ico`, PNG-иконки и `apple-touch-icon.png`;
  - после сохранения настроек/переключателей выполняет `syscall.Exec` того же бинарника с теми же аргументами (перезапуск «на месте» через ~0,4 с), чтобы применить настройки;
  - `UI.OnQuit` аккуратно закрывает серверы и завершает процесс по `/api/quit`.
- **CLI**: `run [--headless]` (в Linux-сборке флаг игнорируется), `status` (через локальный API), `quit`, `version`, иначе — справка.
- **Защита от дублирования**: `flock` на `/opt/etc/atsproxy/.lock` (неблокирующий); второй экземпляр пишет «Программа уже запущена.» и выходит.

Версия исходников — `1.1.1`.

### `atsredirect` (`atsredirect/main.go`, `ru.zone`)

Статический Go-бинарник (linux/mipsle) без cgo:

1. Слушает `ATS_LISTEN` (по умолчанию `0.0.0.0:13200`), на каждое соединение — горутина.
2. `SO_ORIGINAL_DST` (`unix.SYS_GETSOCKOPT`, `SOL_IP`, опция 80) возвращает исходный IP и порт назначения до `REDIRECT`.
3. Читает первые байты (до 16 КБ, таймаут 6 с) и определяет:
   - TLS: первый байт `0x16`, длина записи, разбирает `ClientHello` и ищет SNI (расширение 0), нормализует хост;
   - HTTP: методы `GET/POST/...`, ищет заголовок `Host:` до `\r\n\r\n`;
   - иначе — хост не определён.
4. Если хост найден (`SNI`/`Host`) — `CONNECT host:port` в локальный `atsproxy` (`ATS_UPSTREAM`), затем отправляет уже прочитанные байты и пробрасывает поток (half-close, таймаут 30 с после закрытия одной стороны). Если локальный `atsproxy` недоступен/вернул не 200 — fallback напрямую по исходному IP.
5. Если хоста нет (ECH, не-TLS, нестандартный протокол):
   - проверяет исходный IP по встроенному `ru.zone` (агрегированные IPv4-сети РФ): если RU → напрямую;
   - иначе подставляет `host = IP` и идёт через `atsproxy` (`CONNECT ip:port`); `atsproxy` при этом применяет списки, в том числе найденные по разрешённым доменам IP, и частные сети.
6. `ru.zone` встроен через `//go:embed`; загрузка — парсинг CIDR, сортировка и слияние соседних диапазонов; поиск бинарный (`sort.Search`).
7. Отладка: `ATS_DEBUG=1` печатает решения (`direct ...`, `proxy ...`, `fallback direct`). Лог пишется в `/opt/var/log/atsredirect.log` через `run-atsredirect.sh`.

### Firewall (`deploy/firewall.sh`)

- Цепочка `ATS_PROXY_NAT` в таблице `nat`:
  - `RETURN` для частных/служебных диапазонов;
  - `RETURN` для каждого MAC из `exclude-devices.txt`;
  - `REDIRECT --to-ports 13200` для TCP 443 и 80;
  - прыжок из `PREROUTING -i br0 -p tcp` (создаётся один раз, проверка `-C`).
- Цепочка `ATS_PROXY_FWD` в таблице `filter`:
  - `RETURN` для MAC из `exclude-devices.txt`;
  - `REJECT --reject-with icmp-port-unreachable` для UDP 443;
  - вставка первой в `FORWARD -i br0` (снимает устаревшее правило «QUIC напрямую», если оно было).
- `ensure`/`start` идемпотентно пересобирают цепочки; `stop` удаляет прыжки, чистит и удаляет цепочки.

### Автозагрузка и живучесть

- `S91atsproxy` — `start` проверяет `client.json`, запускает `/opt/etc/atsproxy/run-atsproxy.sh` через `/opt/sbin/start-stop-daemon -S -b -m -p ...`, ждёт `pidof atsproxy`, создаёт `/opt/etc/atsproxy/enabled`; `stop` удаляет флаг и убивает процесс; `status` смотрит `pidof`.
- `S92atsredirect` — стартует только при наличии `enabled`; поднимает `atsredirect` и вызывает `firewall.sh start`; `stop` вызывает `firewall.sh stop` и останавливает процесс.
- `/opt/etc/ndm/netfilter.d/90-atsproxy.sh` — Keenetic NDM вызывает скрипты из этого каталога при перезагрузке netfilter; при наличии `enabled` выполняет `firewall.sh ensure`.
- `/opt/etc/cron.1min/atsproxy-watchdog` — вызывается `run-parts /opt/etc/cron.1min` из `/opt/etc/crontab`: если `enabled` есть, поднимает упавшие `atsproxy`/`atsredirect` через S91/S92 и обновляет правила `firewall.sh ensure`.
- `run-atsproxy.sh` / `run-atsredirect.sh` — `exec /opt/sbin/... >> /opt/var/log/...log 2>&1`.

## Память и производительность

- Оба бинарника — статические Go-бинарники; в `S91atsproxy`/`S92atsredirect` заданы `GOMEMLIMIT=48MiB`/`32MiB` и `GOGC=50`, чтобы аккуратно жить на роутере с небольшим объёмом RAM.
- `atsredirect` держит только буфер до 16 КБ на соединение для сниффинга и затем проксирует поток через `io.Copy`; `atsproxy` использует `http.Transport` с пулом до 32 idle-соединений.
- `ru.zone` — около 8,7 тыс. CIDR (≈136 КБ), после слияния — компактный массив диапазонов.

## Ограничения и краевые случаи

- **IPv6** не перехватывается (только `iptables` IPv4). Если у клиентов есть IPv6-маршрут, трафик по нему пойдёт напрямую; отключайте IPv6 на клиентах/в LAN или добавляйте отдельные `ip6tables`-правила и IPv6-листенер.
- **Только TCP 80/443** (и QUIC-блокировка). Другие порты прокси не используют.
- **QUIC/UDP 443** принудительно отклоняется для неисключённых MAC; это ожидаемо и заставляет браузеры перейти на TCP. Исключённые MAC не теряют QUIC.
- **DNS** не туннелируется: домен определяется по SNI или `Host`; для ECH используется GeoIP и IP-адреса, полученные резолвом доменов из списков на роутере. При смене IP у домена из списка «напрямую» сопоставление по IP для ECH может отставать до перезапуска/обновления списков.
- **Нестандартные порты** (включая WSS на других портах) не перехватываются: iptables перенаправляет только TCP 80/443. `atsredirect` слушает `0.0.0.0:13200` и рассчитан на соединения, перенаправленные из iptables (использует `SO_ORIGINAL_DST`); не пробрасывайте порты `13129` и `13200` в WAN.
- **TLS-ошибка сервера** в режиме `cert` (или `https` с проверкой CA) переводит связь в `denied`: трафик идёт напрямую, пока сертификат/соединение не станут валидными.
- **Перезапуск через `syscall.Exec`** сохраняет PID и аргументы; если бинарник в это время заменён (обновление), новый процесс запустится уже из нового файла.
