# FLOW MCP

This is a thin MCP Adapter over the native Go FLOW binaries. It does not
implement SSH, Bash, secrets, or persistence itself.

## Run

From the repository root:

```powershell
python .\mcp\flow_server.py
```

Optional environment variables:

```powershell
$env:FLOW_ROOT = "C:\Code\.vps-sync"
$env:FLOW_DB = "C:\Code\.vps-sync\flow.db"
```

The MCP server exposes `server_list`, `server_check`,
`server_bootstrap_plan`, `server_bootstrap_apply`, `site_ssl_plan`,
`site_ssl_apply`, and `run_logs`.

`server_bootstrap_apply` is mutating and must be called only after an explicit
user authorization. The `insecure` option is exposed only as an explicit
argument and should be removed after the host key is trusted.
