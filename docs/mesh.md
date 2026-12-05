# Molo mesh: главный узел, подчинённые узлы и клиенты

Статус: план, 2026-12-04; M0 (спайк `molo-link` и `internal/link`) сделан 2026-12-04, см. §10. Закрывает требование мейнтейнера 5 от 2026-12-04 и заменяет пункт «relay-туннель для NAT» из [plan.md](plan.md) §5.5 и прежней P8. Фаза — P8 «Mesh» в plan.md §10. Остальные требования того же дня — [agent-platform.md](agent-platform.md).

## 0. Решения

| # | Вопрос | Решение |
|---|---|---|
| a | Транспорт | **iroh 1.x** (Rust, MIT OR Apache-2.0): QUIC + TLS 1.3 на raw public keys, hole punching, relay при неудаче. Адрес узла — его Ed25519-ключ |
| b | Как в Go | Sidecar **`molo-link`** (Rust) в образе molo, общение по unix-сокету; cgo нет, сборка molo остаётся pure-Go. Мобильные — свой узкий uniffi-крейт `molo-link-ffi` из того же кода. Позже — переход Go-стороны на чистый Go (`go-iroh`) без смены протокола, см. §11 |
| c | Роли | Один образ, три роли: **main** (`molo server`, как сейчас), **sub** (`molo node` + `molo provider`, без БД и панели), **client** (нативные приложения) |
| d | Контракты holtdroid | Не меняются: `contract.NewProviderClient`/`NewAgentClient` принимают `*http.Client`, у `agentproxy.Proxy` есть `Transport` [V]. Достаточно `http.RoundTripper`, который открывает поток через link |
| e | Режимы подключения | **(a) через наш сервис** — hosted relay мейнтейнера, только при `MOLO_INTEGRATIONS` on; **(b) прямой** — открытый порт плюс адрес и join-строка, без третьих сторон; если UDP закрыт — relay, встроенный в main за `/relay` на :443 |
| f | Идентичность | Отдельный случайный link-ключ у каждого узла и клиента. **Molo ID для link не используется** (как и для molo-relay). Кластер определяется ключом main |
| g | Вступление | Одноразовая join-строка `molo-join:` (секрет 128 бит, TTL ≤ 24 ч) и HMAC поверх уже установленного QUIC; для короткого кода, набираемого руками, — PAKE (CPace) |
| h | Доверие | Main подписывает roster с эпохами: добавление, отзыв, ротация. Sub принимает только преемника, подписанного ключом main |
| i | «Один узел — все устройства» | Источник истины — main. Клиент, подключённый к sub, проксируется sub → main. Позже — stream grants: прямой поток клиента к sub по гранту main |
| j | rowboat (peleda) | Код не копируем: rowboat под PolyForm Noncommercial, molo — Apache-2.0. Переносим решения из `baton-link-iroh`; перелицензирование этого крейта мейнтейнером сэкономит ≈ 0.5 ew |
| k | Браузер | Браузер не говорит на iroh: web-панели и passkeys по-прежнему нужен HTTPS-домен main. Mesh — для связи узел–узел и узел–приложение |

## 1. Почему iroh

| Вариант | Итог | Почему |
|---|---|---|
| **iroh (sidecar + uniffi)** | **берём** | Лучший NAT traversal из рассмотренных, свой `iroh-relay` (тот же код, что у n0), нет control plane, Swift/Kotlin через uniffi; 1.0 вышел 2026-06-15 с обещанием стабильности протокола; мейнтейнер уже знает его по rowboat. Цена — второй тулчейн (Rust) и ≈ 10–15 МБ бинаря [U] |
| tailscale `tsnet` + headscale/DERP | против | Нужен control plane, достижимый по HTTPS — режим «main за NAT через наш сервис» ломается; multi-tenant headscale у мейнтейнера видит топологию всех; L3 там, где нужны L7-потоки; мобильным — gomobile и netstack (против решения 5 плана) |
| go-libp2p | против | Пробой заметно хуже [U], Swift нет, поддержка ослабла |
| свой Go-relay (WebSocket + Noise IK, без пробоя) | против | Самый лёгкий (+0.1–0.3 МБ, два мелких модуля), но весь трафик идёт через relay. Мейнтейнеру нужен пробой NAT (решение 2026-12-05). Ресерч 2026-12-05 сравнил шесть семейств |
| `tmc/go-iroh` (чистый Go) | позже | Clean-room порт iroh, MIT, v0.5.1 от 2026-11-26, один автор. Интероп с Rust iroh 1.2–1.5 проверен по рукопожатию (включая PQ), relay, QAD и discovery; пробоя NAT и 1.6 в матрице нет. Цель миграции, §11 |
| quic-go + свой hole punching | против | +6–8 ew своего traversal и relay; NAT-расширение QUIC пока draft |
| wireguard-go + своя координация | против | L3 и всё своё |

Из `baton-link-iroh` берём решения: гибридный PQ-обмен X25519MLKEM768 в режиме `Required`; ALPN-префикс приложения (`molo/<proto>/1`); ни одного публичного relay по умолчанию; plain-http relay только на loopback; relay-план со своими relay и failover 15 с; `direct: false` для сетей без UDP; discovery выключен. Модель baton целиком (leases, кворум, epoch-ключи ресурсов, mailbox) Molo не нужна: main один и он источник истины.

## 2. Роли

- **main** — `molo server`: sqlite, владелец и passkeys, pairing, MCP, web-панель, Web Push, клиенты hub и relay. Плюс реестр узлов (`nodes`), подписанный roster и свой relay за `/relay`.
- **sub** — `molo node` и `molo provider` в одном compose, плюс sidecar. Граница безопасности та же, что на main: код, смотрящий в сеть (`molo node`), не держит `docker.sock`; провайдер — только во внутренней сети. На диске sub: свой ключ, закреплённый ключ main и последний roster; БД, панели и MCP нет. Для main каждый sub — ещё один провайдер `node:<id>`, его устройства появляются в общем списке, `molo_look devices` показывает узел.
- **client** — нативные приложения (позже, возможно, CLI) со своим link-ключом.

## 3. `molo-link`

Sidecar держит iroh endpoint с ключом узла и слушает `/run/molo/link.sock`. Одно unix-соединение = один QUIC bi-stream:

```
DIAL <peer-id> <alpn> [target]\n   → OK\n и splice | ERR <причина>\n
LISTEN <alpn> <socket>\n           → OK\n; входящие потоки — новые unix-соединения на <socket> с заголовком "<peer-id> <target|->\n"
STATUS\n                           → одна строка JSON: свой id, адреса, home relay; по каждому соединению direct|relay|none и RTT
TRUST <id>[,<addr>…] …\n           → allowlist ключей с подсказками адреса; непрошедшие отклоняются до открытия потока, отозванные рвутся
```

Rust живёт в этом репозитории, в каталоге `link/` (Cargo workspace): `molo-link` (sidecar), `molo-link-ffi` (uniffi для molo-apps, по тегу), `molo-link-relay` (iroh-relay с admission). Собирается в том же `images/Dockerfile` для amd64 и arm64 (`cargo-zigbuild` или сборочная стадия в Docker). Go-сторона — `internal/link` (клиент сокета, `RoundTripper`, roster) и `internal/nodes` (реестр, enrollment, страница Nodes).

### ALPN

- `molo/enroll/1` — вступление.
- `molo/ctl/1` — roster, heartbeat, `hostinfo`, события провайдера, ротация ключа.
- `molo/http/1` — сырой поток HTTP/1.1 (SSE, WebSocket экрана и звука, установка APK):
  - **main → sub.** `RoundTripper` на main: `DialContext("node-<id>.link", target)` открывает поток; провайдерский клиент получает `http://node-<id>.link/`. Для `run.agentUrl` устройств sub (адрес в docker-сети sub) транспорт передаёт `target`. `molo node` пускает только на свой провайдер и на agent-адреса, которые провайдер сейчас отдаёт (кэш 2 с, как в BFF) — SSRF в LAN sub закрыт.
  - **client → main.** Приложение говорит с BFF тем же HTTP, что и по HTTPS; авторизация не меняется (P-256 DPoP-JWT из pairing, plan.md §5.5). Link-ключ аутентифицирует только транспорт.
  - **client → sub → main.** Если клиент дотянулся только до sub (та же LAN), sub проксирует поток в main.

## 4. Вступление и доверие

1. Владелец в панели жмёт «Add node» и получает `molo-join:` (base32): `{main-id, подсказки адреса (host:port UDP и/или URL relay), секрет 128 бит, exp ≤ 24 ч}`. Секрет хранится только хешем, одноразовый; активные видны и отзываются в панели.
2. Sub стартует с `MOLO_JOIN=<строка>` (или ссылкой `file:`/`openbao:` через `secrets`), генерирует ключ и дозванивается до main по `molo/enroll/1`.
3. Ключи сторон уже известны из QUIC TLS. Sub шлёт `HMAC(секрет, "molo-enroll-v1" ‖ main-id ‖ sub-id ‖ nonce)`; main проверяет, сжигает секрет, выпускает roster epoch+1 и отдаёт его с конфигом.
4. Короткий код для ручного ввода (6–8 цифр) — PAKE (CPace): одна попытка угадывания на запуск, лимит попыток на код.

Pairing мобильного клиента расширяется: в QR, кроме URL и SPKI-пина, — `main-id` и URL relay. Адрес недоступен — клиент идёт через link.

**Ротация и отзыв.**
- Ключ sub: `rotate{old→new}`, подписанный старым ключом → roster epoch+1, старый ключ в revoked навсегда, sidecar рвёт его соединения.
- Отзыв узла или клиента в панели — новая эпоха, рассылается по `ctl`.
- Ключ main: преемника подписывает текущий ключ main. Потерян ключ main — узлы вступают заново по новым join-строкам (документируется).

## 5. Режимы подключения

- **(a) Через наш сервис** (`MOLO_INTEGRATIONS` on). Hosted `molo-link-relay` мейнтейнера — отдельный сервис и домен рядом с molo-relay, но не в нём: у molo-relay модель угроз «только push-шифротекст». Relay видит endpoint id и объём трафика, содержимое — нет. Admission: квоты на ключ (байты в месяц, одновременные соединения), бан по ключу; одинаковые для всех, без платных уровней (решение 13 плана). Home relay каждого узла main раздаёт по `ctl`; свой DNS-discovery в v1 не нужен.
- **(b) Прямой.** У одной стороны открыт порт; другой передаются `MOLO_MAIN=host:port` и `MOLO_JOIN`. iroh дозванивается по подсказкам адреса без relay и третьих сторон. Если UDP закрыт — **свой relay main**: sidecar слушает loopback, Go-сервер с autocert проксирует `/relay` (upgrade) на него, работает через TCP/443 тем же сертификатом. Направление симметрично: порт может быть открыт у sub.
- `MOLO_INTEGRATIONS=off` выключает hosted relay; режим (b) и свой relay main работают.

## 6. Маршрутизация и stream grants

По умолчанию видео устройства на sub идёт client → main → sub. В фазе M4 main выдаёт клиенту короткоживущий (60 с) грант, подписанный своим ключом, `{device, client-key, caps, exp}`; клиент открывает `molo/http/1` прямо на sub, sub проверяет грант офлайн по закреплённому ключу main. Hairpin через main и relay исчезает, предпочитается LAN.

## 7. Безопасность

- Взлом **sub** не даёт доступа к main: main → sub — запросы самого main; sub → main — только `ctl` (узкая схема) и проксирование клиентских потоков, которые несут собственную авторизацию (DPoP или грант). MCP и owner-API с link-идентичностью sub недоступны.
- Взлом **main** даёт контроль над всеми sub — неизбежно, документируется.
- Allowlist целей на sub, лимиты потоков на peer, фаззинг заголовков `DIAL` и `ctl`.
- Relay видит шифротекст и метаданные (кто, с кем, сколько) — это попадает в privacy policy.
- На мобильных Secure Enclave не умеет Ed25519: link-ключ лежит программно в Keychain/Keystore, зашифрованный аппаратным ключом; аппаратный P-256 остаётся для pairing.

## 8. Фазы

| Фаза | Состав | ew | Когда |
|---|---|---|---|
| **M0. Спайк** | `molo-link` + Go `RoundTripper`; main управляет `provider/fake` на sub через loopback relay; замеры: размер бинаря, задержка и битрейт scrcpy напрямую и через relay, пробой за CGNAT и LTE | 1 | после P1 |
| **M1. Прямой режим** | `molo node`, enrollment (HMAC), roster, `ctl`, удалённый провайдер в реестре, allowlist агентов, страница Nodes, свой relay main за `/relay`, интерфейс `link` и тест интеропа с go-iroh (§11), ALPN `molo/…` → `popcan/…` (§12), e2e main + sub на fake-провайдере, документация | 4.5–5.5 | после P1 |
| **M2. Hosted relay** | `molo-link-relay` (деплой, квоты, метрики, abuse, privacy policy), relay-план с failover, связь с `MOLO_INTEGRATIONS` | 2–2.5 | вместе с P4 (рядом с molo-relay) |
| **M3. Мобильные** | `molo-link-ffi` (uniffi), KMP-ядро: Android, затем iOS; pairing с `main-id`; фон iOS через push-wake molo-relay | 4–5 | внутри P5/P6 |
| **M4. Stream grants** | прямой поток к sub, предпочтение LAN | 1–1.5 | после M1 |
| Ревью безопасности, PAKE для коротких кодов | | 1–1.5 | до релиза M2 |
| **Итого** | серверное ядро M0–M2 ≈ 7.5–9; всё вместе | **14.5–17.5** | |

Web-версии mesh почти не касается: браузер ходит на main по HTTPS, как сейчас. Первая польза — несколько хостов с устройствами в одной панели (M1), вторая — нативные приложения без статического адреса (M3).

## 9. Риски

1. **Видео через hosted relay** — 2–8 Мбит/с на сессию 720p, это деньги мейнтейнера. Direct first, жёсткие квоты, подсказка поднять свой relay или прямой режим.
2. **Браузер не говорит на iroh** — домашнему серверу без домена для панели понадобится отдельный HTTPS-туннель (SNI-passthrough `<id>.molo.example.dev`); вне объёма.
3. **Второй язык в образе и CI** (Rust, две архитектуры).
4. **iroh-ffi отстаёт от iroh** — свой узкий uniffi-крейт вместо общих биндингов.
5. **iOS в фоне** не держит соединения — push-wake и UX «подключение…».
6. **Закрытый UDP** — работает через HTTPS relay медленнее; индикатор direct/relay в UI.
7. **Лицензия rowboat** — не копировать без перелицензирования.

Размеры бинарей и доля успешных пробоев — оценки, подтверждаются в M0.

## 10. M0: что сделано

Спайк в дереве:

- **`link/molo-link`** (Rust, iroh 1.6, edition 2024, toolchain в `mise.toml`). `molo-link --key FILE [--socket PATH] [--bind ADDR]… [--relay URL]…`: ключ — hex в файле с правами 0600, создаётся при первом запуске; сокет по умолчанию `/run/molo/link.sock`, права 0600. Протокол — §3, уточнения:
  - `peer-id` — hex Ed25519-ключа iroh (base32 тоже принимается); ALPN обязан начинаться с `molo/`, иначе `ERR bad alpn` на unix-сокете и отказ в хуках iroh.
  - На QUIC-потоке первой строкой идёт `<target|->\n`: поток виден получателю только после первых байт, и так `target` доходит до `LISTEN`-стороны. `target` — один токен без пробелов (≤ 255 байт).
  - `LISTEN` держит регистрацию, пока открыто его unix-соединение; набор ALPN эндпоинта меняется вместе с ней (`set_alpns`).
  - `TRUST` заменяет allowlist целиком; адреса — `ip:port` или URL relay. При удалении ключа его соединения закрываются (код 403), кэш исходящих соединений сбрасывается.
  - Одно QUIC-соединение на пару (peer, ALPN) переиспользуется для всех `DIAL`.
- **PQ.** Провайдер rustls — aws-lc-rs с единственной группой `X25519MLKEM768`, то есть режим `Required`: классический пир не проходит рукопожатие (тест `classical_key_exchange_is_refused`). Та же группа идёт в TLS к relay: свой `iroh-relay` и Go `crypto/tls` (за `/relay` в M1) её поддерживают. Из-за этого iroh собран без `tls-ring`.
- **Без третьих сторон по умолчанию.** Пресет `Empty`: discovery выключен, relay выключен; `--relay` принимает только `https://` и `http://` на loopback. Portmapper (UPnP/PCP/NAT-PMP) включён.
- **`internal/link`** (Go): `Client{Socket}` с `Dial`, `Listen` (net.Listener, соединения `*link.Conn` с `Peer` и `Target`), `Trust`, `Status` и `Transport(peer)` — `*http.Transport`, у которого хост `*.link` идёт на `LISTEN`-сторону пира, а любой другой `host:port` передаётся как `target`. С `contract.NewProviderClient` проверено тестом; `agentproxy` принимает его через поле `Transport`, но с ним ещё не проверялось.
- **Тесты.** `cargo test`: dial/listen с заголовками, отказ недоверенным в обе стороны, отказ не-`molo/` ALPN, отзыв рвёт поток, отказ классическому обмену ключами, разбор roster и relay URL. Go: клиент против фейкового sidecar на Go (идёт в `make check`) и `TestTwoSidecarsCarryTheProviderContract` — два настоящих sidecar на loopback, main ходит в holtdroid `provider/fake` на sub через `contract.NewProviderClient` и `Transport`, `target` доходит до sub, после отзыва запрос не проходит.
- **Сборка.** `make link` — release-бинарь; `make link-check` — `cargo fmt --check`, clippy `-D warnings`, `cargo test` и Go-тест с настоящими sidecar. В `make check` Rust не входит: холодная сборка iroh и aws-lc — минуты, а проверка Go-стороны там есть через фейковый sidecar. В CI — отдельная задача `link`; задача `check` ставит тулчейны без Rust (`MISE_DISABLE_TOOLS=rust`). `images/Dockerfile` собирает `molo-link` стадией на `$BUILDPLATFORM` через `cargo-zigbuild` под `x86_64/aarch64-unknown-linux-musl` (статический бинарь для distroless static) и кладёт в `/usr/local/bin/molo-link`; кросс-сборка проверена локально, сборка образа — нет.
- **Размер** (release, `opt-level = "z"`, LTO, strip): 6.0 МБ linux/arm64, 7.3 МБ linux/amd64 (musl), 4.7 МБ darwin/arm64 — меньше оценки 10–15 МБ из §1.

Не сделано из M0 и перенесено: управление через loopback relay (relay-сервера в дереве пока нет; `--relay` есть, но не проверен), замеры задержки и битрейта scrcpy напрямую и через relay, пробой за CGNAT и LTE. `molo` sidecar пока не запускает: бинарь лежит в образе, но в compose его нет — это M1 вместе с `molo node`.

Источники: в репозитории rowboat — `baton/docs/TRANSPORTS.md`, `baton/crates/link-iroh/docs/README.md`, `baton/crates/identity/docs/README.md`, `baton/crates/ticket/docs/README.md`, `LICENSE.md`; holtdroid `agentproxy/agentproxy.go`, `contract/provider.go`, `contract/agent.go`. Внешние: [iroh-ffi](https://github.com/n0-computer/iroh-ffi), [iroh: языки](https://docs.iroh.computer/languages), [FFI updates (2025)](https://iroh.computer/blog/ffi-updates), [draft n0 QUIC NAT traversal](https://datatracker.ietf.org/doc/html/draft-bruynooghe-n0-quic-nat-traversal-00), [draft-seemann-quic-nat-traversal](https://datatracker.ietf.org/doc/draft-seemann-quic-nat-traversal/), [headscale](https://pkg.go.dev/github.com/juanfont/headscale@v0.29.0), [derper](https://pkg.go.dev/tailscale.com/cmd/derper).

## 11. Путь к чистому Go

Решение мейнтейнера 2026-12-05: остаёмся на iroh ради пробоя NAT, но держим задел на переход на Go. Цель — заменить sidecar на iroh-эндпоинт внутри процесса сервера Popcan, когда появится зрелая реализация на Go; кандидат — [`tmc/go-iroh`](https://github.com/tmc/go-iroh) (MIT, форк quic-go и crypto/tls внутри, встраиваемый `relayserver`). Протокол на проводе не меняется: узлы на Rust (мобильные, hosted relay) и на Go живут в одной сети.

Правила, которые держат переход дешёвым:

- **Граница — Go-API `internal/link`, а не сокет.** Код сервера Popcan зависит от узкого интерфейса (`Dial`, `Listen`, `Trust`, `Status`, `Transport`), возвращающего `net.Conn` и `net.Listener`; путь unix-сокета и формат строк `DIAL`/`LISTEN` — деталь реализации sidecar. Интерфейс вводится в M1 вместе с первыми вызывающими (сейчас `Listen` принимает путь сокета — это уходит внутрь). Вторая реализация — in-process на go-iroh.
- **Только то, что есть в протоколе iroh.** ALPN-потоки QUIC, relay, QAD, адресные подсказки, Ed25519-ключ узла. Не берём iroh-blobs, gossip, n0 discovery и другие крейты поверх эндпоинта; свои механизмы (roster, enrollment, гранты) живут в наших ALPN и переносятся без изменений.
- **Ключ и формат идентичности общие.** Ed25519, hex в файле 0600 — читается обеими реализациями.
- **PQ-группа `X25519MLKEM768` в режиме `Required`** — go-iroh её поддерживает (есть в матрице интеропа), так что смешанная сеть не откатывается к классике.
- **Тест интеропа.** Отдельная задача CI (рядом с `link`): узел на go-iroh против настоящего `molo-link` — рукопожатие, `DIAL`/`LISTEN` через `molo/http/1`, relay в обе стороны. Падение не блокирует `make check`, но показывает, где go-iroh отстаёт.
- **Первый кандидат на Go — relay main за `/relay`.** Пробой самому relay не нужен, а интероп relay у go-iroh уже проверен; если тест интеропа зелёный на нашей версии iroh, relay main можно держать в процессе сервера Popcan уже в M1 и не проксировать на sidecar. Hosted relay (M2) остаётся `iroh-relay` на Rust.

Когда переходить (все условия): go-iroh проходит интероп пробоя NAT (в матрице есть строка hole punching), покрывает версию iroh, на которой мы стоим (сейчас 1.6, relay v3), выходит v1 или у проекта больше одного активного мейнтейнера, и наш тест интеропа зелёный. До этого — sidecar.

Мобильные не меняются: `molo-link-ffi` на Rust совместим по проводу с узлами на Go. Отчёт ресерча 2026-12-05 (сравнение iroh, Tailscale DERP, WebRTC, libp2p, своего Go-relay и WireGuard-оверлеев) — в заметках сессий мейнтейнера, не в репозитории.

## 12. Переименование в Popcan

Продукт называется Popcan; в коде mesh ещё старое имя. План мейнтейнера от 2026-12-05:

- **В M1, до первых узлов в поле:** ALPN `molo/enroll/1`, `molo/ctl/1`, `molo/http/1` → `popcan/enroll/1`, `popcan/ctl/1`, `popcan/http/1`, префикс-проверка в sidecar — `popcan/`; префикс join-строки `molo-join:` → `popcan-join:`. Это протокол на проводе: после релиза смена потребует переходного периода с обоими именами, до релиза — бесплатна.
- **Вместе с переездом репозитория в `popcan-app`:** `molo-link`, `molo-link-ffi`, `molo-link-relay` → `popcan-link`, `popcan-link-ffi`, `popcan-link-relay`; `molo node`/`molo provider` и переменные `MOLO_*` — вместе с остальным CLI и конфигом.

