# Molo end to end в Lima

`scripts/e2e-lima.sh` поднимает настоящий Molo (`deploy/compose.yaml`: `molo server` + `molo provider` на Docker) в Lima-VM на Mac и гоняет по нему smoke-тест: владелец, устройство на контракте Device, wake/sleep, прокси к агенту (SSE, WebSocket экрана, allowlist), сохранность `/data` между sleep и wake, снапшот и restore `/data`, reconcile always-on устройства после рестарта сервера, MCP (`molo_do`, `molo_look`, активность, WebView через DevTools агента), установка и запуск приложений через ADB-туннель агента, сон без дела. Это проверка всей цепочки на настоящем redroid, а не на `provider/fake`; `make check` её не запускает.

## Что нужно

- Lima 2+ (`brew install lima`), Go и Bun через `mise`, `openssl`.
- VM по шаблону holtdroid `deploy/docker/lima-holtdroid.yaml` (Ubuntu, rootful Docker, `binder_linux`, binderfs). Имя по умолчанию — `molo`; уже существующая VM переиспользуется, остановленная запускается, отсутствующая создаётся из `../holtdroid/deploy/docker/lima-holtdroid.yaml` (или из шаблона на `main` holtdroid на GitHub).
- Репозиторий виден в VM по тому же пути (Lima по умолчанию монтирует `~` только для чтения); если нет — скрипт копирует его в VM.
- Образ `ghcr.io/holtdroid/holtdroid-session:<полный sha>` для коммита holtdroid из `go.mod` (`provider.SessionImage`) уже собран; `up` проверяет это `docker manifest inspect` в VM (release workflow holtdroid тегирует образы полным sha коммита в `main`). Android — `ghcr.io/holtdroid/holtdroid-redroid:15` (по умолчанию `provider/docker`; другой — `MOLO_E2E_REDROID_IMAGE`, только для предзагрузки).

## Команды

```sh
scripts/e2e-lima.sh          # up + smoke
scripts/e2e-lima.sh up       # собрать molo:e2e в VM, docker compose up -d, дождаться /api/v1/server, напечатать setup-ссылку
scripts/e2e-lima.sh smoke    # go test -tags e2e ./internal/e2e/ против http://127.0.0.1:$MOLO_E2E_PORT
scripts/e2e-lima.sh doctor   # собрать molo под Linux и запустить `sudo molo doctor` в VM
scripts/e2e-lima.sh logs     # docker compose logs (TAIL=200)
scripts/e2e-lima.sh down     # удалить контейнеры устройств этого стенда, compose down -v
```

| Переменная | По умолчанию | Что это |
|---|---|---|
| `MOLO_LIMA_VM` | `molo` | Имя Lima-VM |
| `MOLO_E2E_PORT` | `18080` | Порт панели в VM; Lima пробрасывает его на `127.0.0.1` хоста |
| `MOLO_SLOTS` | `1` | Слоты `provider/docker` |
| `HOLTDROID_DIR` | `../holtdroid` | Откуда брать шаблон Lima |
| `MOLO_E2E_PASSWORD` | `molo-e2e-password` | Пароль владельца: им завершается setup, а при повторных прогонах выполняется вход |
| `MOLO_E2E_TIMEOUT` | `5m` | Сколько ждать `running` и `stopped` |
| `MOLO_E2E_DOCKER` | `limactl shell --workdir / $MOLO_LIMA_VM docker` | Команда docker хоста устройств: метка в `/data` (`docker exec` в контейнер Android) и рестарт сервера. Пусто при ручном `go test` — эти шаги пропускаются |
| `MOLO_E2E_SERVER_CONTAINER` | `molo-e2e-server-1` | Контейнер сервера, который тест перезапускает |

## Что делает `up`

1. Берёт образ сессии из `provider.SessionImage` и сверяет его sha с псевдоверсией holtdroid в `go.mod`.
2. В `.e2e/` (в `.gitignore`): `session_key` (`openssl rand -hex 32`).
3. В VM: `docker build -f images/Dockerfile -t molo:e2e .` под архитектуру VM, `docker build -f images/agent.Dockerfile -t molo-agent:e2e .`, `docker manifest inspect` образа сессии, `docker pull` образов сессии и redroid.
4. `docker compose -p molo-e2e -f deploy/compose.yaml -f deploy/compose.e2e.yaml up -d`. Оверлей:
   - `server` и `provider` на `molo:e2e`, `MOLO_INTEGRATIONS=off` (никаких запросов к Hub);
   - `MOLO_PROVIDER__DOCKER__IMAGE` — образ сессии коммита из `go.mod`, своя сеть `molo-e2e-devices` и имя хоста `molo-e2e` (слоты `molo-e2e-N`), чтобы стенд не пересекался с другим Molo или holtdroid в той же VM.
   - встроенный агент: `MOLO_AGENT__FAKE=true` у сервера, у провайдера `MOLO_PROVIDER__AGENT__IMAGE=molo-agent:e2e` с бэкендом `fake`, контейнер `molo-e2e-agent`, сеть `molo-e2e-agent` (`internal`) и том `molo-e2e-agent-home`.
   APK не нужен: устройства — ресурс Device, агент работает в device mode.
5. Ждёт `GET /api/v1/server` до 2 минут и печатает ссылку `/setup#token=…` из логов сервера.

`down` удаляет контейнеры устройств со слотами `molo-e2e-*`, их тома `holtdroid-device-{id}` и тома снапшотов (`holtdroid.snapshot-of={id}`), контейнер и том агента, затем `compose down -v`.

## Smoke-тест (`internal/e2e`, тег `e2e`)

Тест идёт с Mac на проброшенный порт; к Docker в VM — через `MOLO_E2E_DOCKER`. Хватает одного слота: устройства запускаются по очереди.

1. `GET /api/v1/server`, `GET /api/v1/auth`; если нужен setup — `POST /api/v1/auth/setup` с токеном из `MOLO_E2E_SETUP_TOKEN` (скрипт достаёт его из логов), иначе `POST /api/v1/auth/login`.
2. `POST /api/v1/devices` `{mode: on-demand}` → `stopped`, `agentPath` `/d/{id}/agent`; `POST …/wake` отвечает `starting`, опрос раз в секунду до `running`.
3. Прокси к агенту: `GET /d/{id}/agent/v1/status` с `Accept: text/event-stream` — первое событие JSON; WebSocket `/d/{id}/agent/display/scrcpy` — первое сообщение бинарное (начало потока scrcpy); `POST`/`GET /v1/adb/run` и `GET /v1/devtools/targets` — 403.
4. Метка: `docker exec` в контейнер Android устройства (`holtdroid.device={id}`, `holtdroid.role=android`) пишет случайное значение в `/data/local/tmp/molo-e2e-marker`.
5. `POST …/sleep` → `stopped`; `wake` → `starting` → `running`; то же `id`, имя и `createdAt`, устройство одно в списке; метка на месте.
6. Снапшот (только с `MOLO_E2E_DOCKER`): `POST …/snapshots` работающего устройства — 409; `sleep` → `stopped`; `POST …/snapshots {label: e2e}` → снапшот; `wake` → `running`, в `/data/local/tmp/molo-e2e-after-snapshot` пишется файл; `sleep`; повторный вход (restore требует недавнего входа); `POST …/snapshots/{s}/restore`; `wake` → `running`: метка из шага 4 на месте, файла после снапшота нет; `DELETE …/snapshots/{s}`.
7. `DELETE` → дальше `GET` даёт 404.
8. `POST /api/v1/devices` `{mode: always-on}` → `starting` → `running`; `sleep` → `stopped`; `docker restart molo-e2e-server-1`; сервер поднимается, а устройство остаётся `stopped` с `asleep: true` (намерение владельца). `wake` → `running`; `docker kill` контейнера Android устройства; периодический reconcile снова приводит его в `running`.
9. `t.Cleanup` удаляет оставшиеся устройства (404 — не ошибка).

## Приложения и сон без дела (`TestAppsAndIdle`)

APK — `internal/e2e/testdata/moloe2e.apk` (`com.example.moloe2e`, «Molo e2e», versionCode 1): без кода, launcher activity — `android.app.Activity` фреймворка, плюс несжатый `assets/pad.bin` из нулей на 1 MiB, чтобы установка шла несколькими пакетами `WRTE` и несколькими сообщениями WebSocket; подпись v1 одноразовым ключом, targetSdk 29. Как собран — `testdata/NOTICE`.

1. On-demand устройство: `wake` → `running`.
2. `GET …/apps` без пакета; `POST /api/v1/devices/{id}/apps` с телом APK дважды подряд — оба раза 201 с `{package, label, versionCode}` (переустановка той же сборки поверх работает); `GET …/apps` — пакет с `versionCode: 1`; `launch`, `stop`, `launch` — 204; через `MOLO_E2E_DOCKER` `dumpsys activity activities` показывает activity пакета в `topResumedActivity`; `DELETE …/apps/{package}` — 204, пакета больше нет в списке, повторный `DELETE` — 422.
3. `PATCH {idleTimeout: 60}` → `idleTimeout: 60`, `PATCH {idleTimeout: 30}` → 422. Открытый SSE `GET /d/{id}/agent/v1/status` держит устройство 100 с (таймаут + цикл reconcile с запасом): каждые 5 с оно `running`, а поток не обрывается. После закрытия потока устройство должно стать `stopped` не раньше чем через 55 с и не позже чем через 150 с, без `asleep`; в SSE активности есть событие `idle-sleep`.
4. `POST …/apps` на устройстве, уснувшем без дела, будит его и ставит сборку (201), пакет в списке; затем удаляется.

Шаг со снапшотом (п. 6 smoke-теста) добавлен позже и в прогоне 2026-12-04 не участвовал.


## Встроенный агент (`TestBuiltinAgent`)

1. `PUT /api/v1/agent` с `enabled: true` и бэкендом `fake` (или `MOLO_E2E_AGENT_BACKEND`); `mode` должен быть `provider`. Опрос `GET /api/v1/agent`, пока `molo-agentd` не ответит и бэкенд не будет установлен.
2. `POST /api/v1/agent/tasks {prompt}` — режим `answer`, статус `ok`, в ответе текст промпта.
3. Новое on-demand устройство, `POST /api/v1/agent/tasks {prompt, device}` — режим `act`: агент из своего контейнера ходит в `http://server:3128/mcp` с токеном `builtin`, `molo_look devices` возвращает это устройство; в событиях есть `tool_call` и `tool_result`; после задачи её токена нет в `GET /api/v1/mcp/tokens`.
4. Поиск по истории: по тексту промпта и по имени инструмента.
5. С `MOLO_E2E_DOCKER`: `docker inspect molo-e2e-agent` — read-only rootfs, `CapDrop [ALL]`, `no-new-privileges`, лимит процессов, пользователь `10001:10001`, единственная сеть `molo-e2e-agent`, нет docker.sock; `curl https://example.com` из контейнера напрямую не проходит, через `server:3128` без пароля — 407; `docker stats` печатает память.
6. `t.Cleanup` выключает агента; контейнера больше нет.

Настоящий бэкенд: `MOLO_E2E_AGENT_BACKEND=claude` после того, как владелец сам установил CLI и вошёл в панели — тест добавляет один вопрос «pong». Прогон 2026-12-04 на Claude Code с подпиской и цифры — [agent-runtime.md](agent-runtime.md) §12.

## WebView (`testMCPWeb`, часть `TestMCP`, только с `MOLO_E2E_DOCKER`)

1. `docker exec` в контейнер Android: `am start -n org.chromium.webview_shell/.WebViewBrowserActivity -d 'data:text/html,…'` — страница «Molo e2e» с полем, кнопкой и `fetch` на `http://127.0.0.1:9/molo-e2e-tick` раз в 0,5 с. WebView Shell лежит в образе redroid, но пользователю не устанавливается, поэтому тест сначала делает `pm install-existing --user 0 org.chromium.webview_shell`; он открывает сокет `webview_devtools_remote_<pid>` без Frida.
2. `molo_look web op=targets` (до 20 с) — цель с заголовком «Molo e2e» и приложением `org.chromium.webview_shell` в `<untrusted source="web">`.
3. `molo_do`: `fill css=#q Molo`, `click Go`, `wait {text: "Hello Molo"}`; `observe: diff` в `<untrusted source="web">` содержит «Hello Molo».
4. `molo_look web op=dom` — `[wN]` и «Hello Molo»; `op=network find=molo-e2e` (до 20 с) — запросы страницы (`net::ERR_UNSAFE_PORT`).
5. Шаг `eval` у токена `assistant` (без `web.eval`) и `molo_look web` у `viewer` (без `web`) отклоняются; `back`, `home`.

Консоль не проверяется: агент holtdroid держит её только во время записи сессии ([mcp.md](mcp.md) раздел 4).

Прогон 2026-12-04, ветка WebView (holtdroid `06683283`): `scripts/e2e-lima.sh all`, затем `smoke` — все три теста `PASS` (`go test` 357,5 с, `TestMCP` 73,3 с); `fill` + `click` + `wait` с diff — 13,1 с.

## Последний прогон (2026-12-04)

Lima `molo` (vz, aarch64, 6 CPU, 12 GiB, Ubuntu с ядром 7.0), Docker 29.10, holtdroid `81dc13850a07`, `MOLO_SLOTS=1`.

`scripts/e2e-lima.sh all` — `go test` 297,7 с, все три теста `PASS`.

`TestAppsAndIdle` — `PASS` за 196,2 с:

| Шаг | Время |
|---|---|
| on-demand: wake → `running` | 8,1 с |
| установка APK на 1 MiB, дважды подряд | 201 за 70 и 60 мс |
| список, `launch` (activity в `topResumedActivity`), `stop`, `launch`, удаление, повторное удаление 422 | 0,8 с на всё |
| открытый SSE `/v1/status` при `idleTimeout: 60` | устройство `running` все 100 с |
| сон без дела после закрытия потока | `stopped` через 79 с, `asleep: false`, событие `idle-sleep` |
| установка на уснувшее устройство (пробуждение + установка) | 201 за 7,2 с |

`TestMCP` — `PASS` за 37,6 с:

| Шаг | Время |
|---|---|
| первый `molo_do` на спящем устройстве (пробуждение, `home`, `launch` Settings, поиск, ввод `wifi`, `wait_for` Wi-Fi) | 23,5 с, с первой попытки |
| `Clear query` + `wait_for gone`, diff со строками `- …` | 6,2 с |
| `molo_look screen` | JPEG 576×1024 (21,9 КБ) при экране 1080×1920; с экраном `molo` (360×640) — без уменьшения, 360×640 |
| SSE активности | 31 событие |

`TestSmoke` — `PASS` за 63,8 с:

| Шаг | Время |
|---|---|
| on-demand: wake → `running` | 7,1 с |
| агент: SSE `/v1/status` (`{"state":"ready",…}`), первое сообщение scrcpy (76 байт), три 403 | 0,27 с |
| sleep → wake → `running`, метка в `/data` цела | 7,1 с |
| always-on: создание → `running` | 8,1 с |
| рестарт сервера: `/api/v1/server` отвечает | 0,5 с после `docker restart` |
| always-on, усыплённое владельцем, после рестарта сервера | остаётся `stopped`, `asleep: true` |
| reconcile после `docker kill` контейнера Android | снова `running` через 25,5 с |

Диалога «HoltdroidWifi has no internet access» в этом прогоне не было: с holtdroid `81dc1385` (решение #232) агент разрешает трафик внутреннего роутера в `oem_fwd` на ядрах с legacy iptables. В прогоне 2026-12-03 (holtdroid `2beeaba2cc67`) netd ставил `tetherctrl_FORWARD -j DROP`, и тест закрывал этот диалог и повторял `molo_do`.

Прогон 2026-12-03: `scripts/e2e-lima.sh doctor` (`sudo molo doctor --slots 1`):

```
CHECK           STATUS  DETAIL
arch            OK      arm64: devices use 64-bit-only Android images, AArch32 isn't needed
virtualization  OK      apple
kernel          OK      7.0.0-38-generic
binder          OK      binderfs mounts
loop            OK      /dev/loop-control
userfaultfd     OK      vm.unprivileged_userfaultfd=0
cgroup          OK      v2
btrfs           OK      module available
steal           OK      0.0% CPU stolen by the hypervisor since boot
memory          OK      11.6 GB total, 10.7 GB available; 2.0 GB recommended for 1 devices (1 GB each + 1 GB)
disk            OK      81.9 GB free on /var/lib/docker; 6.0 GB recommended for images and 1 devices
docker          OK      API 1.57
ports           OK      80 free, 443 free
dns             OK      ghcr.io resolves

0 failed, 0 warnings
```
