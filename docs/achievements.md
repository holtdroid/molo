# Molo ID, Molo Hub и достижения

Статус: дизайн, 2026-12-03. Решения мейнтейнера от 2026-12-03 заменяют ключи сторонника и тарифы из прежней [monetization.md](monetization.md). Пометки: **[U]** — не проверено, уточнить до запуска. UI на английском, документ на русском.

## 0. Коротко

- Всё в Molo бесплатно. Поддержка — добровольная, а благодарность за неё — достижение, а не функция.
- При создании сервера генерируется **Molo ID**: фраза из 12 слов (BIP39), из неё выводится ключ Ed25519, публичный id выглядит как `molo1q…` (bech32m).
- Сервер раз в сутки отправляет в **Molo Hub** подписанный пакет обезличенных счётчиков. Hub считает достижения, редкость и прогресс. Web-панель показывает страницу **Achievements** в духе Steam.
- Поддержка проекта на сайте (разово или подпиской) приходит в Hub вебхуком merchant of record и открывает достижения «Glass of milk» и «Dairy subscription».
- Один Molo ID можно держать на нескольких серверах; два ID можно объединить.
- `MOLO_IDENTITY` задаёт фразу из окружения, `MOLO_INTEGRATIONS=off` выключает все сервисы мейнтейнера: Hub, relay, hosted relay mesh ([mesh.md](mesh.md)), проверку обновлений.
- В нативных приложениях нет ни Molo ID, ни достижений, ни поддержки.

## 1. Где это живёт

### Репозитории

| Репозиторий | Что в нём по этой теме |
|---|---|
| `molo` | Сервер Molo (Go-модуль, импортирует holtdroid как библиотеку), web-панель, страницы Achievements и Support. Пакеты `moloid` (фраза, вывод ключа, bech32m, подпись запросов) и `hubapi` (типы протокола Hub) — публичные, в корне модуля без `pkg/` (как в holtdroid, architecture.md §4.1), их импортирует `molo-hub` |
| `molo-hub` | **Отдельный репозиторий и отдельный сервис.** Приём пакетов, каталог достижений (YAML), вычисление разблокировок и редкости, вебхуки MoR, слияние ID, экспорт и удаление данных. Open source, Apache-2.0; разворачивает только мейнтейнер |
| `molo-relay` | Без изменений: push, только шифротекст. Про Molo ID ничего не знает |
| `holtdroid` | Источник библиотек. Для Molo из `internal/` выносятся публичные пакеты с контрактами; для этой темы используется публичный `secrets` (вынесен в фазе E, `5219bdee`): ссылки `env:`, `file:`, `openbao:` для `MOLO_IDENTITY` |

**Почему Hub не часть molo-relay.**
1. **Несвязываемость.** Relay видит push-маршруты, токены APNs/FCM и IP телефонов; Hub видит Molo ID, счётчики и связь с оплатой. В одном сервисе и одной базе их легко связать: «этот ID поддержал проект, вот его телефоны». Раздельные сервисы, базы и ключи делают такую связь невозможной без умысла.
2. **Разная надёжность.** Relay должен работать всегда, иначе теряются уведомления. Hub может лежать сутками: сервер просто копит счётчики и отправит их позже.
3. **Разные данные и сроки хранения**, разные разделы privacy policy.
4. **Разная поверхность атаки.** Вебхуки MoR и публичный каталог — не то, что хочется держать рядом с ключами APNs.

Relay продолжает аутентифицировать сервер своим отдельным per-server ключом (plan.md §5.7), **а не Molo ID**. Смена или слияние Molo ID не ломает push, а relay и Hub не делят идентификатор.

### Код на сервере Molo

```
molo/
  moloid/                фраза BIP39, HKDF, Ed25519, bech32m, подпись запросов (без зависимостей от сервера)
  hubapi/                типы протокола Hub v1 (общие с molo-hub)
  internal/identity/     хранение ID, MOLO_IDENTITY, импорт и слияние поверх moloid
  internal/counters/     локальные счётчики: суточные UTC-корзины ключей из hubapi
  internal/hub/          клиент: отправка корзин, бэкофф, кэш состояния, каталога и цен; hubtest — фейковый Hub
  internal/reminders/    правила карточки поддержки (monetization.md §4)
  internal/integrations/ MOLO_INTEGRATIONS: выключатель hub, relay и проверки обновлений
  internal/server/       /api/v1/molo-id, /api/v1/achievements, /api/v1/support (только web-сессии admin/user)
  web/            страницы Achievements, Support, Settings → Molo ID
```

Таблицы Molo ID и корзин живут в собственной схеме Molo (`internal/db`, goose + sqlc), как и остальные данные сервера; схема holtdroid Molo не использует.

## 2. Molo ID

### Генерация и вывод ключа

1. При первом старте сервера (если нет `MOLO_IDENTITY` и интеграции включены) генерируется 128 бит энтропии из `crypto/rand` → 12 слов по английскому словарю BIP39 (последнее слово несёт 4 бита контрольной суммы, опечатки ловятся при вводе).
2. `seed = PBKDF2-HMAC-SHA512(mnemonic, "mnemonic", 2048, 64)` — ровно как в BIP39, пустая passphrase.
3. `key = HKDF-SHA256(seed, salt = "molo", info = "molo-id/ed25519/v1")` → 32 байта → `ed25519.NewKeyFromSeed`.
4. **Molo ID** = `bech32m("molo", publicKey)` → `molo1` + 58 символов. В UI сокращаем: `molo1qx7f…k3fz`, полностью — по наведению и в «Copy».

Почему HKDF, а не SLIP-0010-деревья: нам нужен один ключ, а не кошелёк; версия в `info` даёт будущие ключи из той же фразы (например, `molo-id/ed25519/v2`) без нового стандарта. Всё из стандартной библиотеки Go (`crypto/pbkdf2`, `crypto/hkdf`, `crypto/ed25519`), плюс встроенный словарь BIP39 (2048 слов) и маленький пакет bech32m (`btcsuite/btcd/btcutil/bech32` или свой на 80 строк — решить по `evaluate_dependency`).

Фраза совместима по формату с криптокошельками, но **это не кошелёк**: путь вывода другой, адресов и средств нет. В UI так и пишем: «Looks like a wallet phrase, isn't one. Don't reuse a real wallet's phrase here.» При вводе фразы, которая уже используется в кошельке, мы этого узнать не можем, поэтому предупреждение стоит всегда.

### Хранение на сервере

| Источник | Где лежит | Что видит панель |
|---|---|---|
| `MOLO_IDENTITY` (фраза или ссылка на секрет) | В окружении или по ссылке `env:`, `file:`, `openbao:` через публичный `secrets` holtdroid | Публичный ID, замок, «Set by environment». Показать фразу нельзя |
| Сгенерирована сервером | Таблица `molo_identity` в базе. Фраза зашифрована AES-256-GCM ключом `HKDF(sessionKey, info = "molo-identity-at-rest")`, так что дамп базы или реплика Litestream без конфигурации её не раскрывают | Публичный ID; фраза по запросу admin |
| `database: memory` и нет `MOLO_IDENTITY` | Нигде: ID не создаётся | Achievements: «Molo ID needs a persistent database or MOLO_IDENTITY». Кнопка «Generate a phrase» показывает новую фразу один раз (сервер её не хранит) и строку для `MOLO_IDENTITY` |

Правило holtdroid «данные, потеря которых ломает работу, не живут в `memory`» соблюдено: без постоянной базы сервер не создаёт ID, который пропал бы при рестарте и наплодил бы сирот в Hub.

`MOLO_IDENTITY` читается так: если значение начинается со схемы `env:`, `file:` или `openbao:`, это ссылка, иначе — сама фраза (во фразе двоеточий не бывает). Невалидная фраза (не 12 слов, не тот словарь, не сходится контрольная сумма) — ошибка старта с понятным текстом, без вывода значения в лог.

**Кто видит фразу.** Только `admin`, только в web-сессии, только после повторного подтверждения (passkey или пароль не старше 5 минут). Не отдаётся MCP-токенам, pairing-клиентам, в audit и логи; в audit пишется только факт «recovery phrase revealed». Публичный ID видят все пользователи панели.

### Ротация

Ротации «на месте» нет: ID — это ключ. Если фраза утекла или просто хочется новый ID:
1. Settings → Molo ID → «Start fresh ID».
2. Сервер генерирует новую фразу и предлагает **Merge** (раздел 4): прогресс старого ID переходит в новый, старый становится надгробием, Hub больше не принимает от него пакеты.
3. Без merge старый ID остаётся с прогрессом, просто этот сервер им больше не пользуется.

Утёкшей фразой можно разве что прислать фальшивые счётчики или слить ID в чужой. Денег, доступа к серверу и данных устройств фраза не даёт.

### Потеря

| Ситуация | Что делать |
|---|---|
| Фразу забыли, сервер жив | Settings → Molo ID → «Show recovery phrase» (admin, повторный вход) |
| Сервер потерян, фраза записана | Новый сервер → «Use a phrase from another server» или `MOLO_IDENTITY` |
| Сервер и фраза потеряны | Прогресс потерян. В Hub нет аккаунтов и почты — восстанавливать не по чему, это сознательно |
| …но была поддержка | Достижения поддержки переносятся вручную: на сайте «Lost your Molo ID?» по номеру заказа и email из MoR мейнтейнер привязывает заказ к новому ID |

## 3. Протокол Molo Hub v1

### Транспорт и подпись

- `https://hub.molo.example/v1/…`, только HTTPS, TLS 1.3.
- Заголовки подписанного запроса:
  - `Molo-Id: molo1…`
  - `Molo-Sent-At: 2026-12-03T10:15:00Z` (UTC, секунды)
  - `Molo-Signature: ed25519=<base64url>`
- Подписываемая строка: `"molo-hub-v1\n" + METHOD + "\n" + path + "\n" + Molo-Sent-At + "\n" + hex(sha256(body))`. `path` — экранированный путь запроса и, если есть, `?` + query как есть (`/v1/catalog?since=3`). Реализация — `hubapi.Sign` / `hubapi.Verify`.
- Тело — JSON как есть; Hub проверяет подпись по байтам тела, каноникализация не нужна.
- Повтор: Hub принимает `(instance, seq)` один раз; `Molo-Sent-At` должен быть в окне ±10 минут от часов Hub.
- Ответ всегда содержит `serverTime`; при расхождении больше 10 минут сервер показывает в Settings → Molo ID «Your server clock is off by 37 min», а пакет отправляет повторно после поправки на смещение только для `Molo-Sent-At` (суточные корзины по-прежнему по своим часам).

### Эндпоинты

| Метод и путь | Подпись | Что делает |
|---|---|---|
| `POST /v1/batches` | Molo ID | Принимает пакет счётчиков, возвращает новые разблокировки |
| `GET /v1/ids/{id}/state` | Molo ID | Разблокировки, прогресс, редкость, статус поддержки, версия каталога |
| `GET /v1/catalog?since=<version>` | нет | Каталог достижений (публичный, кэшируемый) |
| `GET /v1/support` | нет | Цены и ссылки на checkout для страницы Support |
| `POST /v1/merges` | оба ID | Слияние ID (раздел 4) |
| `GET /v1/ids/{id}/export` | Molo ID | Всё, что Hub хранит про ID (GDPR, доступ) |
| `DELETE /v1/ids/{id}` | Molo ID | Удаление всех данных ID (GDPR, стирание) |
| `POST /v1/webhooks/{mor}` | подпись MoR | Оплаты, подписки, возвраты |

Каталог (`hubapi.Catalog`) отдаёт для каждого достижения то, что нужно панели: `id`, `category`, `name`, `description`, `hidden`, `series`, `tier`, `retired`, а для `sum`/`max`/`streak` — `target` и `unit` («notifications», «devices») для строки прогресса; сами правила остаются в Hub. `state` (`hubapi.State`) — разблокировки с датами, `progress` по id, `rarity` в процентах (нет ключа — пока «New»), `instances` за 30 дней и `support`.

Браузер пользователя в Hub не ходит никогда: страницы панели зовут свой сервер (`/api/v1/achievements`, `/api/v1/support`), сервер ходит в Hub и кэширует ответ. CSP панели не открывается на сторонние домены. Иконки достижений вшиты в сборку панели; новые иконки приходят с обновлением сервера, до тех пор — общая иконка категории.

### Что отправляется: пакет целиком

```json
{
  "v": 1,
  "instance": "in_5kq2w8c9x3m1t7ba",
  "seq": 412,
  "server": { "version": "0.6.1", "catalog": 3 },
  "days": [
    {
      "date": "2026-12-02",
      "online": true,
      "counters": { "devices.created": 1, "screen.sessions": 4, "notifications.forwarded": 212 },
      "gauges": { "devices.count": 3, "uptime.longest_device_days": 41 }
    }
  ]
}
```

| Поле | Что это |
|---|---|
| `v` | Версия протокола |
| `instance` | Случайный id этого сервера для Hub (16 байт, создаётся вместе с локальной базой). Не равен `serverId` из `GET /api/v1/server` и id маршрута relay. Нужен, чтобы при одном Molo ID на нескольких серверах суммировать счётчики без двойного учёта |
| `seq` | Монотонный номер пакета этого instance |
| `server.version` | Версия сервера Molo (для совместимости каталога) |
| `server.catalog` | Версия каталога, которую сервер умеет показать |
| `days[].date` | UTC-дата суточной корзины. Время событий внутри дня не передаётся |
| `days[].online` | Сервер работал в этот день (для серий) |
| `days[].counters` | Приращения за день, только ключи из списка ниже, целые ≥ 0, нулевые не шлются |
| `days[].gauges` | Максимумы за день, только ключи из списка ниже |

**Счётчики (приращения за день):**

| Ключ | Что считает |
|---|---|
| `devices.created`, `devices.deleted` | Созданные и удалённые устройства |
| `devices.online_minutes` | Сумма минут онлайн по всем устройствам |
| `devices.wakeups` | Пробуждения on-demand устройств |
| `devices.image_updates`, `devices.update_rollbacks` | Обновления образа и автоматические откаты |
| `devices.reconcile_recoveries` | Подъём always-on устройств после ребута хоста |
| `devices.eco_minutes` | Минуты в eco-режиме |
| `apps.installed` | Установки сборок (без имён пакетов) |
| `screen.sessions`, `screen.minutes` | Открытия экрана и минуты просмотра |
| `screen.sessions_night` | Открытия экрана с 02:00 до 05:00 по часам сервера (считается локально; само время не уходит) |
| `clipboard.syncs` | Синхронизации буфера обмена |
| `clients.paired`, `clients.pwa_installs` | Спаренные телефоны и планшеты; установки панели как PWA |
| `notifications.captured`, `notifications.forwarded`, `notifications.replied`, `notifications.dismissed`, `notifications.digests` | Уведомления: поймано, отправлено (push любого вида), ответов, смахиваний, дайджестов fair use |
| `mcp.calls`, `mcp.agent_minutes`, `mcp.actions`, `mcp.takeovers` | Вызовы MCP, минуты работы агентов, действия агента, перехваты владельцем |
| `skills.created`, `skills.runs_ok`, `skills.runs_failed`, `skills.repaired` | Навыки |
| `snapshots.created`, `snapshots.restored`, `snapshots.restore_cancelled` | Снапшоты |
| `backups.exported`, `backups.imported` | Экспорт и импорт устройств |
| `storage.critical_events` | Срабатывания `storage.critical` |
| `dev.webview_sessions`, `dev.frida_runs`, `dev.logcat_opens`, `dev.crashes_viewed`, `dev.traffic_rules`, `dev.routes_simulated` | Инструменты разработчика |
| `panel.mascot_pokes`, `panel.dark_theme` | Мелочи для секретных достижений |

**Максимумы за день:** `devices.count` (устройств на сервере одновременно), `devices.shade_only` (устройств в режиме «Only in Molo shade»), `uptime.longest_device_days` (самая длинная текущая непрерывная работа устройства, в днях).

**Никогда не отправляется:** имена и пакеты приложений, имена устройств и серверов, хостнеймы, домены, IP (кроме транспорта, раздел «Хранение»), содержимое и заголовки уведомлений, тексты, скриншоты, кадры, логи, UI-деревья, навыки и их код, email и имена пользователей, число пользователей, часовой пояс, локаль, железо и ОС хоста, время отдельных событий. Новый ключ счётчика появляется только с релизом сервера и описанием здесь.

Ключи и их смысл — часть `hubapi`; Hub отбрасывает неизвестные ключи. В Settings → Molo ID есть «Show what was sent»: последний отправленный пакет как есть, JSON.

### Частота

- Раз в сутки, в случайный момент окна 00:30–06:30 по UTC (разброс нагрузки).
- Плюс досрочно, когда admin открывает Achievements, — не чаще раза в 10 минут: страница «живая», а не ждёт ночи.
- Hub недоступен — корзины копятся локально и уходят следующим пакетом. Хранятся до 90 дней; старше — сворачиваются в одну корзину с `date` самого старого дня из 90 (теряется только разбивка серий).
- Пакет — не больше 90 корзин и 64 КБ.
- Счётчики в пакете — приращения с прошлого пакета: Hub складывает все пакеты одного `(instance, date)`. Сегодняшние максимумы и отметка `online` повторяются в каждом пакете до конца дня (для максимумов повтор безвреден); пакет, в котором были бы только они, не отправляется.

### Хранение в Hub

| Данные | Срок |
|---|---|
| Суточные корзины по ID и instance | 400 дней, затем сворачиваются в пожизненные суммы и максимумы по ID |
| Пожизненные суммы, разблокировки с датами | Пока ID не удалён |
| IP-адрес | Не пишется рядом с пакетами. Только в access-логах прокси и счётчиках rate limit — 7 дней |
| Связь ID ↔ заказ MoR | Ссылка на заказ (id MoR), тип, период подписки, статус. Email и платёжные данные остаются у MoR |
| Надгробия слитых и удалённых ID | Только хэш ID и «куда слит» — 2 года, чтобы старые серверы получали понятный ответ |

ID без пакетов 2 года удаляется автоматически вместе с прогрессом (кроме связей с заказами, которые нужны для бухгалтерии MoR и хранятся отдельно, без статистики).

### Отказ и права

- **Полный отказ** — `MOLO_INTEGRATIONS=off` (раздел 5).
- **Только достижения** — Settings → Integrations → «Achievements & Molo Hub» (admin). Выключает пакеты и страницу Achievements, но оставляет relay. Если задано окружением — переключатель заблокирован.
- **Выбор при установке.** На экране создания первого администратора — карточка «Molo ID & achievements» со ссылкой на список полей и кнопками «Keep on» / «Turn off». Без модальности и тёмных паттернов: обе кнопки одного веса.
- **Удаление** — Settings → Molo ID → «Delete my data on Molo Hub»: подписанный `DELETE`, Hub стирает корзины, разблокировки и ID; локальный ID на сервере остаётся (новый пакет создаст ID в Hub заново, поэтому удаление заодно выключает переключатель).
- **Экспорт** — «Download my Hub data»: подписанный `GET …/export`.

**GDPR.** Molo ID — псевдоним: сам по себе он не указывает на человека, но вместе с заказом у MoR или IP на транспорте может. Поэтому считаем данные Hub персональными: контролёр — мейнтейнер, основание — законный интерес (Art. 6(1)(f)) для счётчиков с простым отказом и исполнение договора для связи с оплатой; доступ и стирание — эндпоинтами выше, без писем и аккаунтов; хостинг в ЕС; раздел в privacy policy сайта. **[U]** — проверить с юристом до запуска, особенно дефолт «включено».

**Никаких сторонних SDK.** Ни аналитики, ни crash-репортёров, ни пикселей ни в сервере, ни в панели, ни в Hub. Только свой код и свой протокол; Hub — open source, чтобы было видно, что делается с данными.

### Ответы Hub

```json
{
  "serverTime": "2026-12-03T10:15:02Z",
  "accepted": true,
  "unlocked": [{ "id": "notify.1k", "at": "2026-12-03" }],
  "catalog": 3,
  "retryAfter": null
}
```

Ошибки: `401` — подпись или окно времени; `409 merged` — `{ "into": "molo1…" }`; `410 deleted`; `422` — нарушены границы правдоподобия (раздел 8), пакет принят частично, отброшенные ключи перечислены; `429` — `retryAfter`.

## 4. Несколько серверов и слияние прогресса

### Один ID на нескольких серверах

Ввести фразу с другого сервера: Settings → Molo ID → «Use a phrase from another server», или `MOLO_IDENTITY`. У каждого сервера свой `instance`, поэтому Hub:
- суммирует счётчики по всем instance;
- `devices.count` и подобные максимумы складывает по instance внутри одного дня («устройств во всех стадах»), а серии по устройствам считает как максимум;
- день считается онлайн, если онлайн хоть один instance.

Достижения и поддержка общие для ID. На странице Achievements видно «Shared by 3 servers» (число instance за 30 дней), без их имён — Hub имён не знает.

### Слияние двух ID

Когда на этом сервере ID **A** (со своим прогрессом), а пользователь вводит фразу ID **B**, диалог предлагает:

| Вариант | Что происходит |
|---|---|
| **Merge progress into molo1B…** (по умолчанию) | Прогресс A переносится в B, этот сервер переходит на B, A становится надгробием |
| **Switch without merging** | Сервер переходит на B; прогресс A остаётся у A, его можно вернуть только фразой A |
| Cancel | — |

Обратная ситуация — «Merge another ID into this one»: ввести фразу C, её прогресс уходит в текущий ID, сервер ID не меняет. Работает и при `MOLO_IDENTITY` (ID не меняется, значит, замок не нарушен).

**Протокол.** На время диалога у сервера в памяти оба приватных ключа. Он подписывает один документ обоими:

```json
{ "v": 1, "from": "molo1A…", "into": "molo1B…", "at": "2026-12-03T10:20:00Z", "nonce": "…" }
```

`POST /v1/merges` с заголовками `Molo-Signature-From` и `Molo-Signature-Into`. Hub проверяет обе подписи и атомарно:
1. переносит суточные корзины A в B (instance разные, конфликтов нет; совпадающий instance — повтор, берётся максимум);
2. для каждого достижения дата разблокировки = более ранняя из двух;
3. переносит связи с заказами MoR, месяцы подписки складываются;
4. помечает A надгробием `merged → B`; дальнейшие пакеты A получают `409 merged`.

Другие серверы, которые всё ещё на A, получают `409` и показывают в панели: «This Molo ID was merged into molo1B…. Enter its phrase to keep earning achievements.» Сами перейти на B они не могут: ключа B у них нет, и это правильно. До ввода новой фразы они копят корзины локально.

**Предупреждение в диалоге** (до подтверждения, обязательная галочка): «Merging can't be undone. molo1A… will stop working on every server that uses it, and its progress will live in molo1B… from now on.» Цепочки разрешены (A → B, затем B → C), циклы невозможны: надгробие нельзя слить.

Цель слияния — уже сама по себе надгробие → `409` с актуальным `into`, панель предлагает слить в него.

## 5. Переменные окружения и поведение

| Переменная | Значения | Эквивалент в конфиге |
|---|---|---|
| `MOLO_IDENTITY` | Фраза из 12 слов или ссылка `env:` / `file:` / `openbao:` | `identity` |
| `MOLO_INTEGRATIONS` | `on` (по умолчанию) или `off` | `integrations` |
| `MOLO_HUB_URL`, `MOLO_RELAY_URL` | Для тестов и собственных инсталляций Hub/relay | `hub.url`, `relay.url` |

**Интеграции** — это сервисы мейнтейнера Molo, к которым сервер ходит сам: **Molo Hub** (счётчики, достижения, страница Support с данными), **molo-relay** (push в нативные приложения), **hosted relay mesh** (связь узлов и приложений, [mesh.md](mesh.md) §5) и **проверка обновлений** (лента релизов на сайте Molo). Не интеграции, и `off` их не трогает: Web Push (push-сервис выбирает браузер пользователя, мы шлём туда RFC 8291-шифротекст напрямую, без наших серверов), UnifiedPush (дистрибьютор выбирает пользователь), ACME/Let's Encrypt, S3, OpenBao, URL образов GApps и всё, что администратор сам вписал в конфиг. Ссылки на сайт и документацию — просто ссылки, браузер ходит по ним только по клику.

### Поведение по режимам

| | Обычно (ID сгенерирован) | `MOLO_IDENTITY` задан | Переключатель Achievements выключен | `MOLO_INTEGRATIONS=off` |
|---|---|---|---|---|
| Пакеты в Hub | Раз в сутки | Раз в сутки | Нет | Нет, и ни одного запроса к Hub |
| Settings → Molo ID | ID, показать фразу, сменить, слить, удалить данные | ID с замком «Set by environment», фразу не показать и не сменить; доступно «Merge another ID into this one», удаление данных | ID виден, кнопки Hub неактивны | Раздел скрыт; ID не генерируется, `MOLO_IDENTITY` игнорируется (в лог: `molo identity ignored: integrations are off`) |
| Achievements | Полная страница | Полная страница | Серая строка «Achievements are paused. Turn them back on in Settings → Integrations.» | Неактивный пункт меню; страница — серый маскот и строка «Shame you opted out of this wonderful feature. Your devices don't mind, though.» Без кнопки включения: включается только окружением, на странице показана строка `MOLO_INTEGRATIONS=on` |
| Support | Данные из Hub: цены, ваши достижения поддержки, статус подписки, кнопки checkout с ID | То же | Абстрактная, как при `off` | Абстрактная: текст про «всё бесплатно» и одна ссылка на сайт `/support`, без ID, цен и данных с сервера мейнтейнера |
| Карточки поддержки | По правилам monetization.md §4 | То же | Нет | Нет |
| Push в нативные приложения (relay) | Да | Да | Да | **Нет.** Android — через UnifiedPush, если установлен дистрибьютор; iOS — без push, уведомления видны в Inbox и шторке устройства при открытом приложении. В панели: «Instant push to the Molo apps needs Molo Relay. Web Push and UnifiedPush still work.» |
| Hosted relay mesh (P8) | Да | Да | Да | **Нет.** Узлы и приложения связываются напрямую или через свой relay main за `/relay` |
| Web Push, UnifiedPush | Да | Да | Да | Да |
| Проверка обновлений | Да | Да | Да | Нет; панель показывает текущую версию и ссылку на release notes |
| `database: memory` | ID не создаётся без `MOLO_IDENTITY` (§2) | Работает, но локальные несвязанные корзины теряются при рестарте | — | — |

Переменные окружения сильнее панели всегда: что задано окружением, в панели показано с замком.

## 6. Модель достижения

Каталог — YAML в `molo-hub`, правила считает только Hub. Сервер и панель только показывают.

```yaml
- id: notify.1k
  version: 1            # версия каталога, в которой появилось
  category: notifications
  name: "1,000 Pings Delivered"
  description: "Forward 1,000 notifications from your devices."
  icon: notify-1k
  hidden: false
  series: notify-count  # серия для «лесенки»
  tier: 2
  rule: { sum: notifications.forwarded, target: 1000 }
```

| Поле | Смысл |
|---|---|
| `id` | Стабильный slug `категория.имя`, никогда не переиспользуется |
| `version` | Версия каталога, где появилось. Новые версии каталога считаются ретроактивно по истории Hub (400 дней + пожизненные суммы); дата разблокировки — дата пересчёта, метка «unlocked retroactively» |
| `category` | `start`, `devices`, `uptime`, `notifications`, `agents`, `storage`, `dev`, `secret`, `community` |
| `name`, `description` | Английский, описание до 80 символов |
| `hidden` | До разблокировки показывается «Hidden achievement» и счётчик «+5 hidden» |
| `series`, `tier` | Лесенки (1k → 10k → 100k); в UI следующая ступень показывает прогресс, пройденные — свёрнуты |
| `rule` | `sum` (пожизненная сумма), `max` (максимум gauge), `streak` (подряд дней с условием), `days_since_first` (возраст ID), `event` (событие Hub: оплата, слияние) |
| `retired` | Достижение больше нельзя получить; у получивших остаётся с меткой «Legacy» |

**Прогресс** — `current / target` для `sum`, `max`, `streak`; у `event` и скрытых прогресса нет.

**Редкость** считает Hub раз в сутки: доля **активных** ID (пакет за последние 90 дней, не помеченных как выбросы), у которых достижение открыто. Шкала: Common > 50%, Uncommon 20–50%, Rare 5–20%, Epic 1–5%, Legendary < 1%. Пока активных ID меньше 100, вместо процента — «New».

**Разблокировка** хранится как `{ id, achievementId, at: date, source: stats | support | merge | retro }`. Не отзывается, кроме достижений поддержки при возврате (раздел 9).

**Что даёт достижение.** Ничего функционального. Некоторые несекретные (не связанные с поддержкой) открывают позы маскота в панели — чистая косметика web-панели. Достижения поддержки не открывают ничего, кроме себя: всё бесплатно по-честному.

**Публичного рейтинга нет.** Ни лидербордов, ни публичных профилей: сравнивать не с кем — подделывать незачем.

### Страница Achievements (web-панель)

- Шапка: Molo ID (`molo1qx7f…k3fz`, Copy), «24 / 60 unlocked · 40%», полоса прогресса, «Shared by 2 servers».
- «Recently unlocked» — последние 5 с датами.
- Вкладки категорий; карточка: иконка (серая, если закрыто), имя, описание, редкость с процентом, полоса прогресса «812 / 1,000», дата разблокировки.
- Скрытые: силуэт, «Hidden achievement», в конце категории «+3 hidden».
- Тост «Achievement unlocked» — только на «спокойных» страницах (список устройств, Inbox), никогда поверх стрима экрана или работы агента; не через push и не в нативных приложениях.
- Кэш последнего `state` в базе сервера: страница открывается и при недоступном Hub, с пометкой «Last synced 2 days ago».

## 7. Стартовый каталог: 60 достижений

Условия используют счётчики из §3. «≥ N» — пожизненная сумма по всем instance ID.

### Getting started (7)

| id | Name | Description | Условие |
|---|---|---|---|
| `start.first-drop` | First Drop | Start your Molo server for the first time. | Первый принятый пакет |
| `start.hello-device` | Hello, Device | Create your first device. | `devices.created` ≥ 1 |
| `start.first-look` | First Look | Open a device screen for the first time. | `screen.sessions` ≥ 1 |
| `start.pocket-pair` | Pocket Pair | Pair a phone or tablet with your server. | `clients.paired` ≥ 1 |
| `start.make-yourself-at-home` | Make Yourself at Home | Install your first build on a device. | `apps.installed` ≥ 1 |
| `start.copy-that` | Copy That | Sync the clipboard for the first time. | `clipboard.syncs` ≥ 1 |
| `start.pinned-it` | Pinned It | Install the web panel as an app. | `clients.pwa_installs` ≥ 1 |

### Devices (7)

| id | Name | Description | Условие |
|---|---|---|---|
| `devices.little-herd` | A Little Herd | Run 3 devices on one server. | max `devices.count` ≥ 3 |
| `devices.big-dairy-energy` | Big Dairy Energy | Run 10 devices across your servers on the same day. | Сумма `devices.count` по instance за день ≥ 10 |
| `devices.serial-creator` | Serial Creator | Create 25 devices in total. | `devices.created` ≥ 25 |
| `devices.fresh-coat` | Fresh Coat | Update a device image and keep all its data. | `devices.image_updates` ≥ 1 |
| `devices.undo-button` | Undo Button | Survive a bad update thanks to an automatic rollback. | `devices.update_rollbacks` ≥ 1 |
| `devices.rise-and-shine` | Rise and Shine | Wake on-demand devices 100 times. | `devices.wakeups` ≥ 100 |
| `devices.gentle-hum` | Gentle Hum | Spend 7 device-days in eco mode. | `devices.eco_minutes` ≥ 10 080 |

### Uptime (7)

| id | Name | Description | Условие |
|---|---|---|---|
| `uptime.day-one` | Day One | Keep a device running for 24 hours straight. | max `uptime.longest_device_days` ≥ 1 |
| `uptime.week-warrior` | Week Warrior | Keep a device running for 7 days straight. | ≥ 7 |
| `uptime.awake-30` | Awake for 30 Days | A device stayed up for a whole month. | ≥ 30 |
| `uptime.season-pass` | Season Pass | A device stayed up for 90 days. | ≥ 90 |
| `uptime.thousand-device-days` | Thousand Device-Days | Rack up 1,000 device-days online. | `devices.online_minutes` ≥ 1 440 000 |
| `uptime.phoenix` | Phoenix | Your always-on devices came back by themselves after a host reboot. | `devices.reconcile_recoveries` ≥ 1 |
| `uptime.molo-versary` | Happy Molo-versary | Your Molo ID turned one year old and is still around. | `days_since_first` ≥ 365 и пакет за последние 30 дней |

### Notifications (7)

| id | Name | Description | Условие |
|---|---|---|---|
| `notify.ping` | Ping! | Forward your first notification. | `notifications.forwarded` ≥ 1 |
| `notify.1k` | 1,000 Pings Delivered | Forward 1,000 notifications. | ≥ 1 000 |
| `notify.10k` | Ten Thousand. Phew! | Forward 10,000 notifications. Molo's little arms are tired. | ≥ 10 000 |
| `notify.100k` | Carrier Pigeon Union | Forward 100,000 notifications. The pigeons want a raise. | ≥ 100 000 |
| `notify.talk-back` | Talk Back | Reply to a notification from the device shade. | `notifications.replied` ≥ 1 |
| `notify.inbox-zen` | Inbox Zen | Keep a device in "Only in Molo shade" mode. | max `devices.shade_only` ≥ 1 |
| `notify.always-on-time` | Always on Time | Forward at least one notification every day for 30 days. | `streak`: 30 дней подряд с `notifications.forwarded` > 0 |

### Agents & skills (8)

| id | Name | Description | Условие |
|---|---|---|---|
| `agents.robot-hands` | Robot Hands | Let an AI agent make its first MCP call. | `mcp.calls` ≥ 1 |
| `agents.busy-paws` | Busy Paws | Agents performed 1,000 actions on your devices. | `mcp.actions` ≥ 1 000 |
| `agents.best-friend` | Agent's Best Friend | Agents spent 10 hours on your devices. | `mcp.agent_minutes` ≥ 600 |
| `agents.my-turn` | My Turn | Take over from an agent mid-task. | `mcp.takeovers` ≥ 1 |
| `agents.learned-a-trick` | Learned a Trick | Save your first skill. | `skills.created` ≥ 1 |
| `agents.autopilot` | Skills on Autopilot | Skills ran 25 times without a hitch. | `skills.runs_ok` ≥ 25 |
| `agents.clockwork` | Clockwork | Skills ran 1,000 times without a hitch. | `skills.runs_ok` ≥ 1 000 |
| `agents.patched-up` | Patched It Up | An agent fixed a broken skill. | `skills.repaired` ≥ 1 |

### Snapshots & storage (6)

| id | Name | Description | Условие |
|---|---|---|---|
| `storage.say-cheese` | Say Cheese | Take your first snapshot. | `snapshots.created` ≥ 1 |
| `storage.time-traveller` | Time Traveller | Restore a device from a snapshot. | `snapshots.restored` ≥ 1 |
| `storage.photo-album` | Photo Album | Collect 100 snapshots, automatic ones included. | `snapshots.created` ≥ 100 |
| `storage.packed-lunch` | Packed Lunch | Export an encrypted device backup. | `backups.exported` ≥ 1 |
| `storage.moving-day` | Moving Day | Import a device from a backup. | `backups.imported` ≥ 1 |
| `storage.close-call` | Close Call | Your disk hit the safety limit and nothing broke. | `storage.critical_events` ≥ 1 |

### Developer tools (6)

| id | Name | Description | Условие |
|---|---|---|---|
| `dev.x-ray` | X-Ray Vision | Open DevTools for an app's WebView. | `dev.webview_sessions` ≥ 1 |
| `dev.hook-line-sinker` | Hook, Line and Sinker | Run your first Frida script. | `dev.frida_runs` ≥ 1 |
| `dev.log-whisperer` | Log Whisperer | Open logcat 50 times. | `dev.logcat_opens` ≥ 50 |
| `dev.bug-hunter` | Bug Hunter | Inspect 10 crashes. | `dev.crashes_viewed` ≥ 10 |
| `dev.traffic-cop` | Traffic Cop | Create your first MITM or DNS rule. | `dev.traffic_rules` ≥ 1 |
| `dev.armchair-traveller` | Armchair Traveller | Send a device on a simulated trip. | `dev.routes_simulated` ≥ 1 |

### Secret (5, все `hidden: true`)

| id | Name | Description | Условие |
|---|---|---|---|
| `secret.night-owl` | Night Owl | Open a device screen between 2 and 5 a.m. Go to sleep, maybe? | `screen.sessions_night` ≥ 1 |
| `secret.pet-the-drop` | Pet the Drop | Poke the Molo mascot 10 times. It tickles. | `panel.mascot_pokes` ≥ 10 |
| `secret.spilled-milk` | No Use Crying | Cancel a restore at the last moment. | `snapshots.restore_cancelled` ≥ 1 |
| `secret.chocolate-milk` | Chocolate Milk | Switch the panel to the dark theme. | `panel.dark_theme` ≥ 1 |
| `secret.herd-reunion` | Herd Reunion | Merge progress from two Molo IDs. | `event: merge` |

### Community & support (7)

| id | Name | Description | Условие |
|---|---|---|---|
| `community.early-bird` | Early Bird | Your Molo ID existed before Molo 1.0. | Первый пакет до даты релиза 1.0 |
| `community.glass-of-milk` | Glass of Milk | You supported Molo once. Thank you, truly. | `event: support.one_time` |
| `community.dairy-1` | Dairy Subscription I | One month of supporting Molo. | `event: support.month`, месяцев ≥ 1 |
| `community.dairy-3` | Dairy Subscription III | Three months of supporting Molo. | ≥ 3 |
| `community.dairy-6` | Dairy Subscription VI | Half a year of supporting Molo. | ≥ 6 |
| `community.dairy-12` | Dairy Subscription XII | A whole year of supporting Molo. Molo baked you a cake. | ≥ 12 |
| `community.dairy-24` | Dairy Subscription XXIV | Two years of supporting Molo. You're family now. | ≥ 24 |

Итого: 7 + 7 + 7 + 7 + 8 + 6 + 6 + 5 + 7 = **60**.

**Месяцы подписки суммируются, а не считаются строго подряд.** Пауза не сбрасывает лесенку и не отнимает открытые ступени. Строгая серия давила бы «не отменяй, а то потеряешь» — это ровно то давление, которого мы избегаем (monetization.md §4, правило 11).

Каталог растёт версиями (`version: 2, 3, …`) вместе с функциями Molo: каждая новая возможность сервера — повод для 2–5 достижений. Цель — сотни, без гринда ради гринда: никаких «открой панель 10 000 раз».

## 8. Античит

Позиция: **это для удовольствия.** Сервер открытый, любой форк пришлёт любые числа, и мы с этим не боремся. Подделка ничего не даёт: функций за достижения нет, рейтингов нет.

Что всё же делаем, чтобы редкость оставалась честной и Hub не заваливали:
- **Подписанные пакеты** — нельзя писать в чужой ID без его фразы.
- **Rate limits:** ≤ 24 пакета в сутки на instance; ≤ 20 активных instance на ID; ≤ 10 новых ID в сутки с одного IP (`/64` для IPv6) — сразу пакет от нового ID отбивается `429`.
- **Часы:** окно `Molo-Sent-At` ±10 минут; корзины с датой в будущем (больше чем на сутки) или старше 90 дней отбрасываются.
- **Границы правдоподобия** на корзину instance в день: `devices.online_minutes` ≤ 1 440 × `devices.count`, `screen.minutes` ≤ 1 440 × 8, `devices.count` ≤ 256, `uptime.longest_device_days` растёт не больше чем на 1 в день, и т. п. — описаны рядом с ключами в `pkg/hubapi`. Нарушения обрезаются, пакет принимается частично (`422`).
- **Выбросы** (много обрезаний, невозможные серии) исключаются из расчёта редкости — их собственные разблокировки остаются.
- Банов и «вы читер» нет.

## 9. Поддержка → достижения

Подробности оплаты — в [monetization.md](monetization.md) §3. Здесь — как оплата становится достижением.

```
Support page (панель) ── ссылка ──▶ сайт /support#id=molo1…
                                   │ скрипт страницы кладёт ID в metadata checkout
                                   ▼
                         checkout merchant of record
                                   │ webhook (подпись MoR)
                                   ▼
                         molo-hub /v1/webhooks/{mor}
                                   │ запись: ID, тип, заказ, период
                                   ▼
                         разблокировка → следующий state / batch сервера
```

- **ID в ссылке — только публичный** и только во фрагменте URL (`#id=…`): фрагмент не уходит в логи сайта и в Referer. Ни email, ни имени, ни адреса сервера в ссылке нет. Страница сайта передаёт ID в поле `metadata` / `custom_data` checkout **[U: проверить поле у выбранного MoR]**.
- Поддержать можно и без ID (анонимно, без достижения), и с ID, введённым на сайте вручную.
- **События MoR → Hub:**

| Событие MoR | Что делает Hub |
|---|---|
| Разовая оплата прошла | `support.one_time` → «Glass of Milk» |
| Оплачен месяц подписки | `support.month` +1 месяц → следующая ступень «Dairy Subscription» |
| Подписка отменена | Ничего не отнимаем; статус «subscription inactive» для страницы Support и карточек |
| Возврат разовой оплаты | Если других разовых оплат нет — «Glass of Milk» снимается |
| Возврат месяца подписки | −1 месяц; ступень, ставшая выше суммы, снимается |
| Чарджбэк | Как возврат; связь заказа с ID помечается, повторные чарджбэки этого ID — без достижений |
| Вебхук без ID | Заказ хранится без ID; на сайте «Attach my Molo ID» по номеру заказа и email из MoR |

- Вебхуки идемпотентны по id события MoR; подпись проверяется секретом вебхука, который лежит только в Hub.
- **GitHub Sponsors** — отдельный канал без metadata **[U]**: достижение «Dairy Subscription» можно привязать на сайте через «Link GitHub Sponsors» (вход через GitHub, проверка спонсорства, привязка к ID) — после запуска основного пути, по спросу.
- Сервер узнаёт о поддержке из `state` (`support: { oneTime: true, subscription: "active" | "inactive" | null }`) и только для страницы Support и подавления карточек; другие места панели про оплату не знают.

## 10. Работа

| Что | Где | ew |
|---|---|---|
| `moloid`, `internal/identity`, UI Settings → Molo ID, merge-диалог | molo | 1 |
| `internal/hub`: счётчики по всем точкам из §3, корзины, отправка, кэш | molo | 1.5 |
| Страницы Achievements и Support, тосты | molo (web) | 1 |
| `molo-hub`: приём пакетов, каталог и правила, редкость, merge, экспорт и удаление, вебхуки MoR | molo-hub | 2.5 |
| Вынос `internal/secrets` → публичный `secrets` в holtdroid (сделано, `5219bdee`) | holtdroid (фаза E) | 0.25 |
| Каталог v1 (60 штук), иконки | molo-hub + web | 0.5 |

Итого ≈ 6.75 ew: 6.5 в фазе P4b plan.md (≈ 6–7 ew, вместо прежнего ≈ 1 ew на ключи сторонника в P4) и 0.25 в фазе E. Иконки — отдельно (дизайн).
