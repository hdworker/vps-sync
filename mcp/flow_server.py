"""Thin stdio MCP Adapter for the current FLOW Go CLI."""

from __future__ import annotations

import os
import subprocess
from pathlib import Path

from fastmcp import FastMCP


ROOT = Path(os.environ.get("FLOW_ROOT", Path(__file__).resolve().parent.parent))
DB = Path(os.environ.get("FLOW_DB", ROOT / "flow.db"))
FLOW = ROOT / "flow"
COMMANDS = {
    "flow-db": ("db",),
    "flow-run": ("run",),
    "flow-bootstrap": ("bootstrap",),
    "flow-site-ssl": ("site", "ssl"),
    "flow-upload": ("upload",),
}

mcp = FastMCP(
    "flow",
    instructions=(
        "Internal FLOW operations. Use plan before apply, preserve host-key "
        "verification, and never expose secret values."
    ),
)


def _binary(name: str) -> Path:
    suffix = ".exe" if os.name == "nt" else ""
    path = FLOW / f"{name}{suffix}"
    if not path.exists():
        raise RuntimeError(f"FLOW binary not found: {path}")
    return path


def _run(name: str, args: list[str], timeout: float = 120.0) -> dict:
    try:
        command = COMMANDS[name]
    except KeyError as exc:
        raise RuntimeError(f"unknown FLOW command: {name}") from exc
    completed = subprocess.run(
        [str(_binary("flow")), *command, "-db", str(DB), *args],
        cwd=ROOT,
        text=True,
        capture_output=True,
        timeout=timeout,
        check=False,
    )
    return {
        "ok": completed.returncode == 0,
        "exit_code": completed.returncode,
        "stdout": completed.stdout,
        "stderr": completed.stderr,
    }


@mcp.tool
def server_list() -> dict:
    """List saved FLOW server profiles without exposing secret values."""
    return _run("flow-db", ["server-list"])


@mcp.tool
def server_check(server: str, command: str, insecure: bool = False) -> dict:
    """Run one explicitly requested Bash command on a saved server."""
    args = ["-server", server, "-command", command]
    if insecure:
        args.append("-insecure")
    return _run("flow-run", args)


@mcp.tool
def server_bootstrap_plan(server: str, public_key: str, minimal: bool = True, with_docker: bool = False) -> dict:
    """Create and persist a server bootstrap plan without contacting the VPS."""
    args = ["-server", server, "-public-key", public_key]
    if minimal:
        args.append("-minimal")
    if with_docker:
        args.append("-with-docker")
    args.append("plan")
    return _run("flow-bootstrap", args)


@mcp.tool
def server_bootstrap_apply(
    server: str,
    public_key: str,
    minimal: bool = True,
    with_docker: bool = False,
    insecure: bool = False,
) -> dict:
    """Apply an explicitly authorized server bootstrap and persist its logs."""
    args = ["-server", server, "-public-key", public_key]
    if minimal:
        args.append("-minimal")
    if with_docker:
        args.append("-with-docker")
    if insecure:
        args.append("-insecure")
    args.append("apply")
    return _run("flow-bootstrap", args, timeout=1800.0)


@mcp.tool
def site_ssl_plan(
    server: str,
    domain: str,
    email: str,
    upstream: str = "http://127.0.0.1:3000",
    web_root: str = "",
    aliases: list[str] | None = None,
) -> dict:
    """Create and persist an HTTPS nginx/ACME plan without contacting the VPS."""
    args = ["-server", server, "-domain", domain, "-email", email, "-upstream", upstream]
    for alias in aliases or []:
        args.extend(["-alias", alias])
    if web_root:
        args.extend(["-web-root", web_root])
    args.append("plan")
    return _run("flow-site-ssl", args)


@mcp.tool
def site_ssl_apply(
    server: str,
    domain: str,
    email: str,
    upstream: str = "http://127.0.0.1:3000",
    web_root: str = "",
    aliases: list[str] | None = None,
    insecure: bool = False,
) -> dict:
    """Apply an explicitly authorized HTTPS site plan and persist its logs."""
    args = ["-server", server, "-domain", domain, "-email", email, "-upstream", upstream]
    for alias in aliases or []:
        args.extend(["-alias", alias])
    if web_root:
        args.extend(["-web-root", web_root])
    if insecure:
        args.append("-insecure")
    args.append("apply")
    return _run("flow-site-ssl", args, timeout=1800.0)


@mcp.tool
def run_logs(run_id: int) -> dict:
    """Read the persisted scripts, statuses, stdout, and stderr for a FLOW run."""
    return _run("flow-db", ["run-show", str(run_id)])


if __name__ == "__main__":
    mcp.run(transport="stdio")
