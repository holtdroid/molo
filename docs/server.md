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
| `molo vars rekey --old-key <ссылка>` | Перешифровать переменные и секреты после смены `sessionKey`: `--old-key` — ссылка `env:` / `file:` на прежний ключ (литерал не принимается, чтобы ключ не попал в историю shell), новый берётся из конфигурации. Только sqlite |
| `molo openapi` | OpenAPI UI API; `make openapi` пишет его в `web/openapi.json` |
| `molo owner setup-link` | Новая ссылка `/setup#token=…` на 24 часа, пока владельца нет (прежние перестают работать); если владелец есть — ошибка. Только sqlite; её печатает `scripts/install.sh` |
| `molo doctor [--json] [--slots N]` | Preflight хоста для устройств (см. «Doctor»); код выхода 1, если есть FAIL |
| `molo health URL` | Код выхода 0, если URL ответил меньше 400 (редиректы не следуются), за 5 с; healthcheck контейнеров в distroless-образе без curl |
| `molo script-host` | Внутренняя и скрытая: один запуск скрипта студии, JSON-строки на stdin/stdout; её запускает сервер (см. «Студия и скрипты») |

## Конфигурация

Порядок: значения по умолчанию → YAML (`--config`) → переменные `MOLO_*`. В переменных `__` — вложенность, одиночные `_` выбрасываются: `MOLO_DATABASE__TYPE` → `database.type`, `MOLO_SESSION_KEY` → `sessionKey`. `MOLO_HUB_URL` и `MOLO_RELAY_URL` — синонимы `hub.url` и `relay.url`.

| Ключ | По умолчанию | Что это |
|---|---|---|
| `listen` | `:8080` | Адрес HTTP-сервера; с autocert на нём только HTTP-01 и редирект на `publicUrl` |
| `publicUrl` | `http://localhost:8080` | Адрес панели: RP ID для passkeys, ссылки setup/recover, флаг `Secure` у cookie. С autocert — `https://<один из tls.autocert.domains>` |
| `tls.listen` | `:8443` | Адрес HTTPS при autocert; должен отличаться от `listen` |
| `tls.autocert.domains` (`MOLO_TLS__AUTOCERT__DOMAINS`) | — | Домены для сертификатов Let's Encrypt, в env через запятую; непустой список включает встроенный HTTPS. Только имена: без схемы, порта и `*` |
| `tls.autocert.email` | — | Контакт для писем Let's Encrypt, необязателен |
| `tls.autocert.cacheDir` | `/var/lib/molo/autocert` | Ключ аккаунта ACME и сертификаты (в томе с данными) |
| `tls.autocert.directoryUrl` | — | Другой ACME-каталог (например, staging Let's Encrypt), только https; пусто — production Let's Encrypt |
| `trustedProxies` (`MOLO_TRUSTED_PROXIES`) | — | CIDR или адреса обратных прокси, в env через запятую: только от них сервер верит `X-Forwarded-For` |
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
| `apps.maxUploadMb` (`MOLO_APPS__MAX_UPLOAD_MB`) | `1024` | Самая большая сборка, которую принимает `POST /api/v1/devices/{id}/apps`, в MiB |
| `apps.uploadDir` | `uploads/` рядом с `database.path` (sqlite), `$TMPDIR/molo-uploads-<pid>` (memory) | Где сборка лежит, пока ставится. На старте сервер удаляет оттуда оставшиеся `upload-*.apk` |
| `devices.idleTimeout` | `15m` | Сколько on-demand устройство может простаивать, прежде чем сервер его усыпит: от `1m` до `24h`, `0` — никогда. У каждого устройства может быть своё значение (`PATCH /api/v1/devices/{id}`), см. «Сон без дела» |
| `provider.docker.*` | `provider/docker` holtdroid | Его `Config`, ключи без учёта регистра: `slots` (2), `network`, `host`, `image` (`SessionImage` — образ `holtdroid-session` того же коммита, что в `go.mod`), `stateFile`, `redroid`, `resources`, `vpn`… Неизвестный ключ — ошибка |

Ссылки (`sessionKey`, `identity`, секреты `provider.docker.vpn`) разрешает публичный пакет `secrets` holtdroid; литерал без схемы — само значение, пустой секрет — ошибка.

## Владелец (`internal/owner`)

- Пока владельца нет, сервер при каждом старте пишет в лог новую ссылку `/setup#token=…` (24 часа, старые перестают работать). Токены хранятся как SHA-256.
- Вход: пароль (argon2id, 12–256 символов) или passkey (discoverable, go-webauthn). Ссылка setup/recover годится и для пароля, и для первого passkey.
- Сессия — HS256 JWT в cookie `molo_session` (HttpOnly, SameSite=Lax, Secure при https) с `epoch` владельца; recovery, смена пароля и удаление passkey повышают `epoch`, и все старые cookie перестают действовать (текущая сессия получает новую cookie в том же ответе). Выход только стирает cookie у себя: сам JWT действует до `sessionTtl`. Состояние церемонии passkey — подписанная cookie `molo_webauthn` на 5 минут.
- «Недавний вход» — не старше 5 минут: нужен для показа и замены фразы Molo ID, смены пароля, добавления и удаления passkey. Повторный вход тем же `login` или passkey его обновляет.
- Каждый ответ несёт `Content-Security-Policy: frame-ancestors 'none'; base-uri 'self'; object-src 'none'`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, при https-`publicUrl` ещё `Strict-Transport-Security`: панель с экраном устройства нельзя встроить в чужую страницу.
- Изменяющие запросы (не GET/HEAD/OPTIONS) с чужого origin отклоняются с 403 (`http.CrossOriginProtection`: `Sec-Fetch-Site`, иначе `Origin` против `Host` и origin `publicUrl`), в том числе с соседних поддоменов, от которых SameSite=Lax не защищает. Запросы без этих заголовков (curl, CLI) проходят; `/mcp` исключён, там Bearer-токен, а не cookie.
- Rate limit на setup, login и завершение passkey: 5 попыток подряд, потом одна в 12 секунд на IPv4-адрес или IPv6-сеть /64 (`x/time/rate`; клиенту обычно выдают целую /64, и смена адреса внутри неё лимит не обходит). IP — из соединения, а если оно пришло с адреса из `trustedProxies` — самый правый адрес `X-Forwarded-For`, который сам не из `trustedProxies` (левые записи клиент может подделать). Без `trustedProxies` заголовок игнорируется, и за обратным прокси лимит общий на всех. Сработавший лимит пишет в лог `sign-in throttled` с этим адресом.
- Нельзя удалить последний способ входа (единственный passkey без пароля).
- Пароль хешируется не больше чем в двух argon2id одновременно (`owner.MaxHashing`, по 64 MiB каждый): вход с многих адресов сразу не съест память маленького VPS, остальные попытки ждут очереди.
- Recovery и смена пароля **не** отзывают токены MCP: сервер пишет время замены в `settings` (`owner.credentials_reset_at`), и пока есть токены старше него, `GET /api/v1/me` отдаёт `tokensReview`, а панель в Settings → MCP access показывает «Review your MCP tokens» с «Revoke all» (`POST /api/v1/mcp/tokens/revoke-all`, недавний вход) и «Keep them» (`DELETE /api/v1/mcp/tokens/review`). Любое из двух снимает пометку.

## Molo ID (`moloid`, `internal/identity`)

- `moloid`: BIP39 (встроенный английский словарь, SHA-256 `2f5eed53…dbda`), seed по BIP39 с пустой passphrase, `HKDF-SHA256(seed, salt "molo", info "molo-id/ed25519/v1")` → Ed25519, ID — bech32m с HRP `molo` (63 символа). Тесты — официальные векторы BIP39 и BIP-350 плюс зафиксированные ID.
- Режимы: `stored` — sqlite, фраза генерируется при первом старте и хранится AES-256-GCM ключом `HKDF(sessionKey, "molo-identity-at-rest")`; `env` — `MOLO_IDENTITY`, фразу не показать и не заменить, можно только влить другой ID в текущий; `none` — memory без `MOLO_IDENTITY`; `off` — `MOLO_INTEGRATIONS=off`.
- Слияние в Hub пока заглушка (`identity.StubHub` пишет в лог); переключение ID работает.
- `hubapi`: типы протокола Hub v1 (пакет, ответ, `State`, `Catalog`, `SupportInfo`), список ключей счётчиков, `Batch.Validate`, подпись `Sign`/`SignMerge` и проверка `Verify`/`VerifyMerge` (окно ±10 минут).

## Счётчики, Hub и карточки поддержки

- `internal/counters`: суточные UTC-корзины в таблицах `counter_days` и `online_days` (миграция `00002`). `Add(key, n)` — приращение счётчика из `hubapi.Counters`, `Gauge(key, v)` — максимум за день из `hubapi.Gauges`, `Online()` — отметка «сервер работал сегодня». Пока Achievements выключены или `MOLO_INTEGRATIONS=off`, ничего не пишется. С `memory` корзины живут до рестарта.
- Сейчас считаются: `devices.created`, `devices.deleted`, `devices.wakeups` (пробуждение остановленного или упавшего on-demand, один раз на Run), `devices.online_minutes` (целые минуты текущего Run раз в час и при `sleep`, сне без дела и удалении; сервер помнит в памяти, до какой минуты Run уже посчитан, после рестарта считает с момента своего старта, так что минуты не удваиваются, а теряется не больше часа), `snapshots.created` и `snapshots.restored` (успешные create и restore), максимумы `devices.count` и `uptime.longest_device_days` (при создании, удалении, старте, после reconcile и раз в час) и онлайн-день (старт и раз в час). Остальные ключи появятся вместе со своими функциями.
- `internal/hub`: раз в сутки в момент окна 00:30–06:30 UTC, постоянный для `instance` (`NextDaily`), и досрочно при открытии Achievements, не чаще раза в 10 минут. Пакет уходит, если в нём есть приращения или дни раньше сегодняшнего; после ответа `200`/`422` отправленные приращения вычитаются из корзин, максимумы и онлайн прошлых дней удаляются, сегодняшние остаются до конца дня. Ошибка — бэкофф 1, 2, 4… минуты до 6 часов, `429` — `retryAfter`; `401` с `serverTime` дальше 10 минут — повтор с поправкой часов только для `Molo-Sent-At`. После пакета сервер берёт `state` и, если версия выросла, каталог; оба лежат в `settings` как кэш, страница открывается и без Hub. Последний пакет хранится байт в байт. Цены и ссылки Support (`GET /v1/support`) кэшируются на 10 минут. Без Molo ID, при выключенных Achievements или `MOLO_INTEGRATIONS=off` клиент не делает ни одного запроса. `hub/hubtest` — фейковый Hub для тестов.
- `internal/reminders`: правила карточки поддержки ([monetization.md](monetization.md) §4) в одной чистой функции `Decide` — зеркало `decideReminder` из `web/src/lib/support-card.ts`; общие табличные случаи лежат в `web/src/lib/support-card.cases.json` и прогоняются и Go-, и bun-тестами. Сервер знает интеграции, Achievements, «Don't show again», поддержку из кэша `state` (подписка или разовая за 12 месяцев), 14 дней после первого старта, snooze, интервал 30 → 60 → 120 → 180 дней и вехи; роль, страницу, стрим и форму проверяет панель. Вехи: открытые достижения из ответа Hub (варианты 1–8, 10), «месяц вместе» (9) и смена версии сервера (12). Память карточек — в `settings`, вехи — в `reminder_milestones`.

## UI API `/api/v1`

OpenAPI — `/api/openapi.json` (и `.yaml`), документация — `/api/docs`. «Владелец» — нужна cookie `molo_session`, иначе 401; «недавний» — вход не старше 5 минут, иначе 403.

| Метод и путь | Доступ | Что делает |
|---|---|---|
| `GET /api/v1/server` | все | Имя, версия, тип базы, `integrations` |
| `GET /api/v1/settings` | владелец | Версия, тип базы, `publicUrl`, `mcpUrl`; `devices` — слоты провайдера (`used`/`total`, занятые — `busy`), версии системы для нового устройства (`versions`, новейшая первой) и `defaultVersion`. Провайдер не отвечает — `devices` нет, `devicesError: unreachable`; без расширения Devices — `unsupported` |
| `GET /api/v1/auth` | все | `setupRequired`, `passwordSet`, `passkeys`, `signedIn` |
| `POST /api/v1/auth/setup` | токен ссылки | Пароль по ссылке setup или recover, вход |
| `POST /api/v1/auth/login` | все | Вход паролем |
| `POST /api/v1/auth/logout` | все | Выход |
| `POST /api/v1/auth/passkey/login/begin`, `…/finish` | все | Вход passkey |
| `POST /api/v1/auth/passkey/register/begin`, `…/finish` | токен ссылки или недавний | Добавить passkey |
| `PUT /api/v1/auth/password` | недавний | Задать или сменить пароль; остальные сессии выходят |
| `DELETE /api/v1/auth/passkeys/{id}` | недавний | Удалить passkey; остальные сессии выходят |
| `GET /api/v1/me` | владелец | Время входа, срок сессии, пароль, список passkeys; `tokensReview` — время recovery или смены пароля, если остались токены MCP старше него |
| `GET /api/v1/identity` | владелец | Режим, ID, замок |
| `POST /api/v1/identity/reveal` | недавний | Фраза (только `stored`); в лог — только факт |
| `POST /api/v1/identity/use` | недавний | `{phrase, merge}`: перейти на ID другого сервера, со слиянием или без |
| `POST /api/v1/identity/generate` | владелец | Новая фраза для `MOLO_IDENTITY`, сервер её не хранит |
| `GET /api/v1/integrations` | владелец | Состояние интеграций |
| `PUT /api/v1/integrations` | владелец | `{achievements}`; 403 при `MOLO_INTEGRATIONS=off` |
| `GET /api/v1/devices`, `POST /api/v1/devices` | владелец | Список; создать `{name, mode: always-on \| on-demand, android?}` (`android` — одна из `versions` из `/api/v1/settings`, иначе 422; без него — версия по умолчанию; always-on сразу запускается; не запустился — устройство удаляется, 409 при нехватке слотов) |
| `GET /api/v1/devices/{id}`, `DELETE /api/v1/devices/{id}` | владелец | Устройство; удалить вместе с данными |
| `PATCH /api/v1/devices/{id}` | владелец | `{name?, idleTimeout?}`, хотя бы одно. `name` — переименовать: остальная спека у провайдера не меняется (`PUT /v1/devices/{id}` с той же спекой и новым именем). `idleTimeout` — секунды простоя до сна у on-demand устройства: `0` (никогда) или 60–86400, у always-on — 422 |
| `POST /api/v1/devices/{id}/wake`, `…/sleep` | владелец | Запустить (ответ обычно `starting`), остановить с сохранением данных. Sleep always-on устройства — намерение владельца: reconcile его не будит, пока не будет wake |
| `GET /api/v1/mcp/tokens` | владелец | Токены MCP |
| `POST /api/v1/mcp/tokens` | недавний | Создать `{name, preset: assistant \| viewer}` → `{token, secret}`, секрет только в этом ответе. Токен переживает выход, смену пароля и recovery, поэтому старой cookie его не выпустить |
| `DELETE /api/v1/mcp/tokens/{id}` | владелец | Отозвать токен |
| `POST /api/v1/mcp/tokens/revoke-all` | недавний | Отозвать все токены → `{revoked}`; снимает `tokensReview` |
| `DELETE /api/v1/mcp/tokens/review` | владелец | Оставить токены после recovery или смены пароля: снять `tokensReview` |
| `GET /api/v1/devices/{id}/snapshots` | владелец | Снапшоты устройства, старые первыми: `[{id, label?, size?, createdAt}]` (`size` в байтах — если провайдер его знает; Docker не знает), см. «Снапшоты» |
| `POST /api/v1/devices/{id}/snapshots` | владелец | `{label?, sleep?}` (тело необязательно, `label` до 64 символов) → 201 снапшот. Копирует данные спящего устройства; запрос ждёт конца копии (минуты). Работающее (`state` не `stopped`) — 409, если нет `sleep: true`; с ним сервер сначала усыпляет устройство, и оно остаётся спать |
| `POST /api/v1/devices/{id}/snapshots/{snapshot}/restore` | недавний | `{sleep?}` → устройство. Заменяет данные устройства данными снапшота; 409 и `sleep` — как у создания; неизвестный снапшот — 404 |
| `DELETE /api/v1/devices/{id}/snapshots/{snapshot}` | недавний | Удалить снапшот; удаление устройства удаляет и его снапшоты |
| `GET /api/v1/devices/{id}/apps` | владелец | Приложения, которые поставил владелец (без системных): `[{package, versionCode?}]`; будит спящее устройство, см. «Приложения» |
| `POST /api/v1/devices/{id}/apps` | владелец | Поставить сборку: тело запроса — APK (`application/vnd.android.package-archive` или `application/octet-stream`) или первый файл multipart-формы; больше `apps.maxUploadMb` — 413, не APK — 422, отказ устройства — 422 с причиной (`Failure [INSTALL_FAILED_…]`), на это устройство уже идёт установка — 409. Ответ 201 `{package, label?, versionName?, versionCode?, icon?}` (`icon` — PNG в base64). Ставит поверх той же сборки с сохранением данных |
| `POST /api/v1/devices/{id}/apps/{package}/launch`, `…/stop` | владелец | Запустить (launcher activity через `monkey`), принудительно остановить (`am force-stop`) |
| `DELETE /api/v1/devices/{id}/apps/{package}` | владелец | Удалить приложение с его данными (`pm uninstall`) |
| `GET /api/v1/devices/{id}/agent-control`, `POST …` | владелец | Lease и очередь устройства; `{action: pause \| resume \| stop \| takeover \| release}` → `{state: running \| paused \| stopped, lease: {holder?, active, since?, expiresAt?, atomic?, queue, paused, stopped}}` (раздел «Очередь устройства») |
| `GET /api/v1/devices/{id}/activity` | владелец | SSE `activity`: что MCP-агенты, скрипты, владелец и сервер (сон без дела) делали на устройстве, плюс события `lease`; `?since=<id>` или `Last-Event-ID` |
| `GET /api/v1/variables` | владелец | Переменные и секреты: `[{name, kind: var \| secret, script?, value?, updatedAt, unreadable?}]`; `value` — только у `var`, значение секрета не отдаётся никогда. См. «Переменные и секреты» |
| `PUT /api/v1/variables/{name}` | владелец; недавний для секретов | `{kind, value, script?}` → переменная. Создать или заменить; секрет, превращение секрета в `var` и `var` в секрет — только с недавним входом (403). Имя `^[A-Z][A-Z0-9_]{0,63}$`, slug скрипта `^[a-z0-9][a-z0-9-]{0,63}$`, значение до 32 КБ, секрет не короче 4 символов, иначе 422 |
| `DELETE /api/v1/variables/{name}?script=` | владелец; недавний для секретов | Удалить; без `script` — из области сервера; нет такой — 404 |
| `GET /api/v1/tasks?status=` | владелец | Задачи агентов, новые изменения первыми; без `status` — `open` и `paused`, `all` — все. См. «Задачи» |
| `POST /api/v1/tasks` | владелец | `{title, goal?}` → 201 задача (автор `owner`) |
| `GET /api/v1/tasks/{id}` | владелец | `{task, notes, cleared, observations, runs}`: заметки, очищенные за 7 дней, наблюдения без текста (новые первыми), последние 5 запусков каждого связанного скрипта (`reason`, `error`, `result` замаскированы) |
| `PATCH /api/v1/tasks/{id}`, `DELETE …` | владелец | `{title?, goal?, status?: open \| paused \| done}`; удалить вместе с заметками и наблюдениями |
| `POST /api/v1/tasks/{id}/notes` | владелец | `{text, pinned?}` → 201 заметка от `owner` |
| `PATCH /api/v1/tasks/{id}/notes/{note}`, `DELETE …` | владелец | `{text?, pinned?}`: правка, закрепление, возврат очищенной; `DELETE` очищает (мягко, 7 дней) |
| `GET /api/v1/tasks/{id}/observations/{observation}`, `DELETE …` | владелец | Наблюдение с текстом; удалить |
| `GET /api/v1/tasks/{id}/observations/{observation}/image` | владелец | Сохранённый скриншот (`image/jpeg` или `image/png`, `nosniff`, `Cross-Origin-Resource-Policy: same-origin`), нет — 404 |
| `GET /api/v1/tasks/{id}/compare?a=&b=` | владелец | Diff двух наблюдений (id или метка — самое новое с ней) |
| `POST /mcp` | токен MCP | MCP-сервер, см. «MCP» |
| `/d/{id}/agent/…` | владелец | Прокси к агенту текущего Run (HTTP, SSE, WebSocket) по allowlist, см. «Прокси к агенту»; не запущено — 409 |
| `GET /api/v1/achievements` | владелец | Каталог, разблокировки, прогресс и сводка; `state`: `on`, `paused`, `off`, `needs-persistence`. При `on` досрочно синхронизируется с Hub (не чаще раза в 10 минут) |
| `POST /api/v1/achievements/sync` | владелец | То же явно: отправить накопленное сейчас |
| `GET /api/v1/achievements/last-batch` | владелец | Последний отправленный пакет как есть и время отправки |
| `GET /api/v1/support` | владелец | `full`: цены из Hub, статус поддержки, `link` с Molo ID во фрагменте; `abstract` с `reason` (`integrations-off`, `achievements-paused`, `no-identity`, `hub-unreachable`) — без ID и цен |
| `GET /api/v1/reminders` | владелец | Входы карточки для панели; в `milestones` — веха карточки, если правила сервера её разрешают, иначе пусто и `blocked` с причиной |
| `POST /api/v1/reminders/actions` | владелец | `{action: shown \| primary \| not-now \| close \| snooze \| never, variant}`; `snooze` — «Remind me in 3 months», `never` — «Don't show again» |

## Устройства (`internal/devices`, `internal/provider`)

`devices.Client` ходит в расширение Devices контракта Provider holtdroid (`/v1/devices`, `contract.ProviderClient`). **Источник истины — провайдер**: у сервера нет своего списка устройств, каждый запрос UI API идёт к провайдеру, поэтому всё работает и с `database.type: memory`. Сам сервер хранит только намерение владельца (какие always-on устройства спят, см. «Reconcile», и таймауты простоя on-demand, см. «Сон без дела»), в памяти — время последнего использования устройств и на 2 секунды — URL агента для прокси.

- id устройства — 12 hex-символов (подходит под `^[a-z0-9][a-z0-9-]{0,62}$` контракта); владелец в спеке — `owner`. Устройства других владельцев на том же провайдере сервер не видит (404).
- Создание — `PUT /v1/devices/{id}` со спекой `{name, owner: "owner", mode, android, screen}`; always-on сразу получает `POST …/start`. Провайдер без `Capabilities.devices` — 501. `android` — версия из запроса, если провайдер её предлагает (`Capabilities.versions`), иначе `devices.android` конфигурации или новейшая у провайдера.
- Слоты для панели — `GET /v1/capacity` провайдера: всего — число слотов, занято — слоты в `busy`.
- wake — `POST /v1/devices/{id}/start`, sleep — `…/stop` (данные `/data` остаются), удаление — `DELETE /v1/devices/{id}` вместе с данными.
- Ответ UI API: `{id, name, mode, state, reason?, android?, screenId?, agentPath, createdAt, startedAt?, asleep?, idleTimeout?, retry?, busy?, snapshots}`. `asleep` — always-on, усыплённое владельцем; `idleTimeout` — только у on-demand: действующий таймаут простоя в секундах (свой или `devices.idleTimeout`), `0` — не засыпает само; `retry: {attempts, reason, nextAttemptAt}` — always-on, которое reconcile не может поднять: сколько раз пробовал, почему не вышло и когда следующая попытка; `snapshots` — снапшоты из `Device.snapshots` провайдера; `busy: snapshot | restore` — этот сервер сейчас делает снапшот или restore устройства. `state` — `stopped|starting|running|stopping|failed` из `contract.RunState` текущего Run; `startedAt` — начало Run; `mode` `scheduled` чужих клиентов показывается как `on-demand`; `agentPath` — `/d/{id}/agent`.
- Нет места у провайдера — 409; провайдер недоступен — 500.
- **Reconcile: желаемое состояние.** Always-on значит «работает», если владелец не усыпил устройство. Sleep always-on устройства записывается в таблицу `device_sleep` (миграция `00004`) до вызова провайдера, wake и удаление стирают запись; устройство спит, пока его не разбудят — кнопкой, `molo_do` или `molo_look`. У контракта Device holtdroid нет поля под это намерение (`mode` провайдер хранит, но смысла не придаёт, меток нет), поэтому оно в базе сервера: **с `database.type: memory` рестарт сервера забывает, кто спит, и будит все always-on устройства**; с sqlite намерение переживает рестарт.
- `devices.Client.Run` (из `App.Run`) сверяет провайдера с намерением сразу при старте и потом каждые 30 с ± 3 с: always-on устройство в `stopped` (ребут хоста, рестарт провайдера при работающем сервере) или `failed` получает `start`; `running` и on-demand не трогаются. Пока провайдер не отвечает, следующая попытка через 1, 2, 4… до 30 с, так что вернувшийся провайдер сверяется через секунды, а в лог пишется «the provider is back».
- Не мешать идущим операциям: `starting` и `stopping` у провайдера пропускаются; wake, sleep и удаление владельца держат замок устройства, reconcile его не ждёт (`TryLock`) и под замком ещё раз перечитывает устройство и намерение перед `start`. Устройство с отметкой `busy` (идёт снапшот или restore) reconcile пропускает и до, и под замком, см. «Снапшоты».
- Бэкофф на устройство: каждая попытка reconcile, после которой устройство не дошло до `running` (`start` вернул ошибку или Run упал), удваивает паузу — 30 с, 1, 2, 4, 8 минут, дальше раз в 15 минут; `running` сбрасывает счётчик, ручной wake и sleep тоже. Состояние бэкоффа в памяти: рестарт начинает с нуля. В UI API — `retry`, на странице устройства — строка «Didn't come back after N tries: … Next try at HH:MM UTC».
- Решает сервер, а не провайдер: провайдер с `docker.sock` хранит `mode`, но действует только по `start`/`stop` (граница безопасности [plan.md](plan.md) §4). `App.Run` дожидается остановки reconcile и клиента Hub, прежде чем `molo server` закроет базу. Eco пока не делает ничего.
- **Сон без дела** (`internal/devices/idle.go`). On-demand устройство, которым никто не пользуется `idleTimeout`, сервер останавливает сам — тем же `POST /v1/devices/{id}/stop`, что и sleep владельца, но без записи в `device_sleep`: оно будится как обычно — открытием страницы, `wake`, `molo_do` и `molo_look ui|screen|codes|images|state|apps`. Always-on сервер сам не усыпляет никогда.
  - Использованием считается каждый запрос через `/d/{id}/agent/…` (`AgentURL`), каждый вызов MCP, который идёт к агенту устройства, wake и `PATCH` владельца. Запрос прокси держит устройство занятым, пока открыт: WebSocket экрана, звук и SSE буфера обмена — непрерывное использование, отсчёт простоя начинается с их закрытия. Начало Run тоже считается использованием, так что устройство, запущенное в обход сервера, получает полный таймаут.
  - Проверка — в том же цикле `devices.Client.Run`, после каждого успешного reconcile (раз в 30 с ± 3 с), поэтому устройство засыпает в пределах ~30 с после таймаута. Под замком устройства (`TryLock`, wake владельца не ждёт) сервер перечитывает устройство и простой ещё раз перед `stop`.
  - Время последнего использования — в памяти: после рестарта сервера каждое запущенное on-demand устройство считается использованным в момент, когда сервер его впервые увидел, и получает полный таймаут (не останавливается сразу). Таймауты владельца — таблица `device_idle` (миграция `00005`), удаление устройства стирает запись; с `database.type: memory` рестарт возвращает всем `devices.idleTimeout`.
  - End to end на redroid (`internal/e2e/apps_test.go`): с `idleTimeout: 60` открытый SSE через прокси держит устройство `running` 100 с, после его закрытия устройство засыпает через ~1–1,5 минуты, без `asleep`, с событием `idle-sleep`.
  - Сон без дела засчитывает минуты Run в `devices.online_minutes`, пишет в лог `on-demand device went to sleep: nobody used it` (с `device` и `idle`) и событие активности `{type: "power", action: "idle-sleep", status: "stopped", actor: {kind: "server", name: "Molo"}}`.

- **Снапшоты** (`internal/devices/snapshot.go`, holtdroid #233). Создание, restore и удаление — `POST /v1/devices/{id}/snapshots`, `…/{snapshot}/restore`, `DELETE …/{snapshot}` провайдера; список — `snapshots` в `Device`. Провайдер копирует только остановленное устройство (иначе 423 `ErrBusy`), `provider/docker` — полной копией тома `holtdroid-device-{id}` в том `holtdroid-snapshot-{id}-{snapshot}` вспомогательным контейнером, `provider/fake` — копией настроек в памяти. Снапшот лежит на том же хосте: это откат, не бэкап.
  - Сервер никогда не усыпляет устройство молча: если оно не `stopped`, ответ 409 «put it to sleep first», пока владелец не попросит `sleep: true` (панель спрашивает). Тогда сервер делает то же, что sleep владельца: пишет намерение в `device_sleep` (always-on после этого reconcile не будит) и вызывает `stop`; после копии устройство остаётся спать.
  - На время копии сервер ставит устройству отметку `busy` (в памяти) и держит его замок. Reconcile и сон без дела такое устройство пропускают, wake, sleep, переименование, удаление устройства, удаление снапшота, второй снапшот или restore получают 409 «a snapshot is being taken / restored» сразу, не дожидаясь замка. Это важно для always-on, которое остановлено без намерения «спит» (например, провайдер перезапустился): без отметки reconcile запустил бы его посреди restore.
  - Вызов провайдера идёт в контексте без отмены (`context.WithoutCancel`, предел 2 часа): закрытая вкладка или оборванный запрос не снимают замок, пока провайдер ещё копирует (`provider/docker` в любом случае доводит копию до конца). `http.Server` сервера задаёт только `ReadHeaderTimeout`, поэтому долгий синхронный ответ не обрывается; обратный прокси перед Molo должен позволять ответы в несколько минут.
  - Если сервер перезапустился посреди копии, отметки нет, но `provider/docker` сам отвечает 423 на `start`, снапшот, restore и удаления этого устройства, пока вспомогательный контейнер работает; сервер показывает это как 409 `the device is busy`, а reconcile — как неудачный старт с бэкоффом.
  - Ошибка провайдера `ErrBusy` (423) превращается в `devices.ErrBusy` и в UI API — 409.

`molo dev` поднимает `provider/fake` holtdroid на `127.0.0.1:<случайный порт>` (API провайдера с расширением Devices и `/agents/{id}/` фейковых агентов, которые отдают записанный экран по протоколу scrcpy) и ходит в него тем же HTTP-клиентом, что и `molo server`. Фейк предлагает Android 15–13, так что `devices.android: 16` по умолчанию превращается в 15 с предупреждением.

`molo provider` — `provider/docker` holtdroid: `NewClient(host)` + `New` + `contract.RegisterProvider`. `docker.sock` есть только у этого процесса; сервер ходит в него по HTTP внутри сети `devices` (граница безопасности из [plan.md](plan.md) §4). Данные устройства — том `holtdroid-device-{id}`, спеки после `PUT` — в `stateFile`.

## Прокси к агенту (`internal/proxy`)

`/d/{id}/agent/…` — публичный `agentproxy` holtdroid к `run.agentUrl` устройства: префикс срезается, HTTP, SSE и WebSocket проходят как есть. Агентский URL берётся у провайдера (`GET /v1/devices/{id}`) и кэшируется на устройство на 2 секунды вместе с началом Run (`startedAt`): серия тапов делает один запрос к провайдеру. Запись сбрасывается при wake, sleep, удалении, попытке reconcile и как только любой ответ провайдера показывает другой Run или не `running`; кэшируются только успехи.

- Доступ — cookie владельца (иначе 401); заголовок `Origin`, если есть, должен совпадать с origin `publicUrl` (иначе 403, защита WebSocket от чужих страниц). Cookie, `Authorization` и `X-Holtdroid-User` к агенту не уходят.
- Allowlist (`proxy.Panel`), остальное — 403:

| Метод | Путь агента | Зачем |
|---|---|---|
| `GET` (WebSocket) | `/display/scrcpy`, `/display/audio` | Видео и управление scrcpy, звук |
| `GET` | `/v1/health`, `/v1/status`, `/v1/state`, `/v1/screen` | Готовность, состояние, экран вкл/заблокирован (SSE) |
| `GET` | `/v1/device`, `/v1/device/screenshot`, `/v1/device/insets` | Состояние устройства, скриншот, вырезы |
| `POST` | `/v1/device/input`, `/v1/device/actions/{action}` | Ввод, кнопки и действия |
| `GET`, `POST` | `/v1/clipboard`; `GET` `/v1/clipboard/events` | Буфер обмена |

- Закрыто пока: app data, ADB (`/adb`, `/v1/adb/run`), Frida-скрипты, DevTools, WebDriver, установка APK, `PATCH /v1/device`, `/v1/device/act`, `/v1/device/ui`, туннели. Сборки и приложения панель ставит и удаляет через UI API (`/api/v1/devices/{id}/apps`, «Приложения»): к агенту ходит сервер с фиксированными командами, браузеру ADB не открывается.
- Устройство не запущено — 409, нет такого — 404, провайдер или агент недоступен — 502.
- Каждый запрос отмечает устройство использованным, а открытый (WebSocket, SSE) держит его занятым до закрытия: on-demand устройство с открытым экраном само не уснёт (Устройства, «Сон без дела»).

## Приложения (`internal/apps`)

Сервер сам ходит в агент текущего Run (`run.agentUrl` провайдера), как MCP, мимо allowlist браузерного прокси. Любой вызов сначала будит спящее или упавшее устройство и ждёт его агента до 45 с (`devices.Await`, тот же цикл, что у MCP; пробуждение on-demand считается в `devices.wakeups`); не успело — 409 «still starting». Пока вызов идёт (установка — до 10 минут), устройство считается занятым и само не уснёт («Сон без дела»).

- **Список, запуск, стоп, удаление** — фиксированные команды через `/v1/adb/run` агента: `pm list packages -3 --show-versioncode`, `monkey --pct-syskeys 0 -p <пакет> -c android.intent.category.LAUNCHER 1`, `am force-stop <пакет>`, `pm uninstall <пакет>`. Имя пакета проверяется регуляркой `^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z0-9_]+)+$` (до 255 символов) до того, как попасть в команду; это та же проверка, что у шага `launch` в `molo_do`. Подписи (label) в списке нет: из shell её дёшево не достать, поэтому панель показывает подпись и иконку только для сборок, поставленных в этой вкладке.
- **Установка.** `contract.Install` агента holtdroid здесь не подходит: устройства Molo — сессии в device mode (решение holtdroid #229), и агент отвечает на `/v1/install` (и на `/v1/app/{action}`) `unsupported`, потому что у него нет «приложения под тестом»; фейковый провайдер ведёт себя так же. Поэтому сервер ставит сборку сам через ADB-туннель агента `GET /adb` (протокол транспорта adb в бинарных сообщениях WebSocket; агент пропускает его через свой фильтр сервисов): `CNXN` без авторизации (redroid её не просит; если adbd пришлёт `AUTH`, установка падает с понятной ошибкой), `OPEN exec:cmd package install -r -d -g -S <размер>`, файл идёт пакетами `WRTE` по размеру, согласованному в `CNXN` (до 256 KiB, в сообщениях WebSocket до 64 KiB), с ожиданием `OKAY` на каждый, затем вывод до `CLSE`. В выводе `Success` — 201, иначе 422 с последней строкой (`Failure [INSTALL_FAILED_…]`). Весь вызов — не дольше 10 минут. Так устройству не нужны адрес сервера и временная ссылка на файл, и ключ вроде `devices.serverUrl` не понадобился.
- **Загрузка** — обычный `http.Handler` (не huma: huma буферизует тело) за той же проверкой cookie владельца и cross-origin; в OpenAPI операция `installApp` описана вручную, поэтому типы для панели генерируются как обычно. Тело читается потоком (`http.MaxBytesReader` на `apps.maxUploadMb` + 1 MiB под заголовки формы) во временный файл `upload-*.apk` в `apps.uploadDir`, `apk.Parse` из holtdroid проверяет, что это APK, и достаёт пакет, версию, подпись и иконку. Файл удаляется сразу после установки или отказа, а оставшиеся после падения процесса — при следующем старте. На одно устройство — одна установка за раз (409), состояние в памяти.
- Тесты: `internal/apps` — проверка имён, разбор списка, команды, загрузки и протокол установки против фейкового adbd по WebSocket; `internal/server/apps_test.go` — весь путь через `provider/fake` holtdroid, в том числе до его adbd за `/adb` (фейк отвечает на `cmd package install` «unknown command», и это 422 с текстом устройства). End to end на redroid (`internal/e2e/apps_test.go`, [e2e.md](e2e.md)): установка APK на 1 MiB дважды подряд, список, запуск (activity сверху), стоп, удаление и установка на устройство, уснувшее без дела.

## Переменные и секреты (`internal/vars`)

Требование 8 из [agent-platform.md](agent-platform.md) §9; что из него ещё не сделано — ниже.

- Таблица `variables` (миграция `00006`): `scope` (`server` или `script:<slug>`), `name`, `kind` (`var` или `secret`), `ciphertext`, `key_id`, `updated_at`. Значения обоих видов — AES-256-GCM ключом `HKDF(sessionKey, "molo-vars-at-rest")` (как фраза Molo ID, `owner.DeriveKey`); AAD связывает шифротекст с областью, именем и видом, поэтому подмена `kind` в базе не раскрывает секрет. `key_id` — первые 8 байт SHA-256 ключа: строки под другим ключом панель показывает как «Sealed with another session key», в лог идёт предупреждение со счётчиком, `molo vars rekey` их перешифровывает.
- Области: `server` и `script` (slug скрипта); `Store.Get(ctx, script, name)` — резолвер для будущего рантайма скриптов: сначала область скрипта, потом сервера. Скриптов ещё нет, поэтому область `script` пока только хранится.
- Маскирование: `Store.Mask` вырезает каждое вхождение значения секрета — как есть, base64 (std и url, с паддингом и без), hex (оба регистра), `QueryEscape`, `PathEscape` и экранирование JSON — и заменяет на `***`; перекрывающиеся и соседние вхождения сливаются в одно. Секрет короче 4 символов не сохраняется (422): такой маскировал бы обычный текст. Сейчас маска стоит на тексте всех ответов MCP (`molo_help`, `molo_look`, `molo_do`, включая ошибки; маска применяется до обрезки длинного ответа, чтобы не остался кусок секрета) на `task`, `note`, селектор шага и `error` событий ленты активности и на тексте задач и их наблюдений до записи («Задачи»), на `reason`, `error` и `result` запусков в `GET /api/v1/tasks/{id}`; картинки (скриншоты) не маскируются.
- Секреты не попадают в лог: пишутся только имя, вид и slug.
- С `database.type: memory` переменные и секреты работают до рестарта (без `sessionKey` ключ ещё и случайный); панель это пишет.

## MCP (`internal/mcp`, `internal/tokens`, `internal/activity`, `internal/lease`)

Что реализовано и чем отличается от проекта — [mcp.md](mcp.md) «Что уже сделано». Новых ключей конфигурации нет.

- `POST /mcp` — Streamable HTTP, stateless, ответы JSON; `Authorization: Bearer mo_…`, иначе 401 с `WWW-Authenticate: Bearer`. Инструменты: `molo_help`, `molo_look` (пресеты `assistant` и `viewer`), `molo_do` (только `assistant`), `molo_studio` (оба пресета; `viewer` только читает). Capabilities пресетов: `assistant` — `screen`, `input`, `studio.read`, `studio.write`, `skills.run`; `viewer` — `screen`, `studio.read`. Подключение: `claude mcp add --transport http molo https://molo.example.dev/mcp --header "Authorization: Bearer $MOLO_TOKEN"`.
- Токены — таблица `mcp_tokens` (миграция `00003`): id, имя, пресет, SHA-256 секрета, подсказка `mo_abcd…wxyz`, время создания и последнего использования (пишется не чаще раза в минуту; если запись не удалась, вызов всё равно проходит, а в лог идёт предупреждение). С `database.type: memory` токены пропадают при рестарте. Отзыв (одного или всех) удаляет и лимитеры токена.
- Сервер говорит с агентом устройства сам, по `run.agentUrl` провайдера и Go-клиенту `contract.AgentClient`: `/v1/device/ui`, `/v1/device/input`, `/v1/device/actions/{action}`, `/v1/device/screenshot`, `/v1/device`, `/v1/app/open`, `/v1/status` и `/v1/adb/run` (только фиксированные команды: `monkey` для шага `launch` и `pm list packages -3` для `molo_look apps`). Allowlist `/d/{id}/agent` к этим вызовам не относится: он ограничивает браузер.
- Спящее устройство будится вызовом `molo_do` или `molo_look ui|screen|codes|images|state|apps` (до 45 с); пробуждение on-demand считается в `devices.wakeups` один раз на Run (по `startedAt`), сколько бы агентов и вкладок ни будили его одновременно.
- Лента активности живёт в памяти процесса (кольцо на 500 событий на устройство): рестарт сервера её стирает, удаление устройства стирает его ленту и lease. Пауза, стоп и перехват владельца — в sqlite (раздел «Очередь устройства»). Для одного сервера это допустимо; второй реплики у Molo нет.
- `molo_look codes` берёт у агента полный PNG-скриншот и декодирует его на сервере (`internal/codes`, gozxing): не дольше 1.5 с на вызов и не больше двух скриншотов одновременно на сервер; `images` — только дерево. Подробности — [mcp.md](mcp.md).
- Лимиты на токен и audit-строка `mcp.tool` в логе — [mcp.md](mcp.md).

## Очередь устройства (`internal/lease`)

[agent-platform.md](agent-platform.md) §7. На устройстве одновременно работает один исполнитель. Новых ключей конфигурации нет.

- **Приоритеты:** владелец 100, MCP-агент (`molo_do`) 50, запуск скрипта 40 (`script.run` из MCP; из карточки — когда появятся карточки), расписание 10 (константа на будущее, планировщика ещё нет). Ждущие — FIFO внутри приоритета.
- **Сколько держат:** `molo_do` берёт lease на пакет и после него держит устройство ещё 120 с («липкость»), чтобы скрипт не вклинился между вызовами агента; другой агент ждёт конца липкости, а следующий вызов того же агента и скрипт его токена входят сразу, даже если другие уже стоят в очереди. Запуск держит устройство до конца. Пока исполнитель активен, каждый вызов продлевает lease на TTL (`molo_do` — 2 мин, запуск — его таймаут плюс минута); кто не продлил, теряет lease. Отзыв токена сразу снимает его липкий lease.
- **Вытеснение кооперативное:** запуск отдаёт устройство на границе вызова (`device.*`, начало `step`), если ждёт кто-то старше, владелец поставил паузу или перехватил устройство; потом встаёт в очередь первым среди своего приоритета и продолжает, когда устройство вернётся. `molo_do` проверяет lease перед каждым шагом и в ожиданиях. `step({atomic: true})` не вытесняется и не встаёт на паузу до 30 с (вложенные шаги защиту не снимают, после возврата устройства она ставится заново); перехват и стоп владельца действуют сразу.
- **Владелец** (`POST /api/v1/devices/{id}/agent-control`): `pause` — новое не стартует, текущее встаёт на паузу на следующем вызове; `resume` снимает паузу и стоп; `stop` завершает текущее на следующем вызове, очищает очередь и отказывает новым до `resume`; `takeover` — lease владельца без таймера; `release` возвращает устройство очереди. Глобальной паузы и продления lease по касаниям владельца в панели пока нет.
- **MCP:** `molo_do` ждёт в очереди до `waitMs` (10 с, не больше 30 с), затем `device_busy` с `holder {kind, name}`, `position`, `retryAfterMs` и подсказкой; на паузе, при стопе и при перехвате владельцем отвечает сразу (и уже ждущий в очереди тоже): `paused_by_owner`, `stopped_by_owner`, `device_busy` с `holder.kind: owner`; перехват посреди пакета — `preempted_by_owner`. `molo_look` lease не берёт, `molo_look state` показывает его в `lease`. `script.run` в очереди отвечает `status: queued`, `position` и подсказкой, за кем стоит.
- **Хранение:** таблица `device_lease` (миграция `00008`): держатель, приоритет, время, срок, флаги паузы и стопа. Пишется при смене держателя и флагов, не на каждое продление. При старте сервер восстанавливает паузу, стоп и перехват владельцем; держателей-агентов и запусков прошлого процесса снимает. Очередь — в памяти: ждущие запуски после рестарта заканчиваются `canceled`. С `database.type: memory` пауза и перехват живут до рестарта.
- **События:** каждое изменение публикуется в ленту активности как `type: lease` с `action`: `acquired`, `released`, `expired`, `queued`, `left`, `skipped`, `preempted`, `paused`, `resumed`, `stopped`, `takeover`, `released_by_owner`; актор — кто это сделал или о ком событие. Повторный вызов того же агента в липкое окно событий не порождает, поэтому панель, пока устройство держит агент или скрипт или кто-то ждёт, перечитывает очередь каждые 5 с.
- Тесты: `internal/lease` — таблицы на фейковых часах (приоритеты, липкость, токен, TTL, очередь, вытеснение, atomic, пауза, перехват, стоп, восстановление из sqlite); `internal/runs` — очередь, `skipped`, вытеснение агентом и владельцем с повтором шага с `done()`, atomic поверх вложенного шага; `internal/mcp` и `internal/server` — `device_busy`, перехват посреди пакета, маршрут и SSE через `provider/fake`.

## Студия и скрипты (`internal/studio`, `internal/scripthost`, `internal/runs`)

Ядро P2c из [agent-platform.md](agent-platform.md) §3–§4: агент пишет TypeScript-скрипт через `molo_studio`, сервер хранит его в git и сам исполняет на устройстве. Новых ключей конфигурации нет. Панели владельца для скриптов пока нет (страница Skills в web — макет на фикстурах).

- **Хранилище** — bare-репозиторий `studio.git` рядом с sqlite-файлом (`config.StudioDir()`), go-git только plumbing (blob/tree/commit, ветка `main`, без worktree). С `database.type: memory` репозиторий живёт в памяти процесса (`memory.NewStorage`, а не во временном каталоге, как в agent-platform.md §4) и пропадает при рестарте; сервер пишет об этом предупреждение в лог. Раскладка: `scripts/<slug>/*.ts` (исходники), `bundle.js` (бандл с inline source map), `lock.json` (`{slug: хеш дерева scripts/<slug>}` импортированных скриптов), `meta.json`. Автор коммита — имя токена (без `<`, `>` и управляющих символов) или `owner`, почта `studio@molo.invalid`, сообщение — `note`. Сохранение без изменений коммита не делает (`unchanged`). Remote, откат, `diff` и удаление скрипта — позже.
- **Сохранение** (`script.save {slug, files, note}`): файлы сливаются с текущими (пустой исходник удаляет файл); slug `[a-z0-9][a-z0-9-]{0,47}`, пути `*.ts` до трёх уровней, ≤ 32 файлов, ≤ 128 КБ на файл и 512 КБ всего, `main.ts` обязателен. Затем:
  1. линт каждого файла: `esbuild.Transform` (TS → CommonJS, ES2017, inline source map) → `goja/parser` → обход AST; позиции через source map указывают на строки TypeScript;
  2. `meta` читается из литерала `export const meta = {…}` (выполнять код ради `meta` сервер не стал): `name` обязателен (≤ 80), `description` ≤ 500, `icon` — `svg:<name>`, `app`, `needs` ⊆ {`screen`, `input`} и не шире capabilities токена, `timeout` 1–900 с;
  3. бандл: `esbuild.Build` (IIFE, `globalName __molo_script`, ES2017, platform neutral) с плагином, который отдаёт файлы скрипта и `@scripts/<slug>` (main.ts другого скрипта на HEAD) из git; любой другой импорт (npm, абсолютный путь, выход из папки скрипта) — ошибка;
  4. коммит, если среди диагностик нет `error`. Ответ — `{saved, rev, meta, lock, diagnostics: [{level, file, line, column, rule, message}]}`.
- **Правила линта** (agent-platform.md §5.2, реализованная часть): `step-why` (у каждого `step` литерал `why` — строка, шаблон или конкатенация — ≥ 12 символов), `step-act`, `step-verify` и `step-done` для шага, чей `act` вызывает изменяющую привязку (`device.do`; список берётся из таблицы API), `done` можно заменить комментарием `// molo:non-idempotent <причина>` над шагом, `mutation-outside-step` (`device.do` только внутри `act` шага, лексически), `no-eval` (`eval`, `Function`), `run` (main.ts экспортирует `run`), `meta`; предупреждения `comments` (нет комментария над `run`; меньше 5% строк-комментариев в файле длиннее 40 строк). Ещё не проверяются: секрет не в `type`, `camera.off()`, `screen.wait` без альтернатив, повтор имени в `why`, циклы `stage`. Типы TypeScript не проверяются (спайк `tsgo` не делался), агент проверяет их сам по `molo_studio types`.
- **Запуск** (`script.run {slug, params?, device?, rev?, waitMs?}`): `internal/runs` разрешает устройство как `molo_do`, пишет строку в `script_runs` (миграция `00007`) и стартует подпроцесс `molo script-host` (тот же бинарь, пустое окружение плюс `GOMAXPROCS=2`, `GOMEMLIMIT=96MiB`, так что секреты сервера в процесс скрипта не попадают). Протокол — JSON-строки: `start {bundle, params, timeoutMs}` от сервера, вызовы `{id, method, params}` от хоста и ответы `{id, result | error}`, в конце `done {result, error, reason}`. Ответ MCP ждёт конца запуска до `waitMs` (40 с, не больше 45 с), иначе `status: running` и `script.log {run}`. Запуск встаёт в очередь устройства (раздел «Очередь устройства»): свободно — сразу `running`, иначе `queued` с номером в очереди, ждёт до `meta.maxWait` (600 с, не больше 3600) и иначе заканчивается `skipped` с ошибкой «device busy»; остановленное владельцем устройство отвечает `stopped_by_owner` сразу.
- **Лимиты:** 5 минут на запуск (`meta.timeout` до 15), `vm.Interrupt` по таймауту и убийство процесса через 3 с после него; 2 000 вызовов к серверу (`step_limit`); RSS-сторож 128 МиБ (`memory_limit`) — только на Linux, он читает `/proc/<pid>/statm`; `RLIMIT_CPU` = таймаут + 5 с и `nice 10` на любой unix; на macOS память держит только `GOMEMLIMIT` (мягкий предел), этого достаточно для разработки. Результат `run` — JSON ≤ 64 КБ; текст ошибки хост обрезает до 8 КБ, `log` и ошибку шага — до 4 000 символов, `why` — до 1 000; сообщение хоста больше 1 МиБ убивает запуск (`crashed`), так что скрипт не может раздуть память сервера. В goja нет `fetch`, `require`, `process`, файлов; `eval`, `Function` и конструкторы функций удалены прелюдией; внешние source map не читаются. Причины ошибок: `error`, `timeout`, `memory_limit`, `step_limit`, `crashed`, `canceled`.
- **API скриптов** — Go-таблица `scripthost.API`: из неё собираются и привязки в goja (JS-прелюдия, обращения к серверу идут через одну функцию `call`), и `molo.d.ts` (`molo_studio types`); тест сверяет глобальные объекты goja с таблицей. Сейчас: `log(...)`, `sleep(ms)` (≤ 60 с), `step({why, done?, act, verify?, atomic?})` (`done()` истинно → `skipped`, иначе `act()`, затем `verify()` должен быть истинным, иначе `verify failed: <why>`; если между вызовами шага устройство забрал исполнитель старше, шаг после возврата начинается заново с `done()`, до 5 раз; `atomic: true` защищает шаг от вытеснения и паузы до 30 с), `params`, `device.look(action, opts?)` (`ui`, `state`, `apps`, `activity` → строка, как текст ответа `molo_look`), `device.do(steps, {observe?, timeoutMs?, note?})` (шаги `molo_do`, `observe` по умолчанию `none`; неудачный пакет — исключение). Остальной API §3.6 (`screen.*`, `stage`, `vars`, `store`, `owner.*`, `output.*`…) — позже.
- **Связь с MCP:** `device.look`/`device.do` — те же функции, что у `molo_look`/`molo_do` (`mcp.Server.ScriptLook`/`ScriptDo`): пробуждение, разбор селекторов, unlock, события активности. Lease держит сам запуск: пакет `device.do` его не берёт, а внутри пакета проверяет только стоп и перехват владельцем. Актор событий — `script` с именем `<slug> · <токен>`; `step` шлёт свои события `step` с `why` в `note`, весь запуск — событие `call` с `tool: script`. Лимиты токена на вызовы к скриптам не применяются, их заменяет лимит вызовов запуска. Capabilities запуска заморожены: `meta.needs` ∩ capabilities токена; `device.look` требует `screen`, `device.do` — `input`. Вкладка Agent на странице устройства показывает законченные шаги скриптов вместе с шагами агентов.
- **Журнал** — таблица `script_runs`: id `r_…`, slug, rev, устройство, кто запустил, статус `queued|running|ok|failed|skipped`, причина, ошибка, результат и лог (≤ 500 строк по ≤ 1000 символов: `log` и строки шагов). Пока запуск идёт, лог держится в памяти и виден через `script.log`; в sqlite он пишется в конце. Запуски старше 30 дней удаляются. Запуски, которые прервал рестарт (идущие и ждущие в очереди), при старте помечаются `failed` с причиной `canceled`.

## Задачи (`internal/tasks`)

Требование 1.1 из [agent-platform.md](agent-platform.md) §5: постоянная задача, над которой агент работает несколько дней. Новых ключей конфигурации нет; отличия от плана — там же, «Сделано».

- Таблицы (миграция `00009`): `tasks` (id `t_…`, `title` ≤ 80 символов, `goal` ≤ 2 КБ, `status` `open|paused|done`, кто создал, время создания и изменения), `task_links` (`script|widget|wallet|var` + ref), `task_notes` (id `n_…`, автор — имя токена или `owner`, текст ≤ 2 КБ, `pinned`, `deleted_at`), `task_observations` (id `o_…`, метка, устройство, действие `molo_look`, автор, текст ≤ 64 КБ, картинка JPEG/PNG ≤ 4 МиБ, размер). Удаление задачи каскадом удаляет остальное.
- Всё текстовое (заголовок, цель, заметки, текст наблюдения) перед записью проходит через маску секретов `internal/vars` (`Store.Mask`) и ещё раз при чтении, так что секрет, добавленный позже, тоже скрыт; картинки не маскируются, поэтому `keepImage` не отдаётся в MCP и виден только владельцу.
- Ретенция: наблюдения — 30 дней, не больше 200 и 20 МБ (текст плюс картинка) на задачу, старые уходят первыми; очищенные заметки хранятся 7 дней (их можно вернуть), закреплённые `task.clear` не трогает. Чистка идёт при `keep` и `task.list`/`GET /api/v1/tasks`, отдельной фоновой задачи нет.
- Сравнение — `mcpfmt.DiffUI` holtdroid: у `ui` первая строка — заголовок экрана, остальные — узлы; у других действий заголовок — имя действия, строки — строки текста.
- MCP — `molo_studio task.*` и `molo_look keep`, см. [mcp.md](mcp.md) «Что уже сделано».
- С `database.type: memory` задачи живут до рестарта, как и запуски скриптов.

## Web-панель

`web/embed.go` встраивает `web/dist` (`go:embed all:dist`); `web/dist/.keep` лежит в git (и копируется из `web/public` при сборке), так что `go build` работает и без собранной панели — тогда `/` отвечает 404 «not built». `make build` сначала собирает панель. Раздача (`server.UIHandler`): файлы как есть, `assets/*` (имена с хешем) — `Cache-Control: public, max-age=31536000, immutable`, остальное — `no-cache`; любой другой путь — `index.html` для клиентских маршрутов, кроме `/api/…` (404).

Первый запуск: ссылка setup → `/setup` (passkey и/или пароль) → `/devices`. Пока устройств нет, там вместо списка — объяснение, что такое устройство, и форма создания (`components/new-device.tsx`): имя (по умолчанию «My device»), «Always on» или «On demand» (по умолчанию on-demand), версия системы — только если `GET /api/v1/settings` предлагает больше одной. После создания открывается страница устройства, и она будит on-demand устройство (always-on уже запускается при создании).

Ошибки API нигде не показываются сырыми: `web/src/lib/errors.ts` превращает статус и тело ответа (`detail`, первая ошибка валидации; HTML, JSON-текст и «internal server error» отбрасываются) в фразу. 409 «no free slot» — «All N slots are busy — put a device to sleep or raise MOLO_SLOTS.» (N — из `/api/v1/settings`, где он известен), 501 — провайдер без устройств, 500 — «проверьте molo provider и логи», 502–504 и обрыв сети — свои фразы; отказ passkey (`NotAllowedError`) — тоже.

Список устройств (`pages/devices.tsx`): плашка состояния, Wake/Sleep (у `failed` — «Try again»), меню «⋯» с Rename (`PATCH {name}`) и Delete с подтверждением в карточке. Список опрашивается раз в 1,5 с, только пока какое-то устройство в `starting`/`stopping`. В подзаголовке — слоты (`1 of 4 slots in use`). Плитки хоста, «Pair a phone» и последняя активность агентов показываются только в режиме фикстур: их API ещё нет.

Страница устройства (`web/src/pages/device.tsx`, `components/device-screen.tsx`):

- экран — `DeviceScreen` из `@holtdroid/device-screen` с `agentBase` = `agentPath` устройства (`/d/{id}/agent`): WebSocket `/d/{id}/agent/display/scrcpy` того же origin, авторизация — cookie `molo_session`, токена нет. Всё ниже уже в allowlist «Прокси к агенту»;
- панель кнопок: «назад», «домой», «недавние» и кнопка питания (`AndroidKeyCode.Power`) — через канал управления scrcpy; громкость — `POST …/v1/device/actions/volume-up|volume-down`, поворот влево и вправо — `…/rotate-left|rotate-right`; режим клавиатуры `text` (символы вводятся текстом, любая раскладка) или `uhid` (виртуальная USB-клавиатура, раскладка устройства) — выбор помнится в `localStorage` (`molo.keyboard`); «Copy from the device» — `GET …/v1/clipboard` в буфер браузера, «Paste to the device» — буфер браузера в `paste` scrcpy; скриншот — кадр с canvas; полный экран;
- звук — `useAudioStream` по `/d/{id}/agent/display/audio`, по умолчанию выключен, выбор помнится для каждого устройства (`localStorage` `molo.audio.<id>`). Включение кнопкой — жест пользователя, звук стартует сразу. Если звук был включён раньше, а браузер не разрешает autoplay (`audioAutoplayAllowed`), поток ждёт первого касания или клавиши на странице, и в статусе написано «tap to hear sound». Браузер без WebCodecs-аудио кнопку не видит; устройство, которое не отдаёт звук, — сообщение и выключение;
- на телефоне (уже `md`) боковое меню на странице устройства скрыто, экран занимает всю высоту окна (`100dvh`) с отступами `safe-area-inset-*` (`viewport-fit=cover`), панель кнопок — внизу: «назад», «домой», «недавние», звук и «⋯» с остальным. Касания идут как pointer-события (`touch-action: none` на canvas);
- в шапке под режимом у on-demand — «Sleeps after 15 min idle» (или «Stays on until you put it to sleep» при `0`) и выбор «Sleep when idle for»: Never, 5 и 15 min, 30 min, 1 и 2 hours (свой другой таймаут тоже в списке) → `PATCH {idleTimeout}`;
- открытие страницы один раз будит остановленное on-demand устройство без `busy` (`POST /api/v1/devices/{id}/wake`; ref не даёт StrictMode вызвать его дважды); устройство, усыплённое на этой же странице, и always-on в `stopped` показывают «Asleep» с кнопкой Wake, `failed` — `reason` (или ошибку wake, например про занятые слоты) и «Try again» (снова wake);
- пока устройство `starting`/`stopping`, панель опрашивает `GET /api/v1/devices/{id}` раз в секунду, запущенное — раз в 10 с, с `busy` — раз в 2 с, остальные остановленные и упавшие не опрашивает; экран подключается только в `running`, новый Run (`startedAt`) — новое подключение, и статус прошлого подключения к нему не относится;
- вкладка Apps (`components/apps-tab.tsx`): зона «Drop a build here or choose a file» (перетаскивание или выбор файла), загрузка через `XMLHttpRequest` (`web/src/api/upload.ts`: у `fetch` нет прогресса отправки) с полосой «Uploading N%», затем «Installing on the device…», итог или ошибка из `errors.ts`; ниже — список `GET …/apps` со строками «пакет · versionCode» и кнопками Open, Stop и Remove (удаление — с подтверждением в строке). Подпись и иконка показываются для сборок, поставленных в этой вкладке. Спящее устройство вкладка не будит («Wake the device to install and manage its apps.»), список запрашивается только в `running`;
- вкладка Agent читает SSE активности; закрытый поток (ответ не 200, например 502 во время рестарта) переподключается сам с паузой 1 → 30 с и `?since=<последний id>`. Над лентой — полоса очереди: кто держит устройство сейчас, кто ждёт (по порядку), кнопки Pause queue / Resume, Take over / Release и Stop. Её данные — `GET …/agent-control`: каждое событие `lease` и каждое (пере)подключение потока их перечитывают. Остальные вкладки (Location, Sensors, Files, DevTools, Frida) — только в режиме фикстур;
- вкладка Snapshots (`components/snapshots-tab.tsx`): необязательная метка и «Take snapshot»; список снапшотов (новые сверху) с меткой или «Snapshot of <дата>», временем в UTC и размером, если он есть, и кнопками Restore и удаления. Работающее устройство перед снапшотом панель спрашивает «Put … to sleep?» и только после «Sleep and take snapshot» шлёт `sleep: true`; restore и удаление подтверждаются в строке (restore предупреждает, что текущие данные заменятся, и что устройство уснёт, если оно не спит), а 403 открывает «Confirm it's you». Пока идёт копия (свой запрос или `busy`), кнопки снапшотов и Wake/Sleep неактивны и видна строка «Taking a snapshot / Restoring a snapshot…»;
- состояния поверх экрана — чистая функция `screenPhase`/`overlayFor` в `web/src/lib/screen.ts` (тесты рядом); в режиме фикстур (`VITE_MOLO_API=fixtures`, по умолчанию в `vite dev`) экран не подключается и показывает «Preview mode»; сценарий `first-run` начинается без устройств.

Страница Tasks (`pages/tasks.tsx`, `/tasks` и `/tasks/{id}`, логика — `web/src/lib/tasks.ts` с тестами): слева список с фильтром Active/Done/All, закреплённой заметкой и счётчиками, кнопка «New task»; справа — заголовок, автор, статус (выбор Open/Paused/Done), Edit (заголовок и цель), удаление с подтверждением; заметки (закреплённые сверху, автор-агент — оранжевая плашка, закрепить, очистить, добавить свою, «Recently cleared» с Restore); наблюдения (метка, действие, размер, время; раскрытое — сохранённый скриншот, текст без маркеров `<untrusted>`, «Compare with an earlier one» с подсветкой `+`/`-`, Delete); связанные скрипты и таблица их запусков. В режиме фикстур — две задачи из примеров `design/STYLE.md`.

Настройки (`pages/settings.tsx`) читают `GET /api/v1/settings`: раздел Server (версия, адрес, слоты и подсказка про `MOLO_SLOTS`, версии системы, тип базы с предупреждением для `memory`, ссылки на `/api/docs` и `/api/openapi.json`), MCP (адрес `mcpUrl`, токены, готовые конфиги для Claude Desktop через `mcp-remote`, Cursor, VS Code, Claude Code и прочих клиентов — `web/src/lib/mcp.ts`, с заглушкой `<your token>` в заголовке `Authorization`; после создания токена секрет и эти конфиги показываются вместе, у каждого — кнопка Copy), Variables (список переменных и секретов: имя, `secret` и slug скрипта пилюлями, значение у `var` и `••••••••` с временем изменения у секрета; добавить, изменить — у секрета только новое значение, имя и область не меняются — и удалить; на 401/403 — «Confirm it's you») и Sign-in. Макетные разделы Approvals, Notifications и Storage убраны до появления их API.

Строки интерфейса не называют платформу, формат пакетов и эмулятор (позиционирование в сторах, [plan.md](plan.md) §6): `web/src/lib/store-words.test.ts` проверяет все исходники `web/src` (кроме тестов и сгенерированных типов).

- `make web-dev` проксирует `/api`, `/mcp` и `/d` (с WebSocket) на `MOLO_DEV_BACKEND`.

## Деплой (`deploy/`, `images/Dockerfile`, `scripts/install.sh`)

Установка на VPS по шагам — [install.md](install.md).

- Образ: distroless `static-debian12:nonroot` по digest, пользователь 65532, один бинарь `molo` с панелью; `linux/amd64` и `linux/arm64`. `make image` — локально.
- Публикация (`.github/workflows/release.yml`): каждый push в `main` и тег `v*` сначала гоняет `ci.yml` (`make check`) как reusable workflow, затем собирает оба образа одним buildx (кросс-компиляция Go на `$BUILDPLATFORM`, без QEMU) и пушит `ghcr.io/holtdroid/molo:<полный sha>` и `:main`, на теге `vX.Y.Z` — ещё `:X.Y.Z` и `:latest` (у пре-релизов с `-` — без `latest`). Пуш — `GITHUB_TOKEN` с `packages: write` только в этом job; к образу прикладываются provenance (`mode=max`) и SBOM BuildKit. Attestations GitHub (`attest-build-provenance`) не используются: в приватном репозитории без Enterprise их нет. Пока репозиторий приватный, пакет тоже приватный, и на VPS нужен `docker login ghcr.io` с токеном `read:packages`. `ci.yml` на PR дополнительно собирает образ для двух архитектур без пуша.
- Compose (`deploy/compose.yaml`): `server` и `provider` из образа `MOLO_IMAGE` (по умолчанию `ghcr.io/holtdroid/molo:latest`; `build:` остаётся для разработки). Значения — из `deploy/.env` (все переменные с пояснениями — `deploy/.env.example`); без `MOLO_PUBLIC_URL` compose не стартует.
  - `server`: `MOLO_BIND:MOLO_HTTP_PORT` (по умолчанию `0.0.0.0:80`) → `:8080`; оверлей `compose.tls.yaml` (включается `COMPOSE_FILE=compose.yaml:compose.tls.yaml`) добавляет `MOLO_HTTPS_PORT` (443) → `:8443`. Внутри контейнера порты непривилегированные, `CAP_NET_BIND_SERVICE` не нужен. sqlite и кэш autocert — в томе `server-data`, `MOLO_SESSION_KEY` — secret-файл `session_key` (без него `docker compose up` падает на монтировании, пустой или короткий ключ — ошибка сервера с подсказкой `openssl rand -hex 32 > session_key`). В compose прокинуты `MOLO_TLS__AUTOCERT__*`, `MOLO_TRUSTED_PROXIES`, `MOLO_DEVICES__ANDROID`, `MOLO_DEVICES__IDLE_TIMEOUT`, `MOLO_INTEGRATIONS`, `MOLO_LOG_LEVEL`; `MOLO_IDENTITY` — закомментированный пример.
  - `provider`: `docker.sock`, `group_add: DOCKER_GID` (группа сокета на хосте), состояние в томе `provider-data`, только сеть `molo-devices`, куда же он сажает контейнеры устройств.
  - healthcheck обоих — `molo health` (`server`: `http://127.0.0.1:8080/api/v1/server`, с autocert это редирект 308 — тоже здоров; `provider`: `/v1/capabilities`); `server` ждёт здорового `provider`. Логи — `json-file`, 10 МБ × 5 файлов на контейнер.
- `scripts/install.sh` (запускать на хосте из клона репозитория, лучше от root): проверяет Docker и compose-плагин (сам Docker не ставит), пишет `deploy/.env` из `.env.example` и флагов (`--domain`/`--email` — autocert, `--public-url`, `--trusted-proxies`, `--bind`, `--port`, `--slots`, `--image` или `MOLO_IMAGE`), `DOCKER_GID`, генерирует `session_key` (`/dev/urandom`, от root — владелец 65532 и `0400`), тянет образ, если его нет локально, копирует из него бинарь и запускает `molo doctor` на хосте (FAIL останавливает, `--skip-doctor` — нет), `docker compose up -d --no-build`, ждёт healthy и печатает ссылку из `molo owner setup-link`. Повторный запуск идемпотентен: `session_key` не трогается никогда (из него выводятся cookie и ключ фразы Molo ID), в `.env` меняются только переданные флагами значения и `DOCKER_GID`.

Вручную:

```sh
cd deploy
cp .env.example .env               # MOLO_PUBLIC_URL, домен или прокси, DOCKER_GID
openssl rand -hex 32 > session_key && sudo chown 65532:65532 session_key && sudo chmod 400 session_key
docker compose up -d
docker compose exec server molo owner setup-link
```

### HTTPS

- **Встроенный (autocert)**: `tls.autocert.domains` включает `golang.org/x/crypto/acme/autocert` с Let's Encrypt (`AcceptTOS` — включение autocert означает согласие с Subscriber Agreement). На `listen` (:8080, снаружи 80) — ответы HTTP-01 для разрешённых доменов (для чужого `Host` — 403) и 308 на `publicUrl` с тем же путём для всего остального (адрес берётся из `publicUrl`, а не из `Host`, так что открытого редиректа нет); на `tls.listen` (:8443, снаружи 443) — HTTPS с TLS 1.2+, h2 и TLS-ALPN-01. Сертификат выпускается при первом TLS-рукопожатии с нужным SNI и продлевается сам; запросы с другим SNI или без него отклоняются без обращения к ACME. HSTS включается сам, раз `publicUrl` https.
- **Свой обратный прокси** (Caddy, nginx, Traefik): autocert выключен, `MOLO_BIND=127.0.0.1` и `MOLO_HTTP_PORT=8080` (или своя сеть Docker), `publicUrl` — внешний https-адрес, `trustedProxies` — адреса прокси, как их видит контейнер (для прокси на хосте — шлюз сети Docker, например `172.16.0.0/12`). Прокси должен добавлять `X-Forwarded-For` и пропускать WebSocket (`/d/{id}/agent/*`) и SSE без буферизации.

`deploy/compose.e2e.yaml` — оверлей для `scripts/e2e-lima.sh`, см. [e2e.md](e2e.md). E2e на настоящем redroid в Lima-VM проверяет эту же связку `server` + `provider`: устройство на контракте Device (wake отвечает `starting`, затем `running` за ~8–9 с), прокси к агенту (SSE `/v1/status`, WebSocket `/display/scrcpy`, 403 для `/v1/adb/run` и DevTools), сохранность `/data` между sleep и wake, reconcile always-on устройства после рестарта контейнера сервера (снова `running` через ~8 с), MCP, установку и запуск приложений через ADB-туннель агента и сон без дела. Последний прогон и времена шагов — в [e2e.md](e2e.md).

## Doctor (`internal/doctor`)

`molo doctor` проверяет, что на этом хосте запустятся устройства, и печатает таблицу `CHECK / STATUS / DETAIL` со строками `fix:` под каждой проблемой; `--json` — то же JSON-объектом `{ok, results: [{check, status, detail, fix}]}`. Запускать на самом хосте (не в контейнере) от root: иначе тестовое монтирование binderfs и проверка портов 80/443 пропускаются. `--slots` (или `MOLO_SLOTS`, по умолчанию 2) — сколько устройств будет работать одновременно, для рекомендаций по памяти и диску. Не на Linux печатается только строка `arch`.

| Проверка | FAIL | WARN |
|---|---|---|
| `arch` | не Linux, не x86_64/arm64 | — (на arm64 образы Android только 64-битные, AArch32 не нужен) |
| `virtualization` | LXC, OpenVZ, WSL, systemd-nspawn (`systemd-detect-virt`, без него — `/proc/vz`, `container=lxc` у PID 1, флаг `hypervisor`) | doctor запущен в Docker/Podman-контейнере |
| `kernel` | ядро старше 5.0 (нет binderfs) | — |
| `binder` | нет binder; `binder_linux` установлен, но не загружен (`fix: modprobe …`, `apt install linux-modules-extra-<ядро>`) | binderfs есть в `/proc/filesystems`, но тестовое монтирование `mount -t binder` во временный каталог упало; нет binderfs, но есть `binder_linux` с `devices=` (provider-docker такой режим пока не умеет) |
| `loop` | нет `/dev/loop-control` (provider-docker пробрасывает его в каждое устройство) | — |
| `userfaultfd` | — | ядро без userfaultfd (нужен GC ART на Android 15–16) |
| `cgroup` | — | cgroup v1: нет метрик CPU и памяти устройства |
| `btrfs` | — | нет модуля btrfs (будущие sparse-образы устройств) |
| `steal` | — | больше 10% CPU с загрузки украдено гипервизором |
| `memory` | меньше 2 GB всего | доступно меньше 1 GB на устройство + 1 GB |
| `disk` | меньше 4 GB свободно на `/var/lib/docker` (или `/`) — столько занимают образы | меньше 4 GB + 2 GB на устройство |
| `docker` | сокет (`DOCKER_HOST=unix://…` или `/var/run/docker.sock`) недоступен или Docker API ниже 1.44 (Docker 25) | — |
| `ports` | — | 80 или 443 заняты |
| `dns` | не резолвится `ghcr.io`, откуда тянутся образы | — |

Каждая проверка получает окружение `doctor.Env` (чтение файлов, запуск команд, монтирование, statfs, Docker, listen, DNS), поэтому все ветки покрыты табличными тестами на фейковом окружении. Прогон на Lima-VM — в [e2e.md](e2e.md).

## Разработка вместе с holtdroid

`go.mod` пинит holtdroid псевдоверсией коммита (`go get github.com/holtdroid/holtdroid@<коммит>`), `provider.SessionImage` — образ сессии того же коммита (тест сверяет их). Чтобы править holtdroid и molo одновременно, рядом с `~/Developer/molo` нужен `~/Developer/holtdroid`:

```sh
make work     # go work init . ../holtdroid; go.work и go.work.sum в .gitignore, не коммитятся
```

Когда изменение в holtdroid закоммичено и запушено — `go get github.com/holtdroid/holtdroid@<коммит>` здесь, новый `SessionImage` и `make device-screen` (копия экрана в `web/vendor/device-screen`, см. [architecture.md](architecture.md) §6). CI (`.github/workflows/ci.yml`) гоняет `make check` с `GOWORK=off` и собирает образ для двух архитектур.

## Ещё не сделано

- Снапшоты: живые снапшоты без сна (`docker pause`), btrfs/reflink вместо полной копии, ретенция и автоснапшоты, закреплённые снапшоты, защита диска, экспорт, отмена restore (`snapshots.restore_cancelled`), снапшоты в MCP; eco, окна пробуждения и расписания, кэш устройств в sqlite.
- Намерение «спит» на стороне провайдера (поле или метки в контракте Device holtdroid), чтобы оно переживало рестарт и с `database.type: memory`.
- Маршруты агента для нативных клиентов.
- В панели: смена режима устройства, страница Storage (пока фикстуры), вкладки Location/Sensors/Files/DevTools, хост-метрики и общая лента активности (их API ещё нет).
- `doctor` как публичная библиотека holtdroid (сейчас — `internal/doctor` в molo), проверка DNS-записи домена autocert, reflink и systemd-юнит, запускающий `doctor` при загрузке.
- Установщик не ставит Docker и модули ядра сам, не настраивает файрвол; DNS-01 и wildcard-сертификаты; `X-Forwarded-Proto`/`Forwarded` не читаются (схема — из `publicUrl`).
- Приложения: подписи в списке для сборок, поставленных не через панель, установка из нескольких файлов (split APK, `.apks`/`.xapk`), очистка данных, событие установки в ленте активности.
- MCP за пределами MVP: остальная платформа агентов ([agent-platform.md](agent-platform.md): переменные и секреты, `stage`, полный API скриптов, глобальная пауза и присутствие владельца по кадрам scrcpy, расписания, remote студии, виджеты, Wallet, коды, OAuth; из `molo_studio` есть только `task.*`, `script.*`, `history` и `types`; задач нет в API скриптов), панель скриптов в web, пресет «Автоматизация», подтверждения, список запрета, веб/CDP, остальные capabilities, журнал активности в sqlite, stdio-мост.
- Слияние ID в Hub (`POST /v1/merges`), удаление и экспорт данных в Hub, relay, проверка обновлений; счётчики уведомлений, экрана, MCP и навыков — вместе с этими функциями.
- Переменные ([agent-platform.md](agent-platform.md) §9): `vars.list` и `vars.request` в `molo_studio`, `vars.get` и `secret()` в скриптах, привязка секретов к пакетам и хостам (mcp.md §5.3), маскирование в DOM, `output`, `notify` и промптах AI — вместе с этими функциями.
- Mesh: `molo node`, подчинённые узлы, `molo-link` ([mesh.md](mesh.md)).
- Litestream, pairing; подписанные теги образа (cosign) и проверка обновлений.
