# Molo

Постоянные удалённые устройства на твоём собственном сервере. Открываются с телефона, планшета и из браузера. В первую очередь это инструмент разработчика: тестовые устройства, отладка, MCP для AI-агентов. Всё бесплатно и останется бесплатным. Molo — отдельный репозиторий со своим сервером и веб-панелью; он импортирует открытый [holtdroid](https://github.com/holtdroid/holtdroid) как Go-библиотеку через его публичные пакеты. Push relay живёт в репозитории `molo-relay`, Molo ID и достижения — в сервисе `molo-hub`, нативные клиенты — в `molo-apps`.

## Документы

- [docs/guides/](docs/guides/README.md) — guides for users in English: connecting AI agents over MCP (Claude Code, Claude Desktop, Cursor, VS Code, Codex CLI), cloud and scheduled agents, example prompts.
- [docs/install.md](docs/install.md) — установка на чистый VPS: DNS, файрвол, Docker, `scripts/install.sh`, обновление и резервная копия.
- [docs/server.md](docs/server.md) — что уже есть в сервере: команды, конфигурация, вход владельца, Molo ID, маршруты `/api/v1`, `molo doctor`, заглушки.
- [docs/e2e.md](docs/e2e.md) — Molo end to end в Lima-VM: сборка, compose, smoke-тест устройства, последний прогон `molo doctor`.
- [docs/plan.md](docs/plan.md) — план разработки: решения, архитектура, фазы, оценки, ограничения.
- [docs/architecture.md](docs/architecture.md) — Molo как отдельный репозиторий поверх holtdroid: публичные пакеты, извлечение, раскладка, CI, версии.
- [docs/achievements.md](docs/achievements.md) — Molo ID (фраза BIP39 → `molo1…`), протокол Molo Hub, достижения, `MOLO_IDENTITY` и `MOLO_INTEGRATIONS`.
- [docs/launcher-and-calls.md](docs/launcher-and-calls.md) — на потом: свой лаунчер в стиле Molo, системный UI в клиентах, звонки.
- [docs/mcp.md](docs/mcp.md) — MCP для агентов: инструменты, комментарии к действиям, Frida и CDP, JS-навыки, безопасность.
- [docs/monetization.md](docs/monetization.md) — всё бесплатно; страница Support (разово или подпиской) и редкие карточки только в веб-панели, правила сторов.
- [docs/names.md](docs/names.md) — подбор названия.
- [docs/research/](docs/research/) — исходные исследования: правила сторов и отчёты по направлениям.

## Дизайн

- [design/STYLE.md](design/STYLE.md) — визуальная система «Milk & Ink».
- [design/screens/](design/screens/) — артборды мобильного приложения и веб-панели в формате `.dc.html`. Их живая копия — на холсте Claude Design.

## Разработка

```sh
mise install
make dev      # сервер и панель на :8080: база в памяти, provider/fake holtdroid в процессе, setup-ссылка в логе
make web-dev  # Vite на :5173 с прокси /api на :8080
make check    # openapi, sqlc, golangci-lint, tsc, oxlint, oxfmt, тесты, сборка
make work     # go.work с ../holtdroid, чтобы править оба репозитория сразу (не коммитится)
```

Перед деплоем — `molo doctor` на хосте (от root): виртуализация, binder, loop, cgroup v2, память, диск, Docker, порты, DNS, с подсказками, как починить. Прогон всего стека на Mac — `scripts/e2e-lima.sh` ([docs/e2e.md](docs/e2e.md)).

Деплой на свой сервер — `sudo scripts/install.sh --domain molo.example.com` из клона репозитория: `deploy/compose.yaml` (сервер и провайдер, `docker.sock` только у провайдера), встроенный HTTPS от Let's Encrypt или свой обратный прокси, образ `ghcr.io/holtdroid/molo` из `.github/workflows/release.yml`. По шагам — [docs/install.md](docs/install.md), устройство деплоя — [docs/server.md](docs/server.md).

Правила для людей и агентов — [AGENTS.md](AGENTS.md).

## License

Apache-2.0, see [LICENSE](LICENSE).
