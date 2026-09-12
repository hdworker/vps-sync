# FLOW Deployment Guide

This guide describes the current internal deployment path. FLOW is a native Go
controller for Windows and Linux. It connects to a Linux VPS over SSH and sends
the exact script body to remote `bash -s`.

## Current scope

Implemented:

- saved server profiles in SQLite;
- SSH login by password or private key;
- streamed Bash execution;
- minimal Debian/Ubuntu bootstrap;
- public-key installation for `dev`;
- membership of `dev` in the Linux `sudo` group;
- restricted sudo policy;
- bootstrap plans, step statuses, scripts, stdout, and stderr in `flow.db`;
- stdio MCP Adapter and LLM Skill.
- HTTPS site flow with nginx, Let’s Encrypt, firewall ports 80/443, renewal
  hook, and HTTPS health check.
- shared scenario runner for consistent plan/apply execution and audit logs.

Not yet implemented:

- Docker Compose runtime preparation as a project deploy preflight;
- project/template/target registry and project deploy plan/apply;
- project-level rollback command;
- OS-native secret storage.

## Build

From the repository root, using the bundled Go SDK on Windows:

```powershell
Push-Location flow
$go = "..\.tools\go\bin\go.exe"
$env:GOCACHE = (Resolve-Path "..\.tools\go-cache").Path
$env:GOMODCACHE = (Resolve-Path "..\.tools\go-mod-cache").Path
& $go test ./...
& $go build -o flow.exe ./cmd/flow
Pop-Location
```

To make the CLI available to neighboring projects, install the built binary
in the shared controller location:

```powershell
$globalBin = Join-Path $env:USERPROFILE '.vps-sync\bin'
New-Item -ItemType Directory -Path $globalBin -Force | Out-Null
Copy-Item .\flow\flow.exe (Join-Path $globalBin 'flow.exe') -Force
```

On Unix/macOS use `install -Dm755 flow/flow "$HOME/.vps-sync/bin/flow"`.
The shared database is `%USERPROFILE%\.vps-sync\flow.db` on Windows or
`$HOME/.vps-sync/flow.db` on Unix/macOS. Set `FLOW_BIN` or `FLOW_DB` to
override either location.

## Database

The current checkout uses an explicit local database path:

```powershell
$flowDb = "$PWD\flow.db"
```

The database is local state and is ignored by Git. It contains server metadata,
FLOW runs, immutable configuration snapshots, generated scripts, statuses, and
captured output. Secret values must not be inserted into SQLite.

## Add a server profile

For a new VPS, create a temporary root/password profile. The password is read
from the local `secret_ref`; it is not passed as a command-line argument.

```powershell
.\flow\flow.exe db -db $flowDb `
  -name bootstrap-vps -host VPS_HOST -port 22 -user root `
  -auth-method password `
  -known-hosts C:\Users\you\.ssh\known_hosts `
  -secret-ref config.conf:VPS_PASS server-upsert
```

Before applying a change, verify the VPS host key through a trusted source and
put it in the configured `known_hosts` file. `-insecure` is only a temporary,
explicit diagnostic override.

## Bootstrap a new VPS

First create a plan. This contacts no server and stores the scripts in the DB:

```powershell
.\flow\flow.exe bootstrap -db $flowDb `
  -server bootstrap-vps `
  -public-key C:\Users\you\.ssh\id_ed25519.pub `
  -minimal plan
```

Apply only after reviewing the plan:

```powershell
.\flow\flow.exe bootstrap -db $flowDb `
  -server bootstrap-vps `
  -public-key C:\Users\you\.ssh\id_ed25519.pub `
  -minimal apply
```

The initial connection must be root. Minimal bootstrap creates the target
user, installs the public key, adds `dev` to the Linux `sudo` group, configures
restricted sudo, and verifies the result. Add `-with-docker` only when Docker
installation is explicitly wanted.

Inspect the result:

```powershell
.\flow\flow.exe db -db $flowDb run-list
.\flow\flow.exe db -db $flowDb run-show RUN_ID
```

## Verify key access

Preferred setup is the Windows OpenSSH Agent. Run this once for the current
Windows login (repeat after reboot or an agent restart):

```powershell
Set-Service -Name ssh-agent -StartupType Automatic
Start-Service ssh-agent
ssh-add $env:USERPROFILE\.ssh\id_ed25519
ssh-add -l
```

The passphrase is entered only by `ssh-add`; it is not passed to FLOW. FLOW
uses the loaded key through the Windows agent named pipe, while the saved FLOW
server profile continues to contain only the key path and `known_hosts` path.

On Unix/macOS, use the Unix-socket agent:

```sh
eval "$(ssh-agent -s)"
ssh-add "$HOME/.ssh/id_ed25519"
ssh-add -l
```

Use `$HOME/.ssh/...` paths for the Unix/macOS server profile and
`$env:USERPROFILE\.ssh\...` paths for a Windows profile.

Fallback for a single process is to provide the passphrase through the
environment. Do not put it in a script, database, or command-line argument.

```powershell
$env:SSH_KEY_PASSPHRASE = "<private-key-passphrase>"
try {
  .\flow\flow.exe run -db $flowDb -server bootstrap-vps `
    -command "echo FLOW_KEY_AUTH_OK" -command "id"
} finally {
  Remove-Item Env:SSH_KEY_PASSPHRASE -ErrorAction SilentlyContinue
}
```

If the host key is not yet trusted, add the explicit `-insecure` flag only for
this one-time verification, then repeat without it after updating
`known_hosts`.

For Git operations on Windows, force the same system OpenSSH client used by
the agent; Git for Windows may otherwise use a bundled client that misses the
agent named pipe:

```powershell
$env:GIT_SSH_COMMAND = 'C:/Windows/System32/OpenSSH/ssh.exe'
ssh-add -l
git ls-remote origin
```

## MCP and Skill

Install the MCP dependency in an isolated environment, then run the stdio
server from the repository root:

```powershell
python -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r mcp\requirements.txt
.\.venv\Scripts\python.exe .\mcp\flow_server.py
```

The MCP Adapter exposes server listing, read-only checks, bootstrap plan/apply,
HTTPS site plan/apply, and run log inspection. Mutating tools must follow an
explicit user authorization and a reviewed plan.

The LLM operating rules are in [flow-skill/SKILL.md](../flow-skill/SKILL.md).

## Project deployment target

The CLI-first project registry is shared by default at
`%USERPROFILE%\.vps-sync\flow.db`:

```powershell
.\flow\flow.exe project -name planavaya `
  -repository git@github.com:hdworker/planavaya.git `
  -remote-path /srv/planavaya add
.\flow\flow.exe target -project planavaya -server primary-vps `
  -environment production set
.\flow\flow.exe template -name compose `
  -body 'docker compose up -d --remove-orphans' add
```

From the project checkout, FLOW resolves the project by Git origin and the
server by its unique target:

```powershell
.\flow\flow.exe deploy plan
.\flow\flow.exe deploy apply
```

The deployment flow is audited as `project.deploy`: clone release, execute
template, check running Compose containers, then activate `current`. The VPS
must be able to read the repository. Use a Git shadow or another explicit
source-sync credential mechanism for private repositories; do not place those
credentials in project metadata.

## HTTPS site flow

The site SSL flow is explicit and auditable:

```text
DNS preflight → nginx/certbot/ufw → open 80/443 → HTTP-01 certificate
→ nginx TLS reverse proxy → renewal hook → nginx -t/reload → HTTPS check
```

Run it against a root server profile. `plan` writes all scripts to `flow.db`
without contacting the VPS; `apply` performs the changes and records each
step. HTTP-01 requires the domain to resolve to the server and port 80 to be
reachable from the public Internet.

```powershell
.\flow\flow.exe site ssl -db $flowDb -server bootstrap-root `
  -domain example.com -email ops@example.com `
  -alias www.example.com `
  -upstream http://127.0.0.1:3000 plan
```

The next deployment layer will store `Project`, `Template`, and `ProjectTarget`
records and execute:

```text
resolve → source sync → config render → runtime apply → health check → persist
```

The first runtime adapter is Docker Compose. Every step will be represented in
the same `flow_runs`/`flow_steps` audit model; project secrets will remain
external and referenced by `secret_ref`.

## License

VPS Sync and FLOW are released under the [Apache License 2.0](../LICENSE).
