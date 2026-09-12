---
name: flow-operations
description: Operate the internal FLOW server and deployment system through its SQLite-backed CLI and MCP interface. Use for VPS checks, bootstrap, project deployment planning, execution, and run audit.
---

# FLOW Operations

Use FLOW as the single execution path for this repository. The native Go
executors are the implementation; this Skill supplies the operating rules for
an LLM agent.

## Operating rules

- Resolve a saved server, project, target, and template before changing a VPS.
- Use `plan` before every bootstrap or deployment whose steps are not already
  approved in the current request.
- Use `apply` only after the plan is visible and the user explicitly authorizes
  the change.
- Prefer the MCP tools when available; use the matching CLI when MCP is not
  available.
- Keep SSH host-key verification enabled. Use `insecure` only for a one-time
  diagnostic or initial trust establishment, and report it clearly.
- Never put passwords, private keys, passphrases, or secret values into a
  project, template, prompt, run description, or log. Use `secret_ref`.
- Prefer the system SSH agent for encrypted keys. On Windows, ensure the
  `ssh-agent` service is running, load the key with `ssh-add`, verify with
  `ssh-add -l`, and let FLOW use the named pipe. Never ask the user to put the
  passphrase in the Skill, prompt, database or Git.
- Stream output and preserve the exact remote Bash body. Do not reconstruct
  commands through local shell evaluation.
- After an apply, inspect the run status and step logs from SQLite.
- All scenario CLIs must use the shared FLOW scenario lifecycle so plan/apply,
  ordered steps, failures, and audit records remain consistent.
- During bootstrap, add the target user (default `dev`) to the Linux `sudo`
  group and keep the explicit restricted `/etc/sudoers.d/` policy in place.
- For HTTPS site setup, use `flow site ssl` with a root profile; require DNS
  preflight, trusted host keys, an explicit plan, and an authorized apply.

## Current operations

- `server.list` / `flow db server-list`: inspect saved server profiles.
- `project.list` / `flow project list`: inspect the shared project registry.
- `target.list` / `flow target ... list`: inspect project-to-server bindings.
- `server.check` / `flow run`: execute explicitly requested read-only checks.
- `server.bootstrap_plan` / `flow bootstrap ... plan`: save a server bootstrap plan.
- `server.bootstrap_apply` / `flow bootstrap ... apply`: apply a server bootstrap.
- `run.logs` / `flow db run-show ID`: inspect scripts, output, and errors.
- `runtime.prepare` / `flow runtime prepare`: prepare Docker, user-owned
  paths and fresh-login group membership before project deployment.

## FLOW binary and database resolution

When operating from a neighboring project, resolve the installed controller
before reporting that FLOW is unavailable. `FLOW_BIN` and `FLOW_DB` override
the defaults. On Windows use `%USERPROFILE%\\.vps-sync\\bin\\flow.exe` and
`%USERPROFILE%\\.vps-sync\\flow.db`; on Unix/macOS use
`$HOME/.vps-sync/bin/flow` and `$HOME/.vps-sync/flow.db`. Inside this checkout,
an explicit `-db .\\flow.db` remains preferred for repository-local tests.

## SSH agent setup

Use the path appropriate for the controller platform. Do not replace these
paths with a project-relative path or put the passphrase into a command.
When the agent is unavailable, print the matching platform block below before
attempting FLOW SSH access and require a successful `ssh-add -l` check.

Windows PowerShell (OpenSSH Agent service):

```powershell
Set-Service -Name ssh-agent -StartupType Automatic
Start-Service ssh-agent
ssh-add "$env:USERPROFILE\.ssh\id_ed25519"
ssh-add -l
```

Unix/macOS shell (OpenSSH Agent through `SSH_AUTH_SOCK`):

```sh
eval "$(ssh-agent -s)"
ssh-add "$HOME/.ssh/id_ed25519"
ssh-add -l
```

The passphrase is entered only at the `ssh-add` prompt. FLOW uses the Windows
named pipe `\\.\pipe\openssh-ssh-agent` on Windows or the Unix socket from
`SSH_AUTH_SOCK` on Unix/macOS. The unlocked key remains in agent memory and
must be loaded again after reboot or agent restart. If `ssh-add -l` does not
show the expected key, stop before `plan`/`apply` and fix the agent. The saved
server profile should point to the matching private-key path and trusted
`known_hosts` path: `%USERPROFILE%\.ssh\...` on Windows or `$HOME/.ssh/...` on
Unix/macOS.

## Bootstrap invariant

## Git and Windows SSH agent

Git for Windows may select a bundled `ssh.exe` that cannot see the Windows
OpenSSH Agent named pipe. Before Git fetch/push or source publication, bind
the process to the system client and verify the remote:

```powershell
$env:GIT_SSH_COMMAND = 'C:/Windows/System32/OpenSSH/ssh.exe'
ssh-add -l
git ls-remote origin
```

If Git still asks for a passphrase, stop and report the SSH client/agent
mismatch. Never enter or store the passphrase through FLOW instructions.

The first bootstrap connection is expected to be root on Debian or Ubuntu.
Minimal bootstrap creates the target user, installs the public key, adds the
user (default `dev`) to the `sudo` group, and writes restricted sudo policy.
Docker and package installation are opt-in.

## Project registry and deployment

Use the shared database (default `~/.vps-sync/flow.db`) as the project
registry. Resolve the current Git repository to a saved project, then resolve
its environment target to a saved server before creating a deployment plan.
The CLI is the primary interface; MCP remains an adapter over the same Go
modules and must not maintain a second registry.

The registry commands are:

```text
flow project add|list|show
flow target set|list
```

The first project deployment path is available through:

```text
flow template add|list
flow deploy plan|apply
flow runtime prepare plan|apply
```

`flow deploy` resolves the current Git origin, project, environment target and
template. It clones a versioned release, runs the literal template from that
release, checks the Compose runtime, and activates `current` only after health
succeeds. The repository must be reachable by Git from the VPS.
Its preflight must pass Docker Compose, deployment-user group membership,
writable target path and `git ls-remote` source access before source sync.

## Project deployment contract

Project deployment must follow:

```text
resolve → source sync → config render → runtime apply → health check → persist
```

Use `docs/FLOW-PROJECT-DEPLOY.md` and `docs/ROADMAP.md` for the current
project-deploy contract. Do not invent project-specific SSH commands in the
MCP server or tracker.

## HTTPS site invariant

`flow site ssl` must keep certificate issuance, ports 80/443, nginx TLS
configuration, renewal reload, and HTTPS health verification in one audited
FLOW run. HTTP-01 needs public port 80; do not claim success without the HTTPS
health step.
