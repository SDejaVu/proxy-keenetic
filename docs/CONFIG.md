# Конфигурация и справочник

## Расположение файлов

По умолчанию `proxy` использует каталог `/opt/etc/proxy` (задаётся переменной `PROXY_DIR`; в `S91proxy` она экспортируется явно). При запуске от root без `PROXY_DIR` программа выбирает `/opt/etc/proxy`, если существует `/opt/etc` (как на Keenetic), иначе `/etc/proxy`; обычный пользователь — `$XDG_CONFIG_HOME/proxy` или `~/.config/proxy`.

| Файл | Кто создаёт | Назначение |
|---|---|---|
| `client.json` | вы / панель сервера | подключение к прокси-серверу (адрес, авторизация, сертификаты) |
| `settings.json` | `proxy` | переключатель, failsafe, списки, токен панели, порт UI |
| `exclude-devices.txt` | вы | MAC-адреса устройств, идущих напрямую |
| `enabled` | `S91proxy start` | флаг работы сервиса; удаляется при `stop` |
| `.lock` | `proxy` | защита от второго экземпляра (`flock`) |

Права: каталог `700`, `client.json` и `settings.json` — `600`.

## `client.json`

Примеры: `deploy/client.json.none.example`, `deploy/client.json.password.example`, `deploy/client.json.cert.example` (после установки лежат в `/opt/etc/proxy/`).

| Поле | Тип | По умолчанию | Описание |
|---|---|---|---|
| `name` | string | `"router"` | имя клиента (показывается в панели и уходит в heartbeat как `pc`) |
| `title` | string | `"Прокси <server>"` | заголовок в CLI/панели |
| `server` | string | — (обязательно) | адрес прокси-сервера без схемы (`proxy.example.com` или IP) |
| `port` | int | — (обязательно) | порт прокси-сервера (1–65535) |
| `api` | string | `"proxy-api.invalid"` | хост (и при необходимости `:порт`) для `GET http://<api>/proxy-api/hb`; используется для heartbeat и общих списков |
| `auth` | string | вывод из полей | `cert` — mTLS; `password` — Basic; `none` — без авторизации. Если пусто: `cert` при заданных `cert`/`key`, иначе `password` |
| `protocol` | string | `https` для `cert`, иначе `http` | транспорт до upstream-прокси: `http` или `https` (TLS) |
| `username` | string | `""` | логин для `auth: "password"` |
| `password` | string | `""` | пароль для `auth: "password"` |
| `ca` | string (PEM) | `""` | CA-сертификат сервера: обязателен для `cert` и для `https` без `insecure` |
| `cert` | string (PEM) | `""` | клиентский сертификат для `cert` |
| `key` | string (PEM) | `""` | приватный ключ клиента для `cert` |
| `insecure` | bool | `false` | не проверять сертификат сервера (только для `https` в режимах `password`/`none`) |
| `local_port` | int | `13128` | начальный порт локального прокси на `127.0.0.1`; если занят, берётся следующий свободный из 20; веб-панель встаёт на `local_port+1` |

### Режимы авторизации

**`cert` (mTLS).** `server`, `port`, `ca`, `cert`, `key`. Протокол всегда TLS (`https`), проверка сервера по указанному CA (цепочка и срок действия; `ServerName` = `server`), клиент предъявляет сертификат и ключ. TLS 1.2+. Логин/пароль игнорируются. Неуспешное TLS-рукопожатие переводит связь в `denied`.

**`password` (Basic).** `server`, `port`, `protocol` (`http`/`https`), `username`, `password`. Для HTTPS обязателен `ca` (или `insecure: true`). В upstream отправляется `Proxy-Authorization: Basic base64(user:pass)`.

**`none` (без авторизации).** Только `server`, `port`, `protocol`. `Proxy-Authorization` не отправляется, клиентский сертификат не используется. Для HTTPS обязателен `ca` или `insecure: true`.

В веб-панели при переключении типа авторизации с «Сертификат (mTLS)» на «Логин и пароль» или «Без авторизации» протокол автоматически становится HTTP; для TLS-прокси выберите HTTPS вручную.

## `settings.json`

Создаётся и обновляется `proxy` автоматически. Пример структуры:

```json
{
  "enabled": true,
  "failsafe": true,
  "personal": ["wink.ru", "*.ru", "10.20.0.0/16"],
  "shared": ["*.ru"],
  "personal_force": ["sberbank.ru"],
  "shared_force": [],
  "shared_edited": false,
  "shared_force_edited": false,
  "token": "<36 hex-символов>",
  "ui_port": 13129
}
```

| Поле | Описание |
|---|---|
| `enabled` | главный переключатель прокси (дублируется тумблером в Kproxy) |
| `failsafe` | `true` — если связи с сервером нет (`link=down`), пускать трафик напрямую; `false` — продолжать использовать прокси-сервер даже при неудачном heartbeat |
| `personal` | личный список «Мои сайты напрямую» |
| `personal_force` | личный список «Мои сайты всегда через прокси» |
| `shared` / `shared_force` | общие списки от администратора (обновляются из heartbeat) |
| `shared_edited` / `shared_force_edited` | `true` после ручного редактирования общего списка в панели — сервер больше не перезаписывает соответствующий `shared`-список |
| `token` | токен доступа к API/панели (генерируется случайно при первом запуске) |
| `ui_port` | фактический порт веб-панели (нужен CLI `status`/`quit`) |
| `ui_bind` | адрес, на котором фактически слушает веб-панель (например, `192.168.1.1`); используется CLI `status`/`quit` для подключения к API |

## Списки доменов и IP

Записи — по одной в строке (в панели — в текстовом поле). Поддерживаются:

- `example.com` — домен и все его поддомены (`www.example.com`, `a.b.example.com`), но не `badexample.com`;
- `*.ru`, `.ru` — вся зона (любой домен, оканчивающийся на `.ru`; сам `ru` — нет);
- `192.168.5.10` — IPv4-адрес;
- `10.20.0.0/16` — IPv4 CIDR;
- `https://example.com/path`, `example.com/path`, `example.com:8080` — схема, путь и порт отбрасываются, берётся хост;
- `# комментарий` — до конца строки; пустые строки пропускаются;
- кириллические домены преобразуются в punycode (IDNA).

Ограничения и особенности:

- до 1000 записей на список; дубликаты убираются;
- приоритет: **«всегда через прокси» важнее «напрямую»** (`force` проверяется первым);
- `localhost`, петлевые и частные сети (`127.0.0.0/8`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `169.254.0.0/16`, `100.64.0.0/10`, `::1/128`, `fc00::/7`, `fe80::/10`) всегда идут напрямую, кроме адресов, явно попавших в `force`-список;
- домены из обоих списков разрешаются в IPv4-адреса при перезапуске/изменении списков и при старте; это позволяет исключениям работать для ECH-соединений, приходящих без SNI (по IP);
- ошибка в строке приводит к отказу сохранения списка с сообщением «Не понял записи: …».

## Как выбирается маршрут

Для каждого запроса к upstream (`host` определён из SNI/Host, либо это IP для ECH/не-TLS):

1. Если `host` — петлевой адрес или `localhost` → напрямую.
2. Если `host` (домен, IP или CIDR, включая IP из разрешённых доменов) есть в любом `force`-списке → через прокси (если прокси включён и не `denied`).
3. Если `host` есть в любом списке «напрямую» (или это частная сеть) → напрямую.
4. Иначе, если прокси выключен (`enabled=false`), связь `denied`, либо `link=down` при `failsafe=true` → напрямую.
5. Иначе → через upstream-прокси.

Для HTTPS-запросов к upstream отправляется `CONNECT host:port HTTP/1.1` (через TLS, если `protocol=https`/`auth=cert`), для обычного HTTP — absolute-form запрос через `http.Transport` с `Proxy`. При ответе upstream `403` с `X-Squid-Error: ACCESS_DENIED` или `407` связь помечается `denied`, и трафик немедленно переключается на прямое соединение до восстановления доступа.

## Heartbeat и общие списки

`proxy` периодически (по умолчанию каждые 60 с; при ошибках — 15 с, при серии ошибок — 10 с) шлёт через upstream-прокси:

```
GET http://<api>/proxy-api/hb?v=1.2.0&on=1&sys=1&pc=<hostname>&os=linux
User-Agent: proxy/1.2.0
```

Ответы:

- `200 OK` с JSON (все поля опциональны):
  ```json
  {"bypass": ["*.ru", "example.com"], "force": ["sberbank.ru"], "interval": 60}
  ```
  `bypass` обновляет `shared`, `force` — `shared_force` (если пользователь не редактировал их вручную). `interval` — желаемый период опроса, 15–600 с. Любой другой ответ HTTP (не 200) тоже считается успешной проверкой связи, но списки не обновляет.
- `407 Proxy Authentication Required` → `denied`, текст «Прокси требует логин и пароль».
- `403` + `X-Squid-Error: ACCESS_DENIED` → `denied`, текст «Доступ закрыт администратором».
- Сетевая ошибка/TLS-ошибка → серия неудач; после первой же при `link=unknown` или после двух подряд связь становится `down`.

Если endpoint `/proxy-api/hb` на вашем сервере отсутствует: укажите в `api` любой доступный через прокси HTTP-хост (сервер вернёт, например, 404 — связь будет считаться `ok`) либо выключите `failsafe` в панели — тогда прокси продолжит работать и при `link=down` (статус в панели будет «Нет связи с сервером»).

## Веб-панель и HTTP API

Панель Kproxy слушает `PROXY_UI_BIND:<ui_port>` (по умолчанию в `S91proxy`: `192.168.1.1`, порт `local_port+1`, то есть `13129`). Доступ к API требует токен: заголовок `X-Token: <token>` или параметр `?t=<token>`. Для LAN-клиента `GET /` с правильным `Host` без токена автоматически перенаправляется на `/?t=<token>`.

| Метод и путь | Тело | Действие |
|---|---|---|
| `GET /` | — | HTML-страница Kproxy (встроена в бинарник) |
| `GET /api/state` | — | статус: `enabled`, `sys_on`, `link` (`ok`/`down`/`denied`/`unknown`), `text`, `error`, `last_ok`, `server`, `name`, `title`, `version`, `listen`, `failsafe`, списки, `shared_edited`, `shared_force_edited` |
| `GET /api/server` | — | текущие параметры сервера (без пароля и приватного ключа; вместо них `has_password`, `has_key`) |
| `POST /api/server` | `{auth, server, port, protocol, username, password, ca, cert, key, insecure}` | проверка и атомарная запись `client.json`, перезапуск сервиса через ~0,4 с |
| `POST /api/toggle` | `{"on": true\|false}` | включить/выключить прокси, перезапуск сервиса |
| `POST /api/personal` | `{"text": "..."}` | сохранить личный список «напрямую» |
| `POST /api/personal-force` | `{"text": "..."}` | сохранить личный список «всегда через прокси» |
| `POST /api/shared` | `{"text": "..."}` | сохранить общий список напрямую и пометить `shared_edited=true` |
| `POST /api/shared-force` | `{"text": "..."}` | сохранить общий force-список и пометить `shared_force_edited=true` |
| `POST /api/options` | `{"failsafe": bool, "autorun": bool}` | изменить failsafe (autorun в Linux-сборке не используется) |
| `POST /api/restart` | `{}` | перезапустить сервис (`syscall.Exec` того же бинарника) |
| `POST /api/quit` | `{}` | завершить работу (используется CLI `quit`) |

Служебные ответы: ошибки валидации возвращаются с HTTP 400 и `{"error": "..."}`. После `POST /api/server`, `/api/toggle`, `/api/personal*`, `/api/shared*` сервис перезапускается, чтобы применить изменения.

## CLI

```
proxy run [--headless]   запуск (в Linux-сборке флаг не обязателен)
proxy status             статус через локальный API (читает settings.json)
proxy quit               остановить сервис
proxy version            версия (1.2.0)
```

`status` требует, чтобы сервис был запущен и в `settings.json` был `ui_port`.

## Переменные окружения

| Переменная | Назначение |
|---|---|
| `PROXY_DIR` | каталог конфигурации (в `S91proxy` — `/opt/etc/proxy`) |
| `PROXY_UI_BIND` | адрес прослушивания веб-панели (по умолчанию в коде `127.0.0.1`, в `S91proxy` — `192.168.1.1`) |
| `GOMEMLIMIT`, `GOGC` | ограничение памяти Go (в init-скриптах `48MiB`/`GC=50` для `proxy`, `32MiB`/`GC=50` для `proxy-redirect`) |
| `REDIRECT_LISTEN` | адрес `proxy-redirect` (по умолчанию `0.0.0.0:13200`) |
| `REDIRECT_UPSTREAM` | адрес локального прокси для `proxy-redirect` (по умолчанию `127.0.0.1:13128`) |
| `REDIRECT_DEBUG=1` | включить отладочный лог решений `proxy-redirect` (в какой upstream/напрямую ушло соединение) |

## Firewall (`firewall.sh`)

Цепочки iptables создаются в таблице `nat` (`PROXY_NAT`) и `filter` (`PROXY_FWD`), порт редиректора — `13200`.

- `PROXY_NAT` (вызывается из `nat PREROUTING -i br0 -p tcp`):
  - `RETURN` для `0.0.0.0/8`, `10.0.0.0/8`, `100.64.0.0/10`, `127.0.0.0/8`, `169.254.0.0/16`, `172.16.0.0/12`, `192.168.0.0/16`, `224.0.0.0/4`, `240.0.0.0/4`;
  - `RETURN` по MAC из `exclude-devices.txt` (`-m mac --mac-source`);
  - `REDIRECT --to-ports 13200` для `-p tcp --dport 443` и `--dport 80`.
- `PROXY_FWD` (вставляется первой в `FORWARD -i br0`):
  - `RETURN` по MAC из `exclude-devices.txt`;
  - `REJECT --reject-with icmp-port-unreachable` для `-p udp --dport 443` (QUIC), чтобы браузеры и приложения перешли на TCP.
- Команды: `firewall.sh start|ensure` — пересобрать и повесить правила (идемпотентно); `stop` — снять правила и удалить цепочки.

## Переменные и файлы, которые стоит знать

- `/opt/var/log/proxy.log`, `/opt/var/log/proxy-redirect.log` — stdout/stderr сервисов.
- `/opt/var/run/proxy.pid`, `/opt/var/run/proxy-redirect.pid` — PID-файлы `start-stop-daemon`.
- `/opt/etc/proxy/proxy.env` в репозиторий и установщик не входит; в рабочей конфигурации он остался от прежней версии клиента и не используется `proxy`/`proxy-redirect`.
