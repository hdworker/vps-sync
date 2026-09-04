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
- `server.check` / `flow run`: execute explicitly requested read-only checks.
- `server.bootstrap_plan` / `flow bootstrap ... plan`: save a server bootstrap plan.
- `server.bootstrap_apply` / `flow bootstrap ... apply`: apply a server bootstrap.
- `run.logs` / `flow db run-show ID`: inspect scripts, output, and errors.

## Bootstrap invariant

The first bootstrap connection is expected to be root on Debian or Ubuntu.
Minimal bootstrap creates the target user, installs the public key, adds the
user (default `dev`) to the `sudo` group, and writes restricted sudo policy.
Docker and package installation are opt-in.

## Future project deployment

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
