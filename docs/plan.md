# Molo: план разработки

Статус: план, 2026-12-03. Заменяет «Holtdroid Personal: план разработки (после ревью и решений мейнтейнера)». Связанные документы: [architecture.md](architecture.md) — отдельный репозиторий поверх holtdroid; [mcp.md](mcp.md) — MCP, агенты и навыки; [monetization.md](monetization.md) — модель поддержки проекта (в части ключей сторонника устарел, действует §8 этого плана).

**Molo** — постоянные Android-устройства на собственном сервере, доступные с телефона, планшета и из браузера. Прежде всего это **инструмент разработчика**: удалённые тестовые устройства, отладка, MCP для AI-агентов. Второй, честно названный сценарий — личное удалённое устройство. Сервер и web-панель — **отдельный репозиторий `molo`**, который импортирует open-source holtdroid как Go-библиотеку через его публичные пакеты и запускает его образы сессии без изменений; не редакция внутри holtdroid и не форк. Нативные приложения в сторах называются **«Molo — Remote Device»**. Талисман — капля молока по имени Molo.

## 1. Принятые решения

Решения мейнтейнера от 2026-12-03. Где новое решение расходится со старым, действует новое.

1. **Позиционирование: сначала инструмент разработчика.** *(Заменяет прежний п. 1 «главный сценарий — потребительский».)* Листинг и сайт — «self-hosted remote test devices»; личное использование — второй честный сценарий, его не прячем и не раздуваем. Из прежнего решения остаётся: BYO GApps, GNSS HAL (реальная геопозиция телефона не помечается как mock), HAL сенсоров и надёжность уведомлений — в P3; microG (signature spoofing в собственной сборке) — P3b; приложение не выдаёт себя за то, чем не является (Apple 2.3.1); Play Integrity закрывает банки и Wallet, говорим это прямо. Для неразработчиков — однострочный установщик для VPS (Docker, модули ядра, compose, `doctor`), позже 1-click-образы для маркетплейсов Hetzner и DO.
2. **Аккаунты разработчиков уже есть.** Закладываем календарь на ревью. Closed test 12×14 нужен, только если Google-аккаунт личный и создан после ноября 2023.
3. **Ubuntu и Debian поддерживаются с P1.** `doctor` проверяет binderfs. Если её нет, но есть `binder_linux` с параметром `devices=`, provider-docker пробрасывает фиксированные `/dev/{binder,hwbinder,vndbinder}` (правка в `internal/session/devices.go`, +1 ew в P1). В документации рекомендуем Ubuntu.
4. **Режим по умолчанию — eco always-on.** Двухнедельный soak в P0 обязателен. Ориентир: около 1 ГБ RAM на устройство плюс 1 ГБ на хост, то есть 4 ГБ — 2–3 устройства.
5. **Клиенты: нативный UI (SwiftUI, Jetpack Compose) и общее ядро на Kotlin Multiplatform.** В ядре: протокол (управляющие сообщения scrcpy, синхронизация IME, поток активности агента), pairing и подпись запросов, расшифровка RFC 8291, список серверов, deep links, клиент API из OpenAPI. Нативно: декодирование и рендер видео, камера, клавиатура, виджеты, NSE. Первым идёт Android-клиент. Не gomobile (Go-рантайм в NSE с лимитом 24 МБ и в виджетах, слабый interop со Swift), не Flutter/RN (нужен нативный UI и честная системная клавиатура). Экономия около 3–4 ew на P5+P6.
6. **Название — Molo.** *(Закрывает прежний п. 6.)* Open-source движок и его сайт остаются holtdroid; продукт, его сервер, web-панель и приложения — Molo, в сторах «Molo — Remote Device». Проверка доменов и баз USPTO/EUIPO по классам 9, 38, 42 — до подачи в сторы (шорт-лист и запасной вариант Kefi — в `names.md`).
7. **Push relay — отдельный репозиторий `molo-relay`.** Go-сервис мейнтейнера, APNs/FCM, видит только шифротекст. Больше не подкоманда `holtdroid relay`.
8. **Рискованные возможности не попадают в нативные приложения.** Фейковая геопозиция, Frida, сырой adb shell, сетевые правила (VPN-локации, MITM, DNS), камера из файла — только web-панель и MCP. Нативные приложения пробрасывают лишь **реальные** входы телефона (камера, микрофон, геопозиция, датчики движения), только когда пользователь их включил, и с индикатором. Сервер отказывает в этих возможностях учётным данным pairing-клиентов. Матрица — раздел 9.
9. **MCP — четыре инструмента** `molo_look`, `molo_do`, `molo_skill`, `molo_help`; заметки агента видны вживую в приложении и web; Frida + CDP для браузеров и WebView; JS-навыки, которые агент пишет и повторяет без LLM. Подробно — [mcp.md](mcp.md), кратко — раздел 7.
10. **В нативных приложениях нет ни поддержки, ни достижений.** Ни IAP, ни напоминаний, ни ссылок на оплату или на страницу поддержки, ни страницы достижений — чистое ревью, нет вопросов по Apple 3.1.1 / 3.1.3(b) / 4.10 и нет комиссии стора. Достижения и поддержка — только в self-hosted web-панели. Кратко — раздел 8.
11. **Режимы пересылки уведомлений** на каждое устройство: «Уведомления телефона» / «Только в шторке Molo» / «Оба» / «Выкл.», плюс «шторка устройства» внутри приложения.
12. **Molo — отдельный репозиторий, holtdroid — библиотека.** *(Заменяет прежнее «Molo строится внутри holtdroid как редакция `edition: molo`».)* Molo импортирует публичные Go-пакеты holtdroid (`contract`, `session`, `provider/docker`, `mcpfmt`, `secrets`, `storage`, `telemetry`, `agentproxy`, `doctor`, …), запускает образы `holtdroid-session` и `holtdroid-redroid` без изменений и говорит с агентом только по контракту Agent. Логика устройства (Device, снапшоты, режимы питания, device mode агента) живёт в holtdroid — она пригодится и командному порталу holtdroid. Перед P1 в holtdroid идёт фаза E «Извлечение». Подробно — [architecture.md](architecture.md).
13. **Всё бесплатно, ключей сторонника нет.** *(Заменяет тиры $1.99 / $4.99 / $14.99 и Ed25519-ключи, вставляемые в настройки.)* Вместо них — Molo ID, страница достижений в духе Steam и ненавязчивая страница поддержки (раздел 8).
14. **Molo ID и `molo-hub`.** При создании сервера генерируется 12-словная фраза BIP39 → Ed25519-ключ, публичный ID `molo1…` (bech32m). Сервер подписанными запросами шлёт в `molo-hub` мейнтейнера обезличенные счётчики; достижения открываются на hub. `molo-hub` — отдельный репозиторий, не часть `molo-relay` (relay не должен знать никаких ID).
15. **Переменные окружения.** `MOLO_IDENTITY` — фраза литералом или ссылкой (`file:/run/secrets/molo-id`, `openbao:…`), тогда ключ в панели только для чтения («Set by environment»). `MOLO_INTEGRATIONS=off` выключает все сервисы мейнтейнера — hub, relay и проверку обновлений; `MOLO_IDENTITY` при этом игнорируется. Web Push и UnifiedPush остаются, потому что идут не через наши серверы. Подробно — [achievements.md](achievements.md) §5.

## 2. Репозитории

| Репозиторий | Что в нём |
|---|---|
| `holtdroid` | Open-source движок и библиотека: публичные Go-пакеты (`contract`, `session`, `provider/docker`, `mcpfmt`, `secrets`, `storage`, `telemetry`, `agentproxy`, `doctor`, `provider/fake`), образ `holtdroid-session` (agent + adb + scrcpy + frida), Device-операции и device mode агента, npm-пакет `@holtdroid/device-screen`. Apache-2.0. Про Molo не знает |
| `holtdroid-redroid` | Гостевой образ: `16-lite`, HAL сенсоров, камеры, позже GNSS и vibrator, btrfs-монтирование в init |
| `molo` | Этот репозиторий: сервер `molo` (`cmd/molo`: server, provider, doctor, identity), BFF, auth owner, pairing, MCP `molo_*`, уведомления, Molo ID и клиент hub, web-панель, `deploy/compose.yaml`; план, дизайн, решения |
| `molo-apps` | Нативные клиенты: KMP-ядро, `androidApp` (Compose), `iosApp` (SwiftUI); клиент API генерируется из OpenAPI сервера molo |
| `molo-relay` | Push relay мейнтейнера: APNs/FCM, routes, подпись запросов отдельным Ed25519-ключом сервера, fair-use лимиты, метрики; видит только шифротекст и не знает Molo ID |
| `molo-hub` | Сервис мейнтейнера: Molo ID (только публичные ключи), приём обезличенных счётчиков, правила и каталог достижений, редкость, слияние ID, webhooks merchant of record для достижений поддержки |
| `molo-bridge` | Kotlin priv-app в госте: IME, NotificationListener, DocumentsProvider и перехват пикеров, share target, установщик |

Правило из AGENTS.md holtdroid сохраняется и становится проще: в holtdroid нет ни `if molo`, ни `edition`. Разница задаётся контрактом (Device vs Session) и тем, что Molo — другой потребитель библиотеки.

## 3. Короткий вердикт

Строим отдельный репозиторий `molo` поверх holtdroid как библиотеки: общие части (контракты, session spec, provider-docker, агент в образе, форматтеры MCP, прокси к агенту, плеер экрана) живут в holtdroid и выносятся в публичные пакеты; продуктовое (BFF, auth owner, pairing, MCP-инструменты Molo, уведомления, Molo ID, достижения, web-панель) — в molo.

**На сервере уже есть примерно 55–65%:** `provider-docker`, `internal/session`; агент со scrcpy-видео и Opus-звуком, камерой, микрофоном, GPS, буфером обмена; passkeys и recovery из `internal/users`; токены со scope; MCP; SQLite с Litestream.

**Клиентской стороны почти нет:** нативные клиенты, Bridge, HAL сенсоров, push и relay.

Почти всё недостающее на сервере пригодится и командному порталу holtdroid: постоянные устройства, IME, сенсоры, inbox уведомлений, снапшоты, поток активности агента.

**Порядок выхода:** web, затем Play, iOS последним. Категория — Developer Tools.

## 4. Архитектура

```
VPS (docker compose, molo/deploy/compose.yaml)
├─ molo server         — наружу :443 (внутри :8443, без root), без docker.sock; auth owner, pairing, Devices
│                        (кэш), снапшоты (через provider), Web Push, клиенты relay и hub, MCP + активность
│                        агента, web-панель Molo, sqlite, WebRTC-терминатор (P7)
├─ molo provider       — тот же образ molo, другая подкоманда; docker.sock, только внутренняя сеть;
│                        holtdroid provider/docker как библиотека: Device, storage-helper, reconcile;
│                        restart: unless-stopped
└─ на устройство: [sing-box (опц.)] ← android (holtdroid-redroid:16-lite) ← agent (holtdroid-session:vX.Y.Z,
                  тег = версия holtdroid в go.mod molo; frida лениво); /data = btrfs-subvolume в sparse
                  device.img; molo-bridge — priv-app в образе
molo-relay (мейнтейнер, relay.example.dev): APNs/FCM, только шифротекст
molo-hub   (мейнтейнер, hub.example.dev): Molo ID, счётчики, достижения, атрибуция поддержки
Клиенты: web-панель (PWA), Android (Kotlin), iOS (Swift); общее ядро KMP (molo-apps)
```

**Два контейнера, а не один процесс.** В одном процессе код, смотрящий в интернет, держал бы `docker.sock`, то есть root на хосте. Граница безопасности — контракт Provider по HTTP. All-in-one (`molo dev` с `provider/fake`) — только для локальной разработки.

**Переиспользуем из holtdroid** (после фазы E — через публичные пакеты, см. [architecture.md](architecture.md) §4):
- `provider/docker` (#207/#208: непривилегированный режим без NRI, `apparmor=unconfined`, `/dev/loop-control`), `session`, `contract` (+ `contract/conformance`), `vpn`, `hostinfo`;
- агент целиком — как образ `holtdroid-session` (scrcpy, камера, микрофон, буфер обмена, launcher, appdata, `images/session/{Geo,Mic,Clip}.java`, `frida/agent.ts`); Molo его не импортирует;
- `mcpfmt`, `agentproxy`, `secrets`, `storage` (экспорт в S3), `audit`, `telemetry`, `apk`, `doctor`, `provider/fake`;
- web: `@holtdroid/device-screen` (scrcpy-плеер, ввод, звук, типы Agent API) из npm.

**Пишем в molo заново** (в holtdroid это часть монолита `internal/api` и останется внутренним): BFF и UI API, auth owner поверх `go-webauthn` (идеи из `internal/users`), MCP-токены `mo_…`, MCP-инструменты `molo_*`, pairing (по модели enrollment из `internal/contract/control`), sqlite-схема (goose, sqlc, Litestream), web-панель.

**Новое в holtdroid** (делается там, Molo потребляет):
- **Ресурс Device** рядом с Session: `id, name, imageTag, mode (always-on|on-demand|scheduled), quota, state, snapshots`. Каждый запуск контейнера — Run этого Device.
  - В `contract/provider.go`: опциональное расширение `Capabilities.Devices`, `PUT/GET/DELETE /v1/devices/{id}` и `start|stop|snapshot|restore|export|import|update`.
  - Источник истины — provider (лейблы и volume); molo server держит кэш в sqlite, режим `memory` работает.
  - Обновить `design/contracts.md`, добавить conformance-тест. Провайдер emulator (k8s) поначалу отвечает `ErrUnsupported`.
  - `contract.Version` и проверка версии агента и провайдера сервером Molo.
- **Агент в «device mode».** APK не нужен, home не трогаем, семантика всегда `Resume`. Frida — в образе, но лениво и только внутри гостя (см. [mcp.md](mcp.md) §4). Сейчас мешают:
  - `CreateSession.ArtifactRef/Package minLength:1` (`internal/contract/types.go:165-166`);
  - установка APK с watch в `agent.go`;
  - правка home в `redroid.go`;
  - удаление volume при Delete (`docker.go`, volume `holtdroid-data-<id>` около строки 849);
  - reaper в `internal/api/run.go` удаляет сессии; в Molo своего reaper нет — планировщик режимов питания только останавливает Run.
- **`doctor`** — публичная библиотека holtdroid (preflight: тип виртуализации, binder/binderfs, модуль btrfs, loop, userfaultfd, cgroup v2, steal time, диск, reflink) и подкоманды `holtdroid doctor` и `molo doctor` (последняя добавляет порты, DNS, autocert).

**Новое в molo:**
- **Установка приложений без sources:** файл из клиента → Bridge/`PackageInstaller` → системный диалог в госте; плюс `adb install` через аутентифицированный прокси (только web и MCP).
- **`auth: owner`** — собственная реализация в `molo/internal/owner` (раздел 5.5).
- **Профиль возможностей Molo** вместо прежнего edition-профиля: в molo просто нет recordings, sources, vpn-follow, webdriver, ssh-gateway и аудит-UI; MITM, DNS-правила, VPN-локации и Frida доступны только из web-панели и MCP по флагам. Прокси к агенту — `agentproxy` holtdroid с allowlist маршрутов «нативный клиент / web / MCP» в `molo/internal/proxy`. Web-панель — отдельное приложение `molo/web` на `@holtdroid/device-screen`.
- **Поток активности агента** — контракт molo `GET /api/v1/devices/{id}/activity` (SSE), см. [mcp.md](mcp.md) §3; низкоуровневые события ввода приходят от агента по контракту Agent.
- **Molo ID, достижения и поддержка** — `internal/identity`, `internal/hub`, `internal/integrations`, страницы «Достижения» и «Поддержать» в web (раздел 8).
- **В `holtdroid-redroid`:** вариант `16-lite` (64-bit, без ndk_translation и Mesa, лишние пакеты вырезаны), набор пакетов DocumentsUI, Gallery, Contacts; dexopt `speed-profile` вместо `skip`; btrfs в init с `LO_FLAGS_AUTOCLEAR`; HAL сенсоров, фронтальная камера, позже vibrator и GNSS HAL.

**Почему отдельный репозиторий, а не редакция и не форк.** Ценность в agent, session, provider-docker, прокси и форматтерах MCP — они остаются в holtdroid и выносятся в публичные пакеты, так что дрейфа форка нет (#207 писался, чтобы провайдеры не дрейфовали). Продуктовое (сторы, Molo ID, hub, достижения, свой UX) не тянет в holtdroid `edition`-флаги и не попадает под «каждый коммит в `main` деплоится». Цена — фаза E и дисциплина версий: Molo пинит тег holtdroid, образ сессии того же тега и `@holtdroid/device-screen` той же версии. Подробно — [architecture.md](architecture.md).

## 5. Ключевые технические решения

### 5.1 Рантайм на VPS

KVM/Xen-HVM без nested virtualization: Hetzner (включая CAX), DO, OVH, Vultr, AWS, Oracle A1.
- Не работает: LXC, OpenVZ, Docker Desktop, OrbStack, WSL2.
- Ubuntu 22.04/24.04: binder в `linux-modules-extra`, ставим метапакет под flavour ядра; `doctor` запускается при загрузке systemd-юнитом.
- Debian 12/13 собран без `CONFIG_ANDROID_BINDERFS` (по конфигам salsa, на живой машине не проверено) — режим фиксированных `/dev/binder*` с P1 (решение 3).
- Рекомендуем arm64-хосты (нативные приложения без `libndk_translation`), ядро с 4K-страницами (Ampere, Graviton).
- **Oracle Always Free** отбирает инстансы, простаивающие 7 дней (CPU p95 < 20%); eco-устройство под это подпадает. Бесплатный тариф как основной не обещаем.

### 5.2 Лёгкий быстрый гость

`holtdroid-redroid:16-lite`, цель около 600–700 МБ (оценка). Холодный старт 5–11 с измерен на хостах с GPU; на VPS с программным рендерингом ожидаем 15–30 с (мерим в P0). Постоянный `/data` убирает first-boot setup. `speed-profile` замедляет первые установки и первый день: фоновый dexopt ждёт idle + charging, батарею эмулируем как заряжающуюся.

### 5.3 Режимы питания

- **always-on eco** (дефолт): без зрителя экран выключен, энкодера нет; `cpu.weight` плюс мягкий `cpu.max` около 0.5 ядра через `ContainerUpdate` (0.25 рискует watchdog/ANR в system_server — проверить в soak); около 1 ГБ RAM; уведомления приходят.
- **on-demand**: контейнер остановлен, `/data` сохранён, 0 RAM; будится при подключении клиента, вызове MCP, запуске навыка или тапе по шорткату; опционально окна пробуждения каждые N минут на M минут.
- **scheduled**: cron-окна.
- `docker pause` + `memory.reclaim` («hibernate-lite») — только спайк. CRIU с binder не работает.
- **Перезапуски.** Restart policy у контейнеров устройства не используем: Android и agent делят netns через `NetworkMode: container:` (`docker.go:915,995`), и независимый рестарт ломает сеть. После ребута хоста always-on поднимает reconcile в provider (у provider — `unless-stopped`). Там же health и откат обновлений.

### 5.4 Хранилище и снапшоты

По умолчанию у устройства **sparse btrfs-образ** `device.img` в named volume, его loop-монтирует `/holtdroid-redroid-init` в android-контейнере (loop есть с #208, плюс `SYS_ADMIN` и `apparmor=unconfined`). Нужен модуль btrfs на хосте — проверить на всех целевых ядрах в P0.
- Снапшоты мгновенные (CoW), размер образа — жёсткая квота, `compress=zstd:1,discard=async` возвращает место хосту. Работает на штатном ext4.
- **Снапшот живого устройства:** `sync` в госте → `docker pause` (< 1 с) → read-only snapshot → unpause; crash-consistent.
- **Безопасность:** снапшоты в той же ФС, а у android-контейнера `SYS_ADMIN`; root в госте может их удалить. Локальный снапшот — откат, не бэкап. Снапшоты и restore делает storage-helper provider'а, не код в госте.
- Hardlink-снапшоты отклонены: SQLite пишет in-place, запись в общий inode портит все снапшоты.
- Запасные варианты: reflink, если ФС умеет; иначе stop + tar.zst с xattrs (медленно, UI говорит об этом).

**Защита диска** (ENOSPC на loop-файле переводит btrfs в read-only):
- `storage.reserve` = max(5 ГиБ, 10%) — запрещает новые снапшоты, импорт, обновления;
- `storage.critical` = 2 ГиБ — удаляет старые авто-снапшоты, затем sync и stop пишущих устройств, затем push;
- `storage.preallocate` — для тех, кто не хочет overcommit.

**Ретенция:** 7 daily + 4 weekly; ручные и pre-update закреплены. Освобождаемое место — через squota на ядрах 6.7+, иначе кэшируемый `btrfs filesystem du`.

**Restore** только на остановленном устройстве: `data` → `trash`, новый `data` из снапшота, trash удаляется асинхронно (restore можно отменить).

**Экспорт:** tar.zst, зашифрованный `age`, в файл или S3 через `internal/storage`; это же миграция между серверами. Расписание внешнего бэкапа — с первого релиза P2.

**Обновление образа:** pre-update снапшот → новый тег → health-gate 180 с → автоматический откат при провале. Downgrade на существующий `/data` запрещён.

### 5.5 Auth

`auth: owner` — своя реализация поверх `go-webauthn` в `molo/internal/owner` (идеи и тесты — из `internal/users` holtdroid, который остаётся внутренним): один владелец, без инвайтов и ролей, first-admin link в логах.
- **Браузер:** passkey (нужен домен, RP ID не может быть IP) и запасной пароль с argon2id; rate limit на `x/time/rate`; восстановление — `molo owner recover`.
- **Нативные клиенты — pairing**, не passkeys (Associated Domains и assetlinks невозможны для чужих доменов):
  - QR из web: URL, одноразовый код на 5 минут, пин SPKI ключа (не листового сертификата: autocert перевыпускает каждые 60–90 дней); нужен сценарий смены ключа;
  - второй путь — ASWebAuthenticationSession / Custom Tab (работает ли passkey на произвольном домене — спайк);
  - ключ P-256 в Secure Enclave / Keystore, в keychain access group, общей с NSE и виджетом;
  - JWT на 15 минут, привязанный к ключу (DPoP-семантика), без refresh: клиент заново подписывает challenge;
  - **отзыв:** новый токен не выдаётся сразу, выданный живёт до 15 минут; открытые WS/WebRTC-сессии клиента api рвёт принудительно;
  - у учётных данных pairing-клиента нет capabilities `location`, `network`, `frida`, `adb`, `web.eval`, `camera` (решение 8).
- **MCP:** токены `mo_…` (развитие `hd_`, #197) с capabilities и allowlist устройств ([mcp.md](mcp.md) §6).
- **TLS:** встроенный `autocert` по умолчанию (TLS-ALPN-01 на :443, внутри — непривилегированный порт) или `tls.mode: off` за своим прокси. Relay-туннель для NAT — позже.

### 5.6 Клиент: ввод и вывод

- **Клавиатура.** Гостевой IME в molo-bridge зеркалирует состояние редактора (EditorInfo, composing, selection) с seq-версиями. Клиенты: iOS `UITextInput`, Android `InputConnection`, web `EditContext` в Chromium, в Safari и Firefox — скрытая textarea с composition-событиями. Работают автокоррект, CJK, диктовка, AutoFill. Высота клавиатуры уходит в insets гостя (`adjustResize`, спайк). Главная UX-фича; заодно закрывает пробел #34 командной редакции.
- **Экран.** `wm size` + `wm density` по размеру клиента, 1 pt ≈ 1 dp, debounce и шаг 16 px; спайк 0.5 ew. Несколько зрителей — «последний подключившийся задаёт размер» (в decisions). Смена класса phone/tablet — рестарт с новыми boot args. Виртуальный дисплей scrcpy 4.x — только исследование; сейчас закреплены scrcpy-server 3.3.3 и Tango `@yume-chan/scrcpy` 2.3.0 (#34), нативным клиентам Tango не нужен.
- **Тач.** Мультитач scrcpy есть. iOS — `preferredScreenEdgesDeferringSystemGestures` (откладывает, но не отключает системные жесты) плюс кнопка «назад». Стилус — позже, через инжектор в Bridge.
- **Звук из гостя** — scrcpy Opus; в нативных клиентах с P5.
- **Камера.** HAL (#155) получает фронтальную камеру и lazy-open с запросом к клиенту. Uplink — H.264 из VideoToolbox/MediaCodec вместо JPEG. В нативных клиентах — только живая камера телефона; камера из файла — web и MCP.
- **Микрофон.** `Mic.java` есть; uplink на Opus, детект начала записи через `AudioRecordingCallback`.
- **Сенсоры.** AIDL-HAL `android.hardware.sensors` читает сокет `@holtdroid-sensors` по образцу камеры: акселерометр, гироскоп, магнитометр; fusion делает фреймворк. Поток стартует по `activate()`, без клиента — значения «в покое».
- **Пикеры.** Bridge перехватывает `GET_CONTENT`, `OPEN_DOCUMENT`, `PICK_IMAGES`, `IMAGE_CAPTURE`, `CREATE_DOCUMENT`: клиент открывает нативный пикер, файл стримится в `content://` Bridge; без клиента — системный пикер гостя. Перехват `PICK_IMAGES` у mainline MediaProvider — спайк; до него в MVP кнопка «отправить файл в Downloads».
- **Гео.** Нативные клиенты шлют **только реальные** фиксы телефона раз в секунду, пока на переднем плане, с индикатором. Симуляция (`Geo.java`, маршруты, карта) — только web-панель и MCP. Test provider ставит `isMock()`, поэтому в P3 — GNSS HAL.
- **Индикаторы.** Любой проброс камеры, микрофона, гео и датчиков движения включается действием пользователя, на сессию, с видимым индикатором и переключателем (с оглядкой на Apple 4.7.2–4.7.3).
- **Транспорт.** MVP — существующий WS/scrcpy. Затем WebRTC: **pion в api**, не в агенте (агент отдаёт H.264/Opus и ввод по внутреннему WS, api держит один UDP-порт плюс ICE-TCP на хост; в агенте понадобился бы порт на каждое устройство в чужом netns). Data channels для ввода и сенсоров, AEC на клиенте, WS — fallback. ABR: патч scrcpy-server или ступенчатый перезапуск энкодера.

### 5.7 Уведомления

- **Захват.** `NotificationListenerService` в molo-bridge (публичный API), включается через `cmd notification allow_listener` при первой загрузке; reply через RemoteInput работает штатно. Root-хелпер `Notif.java` — только для прототипа.
- **Шифрование.** Единственный энкодер — **RFC 8291 (aes128gcm)**: годится для Web Push, relay и UnifiedPush. (HPKE в stdlib Go 1.27 есть, но не берём.)
- **Путь:** Bridge → агент (SSE `GET /v1/notifications`) → api (inbox, последние 500 на устройство) → подписки `webpush`, `relay`, `unifiedpush`.
- **molo-relay** хранит `routeId → {платформа, токен APNs/FCM (зашифрован на диске), публичный Ed25519-ключ сервера}`. Сервер подписывает запросы своим Ed25519-ключом (TOFU при первой регистрации маршрута); секретов маршрутов в БД relay нет. Содержимого не видит. Подробно — README molo-relay.
  - iOS: расшифровка в Notification Service Extension, alert-push с `mutable-content`.
  - Android: FCM data message, high priority только для видимых уведомлений; на Android 13+ нужен `POST_NOTIFICATIONS`.
  - Шифротекст ≤ 2 900 байт (≈ 2.7 КБ открытого текста; лимит APNs/FCM — 4 КБ), без картинок: только хэши, иконки клиент берёт из кэша.
  - Лимиты fair use одинаковые для всех серверов, без платных уровней.
- **Режимы на устройство** (решение 11): «Уведомления телефона» (системные уведомления клиента), «Только в шторке Molo» (без системных уведомлений, видны в шторке устройства в приложении), «Оба», «Выкл.». **Шторка устройства** — список inbox в клиенте с reply и dismiss.
- **Действия.** Reply и dismiss в обе стороны; dismiss из гостя на телефон — best-effort (silent push на iOS троттлится).
- **«Даже в выключенном состоянии»** = «клиент закрыт», не «устройство остановлено».
- **Ограничение.** Без GMS/microG большинство приложений не получают FCM, пересылать нечего (кроме приложений со своим соединением). Ценность уведомлений зависит от BYO GApps (P3), говорим это пользователю.

### 5.8 Виджеты и шорткаты

- Виджеты v1: статус устройства (online, непрочитанные по приложениям), сетка запуска, кнопка питания. iOS — WidgetKit с App Intents, Android — Glance. Бюджет WidgetKit динамический, обновления best-effort. Зеркалирование гостевых виджетов откладываем (4–6 ew, риск модерации). Миниатюру экрана не делаем.
- Шорткаты: deep link `molo://s/<serverId>/d/<deviceId>/app/<pkg>` с локальными id, без хостнеймов. Сервер: `GET /v1/devices/{id}/apps` (иконки через `internal/apk`) и `POST .../launch`, который будит устройство и вызывает `launcher.go`. iOS — AppEntity, App Intents, ControlWidget; Android — pinned и dynamic shortcuts; PWA — `shortcuts` в манифесте.

### 5.9 Мульти-сервер

Источник истины — клиент: у каждого сервера свой pairing и ключ. `GET /api/v1/server` отдаёт стабильный `serverId`. Позже — синхронизация зашифрованного списка серверов через relay.

### 5.10 GApps и сторы приложений

- В наших образах GApps нет никогда. BYO: сервер пользователя по указанному им URL собирает локальный слой `FROM holtdroid-redroid:16`. Рабочая сборка MindTheGapps под 16 для redroid не проверена — недельный спайк до обещаний.
- Хелпер регистрации GSF ID; постоянный `/data` делает её одноразовой.
- F-Droid, Aurora, Obtainium, Accrescent — в один тап из официальных источников, ничего не предустановлено.
- microG — сборка AOSP с signature spoofing (+2–4 ew), P3b.

### 5.11 Без записи экрана

`recordings.enabled: false` принудительно, `/v1/recording` закрыт в прокси, FLAG_SECURE не обходим. Скриншоты агента по умолчанию не сохраняются.

## 6. Позиционирование и модерация

- **Имя.** «Molo — Remote Device». Без «droid» (Apple 2.3.10; DROID — марка Lucasfilm, 5.2.1). Сервер и сайт — holtdroid; web-панель Molo — без логотипа-робота (#127), с каплей Molo.
- **Формулировка.** «Self-hosted remote test devices: persistent devices on your own server, from phone, tablet or browser — native keyboard, sensors, camera, files, notifications, debugging and an MCP endpoint for AI agents. Also works as your personal remote device.»
- **Apple 4.2.7.** Строгие (a)–(e) применяются к зеркалу *конкретного ПО или сервиса*, не к *generic mirror* хоста; (e) «thin clients for cloud-based apps» убьёт листинг. Клиент выглядит как Jump Desktop, Windows App, UTM Remote: удалённый экран машины, которую пользователь держит или арендует.
  - Клиент ничего не исполняет локально (2.5.2). Andarium, по сообщениям прессы, сняли 2026-11-20 примерно через 32 часа как «Android emulator» (формулировка Apple не подтверждена; там был локальный запуск).
  - Аргумент за generic mirror: клиент подключается и к физическому телефону через provider-physical.
  - Hardware (камера, мик, гео, датчики) — только реальные входы, по действию пользователя, с индикатором (4.7.2–4.7.3).
  - Рискованных функций в нативных клиентах нет вообще (решение 8), монетизации тоже (решение 10).
- **Словарь.** «remote test device», «install builds for testing», «your location». Никогда — «Android», «APK», «emulator», «cloud phone», «Google Play», «fake GPS», «location simulation», «run any app on iPhone». Вместо версии ОС — «Device image 16». Purpose strings — в духе developer tool.
- **Демо для ревью:**
  - постоянный демо-сервер (`review.example.dev`): одно «Review device», ночной откат из снапшота, ограниченный egress, без GApps; предустановлены test browser и sample-app с WebView и логами;
  - вход по паролю или QR, не по passkey;
  - видео 60–90 с: `docker compose up` → pairing → логи приложения → лента активности MCP-агента → проброс реальной камеры с индикатором;
  - на скриншотах нет гостевых Settings, чужих иконок, логотипа Play;
  - сервер живёт постоянно: каждый апдейт ревьюится заново.
- **Developer-функции в нативных клиентах с v1:** logcat и крэши (просмотр), лента активности агента с паузой, перехватом и стопом, подтверждения, запуск навыков, MCP-URL (токен создаётся в web), «send build to device» через пикер. WebView DevTools, adb shell, Frida, симуляция гео и сети, камера из файла — только web-панель и MCP. Без developer-функций ревьюер увидит «cloud phone».
- **Порядок релизов:** web + Web Push → Android-клиент в Play («Android» допустимо описательно, не в названии) → iOS (только с виджетами уровня устройства). Шорткаты на приложения и проброс камеры/мика в iOS — отдельными апдейтами.
- **Аккаунты.** Есть (решение 2). Apple — $99 в год. Календарь ревью — 3–6 недель.
- **Риски.** Репутация «серого» использования (санкционные банки, фермы, мультиаккаунты). Нет antidetect, рандомизации IMEI и fingerprint, обхода Play Integrity; нет контента про «гео-разлочку».

## 7. MCP и агенты (кратко)

Полный дизайн — [mcp.md](mcp.md).

- **Четыре инструмента:** `molo_look` (чтение: устройства, экран, веб, уведомления, логи, активность), `molo_do` (пакет шагов на одном устройстве с `observe`), `molo_skill` (навыки), `molo_help` (схемы, селекторы, плейбуки). Плоские схемы, каталог фильтруется по capabilities токена. Stateless Streamable HTTP, ответ не позже 50 с, долгие ожидания через `resume`/`approval`.
- **Единые селекторы** в стиле Playwright для нативного UI и DOM, без XPath.
- **Агент на виду:** `note` и `task` на каждом вызове; поток активности (SSE) рисует рябь касаний, рамки целей, баннер задачи и ленту в web и приложениях; владелец жмёт «Пауза», «Перехватить», «Стоп»; касание владельца прерывает пакет.
- **Браузеры и WebView:** CDP к Chrome напрямую; WebView-отладка включается фиксированным Frida-скриптом (APK не меняется). `web` и произвольная `frida` — разные capabilities; Frida-server только внутри гостя, ленивый запуск, переключатели на устройстве.
- **Навыки:** JS-файлы, которые агент пишет и повторяет без LLM (goja, без сети, секреты — непрозрачные дескрипторы); при поломке сообщают шаг, агент чинит. Расписания и триггеры включает только владелец.
- **Безопасность:** capabilities токенов (пресеты «Ассистент», «Только смотреть», «Разработчик» — последний только из web, 30 дней), подтверждения владельца для оплат и отправок, список запрета приложений, маскирование кодов, лимиты частоты, маркировка недоверенного текста, audit.
- **Оценка:** сервер и web ≈ 16 ew (14–17); нативные клиенты +1.5 ew каждый. Раскладка по фазам — раздел 10.

## 8. Поддержка, Molo ID и достижения (кратко)

Всё в Molo бесплатно и останется бесплатным (решение 13). Подробно: [achievements.md](achievements.md) — Molo ID, протокол hub, каталог, переменные окружения; [monetization.md](monetization.md) — страница Support, карточки, правила сторов.

- **В нативных приложениях — ничего:** ни IAP, ни ссылок на поддержку, ни страницы достижений (решение 10).
- **Molo ID.** При первом старте сервер генерирует 12 слов BIP39 → HKDF → Ed25519, публичный ID `molo1…` (bech32m). С `database: memory` и без `MOLO_IDENTITY` ID не создаётся, чтобы рестарты не плодили сирот в hub. В панели: ID, показ фразы после повторного входа, «Ввести ключ с другого сервера» с предложением объединить прогресс (hub переносит прогресс по документу, подписанному обоими ключами; слияние необратимо). Если задан `MOLO_IDENTITY` — замок и «Set by environment», смена недоступна; влить другой ID в текущий можно.
- **molo-hub.** Сервер раз в сутки (и досрочно, когда admin открывает «Достижения») шлёт подписанный пакет счётчиков по суточным корзинам UTC из фиксированного списка ключей: устройства созданы, устройство-дни онлайн, пересланные уведомления, запуски навыков, снапшоты, действия агента, стрики аптайма. Никогда — имена приложений, содержимое, скриншоты, IP сверх транспорта. Правила и каталог живут на hub, поэтому новые достижения появляются без обновления сервера; несколько серверов одного ID суммируются по `instanceId`.
- **Страница «Достижения»** в духе Steam: категории, сотни достижений со временем, процент редкости, прогресс-бары, скрытые достижения, даты получения.
- **Достижения поддержки:** «Поддержал один раз» и «Подписка на поддержку» с месячными ступенями стрика. Оплата — на сайте мейнтейнера через merchant of record (Polar / Lemon Squeezy / Paddle); в ссылку на checkout уходит только публичный Molo ID (по флажку), hub получает webhook и засчитывает достижение.
- **Страница «Поддержать»** — отдельная и ненавязчивая: разово или подпиской, с шутливым текстом «всё бесплатно и останется бесплатным, но мы будем безумно признательны». Без модалок и счётчиков дней; редкие закрываемые карточки — не чаще раза в 30 дней, только admin, «Don't show again» бесплатно, и не показываются тем, кто поддержал за последние 12 месяцев (monetization.md §4).
- **`MOLO_INTEGRATIONS=off`** выключает hub, relay и проверку обновлений. Страница достижений неактивна, с серой строкой вроде «Жаль, что вы отказались от этой чудесной функции»; страница поддержки становится абстрактной: без данных с наших серверов, просто ссылка на сайт. Web Push и UnifiedPush продолжают работать (идут не через нас); без relay push в нативные приложения есть только на Android через UnifiedPush, iOS видит уведомления лишь при открытом приложении.
- **Работа:** ≈ 6–7 ew всего (раскладка — achievements.md §10): сервис `molo-hub` (API, подписи, правила, редкость, слияние ID, экспорт и удаление, webhooks MoR) и каталог v1 ≈ 3 ew; в molo — `moloid`, `hub`, `integrations`, страницы «Достижения», «Поддержать» и настройки Molo ID ≈ 3.5 ew. Вынос `secrets` в публичный пакет holtdroid — в фазе E. Фаза P4b.

## 9. Матрица рискованных возможностей

Нативные клиенты получают только реальные входы телефона. Сервер отклоняет остальное для учётных данных pairing-клиентов, поэтому форк клиента не получит эти возможности без отдельного токена из web-панели.

| Возможность | Нативное приложение (iOS/Android) | Web-панель | MCP (флаг) |
|---|---|---|---|
| Экран, касания, клавиатура владельца | да | да | – |
| Касания и жесты агента; UI-дерево и скриншоты | – | – | да (`input`, `screen`) |
| Лента активности, пауза, перехват, стоп, подтверждения | да | да | – |
| Реальная камера телефона / вебки | да (по включению, с индикатором; P7) | да | – |
| Реальный микрофон | да (по включению, с индикатором) | да | – |
| Реальная геопозиция телефона | да (по включению, с индикатором) | да | – |
| Реальные датчики движения | да (по включению, с индикатором; P7) | – | – |
| Фейковая / симулированная геопозиция, маршруты | **нет** | да | да (`location`) |
| Камера из файла (картинка, видео, баркод) | **нет** | да | да (`camera`) |
| VPN-локации, сетевые профили | **нет** | да | да (`network`) |
| MITM- и DNS-правила | **нет** | да | да (`network`) |
| WebView DevTools (фиксированный скрипт) и CDP | **нет** | да | да (`web`) |
| Произвольный JS в странице | **нет** | да (консоль DevTools) | да (`web.eval`) |
| Произвольные Frida-скрипты | **нет** | да | да (`frida`) |
| Сырой adb shell | **нет** | да | да (`adb`) |
| logcat, крэши | только просмотр | да | да (`dev`) |
| Буфер обмена | да | да | да (`input`) |
| Файл в медиатеку | да («Поделиться») | да | да (`files`) |
| Установка сборки из файла | да (пикер) | да | да (`apps`) |
| Навыки: запуск / код / расписание | запуск, просмотр кода, вкл/выкл расписания | всё | запуск и запись; расписание только предложить |
| Секреты навыков (ввод значений) | **нет** | да | нет |
| Поддержка, достижения, Molo ID | **нет** | да | – |

## 10. План по фазам

| Фаза | Цель и состав | ew | Готово, когда |
|---|---|---|---|
| **P0. Спайки** | binder и btrfs на Hetzner x86/CAX, DO, OVH, Oracle A1, AWS Graviton; btrfs loop в redroid-контейнере; `wm size` live-resize; NotificationListener в priv-app на 16; passkey в ASWebAuthenticationSession/Custom Tab; MindTheGapps на 16; двухнедельный soak eco (RAM, логи, диск, watchdog при `cpu.max`) — календарь, не усилия; idle RAM/CPU; загрузка без GPU | 2.5 | По каждому пункту go/no-go и запись в `design/decisions.md` |
| **E. Извлечение в holtdroid** | В репозитории holtdroid: публичные пакеты волны 1 (`contract` без SSH-gateway, `session` без импорта агента, `provider/docker`, `vpn`, `hostinfo`, `secrets`, `storage`, `telemetry`, `audit`, `mcpfmt`, `apk`, новые `agentproxy`, `doctor`, `contract/conformance`, `provider/fake`), `contract.Version`, CHANGELOG и политика совместимости, `apidiff` и проверка сигнатур в CI, bun-workspace и npm-пакет `@holtdroid/device-screen`, записи в decisions/contracts/AGENTS.md. В molo: скелет репозитория, `go.work`-разработка, CI с проверкой пинов | 3–4 | Molo собирается против тега holtdroid с `GOWORK=off`; портал holtdroid работает на `@holtdroid/device-screen`; `make check` зелёный в обоих |
| **P1. MVP: сервер + web + MCP** | В holtdroid: Device в контракте и provider-docker с reconcile, агент без APK (device mode), legacy binder для Debian (+1). В molo: BFF и UI API, свой sqlite, установка сборок через клиент, режимы питания, `auth: owner` (своя реализация, +1), allowlist маршрутов поверх `agentproxy`, отдельная web-панель на `@holtdroid/device-screen` (+1), `deploy/compose.yaml`, `molo doctor`, autocert. MCP на Device: `molo_look`/`molo_do`/`molo_help`, селекторы, ввод через scrcpy и IME, capabilities, поток активности и оверлей в web, пауза/перехват/стоп (≈ 7) | 19–21 | На чистом Ubuntu/Debian VPS: `docker compose up` → passkey → устройство переживает рестарт хоста; on-demand будится при подключении и вызове MCP; агент виден в ленте; `make check` зелёный |
| **P2. Хранилище** | btrfs-образ, снапшоты, restore, ретенция, защита диска, экспорт/импорт с age и по расписанию, fallback tar.zst, update с health-gate | 5–6 | Заполнение диска до critical не ломает ФС; откат после неудачного апдейта автоматический |
| **P2b. Агент** | Навыки целиком (`molo_skill`, рантайм, обратный канал, версии, починка, секреты, баркоды), Frida и WebView в образе, подтверждения в web, список запрета приложений | ≈ 7 | Агент пишет навык, навык повторяется без LLM, поломка указывает шаг; подтверждение оплаты приходит владельцу |
| **P3. Гость** | `16-lite`, набор пакетов, `speed-profile`, molo-bridge (IME + NotificationListener + пикеры + установщик), BYO GApps и стор-пикер, GNSS HAL, HAL сенсоров, надёжность уведомлений | 11–13 | В web работают CJK и автокоррект; системный пикер отдаёт файл клиента; реальная гео не `isMock()` |
| **P3b. microG** | Сборка AOSP с signature spoofing | 2–4 | По спросу, после P3 |
| **P4. Уведомления** | inbox, Web Push (VAPID), RFC 8291, `molo-relay` (APNs/FCM, routes, подпись Ed25519, fair-use лимиты; ≈ 3 ew в отдельном репозитории), UnifiedPush; `notify()` навыков, push подтверждений, триггеры по уведомлениям, планировщик (≈ 2) | 7–8 | Сообщение в госте → push на телефон с закрытым клиентом; relay видит только шифротекст |
| **P4b. Molo ID, hub, достижения** | `molo-hub` (отдельный репозиторий: подписанные запросы, счётчики, правила и каталог, редкость, слияние ID, webhooks merchant of record, privacy policy; ≈ 2–2.5); каталог v1 (≈ 0.5); в molo — Molo ID (BIP39, bech32m, `MOLO_IDENTITY`), суточные корзины счётчиков, `MOLO_INTEGRATIONS=off`, страницы «Достижения» и «Поддержать», импорт ключа и слияние прогресса (≈ 3.5) | 6–7 | Два сервера с одной фразой суммируют прогресс; оплата на сайте открывает достижение поддержки; при `MOLO_INTEGRATIONS=off` ни одного запроса к hub и relay |
| **P5. Android-клиент + Play** | KMP-ядро, MediaCodec, звук, тач, IME, реальные камера/мик/гео, пикеры, developer-панели (logcat, крэши, MCP-URL), лента активности, подтверждения и навыки (≈ 1.5), режимы уведомлений и шторка устройства, мульти-сервер, pairing, push, виджеты, шорткаты; метаданные, Data safety, closed test. Без IAP | 10–12 | Опубликован в Play |
| **P6. iOS-клиент + App Store** | То же на Swift поверх KMP + NSE, WidgetKit, App Intents (агентская часть ≈ 1.5); демо-сервер; метаданные, privacy policy relay. v1 без шорткатов на приложения и без камеры/мика. Без IAP | 10–12 | Прошёл ревью |
| **P7. Fidelity** | HAL сенсоров на клиентах, фронтальная камера, uplink H.264/Opus, WebRTC в api + ABR, vibrator HAL, богатый буфер обмена; iOS-апдейты с камерой и шорткатами | 10–14 | На LTE задержка 60–120 мс; работают приложения с сенсорами |
| **P8. Опционально** | relay-туннель для NAT, синхронизация списка серверов, hibernate-lite, KSM, зеркальные виджеты | 6–12 | По спросу |
| **P9. Позже: лаунчер, системный UI, звонки** | Molo Home в molo-bridge, тема системы оверлеями, скрытые бары и своя шторка/QS в клиентах, нативный домашний экран в клиентах, media/будильники/тосты; звонки — этап 1 (детекция + push + ответ/отклонение), этап 2 после P7 и GApps (дуплекс, захват голоса, Android full-screen, web). CallKit на iOS — отдельным решением. Подробно — [launcher-and-calls.md](launcher-and-calls.md) | 7–9 + 12–16 | Спайки (бары на 16, crop стрима, Telecom в lite-образе, захват голоса собеседника) дали go |

P2b можно перенести после P4, если MCP с оверлеем нужен в первом публичном релизе, а навыки подождут — тогда `notify` и расписание сразу работают по-настоящему.

**Отказ от покупок в приложениях** убирает из P5/P6 StoreKit/Play Billing, восстановление покупок, серверную проверку чеков и связанные итерации ревью (≈ 1–1.5 ew на клиент относительно варианта с IAP) — в оценках выше их уже нет (P5 и P6 — по 10–12 ew). Ключей сторонника тоже нет (−1 ew из P4); взамен P4b — hub и достижения (6–7 ew).

**Отдельный репозиторий** стоит ≈ 5–6 ew сверху: фаза E (3–4) и +2 в P1 на свой BFF, auth owner и web-оболочку минус бывший edition-профиль. Плюс постоянная цена — поднимать тег holtdroid в molo и следить за CHANGELOG публичных пакетов.

**Итог:**
- MVP (P0, E, P1, P2) — web-панель с вечными устройствами, снапшотами и MCP с лентой активности — **≈ 30–33 ew**.
- С агентом и навыками (+P2b) — **≈ 37–40 ew**.
- До двух сторов (P0–P6, с E и P4b) — **≈ 81–92 ew** (прежний пересчёт 70–80 был до решения об отдельном репозитории и hub).
- С полной точностью ввода-вывода (P7) — **≈ 91–106 ew**. P3b, P8 и P9 — по спросу и на потом.

Это инженерные недели опытного специалиста в каждой области (Go, Kotlin, Swift, AOSP HAL). Одному мейнтейнеру — ещё 25–30% на интеграцию и итерации ревью (3–6 недель календаря). Плюс постоянная поддержка: пересборка гостевого образа под security-патчи, molo-relay и molo-hub, подъём версии holtdroid, ответы ревью на каждый апдейт.

## 11. Честные ограничения

- **Play Integrity.** Device integrity контейнер не пройдёт никогда. С мая 2025 на Android 13+ и basic integrity, по документации Google и прессе, опирается на аппаратную аттестацию (на redroid не проверено). Банки, Wallet, многие игры и часть DRM не заработают. Widevine — только с GApps и максимум L3. Обходы через leaked keybox не делаем и не документируем.
- **Push без GMS.** Без GApps или microG большинство приложений не получают FCM.
- **Уведомления при остановленном устройстве невозможны.** Варианты: eco always-on (≈ 1 ГБ RAM) или окна пробуждения с задержкой.
- **«Любой VPS» — неправда.** LXC и OpenVZ невозможны, кастомные ядра провайдеров не проверены, Oracle Free может отобрать простаивающий инстанс. Нужны `doctor` и список совместимых хостов.
- **Нет GPU на VPS.** Программный рендеринг и кодирование: ≈ 1 ядро на смотримый поток 720p30. RAM определяет, сколько устройств живёт; CPU — сколько можно смотреть одновременно.
- **Безопасность.** У android-контейнера `SYS_ADMIN` и `apparmor=unconfined`: root в госте плюс эксплойт ядра = root на VPS. Frida-server в образе работает от root, поэтому только внутри гостя, лениво и по переключателю. `adb` и `frida` в MCP пробивают список запрета и подтверждения — это возможности разработчика, UI говорит об этом прямо. Локальные снапшоты не защищают от root в госте — нужен внешний экспорт. Рекомендуем выделенный VPS; `su` в образах нет; adb, агент и MCP наружу не открываем.
- **Агенты.** Эвристика подтверждений ловит типичные случаи, но не все; инъекции из экрана и уведомлений снижаются маркировкой, но не устраняются.
- **Ресайз экрана** — configuration change: плохо написанные приложения теряют состояние. Live-resize на redroid не проверен.
- **Фон iOS.** Камера, мик и сенсоры не работают из фона; dismiss и виджеты — best-effort.
- **Мажорное обновление Android** (16 → 17) поверх `/data` не тестировалось. Только через снапшот, возможно — «новое устройство + перенос приложений». Upstream redroid публикует только до 16.
- **Снятие из App Store** после огласки возможно при любом позиционировании (Andarium, вероятно UGPhone). Форки клиента с «серыми» функциями могут ударить по репутации; сервер не выдаёт им рискованные capabilities.
- **molo-relay** — точка отказа и постоянные расходы мейнтейнера: APNs-ключи, абьюз, GDPR (push-токены и IP), privacy policy. Web Push работает без него.
- **Доход** от разовой поддержки и подписок не гарантирован и не влияет на функциональность: всё бесплатно для всех.
- **molo-hub** — ещё одна точка отказа и GDPR-обязанности мейнтейнера (Molo ID — псевдоним, но это персональные данные в смысле GDPR, если связан с оплатой). Без hub всё работает, кроме достижений.
- **Версии holtdroid.** Ломающее изменение публичного пакета или контракта агента без записи в CHANGELOG ломает Molo; страхуют `apidiff`, `contract.Version` и ночная сборка molo против `main` holtdroid.

## 12. Что исправлено ревьюером (история plan-v2)

1. Тег Tango: на 3.3.3 закреплён scrcpy-server, Tango — `@yume-chan/scrcpy` 2.3.0.
2. Restart policy у контейнеров устройства убран; восстановление — reconcile в provider.
3. WebRTC перенесён из агента в api (один UDP-порт на хост).
4. Аутентификация relay: вместо routeSecret + HMAC — подпись Ed25519-ключом сервера, в БД relay только публичные ключи.
5. Отзыв токенов не мгновенный; добавлен принудительный разрыв WS/WebRTC.
6. Пиним SPKI, а не листовой сертификат.
7. Снапшоты и root в госте: снапшот ≠ бэкап; sync + pause; `LO_FLAGS_AUTOCLEAR`; зависимость от btrfs на хосте.
8. Play Integrity и Widevine смягчены до проверяемых формулировок.
9. Eco: `cpu.weight` + ≈ 0.5 ядра; риск Oracle Free.
10. Добавлены установка сборок без sources, звук в нативных клиентах, developer-панели.
11. Уведомления зависят от BYO GApps; `POST_NOTIFICATIONS`, `allow_listener`, `mutable-content`, бюджет WidgetKit.
12. Мелочи: жесты iOS, fallback `EditContext`, HPKE vs RFC 8291, время загрузки без GPU, правило «последний зритель», :443 без root.
13. Оценки: буфер 25–30%, календарь ревью, поддержка.
14. Сторы: 4.7.2–4.7.3, стоимость аккаунтов, формулировка про Andarium.
