# Сервер Molo: что уже есть

Статус: скелет, 2026-12-03. Раскладка — [architecture.md](architecture.md) §3, Molo ID и Hub — [achievements.md](achievements.md). Документ описывает код как он есть; расходится с кодом — правится в том же коммите.

## Команды

| Команда | Что делает |
|---|---|
| `molo server` | UI API на `listen`; устройства пока симулируются в памяти (`internal/devices.Fake`) |
| `molo dev [--listen addr]` | То же с `database.type: memory`; без `sessionKey` — случайный ключ, входы живут до рестарта |
| `molo identity new` | Новая фраза и её `molo1…`; ничего не сохраняет, печатает строку для `MOLO_IDENTITY` |
| `molo identity show` | Публичный ID сервера: из `MOLO_IDENTITY` или из sqlite |
| `molo owner recover` | Ссылка `/recover#token=…` на час: новый пароль или passkey, все сессии выходят. Только sqlite |
| `molo openapi` | OpenAPI UI API; `make openapi` пишет его в `web/openapi.json` |
| `molo provider`, `molo doctor` | Заглушки до публичных `provider/docker` и `doctor` в holtdroid (фаза E) |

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
| `identity` (`MOLO_IDENTITY`) | — | Фраза или `env:` / `file:`; `openbao:` — после выноса `secrets` в holtdroid |
| `integrations` (`MOLO_INTEGRATIONS`) | `on` | `off` — ни одного запроса к Hub, relay и проверке обновлений, `MOLO_IDENTITY` игнорируется |
| `hub.url` | `https://hub.molo.example.dev` | Molo Hub: пакеты счётчиков, состояние, каталог, цены для Support |
| `relay.url` | `https://relay.molo.example.dev` | Пока не используется |

Ссылки `env:` и `file:` разрешает временный `internal/secrets`; его заменит публичный `secrets` holtdroid.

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
- Сейчас считаются: `devices.created`, `devices.deleted`, `devices.wakeups` (пробуждение on-demand), `devices.online_minutes` (при `sleep`), максимумы `devices.count` и `uptime.longest_device_days` (при создании, удалении, старте и раз в час) и онлайн-день (старт и раз в час). Остальные ключи появятся вместе со своими функциями.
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
| `GET /api/v1/devices`, `POST /api/v1/devices` | владелец | Список; создать `{name, mode: always-on \| on-demand}` |
| `GET /api/v1/devices/{id}`, `DELETE /api/v1/devices/{id}` | владелец | Устройство; удалить вместе с данными |
| `POST /api/v1/devices/{id}/wake`, `…/sleep` | владелец | Запустить, остановить |
| `GET /api/v1/achievements` | владелец | Каталог, разблокировки, прогресс и сводка; `state`: `on`, `paused`, `off`, `needs-persistence`. При `on` досрочно синхронизируется с Hub (не чаще раза в 10 минут) |
| `POST /api/v1/achievements/sync` | владелец | То же явно: отправить накопленное сейчас |
| `GET /api/v1/achievements/last-batch` | владелец | Последний отправленный пакет как есть и время отправки |
| `GET /api/v1/support` | владелец | `full`: цены из Hub, статус поддержки, `link` с Molo ID во фрагменте; `abstract` с `reason` (`integrations-off`, `achievements-paused`, `no-identity`, `hub-unreachable`) — без ID и цен |
| `GET /api/v1/reminders` | владелец | Входы карточки для панели; в `milestones` — веха карточки, если правила сервера её разрешают, иначе пусто и `blocked` с причиной |
| `POST /api/v1/reminders/actions` | владелец | `{action: shown \| primary \| not-now \| close \| snooze \| never, variant}`; `snooze` — «Remind me in 3 months», `never` — «Don't show again» |

## Ещё не сделано

- Провайдер устройств: `devices.Provider` — временный интерфейс с фейком в памяти; заменится контрактом Device holtdroid (`contract`, `provider/fake`, `provider/docker`) после фазы E. Импорта holtdroid пока нет.
- Слияние ID в Hub (`POST /v1/merges`), удаление и экспорт данных в Hub, relay, проверка обновлений; счётчики уведомлений, экрана, MCP, навыков и снапшотов — вместе с этими функциями.
- Litestream, autocert, раздача `web/dist`, web-панель, pairing, MCP, CI.
