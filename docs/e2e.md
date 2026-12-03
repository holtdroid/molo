# Molo end to end в Lima

`scripts/e2e-lima.sh` поднимает настоящий Molo (`deploy/compose.yaml`: `molo server` + `molo provider` на Docker) в Lima-VM на Mac и гоняет по нему smoke-тест: владелец, устройство, запуск, агент, остановка, повторный запуск. Это проверка всей цепочки на настоящем redroid, а не на `provider/fake`; `make check` её не запускает.

## Что нужно

- Lima 2+ (`brew install lima`), Go и Bun через `mise`, `openssl`.
- VM по шаблону holtdroid `deploy/docker/lima-holtdroid.yaml` (Ubuntu, rootful Docker, `binder_linux`, binderfs). Имя по умолчанию — `molo`; уже существующая VM переиспользуется, остановленная запускается, отсутствующая создаётся из `../holtdroid/deploy/docker/lima-holtdroid.yaml` (или из шаблона на `main` holtdroid на GitHub).
- Репозиторий виден в VM по тому же пути (Lima по умолчанию монтирует `~` только для чтения); если нет — скрипт копирует его в VM.
- Образ `ghcr.io/holtdroid/holtdroid-session:<полный sha>` для коммита holtdroid из `go.mod` уже собран (release workflow holtdroid тегирует образы полным sha коммита в `main`). Android — `ghcr.io/holtdroid/holtdroid-redroid:15` (по умолчанию `provider/docker`; другой — `MOLO_E2E_REDROID_IMAGE`, только для предзагрузки).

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
| `MOLO_E2E_SKIP_AGENT` | — | Не проверять агента через прокси (пока прокси нет) |

## Что делает `up`

1. `go mod download -json github.com/holtdroid/holtdroid` → полный sha коммита (из `.info` модуля, запасной путь — `provider.SessionImage`) и каталог модуля; sha сверяется с псевдоверсией в `go.mod`.
2. В `.e2e/` (в `.gitignore`): `session_key` (`openssl rand -hex 32`) и `apk/helloworld.apk` из `apk/testdata` holtdroid.
3. В VM: `docker build -f images/Dockerfile -t molo:e2e .` под архитектуру VM, `docker pull` образов сессии и redroid.
4. `docker compose -p molo-e2e -f deploy/compose.yaml -f deploy/compose.e2e.yaml up -d`. Оверлей:
   - `server` и `provider` на `molo:e2e`, `MOLO_INTEGRATIONS=off` (никаких запросов к Hub);
   - `MOLO_PROVIDER__DOCKER__IMAGE` — образ сессии коммита из `go.mod`, своя сеть `molo-e2e-devices` и имя хоста `molo-e2e` (слоты `molo-e2e-N`), чтобы стенд не пересекался с другим Molo или holtdroid в той же VM;
   - сервис `apk`: пока устройства — сессии ([server.md](server.md), «Устройства»), каждому нужен APK. Тестовый APK holtdroid не подписан и без `classes.dex`, поэтому контейнер добавляет пустой валидный DEX, делает `zipalign`, подписывает одноразовым ключом (`apksigner`) и раздаёт по `http://apk:8000/helloworld.apk` в сети устройств. С ресурсом Device и device mode агента этот сервис уходит.
5. Ждёт `GET /api/v1/server` до 2 минут и печатает ссылку `/setup#token=…` из логов сервера.

## Smoke-тест (`internal/e2e`, тег `e2e`)

1. `GET /api/v1/server`, `GET /api/v1/auth`; если нужен setup — `POST /api/v1/auth/setup` с токеном из `MOLO_E2E_SETUP_TOKEN` (скрипт достаёт его из логов), иначе `POST /api/v1/auth/login`.
2. `POST /api/v1/devices` `{mode: on-demand}` → `stopped`; `POST …/wake`, ждёт `running`.
3. `GET /d/{id}/agent/v1/status` с `Accept: text/event-stream` — первое событие `watchStatus` агента должно быть JSON. Это маршрут прокси к агенту (`internal/proxy`), его ещё нет: сейчас сервер отвечает `index.html` панели, и тест помечается упавшим, но идёт дальше. До появления прокси — `MOLO_E2E_SKIP_AGENT=1`.
4. `POST …/sleep`, ждёт `stopped`; `POST …/wake`, ждёт `running`; то же `id`, имя и `createdAt`, устройство одно в списке.
5. В конце — `DELETE /api/v1/devices/{id}`.

Данные Android между sleep и wake пока не сохраняются (сессия удаляется); когда появится Device, тест стоит дополнить меткой в `/data`, пережившей перезапуск.

## Последний прогон (2026-12-03)

Lima `molo` (vz, aarch64, 6 CPU, 12 GiB, Ubuntu с ядром 7.0), Docker 29.10, holtdroid `5219bdee8957`.

`scripts/e2e-lima.sh all`: образ собран, стенд поднят, setup пройден; устройство `running` через 11 с, `stopped`, снова `running` через 11 с, то же устройство. Шаг агента — `got text/html … no agent proxy on this server` (ожидаемо до `internal/proxy`); с `MOLO_E2E_SKIP_AGENT=1` тест `PASS` за 23 с.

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
memory          OK      11.6 GB total, 10.6 GB available; 2.0 GB recommended for 1 devices (1 GB each + 1 GB)
disk            OK      83.7 GB free on /var/lib/docker; 6.0 GB recommended for images and 1 devices
docker          OK      API 1.57
ports           OK      80 free, 443 free
dns             OK      ghcr.io resolves

0 failed, 0 warnings
```
