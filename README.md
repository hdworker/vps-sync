# F(vps)LOW

## Русская версия

F(vps)LOW — внутренний инструмент для быстрой и воспроизводимой настройки VPS
и деплоя проектов. Он хранит профили серверов, проекты, шаблоны, настройки и
историю запусков в локальной SQLite-базе, а команды выполняет буквально через
SSH на удалённом Linux-сервере.

В состав входят:

- `flow bootstrap` — настройка нового Debian/Ubuntu VPS;
- `flow run` — выполнение Bash-команд на сохранённом сервере;
- `flow db` — серверы, конфигурации, шаги и логи запусков;
- `flow site ssl` — HTTPS, сертификат Let’s Encrypt и порты 80/443;
- `flow upload` — загрузка файла по SFTP;
- `mcp/flow_server.py` — тонкий MCP-интерфейс для LLM-агентов;
- `flow-skill/SKILL.md` — операционный контракт агента.

Пароли и passphrase не хранятся в базе: используются ссылки на внешние
секреты. Изменения проходят через `plan`, затем явно подтверждённый `apply`.
Практика запуска описана в [docs/DEPLOY-README.md](docs/DEPLOY-README.md),
CLI — в [docs/CLI.md](docs/CLI.md), текущий план — в
[docs/ROADMAP.md](docs/ROADMAP.md).

## English version

F(vps)LOW is a small internal deployment controller for reproducible VPS setup
and project deployment. It stores server profiles, projects, templates,
configuration snapshots and run history in local SQLite, then executes literal
Bash over SSH on remote Linux servers.

The new main branch contains only the FLOW execution layer, MCP adapter, agent
Skill and documentation. The former Bash sync implementation and terminal UI
are preserved separately in the `legacy` branch.

## Quick start

Build the unified Go `flow.exe` from `flow/` with the bundled SDK; see
[docs/DEPLOY-README.md](docs/DEPLOY-README.md). Run the MCP adapter with:

```powershell
python .\mcp\flow_server.py
```

The project-local database is `flow.db` and is excluded from Git. Secrets must
be supplied through the configured external secret mechanism, never committed
to the repository.

## License

Apache License 2.0. See [LICENSE](LICENSE).
