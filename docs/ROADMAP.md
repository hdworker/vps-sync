# FLOW Roadmap

Дата фиксации: 2026-09-05

## Текущее состояние

Рабочий прототип уже умеет:

- подключаться к Linux VPS по SSH-ключу или временному паролю;
- отправлять буквальное тело скрипта в удалённый `bash -s`;
- потоково показывать stdout/stderr;
- хранить серверные профили в SQLite;
- хранить FLOW runs, конфигурационные снимки, Bash-скрипты и результаты шагов;
- выполнять минимальный bootstrap Debian/Ubuntu;
- создавать `dev`, добавлять его в группу `sudo`, устанавливать публичный ключ
  и ограниченный sudo;
- настраивать HTTPS-сайт через `flow site ssl`: Nginx, Let’s Encrypt, firewall
  80/443, renewal hook и HTTPS health check;
- использовать общий `ExecuteScenario` для plan/apply, последовательных шагов,
  ошибок и аудита;
- запускать диагностические команды через `flow run`;
- собирать Windows-бинарники без WSL.

Последний успешный результат: минимальный bootstrap VPS завершён, вход
пользователем `dev` по `id_ed25519` проверен. Состояние bootstrap записано в
локальную `flow.db` как FLOW run 3. Host key пока проверялся временно через
явный `-insecure`.

Последняя read-only диагностика сервера показала: Ubuntu 26.04 x86_64,
Docker 29.1.3 установлен и запущен. После SSL-flow на сервере работают Nginx
и Certbot, открыты TCP-порты 80/443, а `edenrose.ru` проксируется на приложение
через `127.0.0.1:8010`.

SSL-flow применён успешно как FLOW run 9: сертификат Let’s Encrypt выпущен для
`edenrose.ru` и `www.edenrose.ru`, Nginx проверен через `nginx -t`, порт 443
слушает, внешний HTTPS health-check вернул HTTP 200. Продление выполняется
через `certbot.timer` и renewal hook с reload Nginx.

FLOW v0.1 упакован как проектный Skill (`flow-skill/SKILL.md`) и stdio MCP
Adapter (`mcp/flow_server.py`) поверх Go-бинарников. MCP не дублирует SSH или
SQLite-логику.

Для чистого нового `main` выбран состав без legacy TUI: FLOW Go Modules в
`flow/`, FLOW CLI, MCP Adapter, Skill, документация и LICENSE. `tui/` целиком
не включается и остаётся частью legacy/рабочего дерева.

Единый `flow.exe` покрывает подкоманды `db`, `run`, `bootstrap`, `site ssl` и
`upload`; старые отдельные бинарники оставлены совместимыми адаптерами.

MCP-контракт покрывает текущие серверные операции: список серверов, read-only
проверку, bootstrap plan/apply и просмотр логов. Синтаксис MCP проверен, а
целевые Go-пакеты FLOW собираются и проходят тесты.

## Ближайший приоритет

### 1. Закрыть переход на ключевую авторизацию

- получить fingerprint host key из доверенного источника;
- добавить его в `known_hosts`;
- проверить `flow run` без `-insecure`;
- убрать временный password-secret из рабочего профиля после проверки.

### 2. Довести аудит до единого правила

Сделать так, чтобы `flow run` также создавал `flow_runs` и `flow_steps`.
В БД должны попадать команда, конфигурационный снимок, stdout/stderr, статус,
время начала и окончания. Секреты и их значения в логах не сохранять.

После этого убрать из `flow run` отдельный диагностический пробел: все его
запуски также должны создаваться как `flow_runs`/`flow_steps`.

### 3. Подготовить runtime под первый проект

Runtime preparation v1 реализована отдельным аудируемым flow:

- [x] отдельный `flow runtime prepare` flow;
- [x] проверить Docker и установить Compose plugin только если его нет;
- [x] добавить `dev` в группу `docker` и проверить доступ через fresh login;
- [x] создать user-owned каталог проекта;
- не устанавливать nginx и дополнительные пакеты до требований проекта;
- записать план, команды, вывод и результат в `flow.db`;
- после успешной подготовки использовать созданный `project_target`.

### 3a. Подключить HTTPS для первого домена — завершено

- `edenrose.ru` и `www.edenrose.ru` обслуживаются через HTTPS;
- сертификат и результат применения сохранены в `flow.db` как run 9;
- подтверждены Nginx, firewall, порт 443, внешний HTTP 200 и renewal hook.

### 4. Реализовать управление проектами

- [x] реестр `projects` и таблица `project_targets` для связи проекта,
  сервера и окружения;
- [x] CLI `flow project add|list|show` и `flow target set|list`;
- [x] автоматическое определение проекта по текущему Git origin;
- [x] CLI `flow template add|list` для именованных Bash preset-ов;
- [ ] отражать все изменения конфигурации в снимке следующего FLOW run.

Проект и target теперь можно зарегистрировать в общей базе из любого Git
checkout. Выбор сервера закрыт для единственного target в окружении.

### 5. Реализовать деплой проекта

Первый поддерживаемый путь:

```text
resolve project/target
 → source sync
 → render config
 → Docker Compose up
 → health check
 → activate release
 → persist result
```

Команда должна иметь `plan` и `apply`. `plan` ничего не меняет на VPS, но
сохраняет намерение и сгенерированные скрипты в БД. `apply` выполняет шаги
последовательно и не сообщает успех без health check.

- [x] `flow deploy plan|apply` с разрешением project → target → server;
- [x] Git clone в versioned release и выполнение literal Bash template;
- [x] Compose health-check и активация `current` только после health;
- [x] SSHLogin использует системный SSH agent с fallback на ключ или runtime passphrase;
- [ ] Git shadow/source sync для приватных репозиториев;
- [ ] HTTP health-check и явный rollback предыдущего release.

### 6. Подключить трекер

Добавить тонкий Adapter трекера к FLOW-командам: выбрать проект, сервер,
окружение и запустить сохранённый template. Трекер не должен дублировать
SSH/Bash/deploy-логику.

## Упаковка v0.1

Готовые артефакты:

- `flow-skill/SKILL.md` — operating contract для LLM-агента;
- `mcp/flow_server.py` — stdio MCP Adapter;
- `mcp/README.md` и `mcp/requirements.txt` — запуск и зависимость;
- `docs/CLI.md` — команды и пользовательские сценарии.

MCP mutating-инструментом является только `server_bootstrap_apply`; его вызов
должен следовать явному разрешению пользователя и предварительному plan.

## Архитектурные ограничения

- локальный контроллер — native Go, Windows/Linux;
- удалённый исполнитель — SSH + literal Bash;
- SQLite — локальный источник метаданных и истории;
- секреты — внешний SecretStore или локальная конфигурация по `secret_ref`;
- один FLOW run имеет конфигурационный снимок и набор упорядоченных шагов;
- опасные действия (`firewall`, DNS, удаление, rollback) только явным шагом;
- трекер использует FLOW-модули, а legacy TUI не входит в новый main.

## Известные ограничения

- `flow bootstrap` пока рассчитан на Debian/Ubuntu и первоначальный root SSH;
- текущий VPS требует отдельной подготовки Docker Compose и прав `dev`;
- секреты пока читаются из `config.conf`, полноценный OS SecretStore не сделан;
- `flow run` ещё не пишет собственные диагностические запуски в БД;
- MCP пока покрывает серверские операции, но ещё не имеет project/template/deploy tools;
- по умолчанию реестр проектов использует общую БД `~/.vps-sync/flow.db`;
- автоматического rollback нет;
- проектный deploy v1 ограничен Git clone и Docker Compose template;
- полный `go test ./...` пока содержит существующий сбой `internal/sync/TestMockRemoteFS_Cd`; целевые FLOW-тесты проходят;
- MCP требует установленный Python-пакет `fastmcp`, runtime stdio ещё не проверялся в этой среде.

## Правило обновления

После каждого изменения CLI, схемы SQLite, FLOW-модуля, статуса этапа или
пользовательского сценария обновлять этот файл и `docs/CLI.md` в той же работе.
