# Molo end to end в Lima

`scripts/e2e-lima.sh` поднимает настоящий Molo (`deploy/compose.yaml`: `molo server` + `molo provider` на Docker) в Lima-VM на Mac и гоняет по нему smoke-тест: владелец, устройство на контракте Device, wake/sleep, прокси к агенту (SSE, WebSocket экрана, allowlist), сохранность `/data` между sleep и wake, снапшот и restore `/data`, reconcile always-on устройства после рестарта сервера. Это проверка всей цепочки на настоящем redroid, а не на `provider/fake`; `make check` её не запускает.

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
3. В VM: `docker build -f images/Dockerfile -t molo:e2e .` под архитектуру VM, `docker manifest inspect` образа сессии, `docker pull` образов сессии и redroid.
4. `docker compose -p molo-e2e -f deploy/compose.yaml -f deploy/compose.e2e.yaml up -d`. Оверлей:
   - `server` и `provider` на `molo:e2e`, `MOLO_INTEGRATIONS=off` (никаких запросов к Hub);
   - `MOLO_PROVIDER__DOCKER__IMAGE` — образ сессии коммита из `go.mod`, своя сеть `molo-e2e-devices` и имя хоста `molo-e2e` (слоты `molo-e2e-N`), чтобы стенд не пересекался с другим Molo или holtdroid в той же VM.
   APK не нужен: устройства — ресурс Device, агент работает в device mode.
5. Ждёт `GET /api/v1/server` до 2 минут и печатает ссылку `/setup#token=…` из логов сервера.

`down` удаляет контейнеры устройств со слотами `molo-e2e-*`, их тома `holtdroid-device-{id}` и тома снапшотов (`holtdroid.snapshot-of={id}`), затем `compose down -v`.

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

## Последний прогон (2026-12-03)

Lima `molo` (vz, aarch64, 6 CPU, 12 GiB, Ubuntu с ядром 7.0), Docker 29.10, holtdroid `2beeaba2cc67`, `MOLO_SLOTS=1`, molo с reconcile по намерению, TLS-обвязкой и доработанной панелью.

Шаг со снапшотом (п. 6 smoke-теста) добавлен позже и в этом прогоне не участвовал.

`scripts/e2e-lima.sh all` — 3 мин 46 с вместе со сборкой образа и pull образов сессии и redroid в пустую VM; `go test` — 126 с.

`TestSmoke` — `PASS` за 60,3 с:

| Шаг | Время |
|---|---|
| on-demand: wake → `running` | 7,1 с |
| агент: SSE `/v1/status` (`{"state":"ready",…}`), первое сообщение scrcpy (76 байт), три 403 | 0,15 с |
| sleep → wake → `running`, метка в `/data` цела | 7,1 с |
| always-on: создание → `running` | 7,1 с |
| рестарт сервера: `/api/v1/server` отвечает | 0,5 с после `docker restart` |
| always-on, усыплённое владельцем, после рестарта сервера | остаётся `stopped`, `asleep: true` |
| reconcile после `docker kill` контейнера Android | снова `running` через 23,6 с |

`TestMCP` — `PASS` за 65,6 с:

| Шаг | Время |
|---|---|
| первый `molo_do` на спящем устройстве (пробуждение, `home`, `launch` Settings, поиск, ввод `wifi`, `wait_for` Wi-Fi) | 51,6 с, из них 37,9 с — первая попытка, упавшая на шаге 8 за диалогом «нет интернета» (см. ниже), затем закрытие диалога и повтор |
| `Clear query` + `wait_for gone`, diff со строками `- …` | 6,3 с |
| `molo_look screen` | JPEG 576×1024 (21,6 КБ) при экране 1080×1920 |
| SSE активности | 55 событий |

В этом прогоне у устройств не было интернета: на ядрах с legacy iptables (Ubuntu, Debian) netd Android ставил `tetherctrl_FORWARD -j DROP` и резал трафик внутреннего роутера, поэтому Android показывал диалог «HoltdroidWifi has no internet access», а тест закрывал его и повторял вызов. С holtdroid `81dc1385` (решение #232) агент разрешает этот трафик в `oem_fwd`.

`scripts/e2e-lima.sh doctor` (`sudo molo doctor --slots 1`):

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
