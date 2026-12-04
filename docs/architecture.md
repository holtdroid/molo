# Molo: архитектура отдельного репозитория поверх holtdroid

Статус: предложение, 2026-12-03; раскладка дополнена 2026-12-04 пакетами платформы агентов ([agent-platform.md](agent-platform.md) §15) и mesh ([mesh.md](mesh.md) §3). Заменяет решение «Molo — редакция holtdroid (тот же модуль, бинарь и образы)» из прежней версии [plan.md](plan.md). Связанные документы: [plan.md](plan.md) — фазы и оценки, [mcp.md](mcp.md) — MCP.

## 1. Решение в одном абзаце

Molo — **отдельный репозиторий со своим сервером**. Он импортирует holtdroid как Go-библиотеку через **публичные пакеты** holtdroid (не `internal/`), переиспользует без изменений образы `holtdroid-session` (agent + adb + scrcpy-server + frida-server) и `holtdroid-redroid` и общается с агентом только по контракту Agent. Вся логика устройства (Device, снапшоты, режимы питания) остаётся в holtdroid, потому что командной редакции она тоже нужна; в Molo — BFF, owner-авторизация, pairing, MCP-инструменты `molo_*`, уведомления, Molo ID, достижения и своя web-панель. Перед P1 в holtdroid идёт фаза **E «Извлечение»**: публичные пакеты, политика совместимости, пакет экрана.

Почему не редакция внутри holtdroid:
- продукт с другим UX, сторами, своим hub-сервисом и Molo ID тянул бы в holtdroid флаги `edition`, а AGENTS.md запрещает «`if molo`» и спекулятивные абстракции;
- у Molo свой релизный цикл (сторы, ревью, сайт), у holtdroid — каждый коммит в `main` деплоится;
- граница «библиотека ↔ продукт» заставляет holtdroid держать чистые контракты, которые и так обещаны в `design/contracts.md`.

Почему не форк: ценность в агенте, session spec, provider-docker и форматтерах MCP; форк разошёлся бы за недели (#207 писался ровно затем, чтобы провайдеры не дрейфовали).

## 2. Что есть в holtdroid сейчас (на 2026-12-03)

Один модуль `github.com/holtdroid/holtdroid` (Go 1.27.2), тег `v1.0.0` уже есть. Всё в `internal/`, импортировать снаружи нельзя. Граф зависимостей нужных Molo пакетов (без тестов):

| Пакет | Импортирует из holtdroid | Что мешает вынести |
|---|---|---|
| `internal/contract` | `telemetry` (http.go), `audit` + `contract/control` (sshgateway.go) | SSH-gateway-контракт тянет `audit.Event` и enrollment |
| `internal/session` | `agent` (`ShellPolicy`, `ShellAllowlist`, `ShellFull`), `agent/redroid` (`ValidDexopt`), `contract`, `telemetry`, `vpn` | типы агента в публичной структуре спеки |
| `internal/provider/docker` | `contract`, `hostinfo`, `session`, `vpn` | `vpn.Secrets` (ссылается на `secrets.Ref`) в сигнатуре `New` |
| `internal/mcpfmt` | `contract` | — |
| `secrets`, `telemetry`, `apk` (публичные с фазы E) | — | — |
| `internal/storage` | `secrets` | — |
| `internal/audit` | `secrets`, `telemetry` | — |
| `internal/hostinfo` | `contract` | — |
| `internal/db` | `secrets`, `storage` | схема и sqlc-запросы — холтдроидные |
| `internal/users`, `internal/auth` | `db`, `config`, `secrets` | завязаны на схему и конфиг api |
| `internal/api` (23 тыс. строк, вкл. `mcp_*.go`, `proxy.go`, `tokens.go`) | почти всё | монолит BFF вокруг `*Server` |
| `internal/agent/...` | много | работает в образе сессии, Molo его не импортирует |
| `internal/provider/fake` | `agent`, `adbproto`, `netem`, `recording`, … | нужен Molo для `molo dev` и тестов |

Правило Go, на котором строится план: `internal/` нельзя **назвать в import** из чужого модуля, но публичный пакет holtdroid может сам импортировать holtdroid-`internal`, и чужой модуль получит это транзитивно. Значит, публичным пакетам не обязательно тащить за собой всё дерево. Обязательно другое: **в экспортируемых сигнатурах публичных пакетов не должно быть типов из `internal/`**, иначе потребитель не сможет их назвать. Это проверяется в CI (раздел 4.4).

## 3. Целевая раскладка репозитория molo

Рабочее имя модуля — `github.com/holtdroid/molo` (организацию выбирает мейнтейнер; с решением по бренду она может стать отдельной).

```
molo/
├─ go.mod                     require github.com/holtdroid/holtdroid vX.Y.Z (точный тег)
├─ moloid/                    публичный: фраза BIP39 → HKDF → Ed25519, bech32m molo1…, подпись запросов (импортирует molo-hub)
├─ hubapi/                    публичный: типы протокола Molo Hub v1 (общие с molo-hub)
├─ cmd/molo/                  cobra: server, provider, doctor, identity (show|new|import), owner recover, vars rekey, dev, openapi, script-host (внутренняя, есть); позже node (mesh), mcp (stdio-мост)
├─ cmd/molo-agentd/           демон контейнера molo-agent: serve, health (есть, agent-runtime.md)
├─ internal/
│  ├─ server/                 BFF: huma UI API /api/v1, раздача web/dist, autocert/tls, rate limit
│  ├─ devices/                клиент Device-расширения провайдера (есть), reconcile always-on по намерению владельца раз в 30 с с бэкоффом (есть), кэш URL агента на 2 с (есть), сон on-demand без дела: «reaper = stop» по таймауту простоя (есть), экран без зрителя: `screen-off` агента через 30 с после ухода последнего зрителя, `unlock` перед вызовами MCP и открытием экрана (есть), скачивание и загрузка снапшотов потоком (есть); кэш устройств в sqlite, eco и расписания (позже)
│  ├─ apps/                   приложения на устройстве: список, запуск, стоп, удаление фиксированными командами, загрузка и установка сборок через ADB-туннель агента, иконки приложений для виджетов с кэшем в sqlite (есть)
│  ├─ proxy/                  прокси к агенту поверх holtdroid agentproxy + allowlist маршрутов (web — есть; native/MCP — позже)
│  ├─ owner/                  auth owner: passkey (go-webauthn), запасной пароль argon2id, first-admin link
│  ├─ pairing/                QR-pairing нативных клиентов, ключи P-256, DPoP-JWT 15 мин, capabilities
│  ├─ tokens/                 MCP-токены mo_… и OAuth-гранты с одной моделью доступа: пресеты assistant, viewer, automation, часть пресета (грант) или свой набор capabilities, список устройств, срок жизни; access moa_… и ротируемые refresh mor_… у грантов (есть); пресет «Разработчик» (позже)
│  ├─ approvals/              подтверждения владельца для шага confirm в molo_do и скриптах, в памяти, 10 минут (есть); push (позже)
│  ├─ appblock/               список запрета приложений устройства: категории banking, passwords, molo и правки владельца, в sqlite; закрывает и трафик (есть)
│  ├─ mcp/                    molo_look / molo_do / molo_help поверх holtdroid mcpfmt (есть, MVP); molo_studio: task.*, script.*, schedule.*, notify, history, types, vars.*, widget.*, wallet.*, icon.save, ресурсы ui://molo/* (MCP Apps), molo_look keep (есть), остальное (позже)
│  ├─ activity/               поток активности агентов, скриптов и владельца (SSE) в памяти (есть); оверлей (позже)
│  ├─ studio/                 go-git studio.git: сохранение скриптов (esbuild, линт, lock.json), история, файлы виджетов, карт и иконок (есть); remote, откат (позже)
│  ├─ scripthost/             `molo script-host`: goja, таблица API → привязки и molo.d.ts, JSON-строки по stdin/stdout, лимиты (есть)
│  ├─ runs/                   запуски скриптов и журнал в sqlite, stage() с глубиной ≤ 3 и результатами этапов, notify(), widget.set / wallet.update, вопросы владельцу owner.* (есть); needs_repair, дрейф (позже)
│  ├─ tasks/                  задачи, заметки, наблюдения (маскированные ответы molo_look), сравнение, ретенция (есть)
│  ├─ vars/                   переменные, секреты и логины (AES-GCM от sessionKey), TOTP, импорт CSV, просьбы агентов, резолвер Get/Login(script, name), маскирование ответов MCP, ленты и запусков (есть); привязка к пакетам и хостам (позже)
│  ├─ lease/                  lease на устройство в sqlite, очередь с приоритетами в памяти, кооперативное вытеснение, пауза/стоп/перехват владельца (есть); глобальная пауза, присутствие владельца по кадрам scrcpy (позже)
│  ├─ scheduler/              cron (5 полей, IANA-зона) и интервалы, не чаще 15 мин, одобрение владельца по коммиту studio.git, запуск с приоритетом 10 (есть); refresh виджета или карты — обычное расписание скрипта refresh.run, которое агент добавляет через schedule.add (есть); само по refresh.every расписание не создаётся
│  ├─ widgets/                схема блоков, SVG-санитайзер, HTML- и PNG-рендереры, Wallet, определения в studio.git и данные в sqlite (есть)
│  ├─ traffic/                трафик приложений для агентов: режим устройства off / on-demand / always в sqlite, окна захвата до 30 мин, SetMITM агента, чтение кольца потоков, сводки и тела для MCP и скриптов, для агентов — через хук Hide, связанный со списком запрета приложений (есть)
│  ├─ codes/                  чтение кодов (gozxing) и картинки из UI-дерева для molo_look codes/images (есть); генерация кодов для виджетов — в internal/widgets
│  ├─ ai/                     адаптеры OpenAI-совместимый и Anthropic, бюджеты
│  ├─ agent/                  встроенный агент: настройки, очередь задач, токены builtin, история, бюджеты, egress-прокси, включение контейнера через провайдера (есть)
│  ├─ agentd/                 molo-agentd: API для сервера, бэкенды Claude Code, Codex, agy и fake как подпроцессы, установщики, вход через URL и код (есть)
│  ├─ oauth/                  OAuth 2.1 authorization server для удалённых MCP-клиентов: метаданные RFC 9728/8414, DCR, PKCE, resource, refresh, revoke (есть); CIMD (позже)
│  ├─ link/                   mesh: клиент сокета molo-link, http.RoundTripper, roster
│  ├─ nodes/                  mesh: реестр узлов, join-строки, enrollment, `molo node`
│  ├─ notify/                 inbox «Agents»: уведомления агентов и скриптов, лимиты, заглушённые отправители, 90 дней, хук OnSend (есть); inbox устройств, RFC 8291, Web Push (VAPID), UnifiedPush, клиент molo-relay (позже)
│  ├─ identity/               хранение Molo ID поверх moloid, MOLO_IDENTITY, импорт и слияние
│  ├─ counters/               суточные UTC-корзины счётчиков и максимумов из hubapi
│  ├─ hub/                    клиент molo-hub: отправка корзин, бэкофф, кэш состояния, каталога и цен; hubtest — фейковый Hub
│  ├─ reminders/              правила карточки поддержки (monetization.md §4), память карточек и вехи
│  ├─ integrations/           MOLO_INTEGRATIONS=off: единый выключатель hub, relay и проверки обновлений
│  ├─ provider/               `molo provider`: holtdroid provider/docker с Device-операциями; provider/fake для `molo dev`
│  ├─ doctor/                 preflight хоста (`molo doctor`); переедет в holtdroid `doctor`, здесь останутся порты, DNS, autocert
│  ├─ config/                 koanf: YAML + env MOLO_*
│  └─ db/                     goose-миграции и sqlc (своя схема), Litestream через holtdroid litedb
├─ link/                      Rust (Cargo workspace, P8): molo-link (sidecar), molo-link-ffi (uniffi для molo-apps), molo-link-relay
├─ web/                       React 19 + Vite + TanStack, свой дизайн «Milk & Ink», embed в бинарь
│  └─ vendor/device-screen/   @holtdroid/device-screen из Go-модуля holtdroid (make device-screen, коммитится)
├─ deploy/
│  ├─ compose.yaml            molo-server + molo-provider, сеть molo-agent и профиль agent; образы holtdroid-session/redroid по тегу из go.mod
│  ├─ compose.tls.yaml        публикация HTTPS при autocert
│  └─ .env.example            все переменные деплоя
├─ images/Dockerfile          distroless, один бинарь molo, non-root
├─ images/agent.Dockerfile    molo-agent: debian slim, uid 10001, molo-agentd; CLI ставятся в том
├─ scripts/install.sh         установщик для VPS из клона: .env, session_key, doctor из образа, compose up (Docker и модули ядра не ставит)
├─ docs/, design/             план, решения, дизайн (как сейчас)
└─ mise.toml, Makefile        make check = golangci-lint + go test -race + tsc + oxlint + oxfmt + проверка тегов
```

**Нативные клиенты — отдельный репозиторий `molo-apps`** (KMP-ядро + `androidApp` + `iosApp`), не `clients/` здесь: другой тулчейн (Gradle, Xcode, macOS-раннеры), свой релизный цикл по сторам, и Go-CI не должен ждать Xcode. Контракт между ними — OpenAPI Molo-сервера (`molo openapi`), который `molo-apps` генерирует в Kotlin-клиент.

Другие репозитории — в таблице `plan.md` §2: `molo-relay` (push, только шифротекст), `molo-hub` (Molo ID, статистика, достижения, поддержка), `molo-bridge` (priv-app в госте), `holtdroid-redroid` (гостевой образ).

### 3.1 Рантайм на VPS

```
docker compose (deploy/compose.yaml)
├─ molo server     :443 наружу (внутри :8443, non-root), БЕЗ docker.sock
│                  BFF, owner/pairing, MCP, активность, inbox/Web Push, клиенты relay и hub, web-панель, sqlite
├─ molo provider   docker.sock, только внутренняя сеть, restart: unless-stopped
│                  holtdroid provider/docker как библиотека + Device/снапшоты/reconcile
│                  (тот же образ molo, другая подкоманда)
└─ на устройство:  [sing-box] ← android (holtdroid-redroid:16-lite) ← agent (holtdroid-session:vX.Y.Z)

подчинённый хост (mesh, P8):
├─ molo node       без docker.sock; пускает main только к своему провайдеру и агентам его устройств
├─ molo provider   как на main
└─ molo-link       Rust-sidecar (iroh), unix-сокет; есть и на main
```

Граница безопасности та же, что в прежнем плане: код, смотрящий в интернет, не держит `docker.sock`; между `server` и `provider` — контракт Provider по HTTP (`contract.NewProviderClient`). All-in-one (`molo dev`) — только для локальной разработки, с `provider/fake` в процессе.

Образ агента Molo **не собирает**. `molo provider` создаёт контейнеры из `ghcr.io/holtdroid/holtdroid-session:<тег>` — тот же тег, что `require github.com/holtdroid/holtdroid` в `go.mod` (через `-ldflags` в `molo` зашивается версия holtdroid из `debug.ReadBuildInfo`, compose берёт её же). Так Go-клиент контракта и агент в образе всегда одной версии; рассинхронизацию ловит проверка `contract.Version` (раздел 5.4).

## 4. Извлечение в holtdroid: публичные пакеты

### 4.1 Модуль и пути

**Рекомендация: один модуль, публичные пакеты в корне модуля, без `pkg/`** (`github.com/holtdroid/holtdroid/contract`, `.../session`, …). Отдельный вложенный модуль `github.com/holtdroid/holtdroid/sdk` отклонён:
- holtdroid сам импортирует эти пакеты, значит в главном `go.mod` пришлось бы держать `replace ./sdk` и `go.work`, а релиз превратился бы в два тега на изменение (`sdk/v0.N.M` и `vX.Y.Z`);
- вложенный модуль не может импортировать `internal/` главного модуля — пришлось бы выносить намного больше кода;
- выигрыш (честный v0 с правом ломать) достигается и политикой ниже.

### 4.2 Что становится публичным

Волна 1 (фаза E, нужна к P1):

| Новый публичный путь | Откуда | Что меняется |
|---|---|---|
| `contract` | `internal/contract` (provider, agent, node, http, types, route, uiref, mcp, mitm, dns, scripts, camera, microphone, recording, webdriver, connections) | `sshgateway.go` и `tunnel.go` уезжают в `internal/contract/sshgw` (зависимость от `audit` и `control` уходит из публичного пакета); `agent.ShellPolicy` и константы переезжают в `contract` (это значение, которое агент получает в env); добавляется `contract.Version` |
| `contract/conformance` | новый (пункт roadmap) | conformance-набор для Provider (в т.ч. Device) и Agent; Molo гоняет его в CI против своего `molo provider` |
| `session` | `internal/session` | `redroid.ValidDexopt` переезжает сюда; импорт `internal/agent` уходит |
| `provider/docker` | `internal/provider/docker` | без изменений API, кроме Device-операций (раздел 5.1) |
| `vpn` | `internal/vpn` | в сигнатуре `provider/docker.New` (`vpn.Secrets`) |
| `hostinfo` | `internal/hostinfo` | используется в сигнатурах provider/docker и Node-контракта |
| `secrets` | `secrets` (было `internal/secrets`, вынесено в фазе E) | `env:`, `file:`, `openbao:` — Molo читает так `MOLO_IDENTITY` |
| `storage` | `internal/storage` | экспорт снапшотов в S3/папку |
| `telemetry` | `internal/telemetry` | нужен `contract/http.go`; метрики и трейсинг Molo |
| `audit` | `internal/audit` | аудит действий MCP-агента в Molo |
| `mcpfmt` | `internal/mcpfmt` | UI/DOM-дерево, diff, ранжирование селекторов |
| `apk` | `internal/apk` | иконки и подписи приложений для шорткатов |
| `agentproxy` | ядро `internal/api/proxy.go` (210 строк) | новый пакет: reverse proxy к агенту с WS, гигиеной заголовков и хуком allowlist; `internal/api` использует его же |
| `doctor` | новый | preflight для Docker-хостов: виртуализация, binder/binderfs, btrfs, loop, userfaultfd, cgroup v2, steal time, диск. `holtdroid doctor` для provider-docker и `molo doctor` — одна библиотека |
| `provider/fake` | `internal/provider/fake` | для `molo dev` и e2e-тестов Molo; внутри продолжает импортировать `internal/agent` (это разрешено), в сигнатурах — только публичные типы |

Волна 2 (по необходимости, не раньше P2/P2b):
- `litedb` — открытие SQLite (modernc) + встроенный Litestream из `internal/db/open.go` и `replica.go`, с миграциями, которые передаёт вызывающий (`fs.FS`). Пока не вынесено, Molo пишет свои ~150 строк;
- `adbproto` — если Molo понадобится аутентифицированный adb-прокси без агента;
- `passkey` — общая часть WebAuthn-церемоний из `internal/users`, если дублирование в `molo/internal/owner` превысит пару сотен строк.

Остаются внутренними: `api` (BFF, MCP-инструменты `holtdroid_*`, users, auth, tokens), `agent` и подпакеты, `provider/emulator`, `provider/physical`, `connect`, `sshgateway`, `source`, `rules`, `recording`, `netem`, `geoip`, `config`, `frontend`, `db`, `users`, `auth`, `contract/control`. Molo пишет свой BFF, auth owner и MCP: их UX другой, а общая часть (контракт, форматтеры, прокси) вынесена.

### 4.3 Порядок переноса

Механика на каждый пакет: `git mv internal/X X`, `gofmt -r`/`gopls rename` для импортов, правка AGENTS.md (раздел Repository layout), `make check`. Типы из `internal`, попавшие в сигнатуры, — перенести в публичный пакет, а не обернуть. Сначала листья (`secrets`, `telemetry`, `apk`), затем `storage`, `audit`, `hostinfo`, `vpn`, `contract`, `session`, `mcpfmt`, `provider/docker`, `agentproxy`, `doctor`, `provider/fake`. Один коммит на пакет, `main` зелёный после каждого (каждый коммит деплоится).

### 4.4 Совместимость и версии

Holtdroid-решение #211 (совместимость — best effort) остаётся для конфига, HTTP-API портала и БД. Для публичных Go-пакетов предлагается отдельная, чуть более строгая политика (новое решение в holtdroid):
- публичные пакеты версионируются **тегами holtdroid `vX.Y.Z`** (тег `v1.0.0` уже есть, модуль остаётся v1, без `/v2`);
- ломающее изменение в публичном пакете допустимо, но только с **минорным** повышением и записью в `CHANGELOG.md`, раздел «Public Go packages → Breaking», с рецептом миграции. Это сознательное отступление от строгого semver, совместимое с #211;
- патч-версии не ломают публичный API;
- CI holtdroid: `apidiff` (golang.org/x/exp) между последним тегом и HEAD для публичных пакетов — несовместимость без строки в CHANGELOG валит `make check`; плюс тест, что экспортируемые сигнатуры публичных пакетов не ссылаются на `internal/` (обход `go/types`);
- в каждом публичном пакете `doc.go` с одной строкой «Public API, see CHANGELOG».

Molo пинит точный тег. Между тегами разработка идёт через `go.work` (раздел 7).

## 5. Новые контракты в holtdroid

Все — в публичном `contract`, в `design/contracts.md`, с conformance-тестами. Делаются в репозитории holtdroid (фаза P1/P2/P3 плана), Molo только потребляет.

### 5.1 Device в Provider-контракте

Опциональное расширение: `Capabilities.Devices bool`; провайдер без поддержки (emulator, physical) отвечает `501` / `ErrUnsupported`.

```
PUT    /v1/devices/{id}            создать/обновить: name, imageTag, screen, mode (always-on|on-demand|scheduled), quota, resources
GET    /v1/devices[/{id}]          state (stopped|starting|running|stopping|failed), runId, snapshots
DELETE /v1/devices/{id}            удалить вместе с данными (явно)
POST   /v1/devices/{id}/start|stop|update
POST   /v1/devices/{id}/snapshots          создать (копия остановленного устройства, иначе 423)
POST   /v1/devices/{id}/snapshots/{s}/restore
DELETE /v1/devices/{id}/snapshots/{s}
GET    /v1/devices/{id}/snapshots/{s}/export   tar.zst с манифестом (есть, #236)
POST   /v1/devices/{id}/snapshots/import       новый снапшот из архива (есть, #236; 507 при нехватке диска)
```

Источник истины — провайдер (лейблы контейнеров и volume), BFF может держать кэш, режим `memory` работает. Сделано в holtdroid `10d9b435` (`PUT/GET/DELETE /v1/devices/{id}`, `start`/`stop`), снапшоты — `42b6b0e8` (#233: копия тома вспомогательным контейнером, только у остановленного устройства, `DELETE …/snapshots/{s}`), размеры, защита диска и экспорт/импорт в zstd — `39121a74` (#236; шифрование `age` и storage — позже); Molo ходит в него через `devices.Client`, устройства-как-сессии убраны ([server.md](server.md) «Устройства»). Reconcile always-on делает сервер Molo, а не провайдер: провайдер с `docker.sock` только исполняет `start`/`stop`. Сервер держит желаемое состояние — always-on работает, если владелец его не усыпил — и сверяет его с провайдером при старте, раз в 30 с и сразу после возвращения провайдера; намерение «спит» лежит в sqlite сервера (`device_sleep`), потому что в контракте Device для него нет поля, и с `memory` теряется при рестарте ([server.md](server.md) «Устройства»). Каждый запуск — Run; к нему применимы существующие Session-эндпоинты (агентский URL, Touch). Реализация — в `provider/docker` (storage-helper и health-gate обновления — позже); это общее с командной редакцией.

### 5.2 Agent: device mode

- `CreateSession.ArtifactRef` и `Package` становятся необязательными, когда сессия — Run устройства: агент не ставит APK, не трогает home, семантика всегда `Resume`;
- `GET /v1/notifications` (SSE) + `POST /v1/notifications/{key}/reply|dismiss` — из NotificationListener molo-bridge (P3/P4);
- `WS /v1/ime` — синхронизация состояния редактора с seq-версиями (P3);
- список установленных приложений с иконками и запуск по пакету для шорткатов: сейчас в контракте есть `POST /v1/app/{action}`, `POST /v1/app/open` и `POST /v1/install` вокруг одного APK сессии — нужен `GET /v1/apps` и запуск произвольного пакета.

### 5.3 Поток активности

Поток активности MCP-агента рождается в BFF (кто, что, зачем — `note`/`task`), поэтому эндпоинт `GET /api/v1/devices/{id}/activity` — **контракт Molo**, не holtdroid. В holtdroid-контракт Agent идут только низкоуровневые события, которые знает агент: инъекции ввода (координаты для ряби), смена фокусного окна. TS-типы событий для оверлея живут в npm-пакете экрана (раздел 6), чтобы holtdroid-портал мог показать то же самое.

### 5.4 Версия контракта

`contract.Version` (целое) и `Capabilities.ContractVersion` / поле в `Status` агента. Molo-сервер при старте сверяет: агент или провайдер старее — устройство помечается «нужно обновить образ», а не падает непонятно. Добавление поля — без повышения; удаление или смена семантики — повышение и запись в CHANGELOG.

## 6. Web: отдельное приложение и общий пакет экрана

Molo-панель — **отдельное React-приложение** в `molo/web`: другой дизайн (Milk & Ink), другая навигация (устройства, достижения, поддержка), нет dock, sources, записей. Брать портал целиком нельзя, а копировать плеер — значит дрейф версий Tango.

**Сделано: пакет `@holtdroid/device-screen` из Go-модуля holtdroid** (holtdroid #230, коммит `35cf6158`). Пакет живёт в `holtdroid/web/packages/device-screen`: headless-хук `useDeviceScreen`, голый canvas `DeviceScreen` с императивным handle (back/home/recents, rotate, paste, snapshot), `LiveScreen`, звук и хелперы URL; исходный TypeScript без сборки, `react` и закреплённые `@yume-chan/*` — peer-зависимости. В npm его не публикуют: внешние потребители берут исходники из Go-модуля того же коммита, что в `go.mod`.

В Molo:
- `make device-screen` (`scripts/device-screen.sh`) берёт версию holtdroid из `go.mod` (`go list -m`), находит каталог модуля через `go mod download -json github.com/holtdroid/holtdroid@<версия>` и копирует `web/packages/device-screen` в `web/vendor/device-screen` без тестов, с файлом `HOLTDROID_VERSION`;
- копия **коммитится**. Так образ (`images/Dockerfile`, стадия `web` на `oven/bun`) и `bun install --frozen-lockfile` не нуждаются ни в Go, ни в сети сверх npm-реестра: Dockerfile копирует `web/vendor/device-screen/package.json` до `bun install`, остальное — вместе с `web`;
- `make check` первым шагом заново синхронизирует копию и падает, если она отличается от закоммиченной или появились неотслеживаемые файлы: версия экрана всегда равна версии Go-контрактов и образа сессии;
- bun-workspace: корневой `package.json` — `workspaces: ["web", "web/vendor/device-screen"]`, в `web/package.json` — `"@holtdroid/device-screen": "workspace:*"` и `@yume-chan/aoa`, `pcm-player`, `scrcpy`, `scrcpy-decoder-webcodecs`, `stream-extra` точно теми версиями, что в peer-зависимостях пакета (`web/src/lib/screen.test.ts` сверяет их);
- копию не правим и не линтим (oxlint и oxfmt смотрят только `web/src`), но `tsc` панели проверяет её как часть импорта;
- при `make work` Go берёт соседний holtdroid, а копия экрана остаётся от `go.mod`: правки экрана сначала коммитятся в holtdroid, потом `go get` и `make device-screen` здесь.

Git submodule и npm-релиз отклонены: скрытые пины и конфликт хойстинга `@yume-chan/*` в bun у первого, отдельный релизный цикл и шанс разъехаться с Go-модулем у второго.

UI-компоненты (shadcn) не делим: у Molo свой стиль; shadcn-компоненты и так генерируются CLI в каждом проекте.

## 7. Разработка и CI

**Локально:**
```sh
# рядом: ~/Developer/holtdroid и ~/Developer/molo
make work        # создаёт go.work: use . ../holtdroid (go.work в .gitignore)
make dev         # molo dev: server + provider/fake в процессе, owner без пароля на :8080
make web-dev     # Vite :5173 → :8080 (/api, /mcp, /d с WebSocket); экран — из web/vendor/device-screen
```
`replace` в `go.mod` не коммитим: `go.work` достаточно и не утекает в релиз. Когда изменение в holtdroid готово — коммит и тег там, затем `go get github.com/holtdroid/holtdroid@vX.Y.Z` здесь.

**CI Molo:**
- `GOWORK=off make check`: golangci-lint, `go test -race`, tsc, oxlint, oxfmt, сборка;
- conformance holtdroid (`contract/conformance`) против `molo provider` на фейковом Docker Engine (`httptest`, как в holtdroid);
- проверка пинов: версия holtdroid в `go.mod` = `provider.SessionImage` (тест) = `web/vendor/device-screen/HOLTDROID_VERSION` (`make check`);
- ночной канареечный job: `go get github.com/holtdroid/holtdroid@main && make check` — ловит поломки до тега, не блокирует `main`;
- образ `molo` (linux/amd64 + arm64, distroless, non-root, базовые образы по digest) на каждый тег.

**CI holtdroid** (добавить в фазе E): `apidiff` + проверка сигнатур публичных пакетов; npm-релиза экрана нет (holtdroid #230). Holtdroid о Molo не знает и Molo не собирает.

## 8. Molo ID, hub и интеграции (серверная сторона)

Продуктовое описание — `plan.md` §8, полная спецификация (протокол, хранение, слияние, режимы) — [achievements.md](achievements.md). Здесь — куда это ложится в коде.

- **`moloid` + `internal/identity`.** При первом старте сервер генерирует 128 бит энтропии → 12 слов BIP39 → seed (PBKDF2 по BIP39) → Ed25519-ключ через HKDF-SHA256 (`salt = "molo"`, `info = "molo-id/ed25519/v1"`; SLIP-0010 не нужен: одна пара, без иерархии). Публичный ID — bech32m с HRP `molo` от публичного ключа: `molo1…`. Сгенерированная фраза хранится в sqlite, зашифрованная ключом из `auth.sessionKey`; показать её может только admin после повторного входа. В режиме `memory` без `MOLO_IDENTITY` ID не создаётся вовсе (иначе каждый рестарт плодил бы сирот в hub). `moloid` — публичный пакет без зависимостей от сервера, его же импортирует molo-hub. Библиотеки — BIP39-словарь и bech32m (`btcutil/bech32`) — через `evaluate_dependency`, либо свой код со словарём.
- **`MOLO_IDENTITY`** — фраза литералом или ссылка `file:/run/secrets/molo-id`, `openbao:…` через публичный `secrets`. Если задана — ключ в панели только для чтения, замок и «Set by environment», импорт и смена недоступны; «Merge another ID into this one» остаётся (ID не меняется).
- **Импорт ключа из панели** (фраза другого сервера): по умолчанию «Merge progress» — сервер подписывает один документ слияния **обоими** ключами, hub переносит корзины, ранние даты разблокировки и месяцы подписки, старый ID становится надгробием `merged → новый`. Можно «Switch without merging»: сервер просто переходит на новый ID. Слияние необратимо, в диалоге обязательная галочка.
- **`internal/hub`** — клиент `molo-hub` поверх `hubapi`: подписанные Ed25519 запросы (`Molo-Id`, `Molo-Timestamp`, `Molo-Signature` над методом, путём, временем и SHA-256 тела). Раз в сутки (и досрочно, когда admin открывает Achievements) уходит пакет суточных UTC-корзин со счётчиками из фиксированного списка ключей в `hubapi`: устройства созданы, устройство-дни онлайн, пересланные уведомления, запуски навыков, снапшоты, действия агента, серии аптайма. Идемпотентность по `(instance, seq)`; `instance` — случайный id установки, чтобы несколько серверов одного ID суммировались, а не перезаписывали друг друга. Никаких имён приложений, содержимого, скриншотов, IP (кроме транспортного уровня). Последний пакет виден в панели как есть («Show what was sent»).
- **`internal/integrations`** — `MOLO_INTEGRATIONS=off` выключает все сервисы мейнтейнера: hub (статистика, каталог, достижения, атрибуция поддержки), molo-relay, hosted relay mesh ([mesh.md](mesh.md) §5) и проверку обновлений; `MOLO_IDENTITY` при этом игнорируется, ID не генерируется. **Web Push остаётся**: он идёт от сервера напрямую в push-сервис браузера (Mozilla, Google, Apple), а не на наши серверы; так же UnifiedPush — его дистрибьютор выбирает пользователь. Без relay push в нативные приложения есть только на Android через UnifiedPush; iOS видит уведомления лишь при открытом приложении.
- **molo-hub — отдельный репозиторий**, не часть molo-relay: relay обещает «не знает пользователей и видит только шифротекст», а hub по определению хранит прогресс по ID и принимает webhooks merchant of record. В одном сервисе push-маршруты связались бы с Molo ID — это ломает модель угроз relay, privacy policy и минимизацию данных. Ключи тоже разные: маршруты relay подписываются отдельным случайным ключом сервера, не ключом Molo ID.

## 9. Что записать в holtdroid, когда начнётся извлечение

Сейчас holtdroid не правим. В момент фазы E и последующих изменений нужны:

- `design/decisions.md` (номера — следующие свободные после `git fetch`, с пропуском занятых):
  1. публичные Go-пакеты и политика совместимости для них (уточняет #211: минорный тег + CHANGELOG для breaking, apidiff в CI, запрет `internal`-типов в сигнатурах);
  2. один модуль без `pkg/` и без вложенного `sdk`-модуля — почему;
  3. Device как опциональное расширение Provider-контракта; источник истины — провайдер; emulator/physical отвечают unsupported (развивает #207/#208);
  4. agent device mode: сессия без APK, `Resume`, без правки home;
  5. `contract.Version` и проверка версии агента/провайдера;
  6. пакет `@holtdroid/device-screen`, исходники в Go-модуле той же версии, без npm (сделано, #230);
  7. `doctor` как публичная библиотека и подкоманда holtdroid;
  8. внешние потребители (Molo) — что holtdroid обещает им и чего нет.
- `design/contracts.md`: раздел «Public Go packages» (список, политика), Provider → Devices, Agent → device mode, notifications, IME, `ContractVersion`; путь `internal/contract` → `contract` во всей таблице.
- `design/architecture.md`: раскладка с публичными пакетами, граф зависимостей.
- `design/roadmap.md`, `design/status.md`: фаза извлечения и её пункты.
- `AGENTS.md`: Repository layout (публичные пути), Hard rule «Every cross-service call goes through a contract in `internal/contract`» → `contract`; новое правило про стабильность публичных пакетов и CHANGELOG; `make apidiff` в Commands.
- `CHANGELOG.md` (новый), `README.md` (раздел «Use as a library»), публичный сайт `docs/` — страница для авторов провайдеров и потребителей библиотеки.
