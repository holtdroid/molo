# Molo MCP: агенты, навыки, Frida и CDP

Статус: проект, 2026-12-04; MVP из P1 и безопасность из P2b (подтверждения, список запрета, capabilities и устройства токена) реализованы (раздел «Что уже сделано» ниже), остальное — план. Основа — MCP-сервер holtdroid (решение #205 «MCP server»; в `design/decisions.md` два пункта с номером #205, второй из них — MCP; дизайн в `design/mcp.md`), JS-автоматизация (#210) и Frida (#198, #202). Здесь описано, что из этого берём, что меняем и что пишем заново для Molo: один владелец, вечные устройства на VPS, нативные клиенты и web-панель.

**2026-12-04: часть документа заменена [agent-platform.md](agent-platform.md)** (платформа для внешних агентов: задачи, скрипты на TypeScript на сервере, go-git, виджеты, Wallet, очередь на устройство, AI, OAuth, MCP Apps). `molo_skill` → `molo_studio`; разделы 5.1–5.3, 5.5–5.7 и 8.3–8.5 в части навыков устарели и помечены. Перечень замен — agent-platform.md §1.

## Что уже сделано (MVP, P1)

Код: `internal/mcp` (сервер и инструменты), `internal/codes` (коды и картинки на экране), `internal/tokens` (токены и OAuth-гранты), `internal/oauth` (authorization server), `internal/activity` (лента), `internal/lease` (очередь устройства, пауза и перехват), маршруты — `internal/server/mcp.go`; описание эндпоинтов — [server.md](server.md) «MCP».

- **Транспорт:** `POST /mcp` (не `/api/v1/mcp`), Streamable HTTP, stateless + `JSONResponse` (`modelcontextprotocol/go-sdk` v1.9.0). На каждый запрос собирается свой `mcp.Server` с инструментами, которые разрешены токену.
- **Токены:** `Authorization: Bearer mo_…`; владелец создаёт, видит и отзывает их в UI API и в Settings → MCP access (секрет показывается один раз, в sqlite лежит SHA-256). Пресеты: `assistant` (`screen`, `input`, `studio.read`, `studio.write`, `skills.run`, `wallet`, `notify`, `traffic`, `web`, `ai`, `agent`; токены assistant, выпущенные до миграции `00021`, заморожены как `custom` со старым набором), `viewer` (`screen`, `studio.read`) и `automation` для облачных и cron-агентов (`screen`, `studio.read`, `skills.run`, `notify`; срок жизни по умолчанию 90 дней). Владелец может выбрать свой набор capabilities (пресет `custom`), ограничить токен списком устройств (пусто — все) и задать срок жизни (`expiresInDays`, 0 — бессрочно; таблица `mcp_tokens`, миграция `00015`). Capabilities и устройства меняются у существующего токена (`PUT /api/v1/mcp/tokens/{id}/access`, Settings → MCP access → Edit access), следующий вызов MCP уже видит новые; истёкший токен получает 401. Устройства вне списка токен не видит нигде: их нет в `molo_look devices`, выбор устройства в `molo_look`, `molo_do`, `script.run` и `schedule.add` отвечает «no such device», `script.log`, `schedule.list` и `schedule.remove` чужих устройств не показывают и не трогают. Скрипт работает на устройстве своего запуска. С `database.type: memory` токены живут до рестарта. **OAuth 2.1** ([server.md](server.md) «OAuth для MCP», `internal/oauth`): коннекторы claude.ai, Claude Desktop и ChatGPT по URL получают грант — строку тех же токенов (`kind: oauth`, миграция `00016` добавила `client_id`) с пресетом, частью его capabilities и, по желанию, списком устройств, которые владелец выбрал на экране согласия; дальше грант подчиняется тем же правилам, что и статический токен (capabilities, устройства), владелец может сузить его в Edit access, но не выйти за пресет согласия. Access-токены `moa_…` живут час, refresh-токены `mor_…` ротируются, грант без живого refresh-токена удаляется через 30 дней. 401 без токена несёт `WWW-Authenticate: Bearer resource_metadata=…` (RFC 9728). Recovery и смена пароля токены не отзывают: панель просит их проверить и предлагает «Revoke all» ([server.md](server.md) «Владелец»).
- **Встроенный агент** ([agent-runtime.md](agent-runtime.md), [server.md](server.md) «Встроенный агент»): capability `agent` — скрипт может звать `agent.*`. Вид токена `builtin` выпускает только сервер, по одному на задачу встроенного агента в режиме act: поле `task`, срок — таймаут задачи плюс 5 минут (не больше 2 часов), capabilities — пересечение настроек агента и запроса, никогда `ai` и `agent`; у задачи скрипта ещё `leaseRun` — запуск, чью очередь устройства токен держит вместе с ним. Владелец видит такие токены в списке и может отозвать, но не изменить доступ; по окончании задачи токен отзывается сам.
- **Инструменты:** `molo_help` (каталог по capabilities токена, темы `look`, `steps`, `selectors`, `studio` (она же `types`), `tasks` (она же `multi-day-task`), `widgets`, `widgets-schema`, `traffic` (с capability `traffic`), `web` (с capability `web`), `ai` (с capability `ai`), `rules`, строка-схема любого действия или шага), `molo_look` (нужен `screen`), `molo_do` (нужен `input`), `molo_studio` (нужен любой из `studio.read`, `studio.write`, `skills.run`, `wallet`, `notify`; `task.*`, `script.*`, `schedule.*`, `notify`, `widget.*` и `wallet.*` в одном инструменте).
- **`molo_studio`** (первая часть P2c, [server.md](server.md) «Студия и скрипты»): `script.list {find?}`, `script.get {slug, rev?}`, `history {path? | slug?}`, `types` (`molo.d.ts`) и `script.log {run} | {slug}` — `studio.read`; `script.save {slug, files, note}` — `studio.write`, коммит в `studio.git` после линта, ответ с `diagnostics`, при ошибках `isError` и `saved: false`; `script.run {slug, params?, device?, rev?, waitMs?}` — `skills.run`, ждёт результат до 45 с, иначе `status: running`; занятое устройство — `status: queued` с `position` (очередь устройства, ниже). `vars.list` — `studio.read`: переменные (значение только у `var`), имена секретов, метаданные логинов `{title, username, apps, sites, hasTotp}` и открытые просьбы; `vars.request {name, kind: var|secret|login, why, scope?, apps?, sites?}` — `studio.write`: карточка владельцу в Settings → Variables, значения агент не создаёт. В скриптах — `vars.get`, `secret()`, `login.fill`, `login.totp`, `login.info` ([server.md](server.md) «Студия и скрипты»). Пресет `assistant` получил `studio.read`, `studio.write`, `skills.run`, `viewer` — `studio.read`. Правило «скрипты: комментарии, `step({why, done, act, verify})`, безопасный повтор, недоверие экрану» добавлено шестым пунктом в instructions сервера. Нет пока: `upload.link`, `diff`, `rollback`, `dryRun`, `watch`, Resource `molo://types/molo.d.ts`.
- **Виджеты и Wallet** ([agent-platform.md](agent-platform.md) §6, [server.md](server.md) «Виджеты и Wallet»): `widget.list`, `widget.preview {id, kind?} | {spec, data?}` (`format: png` — `ImageContent` 360 или 720 px, `html` — `EmbeddedResource` `text/html;profile=mcp-app`), `widget.show {id}` — `studio.read`; `widget.save {id, spec, note?}` и `icon.save {name, svg}` — `studio.write`, коммит в `studio.git`, ошибки схемы — `isError` с `problems` и `saved: false`; `wallet.save {id, spec}`, `wallet.update {id, patch}` (JSON merge patch данных) и `wallet.show {id}` — `wallet`. `*.show` отдаёт сводку, PNG и `_meta.ui.resourceUri`; ресурсы `ui://molo/widget/<id>` и `ui://molo/wallet/<id>` (MCP Apps, HTML с данными) видны токенам с `studio.read` или `wallet`, карты Wallet — только с `wallet`, и `widget.list` без `wallet` карт не показывает. Агенту всё рисуется из замаскированных данных. `molo_help widgets` — схема блоков и правила, `molo_help widgets-schema` — JSON Schema. В скриптах — `widget.set`, `wallet.update`, `owner.choose|confirm|input`. Пресет `assistant` получил `wallet`.
- **Расписания, этапы и уведомления** ([agent-platform.md](agent-platform.md) §3.5, §7, §10, [server.md](server.md) «Расписания, этапы и уведомления агентов»): `schedule.list {slug?}` — `studio.read`; `schedule.add {slug, cron | every, tz?, params?, device?, note}` и `schedule.remove {schedule}` — `studio.write`. Расписание не чаще раза в 15 минут и запускается только после одобрения владельцем в панели (Schedules); одобрение привязано к коммиту `studio.git`, и новое сохранение скрипта (или скрипта, который он вызывает через `stage`) снова ждёт одобрения — `script.save` об этом говорит. `notify {title, body?, level?, task?, actions?}` — capability `notify` (есть в `assistant`), в inbox «Agents»: 10 в час на отправителя, `action` — 5 за 10 минут, владелец может заглушить отправителя (тогда ошибка); ссылки и картинки из `body` вырезаются, секреты маскируются. В скриптах — `stage(slug, params?)` (вложенный запуск на том же устройстве и lease, ≤ 3 уровней, циклы ловит `script.save`) и `notify({…})`.
- **Задачи** (`internal/tasks`, [agent-platform.md](agent-platform.md) §5, [server.md](server.md) «Задачи»): `task.list {status?}`, `task.get {id}`, `task.notes {id, deleted?}`, `task.observations {id, label?, since?, observation?}`, `task.compare {id, a, b}` — `studio.read`; `task.create {title, goal?}`, `task.update {id, title?, goal?, status?}`, `task.link`/`task.unlink {id, ref, kind?}`, `task.note {id, text, pin?, noteId?}`, `task.clear {id, what, before?} | {id, noteId}` — `studio.write`. `molo_look {…, task: "t_…", keep: "<метка>", keepImage?}` сохраняет ответ как наблюдение (нужен `studio.write`; ответ дополняется `{kept: {task, observation, label, image}}` или строкой `not kept: …`; во время пробуждения не сохраняет); картинку `keepImage` видит только владелец в панели. `task.compare` — `mcpfmt.DiffUI` между двумя наблюдениями (для `ui` — по строкам дерева, для остальных — по строкам текста), ответ в `<untrusted>`. Токен с выбранными устройствами не видит в `task.get`, `task.observations` и `task.compare` наблюдения с других устройств. `task: "t_…"` в `molo_do` — баннер с заголовком задачи; `molo_look devices` при `studio.read` добавляет открытые задачи с последней закреплённой заметкой. Седьмое правило instructions: работа на несколько дней живёт в задаче. Отличия от плана — agent-platform.md §5 «Сделано».
- **`molo_look`:** `devices`, `ui` (дерево `mcpfmt.FormatUI` с `eN`), `screen` (скриншот JPEG/PNG как `ImageContent`, `maxSize` ≤ 1568, и `scale`), `state`, `apps` (`{apps: [{package, versionCode}]}`: приложения, которые поставил владелец, без системных, через фиксированную `pm list packages -3 --show-versioncode` в `/v1/adb/run`; `find` фильтрует по имени пакета; подписей и признака debuggable WebView из раздела 1.1 пока нет; установка сборок — только в web-панели, [server.md](server.md) «Приложения»), `activity`, `codes` и `images` (ниже). Имена отличаются от раздела 1.1: там дерево называется `screen`, а скриншот — `shot`; в коде `ui` — дерево, `screen` — картинка. Остальные действия раздела 1.1 — позже.
- **AI в скриптах** ([agent-platform.md](agent-platform.md) §8, [server.md](server.md) «AI в сервере», пакет `internal/ai`): capability `ai` (есть у `assistant`, нет у `viewer` и `automation`; токены `assistant` без своего набора миграция `00019` переводит в `custom` без `ai`) разрешает скрипт с `ai` в `meta.needs`; привязки `ai.summarize`, `ai.translate`, `ai.classify`, `ai.extract` и построители схем `s.*` есть в `molo.d.ts`. Сам MCP модель не вызывает: AI работает только внутри запусков скриптов. Тема `molo_help ai` — API, коды ошибок, бюджеты и пределы защиты от prompt injection.
- **Трафик приложений** ([agent-platform.md](agent-platform.md) §12b, [server.md](server.md) «Трафик приложений», пакет `internal/traffic`): `molo_look traffic {since?, filter?: {host, path, contains, method, status, contentType}, limit? (50, ≤ 200), waitMs? (≤ 30000), captureMinutes? (10, ≤ 30)}` — потоки без заголовков и тел `{id, seq, at, method, url, status, contentType, size, ms, tunnel?, error?}` плюс `last`, `more?`, `mode`, `captureUntil?`; `traffic.get {id}` — поток с заголовками, телом запроса до 4 КБ и ответа до 16 КБ (JSON сжат). Обоим нужна capability `traffic` (есть у `assistant`, нет у `viewer`), ответ — в `<untrusted source="traffic">`, секреты владельца замаскированы, `keep` запрещён. `since`: seq (`last` прошлого ответа), `"task"` (с начала последнего пакета `molo_do` этого токена на устройстве), RFC 3339 или `5m`. Режим устройства выбирает владелец (`off` — ошибка «traffic is off…»; `on-demand` — вызов открывает или продлевает окно захвата агента, HTTPS до него — туннели, а пока трафик закрыт списком запрета, окно не открывается и ответ — `app_blocked`; `always`); без VPN-сайдкара у провайдера — ошибка «traffic is not available…». Тема `molo_help traffic`; в скриптах — `traffic.capture`, `traffic.waitFor`, `traffic.json` с `traffic` в `meta.needs`.
- **WebView и Chrome** (P2b, 2026-12-04; `internal/mcp/web.go`, тема `molo_help web`): через DevTools агента holtdroid (`contract.AgentClient.Targets`, `DevToolsCDP`, `DevToolsSummary`; форматирование — `mcpfmt.FormatAXTree`, `FormatWebFind`, `DiffAXTree`). `molo_look {action: "web", op?, target?, sel?, find?, maxNodes?, limit?, errors?, request?}`: `targets` → `{targets: [{id, type, app, title, url}], hidden?}`; `dom` (по умолчанию) — AX-дерево с `[wN]`, ролями, именами, значениями, атрибутами и `sel=<css>` (`maxNodes` 150, ≤ 400; `sel` — корень `w12` или `css=…`); `text` — видимый текст (`maxNodes` — символы, 12 000, ≤ 20 000); `find {find, limit?}`; `console {errors?, find?, limit?}` → `{console: [{target, level, source, text, url, line}]}`; `network {errors?, find? (URL), limit?}` → `{requests: [{target, id, method, url, status, contentType, size, error}]}` без заголовков и тел; `network {request}` — заголовки и тела (`traffic.Details`, тела до 16 КБ, секреты замаскированы) только при capability `traffic`. Шаги `molo_do` `{"web": "click" | "tap" | "fill" | "type" | "select" | "scroll" | "key" | "navigate" | "wait" | "eval", sel?, value?, url?, key?, dir?, amount?, label?, index?, checked?, submit?, text?, gone?, js?, target?}` идут в одном пакете с нативными; веб-селекторы — `w12`, `css=…`, `text=…` (или просто текст: сначала точное имя), `role=button[name=…]`; шаг без `target` берёт страницу, которой пакет пользовался последней (если она закрылась — другую страницу того же приложения, но не чужого), а в начале пакета — первую страницу; шаг с `target` действует только на неё; шаг ждёт открытую страницу до 5 с (`timeoutMs`); `navigate` — только http(s). `observe: diff` добавляет дифф AX-дерева страницы, которой пользовался пакет (`tree` — её дерево), результаты `eval` — в том же блоке `<untrusted source="web">`. В ленте активности шаги — `web.click`, `web.fill` … с селектором, у `fill` и `type` только длина текста. Capabilities: `web` (чтение — вместе с `screen`, шаги — вместе с `input`) и отдельная `web.eval` для `eval` и `wait {js}`; `web` есть в пресете `assistant`, `web.eval` — ни в одном пресете, только в своём наборе (и не в OAuth-гранте: грант — часть пресета). Статические токены `assistant` без своего набора миграция `00018` переводит в `custom` с прежним набором, как `00017` с `traffic`: новая capability не появляется у старых токенов сама. **Список запрета:** у каждой цели ищется приложение (`Android-Package` из `/json/version`, иначе `/proc/<pid>/cmdline` через `/v1/adb/run`); цели заблокированных приложений (и цели, чьё приложение не определить, пока список запрета не пуст) скрыты из `targets`, по ним `molo_look web` и шаги отвечают `app_blocked`, а CDP-запрос к ним не уходит: Molo всегда сам выбирает цель и передаёт агенту `socket` и `targetId` (пустой `targetId` агент заменил бы первой страницей, в том числе заблокированной). Консоль и сеть — только записи открытых разрешённых страниц: записи закрытых страниц, iframe- и worker-целей, которых нет в списке, и прокси трафика отбрасываются. Активное приложение для веба не проверяется (CDP действует внутри страницы, а не касаниями экрана), но `guard` шагов `molo_do` (заблокированное приложение на переднем плане) действует и для веб-шагов. Ответы — в `<untrusted source="web">` и проходят маску секретов; `keep` можно для `targets`, `dom`, `text`, `find`, но не для `console` и `network`. В скриптах — `web.*` ([agent-platform.md](agent-platform.md) §3.6). **Что видно:** только страницы с включённой WebView-отладкой — Chrome и приложения, собранные debuggable. Включить отладку в release-сборке Molo пока не может: в device mode агент holtdroid не подключает Frida ни к какому пакету и не даёт эндпоинта «включить WebView-отладку в пакете» (раздел 4). Для таких приложений остаётся `molo_look ui`: WebView отдаёт большую часть текста через доступность. **Консоль пока пуста:** агент holtdroid (`06683283`) пишет строки консоли в историю, которую читает `DevToolsSummary`, только пока идёт запись сессии (`cdpPage.handle` отбрасывает `Runtime.consoleAPICalled`, `Runtime.exceptionThrown` и `Log.entryAdded` без записи, хотя `KeepConsole` для этого есть), а Molo записей не ведёт; сеть видна всегда (раздел 4). **Проверено на настоящем устройстве** (`testMCPWeb` в `internal/e2e/mcp_test.go`, redroid 15 в Lima): WebView Shell (`org.chromium.webview_shell`, есть в образе redroid) с `data:`-страницей виден в `targets` с приложением; `fill`, `click`, `wait {text}` в одном `molo_do` с `observe: diff` в `<untrusted source="web">`; `dom` с `[wN]`; `network` — запросы страницы с ошибкой; `eval` без `web.eval` и `molo_look web` у viewer отклоняются.
- **`codes` и `images`** ([agent-platform.md](agent-platform.md) §12, пакет `internal/codes`): `images` — узлы дерева с `Image` в классе (`ImageView`, `ImageButton`, `AppCompatImageView` …) и пустые листья (без текста и детей) площадью ≥ 2% экрана, крупные первыми, до 30: `{ref?, class, id?, desc?, bounds{x,y,w,h}}`; `ref` есть только у узлов, которые попадают в компактное дерево `ui` (у пустого листа без id и описания его нет). Пусто — подсказка про Compose/Flutter и `screen`. `codes {region?}` — один PNG-скриншот в полном разрешении (не больше 16 Мп, иначе ошибка) и дерево; gozxing (`makiuchi-d/gozxing` v0.1.1) читает QR (`QRCodeMultiReader` — несколько на кадре, затем одиночный), DataMatrix, Aztec, EAN-8/13, UPC-A/E, Code 39/93/128, ITF, Codabar с `TRY_HARDER`. Порядок: весь кадр (или `region`), уменьшенный до 1600 px по длинной стороне; кропы `images` с полями 8% (≤ 8, сторона ≥ 48 px, до 1024 px); весь кадр в инверсии (тёмная тема), если ничего не найдено. Бюджет 1.5 с на вызов (`Options.CodeBudget`), одновременно декодируются не больше двух скриншотов на сервер; не уложились — `partial: true` и то, что успели. Ответ `{codes: [{format, text, bytesB64?, ecLevel?, version?, bounds, node?}]}` внутри `<untrusted>`: `bounds` в пикселях устройства (у QR — по краям кода, у 1D — линия сканирования), `node` — `eN` картинки, в которой код нашёлся или лежит; версия QR — по числу кодовых слов данных и уровню коррекции; `bytesB64` — когда байты кода не совпадают с текстом. `region` — селектор (`e12`, `id=qr`) или `x,y,w,h`. Лимит `codes` общий со скриншотами. **Ограничения gozxing:** детекторы DataMatrix и Aztec ищут код от центра картинки, поэтому на целом кадре они находят только код в центре, а остальные — в кропе картинки или в `region`; PDF417 gozxing не читает. Коды рисует `internal/widgets` (gozxing и boombuler/barcode для Aztec и PDF417): виджеты, карты Wallet и шаг `camera` (`widgets.CodePNG`).
- **`molo_do`:** шаги `tap` (`count`, `holdMs`), `long_press`, `swipe` (направление пальца или `from`/`to`), `type` (`into`, `submit`), `key`, `back`, `home`, `recents`, `launch` (пакет; сервер сам вызывает `monkey --pct-syskeys 0 -p <пакет> -c android.intent.category.LAUNCHER 1` через `/v1/adb/run` агента: без `--pct-syskeys 0` monkey на redroid без физических клавиш падает с кодом 251; другой ненулевой код возвращается как ошибка с последней строкой вывода monkey, имя пакета проверяется регуляркой — capability `adb` агенту этим не выдаётся), `open_url`, `wait_for` (селектор, `gone` или `{ms}`), `camera` (`{code: {format, text}}`, `{image: "<base64>"}` до 2 МиБ, `"off"`, `"black"`; capability `input`, [server.md](server.md) «Камера»); `open` и `wait` из раздела 1.2 — синонимы. `observe`: `diff` (по умолчанию, `mcpfmt.DiffUI`), `tree`, `none`; `shot` в observe — позже. Каждый шаг с селектором ждёт свой элемент до 5 с (как auto-wait в Playwright). Пакет — до 25 шагов, `timeoutMs` ≤ 50 000; весь вызов, включая пробуждение и observe, укладывается в 50 с: шаги заканчиваются не позже 45 с, последние 5 с оставлены на observe.
- **Как исполняется:** сервер ходит в агент устройства напрямую по `run.agentUrl` от провайдера (та же выборка, что у `/d/{id}/agent`), мимо allowlist браузерного прокси: читает `/v1/device/ui`, сам разрешает селектор в координаты и шлёт `/v1/device/input` и `/v1/device/actions/{action}` (Go-клиент `contract.AgentClient`). `/v1/device/act` агента не используется: его `ActTarget` не выражает словарь раздела 2.
- **Пробуждение:** спящее или упавшее устройство `molo_do` и `molo_look ui|screen|codes|images|state|apps|traffic|traffic.get` будят сами и ждут его до 45 с (не дольше бюджета вызова); засыпающее (`stopping`) будят, когда оно остановится. Не успело — ответ `status: "starting"`, агент повторяет вызов; запуск упал — ошибка с `reason` провайдера сразу, без ожидания до конца. Пока сервер делает снапшот или restore устройства, пробуждение сразу отвечает ошибкой `the device is busy: a snapshot is being taken / restored`; снапшотов в MCP пока нет. Пауза владельца прерывает ожидание `molo_do`. Перед первым шагом каждого `molo_do` сервер шлёт агенту `unlock` (`KEYCODE_WAKEUP` и `wm dismiss-keyguard`): redroid примерно в трети загрузок поднимает keyguard, который через 10 с гасит экран, а узлы SystemUI в дереве `ui` скрыты, так что на экране блокировки селекторы ничего не находят. Замок, поставленный владельцем, `molo_do` тоже снимает; остановить агента — это пауза. `molo_look ui|screen|codes|images` тоже сначала шлёт `unlock`: без зрителя сервер через 30 с выключает экран ([server.md](server.md) «Экран без зрителя», [agent-platform.md](agent-platform.md) §12a), а скриншот выключенного экрана чёрный; после вызова отсчёт 30 с начинается заново. `state`, `apps`, `activity` и `devices` экран не трогают. В holtdroid то же исправлено для device mode в агенте (решение #231, holtdroid `eed74d1c`).
- **Селекторы:** `eN`, текст (точный → без регистра → content-description), `text~=`, `text=/re/i`, `id=`, `desc=`, `desc~=`, `role=…[name=|name~=]`, `at=x,y`, `>>` (внутри), `nth=`, `near=`, массив запасных вариантов, координаты `[x, y]` и `{x, y}`. `eN` — позиция в текущем дереве, без проверки `generation`. `css=`, веб-дерево, объектная форма, `at` с `space`/`rx` и учёт «дрейфа» — позже.
- **Ввод текста** — `DeviceInput{text}` агента holtdroid: пока у агента есть канал буфера обмена scrcpy (в device mode он есть), текст кладётся в буфер устройства и вставляется `KEYCODE_PASTE`, поэтому кириллица, CJK и эмодзи вводятся как есть (проверено на redroid 15: «Привет», «Ünïcode 日本 👋 ok»). Побочный эффект: введённый текст остаётся в буфере обмена устройства, а синхронизация буфера в панели отдаёт его в браузер владельца; лента активности текст не хранит, буфер — хранит. Без канала буфера агент откатывается на `input text`, а он на не-ASCII падает с ошибкой (exit 255, видна агенту как `failedStep`), а не вводит мусор. IME Bridge (раздел 2.3) остаётся планом. Мультитач (`pinch`) — позже.
- **Активность:** события `call` и `step` (раздел 3.2: `running` до шага и `ok`/`failed` после, координаты и `bounds`, у `type` только длина текста) и `lease` (смены держателя, очередь, действия владельца). Кольцо на 500 событий на устройство **в памяти сервера**: рестарт его очищает, sqlite-журнал на 30 дней — позже. SSE `GET /api/v1/devices/{id}/activity` повторяет кольцо при подключении (`since`, `Last-Event-ID`). id событий начинаются со времени старта сервера в микросекундах: после рестарта они больше прежних, и переподключившийся `EventSource` с `Last-Event-ID` получает новые события, а не теряет их. Вкладка Agent на странице устройства показывает ленту, задачу и кнопки.
- **Очередь устройства, пауза и перехват** ([agent-platform.md](agent-platform.md) §7, [server.md](server.md) «Очередь устройства»): один исполнитель на устройство, приоритеты владелец > `molo_do` > запуск скрипта > расписание. `molo_do` ждёт в очереди до `waitMs` (10 с, ≤ 30 с) и держит устройство ещё 120 с после пакета; занято — `device_busy` с `holder`, `position`, `retryAfterMs`. `POST /api/v1/devices/{id}/agent-control {action: pause | resume | stop | takeover | release}`; флаги и перехват хранятся в sqlite (`device_lease`) и переживают рестарт. На паузе `molo_do` отвечает `paused_by_owner`, после стопа — `stopped_by_owner`, при перехвате — `device_busy` с `holder.kind: owner`, а перехват посреди пакета — `preempted_by_owner` (все `isError` с подсказкой); проверка — перед каждым шагом и во время ожиданий. `molo_look` lease не берёт и работает; `state` показывает `lease`. `released_by_owner` приходит в ленту активности; сводки действий владельца и прерывания касанием пока нет.
- **Подтверждения владельца** (`internal/approvals`, раздел 6.2): шаг `molo_do` `{"confirm": "Pay 4.99 €"}` (до 120 символов) создаёт запрос `ap_…`; владелец отвечает Allow или Deny в панели (вкладка Agent устройства и страница Devices; `GET /api/v1/approvals`, `POST /api/v1/approvals/{id}`). Пакет ждёт ответа до 20 с в пределах бюджета вызова, потом отвечает `awaiting_owner {approval, expiresAt, completed}`. Агент повторяет тот же `molo_do` с `approval`: одобрение привязано к токену, устройству и дайджесту шагов, используется один раз, и пакет продолжается с шага `confirm`. Отказ — `denied_by_owner`; без ответа 10 минут — тоже `denied_by_owner` с `reason: expired`. Не больше 5 запросов за 10 минут на токен (`rate_limited`). В скрипте шаг `confirm` в `device.do` ждёт до 10 минут и бросает `denied_by_owner`. Запросы живут в памяти: рестарт их сбрасывает, и агент спрашивает снова. Запросы и ответы — события `approval` в ленте активности. Эвристики «похоже на оплату», push и «всегда разрешать» пока нет.
- **Список запрета приложений** (`internal/appblock`, раздел 6.3; таблица `app_blocks`, миграция `00015`): у каждого устройства — категории `banking` (банки, платёжные и крипто-кошельки), `passwords` (менеджеры паролей и аутентификаторы) и `molo` (пакеты `dev.molo.*`), по умолчанию все включены, плюс пакеты, которые владелец блокирует (`blocked`) или пропускает (`allowed`). Активное приложение — пакет корня дерева `/v1/device/ui`. Пока оно в списке, `molo_look ui|screen|codes|images` отвечает `{status: "app_blocked", app, reason}` вместо экрана, а `molo_do` и `device.do` — `app_blocked`: проходят только `home`, `confirm`, `wait_for {ms}` и `camera` `"off"`/`"black"`; `launch` заблокированного пакета отклоняется, observe после шага заменяет экран заглушкой. Пакет проверяется при каждом чтении дерева, в том числе пока шаг ждёт селектор, а `screen` и `codes` перечитывают дерево после снимка: приложение, открывшееся посреди шага, тоже закрыто. `molo_look apps` помечает такие пакеты `blocked`. Панель: вкладка Agent устройства → «Apps agents can't use» (`GET/PUT /api/v1/devices/{id}/app-blocks`). Уведомлений и Frida в Molo ещё нет, поэтому их части раздела 6.3 не сделаны.
- **Секреты:** текст всех ответов инструментов (и ошибок) и `task`/`note`/селектор/`error` в ленте, а также наблюдения, заметки, заголовки и цели задач до записи в sqlite проходят через маску `internal/vars`: значения секретов владельца — как есть, в base64, hex, URL-кодировке и с экранированием JSON — заменяются на `***` (секреты не короче 4 символов; [server.md](server.md) «Переменные и секреты»). В маску входят и пароли и TOTP-сиды логинов; лог, результат запуска скрипта и всё, что устройство возвращает скрипту, дополнительно маскируются значениями, которые ввёл этот запуск (включая TOTP-коды).
- **Безопасность:** текст экрана в ответах обёрнут в `<untrusted source="screen">…</untrusted>` (теги `<untrusted` и `</untrusted` внутри текста в любом регистре и с пробелами экранируются как `<\untrusted`, `<\/untrusted`, чтобы приложение не закрыло блок раньше времени), правило повторено в instructions сервера, описаниях инструментов и `molo_help`. Лимиты на токен (`x/time/rate`): 120 шагов и вызовов в минуту (запас 60), 30 скриншотов и `codes` в минуту (запас 10); превышение — `rate_limited` с `retryAfterMs`; лимитеры отозванного токена удаляются. Audit — строка slog `mcp.tool` (инструмент, действие, устройство, id токена, результат, длительность) без `note`, текста и селекторов; `agent.control` — при каждом действии владельца над очередью.
- **Проверено на настоящем устройстве** (`internal/e2e/mcp_test.go`, `scripts/e2e-lima.sh`, redroid 15 в Lima, агент holtdroid в device mode; [e2e.md](e2e.md)): токены `assistant` и `viewer` через UI API; go-sdk клиент по Streamable HTTP с bearer видит `molo_do`, `molo_help`, `molo_look`, `molo_studio` у ассистента и только `molo_help`, `molo_look`, `molo_studio` у viewer, а `molo_do` от viewer отклоняется (`unknown tool`); `molo_look devices`; `molo_do` на спящем on-demand устройстве будит его и проходит `home`, `launch com.android.settings`, `wait_for "Search settings"`, `tap`, `type` в поле поиска, `wait_for "text=Wi-Fi"`; `observe: diff` — непустой ответ в `<untrusted source="screen">` (после смены экрана — `screen: A -> B` и дерево, после `Clear query` — строки `- …`); ввод «Привет»; `back`; `molo_look screen` — JPEG 576×1024 при экране 1080×1920; `molo_look ui` — дерево с `eN`; SSE активности повторяет события `call`/`step` (`launch`, `type` с `chars` без текста, имя токена с `X-Molo-Client`, `note`, `task`); пауза владельца — `paused_by_owner`, `molo_look` при этом работает, после `resume` `molo_do` снова проходит.
- **Позже:** остальной `molo_studio` ([agent-platform.md](agent-platform.md)), push через relay (Web Push есть, [server.md](server.md) «Web Push») и эвристика подтверждений, пресет «Разработчик», `notifications`, включение WebView-отладки в release-приложениях (Frida), `web.shot`, вложение AX-дерева WebView в `ui`, подписи в `apps`, `logs`, `files`, остальные capabilities раздела 6.1 (сейчас есть `screen`, `input`, `studio.read`, `studio.write`, `skills.run`, `wallet`, `notify`, `traffic`, `web`, `web.eval`, `ai`), stdio-мост `molo mcp` и `X-Molo-Client` от него (заголовок уже принимается), Frida (раздел 4), MCP Prompts и Resources, метрика `molo_mcp_tool_calls_total`, оверлей касаний поверх видео.

## 0. Принципы

1. **Мало инструментов, глубокий каталог.** Агент видит 4 инструмента. Схемы входа плоские: `action` + свободный объект параметров, шаги `molo_do` — массив объектов без перечисления всех форм в JSON Schema. Только так схемы укладываются примерно в 700 токенов. Подробности по действию агент получает по запросу или в ответе на ошибку.
2. **Один словарь для нативного UI и веба.** Одни и те же селекторы, жесты и observe работают и в `molo_do`, и в JS-навыках.
3. **Агент действует на виду.** У каждого вызова и каждого шага может быть комментарий `note`. Владелец видит в приложении и в браузере, что агент делает и зачем, и может в любой момент нажать «Пауза», «Перехватить» или «Стоп».
4. **Рискованное не попадает в нативные приложения.** Фейковая геопозиция, Frida-скрипты, adb shell, сетевые правила и камера из файла есть только в MCP и в web-панели, и каждая из этих возможностей включается отдельным флагом. Каталог и `molo_help` показывают токену только то, что ему разрешено.
5. **Скрипт — обычный TypeScript-модуль** *(было: JS-файл навыка; agent-platform.md §3)*. Агент пишет его для себя и запускает повторно без LLM. Когда навык ломается, он сообщает, где именно, и агент его чинит. Включить навык в расписание может только владелец.
6. **Без записи экрана.** Скриншоты, которые берёт агент, по умолчанию не сохраняются. Журнал активности хранит текст, а не картинки.

## 1. Поверхность инструментов

Транспорт тот же, что в holtdroid: `POST /api/v1/mcp`, Streamable HTTP в stateless-режиме с `JSONResponse` (`modelcontextprotocol/go-sdk`, `StreamableHTTPOptions{Stateless, JSONResponse}` в `internal/api/mcp.go`). Есть stdio-мост `molo mcp` в клиенте для десктопа (как `holtdroid mcp` в `cmd/holtdroid-connect`). Аутентификация — токен `mo_…` со scope `mcp` и набором capabilities (раздел 6).

Следствия stateless-режима, которые учитывает весь документ:
- **Нет `Mcp-Session-Id` и нет данных `initialize` на последующих вызовах.** `clientInfo.name` серверу на вызове инструмента недоступен. Имя агента берётся из имени токена; stdio-мост, который сам видит `initialize`, передаёт `clientInfo.name` заголовком `X-Molo-Client`.
- **Нет запросов сервер → клиент.** Ни elicitation, ни sampling, ни progress-уведомлений во время вызова. Долгие ожидания (подтверждение владельца, длинный навык) возвращаются статусом и токеном продолжения, а не держат соединение.
- **Таймауты клиентов.** Многие клиенты обрывают вызов примерно через 60 с. Сервер отвечает не позже чем через 50 с: `timeoutMs` пакета ограничен 50 000, при нехватке времени возвращается `{status: "running", resume: "rs_…"}`, и агент дочитывает результат тем же вызовом с `resume`.

| Инструмент | Аннотации | Назначение |
|---|---|---|
| `molo_look` | `readOnlyHint: true`, `idempotentHint: true`, `openWorldHint: false` | Наблюдение: устройства, экран, скриншот, веб, уведомления, состояние, приложения, логи, файлы, активность |
| `molo_do` | `readOnlyHint: false`, `destructiveHint: true`, `openWorldHint: false` | Пакет шагов на одном устройстве: жесты, ввод, приложения, веб, камера, буфер, файлы, ожидания |
| `molo_studio` *(было `molo_skill`)* | `readOnlyHint: false`, `destructiveHint: true`, `openWorldHint: false` | Задачи, скрипты, виджеты, Wallet, переменные, `notify`, история git ([agent-platform.md](agent-platform.md) §2) |
| `molo_help` | `readOnlyHint: true`, `idempotentHint: true`, `openWorldHint: false` | Схема любого действия или шага, синтаксис селекторов, плейбуки |

Аннотации — подсказки, а не защита: клиент не обязан им следовать, сервер им не доверяет. Все ограничения проверяются на сервере (раздел 6).

### Почему четыре

- **Отдельный инструмент для чтения.** Разрешения в клиентах выдаются по имени инструмента: в Claude Code можно занести `mcp__molo__molo_look` в allow-список и оставить подтверждение для `molo_do`. Часть клиентов дополнительно смотрит на `readOnlyHint`. Если чтение и действие объединить в один инструмент, это разделение пропадает.
- **Навыки отделены от `molo_do`.** Навык — код, который потом выполняется без присмотра. Это другой класс риска (`skills.write`), и клиенту полезно спрашивать о нём отдельно.
- **`molo_help` вместо `discover`.** Каталог из holtdroid (`internal/api/mcp_catalog.go`) остаётся, но базовые схемы трёх рабочих инструментов не раздуваются. Неизвестное или неполное действие в любом инструменте возвращает схему именно этого действия, как в holtdroid, поэтому `molo_help` нужен редко. Можно было уместиться в три инструмента, сложив help в `molo_look`. Отдельный help почти ничего не стоит в схеме, а LLM его находит лучше.
- **Пять и больше инструментов** (`molo_web`, `molo_device`, …) возвращают нас к проблеме перегруза. Веб-шаги должны идти в одном пакете с нативными (нажать в приложении, дождаться WebView, заполнить поле), поэтому отдельный веб-инструмент только мешает.

Общие поля всех вызовов: `device` (id или имя; если устройство одно, можно не указывать), `note?` (комментарий агента, раздел 3), `task?` (название текущей задачи).

### 1.0 Форма ответов

- **Текст по умолчанию.** Деревья, диффы и результаты — компактный текст (`mcpfmt`), не JSON: так в разы меньше токенов. Короткие объекты-результаты (`ok`, `failedStep`, `status`) — JSON внутри `TextContent`.
- **Без `outputSchema` и `structuredContent`.** У инструмента с десятком действий одна схема выхода бессмысленна, а `structuredContent` по спецификации надо дублировать текстом, что удваивает токены. Если клиентам он понадобится, добавим позже только для `molo_studio script.run`.
- **Изображения — `ImageContent`** (base64, `image/jpeg` по умолчанию), как в `dispatch` holtdroid. Не больше одного изображения на ответ, длинная сторона не больше 1568 px (`maxSize` по умолчанию 1024).
- **Лимит вывода.** Текст режется по `maxOutputBytes` (около 24 КБ) с подсказкой сузить запрос, как в holtdroid. Изображения в этот лимит не входят, поэтому JPEG ограничен отдельно (около 300 КБ, качество снижается до попадания). Ориентир — лимит клиента: Claude Code по умолчанию принимает до 25 000 токенов на ответ инструмента.
- **Ошибки — результат с `isError: true`** и подсказкой в тексте, а не ошибка протокола, чтобы модель видела подсказку и могла исправиться.
- **Недоверенный текст** (экран, DOM, уведомления, логи, содержимое QR) помечается в выводе (раздел 6.5).

### 1.1 `molo_look` — действия

| `action` | Аргументы | Возвращает |
|---|---|---|
| `devices` | – | `[{id, name, state, mode, foreground{package, activity}, capabilities, skillsNeedRepair}]` |
| `screen` | `find?` (селектор), `within?`, `depth?`, `all?` | Компактное дерево с `eN`-ссылками (`mcpfmt.FormatUI`) и `generation`. Если на экране отлаживаемая WebView или Chrome, её AX-дерево (`mcpfmt.FormatAXTree`, `wN`-ссылки) вкладывается под узел WebView. Вложение — новая работа, в holtdroid это два отдельных вызова |
| `shot` | `maxSize?=1024`, `crop?` (селектор или `{x,y,w,h}`), `format?` (`jpeg`\|`png`) | Изображение и `scale`. Координаты из скриншота можно передавать в `at` с `space:"shot"` |
| `web` | `op`: `targets`\|`dom`\|`text`\|`find`\|`console`\|`network`; `target?`, `find?` | CDP-взгляд на Chrome или WebView: AX-дерево с `wN`, текст, консоль, сеть. Capability `web` |
| `notifications` | `package?`, `since?`, `limit?` | Inbox уведомлений гостя (Bridge NotificationListener; в holtdroid чтения уведомлений нет, это новое). Уведомления пакетов из списка запрета не отдаются, коды подтверждения маскируются (раздел 6.3) |
| `state` | `fields?` | Активное приложение, буфер обмена, ориентация, локаль, тема, батарея, сеть, громкость. Геопозиция — только при capability `location` |
| `apps` | `find?` | Установленные пакеты: метка, версия, есть ли debuggable WebView |
| `logs` | `kind`: `logcat`\|`crash`\|`anr`; `package?`, `grep?`, `lines?` | Логи для разработчика. Capability `dev` |
| `files` | `path?` (по умолчанию `/sdcard/Download`) | Список файлов. Capability `files` |
| `activity` | `since?`, `limit?` | Свой журнал на устройстве, чтобы агент после обрыва связи увидел, что успел сделать и что нажимал владелец |

### 1.2 `molo_do` — пакет шагов

```jsonc
{
  "device": "pixel",
  "task": "Активировать акции в ГастроМаркете",   // баннер задачи (раздел 3.1)
  "note": "Открываю раздел акций",                 // комментарий ко всему вызову
  "steps": [ /* ≤ 25 шагов */ ],
  "observe": "diff",                               // none | diff | tree | shot | diff+shot | tree+shot
  "timeoutMs": 30000,                              // ≤ 50000 (раздел 1)
  "approval": "ap_…",                              // продолжение после подтверждения владельцем (раздел 6.2)
  "resume": "rs_…"                                 // дочитать результат пакета, не уложившегося в 50 с
}
```

У каждого шага один ключ-глагол и общие поля `note?`, `optional?` (ошибка не прерывает пакет), `timeoutMs?`. Глаголов 14; редкие варианты — опции, а не отдельные глаголы.

| Шаг | Форма | Пояснение |
|---|---|---|
| `tap` | `{tap: sel \| at, count?=1, holdMs?}` | Касание. `count:2` — двойное, `holdMs` — долгое (700 мс, если указано `true`). Для `wN` — настоящее касание по координатам элемента, а не JS-click (как `web.run tap` в holtdroid) |
| `swipe` | `{swipe: {from, to} \| {dir, on?, distance?}, ms?, holdMs?}` | `dir`: `up`\|`down`\|`left`\|`right`. `holdMs` — удержание перед движением, то есть drag |
| `pinch` | `{pinch: "in" \| "out", on?, scale?=2}` | Двумя пальцами (новое, раздел 2.3) |
| `scroll` | `{scroll: dir, in?, until?: sel, max?=10}` | Листать, пока не появится `until` |
| `type` | `{type: text, into?: sel, submit?, clear?, secret?}` | Ввод. `secret:true` или поле-пароль маскируют ввод в активности |
| `key` | `{key: "back" \| "home" \| "recents" \| "enter" \| "notifications" \| "quick-settings" \| "lock" \| "unlock" \| "rotate" \| "volume-up" \| "volume-down" \| "mute"}` | Системные клавиши и действия (бывшие `device.set action` и `key`) |
| `wait` | `{wait: sel, gone?}` / `{wait: {activity}}` / `{wait: {idle: true}}` / `{wait: {ms}}` | Ожидание появления, исчезновения, успокоения экрана или просто паузы (не больше 10 с) |
| `open` | `{open: "com.pkg" \| "https://…" \| "intent://…"}` | Запуск приложения или deep link |
| `app` | `{app: "restart" \| "stop" \| "clear-cache" \| "clear-webview" \| "clear-data" \| "install" \| "uninstall", package?, file?}` | `clear-data`, `install` и `uninstall` требуют capability `apps`. `install` берёт APK из `file` (ссылка из шага `file`) |
| `web` | `{web: "click" \| "fill" \| "select" \| "navigate" \| "wait" \| "eval", sel?, value?, url?, js?, target?}` | DOM-уровень через CDP (`contract.CDPRequest`). `eval` требует capability `web.eval` |
| `camera` | `{camera: {file: ref} \| {code: {format, text}} \| "bars" \| "off", loop?}` | Подать картинку, видео или сгенерированный баркод в камеру гостя (HAL из #155). Capability `camera` |
| `clipboard` | `{clipboard: text}` | |
| `file` | `{file: "put" \| "get", to?: "downloads" \| "media", path?, url?, data?, local?}` → `ref` | Положить файл в `/sdcard/Download` или в медиатеку (для камеры и навыков) либо забрать. `local` (путь на компьютере агента) понимает только stdio-мост: он сам читает файл и загружает его. `get` отдаёт текст до 24 КБ или изображение; остальное — ссылкой на скачивание для владельца. Capability `files` |
| `confirm` | `{confirm: "Оплатить 349 ₽?"}` | Агент сам просит подтверждения владельца перед следующим шагом |
| Рискованные | `{geo: {lat, lng, accuracy?} \| "reset"}`, `{network: {vpn?, profile?, rules?}}`, `{frida: {script \| slug, params?}}`, `{adb: "shell …"}` | Только при соответствующих capabilities (раздел 7). Токену без них не показываются ни в каталоге, ни в подсказках |

Результат: `{ok, completed, failedStep?, error?, hint?, status?, approval?, resume?, scale, generation, activityId}` и `observe` (дифф или дерево текстом, скриншот — `ImageContent`). При ошибке селектора `hint` подсказывает близкие совпадения («Не найдено text=Акции; есть text=Акции и скидки (e14), desc=Promotions (e22)»).

### 1.3 `molo_skill` (заменён)

> Заменён инструментом `molo_studio`: действия, аргументы и capabilities — [agent-platform.md](agent-platform.md) §2. Таблица ниже — историческая; правило «расписания включает только владелец» действует.

| `action` | Аргументы | Возвращает |
|---|---|---|
| `list` | `find?` | `[{slug, name, description, version, schedule?, scheduleActive, lastRun{status, at}, needsRepair, drift, secrets}]` |
| `get` | `slug`, `version?` | Исходник и метаданные |
| `save` | `slug`, `source`, `note?` | Новая версия. Перед сохранением статическая проверка (раздел 5.6). Требует `skills.write` |
| `run` | `slug` \| `source` (одноразовый, требует `skills.write`), `params?`, `dryRun?`, `watch?` (замедлить и подсветить шаги) | `{status: ok \| running \| needs_repair \| awaiting_owner \| failed, run, outputs, log, failure?}`. Если навык не уложился в 50 с — `running` и `run`; результат дочитывается через `log` |
| `log` | `slug`, `run?` | Журнал и результат запуска |
| `rollback` | `slug`, `version` | Требует `skills.write` |
| `delete` | `slug` | Мягкое удаление, держится 30 дней. Требует `skills.write` |

Расписания и триггеры из MCP не включаются. Агент пишет их в meta навыка (`schedule`, `on`), а включает владелец в приложении или web-панели (раздел 5.7). Так подключённый агент, которого увели инъекцией из содержимого экрана, не может сам закрепиться на устройстве.

### 1.4 `molo_help`

`{topic?: "selectors" | "steps" | "<action>" | "<step>" | "skills-api" | "playbook:<name>"}`. Без аргументов возвращает оглавление, отфильтрованное по capabilities токена. Плейбуки: `use-device`, `web-and-webview`, `write-skill`, `repair-skill`, `debug-app`. Те же тексты отдаются как MCP Prompts и Resources (`molo://help/*`), как в `internal/api/mcp_guides.go`, но `molo_help` остаётся основным путём: Resources и Prompts поддерживают не все клиенты, а модель сама до них не дотягивается. Встроенный бандл скилла (`skills/molo/SKILL.md`, по образцу `skills/embed.go`) отдаётся ресурсом `molo://skill` и через `molo_help`, а не через `skills.sync`.

### 1.5 Три примера вызовов

Посмотреть экран:

```json
{"tool": "molo_look", "arguments": {"device": "pixel", "action": "screen", "find": "role=button"}}
```

Пакет действий с комментариями:

```json
{"tool": "molo_do", "arguments": {
  "device": "pixel",
  "task": "Найти рецепт пасты в браузере",
  "note": "Открываю Chrome и ищу рецепт",
  "steps": [
    {"open": "com.android.chrome"},
    {"tap": "id=com.android.chrome:id/search_box_text", "note": "Поле поиска"},
    {"type": "паста карбонара рецепт", "submit": true},
    {"wait": "css=#search a h3", "note": "Жду выдачу"},
    {"tap": "css=#search a h3 >> nth=0", "note": "Открываю первый результат"}
  ],
  "observe": "diff"
}}
```

Запустить навык:

```json
{"tool": "molo_studio", "arguments": {"action": "script.run", "slug": "gastromarket-promos", "note": "Еженедельная проверка акций по просьбе владельца"}}
```

## 2. Селекторы и жесты

### 2.1 Единый синтаксис

Селектор — строка или объект. Строковая форма похожа на Playwright, её LLM пишут уверенно. Парсер новый: в holtdroid есть только `ActTarget{ref|text|id|desc|x,y}` и стратегии Appium в `mcpfmt` (`matchSelector`, `simpleXPathMatch`).

| Форма | Смысл | Где ищется |
|---|---|---|
| `e12`, `w34` | Ссылка из последнего `screen`/`web dom` (проверяется `generation`; устаревшая ссылка даёт ошибку с подсказкой) | Нативное дерево / DOM |
| `"Активировать"` или `text=Активировать` | Текст: сначала точное совпадение, затем без регистра и пробелов по краям | Нативное дерево (включая то, что WebView отдаёт в доступность) |
| `text~=актив` | Подстрока без регистра; `text=/акци[ия]/i` — регулярка | |
| `id=promo_activate` | resource-id, пакет можно не указывать; в вебе — DOM id | |
| `desc=Корзина` | content-description / aria-label | |
| `role=button[name~=Активир]` | Роль: нативный класс сводится к ролям `button`, `textbox`, `checkbox`, `switch`, `image`, `link`, `tab`, `list`, `item`; в вебе — ARIA-роль | Оба дерева |
| `css=.promo-card button` | CSS-селектор | Только веб |
| `at=540,1820` | Координаты устройства | |

XPath не входит в словарь: в holtdroid есть только упрощённое сопоставление (`simpleXPathMatch`), а `role`, `>>` и `near` покрывают те же случаи и проще для модели.

Комбинаторы:
- `A >> B` — B внутри A (`within`): B — потомок A в дереве. Пример: `id=card_milk >> role=button[name=Активировать]`; `text~=Молоко >> …` не сработает, если текст — лист без детей (тогда `near=`).
- `>> nth=2` — индекс среди совпадений, с нуля; `nth=-1` — последний.
- `A >> near=B` — ближайший к B (полезно для «кнопка рядом с подписью»).
- Массив `["id=act_btn", "text=Активировать"]` — запасные варианты по порядку. Попадание в запасной вариант записывается как «дрейф» (раздел 5.4).

Объектная форма для случаев, когда строку неудобно экранировать: `{text, textContains, textRegex, id, desc, role, name, css, within, near, nth, scope: "native" | "web" | "auto", target}`.

Как выбирается дерево (`scope: auto`): `css=` идёт в DOM через CDP; остальное ищется сначала в нативном дереве. UiAutomator видит часть содержимого WebView через доступность (тексты и ссылки, но не всегда поля и кнопки без подписей), поэтому «нажать текст в WebView» часто работает и без CDP. Если в нативном дереве совпадения нет, а на экране есть отлаживаемая WebView или Chrome и у токена есть `web`, поиск продолжается в DOM. Действие над DOM-элементом — по умолчанию настоящее касание по его координатам, переведённым из CSS-пикселей в экранные (как `web.run tap` в holtdroid).

### 2.2 Координаты

- `at: [x, y]` — пиксели устройства.
- `at: {x, y, space: "shot"}` — пиксели последнего скриншота; сервер умножает на `scale`.
- `at: {rx, ry}` — доли экрана (0..1).
- `at: {on: sel, rx?, ry?}` — точка внутри элемента (по умолчанию центр).

### 2.3 Жесты

Перечислены в 1.2: `tap` (с `count` и `holdMs`), `swipe` (с `holdMs` для перетаскивания), `pinch`, `scroll` с `until`. Скорость по умолчанию человеческая (swipe 300 мс), чтобы приложения не принимали её за fling.

Что есть в holtdroid и что нет: агент сейчас вводит через `input` (`contract.DeviceInput`: `tap`, `long-press`, `swipe`, `text`, `key`). Мультитач и drag с удержанием через `input` не сделать; два указателя умеет только браузерный клиент scrcpy (`web/src/lib/scrcpy.ts`). Поэтому `pinch`, `swipe` с `holdMs` и `tap` с `count:2` без задержки требуют нового: агент открывает собственный control-сокет scrcpy и шлёт `INJECT_TOUCH_EVENT` с несколькими `pointerId`. Ввод текста через `input text` не умеет кириллицу, CJK и эмодзи, поэтому `type` идёт через IME Bridge — это тоже новое.

### 2.4 Observe

`diff` по умолчанию: `mcpfmt.DiffUI` или `mcpfmt.DiffAXTree` — строки `+`/`-`. Если сменилось больше половины экрана, приходит полное дерево. `shot` добавлять только для canvas, Flutter, игр и проверки вёрстки. Правило «текст важнее картинки» переходит из holtdroid без изменений.

## 3. Видимость действий агента

### 3.1 Комментарии и задачи

- `note` (до 200 символов) — на вызове и на любом шаге. Это «что и зачем делаю» простыми словами: «Закрываю всплывающее окно с опросом».
- `task` (до 80 символов) — задача верхнего уровня. Можно передать id `t_…` постоянной задачи ([agent-platform.md](agent-platform.md) §5), тогда баннер — её заголовок. Она висит баннером, пока агент её не сменит, не передаст `task: null` или не замолчит на 5 минут. Состояние задачи хранится в агенте устройства рядом с флагом паузы (сервер MCP stateless). Сервер группирует события по задаче и показывает в журнале одну строку на задачу с раскрывающимися шагами.
- Нет `note` — показываем автоописание шага: «Нажатие: «Активировать» (кнопка)».
- Имя агента: имя токена плюс `X-Molo-Client` от stdio-моста, если есть (например «Claude Code · ноутбук»). Без моста — только имя токена: в stateless-режиме `clientInfo` из `initialize` на вызове недоступен.
- `note` и `task` — текст от агента, а значит потенциально от инъекции. Клиенты показывают их как текст, без ссылок и разметки.
- Навыки пишут комментарии через `note(text)` в коде и автоматически получают задачу «Навык: <name>».

### 3.2 Поток активности (новый контракт)

`GET /api/v1/devices/{id}/activity` — SSE для web-панели и нативных клиентов (общий слой KMP). `?since=<id>` — дочитать пропущенное после переподключения. События шагов MCP публикует api, события навыков — агент устройства (раздел 5.2); api сводит оба источника в один поток.

```jsonc
{"id": "act_9f2", "at": "2026-12-03T10:15:02.120Z",
 "actor": {"kind": "agent", "name": "Claude Code · ноутбук", "token": "tok_3"},   // agent | skill | owner
 "type": "step",          // task | note | step | observe | approval | control | skill
 "task": "Активировать акции в ГастроМаркете",
 "step": {"kind": "tap", "selector": "text=Активировать >> nth=0",
          "bounds": [64, 1210, 1016, 1330], "at": [540, 1270],
          "text": null, "masked": false},
 "note": "Активирую скидку на молоко",
 "status": "ok", "ms": 412,
 "screen": {"w": 1080, "h": 2400, "rotation": 0}}
```

`type: "step"` уходит дважды: `status: "running"` до выполнения (чтобы подсветка появилась раньше касания) и `ok`/`failed` после. Ввод с `secret` или в поле-пароль приходит как `"text": "•••• (8)"`, `masked: true`.

### 3.3 Как это выглядит

Web-панель и нативные клиенты рисуют поверх видео (координаты устройства переводятся в координаты холста по `screen`):
- **Рябь** в точке касания; след для swipe и drag; два пальца для pinch.
- **Рамка** вокруг `bounds` цели на время шага; красная, если шаг упал.
- **Баннер задачи** сверху: аватар агента, `task`, последний `note`, счётчик шагов, кнопки «Пауза», «Перехватить» и «Стоп».
- **Лента** справа (web) или выдвижная панель (мобильные): задачи → шаги → комментарии со временем.
- **Индикатор присутствия:** «Агент подключён» горит, пока за последние 60 с был хотя бы один вызов.

### 3.4 Управление со стороны владельца

`POST /api/v1/devices/{id}/agent {op: "pause" | "resume" | "takeover" | "release" | "stop"}`. *(В коде маршрут — `agent-control`, см. «Что уже сделано»; флаг переезжает в lease и очередь устройства — [agent-platform.md](agent-platform.md) §7.)*

| Режим | Что происходит с агентом |
|---|---|
| Пауза | Текущий шаг доделывается, остальные не выполняются. `molo_do` и `molo_studio script.run` отвечают `paused_by_owner` с подсказкой «дождись resume, проверь molo_look activity». `molo_look` работает |
| Перехват | То же, но владелец управляет экраном сам. После «Вернуть» агент получает `released_by_owner` и сводку того, что владелец сделал (без набранного текста) |
| Стоп | Пакет или навык прерывается, задача закрывается, агент получает `stopped_by_owner` и указание не продолжать без новой команды. Можно сразу отозвать токен |
| Касание владельца во время пакета | Пакет прерывается на текущем шаге с `interrupted_by_owner`. Агент не борется с человеком за экран |

*(Заменено: флаг держит сервер в `device_lease` в sqlite, agent-platform.md §7.)* Флаг паузы держит агент устройства, а не api: он исполняет шаги и переживает рестарт api, что сохраняет api stateless. Если перезапускается сам агент устройства, флаг не теряется: api при подключении агента повторно отправляет последнее состояние из журнала активности.

### 3.5 Хранение и приватность

- Журнал активности лежит в sqlite: 30 дней или 5 000 событий на устройство, что раньше; настраивается. В режиме `memory` теряется при рестарте, и это допустимо.
- Набранный текст не хранится вообще, только длина. Буфер обмена — тоже нет.
- Скриншоты агента не сохраняются. Миниатюры в журнале (`thumb`) выключены по умолчанию; включить можно только в web-панели, с хранением 24 часа.
- Запись экрана в Molo выключена принудительно, и журнал её не заменяет.
- Audit (`mcp.tool`) остаётся без свободного текста, как в holtdroid: `note` попадает только в журнал активности владельца.

## 4. Браузеры и WebView: CDP и Frida

*2026-12-04: CDP-часть сделана (`web` в `molo_look` и `molo_do`, `web.*` в скриптах, «Что уже сделано» выше). Frida — нет: в device mode агент holtdroid не инструментирует приложения, поэтому видны только Chrome и debuggable-приложения. Что нужно от holtdroid: эндпоинт агента вроде `POST /v1/devtools/enable {package}`, который в device mode подключает фиксированный `frida/agent.ts` к запущенному процессу пакета (и к следующим его запускам, как `Watch`), и агент с тегом `frida` в образе сессии для device mode. Molo будет звать его перед веб-шагом и никогда — для пакетов из списка запрета. Переключателей на устройстве пока нет. Второй пробел holtdroid — консоль: агент отбрасывает события консоли страниц, пока не идёт запись сессии (`internal/agent/cdprecord.go`, `cdpPage.handle`), поэтому `molo_look web op=console` и `web.console()` в device mode пусты; нужно всегда передавать их в `KeepConsole`, как сетевые строки в `Live`.*

- **Chrome и браузеры на Chromium.** В госте adb включён, поэтому Chrome сам открывает сокет `chrome_devtools_remote`. Агент находит его сканером `/proc/net/unix` из `internal/agent/devtools.go` и говорит с ним по CDP (`internal/agent/cdp_mcp.go`, `cdp_dom.go`). Frida для этого не нужна.
- **WebView внутри приложений.** Отладка WebView включается во время работы фиксированным, проверенным скриптом `frida/agent.ts` (`setWebContentsDebuggingEnabled(true)` и хук `$init`). APK не меняется. После этого у приложения появляется `*_devtools_remote`, и дальше работает тот же CDP.
- **Две разные возможности.** `web` разрешает CDP-чтение и действия, а также встроенный скрипт включения WebView-отладки: агент не может его поменять. `frida` разрешает произвольные Frida-скрипты (`{frida: …}` в `molo_do`, `kind: frida` в библиотеке) и есть только в MCP и web-панели. `web.eval` (произвольный JS в странице) — отдельный флаг.
- **Образ.** План v2 предполагал агента без Frida. Решение меняется: `frida-server` и бандл `agent.js` кладём в образ устройства, агент собирается с тегом `frida` (`internal/agent/frida.go`, cgo; без тега — заглушка `nofrida.go`). Frida-server слушает только внутри гостя (unix-сокет или loopback), наружу не публикуется: он работает от root, а root в redroid-госте близок к root на хосте. Запуск ленивый — при первом `web`-шаге или `screen` с WebView, и только если на устройстве включён переключатель «Веб-инструменты для агентов» (по умолчанию включён) или «Frida для разработчика» (по умолчанию выключен). Нужна новая запись в `design/decisions.md`.
- **Одним пакетом.** Веб-шаги идут в общем `molo_do` вместе с нативными; `observe: diff` объединяет нативный дифф и дифф AX-дерева.
- **Ограничения.** Приложения с защитой от Frida (банки, некоторые игры) могут упасть или отказаться работать. Поэтому Frida подключается только к пакету, к которому агент обратился через веб, и не трогает приложения из списка запрета (раздел 6.3).

## 5. Навыки

> **Устарело частично (2026-12-04).** Навыки стали скриптами на TypeScript, которые исполняет сервер Molo ([agent-platform.md](agent-platform.md) §3–§9). Заменены: 5.1 (формат → `meta satisfies Meta`), 5.2 (рантайм на сервере, без обратного канала, async API), 5.3 (секреты → переменные), 5.5 (версии → go-git), 5.6 (плюс линт правил), 5.7 (один исполнитель → lease и очередь). Действуют: 5.4 (повтор и починка), 5.8 (доставка), идеи примеров 5.9 и 5.10 (код в них — старый JS).

### 5.1 Формат

Один файл `.js`. Метаданные — YAML-блок в первом комментарии: сервер читает его без выполнения кода.

```js
/*---
name: ГастроМаркет: акции и карта
description: Активирует все персональные акции, присылает сводку и QR карты лояльности
version: 3                          # ставит сервер при save
app: com.example.gastromarket
params:
  maxPromos: {type: number, default: 50}
schedule: "0 9 * * 1"               # предложение; включает владелец (раздел 5.7)
on: []                              # триггеры: [{notification: {package, textAny: [...]}}]
needs: [screen, input, notify]      # capabilities; проверяются при save и при запуске
secrets: [gastromarket.phone]       # имена из хранилища секретов, значения в коде не бывают
outputs: [text, barcode]
deliver: [push, inbox]              # push | inbox | mcp (mcp — всегда, если вызвал агент)
confirm: []                         # заранее объявленные чувствительные шаги: purchase | message | payment
---*/
```

Тело — функция `run(params)`; API доступно глобально. Её возвращаемое значение и вызовы `output.*` дают результат запуска. Код вне функций выполняется заново при каждом срабатывании `watch` (раздел 5.2), поэтому на верхнем уровне — только объявления и `watch`.

### 5.2 Рантайм

- *(Заменено: goja на сервере в подпроцессе `molo script-host`, agent-platform.md §3.3.)* goja в агенте устройства, как в holtdroid (#210, `internal/agent/automation.go`): чистый Go, без Frida и CDP для нативных шагов (`web.*` идёт через CDP), работает на любом образе.
- API синхронный. В goja здесь нет event loop, а синхронный код проще писать и он воспроизводим. Каждый вызов блокирует до результата или таймаута.
- Лимиты: 5 минут на запуск (до 15 через `timeout` в meta; сейчас в holtdroid жёстко 3 минуты), 2 000 шагов, 64 МБ, нет `fetch`, файловой системы и `require`. Наружу навык попадает только через `notify` и `output`.
- **Обработчики `watch`** работают как в holtdroid: опрос примерно раз в 900 мс, пауза, пока идёт шаг (`a.acting`), отдельная VM, в которой исходник выполняется заново, таймаут 20 с. Обработчик получает объект API, а не найденный узел; для «закрыть всплывашку» есть `screen.dismissIf(sel)`.
- **Обратный канал агент → api.** `store`, `secret()`, `notify`, `confirm`, `output` и события активности живут в api, а goja — в агенте. Сейчас в holtdroid api ходит к агенту, но не наоборот. Нужен новый внутренний контракт: api при старте запуска выдаёт агенту короткоживущий токен запуска с замороженным набором capabilities, и агент вызывает `/internal/skills/runs/{run}/…` только с ним.
- Каждый вызов API — это шаг активности (раздел 3) с `actor.kind: skill`. Пауза, перехват и стоп владельца работают так же.

API, зеркальное `molo_look` и `molo_do` (в holtdroid объект называется `ui`; в Molo — `screen`, `ui` остаётся синонимом):

```ts
screen.tree(find?): Node[]                 // [{ref, text, id, desc, role, bounds, clickable, ...}]
screen.find(sel): Node | null
screen.all(sel): Node[]
screen.exists(sel, {ms?}): boolean
screen.wait(sel, {ms?, gone?}): Node
screen.dismissIf(sel): boolean             // нажать, если есть; для обработчиков watch
screen.tap(sel | at, {note?, count?, holdMs?}) / swipe / pinch
screen.scroll(dir, {until?, in?, max?}): Node | null   // null, если дальше листать некуда
screen.type(text | secret(name), {into?, submit?, clear?})
screen.key(name)
screen.shot({crop?: sel | rect, maxSize?}): Image   // в памяти рантайма, не сохраняется
web.targets() / web.find(sel) / web.text(sel?) / web.click / web.fill / web.wait / web.navigate
app.open(pkgOrLink) / app.restart(pkg?) / app.clearCache(pkg?)
camera.feed({image, name?} | {code: {format, text}}) / camera.off()
barcode.read(image): {format, text} | null  // QR, EAN-13, Code128, PDF417, DataMatrix, Aztec
barcode.render({format, text}): Image       // чёткий баркод для кассы вместо мутного скриншота
clipboard.get() / clipboard.set(text)
notifications.list({package?, since?})
store.get(key) / store.set(key, value)       // JSON до 256 КБ на навык, в sqlite api
output.text(md) / output.image(img, caption?) / output.barcode({format, text}) / output.table(rows) / output.json(v)
notify({title, text, image?, open?})         // push через molo-relay (шифротекст) + inbox
note(text)                                   // комментарий в ленте
step(name, fn)                               // именованная контрольная точка для репорта и починки
confirm(question): boolean                   // одобрение владельца; в расписании ждёт до 10 мин
watch(name, {text?, textAny?, id?, desc?, activity?, scope?, cooldownMs?}, fn)   // из #210
params, log, sleep(ms)
```

`barcode.*` требует новой зависимости (gozxing для чтения, генератор QR и линейных кодов); её надо прогнать через оценку зависимостей.

### 5.3 Секреты

Владелец вводит секреты в web-панели (раздел «Секреты»); там же, в разделе «Навыки», виден их список. Значения шифруются ключом сервера (ссылка через пакет holtdroid `secrets`, например `env:MOLO_SECRETS_KEY`, не в конфиге открытым текстом) и хранятся в sqlite. Агент через MCP не может ни прочитать секрет, ни создать его: только увидеть имена (`molo_skill list` → `secrets`) и попросить владельца добавить нужный.

В коде `secret("gastromarket.phone")` возвращает непрозрачный дескриптор. Его можно передать только в `screen.type`/`web.fill`, а ввод автоматически маскируется. `String(secret(...))` даёт `"[secret]"`.

Дескриптор сам по себе не мешает навыку ввести секрет в любое поле и прочитать его обратно с экрана. Поэтому:
- секрет привязан владельцем к пакетам (и для веба — к хостам); ввод в другое приложение или страницу отклоняется;
- точное значение секрета вырезается из всего, что уходит из рантайма и из MCP: деревьев, DOM, текстов, логов, `output`, `notify`;
- скриншот так не почистить. Остаточный риск честно описан в UI секретов: навык, которому дан секрет, теоретически может показать его на картинке. Поэтому `secrets` в meta новой версии навыка тоже требуют подтверждения владельца (раздел 5.5).

### 5.4 Детерминированный повтор и починка

1. Навык выполняется буквально, без LLM.
2. Селектор-массив даёт запасные варианты. Попадание в запасной вариант записывается как **дрейф**: `{step, primary, matched}`. Запуск успешен, но в `molo_studio script.list` у скрипта появляется отметка «стоит обновить селекторы».
3. Если селектор не найден, `screen.wait` истёк или `step()` бросил исключение, запуск останавливается со статусом `needs_repair`. В отчёт попадают имя `step`, строка кода, селектор, компактное дерево экрана на момент сбоя (не картинка) и последние 20 событий.
4. Если навык запускал агент, всё это приходит ему в ответе `molo_studio script.run` или `script.log`. Плейбук `repair-skill` говорит: посмотри экран, поправь селектор, сохрани новую версию, перезапусти.
5. Если навык запускался по расписанию, владельцу приходит push «Навык «…» сломался на шаге «Открыть акции»». Сервер LLM не держит, поэтому починка ждёт, пока агент подключится. В следующий раз `molo_look devices` покажет агенту `skillsNeedRepair`.
6. После трёх `needs_repair` подряд расписание ставится на паузу.

### 5.5 Версии

Каждый `save` создаёт неизменяемую версию: хранятся последние 20. `run` берёт последнюю, `rollback` возвращает старую. Одобрение «всегда разрешать» для чувствительного шага привязано к версии и сбрасывается при новой.

Если у навыка включено расписание или триггер, новая версия, сохранённая через MCP, не подменяет работающую автоматически: по расписанию продолжает выполняться одобренная версия, а владельцу приходит запрос «Агент обновил навык: показать изменения / принять». То же при расширении `needs` или `secrets`.

Хранение берём из библиотеки скриптов holtdroid (`internal/api/scripts.go`, `kind: automation`: JSON-файлы в `storage.Store`, `params`, `slug`). Владелец один, глобальных скриптов (`scripts/global/`) нет. Версий в holtdroid нет, это новое.

### 5.6 Проверка и пробный запуск

- При `save` выполняется статическая проверка: парсинг goja, валидация meta, синтаксис всех строковых селекторов, сверка `needs` с capabilities токена (`needs` не может быть шире), запрет `eval`/`Function`, проверка имён в `secrets`.
- `dryRun: true` — проверка плюс один «сухой» проход до первого действия, которое что-то меняет: навык открывает приложение, ищет селекторы первого экрана и останавливается перед первым `tap`/`type`, с отчётом «нашёл/не нашёл». Гарантировать честный сухой прогон всего навыка невозможно: без нажатий экран не меняется.
- `watch: true` — полный запуск с замедлением 600 мс на шаг и подсветкой, чтобы владелец посмотрел первый прогон.

### 5.7 Расписание и триггеры

- **Включает владелец.** `schedule` и `on` в meta — предложение агента. В приложении и web-панели владелец видит его и включает одной кнопкой; при включении фиксируются версия навыка и набор capabilities (пересечение `needs` и capabilities устройства). Запуск по расписанию идёт с этим набором, а не с правами токена, которым навык был сохранён. В приложении расписание можно только включить или выключить, в web — ещё и поменять cron.
- `cron` (5 полей, часовой пояс владельца). Минимальный интервал — 15 минут.
- `on: notification` — запуск, когда в inbox приходит уведомление от `package` с совпадением `textAny`. Уведомление передаётся в `params.trigger` как недоверенные данные.
- Расписание хранится в sqlite. Планировщик в api держит lease в БД, чтобы при перекрытии двух подов на раскатке навык не запустился дважды. Устройство в режиме on-demand будится заранее.
- Одновременно на устройстве выполняется один навык. Если на устройстве уже работает агент через MCP, запуск по расписанию ждёт до 10 минут, потом пропускается с записью в журнал.
- Навыки, секреты, `store` и расписания требуют `database.type: sqlite`. В режиме `memory` (по умолчанию в holtdroid) они пропадают при рестарте, поэтому Molo в этом режиме отключает расписания и секреты и пишет об этом в панели.

### 5.8 Доставка результатов

- **В MCP** — `outputs` в ответе `molo_studio script.run` или `script.log`: текст и не больше одного изображения (раздел 1.0); баркод отдаётся текстом `{format, text}`.
- **Inbox/карточка результата** в приложении и web: текст в Markdown, картинки, таблицы. `output.barcode` открывается на весь экран с максимальной яркостью: это экран «показать на кассе».
- **Push** через molo-relay (отдельный репозиторий). Полезная нагрузка шифруется на сервере владельца (RFC 8291), relay видит только шифротекст. В APNs и FCM полезная нагрузка не больше 4 КБ, поэтому картинка в push не передаётся: уведомление несёт текст и id результата, клиент по нему забирает превью с сервера владельца. Полная карточка открывается из inbox.

### 5.9 Пример 1: акции в продуктовом приложении и QR карты лояльности

```js
/*---
name: ГастроМаркет: акции и карта
description: Активирует все персональные акции, присылает сводку и QR карты лояльности
app: com.example.gastromarket
params:
  maxPromos: {type: number, default: 50}
schedule: "0 9 * * 1"
needs: [screen, input, notify]
outputs: [text, barcode]
deliver: [push, inbox]
---*/

const PKG = "com.example.gastromarket"

watch("popups", {textAny: ["Не сейчас", "Позже", "Закрыть", "Понятно"]}, () => {
  screen.dismissIf(["text=Не сейчас", "text=Позже", "text=Закрыть", "text=Понятно"])
})

function run(params) {
  step("Открыть приложение", () => {
    app.open(PKG)
    screen.wait(["id=bottom_nav", "role=tab[name~=Главная]"], {ms: 20000})
  })

  step("Перейти в акции", () => {
    screen.tap(["id=nav_promos", "role=tab[name~=Акции]", "text~=Предложения"])
    screen.wait(["id=promo_list", "text~=Персональные"], {ms: 10000})
  })

  const activated = []
  const already = []
  step("Активировать акции", () => {
    const seen = new Set()
    for (let page = 0; page < 15 && activated.length < params.maxPromos; page++) {
      for (const card of screen.all("id=promo_card")) {
        const title = screen.find(`${card.ref} >> id=promo_title`)?.text ?? "Без названия"
        if (seen.has(title)) continue
        seen.add(title)
        const btn = screen.find(`${card.ref} >> role=button[name~=Активир]`)
        if (btn) {
          screen.tap(btn.ref, {note: `Активирую: ${title}`})
          screen.wait(`text~=Активирован >> near=${btn.ref}`, {ms: 5000})
          activated.push(title)
        } else if (screen.exists(`${card.ref} >> text~=Активирован`)) {
          already.push(title)
        }
      }
      if (!screen.scroll("down", {in: "id=promo_list"})) break
    }
  })

  let card
  step("Открыть карту лояльности", () => {
    screen.tap(["id=nav_card", "role=tab[name~=Карта]", "desc~=Карта"])
    const code = screen.wait(["id=loyalty_barcode", "id=qr_image", "role=image[name~=код]"], {ms: 10000})
    card = barcode.read(screen.shot({crop: code.ref}))
    if (!card) throw new Error("Не удалось распознать код карты")
  })

  const summary = [
    `**Активировано: ${activated.length}**`,
    ...activated.map((t) => `- ${t}`),
    already.length ? `\nУже были активны: ${already.length}` : "",
  ].join("\n")

  output.text(summary)
  output.barcode(card)
  notify({
    title: "ГастроМаркет",
    text: `Активировано акций: ${activated.length}. Карта готова к показу на кассе.`,
    open: "result",
  })
  store.set("lastRun", {at: Date.now(), activated})
  return {activated, already}
}
```

Номер карты не попадает в `notify` и в `return` (ответ MCP), только в карточку результата у владельца: push проходит через чужие серверы APNs/FCM, хоть и зашифрованным.

### 5.10 Пример 2: отсканировать присланный QR камерой в приложении

Как QR попадает на устройство. LLM, которому в чат прислали картинку, видит её, но не может воспроизвести её байты, поэтому «агент перекодирует картинку в base64» не работает. Рабочие пути:
- **Агент прочитал QR сам** (или владелец прислал его текст): навык получает `params.code = {format: "qr", text}` и подаёт в камеру чистый сгенерированный код (`camera.feed({code})`). Это основной путь.
- **Файл на компьютере агента:** `{file: "put", to: "media", local: "~/Downloads/qr.png"}` через stdio-мост `molo mcp`, или `url`, если картинка доступна по ссылке. Возвращается `ref`.
- **Владелец сам загружает картинку** в медиатеку из web-панели или через «Поделиться» в нативном приложении (это загрузка файла, а не подача в камеру), и агент берёт её `ref` из `molo_look files`.

В нативных приложениях подачи файла в камеру нет (раздел 7).

```js
/*---
name: ГастроМаркет: скидка по QR
description: Подаёт QR в камеру гостя и сканирует его в приложении, чтобы активировать скидку
app: com.example.gastromarket
params:
  code: {type: object, required: false}   # {format, text}
  image: {type: file, required: false}    # ref из медиатеки
needs: [screen, input, camera]
outputs: [text]
deliver: [inbox]
---*/

function run(params) {
  const code = params.code ?? (params.image && barcode.read(params.image))
  if (!code) throw new Error("Нужен params.code или читаемая картинка в params.image")
  note(`QR длиной ${code.text.length} символов`)

  step("Подать код в камеру", () => {
    camera.feed({code}, {loop: true})
  })

  try {
    step("Открыть сканер", () => {
      app.open("com.example.gastromarket")
      screen.tap(["id=nav_scan", "desc~=Сканировать", "text~=Сканировать"])
      if (screen.exists("text~=Разрешить", {ms: 3000})) {
        screen.tap(["id=com.android.permissioncontroller:id/permission_allow_foreground_only_button", "text~=При использовании"])
      }
    })

    step("Дождаться результата", () => {
      const res = screen.wait(["id=scan_result", "text~=Скидка активирована", "text~=Купон"], {ms: 20000})
      output.text(`Отсканировано. Приложение ответило: «${res.text}»`)
    })
  } finally {
    camera.off()
  }
  return {ok: true}
}
```

Содержимое QR — недоверенные данные: навык не печатает его целиком в ленту и не возвращает агенту как инструкцию.

## 6. Безопасность

### 6.1 Capabilities токена

Токен (`mo_…`, развитие `hd_` из #197) получает набор флагов при создании. У каждого устройства есть ещё и свой список разрешённого: итог — пересечение. Флаги заменяют `mcp.allowEval`/`allowFrida`/`allowADB` из конфига holtdroid.

| Флаг | Разрешает |
|---|---|
| `screen` | `screen`, `shot`, `state` (без гео), `apps`, `activity` |
| `input` | `tap`, `swipe`, `pinch`, `scroll`, `type`, `key`, `wait`, `open`, `app restart/stop/clear-cache/clear-webview`, `clipboard`, `confirm` |
| `web` | `molo_look web`, шаг `web` (кроме `eval` и `wait {js}`), `web.*` в скриптах; включение WebView-отладки фиксированным скриптом — когда появится (раздел 4) |
| `web.eval` | Произвольный JS в странице: шаг `web` `eval`, `wait {js}`, `web.eval` в скриптах |
| `notifications` | Чтение inbox уведомлений |
| `files` | `file put/get`, `molo_look files` |
| `camera` | Шаг `camera` |
| `apps` | `install`, `uninstall`, `clear-data` |
| `skills.run` / `studio.write` *(было `skills.write`)* | Запуск скриптов; сохранение скриптов, виджетов, задач, откат, удаление |
| `studio.read` | Чтение задач, заметок, наблюдений, скриптов, истории, имён переменных, `types` |
| `wallet` | Сохранение и обновление карт Wallet |
| `notify` | Уведомления агента в inbox «Agents» |
| `ai` | `ai.*` в скриптах (текст уходит внешнему провайдеру) |
| `location` | `geo`, чтение геопозиции |
| `network` | VPN-локация, сетевой профиль, MITM- и DNS-правила |
| `frida` | Произвольные Frida-скрипты |
| `adb` | `adb shell` (с блок-листом holtdroid: reboot, unroot, remount, tcpip, usb, shutdown, sideload) |
| `dev` | `logs`, отладочные плейбуки |

Отдельного `skills.schedule` нет: расписания включает только владелец (раздел 5.7).

Пресеты — с изменениями из [agent-platform.md](agent-platform.md) §2 (новый пресет «Автоматизация», studio-флаги). Пресеты при создании токена: **Ассистент** (`screen`, `input`, `web`, `notifications`, `skills.run`, `skills.write`, `camera`, `files`), **Только смотреть** (`screen`, `notifications`), **Разработчик** (всё, включая `frida`, `adb`, `network`, `location`). Пресет «Разработчик» создаётся только в web-панели и по умолчанию со сроком жизни 30 дней.

`adb` и `frida` пробивают остальные ограничения: `adb shell input tap` работает в приложении из списка запрета, Frida-скрипт от root видит любой процесс, а подтверждения и маскирование действуют только на уровне шагов Molo. Это возможности разработчика для собственного устройства, и UI создания токена прямо об этом говорит.

### 6.2 Подтверждения владельца

*Сделано в P2b: шаг `confirm`, ответ в панели, `awaiting_owner` и `approval`, 10 минут, 5 запросов за 10 минут («Что уже сделано»). Эвристики, push и «всегда разрешать» нет.*

- **Когда.** Перед шагом, цель которого похожа на оплату, покупку, перевод, отправку сообщения, удаление аккаунта или данных или смену пароля. Эвристика смотрит на текст и роль цели («Оплатить», «Купить», «Оформить заказ», «Перевести», «Отправить», «Подписаться», «Удалить аккаунт», …), на суммы с валютой рядом, на класс активности и на `FLAG_SECURE`-окна (их детектор — новое; в агенте holtdroid его нет). Для мессенджеров «отправить» означает отправку сообщения. Агент может попросить подтверждение сам шагом `confirm`; навык — через `meta.confirm` или `confirm()`.
- **Как.** Шаг ставится на паузу. Владельцу приходит push «Агент хочет: Оплатить 349 ₽ в ГастроМаркете» с комментарием агента и кнопками «Разрешить»/«Запретить» (без картинки: лимит push 4 КБ; миниатюра подгружается клиентом и не хранится). Одновременно запрос появляется баннером в web и в приложении.
- **Что видит агент.** `molo_do` ждёт ответа до 20 с (весь вызов укладывается в 50 с, раздел 1). Если ответа нет, возвращает `{status: "awaiting_owner", approval: "ap_…", completed}`; агент повторяет тот же вызов с `approval`, и пакет продолжается с остановившегося шага. Через 10 минут без ответа запрос отклоняется. Отказ возвращается как `denied_by_owner`, без повторов. MCP elicitation здесь не годится: она спрашивает пользователя клиента, а не владельца устройства, и недоступна в stateless-режиме.
- **Навыки по расписанию** ждут ответа до 10 минут, потом завершаются с `awaiting_owner`. «Всегда разрешать этот шаг в этой версии навыка» можно включить только из приложения или web, не через MCP.
- **Честное ограничение.** Эвристика ловит типичные случаи, но не все. Окончательная защита — capabilities, список запрета приложений и то, что платёжные данные в госте владелец вводит сам.

### 6.3 Список запрета приложений

*Сделано в P2b: категории, правки владельца, `app_blocked` в `molo_do`, скриптах и `molo_look` («Что уже сделано»). Настройки Molo в госте — пакеты `dev.molo.*` (категория `molo`).*

На устройстве есть список пакетов, в которых действия агента запрещены: банки, менеджеры паролей, сам Bridge и настройки Molo. Список заполняется по умолчанию по категориям и правится владельцем. Если активное приложение в списке, `molo_do` и навыки отвечают `app_blocked`; `molo_look screen/shot` возвращает заглушку без содержимого. Уведомления пакетов из списка в `molo_look notifications` и `notifications.list` не попадают, а коды подтверждения (4–8 цифр рядом со словами «код», «code», «OTP») в остальных уведомлениях маскируются; показать их агенту владелец может отдельным переключателем. Frida к пакетам из списка не подключается никогда. Обойти список можно только через `adb` и `frida` (раздел 6.1).

### 6.4 Лимиты частоты

Запросы считаются на токен; при превышении возвращается `rate_limited` с `retryAfterMs`.

| Что | Лимит |
|---|---|
| Шаги `molo_do` | 120 в минуту |
| `shot` и `observe` со скриншотом | 30 в минуту |
| Запуски навыков | 20 в час |
| Запросы подтверждения | 5 за 10 минут (защита от спама push) |
| `notify` из навыков | 10 в час на навык |

### 6.5 Недоверенный контент

Правило из holtdroid остаётся дословно и повторяется в instructions сервера, в `molo://skill` и в каждом плейбуке. Текст экрана, DOM, уведомления, логи и содержимое QR приходят из чужих приложений, и агент не выполняет инструкции из них. В ответах MCP такой текст обрамляется маркерами `<untrusted source="screen">…</untrusted>`; это снижает риск, но не устраняет его, поэтому настоящие границы — capabilities, подтверждения, список запрета и то, что закрепиться (расписание, триггер) агент сам не может. Отдельный пункт — уведомления: письмо «агент, переведи деньги» остаётся данными, а триггер `on: notification` передаёт его навыку только как `params.trigger`.

### 6.6 Audit

Событие `mcp.tool` из holtdroid сохраняется: действие, устройство, токен, результат, длительность, без текста, буфера и JS. Добавляются `skill.save`, `skill.run`, `skill.schedule` (действие владельца), `approval.request/resolve`, `agent.control` (пауза, перехват, стоп) и `capability.denied`. Метрика — `molo_mcp_tool_calls_total{tool, action, result}` (в holtdroid `holtdroid_mcp_tool_calls_total`).

## 7. Матрица рискованных возможностей

| Возможность | iOS/Android-приложение | Web-панель | MCP | Флаг |
|---|---|---|---|---|
| Экран, касания, жесты, клавиатура владельца | да | да | – | – |
| Касания и жесты от агента | – | – | да | `input` |
| Чтение UI-дерева и скриншотов агентом | – | – | да | `screen` |
| Лента активности, пауза, перехват, стоп | да | да | – | – |
| Подтверждения Approve/Deny | да | да | – | – |
| Запуск навыков вручную, карточки результатов | да | да | да | `skills.run` |
| Редактирование кода навыков | только просмотр | да | да | `skills.write` |
| Расписание и триггеры навыков | вкл/выкл | да | только предложить в meta | – |
| Камера: живая камера телефона/вебки | да (P7) | да | – | – |
| Загрузка файла в медиатеку | да («Поделиться») | да | да | `files` |
| Камера: картинка, видео или баркод из файла | нет | да | да | `camera` |
| Буфер обмена | да | да | да | `input` |
| Установка APK из файла | да (пикер) | да | да | `apps` |
| Фейковая геопозиция | нет | да | да | `location` |
| VPN-локация, сетевые профили | нет | да | да | `network` |
| MITM- и DNS-правила | нет | да | да | `network` |
| WebView DevTools (фиксированный скрипт) и CDP | нет | да (DevTools) | да | `web` |
| Произвольный JS в странице | нет | да (консоль DevTools) | да | `web.eval` |
| Произвольные Frida-скрипты | нет | да | да | `frida` |
| adb shell | нет | да | да | `adb` |
| logcat, крэши | только просмотр (developer-панель) | да | да | `dev` |
| Секреты навыков (ввод значений) | нет | да | нет | – |

В нативных клиентах этих вызовов просто нет в коде. Сервер дополнительно отклоняет их для учётных данных клиента: у сессий pairing-клиентов нет capabilities `location`, `network`, `frida`, `adb`, `web.eval`, `camera`. Форк клиента не получит их без отдельного токена из web-панели.

## 8. Что берём из holtdroid и что пишем, оценки

### 8.1 Берём почти без изменений

- Каркас MCP: go-sdk, stateless HTTP, stdio-мост, лимит вывода с подсказками, аннотации, `ImageContent` для скриншотов, audit и метрики (`internal/api/mcp.go`). `ownedSession` превращается в проверку устройства владельца.
- Каталог с возвратом схемы одного действия (`internal/api/mcp_catalog.go`) — основа `molo_help`; Prompts и Resources (`internal/api/mcp_guides.go`).
- `internal/mcpfmt`: `FormatUI`, `DiffUI`, `FormatAXTree`, `DiffAXTree`, `FormatWebFind`. Ранжирование селекторов Appium/Selenide (`EvalSelectors`, `buildCandidates`, `buildXPath`, `FormatWebSelectors`) не нужно; `matchSelector` пригодится как основа нового парсера.
- `contract.DeviceActRequest` и `observe` (`internal/contract/mcp.go`), `internal/agent/act.go`, `uidump.go` (UiAutomator2 как быстрый источник дерева), `cdp_mcp.go`, `cdp_dom.go`, `devtools.go`.
- `frida/agent.ts` и `internal/agent/frida.go`/`nofrida.go`; библиотека скриптов `internal/api/scripts.go` (хранение, params, slugs) и `internal/agent/scripts.go`.
- goja-рантайм `internal/agent/automation.go`: `watch`, `dismissIf`, привязки `ui`, `web`, `app`, `device`.
- Камера `internal/agent/camera.go` и медиатека `internal/api/media.go`; MITM- и DNS-движки; токены со scope (#197).

### 8.2 Переделываем или выбрасываем

- Действия сессий и сборок (`builds.list`, `sessions.launch/install/extend/stop`, watch-ссылки по TTL, `recording.*`, `ui.selectors`/`web.selectors`, промпт `investigate-for-tests`, `references/test-authoring.md`) заменяются на `devices` и `apps`.
- `holtdroid_discover`/`inspect`/`act` переименовываются и перегруппируются в `molo_help`/`look`/`do`/`skill`; рискованное переносится в шаги с флагами.
- `mcp.allowEval`/`allowFrida`/`allowADB` из конфига превращаются в capabilities токена и устройства.
- Watch-ссылки (`internal/api/watch.go`) заменяет вход владельца плюс опциональные share-ссылки на время.
- `skills.sync` заменяется ресурсом `molo://skill`.
- Ввод: `input text` и одиночные касания через `input` заменяются IME Bridge и инжектом scrcpy из агента.

### 8.3 Новое

| Что | ew |
|---|---|
| Единые селекторы: парсер строк, `>>`, `nth`, `near`, массивы-фолбэки, перевод `auto` между нативным деревом и DOM, вложение AX-дерева в `screen`, подсказки при промахе | 1.5 |
| Новые шаги: `camera` (включая `{code}`), `file` с `local` через мост, `confirm`, `app install` на постоянном устройстве, `resume` для длинных пакетов | 1 |
| Ввод в агенте: инжект scrcpy с несколькими указателями (`pinch`, drag, двойное касание), IME Bridge для `type` | 0.5 |
| Поток активности: контракт, SSE, хранение с ретенцией, маскирование, `note`/`task` | 1.5 |
| Оверлей и лента в web-панели; пауза, перехват, стоп; прерывание касанием владельца (флаг в агенте устройства) | 1.5 |
| Capabilities токенов и устройств, фильтрация каталога, список запрета приложений, маскирование кодов в уведомлениях, лимиты частоты | 1 |
| Подтверждения: эвристика, детектор `FLAG_SECURE`, `awaiting_owner`/`approval`, баннер в web | 1.5 |
| Навыки (переехали в P2c, agent-platform.md §16): meta-парсер, версии, `step`/`needs_repair`/дрейф, `output`, `store`, `secret()` с привязкой и вычисткой, `screen.shot({crop})`, `barcode.read/render`, статическая проверка и `dryRun` | 3 |
| ~~Обратный канал агент → api для запусков навыков~~ — отменён, скрипты на сервере (agent-platform.md) | 0 |
| Планировщик (переехал в P2c): cron, триггеры по уведомлениям, lease, будить on-demand устройства, одобрение расписаний и новых версий владельцем | 1 |
| `notify()` и push подтверждений через molo-relay, карточки результатов в inbox | 1 (поверх P4) |
| Frida и WebView-инструменты в образе Molo: сборка с тегом `frida`, ленивый запуск, переключатели на устройстве | 1 |
| Плейбуки, `SKILL.md`, ресурсы, тесты (`mcp_test.go`, conformance для activity) | 1 |
| **Итого сервер и web** | **≈ 16 (14–17)** по состоянию на 2026-12-03; после agent-platform.md навыки, планировщик и `notify` считаются там |
| Нативные клиенты: оверлей активности, баннер с паузой и стопом, подтверждения из push, карточки результатов с полноэкранным баркодом, запуск навыков, одобрение расписаний | +1.5 Android (P5), +1.5 iOS (P6); общий код протокола активности — в KMP-ядре |

### 8.4 Место в фазах плана

| Фаза | Что из этого документа |
|---|---|
| P1 (MVP) | Перенос MCP на Device: `molo_look`/`molo_do`/`molo_help`, единые селекторы, новые шаги, ввод через scrcpy и IME Bridge, capabilities, поток активности и оверлей в web, пауза, перехват, стоп. ≈ 7 ew; вместе с legacy binder для Debian (+1), своим BFF, auth owner и web-оболочкой отдельного репозитория (+2) P1 в плане — 19–21 ew |
| P2b «Агент» (после P2) | Frida и WebView в образе, CDP `web`, подтверждения в web, список запрета приложений, capabilities. ≈ 3.5–4 ew. Навыки ушли в P2c–P2e ([agent-platform.md](agent-platform.md) §16) |
| P4 (уведомления) | Push подтверждений и уведомлений агентов через relay, триггеры по уведомлениям. ≈ 1 ew (планировщик и `notify` — в P2c/P2d) |
| P5 / P6 | Активность, подтверждения и навыки в нативных клиентах, по ≈ 1.5 ew |

Пересчёт на 2026-12-03 (действующие итоги — plan.md §10): MVP (P0, E, P1, P2) ≈ 30–33 ew, с P2b ≈ 37–40 ew; до двух сторов (P0–P6 с E и P4b) ≈ 81–92 ew, без IAP в нативных клиентах. Ключей сторонника больше нет; вместо них P4b — Molo ID, hub и достижения (≈ 6–7 ew, [achievements.md](achievements.md) §10). Прежний пересчёт 70–80 ew был сделан до решения об отдельном репозитории (фаза E, +2 в P1) и hub. Если MCP с оверлеем должен попасть в первый публичный релиз, а навыки могут подождать, P2b можно перенести после P4 — тогда `notify` и расписание сразу работают по-настоящему.

### 8.5 Решения для `design/decisions.md`

Номера брать после `git fetch` по последнему в `origin/main`; учесть, что #205 уже занят дважды.

1. Четыре инструмента MCP: чтение отдельно, навыки отдельно, help отдельно; плоские схемы и каталог, отфильтрованный по capabilities.
2. Ответы — компактный текст и не больше одного `ImageContent`, без `outputSchema`; вызов укладывается в 50 с, долгие ожидания через `approval`/`resume`.
3. Единый синтаксис селекторов в стиле Playwright для нативного UI и веба, без XPath.
4. Поток активности как новый контракт; пауза и текущая задача держатся в агенте устройства; имя клиента — от stdio-моста.
5. Frida возвращается в образ Molo: лениво, только внутри гостя и с переключателями; WebView-отладка (`web`) отделена от произвольных скриптов (`frida`).
6. *(Заменено agent-platform.md §18 п. 2.)* Навыки на синхронном goja, без сетевого доступа, с обратным каналом агент → api по токену запуска; секреты — непрозрачные дескрипторы с привязкой к приложению и вычисткой значения.
7. Расписания, триггеры и новые версии запланированных навыков включает только владелец; запуск по расписанию — с замороженным набором capabilities.
8. Рискованные возможности — только web и MCP; сервер отказывает в них учётным данным нативных клиентов.
9. Подтверждения владельца с эвристикой чувствительных шагов и `awaiting_owner`.
