# Molo: платформа для внешних агентов — задачи, скрипты, виджеты, Wallet

Статус: план, 2026-12-04, ничего из этого документа не реализовано. Документ закрывает требования мейнтейнера 1–4 и 6–10 от 2026-12-04; требование 5 (mesh) — в [mesh.md](mesh.md). Основа — [mcp.md](mcp.md): принципы, `molo_look`/`molo_do`, селекторы, активность, подтверждения, capabilities. Здесь — только то, что этот план **меняет** или **добавляет**; что из mcp.md он заменяет, перечислено в разделе 1 и помечено там же. Фазы и итоги — [plan.md](plan.md) §10 (P2c, P2d, P2e). Пометки: **[V]** проверено по коду или документации, **[U]** нужен спайк.

## 0. Решения в одной таблице

| # | Вопрос | Решение |
|---|---|---|
| a | Свой агент | **Встроенного LLM-агента в Molo нет и не будет.** Агенты — внешние (Claude, Codex, Cursor, любые MCP-клиенты), Molo — их инструмент. AI внутри сервера (раздел 8) — только ограниченные функции (`summarize`, `translate`, `extract`, `classify`) из скриптов, без цикла с инструментами |
| b | Рантайм скриптов | **TypeScript → esbuild (Go API) → goja, на сервере Molo**, не в агенте устройства. Каждый запуск — подпроцесс `molo script-host` с лимитами. `.d.ts` генерируется из той же Go-таблицы привязок, что и goja |
| c | Версии | **go-git**: репозиторий `studio.git` в каталоге данных сервера, каждое сохранение — коммит. Внешний remote — опциональное зеркало: push после коммита, pull только fast-forward |
| d | Задачи | Задача — постоянный объект: цель, заметки, наблюдения (сохранённые ответы `molo_look`), связанные скрипты, виджеты и переменные. Для автоматизаций, которые собираются несколько дней |
| e | Правила работы | Правила — часть API: `step({why, done, act, verify})` и линт при сохранении. Тексты правил повторяются в instructions, описании инструмента и `molo_help`, но работает только принуждение на save |
| f | Виджеты и Wallet | Декларативная JSON-схема блоков, три рендерера: React (панель), Go `html/template` (MCP Apps, превью), Go PNG (превью, позже WidgetKit/Glance). Иконки — иконка пакета или SVG из белого списка. Ветвления в Wallet — код (`owner.choose/confirm/input`), не DSL |
| g | Устройство на несколько исполнителей | Lease на устройство в sqlite и очередь с приоритетами: владелец > интерактивный MCP > запуск владельцем из карточки > расписание. Вытеснение кооперативное, на границе вызова; после возобновления шаг снова проверяет `done()` |
| h | AI в сервере | Два адаптера на `net/http`: OpenAI-совместимый и Anthropic. Ключи — секреты (раздел 9), capability `ai`, бюджеты. MCP sampling не используем |
| i | Переменные | Как в GitHub Actions: `vars` (видны) и `secrets` (маскируются), области «сервер» и «скрипт». AES-256-GCM ключом `HKDF(sessionKey, "molo-vars-at-rest")` |
| j | Уведомления агентов | Отдельная вкладка inbox «Agents»: `molo_studio notify` и `notify()` из скриптов, с действиями (открыть карточку, запустить скрипт, открыть устройство) |
| k | MCP UI | MCP Apps (`ui://`, `text/html;profile=mcp-app`) для виджетов, карт и загрузки QR; клиенту без MCP Apps — PNG. Для claude.ai и ChatGPT — **OAuth 2.1** в Molo |
| l | Коды и картинки на экране | gozxing читает коды (на кропах картинок из дерева и на кадре), boombuler/barcode рисует. Ответ: формат, текст, байты, EC-уровень, версия QR, bounds |
| m | Требование 9 | Берём дешёвое: без heads-up и шторки, без keyguard плюс свой оверлей, без диалогов «приложение остановлено» (с событием в Molo), оверлей «Агент работает» в клиенте. Подмену лаунчера и форк SystemUI не делаем ([launcher-and-calls.md](launcher-and-calls.md) §3a) |
| n | Гайды | Раздел docs «Agents»: локальные клиенты по заголовку, claude.ai/ChatGPT по OAuth, облачные и cron-агенты по URL + токен с узким пресетом; пять примеров |
| o | Порядок | Web и MCP первыми (P2c → P2d → P2e), нативные клиенты получают Wallet, листы `owner.*` и inbox агентов в P5/P6 |

## 1. Что меняется в mcp.md

| mcp.md | Было | Стало |
|---|---|---|
| §1, §1.3 | `molo_skill` | **`molo_studio`**: задачи, скрипты, виджеты, Wallet, переменные, `notify`, git. Инструментов по-прежнему четыре; `molo_skill` не реализован, переименование ничего не ломает |
| §0 п. 5, §5.1 | Навык — JS-файл с YAML-шапкой | **Скрипт** — TypeScript-модуль с `export const meta = {...} satisfies Meta`; `params` типизируют аргумент `run` |
| §5.2 | goja в агенте устройства, обратный канал агент → api по токену запуска | goja **на сервере** в подпроцессе; обратный канал не нужен (−0.5 ew). Агент holtdroid и образ сессии не меняются. API асинхронный (`await`), esbuild понижает его до ES2017 |
| §5.3 | Секреты отдельно, ключ `env:MOLO_SECRETS_KEY` | Часть общей системы переменных (раздел 9), ключ из `sessionKey`; привязка к пакетам и хостам остаётся |
| §5.5 | 20 последних версий в storage | git; одобрения расписаний и «всегда разрешать» привязаны к sha коммита |
| §5.6 | Статическая проверка | Плюс линт правил работы (раздел 5) и, опционально, проверка типов |
| §5.7 | «Один навык на устройстве, ждёт 10 минут» | Общая модель lease и очереди (раздел 7) |
| §5.10 | QR из чата: текст или `local` через мост | Плюс загрузка через MCP App и одноразовую ссылку (раздел 11) |
| §6.1 | `skills.run` / `skills.write` | `skills.run` остаётся; `skills.write` → `studio.write`; новые `studio.read`, `ai`, `notify`, `wallet` |
| §3.1 | `task` — строка-баннер | `task` принимает строку (баннер, как сейчас в коде) или id `t_…` постоянной задачи (баннер — её заголовок) |

Остальное в mcp.md (селекторы, `molo_do`, активность, подтверждения, список запрета, CDP и Frida) не меняется.

## 2. Поверхность MCP

| Инструмент | Аннотации | Что нового |
|---|---|---|
| `molo_look` | read-only | Действия `codes` и `images` (раздел 12). Параметр `keep: "<label>"` вместе с `task: "t_…"` сохраняет ответ в наблюдения задачи |
| `molo_do` | destructive | Шаги `camera: {code: {format, text}}` (код рисует сервер) и `camera: {upload: "up_…"}` |
| `molo_studio` | destructive | `task.*`, `script.*`, `widget.*`, `wallet.*`, `vars.list`, `vars.request`, `notify`, `upload.link`, `types`, `history`, `diff`, `rollback` |
| `molo_help` | read-only | Темы `rules`, `types` (`molo.d.ts`), `widgets` (схема блоков), плейбуки `write-script`, `wallet-card`, `multi-day-task`, `repair-script` |

Действия `molo_studio` и capabilities:

| Действие | Аргументы | Capability |
|---|---|---|
| `task.list` / `task.get` | `status?` / `id` | `studio.read` |
| `task.create` / `task.update` | `title, goal` / `id, status?, goal?` | `studio.write` |
| `task.note` / `task.notes` / `task.clear` | `id, text, pin?` / `id` / `id, what: notes\|observations\|all, before?` | `studio.write` / `studio.read` / `studio.write` |
| `task.observations` / `task.compare` | `id, label?, since?` / `id, a, b` | `studio.read` |
| `script.list` / `script.get` | `find?` / `slug, rev?` | `studio.read` |
| `script.save` | `slug, files{path: source}, note` | `studio.write` |
| `script.run` | `slug, params?, device?, dryRun?, watch?` | `skills.run` |
| `script.log` | `slug, run?` | `studio.read` |
| `widget.save` / `widget.preview` / `widget.show` | `id, spec` / `id \| spec, format: html\|png, theme?` / `id` | `studio.write` / `studio.read` / `studio.read` |
| `wallet.save` / `wallet.update` / `wallet.show` | `id, spec` / `id, patch` / `id` | `wallet` |
| `vars.list` / `vars.request` | – / `name, kind: var\|secret\|login, why, scope?, apps?, sites?` | `studio.read` / `studio.write` |
| `notify` | раздел 10 | `notify` |
| `upload.link` | `purpose: code\|image, ttl?` | `studio.write` |
| `types` | – | `studio.read` |
| `history` / `diff` / `rollback` | `path?` / `a, b` / `path, rev` | `studio.read` / `studio.read` / `studio.write` |

Пресеты токенов после изменения: **Ассистент** — как в mcp.md §6.1 плюс `studio.read`, `studio.write`, `notify`, `wallet`; **Автоматизация** (новый, для облачных и cron-агентов) — `screen`, `skills.run`, `studio.read`, `notify`, со сроком по умолчанию 90 дней; **Только смотреть** — плюс `studio.read`; **Разработчик** — всё, включая `ai` (только из web, 30 дней). `ai` в остальные пресеты не входит: текст экрана уходит третьей стороне.

## 3. Рантайм скриптов на TypeScript

### 3.1 Варианты

| Вариант | За | Против | Решение |
|---|---|---|---|
| **esbuild + goja** | Чистый Go; goja уже в дереве зависимостей molo (indirect через holtdroid, #210) [V]; esbuild Go API: `api.Build` с `LoaderTS` и плагином-резолвером; опыт holtdroid (`watch`, `dismissIf`) переносится | Нет жёсткого лимита памяти в процессе — решается подпроцессом | **Да** |
| esbuild + QuickJS на wazero (`fastschema/qjs`) | ES2023, лимиты памяти и времени в опциях | Мало релизов, форк называет проект неподдерживаемым; wasm-граница медленнее | Запасной вариант |
| Frida JS на устройстве | Уже в образе | Root в процессе приложения, анти-Frida, нет TS-инструментов | Нет: Frida остаётся capability разработчика |

### 3.2 Сохранение

1. `esbuild.Build`: точка входа `main.ts`, `Format: IIFE`, `Target: ES2017`, `Bundle: true`; плагин резолвит `@scripts/<slug>` в файлы из git на текущем HEAD. Ни npm, ни `fs`, ни сети в бандле.
2. Разбор бандла `goja/parser`; линт правил (раздел 5) и проверка `meta`: селекторы, `needs` не шире capabilities токена, имена в `secrets` и `vars`, запрет `eval`/`Function`, циклы `stage`.
3. Проверка типов — опционально: `tsgo --noEmit` против `molo.d.ts` и `scripts.d.ts` с таймаутом 5 с, если нативный компилятор TS 7 уложится в ≈ 30 МБ образа [U, спайк в P2c]. Без него агент проверяет типы у себя: `molo_studio types` отдаёт `.d.ts` и `tsconfig.json`.
4. Коммит в git: исходники, бандл и `lock.json` с sha импортированных скриптов.

### 3.3 Запуск

- Подпроцесс `molo script-host` (тот же бинарь) получает бандл и замороженный набор capabilities; говорит с сервером JSON-RPC по stdin/stdout. Каждый вызов API — RPC, сервер исполняет его как шаг активности (`actor.kind: script`) через `contract.AgentClient`, как `molo_do`.
- Лимиты: 5 минут на запуск (до 15 через `meta.timeout`), 2 000 шагов, `GOMEMLIMIT=96MiB` плюс сторож RSS (128 МБ → kill, причина `memory_limit`), `vm.Interrupt` по таймауту, `nice`. Наружу скрипт выходит только через API: нет `fetch`, `eval`, `Function`, файлов.
- `watch()` опрашивает `/v1/device/ui` с сервера раз в ≈ 1.5 с (дамп дерева занимает 1–2 с), а не раз в 900 мс, как в агенте holtdroid.
- Задержка HTTP до агента на каждом шаге — та же цена, что уже принята для `molo_do`.

### 3.4 Типы

Каждая функция API — одна запись в Go-таблице: имя, TS-сигнатура, capability, привязка. Из неё генерируются `molo.d.ts` (с фильтром по capabilities токена) и тест, что каждая привязка в goja есть в таблице и наоборот. `molo_studio types` добавляет `scripts.d.ts` (экспорты скриптов владельца) и union имён переменных. Ресурс `molo://types/molo.d.ts` — для клиентов с Resources.

### 3.5 Скрипты вызывают скрипты (треб. 1.3)

- **`import { ensureLoggedIn } from "@scripts/gm-login"`** — библиотечный код, связывается при сохранении, пинится sha в `lock.json`. Конвенция: этап — идемпотентная функция `ensure*`.
- **`await stage("gm-login", params)`** — вложенный запуск со своими `needs` и `secrets` (пересечение с правами вызывающего), своей группой в ленте и типизированным результатом. Для этапов, которые запускают и отдельно. Глубина ≤ 3, циклы ловятся при сохранении.

### 3.6 API скриптов (v1)

```ts
screen.tree / find / all / exists / wait / dismissIf / tap / swipe / scroll / type / key / shot   // как mcp.md §5.2, но async
screen.images(): ImageNode[]  ·  barcode.scan({region?}): Code[]  ·  barcode.render(code): Image
web.*  ·  app.open / restart / clearCache  ·  camera.feed({code} | {image, name?}) / camera.off()
step({why, done?, act, verify?, atomic?})  ·  stage(slug, params)  ·  note(text)
vars.get(name)  ·  secret(name)              // непрозрачный дескриптор
store.get / set                              // JSON ≤ 256 КБ на скрипт
widget.set(id, data)  ·  wallet.update(id, patch)
owner.choose(q, options) / owner.confirm(q) / owner.input({kind, prompt})
notify({title, body, level, actions})  ·  ai.summarize / translate / classify / extract
output.text / image / code / table / json   ·  params, log, sleep
```

Пример (комментарии в коде — требование 1.1, их видит владелец через `why`):

```ts
import { ensureLoggedIn } from "@scripts/gm-login"

export const meta = {
  name: "ГастроМаркет: активировать промокод",
  icon: "svg:promo-tag", app: "com.example.gastromarket",
  params: { code: s.string() }, needs: ["screen", "input"], secrets: ["GM_PHONE"],
} as const satisfies Meta

export async function run(p: Params<typeof meta>) {
  // Экран промокодов доступен только после входа; этап входа идемпотентен
  await ensureLoggedIn()
  await step({
    why: `Ввести промокод ${p.code} в разделе «Промокоды»`,
    done: () => screen.exists(`text~=${p.code} >> near=text~=Активирован`),
    act: async () => {
      await screen.tap(["id=nav_promo", "text~=Промокоды"])
      await screen.type(p.code, { into: "role=textbox", submit: true })
    },
    // «Уже использован» — тоже успех: промокод активирован раньше
    verify: () => screen.wait(["text~=Активирован", "text~=уже использован"], { ms: 8000 }),
  })
}
```

**`web.*` сделано (2026-12-04, `internal/runs/web.go`, `internal/mcp/web.go`).** Чтение: `web.targets()`, `web.dom(opts?)`, `web.text(opts?)`, `web.find(query, opts?)`, `web.console(opts?)`, `web.network(opts?)` — нужны `"screen"` и `"web"` в `meta.needs` (как `device.look` и `molo_look web`); `web.request(id)` (заголовки и тела) — ещё и `"traffic"`. Действия: `web.click`, `web.tap`, `web.fill(sel, value)`, `web.type(text, {sel?, submit?})`, `web.select(sel, {value|label|index|checked})`, `web.scroll(dir, {sel?, amount?})`, `web.key`, `web.navigate(url)` — `"web"` и `"input"`, это шаги `molo_do` через тот же `ScriptDo` (лента, lease, `guard` заблокированного приложения, пауза владельца); `web.wait({sel|text|gone|js?})` и `web.eval(js)` — для `js` ещё `"web.eval"`. `web.fill` и `web.type` принимают `secret()` и `login.totp()`: значение подставляет сервер, как у `screen.type`. Чтение идёт через `ScriptWeb` с тем же фильтром списка запрета, что у `molo_look web`; ответы проходят маску секретов запуска. Студия знает `web` и `web.eval` в `meta.needs` и не пускает их шире capabilities токена. `web.console()` пока возвращает пустой список: агент holtdroid держит строки консоли только во время записи сессии ([mcp.md](mcp.md) раздел 4).

## 4. Версии через go-git

- Раскладка `studio.git`: `scripts/<slug>/*.ts`, `widgets/<id>.json`, `wallet/<id>.json`, `icons/<name>.svg`, `tasks/<id>/brief.md`. Заметки, наблюдения, данные виджетов и переменные — в sqlite: они растут и чистятся по ретенции.
- Только plumbing go-git (blob/tree/commit без worktree) и `transport/ssh|http`. Автор коммита — имя токена или `owner`, сообщение — `note` из save. Откат — новый коммит.
- **Remote** (Settings → Studio): URL плюс deploy-ключ ed25519, который генерирует сервер, или HTTPS-токен из секрета. Push после каждого коммита с повтором. Pull по кнопке или расписанию, только fast-forward; при расхождении панель показывает его, сервер ничего не сливает. Скрипт с одобренным расписанием после pull требует повторного одобрения, если изменилось содержимое по его sha.
- `database.type: memory`: репозиторий в памяти, сервер пишет предупреждение; переменные и секреты живут до рестарта (панель об этом говорит), расписания выключены.
- go-git v5 и esbuild прогнать через оценку зависимостей перед добавлением.

## 5. Задачи, заметки, наблюдения и правила работы (треб. 1.1)

**Сделано (2026-12-04):** §5.1 и тексты §5.2 — пакет `internal/tasks`, миграция `00009`, `molo_studio task.*`, `molo_look keep`, страница Tasks в панели; описание — [server.md](server.md) «Задачи» и [mcp.md](mcp.md) «Что уже сделано». Отличия от плана ниже:

- `task_link` хранится, но ставится только явно: новые действия `task.link {id, ref, kind?=script}` и `task.unlink` (в §2 их нет). `script.save`/`script.run` сами задачу не связывают.
- `task.note` принимает `noteId`: правка заметки (и возврат очищенной). `task.clear` не трогает закреплённые заметки; одну заметку удаляет `task.clear {id, noteId}`. `task.notes {deleted: true}` показывает очищенные за 7 дней.
- `task.update` меняет ещё и `title`. `task.list` без `status` — открытые и на паузе, `all` — все.
- `task.observations {id, observation}` отдаёт одно наблюдение с текстом (иначе — список без текста); `task.compare` и `observation` принимают id `o_…` или метку (тогда — самое новое с ней). `before`/`since` — RFC 3339 или возраст `72h`, `3d`.
- `keep` требует `studio.write` (у `viewer` его нет) и `task: "t_…"`; `keepImage` — только с `screen`. Текст наблюдения — все текстовые части ответа (у `ui` — вместе с маркерами `<untrusted>`), ≤ 64 КБ, картинка — JPEG/PNG ≤ 4 МиБ. Маскирование — та же маска `internal/vars` до записи и при чтении (для секретов, добавленных позже), и на title, goal, заметках тоже; картинки не маскируются.
- Ретенция без фоновой задачи: просроченное (наблюдения старше 30 дней, заметки, очищенные больше 7 дней назад) удаляется при `keep` и `task.list`; лимиты 200 штук и 20 МБ на задачу — после каждого `keep`, старые первыми.
- `molo_look devices` дописывает к ответу вторую текстовую часть `{openTasks: [{id, title, pinned?}]}`, если у токена есть `studio.read` (JSON-массив устройств не меняется). `task: "t_…"` в `molo_do` показывает в ленте заголовок задачи.
- §5.2: правило 7 в instructions сервера (задачи для работы на несколько дней), темы `molo_help rules` и `molo_help tasks` (она же `multi-day-task`, с плейбуком), описание `molo_studio` упоминает задачи. MCP Prompt `write-script` и `author: <script>` (заметки из скриптов) — позже, как и задачи в API скриптов.

### 5.1 Модель

```
task         {id t_…, title ≤ 80, goal ≤ 2 КБ, status: open|paused|done, createdAt, updatedAt}
task_link    {task, kind: script|widget|wallet|var, ref}
task_note    {id, task, at, author: owner|<token>|<script>, text ≤ 2 КБ, pinned, deletedAt?}
observation  {id, task, label, at, device, action, text (ответ molo_look), image? (только keepImage:true), bytes}
```

- Заметки: `task.note`, `task.notes`, `task.clear`. Удаление мягкое, 7 дней.
- Наблюдения: `molo_look … keep:"promo-screen" task:"t_…"` сохраняет текст ответа (дерево, коды, state). Картинка — только с `keepImage: true`, и видит её только владелец в панели (в MCP не отдаётся повторно). Ретенция: 30 дней, 200 наблюдений и 20 МБ на задачу, что раньше. `task.compare` — `mcpfmt.DiffUI` между двумя наблюдениями: «как было в понедельник» против «как сейчас».
- Точка входа агента, вернувшегося через несколько дней: `molo_look devices` и `task.list` показывают открытые задачи с последней закреплённой заметкой.
- Маскирование секретов (раздел 9) применяется к наблюдениям до записи.

### 5.2 Правила и где они звучат

Правила: **комментируй, проверяй результат, будь идемпотентен, не доверяй экрану.** Повторяются в instructions сервера (≤ 600 символов), в описании `molo_studio` («скрипты без why/done/verify не сохраняются»), в `molo_help rules`, плейбуках и MCP Prompt `write-script`. Работает всегда только линт при сохранении:

| Правило линта | Уровень |
|---|---|
| У каждого `step` непустой `why` (≥ 12 символов, не повторяет имя) | error |
| Шаг с изменяющими вызовами (`tap`, `type`, `swipe`, `open`, `camera`, `web.click`…) без `verify` | error |
| Такой шаг без `done` | error, если нет `// molo:non-idempotent <причина>` |
| Изменяющий вызов вне `step` | error |
| Секрет передан не в `type`/`fill` | error |
| `camera.feed` без `camera.off()` в `finally` | warning |
| Меньше 5% строк с комментариями при > 40 строках; нет комментария над `run` | warning |
| `screen.wait` без альтернатив и без `ms`; селектор только `at=`/координаты | warning |

`why` попадает в ленту активности и в отчёт `needs_repair`: комментарий становится данными для владельца.

### 5.3 Идемпотентность в рантайме

- `done()` вернул true — шаг пропущен со статусом `skipped: already done`.
- После паузы или вытеснения текущий шаг начинается заново с `done()`.
- `verify` с альтернативами: совпадение со второй («уже использован») — успех с пометкой `verified: alt`. Это и есть «промокод уже активирован — не ошибка».
- `needs_repair` и дрейф селекторов — как в mcp.md §5.4.

## 6. Виджеты, иконки, превью, Wallet (треб. 1.2, 1.4)

### 6.1 Схема блоков v1

`widget {id, title, icon, description, size: s|m|l, blocks[], refresh?}`. Блок — объект с одним ключом-типом:

`text{md, tone}` · `stat{label, value, unit?, delta?}` · `progress{label, value, max}` · `tier{name, next?, progress?}` · `list{items[{title, subtitle?, trailing?, icon?}], max}` · `chart{kind: line|bar|spark, series[{name, points[]}]}` (≤ 3 серии, ≤ 60 точек) · `code{format, text, caption?, number?}` · `image{app: "<package>"} | {icon: "svg:<name>"}` · `button{label, run: slug, params?, confirm?}` · `row{blocks[]}` · `divider` · `updated{at, by}`.

- Форматы `code`: QR, Aztec, DataMatrix, PDF417, EAN-8/13, UPC-A/E, Code39/93/128, ITF, Codabar; для QR — `ecLevel` и `version?`.
- Значения — литералы или ссылки `{"$": "data.balance"}` на данные, которые пишет скрипт (`widget.set`). Структура — в git, данные — в sqlite, для `chart` — 90 последних точек.
- Валидация — JSON Schema при сохранении; та же схема отдаётся в `molo_help widgets`.
- Markdown в `text` — без ссылок, картинок и HTML: текст от агента недоверенный.

### 6.2 Иконки

- `app: "<pkg>"` — иконка пакета с устройства (через `apk` holtdroid и кэш); агент картинок не загружает.
- `svg:<name>` — свой SVG из `icons/`, санитайзер по белому списку:
  - элементы `svg, g, path, circle, rect, line, polyline, polygon, ellipse`;
  - атрибуты `d, cx, cy, r, x, y, width, height, rx, points, transform, fill, stroke, stroke-width, stroke-linecap, stroke-linejoin, opacity, viewBox`;
  - `fill`/`stroke` — только `currentColor`, `none` или токены палитры `--accent|--ink|--muted`;
  - нет `style`, `href`, `<text>`, градиентов, фильтров, `on*`; `viewBox` 24×24, ≤ 4 КБ, ≤ 64 элемента.
- SVG пересобирается из разобранного дерева, а не пропускается как есть. Это подмножество одинаково рисуют oksvg (PNG) и браузер.

### 6.3 Рендереры

1. **React** в web-панели: интерактив, светлая и тёмная тема из `design/STYLE.md`.
2. **Go `html/template`**: статичный HTML с инлайн-CSS для MCP Apps и `widget.preview format:"html"`.
3. **Go PNG**: вертикальный стек и `row`, ширина 360/720 px; текст — `x/image/font/opentype` со встроенным Onest, SVG — oksvg + rasterx (уже зависимости holtdroid), коды — boombuler/barcode, графики — линии rasterx. Без headless-браузера. Тот же рендер позже даёт картинки для WidgetKit и Glance.

Дрейф рендереров ловят golden-тесты на общем наборе фикстур (HTML — снапшот, PNG — `-update`).

### 6.4 Wallet

Карта — виджет вида `wallet`:

```json
{"kind":"wallet","program":"ГастроМаркет","icon":{"app":"com.example.gastromarket"},
 "fields":{"balance":{"$":"data.points"},"tier":{"$":"data.tier"},"number":{"$":"data.card"}},
 "code":{"format":"ean13","text":{"$":"data.card"}},
 "actions":[{"label":"Активировать акции","run":"gm-promos"},
            {"label":"Скидка по QR","run":"gm-scan","input":{"kind":"code"}}],
 "refresh":{"run":"gm-sync","every":"6h"}}
```

- Экран «показать на кассе»: код на весь экран, максимальная яркость, номер крупно. Код всегда **перерисован** из `{format, text}`, не скриншот.
- `refresh` — предложение агента; включает владелец, как расписание (mcp.md §5.7). Обновление — `wallet.update(id, patch)` из скрипта.
- Ветвления — обычный код: `owner.choose("Какой магазин?", options)`, `owner.confirm("Списать 500 баллов?")`, `owner.input({kind: "code"|"text"|"number"|"photo", prompt})`. Запрос висит листом в панели (и приходит Web Push'ем) до 10 минут; ответ — недоверенные данные. `input.kind: "code"` в web: загрузка картинки, вставка текста или вебкамера, декодирует сервер. Отдельного DSL потоков нет.
- **«Отсканировать QR в приложении»**: `camera.feed({code})` → сервер рисует PNG (`widgets.CodePNG`) → тело запроса `PUT /v1/camera/file` агента (`contract.AgentClient.UploadCamera`, holtdroid 06683283) — устройство может не видеть сервер по сети, поэтому одноразового URL и `fileUrl` нет. Картинку из чата агент подаёт шагом `molo_do` `{"camera": {"image": "<base64>"}}`, владелец — во вкладке Camera ([server.md](server.md) «Камера», сделано 2026-12-04). Камера есть только на образах с camera HAL (`Camera.Available`); иначе понятная ошибка.

### 6.5 Что сделано (ядро, `internal/widgets`, 2026-12-04)

Пакет самодостаточный; подключение к серверу, MCP, sqlite и панели — 6.6.

- **Схема v1**: Go-типы для `widget` и `wallet` по 6.1 и 6.4, строгий разбор (неизвестные поля и ключи блока — ошибка), валидация со списком `{path, message}` и лимитами (`MaxTitle` 80, `MaxText` 2000, ≤ 32 блоков вместе с `row`, `row` ≤ 4 и без вложенности, список ≤ 20, график ≤ 3×60, код ≤ 1024 байт, линейный ≤ 80, `params` ≤ 2 КБ, `refresh.every` 15m…7d, карта ≤ 8 полей и 4 действий). Ссылки — только `data.<key>[.<key>…]`. Значения из `data` при рендере обрезаются, а не роняют его: строки до 2000 символов, точки графика до ±1e12, NaN и бесконечности отбрасываются. JSON Schema (draft 2020-12) лежит рядом (`schema.json`, `widgets.Schema()`); тест сверяет её с Go-типами и прогоняет общий корпус через обе проверки. Чего схема выразить не может (контрольные цифры, Markdown без ссылок, диапазон `every`), ловит только Go.
- **SVG-санитайзер** по 6.2: `encoding/xml` в strict-режиме без DOCTYPE и сущностей, белый список элементов и атрибутов, `viewBox` ровно `0 0 24 24`, ≤ 4 КБ, ≤ 64 элемента, глубина ≤ 8, `d` ≤ 2 КБ, числа в пределах ±1000; на выходе SVG собирается заново. К списку атрибутов добавлены `x1, y1, x2, y2` (без них `line` не нарисовать) и `ry` (для `ellipse`). Токены палитры пишутся как `var(--accent)` или `--accent`. Есть фаззер.
- **Коды**: QR (`ecLevel`, `version`), DataMatrix, EAN-8/13, UPC-A/E, Code39/93/128, ITF, Codabar рисует gozxing (он уже в зависимостях для чтения), Aztec и PDF417 — boombuler/barcode (у gozxing нет для них writer). Тест кодирует и читает обратно gozxing.
- **Рендереры**: HTML (`html/template`, инлайн-CSS на токенах STYLE.md, без JS, SVG иконок, кодов и графиков инлайном, иконка приложения — пересжатый PNG в `data:`) и PNG (ширина 360 или 720, `x/image/vector` + Onest 400/600/700, подмножества latin и cyrillic из `@fontsource/onest`, OFL в `fonts/OFL.txt`; SVG — oksvg + rasterx; высота обрезается на 2400). Курсив в PNG рисуется прямым начертанием. Тёмной темы в HTML пока нет.
- Иконки приложений и свои SVG приходят через интерфейсы `AppIcons` (пакет → PNG) и `SVGIcons` (имя → SVG), их даст сервер; без иконки рисуется заглушка. Golden-файлы — `testdata/golden`, обновление `go test ./internal/widgets -update`; PNG сравниваются с допуском, потому что amd64 и arm64 могут расходиться в младших битах.

### 6.6 Что сделано (подключение, 2026-12-04)

Хранилище (`widgets.Store`: `widgets/`, `wallet/`, `icons/` в `studio.git`, данные в `widget_data`, миграция `00012`), привязки `widget.set`, `wallet.update`, `owner.choose|confirm|input`, `molo_studio widget.*`, `wallet.*`, `icon.save`, ресурсы MCP Apps `ui://molo/{widget|wallet}/<id>`, UI API `/api/v1/widgets`, `/api/v1/prompts`, `/api/v1/icons/app/{package}`, иконки приложений с кэшем `app_icons`, секция Widgets и страница Wallet в панели. Описание — [server.md](server.md) «Виджеты и Wallet», [mcp.md](mcp.md) «Что уже сделано». Отличия от плана:

- `refresh.every` сам ничего не запускает: по таймеру карту обновляет обычное расписание скрипта `refresh.run`, которое агент добавляет через `molo_studio schedule.add {slug, every}` (интервал принимает и `1d`), а владелец одобряет (§3.5, [server.md](server.md) «Расписания, этапы и уведомления агентов»); ответ `widget.save`/`wallet.save` с `refresh` подсказывает это. Вручную — «Refresh now» в карте и кнопка в шапке виджета.
- `input.kind: "photo"` проходит валидацию, но запуск отвечает 422: принимать и хранить фото пока негде. `owner.input` принимает `code`, `text` и `number`; вебкамеры в панели нет, только картинка или текст.
- Вопросы владельцу живут в памяти процесса: рестарт сервера обрывает запуск вместе с вопросом. С 2026-12-04 вопрос приходит и Web Push'ем ([server.md](server.md) «Web Push»).
- Экран «на кассе» — крупная карта с кодом на белом фоне на странице Wallet; яркость браузер менять не умеет.
- Секреты: агенту коды и данные рисуются из замаскированных данных, владельцу код — из исходных, чтобы карта сканировалась; текст в панели маскируется.
- Тёмной темы у виджетов в панели нет, как и у самой панели (`forcedTheme="light"`).

## 7. Устройство на несколько исполнителей (треб. 1.5)

```
device_lease  {device, holder{kind: owner|mcp|run, id}, priority, since, heartbeat, atomicUntil?}
run_queue     {id, device, script, params, priority, enqueuedAt, maxWaitUntil, state}
```

| Кто | Приоритет | Сколько держит |
|---|---|---|
| Владелец | 100 | Пока управляет экраном, плюс 60 с |
| Интерактивный MCP | 50 | Вызов плюс «липкие» 120 с после последнего, чтобы расписание не вклинилось между вызовами агента |
| Запуск владельцем из карточки или Wallet | 40 | До конца запуска |
| Расписание, refresh, триггеры | 10 | До конца запуска |

- На устройстве одновременно работает **один** исполнитель. Ожидающие запуски — FIFO внутри приоритета, ждут до `meta.maxWait` (10 минут), потом `skipped: device busy` в журнал и следующий слот.
- **Вытеснение кооперативное.** Каждый RPC скрипта и каждый шаг `molo_do` проверяют lease; старший приоритет ставит младшего на паузу на границе вызова. Исключение — `step({atomic: true})` не дольше 30 с (ввод кода, оплата). MCP-агент получает `preempted_by_owner` или `device_busy` с `retryAfterMs` и описанием, кто занял устройство.
- **Владелец:** «Пауза очереди» на устройство и глобально (новое не стартует, текущее на паузе); «Перехватить» — lease без таймера; «Вернуть» — `released_by_owner` и сводка действий владельца без текста. Присутствие без кнопок: прокси `/d/{id}/agent/*` видит управляющие фреймы scrcpy от браузера, любой продлевает lease владельца — это же «прерывание касанием» из mcp.md §3.4.
- **Связь с кодом.** Реализовано в `internal/lease` ([server.md](server.md) «Очередь устройства»): `device_lease` в sqlite (миграция `00008`), маршрут `POST /api/v1/devices/{id}/agent-control` остался и принимает `pause`, `resume`, `stop`, `takeover`, `release`; флаг паузы ушёл из `internal/activity`. Планировщик cron (5 полей, минимум 15 минут) с одобрением по sha будет жить в `internal/scheduler`.
- **Отличия реализации (2026-12-04).** Отдельной таблицы `run_queue` нет: очередь ждущих — в памяти процесса, а ждущий запуск — строка `script_runs` со статусом `queued` (после рестарта — `failed`/`canceled`, как идущие); `skipped: device busy` — статус `skipped`. Владельца-держателя после рестарта восстанавливаем, держателей-агентов и запусков снимаем. `queue.pause`/`queue.resume` — это `pause`/`resume`; глобальной паузы ещё нет. Присутствие владельца по кадрам scrcpy в `/d/{id}/agent/*` и «владелец 60 с» не сделаны: владелец держит lease только через «Перехватить». `released_by_owner` — событие ленты, без сводки действий. MCP-агента вытесняет только владелец, и он перехватывает сразу: ждущий агент получает `device_busy` с `holder.kind: owner`, прерванный посреди пакета — `preempted_by_owner`. `meta.maxWait` — секунды, 1–3600. Перехват и стоп владельца прерывают и `atomic`-шаг.

## 8. AI внутри сервера (треб. 2)

> 2026-12-04: решение дополнено встроенным агентом — [agent-runtime.md](agent-runtime.md). Скрипты могут звать его через `agent.ask/task/wait/clarify`, а переключатель Settings → AI → AI for scripts отправляет `ai.*` ему вместо API-провайдеров; провайдеры ниже остаются бэкендом «API-ключ» и путём без контейнера.

- Провайдеры в Settings → AI: `{name, kind: openai|anthropic, baseUrl, model, keySecret, pricePerMTok?}`. Покрывает OpenAI, OpenRouter, Ollama, vLLM, LM Studio, Groq и Anthropic.
- Два адаптера на `net/http` (как OpenBao в holtdroid #12): `chat/completions` с `response_format: json_schema` и Messages API со схемой через принудительный tool. SDK не тянем.
- API скриптов: `ai.summarize(text, {lang?, maxWords?})`, `ai.translate(text, to)`, `ai.classify(text, labels)`, `ai.extract(textOrImage, s.object({...}))` — типизированный JSON через `Infer<>`.
- Безопасность: `ai` в `needs`, одобряется вместе с расписанием (текст экрана уходит третьей стороне). Значения секретов вырезаются из промпта. Ответ модели — недоверенные данные: не передаётся в `stage`/`run` как slug, помечен в ленте.
- Бюджеты: месячный лимит токенов и стоимости на скрипт и на сервер, таймаут 30 с, таблица `ai_usage`, ошибка `ai_budget`.
- Без провайдера всё остальное работает; `ai.*` возвращает `ai_unconfigured`.

**Сделано (2026-12-04):** пакет `internal/ai`, миграция `00019` (`ai_usage`), привязки `ai.*` и `s.*`, capability `ai`, маршруты `/api/v1/ai…`, раздел Settings → AI; описание — [server.md](server.md) «AI в сервере», тема `molo_help ai`, гайд — [guides/ai.md](guides/ai.md). Отличия от плана выше:

- Схема у Anthropic задаётся через `output_config.format` (structured outputs), а не принудительным tool: у моделей с постоянным thinking принудительный `tool_choice` недоступен. `effort` и thinking не настраиваются.
- У провайдера одна модель; `default` — имя провайдера. Цена — две цифры, `inputPrice` и `outputPrice` (доллары за миллион токенов).
- `ai.extract` принимает только текст, картинок пока нет. `ai.translate(text, to, opts?)` и `ai.summarize(text, opts?)` принимают `provider` в опциях.
- Бюджеты по умолчанию — 2 млн токенов на сервер и 200 тыс. на скрипт в месяц, денег не считают, пока у провайдера нет цены. Оценка ввода до вызова — байты / 3.
- Пометка ответа модели — строка в журнале запуска, а не событие ленты активности. Запрета на использование ответа как slug в `stage`/`run` нет: правило «ответ — данные» стоит в промпте, в `molo_help ai` и в гайде.
- Capability `ai` вошла в пресет `assistant`; существующие токены `assistant` без своего набора миграция `00019` переводит в `custom` без `ai`, как `00017` с `traffic` и `00018` с `web`. На экране согласия OAuth `ai` по умолчанию не отмечен (тратит бюджет и шлёт текст экрана провайдеру).
- Недавний вход нужен не только для нового ключа, но и когда сохранённый ключ уходит туда, куда раньше не уходил (новый `keySecret`, другой `kind` или `baseUrl`); редиректы провайдера не исполняются. Ключ, который перестал быть ключом (провайдер удалён или `keySecret` сменился), скриптам по-прежнему недоступен, пока его секрет не удалён: имена бывших ключей хранятся отдельно (`ai-former-keys`).
- Пределы защиты от prompt injection: текст из приложений может содержать инструкции, и модель может им последовать (неверная сводка, не та метка, выдуманные поля). Сервер гарантирует только, что секреты владельца не уходят провайдеру, ключ не достаётся скрипту, а вывод проверен по схеме; смысл ответа скрипт проверяет сам.

## 9. Переменные и секреты (треб. 8)

- `vars` — видимые значения (id магазина, город), читаются через MCP. `secrets` — запись только в web, агент видит имена.
- Области: `server` и `script` (перекрывает). Имена `[A-Z][A-Z0-9_]*`.
- Хранение: таблица `variables {scope, name, kind, ciphertext, keyId, updatedAt}`, AES-256-GCM ключом `HKDF(sessionKey, "molo-vars-at-rest")`; `molo vars rekey` для смены `sessionKey`. Та же схема, что у фразы Molo ID ([server.md](server.md) «Molo ID»). С `memory` переменные и секреты работают до рестарта (решено при реализации: потеря значений при рестарте не останавливает устройства и не выкидывает владельца). Секрет короче 4 символов не принимается: такой маска испортила бы весь вывод.
- Маскирование: точное значение, base64, URL-кодировка и hex вырезаются из деревьев, DOM, логов, `output`, `notify`, промптов AI и наблюдений. Привязка секретов к пакетам и хостам — mcp.md §5.3.
- `vars.request {name, kind: var|secret|login, why, scope, apps?, sites?}` — карточка владельцу с полем ввода. Агент значений не создаёт. (Реализовано: просьбы — таблица `variable_requests`, одна на область и имя, закрываются сохранением значения; карточка «Agents asked for» в Settings → Variables.)
- В скриптах: `vars.get("CITY")`, `secret("GM_PHONE")`. (Реализовано: имена объявляются в `meta.vars` и `meta.secrets`, линт сверяет литеральные имена в main.ts, запуск — все. `secret()` — дескриптор `{$secret}` без обращения к серверу; сервер подставляет значение только в текст шага `type` в `device.do`, иначе ошибка. Значения, введённые запуском, маскируются в его логе, результате и во всём, что устройство возвращает скрипту.)

### 9a. Пароли (менеджер паролей поверх секретов)

Запрос мейнтейнера 2026-12-04: расширить хранилище секретов до менеджера паролей, встроенного в систему устройства и доступного только в web-панели и через MCP, с привязкой записей к приложениям и сайтам.

- **Запись** — вид секрета `login`: `{title, username, password, totp?, notes?, apps: [package…], sites: [origin…]}`. Шифрование, `rekey` и поведение при `memory` — те же, что у секретов. Пароль и TOTP-сид после записи не отдаются ни в API, ни агенту; `username`, `title`, `apps` и `sites` видны.
- **Где доступно.** Создание, правка и просмотр пароля (после недавнего входа) — только web-панель. Нативные клиенты записей не показывают. MCP видит метаданные и может попросить запись (`vars.request {kind: login, apps, sites}`), а скрипты используют её через `login.fill(entry, {username: sel, password: sel})`: значения вводятся на устройство, в скрипт не попадают и маскируются везде, как секреты. Маска не мешает скрипту нарочно ввести секрет в видимое поле и подобрать его через `find`/`wait_for`; это закроет проверка привязки при вводе.
- **Интеграция в систему устройства.** Сервис автозаполнения Android (`AutofillService`) в molo-bridge (P3): когда приложение из `apps` или сайт из `sites` (WebView и Chrome отдают домен через `webDomain`) запрашивает заполнение, bridge спрашивает сервер по каналу агента, и владелец заполняет поле прямо со стрима, без копирования через буфер. Сопоставление строгое: пакет плюс сертификат подписи (запоминается при первой привязке), сайт — по origin. На устройстве ничего не хранится.
- **Импорт и экспорт** — CSV в форматах Bitwarden, 1Password и Chrome, только в web, после недавнего входа. TOTP показывается в web кодом с таймером, скрипт получает его через `login.totp(entry)` (значение маскируется).
- **Как реализовано (2026-12-04).** Логин — вид `login` в таблице `variables`, без новой схемы. `login.totp(entry)` возвращает не код, а дескриптор `{$totp}`, как `secret()`: код подставляется только в текст шага `type`, в скрипт не попадает вовсе. Есть и `login.info(entry)` (метаданные). Правка логина в web идёт через показ записи (сначала Show, потом Edit), поэтому форма отправляет все поля. Сделан только импорт: экспорт CSV, проверка привязки к `apps`/`sites` при вводе и `AutofillService` — позже. Имена при импорте — из заголовков записей, в области сервера.
- **Чем это не является.** Синхронизации с внешними менеджерами паролей и браузерного расширения нет: это хранилище для устройств Molo и их автоматизаций.

Фазы: модель, web и MCP — P2c вместе с секретами (+1 ew); `AutofillService` — P3 (+1 ew).

## 10. Уведомления от агентов (треб. 6)

- `molo_studio notify {title ≤ 80, body ≤ 1 КБ (md без ссылок и картинок), level: info|success|warning|action, task?, card?, actions[]: open-card|run-script|open-device|open-task}`; `notify()` в скриптах — та же форма.
- Хранение: `agent_notifications`, 90 дней, вкладка «Agents» в inbox рядом с уведомлениями устройств; отправитель — имя токена или скрипта с иконкой.
- Доставка: SSE в панель сразу (P2d); Web Push и relay — когда есть P4 (шифротекст ≤ 2.9 КБ, только текст и id).
- Лимиты: 10 в час на отправителя, `action` — 5 за 10 минут; владелец глушит отправителя.

## 11. MCP UI, QR из чата, подключение веб-клиентов (треб. 3)

- **MCP Apps.** У `widget.show`, `wallet.show`, `task.show` — `_meta.ui.resourceUri = "ui://molo/widget/<id>"`, ресурс — HTML из Go-рендерера (`text/html;profile=mcp-app`). Claude поддерживает MCP Apps с января 2026, остальные клиенты — по матрице [V, блог MCP]; у ChatGPT свой `text/html+skybridge` [U, спайк]. Клиенту без MCP Apps — PNG как `ImageContent` и текстовая сводка. Кнопки в приложении вызывают `tools/call` через мост хоста; подтверждение спрашивает хост.
- **QR из чата** (LLM не отдаёт байты картинки и ненадёжно читает QR):
  1. MCP App «Scan in app» с drop-зоной: в HTML ресурса одноразовый upload-токен (10 минут, одна загрузка, выдан при авторизованном `resources/read`); `connectDomains` в CSP — только origin Molo. Сервер декодирует → `up_…` → `molo_do camera:{upload:"up_…"}` подаёт **перерисованный** код.
  2. `molo_studio upload.link` — короткая ссылка, владелец открывает её на телефоне и загружает картинку или сканирует камерой.
  3. Текст кода, если пользователь его вставил, и `local:` у stdio-моста.
- **OAuth 2.1.** Удалённые коннекторы ChatGPT ждут OAuth; custom connectors claude.ai умеют и статический заголовок, но OAuth для них — основной путь [V, документация Anthropic и OpenAI, 2026-12-04]. Molo — свой authorization server по MCP auth spec: `/.well-known/oauth-protected-resource` и `oauth-authorization-server`, Client ID Metadata Documents и DCR, PKCE, вход владельца passkey'ем, экран согласия с пресетом, устройствами и сроком. Токены видны в Settings → MCP access рядом с `mo_…`. «Разработчик» через OAuth не выдаётся.
- **OAuth: что сделано (2026-12-04, `internal/oauth`, [server.md](server.md) «OAuth для MCP»).** Метаданные RFC 9728 и RFC 8414, DCR (RFC 7591, только публичные клиенты), authorization code с PKCE S256, `resource` (RFC 8707), `iss` в редиректе (RFC 9207), refresh с ротацией, revoke (RFC 7009); повтор кода или refresh-токена отзывает грант. Грант — строка `mcp_tokens` (`kind: oauth`) с пресетом, частью его capabilities и списком устройств; access-токен живёт час, refresh — 30 дней от последнего обмена. Согласие — страница панели `/oauth/authorize`: вход владельца (passkey или пароль), выбор пресета, capabilities и устройств. Отличия от плана выше: **CIMD не сделан** (claude.ai и ChatGPT без него берут DCR, а CIMD заставил бы сервер ходить по чужим URL); **срок на экране согласия не выбирается** — грант живёт, пока клиент обновляет токены, и отзывается в Settings; пресеты те же, что у статических токенов (`assistant`, `viewer`, `automation`; `custom` грант не берёт). Модель доступа у статических токенов и грантов одна (`internal/tokens`): capabilities, список устройств и срок; грант хранит пресет согласия и явный список capabilities внутри него, владелец сужает его в Edit access, но не выводит за пресет; срока `expires_at` у гранта нет. Ограничение по устройствам действует в `molo_look` (включая `traffic`), `molo_do`, `script.run`, `script.log`, `schedule.*` и наблюдениях задач; задачи, виджеты и Wallet по устройствам не делятся. Redirect URI — только `https` и loopback `http` (порт у loopback не сравнивается); клиенты с кастомной схемой (Cursor) подключаются заголовком.

## 12. Коды и картинки на экране (треб. 10)

- **`molo_look images`**: из дерева — `ImageView`, `ImageButton`, `*Image*` и пустые листья площадью ≥ 2% экрана; выдача — `eN`, bounds, desc; в дереве такие узлы помечены `[img 540×540]`. Compose и Flutter часто не дают классов — тогда честное «нет данных» и совет взять `screen`. Стоит почти ничего: дерево уже есть.
- **`molo_look codes {region?}`** и `barcode.scan()`: один скриншот, кропы `images` (+8%) и весь кадр; gozxing `MultiFormatReader` с `TRY_HARDER`, для нескольких QR — `QRCodeMultiReader`. Бюджет ≤ 8 кропов и ≤ 1.5 с CPU, лимит как у скриншотов.
- Ответ: `[{format, text (untrusted), bytesB64?, ecLevel?, version?, bounds, node?}]`; версия QR — из размерности матрицы. Агент перерисовывает код в виджет или карту.
- gozxing не читает PDF417 [V, README]; рисует PDF417 и Aztec boombuler/barcode. Чтение PDF417 — `ericlevine/zxinggo` [U] или v2.

## 12a. Частота кадров без зрителя

Запрос мейнтейнера 2026-12-04: когда устройство никто не смотрит, оно должно работать примерно на 1 Гц, потому что агентским задачам большего не нужно.

**Спайк сделан** (holtdroid, решение #234; Lima aarch64, redroid 15, анимация в WebView, `docker stats`):
- `ro.boot.redroid_fps` только для чтения, его один раз читает закрытый `hwcomposer.redroid.so` с единственным режимом дисплея. `peak_refresh_rate`/`min_refresh_rate` до рендера не доходят. Отладочный вызов SurfaceFlinger `1035` меняет частоту на лету за 15 мс, но только на делители частоты режима и не ниже 20 Гц (`kMinSupportedFrameRate` в AOSP 15). **1 Гц на лету недостижим.**
- CPU контейнера с анимацией: 60 Гц — 140–175%, 30 Гц — 85–95%, 5 Гц при загрузке — ~17%, 1 Гц при загрузке — 2.5–6%, **экран выключен — 0.3%**. Домашний экран без анимаций стоит 0.3–0.7% при любой частоте.
- Выключенный экран (`POST /v1/device/actions/screen-off`, `KEYCODE_SLEEP`): activity в STOPPED, SurfaceFlinger в Off. `unlock` (`KEYCODE_WAKEUP` + dismiss-keyguard) возвращает всё за ~30 мс. Скриншот при выключенном экране чёрный.

**Решение:**
1. Когда у устройства закрывается последний экран (тот же учёт, что у сна без дела: `Hold` на WebSocket экрана), сервер Molo через 30 с шлёт агенту `screen-off`. Перед каждым пакетом `molo_do`, скриншотом, `codes`, `ui` и шагом скрипта — `unlock` (`molo_do` уже это делает). Открытие экрана в панели — тоже `unlock` до подключения потока: включает ли экран сам scrcpy, не проверено, на это не полагаемся.
2. С выключенным экраном приложения не рисуют, но таймеры и фоновая работа идут; уведомления приходят. Запись экрана такого устройства — чёрные кадры (записи в Molo нет, §5.11 плана).
3. Отдельный режим `eco` (§5.3 плана) — частота при загрузке (`redroid_fps` 5 Гц, принимается 1–240): для устройств, которые почти не смотрят. Смена — только перезапуском, по решению владельца.
4. Контракт holtdroid не меняется. Настройка устройства «Screen off when nobody watches» — по умолчанию включена.

Фаза: P2c, ≈ 0.5 ew (молo-часть).

**Сделано** (`internal/devices/screen.go`, [server.md](server.md) «Экран без зрителя»): пункты 1, 2 и 4 как написано; настройка — таблица `device_screen` (миграция `00011`), `PATCH /api/v1/devices/{id} {screenOff}` и переключатель в шапке страницы устройства. Отличия:
- отсчёт 30 с заводится не только уходом последнего зрителя, но и концом каждого вызова агента, которому нужен экран (пока вызов идёт, он держит экран, как зритель), и раз в ~30 с в цикле reconcile для работающих устройств без зрителя, у которых экран ещё не выключали в этом Run — иначе экран, включённый `molo_do` или стартом устройства, горел бы до следующего зрителя;
- «шаг скрипта» — это его вызовы устройства: `device.look ui` и `device.do`/`login.fill` идут через `molo_look`/`molo_do` и шлют `unlock` там же; отдельного `unlock` на каждый `step()` нет;
- скриншот и `codes` у скриптов пока не открыты (`device.look` — `ui|state|apps|activity`), поэтому покрываются только через MCP.

## 12b. Трафик приложений для агентов (MITM)

Запрос мейнтейнера 2026-12-04: MITM должен быть опциональным. Режим выбирает пользователь: сертификат установлен всегда или агент включает перехват ненадолго. Агенту нужен доступ к запросам за промежуток (например, с начала скрипта), чтобы писать в скриптах матчинг ответов API и брать данные из них, а не парсить экран.

Что есть в holtdroid: прокси агента (`internal/agent/mitm`) с `SetMITM{inspectHttps}` (CA ставится в системное хранилище один раз), кольцо последних завершённых потоков `GET /v1/mitm/flows` без тел, `GET /v1/mitm/flows/{id}` с телами, HAR и поток строк DevTools. Работает только с VPN-сайдкаром (`Available`).

Решение:
- **Режимы устройства** (настройка владельца, по умолчанию `off`): `off` — без прокси; `on-demand` — CA установлен, HTTPS расшифровывается только пока у агента или скрипта открыт «захват», с потолком 30 минут; `always` — расшифровка всегда. Список запрета приложений (P2b) действует и здесь: потоки пакетов из списка агенту не отдаются (как это сделано без атрибуции потоков — «Сделано» ниже). Pinning ломает расшифровку у части приложений: это видно в потоке как ошибка TLS, и агент получает подсказку.
- **Память.** Кольцо в агенте ограничено и числом потоков, и байтами (тела: до 256 KiB на ответ, всего 32 MiB на устройство, старые вытесняются; бинарные и медиа без тел). Цифры — настройка holtdroid, потолок проверяется тестом.
- **Окно запросов.** У каждого потока есть время и монотонный номер. `molo_look traffic {since: <номер|время|"task">, filter: {host, path, method, status, contentType}}` отдаёт список без тел, `traffic.get {id}` — тело (JSON обрезан до N КБ, секреты из переменных маскируются). `since: "task"` означает с начала текущего запуска скрипта или пакета `molo_do`.
- **В скриптах.** `traffic.capture(async () => { … })` возвращает потоки, случившиеся за время колбэка; `traffic.waitFor({host, path, status}, {timeoutMs})` ждёт нужный ответ после действия; `traffic.json(flow)` парсит тело. Так шаг `verify` может проверять ответ API («промокод активирован: `{status: \"ok\"}`»), а данные для Wallet берутся из ответа, а не из дерева UI.
- **Безопасность.** Тела ответов могут содержать токены пользователя приложений: в журнал активности и наблюдения задач они не пишутся целиком, только то, что скрипт сам извлёк. Capability `traffic` у MCP-токена отдельная: есть в пресете `assistant`, нет в `viewer` и `automation`.

Фаза: P2c (молo-часть: режимы, окно, API скриптов, ≈ 2 ew). Доработка holtdroid **сделана** (решение #235, `9edb71a2`): кольцо 2000 потоков и 32 MiB тел, тела ответов режутся на 256 KiB, запросов — на 64 KiB, бинарные и медиа без тел; `seq` и `wallEnd` у каждого потока; `GET /v1/mitm/flows` с `since`/`sinceTime`/`host`/`path`/`contains`/`method`/`status`/`contentType`/`limit` и long-poll `wait`; лимиты — `vpn.mitmLimits` и `HOLTDROID_MITM__*`. `seq` начинается с 1 при перезапуске агента.

**Сделано (2026-12-04):** пакет `internal/traffic`, миграция `00014` (`device_traffic`), `molo_look traffic` / `traffic.get`, capability `traffic` (в пресете `assistant`, не в `viewer` и `automation`), привязки `traffic.capture` / `traffic.waitFor` / `traffic.json`, маршруты `/api/v1/devices/{id}/traffic…` и вкладка Traffic на странице устройства; описание — [server.md](server.md) «Трафик приложений» и [mcp.md](mcp.md) «Что уже сделано», гайд — [guides/traffic.md](guides/traffic.md). Отличия от плана выше:

- `off` не убирает прокси: он есть, пока провайдер запускает устройство с VPN-сайдкаром (`provider.docker.vpn.locations` не пуст, `vpn.mitm` по умолчанию `true`). Molo в `off` держит расшифровку выключенной и отказывает в чтении потоков (`409` в UI API, ошибка в MCP и скриптах). Без сайдкара агент отвечает `available: false`, и Molo говорит, что трафик недоступен и что включить.
- Окно захвата — одно на «кого» (`owner`, `agent · <токен>`, `script · <slug> · <run>`): повторный вызов продлевает его, но не дальше 30 минут от открытия. `molo_look traffic` в `on-demand` сам открывает или продлевает окно агента на `captureMinutes` (10 по умолчанию); запуск скрипта с `traffic` в `needs` держит окно на время запуска (не дольше 30 минут) и закрывает его по окончании; владелец открывает окно кнопкой «Capture 10 min». Отдельного действия «открыть захват» в MCP нет.
- `since: "task"` у MCP-агента — с начала его последнего пакета `molo_do` на этом устройстве (сервер берёт `last` агента перед пакетом, только если у токена есть `traffic` и режим не `off`); у скрипта — с начала запуска. `traffic.waitFor` без `since` ждёт поток после начала последнего `device.do` запуска. Ещё `since` принимает RFC 3339 и длительность назад (`5m`).
- Режим переприменяется раз в 15 с только к работающим устройствам и только раз за запуск устройства (по `startedAt`) или когда окно истекло: обход не трогает устройство, поэтому on-demand устройство засыпает как обычно.
- `traffic.get` отдаёт заголовки как есть (включая `Authorization` и cookie; маскируются только секреты владельца из `internal/vars`), тело ответа — до 16 КБ (JSON сжат), тело запроса — до 4 КБ. Скрипт получает тело целиком (до потолка агента) через `traffic.json`. Ответы `traffic*` нельзя сохранить через `keep`.
- Список запрета приложений (P2b) закрывает трафик иначе, чем в плане выше: потоки агента holtdroid не несут ни пакета, ни uid, поэтому приписать поток приложению нельзя. Хук `traffic.Options.Hide` спрашивается при каждом чтении агентом или скриптом (`AgentFlows`, `AgentFlow`, `AgentLast` — его зовут `traffic.mark` и отметки `since: "task"`), до открытия окна агента или скрипта (`AgentOpen`) и перед каждым пакетом `molo_do`/`device.do` на устройстве с режимом не `off` (`Check`, у любого токена): если среди установленных пакетов устройства (`pm list packages`, системные тоже) есть пакет из списка запрета (категория `molo` здесь не считается: свои приложения Molo лежат в образе гостя и секретов владельца не держат), весь трафик устройства для агентов и скриптов закрыт (`molo_look traffic|traffic.get` отвечает `{status: "app_blocked", app, reason}`, привязки скрипта — ошибкой), пока владелец не пропустит пакет (`allowed`) или не удалит приложение. Пока трафик закрыт, окно агента или скрипта не открывается (расшифровка в `on-demand` ради них не включается), а уже открытые окна агентов и скриптов закрываются при первой же проверке; окно владельца остаётся. Когда трафик открывается снова, потоки до этого момента (по `seq` кольца; сброс кольца при перезапуске агента замечается по `last` меньше запомненного) агентам и скриптам не видны: так агент, который сам удалил банковское приложение через Настройки, не прочтёт его прежние потоки. Состояние «закрыт» живёт в памяти сервера; иначе отбрасываются только потоки WebView, у которых `X-Requested-With` — заблокированный пакет (например, оставшиеся в кольце от удалённого приложения). Чтение с ожиданием (`waitMs`, `timeoutMs`) проверяет список ещё раз после ответа. Фильтр не ломает `limit` и `wait`: чтение добирает страницы с `since=last`, пока не наберёт `limit` видимых потоков (не больше 50 страниц, дальше `more`), а ожидание, которое закончил скрытый поток, ждёт дальше до своего срока, так что `traffic.waitFor` (`limit: 1`) не вернёт пустоту из-за скрытого потока. Владелец в своей вкладке Traffic видит всё. Ограничения: если ни одна проверка не застала заблокированное приложение установленным (например, владелец удалил его в панели, или режим был `off`, пока его удаляли, или сервер перезапустился), его прежние потоки видны агентам, если это не WebView с `X-Requested-With` (кольцо агента живёт до перезапуска устройства); банковское или парольное приложение, встроенное в образ (например, Google Wallet в своём образе с GApps), закрывает трафик так же, пока владелец его не пропустит. Каждое чтение агента стоит одного `pm list packages`, чтение с ожиданием — двух, пакет `molo_do` на устройстве с включённым трафиком — ещё одного.
- Чтения трафика не пишутся в ленту активности, только в строку аудита slog.
- Запуск с `traffic` в capabilities помечается (`script_runs.traffic`, миграция `00017`, поле `traffic` запуска): его `result`, `log` и `error` в `script.log` и в ответе `script.run` видят только токены с `traffic` (у остальных `result` и `log` пустые, а `error` заменён пояснением); в ленте активности ошибка такого запуска тоже заменена пояснением, полная — в журнале запуска у владельца. Данные, которые такой скрипт сам кладёт в виджеты (`widget.set`), Wallet или уведомления, — это его явный вывод, и они не скрываются.
- Токены `assistant`, созданные до capability `traffic`, её не получают: миграция `00017` переводит статические токены `assistant` без своего набора в `custom` с прежним набором (без `traffic`); владелец добавит `traffic` в Settings → MCP access. На странице согласия OAuth `traffic` (как и `ai`) по умолчанию не отмечен, даже если коннектор его запросил, и рядом с ним предупреждение.
- `provider/fake` holtdroid рождает потоки, только пока кто-то читает `/v1/mitm/live` агента, поэтому в `molo dev` вкладка Traffic пуста; тесты MCP открывают этот поток сами.

## 13. Требование 9

| Идея | Решение | ew |
|---|---|---|
| Не показывать системные уведомления, показывать свои с историей | Да: `statusbar-expansion` и `heads_up_notifications_enabled 0` (уже в launcher-and-calls §3), inbox и «Только в шторке Molo» — P4; дизайн истории — в шторке устройства | 0.5 (P3) |
| Свой экран блокировки | Да: `locksettings set-disabled true` в госте; «заблокировано/спит» рисует клиент поверх стрима (eco/sleep, опционально PIN Molo) | 0.5 (P3) |
| Свой лаунчер для агентов, пользователь видит наш оверлей | Лаунчер-подмену **не делаем**. Задачу решает оверлей «Agent is working» в клиенте: размытый стрим, лента шагов, «Перехватить»; переключатель «показывать экран» | 1 (P2d, web) |
| «Приложение остановлено», ANR | Да: `hide_error_dialogs` / `show_first_crash_dialog` [U, спайк на 16]; падение — из logcat crash → уведомление Molo, событие агенту и `needs_repair` | 0.5 + спайк (P3) |
| Диалоги разрешений, share sheet | Нет (mainline); политика автогранта | — |

## 14. Гайды для пользователей (треб. 7)

Раздел docs «Agents», на плейсхолдерах `molo.example.dev`:

Первая версия для того, что есть сейчас (заголовок `Authorization`, `molo_help`/`molo_look`/`molo_do`/`molo_studio`, пресеты `assistant`, `viewer` и `automation`, устройства токена, подтверждения и список запрета), уже написана: [guides/](guides/README.md), на английском; планы помечены там как «Coming soon». Пункты ниже дописываются в неё по мере того, как появляются OAuth и остальной `molo_studio`.

1. **Токены и пресеты**: что выдавать себе, облачному агенту и cron. Облачным — «Автоматизация» со сроком; права на изменения — отдельный токен.
2. **Claude Code**: `claude mcp add --transport http molo https://molo.example.dev/mcp --header "Authorization: Bearer $MOLO_TOKEN"`; stdio-мост `molo mcp`. Claude Desktop и claude.ai — коннектор по URL с OAuth.
3. **Cursor, VS Code** (`mcp.json` с `headers`), **Codex CLI** (`config.toml`, `[mcp_servers.molo]` с `url` и `bearer_token_env_var`).
4. **ChatGPT**: коннектор в developer mode, OAuth.
5. **Облачные и фоновые агенты** (Claude Code on the web и scheduled tasks, Codex cloud, GitHub Actions, cron с `claude -p`): `.mcp.json` в репозитории с `${MOLO_TOKEN}`, секрет в окружении, домен в network allowlist. Совет: облачный агент пишет и чинит скрипты, регулярный запуск — расписание Molo, а не LLM каждый раз.
6. **Примеры** с промптом и ожидаемыми вызовами: «каждый понедельник активируй акции и обнови карту»; «вот QR из письма, отсканируй в приложении магазина»; «собери программы лояльности в Wallet» (многодневная задача с заметками); «каждое утро — сводка непрочитанного на русском» (`ai.*` + `notify`); «почини сломавшийся скрипт» (`needs_repair` → `task.compare` → новая версия).

## 15. Раскладка в коде

Новые пакеты (общая раскладка — [architecture.md](architecture.md) §3); `internal/skills` из прежней раскладки заменяют `studio` и `scripthost`:

| Пакет | Что |
|---|---|
| `internal/studio` | go-git хранилище, сохранение (esbuild, линт, `lock.json`), история, remote |
| `internal/scripthost` | `molo script-host`: goja, таблица API → привязки и `molo.d.ts`, JSON-RPC, лимиты |
| `internal/runs` | запуски, `stage`, `needs_repair`, дрейф, журнал |
| `internal/tasks` | задачи, заметки, наблюдения, ретенция |
| `internal/vars` | переменные и секреты, шифрование, маскирование |
| `internal/lease` | lease, очередь, вытеснение; заменяет флаг паузы в `internal/activity` |
| `internal/scheduler` | cron и refresh с одобрением по sha |
| `internal/widgets` | схема, валидация, SVG-санитайзер, HTML- и PNG-рендереры, Wallet |
| `internal/codes` | чтение и генерация баркодов, `images` из дерева |
| `internal/ai` | адаптеры провайдеров, бюджеты |
| `internal/oauth` | authorization server для MCP |
| `internal/notify` | (уже в плане) плюс `agent_notifications` |

Новые подкоманды: `molo script-host` (внутренняя), `molo vars rekey`. Новые таблицы — append-only миграциями goose.

## 16. Фазы и оценки

| Фаза | Состав | ew | Web/MCP или клиенты |
|---|---|---|---|
| **P2c. Ядро платформы** | Переменные и секреты; go-git; рантайм TS (esbuild, script-host, лимиты, таблица API, `import`/`stage`); `molo_studio script.*`, линт, `step`, `needs_repair`; задачи, заметки, наблюдения, `keep`; lease, очередь, вытеснение, перенос `agent-control`, планировщик; коды и картинки (`codes`, `images`, `barcode.*`, `camera.feed({code})`, загрузки `up_…`); частота кадров без зрителя (§12a) и трафик приложений (§12b); OAuth 2.1 и гайды | 13–15.5 | web + MCP |
| **P2d. Виджеты и Wallet** | Схема, три рендерера, SVG, иконки пакетов, `widget.preview`; карты, экран «на кассе», `owner.*`, refresh; уведомления агентов (inbox и SSE); оверлей «Agent is working» в web; MCP Apps, PNG-фолбэк, drop-зона | 7.5–8 | web + MCP |
| **P2e. AI в сервере** | Провайдеры, два адаптера, `ai.*` со схемами, бюджеты | 1.5 | web + скрипты |
| Требование 9 | Heads-up, keyguard, диалоги ошибок | 1.5 | P3 (гость) |
| Нативные клиенты | Wallet и экран «на кассе», листы `owner.*`, inbox агентов, PNG-превью в WidgetKit/Glance | +2 Android (P5), +2 iOS (P6) | клиенты |

Итого сервер и web — **≈ 23–26 ew**. Это поглощает из прежнего плана навыки из P2b (рантайм, обратный канал, версии, починка, секреты, баркоды) и агентскую часть P4 (планировщик, `notify`). P2b остаётся с Frida и WebView, подтверждениями, списком запрета и capabilities (≈ 3.5–4 ew).

**Порядок:** P2c → P2d → P2e. P2c и lease — фундамент: всё остальное — скрипты, которые делят устройство; коды нужны карточкам. OAuth можно поднять раньше, если claude.ai и ChatGPT нужны сразу: он не зависит от остального. AI — последним: без него всё работает, а с ним растёт поверхность утечки. Web Push из P4 нужен P2d только для доставки на телефон; без него — inbox и SSE.

## 17. Риски

1. goja без жёсткого лимита памяти — закрыт подпроцессом; запасной вариант QuickJS/wazero.
2. PDF417 на чтение.
3. MCP Apps в ChatGPT (свой MIME) и OAuth у claude.ai/ChatGPT — без OAuth веб-клиенты не подключатся.
4. Три рендерера виджетов дрейфуют — golden-фикстуры.
5. Задержка шагов скрипта через HTTP до агента; `watch` реже, чем в holtdroid.
6. Линт правил — эвристика: агент может написать формальный `why`. Владелец видит `why` в ленте и первом прогоне (`watch: true`).

## 18. Записи для решений

1. Встроенного LLM-агента нет; агенты внешние через MCP; AI в сервере — только ограниченные функции.
2. Скрипты на сервере Molo: TypeScript → esbuild → goja в подпроцессе; обратный канал агент → api из mcp.md §5.2 отменён.
3. Версии — встроенный go-git, remote — зеркало, pull только fast-forward, одобрения по sha.
4. Правила работы — API (`why/done/verify`) и линт на save.
5. `molo_skill` → `molo_studio`; инструментов четыре.
6. Виджеты — JSON-схема с тремя рендерерами и SVG из белого списка; ветвления Wallet — код с `owner.*`.
7. Lease и очередь на устройство, кооперативное вытеснение, приоритет владельца.
8. AI — два адаптера на `net/http`, capability `ai`, бюджеты, без sampling.
9. Переменные по образцу GitHub Actions, ключ из `sessionKey`.
10. MCP Apps для показа и загрузки; OAuth 2.1 authorization server в Molo.
11. Требование 9 — только дешёвые части; подмена лаунчера отклонена.

Источники: [MCP Apps SEP-1865](https://modelcontextprotocol.io/seps/1865-mcp-apps-interactive-user-interfaces-for-mcp), [блог MCP о запуске MCP Apps](https://blog.modelcontextprotocol.io/posts/2026-01-26-mcp-apps/), [makiuchi-d/gozxing](https://github.com/makiuchi-d/gozxing), [ericlevine/zxinggo](https://pkg.go.dev/github.com/ericlevine/zxinggo), [fastschema/qjs](https://github.com/fastschema/qjs). Локально: holtdroid `contract/camera.go`, `contract/scripts.go`, `contract/types.go` (`UINode`), `agentproxy/agentproxy.go`.
