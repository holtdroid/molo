# Сервер Molo: что уже есть

Статус: скелет на holtdroid как библиотеке, 2026-12-03. Раскладка — [architecture.md](architecture.md) §3, Molo ID и Hub — [achievements.md](achievements.md). Документ описывает код как он есть; расходится с кодом — правится в том же коммите.

## Команды

| Команда | Что делает |
|---|---|
| `molo server` | UI API и web-панель на `listen`; устройства — на провайдере `provider.url`. Без `provider.url` — фейк в памяти (`devices.Fake`) с предупреждением в логе |
| `molo dev [--listen addr] [--slots 4]` | То же с `database.type: memory` и `provider/fake` holtdroid в процессе (см. «Устройства»); без `sessionKey` — случайный ключ, входы живут до рестарта |
| `molo provider` | `provider/docker` holtdroid как библиотека на `provider.listen`: контракт Provider по HTTP. Единственный процесс с `docker.sock` |
| `molo identity new` | Новая фраза и её `molo1…`; ничего не сохраняет, печатает строку для `MOLO_IDENTITY` |
| `molo identity show` | Публичный ID сервера: из `MOLO_IDENTITY` или из sqlite |
| `molo owner recover` | Ссылка `/recover#token=…` на час: новый пароль или passkey, все сессии выходят. Только sqlite |
| `molo openapi` | OpenAPI UI API; `make openapi` пишет его в `web/openapi.json` |
| `molo doctor [--json] [--slots N]` | Preflight хоста для устройств (см. «Doctor»); код выхода 1, если есть FAIL |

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
| `provider.artifactUrl`, `provider.package` | — | APK, который ставится на каждое устройство (временно, см. «Устройства»); обязательны вместе с `provider.url` |
| `provider.listen` | `:8081` | Адрес `molo provider` |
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

## Устройства (`internal/devices`, `internal/provider`)

`devices.Provider` — интерфейс, через который UI API видит устройства. Реализации:

- `devices.Sessions` — поверх клиента контракта holtdroid (`contract.NewProviderClient`) и **существующего контракта Session**. **Это временно**, до ресурса Device в контракте Provider ([architecture.md](architecture.md) §5.1):
  - устройство — долгоживущая сессия с `owner: molo` и `artifactRef: molo-device/{id}/{имя}`;
  - wake — `POST /v1/sessions`, sleep — `DELETE /v1/sessions/{id}`; данные Android при sleep пропадают вместе с сессией;
  - состояния: `provisioning…instrumenting` → `starting`, `ready` → `running`, `stopping`, `failed`; пропавшая у провайдера сессия — `stopped`;
  - сессии нужен APK, поэтому `provider.artifactUrl` и `provider.package` обязательны (в `molo dev` — заглушки, фейку они не нужны);
  - список устройств — в памяти сервера; при старте `Restore` подбирает живые сессии `molo-device/…` (режим always-on), остановленные устройства после рестарта забываются;
  - нет места у провайдера — 409.
- `devices.Fake` — в памяти, для тестов и `molo server` без `provider.url`.

`molo dev` поднимает `provider/fake` holtdroid на `127.0.0.1:<случайный порт>` (API провайдера и `/agents/{id}/` фейковых агентов, которые отдают записанный экран по протоколу scrcpy) и ходит в него тем же HTTP-клиентом, что и `molo server`. Прокси к агенту (`internal/proxy`) ещё нет, поэтому экран в панели пока не показывается.

`molo provider` — `provider/docker` holtdroid: `NewClient(host)` + `New` + `contract.RegisterProvider`. `docker.sock` есть только у этого процесса; сервер ходит в него по HTTP внутри сети `devices` (граница безопасности из [plan.md](plan.md) §4).

## Web-панель

`web/embed.go` встраивает `web/dist` (`go:embed all:dist`); `web/dist/.keep` лежит в git (и копируется из `web/public` при сборке), так что `go build` работает и без собранной панели — тогда `/` отвечает 404 «not built». `make build` сначала собирает панель. Раздача (`server.UIHandler`): файлы как есть, `assets/*` (имена с хешем) — `Cache-Control: public, max-age=31536000, immutable`, остальное — `no-cache`; любой другой путь — `index.html` для клиентских маршрутов, кроме `/api/…` (404).

## Деплой (`deploy/compose.yaml`, `images/Dockerfile`)

- Образ: distroless `static-debian12:nonroot` по digest, пользователь 65532, один бинарь `molo` с панелью; `linux/amd64` и `linux/arm64` (CI собирает оба). `make image` — локально.
- Compose: `server` (порт `MOLO_PORT`, по умолчанию 8080; sqlite в томе `server-data`; `MOLO_SESSION_KEY` из secret-файла `session_key`) и `provider` (`docker.sock`, `group_add: DOCKER_GID` — группа сокета на хосте, `stat -c %g /var/run/docker.sock`; состояние в томе `provider-data`; только сеть `molo-devices`, куда же provider сажает контейнеры устройств). `MOLO_DEVICE_APK_URL` и `MOLO_DEVICE_PACKAGE` обязательны, пока устройства — сессии. `MOLO_IDENTITY` и `MOLO_INTEGRATIONS` — закомментированные примеры.

```sh
cd deploy
openssl rand -hex 32 > session_key
DOCKER_GID=$(stat -c %g /var/run/docker.sock) MOLO_DEVICE_APK_URL=… MOLO_DEVICE_PACKAGE=… docker compose up -d
docker compose logs server | grep "setup link"
```

`deploy/compose.e2e.yaml` — оверлей для `scripts/e2e-lima.sh`, см. [e2e.md](e2e.md).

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

Когда изменение в holtdroid закоммичено и запушено — `go get github.com/holtdroid/holtdroid@<коммит>` здесь и новый `SessionImage`. CI (`.github/workflows/ci.yml`) гоняет `make check` с `GOWORK=off` и собирает образ для двух архитектур.

## Ещё не сделано

- Ресурс Device в контракте Provider вместо сессий (снапшоты, данные между wake/sleep, кэш устройств в sqlite), device mode агента без APK.
- Прокси к агенту и экран в панели.
- `doctor` как публичная библиотека holtdroid (сейчас — `internal/doctor` в molo), проверка autocert, reflink и systemd-юнит, запускающий `doctor` при загрузке.
- Слияние ID в Hub (`POST /v1/merges`), удаление и экспорт данных в Hub, relay, проверка обновлений; счётчики уведомлений, экрана, MCP, навыков и снапшотов — вместе с этими функциями.
- Litestream, autocert, pairing, MCP, публикация образа.
