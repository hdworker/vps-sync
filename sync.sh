#!/bin/bash

# VPS Sync Script - Умная синхронизация с поддержкой Git
# Синхронизация проектов и настроек между WSL и VPS с отслеживанием через git

# set -e  # Отключаем для избежания выхода при ошибках проверок

# Load configuration
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/config.conf"
source "$SCRIPT_DIR/lib/remote.sh"

# Unified logging function - replaces 5 shallow wrappers with one deep module
# Usage: log_msg <level> <message>
# Levels: info, success, warning, error, debug
log_msg() {
    local level="$1"
    local message="$2"
    local prefix=""
    local color=""
    local write_to_log=true
    
    case "$level" in
        info)
            color="$CYAN"
            prefix="[INFO]"
            ;;
        success)
            color="$GREEN"
            prefix="[SUCCESS]"
            ;;
        warning)
            color="$YELLOW"
            prefix="[WARNING]"
            ;;
        error)
            color="$RED"
            prefix="[ERROR]"
            ;;
        log)
            color="$BLUE"
            prefix="[$(date +'%Y-%m-%d %H:%M:%S')]"
            ;;
        *)
            color="$NC"
            prefix="[$level]"
            ;;
    esac
    
    # info() didn't write to log file before - preserve that behavior
    if [ "$level" = "info" ]; then
        echo -e "${color}${prefix}${NC} $message"
    else
        echo -e "${color}${prefix}${NC} $message" | tee -a "$LOG_FILE"
    fi
}

# Legacy wrappers for backward compatibility - shallow but maintain API
log() { log_msg "log" "$1"; }
error() { log_msg "error" "$1"; }
success() { log_msg "success" "$1"; }
warning() { log_msg "warning" "$1"; }
info() { log_msg "info" "$1"; }

# Check dependencies
check_deps() {
    local missing=0
    for cmd in rsync git sshpass; do
        if ! command -v $cmd &> /dev/null; then
            # sshpass может быть в нестандартном пути
            if [ "$cmd" = "sshpass" ] && [ -f "/tmp/sshpass-extracted/usr/bin/sshpass" ]; then
                export PATH="/tmp/sshpass-extracted/usr/bin:$PATH"
                info "sshpass найден в /tmp/sshpass-extracted/usr/bin"
            else
                error "$cmd не установлен"
                missing=1
            fi
        fi
    done
    if [ $missing -eq 1 ]; then
        exit 1
    fi
}

# Test VPS connection - now uses RemoteExecutor module
test_connection() {
    log "Проверка подключения к VPS..."
    if test_connection; then
        success "Подключение к VPS успешно"
        return 0
    else
        error "Не удалось подключиться к VPS"
        return 1
    fi
}

# Consolidated rsync function - eliminates duplication
do_rsync() {
    local src="$1"
    local dest="$2"
    local extra_opts="${3:-}"

    local rsync_opts="-avz --exclude-from=$EXCLUDE_FILE $extra_opts"

    if [ -n "$VPS_PASS" ]; then
        sshpass -p "$VPS_PASS" rsync $rsync_opts -e "ssh $SSH_OPTS -p $VPS_PORT" "$src" "$dest" 2>&1 | tee -a "$LOG_FILE"
    else
        rsync $rsync_opts -e "ssh $SSH_OPTS -p $VPS_PORT" "$src" "$dest" 2>&1 | tee -a "$LOG_FILE"
    fi
}

# Initial pull - get all projects from VPS
initial_pull() {
    log "Первоначальное получение всех проектов с VPS..."

    mkdir -p "$LOCAL_PROJECTS"

    local projects=$(remote_exec "ls -1 $VPS_PROJECTS/")

    if [ -z "$projects" ]; then
        error "Не удалось получить список проектов с VPS"
        return 1
    fi

    info "Найдены проекты на VPS:"
    echo "$projects" | while IFS= read -r proj; do
        [ -n "$proj" ] && info "  - $proj"
    done

    while IFS= read -r proj; do
        [ -z "$proj" ] && continue

        log "Синхронизация проекта: $proj"

        if is_git_repo_on_vps "$proj"; then
            info "Проект $proj является git-репозиторием"

            local has_remote=$(get_vps_git_remote "$proj")

            if [ "$has_remote" != "NO_REMOTE" ] && [ -n "$has_remote" ]; then
                if [ ! -d "$LOCAL_PROJECTS/$proj" ]; then
                    log "Клонирование $proj из $has_remote..."
                    git clone "$has_remote" "$LOCAL_PROJECTS/$proj" 2>&1 | tee -a "$LOG_FILE"
                else
                    info "Проект $proj уже существует локально, выполняем git pull..."
            cd "$LOCAL_PROJECTS/$proj" && git merge --abort 2>/dev/null; git rebase --abort 2>/dev/null; git add -A 2>/dev/null; git stash push --include-untracked -m "pre-pull stash" 2>/dev/null; git pull --rebase --autostash 2>&1 | tee -a "$LOG_FILE" || true
                fi
            else
                info "Локальный git репозиторий на VPS, используем rsync..."
                do_rsync "$VPS_USER@$VPS_HOST:$VPS_PROJECTS/$proj/" "$LOCAL_PROJECTS/$proj/"
            fi
        else
            info "Проект $proj - обычная папка (rsync)"
            do_rsync "$VPS_USER@$VPS_HOST:$VPS_PROJECTS/$proj/" "$LOCAL_PROJECTS/$proj/"
        fi
    done <<< "$projects"

    success "Первоначальная синхронизация завершена"
}

# Smart push - use git if available, otherwise rsync
# Usage: smart_push [auto-commit] [project-filter]
smart_push() {
    local auto_commit="$1"
    local project_filter="$2"

    log "Отправка проектов на VPS (умная синхронизация)..."

    if [ ! -d "$LOCAL_PROJECTS" ]; then
        error "Папка проектов $LOCAL_PROJECTS не найдена"
        return 1
    fi

    local projects=$(ls -1 "$LOCAL_PROJECTS/" 2>/dev/null | grep -v '^\.')

    if [ -z "$projects" ]; then
        warning "Нет проектов для синхронизации"
        return 0
    fi

    for proj in $projects; do
        [ ! -d "$LOCAL_PROJECTS/$proj" ] && continue
        [ -n "$project_filter" ] && [ "$proj" != "$project_filter" ] && continue

        log "Обработка проекта: $proj"

        if is_git_repo "$LOCAL_PROJECTS/$proj"; then
            info "Проект $proj - git репозиторий"
            cd "$LOCAL_PROJECTS/$proj"

            if ! git diff --quiet 2>/dev/null || ! git diff --cached --quiet 2>/dev/null; then
                warning "В проекте $proj есть незакоммиченные изменения:"
                git status --short

                if [ "$auto_commit" = "auto" ]; then
                    local commit_msg="Auto-commit: $(date +'%Y-%m-%d %H:%M:%S')"
                    info "Автоматический коммит: $commit_msg"
                    git add -A
                    git commit -m "$commit_msg"
                else
                    warning "Пропускаем коммит. Изменения не отправлены."
                    continue
                fi
            fi

            local remote=$(git remote get-url origin 2>/dev/null || echo "")
            if [ -n "$remote" ]; then
                log "Git push для $proj..."
                git push 2>&1 | tee -a "$LOG_FILE" || true
            else
                log "Нет remote, используем rsync для $proj..."
                do_rsync "$LOCAL_PROJECTS/$proj/" "$VPS_USER@$VPS_HOST:$VPS_PROJECTS/$proj/"
            fi
        else
            info "Проект $proj - обычная папка (rsync)"
            do_rsync "$LOCAL_PROJECTS/$proj/" "$VPS_USER@$VPS_HOST:$VPS_PROJECTS/$proj/"
        fi
    done

    success "Проекты отправлены на VPS"
}

# Smart pull - use git pull if available
smart_pull() {
    log "Получение проектов с VPS (умная синхронизация)..."

    mkdir -p "$LOCAL_PROJECTS"

    local projects=$(remote_exec "ls -1 $VPS_PROJECTS/")

    while IFS= read -r proj; do
        [ -z "$proj" ] && continue

        log "Обработка проекта: $proj"

        if [ -d "$LOCAL_PROJECTS/$proj" ] && is_git_repo "$LOCAL_PROJECTS/$proj"; then
            info "Git pull для $proj..."
            cd "$LOCAL_PROJECTS/$proj" && git pull --rebase --autostash 2>&1 | tee -a "$LOG_FILE" || true
        else
            info "Используем rsync для $proj..."
            do_rsync "$VPS_USER@$VPS_HOST:$VPS_PROJECTS/$proj/" "$LOCAL_PROJECTS/$proj/"
        fi
    done <<< "$projects"

    success "Проекты получены с VPS"
}

# Show git status for all projects
git_status() {
    log "Статус git-репозиториев..."

    if [ ! -d "$LOCAL_PROJECTS" ]; then
        error "Папка проектов не найдена"
        return 1
    fi

    for proj in "$LOCAL_PROJECTS"/*/; do
        [ ! -d "$proj/.git" ] && continue

        echo ""
        echo "=== $(basename $proj) ==="
        cd "$proj" && git status --short 2>/dev/null && git log --oneline -3 2>/dev/null || true
    done
}

# Pull latest changes from original remote on VPS (e.g., GitHub/sourcecraft.dev)
git_remote_pull() {
    local project="$1"
    local project_dir="$VPS_PROJECTS/$project"

    log "Получаю изменения для '$project' на VPS..."

    # TTY allocated for interactive passphrase input for the remote SSH key
    log "Выполняю git pull для '$project' на VPS..."
    remote_exec_interactive "cd $project_dir && git merge --abort 2>/dev/null; git rebase --abort 2>/dev/null; git add -A 2>/dev/null; git stash push --include-untracked -m \"git-remote-pull stash\" 2>/dev/null; GIT_SSH_COMMAND=\"ssh -o StrictHostKeyChecking=no\" git pull --rebase --autostash"
    local exit_code=$?
    if [ $exit_code -eq 0 ]; then
        success "Проект '$project' обновлён на VPS"
    else
        error "Ошибка при pull для '$project' на VPS (код: $exit_code)"
    fi
    return $exit_code
}

# Initialize git in projects that don't have it
init_git() {
    log "Инициализация git в проектах..."

    if [ ! -d "$LOCAL_PROJECTS" ]; then
        error "Папка проектов не найдена"
        return 1
    fi

    for proj in "$LOCAL_PROJECTS"/*/; do
        [ ! -d "$proj" ] && continue

        local proj_name=$(basename "$proj")

        if is_git_repo "$proj"; then
            info "Проект $proj_name уже является git-репозиторием"
        else
            log "Инициализация git в $proj_name..."
            cd "$proj"
            git init
            git add -A
            git commit -m "Initial commit"
            success "Git инициализирован в $proj_name"
        fi
    done
}

# Reset project to VPS state
reset_project() {
    local project="$1"

    if [ -z "$project" ]; then
        error "Укажите проект: $0 reset <project-name>"
        return 1
    fi

    if [ ! -d "$LOCAL_PROJECTS/$project" ]; then
        error "Проект $project не найден локально в $LOCAL_PROJECTS"
        return 1
    fi

    log "Сброс проекта $project к состоянию на VPS..."

    if is_git_repo "$LOCAL_PROJECTS/$project"; then
        info "Git репозиторий — делаем hard reset и clean..."
        cd "$LOCAL_PROJECTS/$project"
        git reset --hard HEAD
        git clean -fd
        success "Git проект $project сброшен к чистому состоянию"
    else
        info "Обычная папка — перекачиваем с VPS..."
        rm -rf "$LOCAL_PROJECTS/$project"
        do_rsync "$VPS_USER@$VPS_HOST:$VPS_PROJECTS/$project/" "$LOCAL_PROJECTS/$project/"
        success "Проект $project перескачан с VPS"
    fi
}

# Clean untracked files in project
clean_project() {
    local project="$1"

    if [ -z "$project" ]; then
        error "Укажите проект: $0 clean <project-name>"
        return 1
    fi

    if [ ! -d "$LOCAL_PROJECTS/$project" ]; then
        error "Проект $project не найден локально"
        return 1
    fi

    log "Очистка неотслеживаемых файлов в $project..."

    if is_git_repo "$LOCAL_PROJECTS/$project"; then
        cd "$LOCAL_PROJECTS/$project"
        info "Удаляем неотслеживаемые файлы (включая игнорируемые)..."
        git clean -fdx
        success "Проект $project очищен от неотслеживаемых файлов"
    else
        warning "Проект $project не является git-репозиторием. Clean не применим."
    fi
}

# Deploy nginx config from project
deploy_nginx() {
    local project="$1"

    if [ -z "$project" ]; then
        error "Укажите проект: $0 deploy nginx <project-name>"
        return 1
    fi

    log "Деплой nginx конфига для проекта $project..."

    remote_exec_verbose "
        if [ -f $VPS_PROJECTS/$project/deploy/nginx.conf ]; then
            cp $VPS_PROJECTS/$project/deploy/nginx.conf /etc/nginx/sites-available/$project.conf
            ln -sf /etc/nginx/sites-available/$project.conf /etc/nginx/sites-enabled/$project
            nginx -t && systemctl reload nginx
            echo \"Nginx config deployed for $project\"
        else
            echo \"No deploy/nginx.conf found in $project\"
        fi
    "

    success "Nginx конфиг развернут"
}

# Deploy systemd service from project
deploy_systemd() {
    local project="$1"

    if [ -z "$project" ]; then
        error "Укажите проект: $0 deploy systemd <project-name>"
        return 1
    fi

    log "Деплой systemd сервиса для проекта $project..."

    remote_exec_verbose "
        for svc in $VPS_PROJECTS/$project/deploy/*.service; do
            if [ -f \"\$svc\" ]; then
                cp \"\$svc\" /etc/systemd/system/
                svc_name=\$(basename \$svc)
                systemctl daemon-reload
                systemctl enable \$svc_name
                systemctl restart \$svc_name
                echo \"Deployed \$svc_name\"
            fi
        done
    "

    success "Systemd сервис развернут"
}

# Sync dotfiles
sync_dotfiles() {
    log "Синхронизация пользовательских настроек..."

    local rsync_opts="-avz"

    if [ "$1" = "push" ]; then
        log "Отправка настроек на VPS..."
        for dir in $DOTFILES_DIRS; do
            if [ -e "$HOME/$dir" ]; then
                do_rsync "$HOME/$dir" "$VPS_USER@$VPS_HOST:$LOCAL_HOME/"
            fi
        done
    elif [ "$1" = "pull" ]; then
        log "Получение настроек с VPS..."
        for dir in $DOTFILES_DIRS; do
            do_rsync "$VPS_USER@$VPS_HOST:$LOCAL_HOME/$dir" "$HOME/"
        done
    fi

    success "Настройки синхронизированы"
}

# Check status
check_status() {
    log "Проверка статуса синхронизации..."

    echo "=== Проекты на VPS ==="
    remote_exec_verbose "ls -1 $VPS_PROJECTS/"

    echo ""
    echo "=== Локальные проекты ==="
    ls -1 "$LOCAL_PROJECTS/" 2>/dev/null || echo "Папка проектов пуста или не существует"
}

# Show detailed help with examples
show_help() {
    cat << EOF
VPS Sync Script - Справка по командам

════════════════════════════════════════════════════════════════════
  ОСНОВНЫЕ КОМАНДЫ
════════════════════════════════════════════════════════════════════

  $0 init
    → Скачать все проекты с VPS в ~/projects/
    → Результат: Папка ~/projects/ заполняется проектами с VPS
    Пример: $0 init

  $0 push [--auto] [<project>]
    → Отправить изменения на VPS (git push или rsync)
    → --auto: автоматический коммит перед отправкой
    → <project>: отправить только указанный проект (по умолчанию все)
    → Результат: Изменения переданы на VPS
    Пример: $0 push --auto
    Пример: $0 push alice-v3

  $0 pull
    → Получить изменения с VPS (git pull или rsync)
    → Результат: Локальные проекты обновлены до версии с VPS
    Пример: $0 pull

  $0 status
    → Показать список проектов на VPS и локально
    → Результат: Список проектов с обеих сторон
    Пример: $0 status

════════════════════════════════════════════════════════════════════
  УПРАВЛЕНИЕ ПРОЕКТАМИ
════════════════════════════════════════════════════════════════════

  $0 reset <project>
    → Сбросить проект к состоянию на VPS
    → Git: git reset --hard + git clean -fd
    → Обычная папка: перескачивание с VPS
    → Результат: Проект возвращен к состоянию на VPS
    Пример: $0 reset alice-v3

  $0 clean <project>
    → Удалить неотслеживаемые файлы (включая игнорируемые .gitignore)
    → Полезно, если случайно создали venv/ в корне проекта
    → Результат: Удалены все неотслеживаемые файлы и папки
    Пример: $0 clean alice-v3

════════════════════════════════════════════════════════════════════
  GIT И СТАТУС
════════════════════════════════════════════════════════════════════

  $0 git-status
    → Показать статус всех git-репозиториев локально
    → Результат: Список изменений во всех git-проектах
    Пример: $0 git-status

  $0 init-git
    → Инициализировать git в проектах без репозитория
    → Результат: Git init + initial commit в выбранных проектах
    Пример: $0 init-git

  $0 git-remote-pull <project>
    → Получить последние изменения из оригинального remote (GitHub и т.д.)
    → Команда выполняется на VPS: SSH → git pull в папке проекта
    → Работает интерактивно — можно ввести passphrase для SSH ключа
    → Результат: Проект обновлён на VPS до последней версии из remote
    Пример: $0 git-remote-pull alice-v3

════════════════════════════════════════════════════════════════════
  ДЕПЛОЙ КОНФИГОВ НА VPS
════════════════════════════════════════════════════════════════════

  $0 deploy nginx <project>
    → Развернуть nginx конфиг из project/deploy/nginx.conf
    → Результат: Конфиг скопирован в /etc/nginx/sites-available/ и применен
    Пример: $0 deploy nginx planavaya-ru

  $0 deploy systemd <project>
    → Развернуть systemd сервис из project/deploy/*.service
    → Результат: Сервис скопирован в /etc/systemd/system/ и запущен
    Пример: $0 deploy systemd ytgun-service

════════════════════════════════════════════════════════════════════
  НАСТРОЙКИ И SSH
════════════════════════════════════════════════════════════════════

  $0 setup-keys
    → Настроить SSH ключи для подключения без пароля
    → Результат: Ключи сгенерированы и скопированы на VPS
    Пример: $0 setup-keys

  $0 dotfiles pull
    → Получить пользовательские настройки (.bashrc, .vimrc и др.) с VPS
    → Результат: Настройки скопированы в ~/ на локальной машине
    Пример: $0 dotfiles pull

  $0 dotfiles push
    → Отправить пользовательские настройки на VPS
    → Результат: Настройки скопированы с локальной машины на VPS
    Пример: $0 dotfiles push

════════════════════════════════════════════════════════════════════
  ПОЛЕЗНЫЕ ССЫЛКИ
════════════════════════════════════════════════════════════════════

  Документация: ~/.vps-sync/AGENTS.md
  Логи: ~/.vps-sync/logs/
  Конфиг: ~/.vps-sync/config.conf

EOF
}

# Show usage
show_usage() {
    cat << EOF
VPS Sync Script - Использование:

  $0 init              - Первоначально получить все проекты с VPS (git + rsync)
  $0 push [--auto]     - Умная отправка (git push или rsync, --auto для автокоммита)
  $0 pull              - Умная загрузка (git pull или rsync)
  $0 push <project>    - Отправить только указанный проект
  $0 reset <project>   - Сбросить проект к состоянию на VPS (git reset или rsync)
  $0 clean <project>   - Удалить неотслеживаемые файлы (git clean -fd)
  $0 git-status        - Показать статус git во всех проектах
  $0 init-git          - Инициализировать git в проектах без репозитория
  $0 deploy nginx <prj> - Развернуть nginx конфиг из проекта
  $0 deploy systemd <prj> - Развернуть systemd сервис из проекта
  $0 dotfiles push     - Отправить настройки на VPS
  $0 dotfiles pull     - Получить настройки с VPS
  $0 status            - Проверить статус
  $0 setup-keys        - Настроить SSH ключи

Примеры:
  $0 init              # Первый запуск - получить все проекты
  $0 push --auto      # Отправить изменения (автокоммит + push)
  $0 reset alice-v3   # Сбросить проект alice-v3 к состоянию на VPS
  $0 clean alice-v3   # Удалить неотслеживаемые файлы (например, venv в корне)
  $0 git-status        # Посмотреть что изменилось
  $0 deploy nginx planavaya-ru  # Развернуть nginx для проекта

EOF
}

# Setup SSH keys
setup_ssh_keys() {
    log "Настройка SSH ключей..."

    if [ ! -f "$HOME/.ssh/id_ed25519" ]; then
        log "Генерация SSH ключа..."
        ssh-keygen -t ed25519 -f "$HOME/.ssh/id_ed25519" -N ""
    fi

    log "Копирование ключа на VPS..."
    # Need to handle stdin redirection for this specific case
    if [ -n "$VPS_PASS" ]; then
        sshpass -p "$VPS_PASS" ssh $SSH_OPTS -p $VPS_PORT $VPS_USER@$VPS_HOST 'mkdir -p ~/.ssh && cat >> ~/.ssh/authorized_keys' < "$HOME/.ssh/id_ed25519.pub"
    else
        ssh $SSH_OPTS -p $VPS_PORT $VPS_USER@$VPS_HOST 'mkdir -p ~/.ssh && cat >> ~/.ssh/authorized_keys' < "$HOME/.ssh/id_ed25519.pub"
    fi

    success "SSH ключи настроены. Теперь можно очистить VPS_PASS в config.conf"
}

# Main - refactored to use proper argument parsing
main() {
    check_deps

    if [ "$VPS_HOST" = "your-vps-ip-or-hostname" ]; then
        error "Заполните config.conf!"
        exit 1
    fi

    local cmd="$1"
    shift || true

    case "$cmd" in
        init)
            test_connection && initial_pull
            ;;
        push)
            # Parse: push [--auto] [project]
            local auto_commit=""
            local push_project=""
            while [ $# -gt 0 ]; do
                case "$1" in
                    --auto)
                        auto_commit="auto"
                        ;;
                    -*)
                        warning "Unknown flag: $1"
                        ;;
                    *)
                        if [ -z "$push_project" ]; then
                            push_project="$1"
                        fi
                        ;;
                esac
                shift
            done
            test_connection && smart_push "$auto_commit" "$push_project"
            ;;
        pull)
            test_connection && smart_pull
            ;;
        reset)
            test_connection && reset_project "$1"
            ;;
        clean)
            clean_project "$1"
            ;;
        git-status)
            git_status
            ;;
        git-remote-pull)
            test_connection && git_remote_pull "$1"
            ;;
        init-git)
            init_git
            ;;
        dotfiles)
            test_connection && sync_dotfiles "$1"
            ;;
        deploy)
            # Parse: deploy <nginx|systemd> <project>
            local deploy_type="$1"
            local project="$2"
            test_connection
            case "$deploy_type" in
                nginx)
                    deploy_nginx "$project"
                    ;;
                systemd)
                    deploy_systemd "$project"
                    ;;
                *)
                    error "Usage: $0 deploy <nginx|systemd> <project-name>"
                    exit 1
                    ;;
            esac
            ;;
        status)
            test_connection && check_status
            ;;
        setup-keys)
            setup_ssh_keys
            ;;
        help|--help|-h)
            show_help
            ;;
        *)
            show_usage
            ;;
    esac
}

main "$@"
