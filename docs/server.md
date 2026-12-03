# Сервер Molo: что уже есть

Статус: скелет на holtdroid как библиотеке, 2026-12-03. Раскладка — [architecture.md](architecture.md) §3, Molo ID и Hub — [achievements.md](achievements.md). Документ описывает код как он есть; расходится с кодом — правится в том же коммите.

## Команды

| Команда | Что делает |
|---|---|
| `molo server` | UI API, прокси к агентам и web-панель на `listen`; устройства — на провайдере `provider.url`. Без `provider.url` — `provider/fake` holtdroid в процессе (4 слота) с предупреждением в логе: устройства пропадают при рестарте |
| `molo dev [--listen addr] [--slots 4]` | То же с `database.type: memory` и `provider/fake` holtdroid в процессе (см. «Устройства»); без `sessionKey` — случайный ключ, входы живут до рестарта |
| `molo provider` | `provider/docker` holtdroid как библиотека на `provider.listen`: контракт Provider по HTTP. Единственный процесс с `docker.sock` |
| `molo identity new` | Новая фраза и её `molo1…`; ничего не сохраняет, печатает строку для `MOLO_IDENTITY` |
| `molo identity show` | Публичный ID сервера: из `MOLO_IDENTITY` или из sqlite |
| `molo owner recover` | Ссылка `/recover#token=…` на час: новый пароль или passkey, все сессии выходят. Только sqlite |
| `molo openapi` | OpenAPI UI API; `make openapi` пишет его в `web/openapi.json` |
| `molo doctor` | Заглушка до публичного `doctor` в holtdroid |

## Конфигурация

Порядок: значения по умолчанию → YAML (`--config`) → переменные `MOLO_*`. В переменных `__` — вложенность, одиночные `_` выбрасываются: `MOLO_DATABASE__TYPE` → `database.type`, `MOLO_SESSION_KEY` → `sessionKey`. `MOLO_HUB_URL` и `MOLO_RELAY_URL` — синонимы `hub.url` и `relay.url`.

| Ключ | По умолчанию | Что это |
|---|---|---|
| `listen` | `:8080` | Адрес HTTP-сервера |
| `publicUrl` | `http://localhost:8080` | Адрес панели: RP ID для passkeys, ссылки setup/recover, флаг `Secure` у cookie |
| `sessionKey` | — | Не меньше 32 байт, литерал или `env:` / `file:`. Обязателен для sqlite: из него выводятся ключ cookie и ключ шифрования фразы Molo ID |
| `sessionTtl` | `720h` | Срок сессии |
| `database.type` | `memory` | `memory` или `sqlite` |
| `database.path` | `/var/lib/molo/molo.db` | Файл sqlite |
| `identity` (`MOLO_IDENTITY`) | — | Фраза или ссылка `env:` / `file:` / `openbao:` |
| `integrations` (`MOLO_INTEGRATIONS`) | `on` | `off` — ни одного запроса к Hub, relay и проверке обновлений, `MOLO_IDENTITY` игнорируется |
| `hub.url` | `https://hub.molo.example.dev` | Molo Hub: пакеты счётчиков, состояние, каталог, цены для Support |
| `relay.url` | `https://relay.molo.example.dev` | Пока не используется |
| `secrets.openbao.address`, `.token`, `.kubernetes.{mount,role,tokenPath}` | — | OpenBao (или Vault) KV v2 для ссылок `openbao:mount/path#field`; без `address` такие ссылки — ошибка |
| `provider.url` | — | Провайдер для `molo server`, например `http://provider:8081` |
| `provider.listen` | `:8081` | Адрес `molo provider` |
| `devices.android` | `16` | Версия Android новых устройств. Если провайдер её не предлагает (`Capabilities.versions`), устройство получает его самую новую и в логе предупреждение; выбранная версия записывается в спеку устройства |
| `devices.screen` | — | Экран новых устройств из `Capabilities.screens`; пусто — первый у провайдера |
| `provider.docker.*` | `provider/docker` holtdroid | Его `Config`, ключи без учёта регистра: `slots` (2), `network`, `host`, `image` (`SessionImage` — образ `holtdroid-session` того же коммита, что в `go.mod`), `stateFile`, `redroid`, `resources`, `vpn`… Неизвестный ключ — ошибка |

Ссылки (`sessionKey`, `identity`, секреты `provider.docker.vpn`) разрешает публичный пакет `secrets` holtdroid; литерал без схемы — само значение, пустой секрет — ошибка.

## Владелец (`internal/owner`)

- Пока владельца нет, сервер при каждом старте пишет в лог новую ссылку `/setup#token=…` (24 часа, старые перестают работать). Токены хранятся как SHA-256.
- Вход: пароль (argon2id, 12–256 символов) или passkey (discoverable, go-webauthn). Ссылка setup/recover годится и для пароля, и для первого passkey.
- Сессия — HS256 JWT в cookie `molo_session` (HttpOnly, SameSite=Lax, Secure при https) с `epoch` владельца; recovery повышает `epoch`, и все старые cookie перестают действовать. Состояние церемонии passkey — подписанная cookie `molo_webauthn` на 5 минут.
- «Недавний вход» — не старше 5 минут: нужен для показа и замены фразы Molo ID, смены пароля, добавления и удаления passkey. Повторный вход тем же `login` или passkey его обновляет.
- Rate limit на setup, login и завершение passkey: 5 попыток подряд, потом одна в 12 секунд на IP (`x/time/rate`). IP — из соединения; доверия к `X-Forwarded-For` пока нет.
- Нельзя удалить последний способ входа (единственный passkey без пароля).

## Molo ID (`moloid`, `internal/identity`)

- `moloid`: BIP39 (встроенный английский словарь, SHA-256 `2f5eed53…dbda`), seed по BIP39 с пустой passphrase, `HKDF-SHA256(seed, salt "molo", info "molo-id/ed25519/v1")` → Ed25519, ID — bech32m с HRP `molo` (63 символа). Тесты — официальные векторы BIP39 и BIP-350 плюс зафиксированные ID.
- Режимы: `stored` — sqlite, фраза генерируется при первом старте и хранится AES-256-GCM ключом `HKDF(sessionKey, "molo-identity-at-rest")`; `env` — `MOLO_IDENTITY`, фразу не показать и не заменить, можно только влить другой ID в текущий; `none` — memory без `MOLO_IDENTITY`; `off` — `MOLO_INTEGRATIONS=off`.
- Слияние в Hub пока заглушка (`identity.StubHub` пишет в лог); переключение ID работает.
- `hubapi`: типы протокола Hub v1 (пакет, ответ, `State`, `Catalog`, `SupportInfo`), список ключей счётчиков, `Batch.Validate`, подпись `Sign`/`SignMerge` и проверка `Verify`/`VerifyMerge` (окно ±10 минут).

## Счётчики, Hub и карточки поддержки

- `internal/counters`: суточные UTC-корзины в таблицах `counter_days` и `online_days` (миграция `00002`). `Add(key, n)` — приращение счётчика из `hubapi.Counters`, `Gauge(key, v)` — максимум за день из `hubapi.Gauges`, `Online()` — отметка «сервер работал сегодня». Пока Achievements выключены или `MOLO_INTEGRATIONS=off`, ничего не пишется. С `memory` корзины живут до рестарта.
- Сейчас считаются: `devices.created`, `devices.deleted`, `devices.wakeups` (пробуждение остановленного или упавшего on-demand), `devices.online_minutes` (при `sleep`, от начала текущего Run), максимумы `devices.count` и `uptime.longest_device_days` (при создании, удалении, старте, после reconcile и раз в час) и онлайн-день (старт и раз в час). Остальные ключи появятся вместе со своими функциями.
- `internal/hub`: раз в сутки в момент окна 00:30–06:30 UTC, постоянный для `instance` (`NextDaily`), и досрочно при открытии Achievements, не чаще раза в 10 минут. Пакет уходит, если в нём есть приращения или дни раньше сегодняшнего; после ответа `200`/`422` отправленные приращения вычитаются из корзин, максимумы и онлайн прошлых дней удаляются, сегодняшние остаются до конца дня. Ошибка — бэкофф 1, 2, 4… минуты до 6 часов, `429` — `retryAfter`; `401` с `serverTime` дальше 10 минут — повтор с поправкой часов только для `Molo-Sent-At`. После пакета сервер берёт `state` и, если версия выросла, каталог; оба лежат в `settings` как кэш, страница открывается и без Hub. Последний пакет хранится байт в байт. Цены и ссылки Support (`GET /v1/support`) кэшируются на 10 минут. Без Molo ID, при выключенных Achievements или `MOLO_INTEGRATIONS=off` клиент не делает ни одного запроса. `hub/hubtest` — фейковый Hub для тестов.
- `internal/reminders`: правила карточки поддержки ([monetization.md](monetization.md) §4) в одной чистой функции `Decide` — зеркало `decideReminder` из `web/src/lib/support-card.ts`; общие табличные случаи лежат в `web/src/lib/support-card.cases.json` и прогоняются и Go-, и bun-тестами. Сервер знает интеграции, Achievements, «Don't show again», поддержку из кэша `state` (подписка или разовая за 12 месяцев), 14 дней после первого старта, snooze, интервал 30 → 60 → 120 → 180 дней и вехи; роль, страницу, стрим и форму проверяет панель. Вехи: открытые достижения из ответа Hub (варианты 1–8, 10), «месяц вместе» (9) и смена версии сервера (12). Память карточек — в `settings`, вехи — в `reminder_milestones`.

## UI API `/api/v1`

OpenAPI — `/api/openapi.json` (и `.yaml`), документация — `/api/docs`. «Владелец» — нужна cookie `molo_session`, иначе 401; «недавний» — вход не старше 5 минут, иначе 403.

| Метод и путь | Доступ | Что делает |
|---|---|---|
| `GET /api/v1/server` | все | Имя, версия, тип базы, `integrations` |
| `GET /api/v1/auth` | все | `setupRequired`, `passwordSet`, `passkeys`, `signedIn` |
| `POST /api/v1/auth/setup` | токен ссылки | Пароль по ссылке setup или recover, вход |
| `POST /api/v1/auth/login` | все | Вход паролем |
| `POST /api/v1/auth/logout` | все | Выход |
| `POST /api/v1/auth/passkey/login/begin`, `…/finish` | все | Вход passkey |
| `POST /api/v1/auth/passkey/register/begin`, `…/finish` | токен ссылки или недавний | Добавить passkey |
| `PUT /api/v1/auth/password` | недавний | Задать или сменить пароль |
| `DELETE /api/v1/auth/passkeys/{id}` | недавний | Удалить passkey |
| `GET /api/v1/me` | владелец | Время входа, срок сессии, пароль, список passkeys |
| `GET /api/v1/identity` | владелец | Режим, ID, замок |
| `POST /api/v1/identity/reveal` | недавний | Фраза (только `stored`); в лог — только факт |
| `POST /api/v1/identity/use` | недавний | `{phrase, merge}`: перейти на ID другого сервера, со слиянием или без |
| `POST /api/v1/identity/generate` | владелец | Новая фраза для `MOLO_IDENTITY`, сервер её не хранит |
| `GET /api/v1/integrations` | владелец | Состояние интеграций |
| `PUT /api/v1/integrations` | владелец | `{achievements}`; 403 при `MOLO_INTEGRATIONS=off` |
| `GET /api/v1/devices`, `POST /api/v1/devices` | владелец | Список; создать `{name, mode: always-on \| on-demand}` (always-on сразу запускается; не запустился — устройство удаляется, 409 при нехватке слотов) |
| `GET /api/v1/devices/{id}`, `DELETE /api/v1/devices/{id}` | владелец | Устройство; удалить вместе с данными |
| `POST /api/v1/devices/{id}/wake`, `…/sleep` | владелец | Запустить (ответ обычно `starting`), остановить с сохранением данных |
| `GET /api/v1/mcp/tokens`, `POST /api/v1/mcp/tokens` | владелец | Токены MCP; создать `{name, preset: assistant \| viewer}` → `{token, secret}`, секрет только в этом ответе |
| `DELETE /api/v1/mcp/tokens/{id}` | владелец | Отозвать токен |
| `GET /api/v1/devices/{id}/agent-control`, `POST …` | владелец | Состояние агентов на устройстве; `{action: pause \| resume \| stop}` → `{state: running \| paused \| stopped}` |
| `GET /api/v1/devices/{id}/activity` | владелец | SSE `activity`: что MCP-агенты и владелец делали на устройстве; `?since=<id>` или `Last-Event-ID` |
| `POST /mcp` | токен MCP | MCP-сервер, см. «MCP» |
| `/d/{id}/agent/…` | владелец | Прокси к агенту текущего Run (HTTP, SSE, WebSocket) по allowlist, см. «Прокси к агенту»; не запущено — 409 |
| `GET /api/v1/achievements` | владелец | Каталог, разблокировки, прогресс и сводка; `state`: `on`, `paused`, `off`, `needs-persistence`. При `on` досрочно синхронизируется с Hub (не чаще раза в 10 минут) |
| `POST /api/v1/achievements/sync` | владелец | То же явно: отправить накопленное сейчас |
| `GET /api/v1/achievements/last-batch` | владелец | Последний отправленный пакет как есть и время отправки |
| `GET /api/v1/support` | владелец | `full`: цены из Hub, статус поддержки, `link` с Molo ID во фрагменте; `abstract` с `reason` (`integrations-off`, `achievements-paused`, `no-identity`, `hub-unreachable`) — без ID и цен |
| `GET /api/v1/reminders` | владелец | Входы карточки для панели; в `milestones` — веха карточки, если правила сервера её разрешают, иначе пусто и `blocked` с причиной |
| `POST /api/v1/reminders/actions` | владелец | `{action: shown \| primary \| not-now \| close \| snooze \| never, variant}`; `snooze` — «Remind me in 3 months», `never` — «Don't show again» |

## Устройства (`internal/devices`, `internal/provider`)

`devices.Client` ходит в расширение Devices контракта Provider holtdroid (`/v1/devices`, `contract.ProviderClient`). **Источник истины — провайдер**: у сервера нет своего списка устройств, каждый запрос UI API идёт к провайдеру, поэтому всё работает и с `database.type: memory`.

- id устройства — 12 hex-символов (подходит под `^[a-z0-9][a-z0-9-]{0,62}$` контракта); владелец в спеке — `owner`. Устройства других владельцев на том же провайдере сервер не видит (404).
- Создание — `PUT /v1/devices/{id}` со спекой `{name, owner: "owner", mode, android, screen}`; always-on сразу получает `POST …/start`. Провайдер без `Capabilities.devices` — 501.
- wake — `POST /v1/devices/{id}/start`, sleep — `…/stop` (данные `/data` остаются), удаление — `DELETE /v1/devices/{id}` вместе с данными.
- Ответ UI API: `{id, name, mode, state, reason?, android?, screenId?, agentPath, createdAt, startedAt?}`. `state` — `stopped|starting|running|stopping|failed` из `contract.RunState` текущего Run; `startedAt` — начало Run; `mode` `scheduled` чужих клиентов показывается как `on-demand`; `agentPath` — `/d/{id}/agent`.
- Нет места у провайдера — 409; провайдер недоступен — 500.
- **Reconcile.** `App.Run` при старте сервера просит провайдера запустить все always-on устройства в состоянии `stopped` (после ребута хоста контейнеров нет, а тома с данными остались); on-demand остаются остановленными. Пока провайдер не отвечает, попытка повторяется с бэкоффом от 1 секунды до минуты; устройство, которое не запустилось (нет слота), пишется в лог и остаётся остановленным. Решает сервер, а не провайдер: провайдер с `docker.sock` хранит `mode`, но действует только по `start`/`stop` (граница безопасности [plan.md](plan.md) §4). Eco и idle-режимы пока не делают ничего.

`molo dev` поднимает `provider/fake` holtdroid на `127.0.0.1:<случайный порт>` (API провайдера с расширением Devices и `/agents/{id}/` фейковых агентов, которые отдают записанный экран по протоколу scrcpy) и ходит в него тем же HTTP-клиентом, что и `molo server`. Фейк предлагает Android 15–13, так что `devices.android: 16` по умолчанию превращается в 15 с предупреждением.

`molo provider` — `provider/docker` holtdroid: `NewClient(host)` + `New` + `contract.RegisterProvider`. `docker.sock` есть только у этого процесса; сервер ходит в него по HTTP внутри сети `devices` (граница безопасности из [plan.md](plan.md) §4). Данные устройства — том `holtdroid-device-{id}`, спеки после `PUT` — в `stateFile`.

## Прокси к агенту (`internal/proxy`)

`/d/{id}/agent/…` — публичный `agentproxy` holtdroid к `run.agentUrl` устройства: префикс срезается, HTTP, SSE и WebSocket проходят как есть. Агентский URL берётся у провайдера на каждый запрос (`GET /v1/devices/{id}`).

- Доступ — cookie владельца (иначе 401); заголовок `Origin`, если есть, должен совпадать с origin `publicUrl` (иначе 403, защита WebSocket от чужих страниц). Cookie, `Authorization` и `X-Holtdroid-User` к агенту не уходят.
- Allowlist (`proxy.Panel`), остальное — 403:

| Метод | Путь агента | Зачем |
|---|---|---|
| `GET` (WebSocket) | `/display/scrcpy`, `/display/audio` | Видео и управление scrcpy, звук |
| `GET` | `/v1/health`, `/v1/status`, `/v1/state`, `/v1/screen` | Готовность, состояние, экран вкл/заблокирован (SSE) |
| `GET` | `/v1/device`, `/v1/device/screenshot`, `/v1/device/insets` | Состояние устройства, скриншот, вырезы |
| `POST` | `/v1/device/input`, `/v1/device/actions/{action}` | Ввод, кнопки и действия |
| `GET`, `POST` | `/v1/clipboard`; `GET` `/v1/clipboard/events` | Буфер обмена |

- Закрыто пока: app data, ADB (`/adb`, `/v1/adb/run`), Frida-скрипты, DevTools, WebDriver, установка APK, `PATCH /v1/device`, `/v1/device/act`, `/v1/device/ui`, туннели.
- Устройство не запущено — 409, нет такого — 404, провайдер или агент недоступен — 502.

## MCP (`internal/mcp`, `internal/tokens`, `internal/activity`)

Что реализовано и чем отличается от проекта — [mcp.md](mcp.md) «Что уже сделано». Новых ключей конфигурации нет.

- `POST /mcp` — Streamable HTTP, stateless, ответы JSON; `Authorization: Bearer mo_…`, иначе 401 с `WWW-Authenticate: Bearer`. Инструменты: `molo_help`, `molo_look` (пресеты `assistant` и `viewer`), `molo_do` (только `assistant`). Подключение: `claude mcp add --transport http molo https://molo.example.dev/mcp --header "Authorization: Bearer $MOLO_TOKEN"`.
- Токены — таблица `mcp_tokens` (миграция `00003`): id, имя, пресет, SHA-256 секрета, подсказка `mo_abcd…wxyz`, время создания и последнего использования (пишется не чаще раза в минуту). С `database.type: memory` токены пропадают при рестарте.
- Сервер говорит с агентом устройства сам, по `run.agentUrl` провайдера и Go-клиенту `contract.AgentClient`: `/v1/device/ui`, `/v1/device/input`, `/v1/device/actions/{action}`, `/v1/device/screenshot`, `/v1/device`, `/v1/app/open`, `/v1/status` и `/v1/adb/run` (только фиксированная команда `monkey` для шага `launch`). Allowlist `/d/{id}/agent` к этим вызовам не относится: он ограничивает браузер.
- Спящее устройство будится вызовом `molo_do` или `molo_look ui|screen|state` (до 45 с); пробуждение on-demand считается в `devices.wakeups`.
- Лента активности и флаг паузы живут в памяти процесса (кольцо на 500 событий на устройство): рестарт сервера стирает ленту и снимает паузу и стоп. Для одного сервера это допустимо; второй реплики у Molo нет.
- Лимиты на токен и audit-строка `mcp.tool` в логе — [mcp.md](mcp.md).

## Web-панель

`web/embed.go` встраивает `web/dist` (`go:embed all:dist`); `web/dist/.keep` лежит в git (и копируется из `web/public` при сборке), так что `go build` работает и без собранной панели — тогда `/` отвечает 404 «not built». `make build` сначала собирает панель. Раздача (`server.UIHandler`): файлы как есть, `assets/*` (имена с хешем) — `Cache-Control: public, max-age=31536000, immutable`, остальное — `no-cache`; любой другой путь — `index.html` для клиентских маршрутов, кроме `/api/…` (404).

## Деплой (`deploy/compose.yaml`, `images/Dockerfile`)

- Образ: distroless `static-debian12:nonroot` по digest, пользователь 65532, один бинарь `molo` с панелью; `linux/amd64` и `linux/arm64` (CI собирает оба). `make image` — локально.
- Compose: `server` (порт `MOLO_PORT`, по умолчанию 8080; sqlite в томе `server-data`; `MOLO_SESSION_KEY` из secret-файла `session_key`) и `provider` (`docker.sock`, `group_add: DOCKER_GID` — группа сокета на хосте, `stat -c %g /var/run/docker.sock`; состояние в томе `provider-data`; только сеть `molo-devices`, куда же provider сажает контейнеры устройств). `MOLO_DEVICES__ANDROID`, `MOLO_IDENTITY` и `MOLO_INTEGRATIONS` — закомментированные примеры.

```sh
cd deploy
openssl rand -hex 32 > session_key
DOCKER_GID=$(stat -c %g /var/run/docker.sock) docker compose up -d
docker compose logs server | grep "setup link"
```

## Разработка вместе с holtdroid

`go.mod` пинит holtdroid псевдоверсией коммита (`go get github.com/holtdroid/holtdroid@<коммит>`), `provider.SessionImage` — образ сессии того же коммита (тест сверяет их). Чтобы править holtdroid и molo одновременно, рядом с `~/Developer/molo` нужен `~/Developer/holtdroid`:

```sh
make work     # go work init . ../holtdroid; go.work и go.work.sum в .gitignore, не коммитятся
```

Когда изменение в holtdroid закоммичено и запушено — `go get github.com/holtdroid/holtdroid@<коммит>` здесь и новый `SessionImage`. CI (`.github/workflows/ci.yml`) гоняет `make check` с `GOWORK=off` и собирает образ для двух архитектур.

## Ещё не сделано

- Снапшоты устройств (провайдеры holtdroid пока отвечают 501), eco/idle и расписания, кэш устройств в sqlite.
- Экран в панели поверх прокси, маршруты агента для нативных клиентов, `molo doctor`.
- MCP за пределами MVP: `molo_skill`, подтверждения, список запрета, веб/CDP, capabilities кроме `screen` и `input`, журнал активности в sqlite, stdio-мост.
- Слияние ID в Hub (`POST /v1/merges`), удаление и экспорт данных в Hub, relay, проверка обновлений; счётчики уведомлений, экрана, MCP, навыков и снапшотов — вместе с этими функциями.
- Litestream, autocert, pairing, публикация образа.
