# FLOW Project Deploy

## Purpose

Deploy one project to one prepared server through a reproducible FLOW run.
The controller remains native Go on Windows/Linux; remote Linux actions are
literal Bash scripts sent over SSH by `BashFlow`.

## Data model additions

`projects` is the source of project metadata:

- `name`, `repository`, `remote_path`, `deploy_template`, `variables_json`.

Add `project_targets`:

- `project_id`, `server_id`, `environment`, `remote_path`, `variables_json`.

Extend `flow_runs` with nullable `project_id`. Every run stores its immutable
configuration snapshot in `config_json`; every generated script and its
stdout/stderr are stored in `flow_steps`.

Secrets stay outside SQLite and are referenced by name. Rendered files must
not write secret values into the database; store only a hash and the template
name when a secret is present.

## Deploy flow

1. `project.resolve` — load project, target and server; create a `project.deploy`
   run with a configuration snapshot.
2. `source.sync` — clone/pull a git revision or upload a local source bundle
   into a versioned release directory.
3. `config.render` — render deploy template from non-secret variables; save the
   generated Bash/config as a step record before execution.
4. `runtime.apply` — execute the selected runtime adapter, initially Docker
   Compose. Use `docker compose up -d --remove-orphans` from the release dir.
5. `routing.apply` — optional nginx/systemd template, validate first, then
   atomically activate and reload.
6. `health.check` — run declared HTTP/TCP/command health checks.
7. `release.activate` — update the current-release symlink only after health
   succeeds. On failure keep the prior release and mark the run failed.

## CLI shape

```text
flow-project project add|list
flow-template add|list
flow-target set
flow-deploy -project NAME -server NAME plan
flow-deploy -project NAME -server NAME apply
flow-db run-list
flow-db run-show RUN_ID
```

`plan` writes the full intent and generated non-secret scripts to SQLite but
does not contact the server. `apply` streams output, writes it to `flow_steps`,
and never reports success until the health step passes.

## First implementation scope

- One server target per project.
- Git source or local directory, selected explicitly.
- Docker Compose runtime only.
- Command health check only; HTTP checks follow next.
- No automatic rollback in v1; retain the previous release directory and make
  rollback an explicit subsequent FLOW command.
