# VPS Sync CLI Reference

This document is the user-facing reference for every current executable entry
point. Update it in the same change whenever a CLI flag, command, default,
output, database field, or execution behaviour changes.

## FLOW binaries

FLOW is the native Go controller. It works on Windows without WSL; remote Linux
commands are streamed through SSH to `bash -s`.

All plan/apply scenario binaries use the same FLOW scenario runner. It creates
the run, persists ordered steps, executes them literally through `BashFlow`,
records stdout/stderr and marks the run failed on the first failed step.

Use an explicit database path while running from this checkout:

```powershell
$flowDb = "$PWD\flow.db"
```

`flow.db` is local state and is excluded from Git. It stores servers, FLOW run
configuration snapshots, generated scripts, statuses, and captured stdout/stderr.
Password values are not stored in SQLite; a server uses a `secret_ref`.

### `flow db`

Manage and inspect FLOW metadata.

```powershell
.\flow\flow.exe db -db $flowDb server-list
.\flow\flow.exe db -db $flowDb run-list
.\flow\flow.exe db -db $flowDb run-show 1
```

Save or update a server record:

```powershell
.\flow\flow.exe db -db $flowDb `
  -name bootstrap-vps -host 203.0.113.10 -port 22 -user root `
  -auth-method password -known-hosts C:\Users\you\.ssh\known_hosts `
  -secret-ref config.conf:VPS_PASS server-upsert
```

Supported actions: `init`, `server-upsert`, `server-list`, `run-list`, and
`run-show ID`.

### `flow bootstrap`

Prepare an empty Debian/Ubuntu server. It requires an initial `root` profile.
The flow creates the target user (default `dev`), installs its public SSH key,
adds the user to the Linux `sudo` group, configures restricted sudo, optionally
installs base packages and Docker, and verifies the resulting account.

`plan` only writes a FLOW run and scripts to SQLite. `apply` changes the remote
server and writes stdout/stderr and status for every step.

```powershell
.\flow\flow.exe bootstrap -db $flowDb -server bootstrap-vps `
  -public-key C:\Users\you\.ssh\id_ed25519.pub -with-docker plan

.\flow\flow.exe bootstrap -db $flowDb -server bootstrap-vps `
  -public-key C:\Users\you\.ssh\id_ed25519.pub -with-docker apply
```

Do not run `apply` until the server host key is present in the configured
`known_hosts` file. `-insecure` is an explicit one-time diagnostic override.

### `flow run`

Execute literal Bash commands using a saved server record. Output is streamed
to the console; this low-level diagnostic command does not create a FLOW run.

```powershell
.\flow\flow.exe run -db $flowDb -server primary-vps `
  -command "uname -a" -command "docker ps"
```

Use repeated `-command` flags or one `-script path/to/script.sh` flag. For an
encrypted private key, provide `SSH_KEY_PASSPHRASE` only through the process
environment.

### `flow upload`

Upload one local file to a saved server through SFTP:

```powershell
.\flow\flow.exe upload -db $flowDb -server primary-vps `
  -local .\dist\app.tar.gz -remote /home/dev/releases/app.tar.gz
```

### `flow site ssl`

Configure one public HTTPS site on a prepared Debian/Ubuntu server. The
connection must use a root profile because the flow installs system packages,
changes firewall rules, writes nginx configuration, and manages certificates.
It installs nginx, certbot, curl and ufw; opens TCP ports 80 and 443; obtains a
Let’s Encrypt certificate through HTTP-01; configures reverse proxy TLS; adds a
renewal hook; and performs an HTTPS health check.

```powershell
.\flow\flow.exe site ssl -db $flowDb -server bootstrap-root `
  -domain example.com -email ops@example.com `
  -upstream http://127.0.0.1:3000 plan

.\flow\flow.exe site ssl -db $flowDb -server bootstrap-root `
  -domain example.com -email ops@example.com `
  -upstream http://127.0.0.1:3000 apply
```

`plan` contacts no server. `apply` requires DNS to resolve to the VPS and
public inbound access to port 80. Certificate files and secret values are not
stored in SQLite; FLOW stores only the site configuration, scripts, statuses,
and outputs. Use `-insecure` only for a one-time diagnostic connection.

## FLOW MCP

`mcp/flow_server.py` is a thin stdio MCP adapter over the Go binaries. It uses
the same `flow.db` and contains no second SSH implementation.

```powershell
python .\mcp\flow_server.py
```

Tools: `server_list`, `server_check`, `server_bootstrap_plan`,
`server_bootstrap_apply`, `site_ssl_plan`, `site_ssl_apply`, and `run_logs`.
See [mcp/README.md](../mcp/README.md).
The agent contract is [flow-skill/SKILL.md](../flow-skill/SKILL.md).

## Build verification

From `flow/`, use the bundled Go toolchain and project-local caches:

```powershell
$go = "..\.tools\go\bin\go.exe"
$env:GOCACHE = (Resolve-Path "..\.tools\go-cache").Path
$env:GOMODCACHE = (Resolve-Path "..\.tools\go-mod-cache").Path
& $go test ./...
& $go build -o flow.exe ./cmd/flow
```

The previous Bash sync implementation and TUI are not part of the new main
branch; they remain available in `legacy` for historical reference. The old
per-action binaries may remain as compatibility adapters, but new integrations
should call the unified `flow.exe`.
