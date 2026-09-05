# VPS Sync — Agent Notes

F(vps)LOW is an internal, local-first deployment controller. The clean main
branch contains only the native FLOW modules, the MCP adapter, the agent Skill,
and documentation. The former Bash sync implementation, provisioning module,
and terminal UI are preserved in the `legacy` branch and must not be added to
main.

## Living documentation

- `docs/CLI.md` is the source of truth for current CLI behaviour. Update it
  with every binary, command, flag, default, database-visible state, logging,
  or execution-semantics change.
- `docs/ROADMAP.md` is the source of truth for FLOW progress and next steps.
- `flow-skill/SKILL.md` is the operating contract for LLM agents.
- `mcp/` is a thin adapter. New execution behaviour belongs in Go FLOW modules,
  not in Python MCP wrappers.

## Architecture

```text
flow/
├── internal/flow/
│   ├── ssh_bash.go      # SSHLogin + BashFlow execution seam
│   ├── store.go         # SQLite server/run/step persistence
│   ├── secrets.go       # external secret_ref resolution
│   ├── bootstrap.go     # idempotent server bootstrap script builder
│   └── scenario.go      # shared plan/apply lifecycle and step audit
└── cmd/
    ├── flow/             # unified CLI: db, run, bootstrap, site ssl, upload
    ├── flow-db/
    ├── flow-run/
    └── flow-bootstrap/
```

Keep the SSHLogin/BashFlow seam small: connection policy belongs to SSHLogin,
remote script execution belongs to BashFlow, and persistence belongs to Store.
Scenario builders return ordered `ScenarioStep` values. `ExecuteScenario` owns
the shared plan/apply lifecycle, SSH connection, ordered execution, failure
handling, and run/step persistence. CLI adapters should reuse these modules
instead of duplicating transport or lifecycle logic.

## Critical conventions

- Require trusted `known_hosts` by default; `-insecure` is only an explicit,
  temporary diagnostic override.
- Prefer the system SSH agent for encrypted keys. FLOW uses the Windows
  OpenSSH Agent named pipe or the Unix/macOS socket agent; the passphrase is
  entered only via `ssh-add` and is never stored in project files, SQLite,
  prompts, or logs. Use `%USERPROFILE%\\.ssh\\...` on Windows and
  `$HOME/.ssh/...` on Unix/macOS.
- Inject private-key passphrases only at runtime through the environment.
- Use `plan` for side-effect-free planning and explicit `apply` for mutations.
- Persist deployment progress, configuration snapshots, scripts, statuses, and
  stdout/stderr. Never store or print secret values.
- Use an explicit `-db .\flow.db` path when running from this checkout.
- Bootstrap must add the target user (default `dev`) to the Linux `sudo` group
  and also validate the restricted `/etc/sudoers.d/` policy.

## Verification

From `flow/` with the bundled Go SDK:

```powershell
$go = "..\.tools\go\bin\go.exe"
$env:GOCACHE = (Resolve-Path "..\.tools\go-cache").Path
$env:GOMODCACHE = (Resolve-Path "..\.tools\go-mod-cache").Path
& $go test ./...
```

When CLI or schema behaviour changes, update `docs/CLI.md`,
`docs/ROADMAP.md`, and `flow-skill/SKILL.md` in the same change.

## License

Apache License 2.0 (`LICENSE`).
