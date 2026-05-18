#!/bin/bash
# deploy helper — thin adapter that calls deploy_db.py
# All database logic moved to lib/deploy_db.py for testability

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
python3 "$SCRIPT_DIR/lib/deploy_db.py" "$@"
