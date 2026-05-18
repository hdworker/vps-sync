#!/bin/bash
# RemoteExecutor Module - Centralized SSH/rsync transport logic
# Interface: execute remote commands and sync projects without exposing auth details
# Deep module: hides sshpass, rsync options, SSH configuration behind simple interface

if [ -f "/tmp/sshpass-extracted/usr/bin/sshpass" ]; then
    export PATH="/tmp/sshpass-extracted/usr/bin:$PATH"
fi

RSYNC_CMD=$(which rsync 2>/dev/null || echo "/usr/bin/rsync")
SSHPASS_CMD=$(which sshpass 2>/dev/null || echo "/tmp/sshpass-extracted/usr/bin/sshpass")

_get_ssh_prefix() {
    if [ -n "$VPS_PASS" ]; then
        echo "$SSHPASS_CMD -p '$VPS_PASS'"
    fi
}

_get_ssh_suffix() {
    echo "ssh $SSH_OPTS -p $VPS_PORT $VPS_USER@$VPS_HOST"
}

remote_exec() {
    local cmd="$1"
    local prefix=$(_get_ssh_prefix)
    local suffix=$(_get_ssh_suffix)

    if [ -n "$prefix" ]; then
        eval "$prefix $suffix '$cmd'" 2>/dev/null
    else
        eval "ssh $SSH_OPTS -p $VPS_PORT $VPS_USER@$VPS_HOST '$cmd'" 2>/dev/null
    fi
}

remote_exec_verbose() {
    local cmd="$1"
    local prefix=$(_get_ssh_prefix)
    local suffix=$(_get_ssh_suffix)

    if [ -n "$prefix" ]; then
        eval "$prefix $suffix '$cmd'" 2>&1
    else
        eval "ssh $SSH_OPTS -p $VPS_PORT $VPS_USER@$VPS_HOST '$cmd'" 2>&1
    fi
}

remote_exec_interactive() {
    local cmd="$1"
    local prefix=$(_get_ssh_prefix)
    local suffix=$(_get_ssh_suffix)

    if [ -n "$prefix" ]; then
        $prefix ssh -t $SSH_OPTS -p $VPS_PORT $VPS_USER@$VPS_HOST "$cmd"
    else
        ssh -t $SSH_OPTS -p $VPS_PORT $VPS_USER@$VPS_HOST "$cmd"
    fi
}

get_rsync_opts() {
    echo "-avz --exclude-from=$EXCLUDE_FILE"
}

sync_push() {
    local project="$1"
    local local_path="$LOCAL_PROJECTS/$project"
    local remote_path="$VPS_PROJECTS/$project"

    if [ ! -d "$local_path" ]; then
        echo "ERROR: Local project $project not found"
        return 1
    fi

    local rsync_opts=$(get_rsync_opts)
    local prefix=$(_get_ssh_prefix)

    if [ -n "$prefix" ]; then
        $prefix $RSYNC_CMD $rsync_opts -e "ssh $SSH_OPTS -p $VPS_PORT" \
            "$local_path/" "$VPS_USER@$VPS_HOST:$remote_path/"
    else
        $RSYNC_CMD $rsync_opts -e "ssh $SSH_OPTS -p $VPS_PORT" \
            "$local_path/" "$VPS_USER@$VPS_HOST:$remote_path/"
    fi
}

sync_pull() {
    local project="$1"
    local local_path="$LOCAL_PROJECTS/$project"
    local remote_path="$VPS_PROJECTS/$project"

    mkdir -p "$local_path"

    local rsync_opts=$(get_rsync_opts)
    local prefix=$(_get_ssh_prefix)

    if [ -n "$prefix" ]; then
        $prefix $RSYNC_CMD $rsync_opts -e "ssh $SSH_OPTS -p $VPS_PORT" \
            "$VPS_USER@$VPS_HOST:$remote_path/" "$local_path/"
    else
        $RSYNC_CMD $rsync_opts -e "ssh $SSH_OPTS -p $VPS_PORT" \
            "$VPS_USER@$VPS_HOST:$remote_path/" "$local_path/"
    fi
}

test_connection() {
    if remote_exec "echo 'Connection OK'" &> /dev/null; then
        return 0
    else
        return 1
    fi
}

get_remote_project_list() {
    remote_exec "ls -1 $VPS_PROJECTS/"
}

is_git_repo() {
    local dir="$1"
    [ -d "$dir/.git" ] && return 0 || return 1
}

has_git_remote() {
    local dir="$1"
    if is_git_repo "$dir"; then
        local remote=$(git -C "$dir" remote get-url origin 2>/dev/null || echo "")
        [ -n "$remote" ] && return 0 || return 1
    fi
    return 1
}

is_git_repo_on_vps() {
    local project="$1"
    local result=$(remote_exec "cd $VPS_PROJECTS/$project && git rev-parse --is-inside-work-tree 2>/dev/null && echo YES || echo NO")
    [ "$result" = "YES" ] && return 0 || return 1
}

get_vps_git_remote() {
    local project="$1"
    remote_exec "cd $VPS_PROJECTS/$project && git remote get-url origin 2>/dev/null || echo NO_REMOTE"
}

# ============================================================================
# SyncStrategy Abstraction
# Provides unified interface for different sync strategies (Git vs Rsync)
# ============================================================================

# Git Sync Strategy Adapter
_git_strategy_push() {
    local project="$1"
    local auto_commit="$2"
    local project_dir="$LOCAL_PROJECTS/$project"
    
    cd "$project_dir" || return 1
    
    # Check for changes
    if ! git diff --quiet 2>/dev/null || ! git diff --cached --quiet 2>/dev/null; then
        if [ "$auto_commit" = "auto" ]; then
            local commit_msg="Auto-commit: $(date +'%Y-%m-%d %H:%M:%S')"
            git add -A
            git commit -m "$commit_msg"
        else
            return 2  # Uncommitted changes, not auto-committing
        fi
    fi
    
    local remote=$(git remote get-url origin 2>/dev/null || echo "")
    if [ -n "$remote" ]; then
        git push 2>&1
        return 0
    else
        # No remote - fall back to rsync
        return 3
    fi
}

_git_strategy_pull() {
    local project="$1"
    local project_dir="$LOCAL_PROJECTS/$project"
    
    cd "$project_dir" || return 1
    git pull --rebase --autostash 2>&1
}

_git_strategy_can_sync() {
    local dir="$1"
    is_git_repo "$dir"
}

# Rsync Sync Strategy Adapter
_rsync_strategy_push() {
    local project="$1"
    sync_push "$project"
}

_rsync_strategy_pull() {
    local project="$1"
    sync_pull "$project"
}

_rsync_strategy_can_sync() {
    # Rsync can always sync (no special requirements)
    return 0
}

# Strategy dispatcher - selects appropriate strategy and executes
# Usage: strategy_push <project> [auto_commit]
strategy_push() {
    local project="$1"
    local auto_commit="$2"
    local project_dir="$LOCAL_PROJECTS/$project"
    
    if _git_strategy_can_sync "$project_dir"; then
        _git_strategy_push "$project" "$auto_commit"
        local exit_code=$?
        if [ $exit_code -eq 3 ]; then
            # No git remote, fall back to rsync
            _rsync_strategy_push "$project"
        elif [ $exit_code -eq 2 ]; then
            echo "WARNING: Uncommitted changes in $project (use --auto to commit)"
            return 1
        fi
    else
        _rsync_strategy_push "$project"
    fi
}

# Usage: strategy_pull <project>
strategy_pull() {
    local project="$1"
    local project_dir="$LOCAL_PROJECTS/$project"
    
    if [ -d "$project_dir" ] && _git_strategy_can_sync "$project_dir"; then
        _git_strategy_pull "$project"
    else
        _rsync_strategy_pull "$project"
    fi
}