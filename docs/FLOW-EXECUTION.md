# FLOW: cross-platform execution model

Status: draft
Date: 2026-08-30

## Purpose

The product flow is:

```text
tracker project_id
  -> deployment manifest
  -> server profile + environment + template + secret references
  -> plan
  -> apply
  -> health / logs / rollback / recorded run
```

The tracker owns the project relationship. The deployment layer owns execution and
deployment evidence. Plain passwords are never part of the project record; the
record contains a secret reference.

## Operations extracted from the current implementation

| FLOW operation | Current implementation | Required result |
|---|---|---|
| `server.connect` | OpenSSH/sshpass in Bash; Paramiko in Provision; Go SSH in TUI | One connection profile, host-key verification, structured error |
| `server.probe` | `echo`, `uname`, `hostname`, `uptime` | OS, architecture, runtime and capability facts |
| `server.bootstrap` | Python commands for user, sudo, key, apt, Docker | Idempotent baseline profile with a plan and a resumable run |
| `server.packages` | apt commands | Desired package set, version/result per package |
| `server.access` | useradd, chpasswd, authorized_keys | Least-privilege user and key lifecycle |
| `server.network` | resolv.conf writes, apt lock deletion, UFW reset | Explicit, reversible network policy |
| `artifact.transfer` | rsync | SFTP/rsync transfer with checksum and exclusions |
| `source.sync` | Git pull/push or rsync fallback | Explicit source strategy; no silent fallback |
| `config.render` | Copy project `nginx.conf` and `*.service` | Versioned templates rendered from a manifest |
| `runtime.apply` | nginx/systemd copy and restart; Docker setup only | Atomic deployment with health gate |
| `runtime.inspect` | status/log commands | Structured state, logs and deployed revision |
| `runtime.rollback` | Not implemented | Rollback to an identified release |
| `run.record` | Log files and disconnected SQLite tables | Run ID, plan, changes, result, timestamps and evidence |

The important separation is between the operation and its adapter. An operation
must not know whether it is implemented by a Bash script, Ansible, Kamal, Coolify
API, or native SSH.

## Reuse map

| Operation | Coolify | Ansible | Kamal | OpenTofu / cloud-init | Dokku | Dagger |
|---|---|---|---|---|---|---|
| Connection | SSH from control plane | SSH inventory connection | SSHKit/SSH | Provider API; cloud-init for first boot | SSH deployment endpoint | Not a server connection layer |
| Server bootstrap | Requires SSH + Docker; partial preparation | Strongest fit: roles, modules, check mode | Docker bootstrap | Strong for VM creation and first boot | Bootstrap installer | Not a host bootstrap tool |
| Project/environment storage | Native Project → Environment → Resource → Server model | Git inventory/vars; no central DB by default | `config/deploy.yml` and destinations | HCL + state | App configuration on the server | Pipeline code and typed inputs |
| Packages/users/files | API-driven server actions | Native package/user/file/template modules | Minimal server setup | Not its main concern | Installer and plugins | Container/filesystem operations |
| Docker/Compose runtime | Native queued Docker deployment | `community.docker.docker_compose_v2` | Native Docker image lifecycle | Not its main concern | Native Docker lifecycle | Container execution, mostly build/test |
| nginx / routing | Reverse proxy and domains | Templates/modules | `kamal-proxy` | Not its main concern | nginx integration | Not its main concern |
| Health / logs | Deployment history, status and logs | Callback output; health tasks are authored | Health gate, audit/details/log commands | Plan/apply output | CLI reports/logs | Traces and structured pipeline output |
| Rollback | Available for supported deployment paths; validate per resource type | Must be authored as a release strategy | Native release rollback | Infrastructure rollback, not app rollback | Rebuild/redeploy strategy | Pipeline rollback must be authored |
| Agent interface | Native MCP and API | CLI / runner wrapper | CLI wrapper | CLI wrapper | CLI wrapper | Typed SDK/API |

## What to reuse

### Reuse directly

- Ansible roles and modules for `server.bootstrap`, packages, users, files,
  services and Docker installation.
- Kamal's application deployment model if projects are standardized on Docker:
  image revision, registry, health gate, proxy switch and rollback.
- Coolify's API/MCP if a control plane is acceptable.
- SOPS/age or OpenBao for secret resolution.
- OpenTofu only when the product also creates VPS infrastructure.

### Reuse as design patterns

- Coolify: project/environment/resource/server hierarchy and queued runs.
- Ansible: idempotent desired state and `plan`/`check` execution.
- Kamal: immutable release identity and health-gated replacement.
- Dokku: small command-oriented workflow and plugin hooks.
- Dagger: typed operations, streaming output, caching and tracing.
- Quadlet: declarative container-to-systemd mapping for a small Podman runtime.

### Do not reuse as the core

- The current Bash `sync.sh` as a cross-platform controller.
- The current Paramiko provisioning implementation.
- Coolify's whole Laravel/PostgreSQL/Redis control plane when only a small
  tracker integration is needed.
- OpenTofu for application deployment on an already existing VPS.
- Dagger as a server bootstrap or long-lived host manager.

## Cross-platform rule

Cross-platform means that the controller runs natively on Windows, Linux and
macOS. The target server may remain Linux and may execute POSIX commands.

Therefore:

1. The controller must not require local Bash, WSL, rsync, sshpass, `tail`,
   `ls`, or a Unix filesystem layout.
2. SSH and SFTP should be protocol implementations or well-defined adapters.
   On Windows, the controller can use native Go SSH/SFTP libraries.
3. Bash is allowed as a **remote adapter** for Linux operations, but the local
   product must not depend on Bash being installed.
4. All process calls must use argument arrays, never a dynamically assembled
   shell command or `eval`.
5. Paths are typed by side: `LocalPath` and `RemotePosixPath`; conversion is
   explicit.
6. Runtime output is newline-delimited JSON or a typed event stream, not text
   parsing of terminal output.

## Proposed executor contract

The first implementation can be a single Go binary because the repository
already contains a Go TUI and Go has native Windows/Linux/macOS distribution.
The TUI and MCP server become clients of the same contract.

```text
Manifest.Load(project_id, environment)
Manifest.Validate()
Planner.Plan(manifest, observed_state) -> Plan
Executor.Apply(plan, confirmation) -> Run
Executor.Status(project_id, environment) -> Status
Executor.Logs(project_id, environment, release) -> LogStream
Executor.Rollback(project_id, environment, release) -> Run
```

The executor adapters are:

```text
SSHRemote       native SSH/SFTP transport
BashRemote      allow-listed POSIX scripts sent over SSH
AnsibleAdapter  ansible-playbook or ansible-runner
ComposeAdapter  docker compose on the target server
KamalAdapter    kamal CLI for image-based application deploys
CoolifyAdapter  Coolify API/MCP for control-plane deployments
```

There should be one real Seam for execution. Bash, Ansible, Kamal and Coolify
are adapters behind it, not separate application flows.

## Minimal project data model

```yaml
project_id: app-a
source:
  repository: git@github.com:org/app-a.git
  revision: main

environment: production
server_profile: debian-docker
server_ref: vps-01

runtime:
  adapter: compose
  compose_file: deploy/compose.yaml
  project_name: app-a

routing:
  domain: app.example.com
  healthcheck: http://127.0.0.1:3000/health

secrets:
  provider: sops-age
  ref: secrets/app-a/production.yaml
```

The SQLite database may index this data and store run history, but the desired
state should be inspectable, versioned and reproducible from the manifest.

## Recommended first FLOW

```text
1. tracker creates project and environment
2. select server profile and secret references
3. server.bootstrap --plan
4. server.bootstrap --apply
5. config.render
6. runtime.apply
7. health check
8. record release and run evidence
```

For the smallest product, use Ansible for steps 3–5, Docker Compose or Kamal
for step 6, and a native Go wrapper for the common interface. Use Coolify only
when its ready-made control plane and MCP are worth the additional deployment
weight.

## Acceptance criteria for the next implementation

- `plan` produces no remote mutation.
- Repeating `apply` converges to the same state.
- A failed deployment never reports success.
- Every run has an ID and a target project/environment.
- Secrets are references and are redacted from logs.
- Windows works without WSL, Bash, rsync or sshpass installed locally.
- A project can be deployed from a manifest without interactive prompts.
- A release can be inspected and rolled back.
