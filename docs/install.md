# Установка Molo на VPS

Как поднять Molo на чистом сервере с Ubuntu или Debian через `docker compose`. Что делают compose-файлы и установщик и какие ключи у конфигурации — [server.md](server.md), раздел «Деплой».

## Quickstart на чистом VPS

### 1. Сервер

- Подойдёт VPS на KVM (Hetzner Cloud CX/CPX/CAX, DigitalOcean, OVH и т. п.), x86_64 или arm64. LXC и OpenVZ не подходят: в контейнере нет binder. Проверку делает `molo doctor` (ниже).
- Ubuntu 24.04 LTS или Debian 12/13.
- Память: 1 ГБ на каждое одновременно работающее устройство плюс 1 ГБ. Диск: 4 ГБ на образы и по 2 ГБ на устройство. На слабом сервере включите zram: тогда устройства уходят в swap и держат больше открытых приложений, см. [low-memory.md](low-memory.md).
- Hetzner: Cloud Console → Add Server → образ Ubuntu 24.04, тип по памяти, свой SSH-ключ. У любого другого провайдера — то же самое: свежая система и вход по SSH-ключу.

### 2. DNS

Создайте у регистратора A-запись (и AAAA, если у сервера есть IPv6) на адрес сервера, например `molo.example.com → 203.0.113.10`. Проверка с любой машины:

```sh
dig +short molo.example.com
```

Сертификат Let's Encrypt выдаётся только когда домен уже указывает на сервер.

### 3. Файрвол

Снаружи нужны порты 22 (SSH), 80 (выпуск сертификата и редирект) и 443 (панель). В Hetzner — Firewalls → входящие TCP 22, 80, 443, применить к серверу. Если включён `ufw`:

```sh
sudo ufw allow 22/tcp && sudo ufw allow 80/tcp && sudo ufw allow 443/tcp
```

Порты, опубликованные Docker, обходят правила `ufw`, поэтому закрывать лишнее лучше на файрволе провайдера.

### 4. Docker

Ubuntu:

```sh
sudo apt update && sudo apt install -y docker.io docker-compose-v2 docker-buildx git
```

Debian: Docker из официального репозитория Docker по инструкции docs.docker.com/engine/install/debian (пакеты `docker-ce` и `docker-compose-plugin`), плюс `sudo apt install -y git`.

Установщик Molo сам Docker не ставит и ничего не скачивает через `curl | sh`.

### 5. Molo

```sh
git clone https://github.com/holtdroid/molo.git
cd molo
```

Пока репозиторий и пакет образа приватные, сначала войдите в реестр токеном GitHub с правом `read:packages`:

```sh
echo "$GITHUB_TOKEN" | sudo docker login ghcr.io -u <ваш логин GitHub> --password-stdin
```

`latest` появляется с первым тегом `vX.Y.Z`; до него добавляйте к установщику `--image ghcr.io/holtdroid/molo:main` (сборка последнего коммита в `main`).

Запуск со встроенным HTTPS:

```sh
sudo scripts/install.sh --domain molo.example.com --email you@example.com
```

Установщик:

1. проверяет Docker и compose-плагин;
2. пишет `deploy/.env` (все переменные с пояснениями — `deploy/.env.example`) и генерирует `deploy/session_key`;
3. скачивает образ `ghcr.io/holtdroid/molo:latest` и запускает из него `molo doctor` на хосте. Если есть FAIL, установка останавливается, а под каждой проблемой строка `fix:`. На Ubuntu чаще всего не хватает модуля binder: `sudo apt install linux-modules-extra-$(uname -r)` и перезапуск установщика. Бывает и так, что модуль установлен, но не загружен (так на чистой Ubuntu 24.04): тогда `sudo modprobe binder_linux` и `echo binder_linux | sudo tee /etc/modules-load.d/molo.conf`, `doctor` подсказывает это сам. Тарифы «2 GB» проходят: ядро видит около 1.9 GiB, и порог `doctor` — 1.75 GiB;
4. `docker compose up -d`, ждёт, пока сервер станет healthy;
5. печатает ссылку `https://molo.example.com/setup#token=…`.

Откройте ссылку в течение 24 часов и создайте passkey или пароль. Сертификат выпускается при первом заходе на `https://molo.example.com`; первый запрос может занять несколько секунд.

Установщик можно запускать повторно: `session_key` не перезаписывается, в `.env` меняются только значения из переданных флагов. Ссылку на вход для существующего владельца печатает `cd deploy && sudo docker compose exec server molo owner recover`.

## Другие варианты

### За своим обратным прокси

Если на сервере уже есть Caddy, nginx или Traefik с сертификатами, встроенный HTTPS не нужен:

```sh
sudo scripts/install.sh --public-url https://molo.example.com --bind 127.0.0.1 --port 8080 --trusted-proxies 172.16.0.0/12
```

`--trusted-proxies` — адреса, с которых сервер верит `X-Forwarded-For` (для прокси на хосте это шлюз сети Docker; `172.16.0.0/12` покрывает сети Docker по умолчанию). Без этого лимит попыток входа общий на всех, кто приходит через прокси. Прокси должен добавлять `X-Forwarded-For` и пропускать WebSocket. Пример для Caddy:

```
molo.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

### Без домена

`--public-url http://203.0.113.10` поднимает панель на голом HTTP. Это подходит только для проверки: браузеры дают passkeys только на https или `localhost`, так что останется вход паролем, а пароль и cookie идут открытым текстом.

## Обновление

```sh
cd molo && git pull
cd deploy && sudo docker compose pull && sudo docker compose up -d
```

`latest` — последний релиз. Чтобы обновляться осознанно, закрепите версию в `deploy/.env`: `MOLO_IMAGE=ghcr.io/holtdroid/molo:0.1.0` (или `:<sha коммита>`), потом `pull` и `up -d`. Откат — прежнее значение и снова `up -d`. Устройства переживают перезапуск: always-on снова запускаются сами.

## Резервная копия

Что хранить:

- `deploy/session_key` — **обязательно**. Из него выводятся ключ cookie и ключ шифрования фразы Molo ID; без него сохранённая фраза не расшифровывается.
- `deploy/.env`.
- Том `molo_server-data` — `molo.db` (владелец, passkeys, Molo ID, токены MCP) и сертификаты autocert.
- Том `molo_provider-data` — `provider.json`, список устройств провайдера.
- Тома устройств `holtdroid-device-<id>` — их `/data`. Они большие; копируйте, когда устройство спит.

Пример копии томов сервера и провайдера (сервер на минуту останавливается):

```sh
cd molo/deploy
sudo docker compose stop server provider
for v in molo_server-data molo_provider-data; do
  sudo docker run --rm -v "$v":/data:ro -v "$PWD":/backup docker.io/library/alpine:3 tar czf "/backup/$v.tgz" -C /data .
done
sudo docker compose start provider server
```

Унесите архивы, `session_key` и `.env` с сервера. Восстановление — те же тома, распакованные обратно, и те же `session_key` и `.env`.

## Если что-то не так

- `sudo docker compose logs -f server provider` в `deploy/`.
- Сертификат не выпускается: домен ещё не указывает на сервер, закрыт порт 80 или 443, или исчерпан лимит Let's Encrypt. Для опытов задайте `MOLO_TLS__AUTOCERT__DIRECTORY_URL` на staging-каталог Let's Encrypt (сертификат будет недоверенным, но лимиты мягче), потом очистите переменную.
- Хост не тянет устройства: запустите установщик ещё раз и прочитайте строки `fix:` от `molo doctor`.
