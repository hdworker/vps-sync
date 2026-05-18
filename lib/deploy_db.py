#!/usr/bin/env python3
"""Deploy database module - handles project deployment info storage

Deep module: hides sqlite3 implementation behind simple CLI interface.
Usage: deploy_db.py <command> [args]
  get <project>     - Get project info as JSON
  set '<json>'      - Save project info from JSON
  list              - List all projects
"""

import sqlite3
import json
import sys
import os
from pathlib import Path

DB_PATH = Path.home() / ".vps-sync" / "deploy.db"


def init_db():
    """Initialize database with schema if not exists"""
    conn = sqlite3.connect(DB_PATH)
    conn.execute('''
        CREATE TABLE IF NOT EXISTS projects (
            name TEXT PRIMARY KEY,
            domain TEXT,
            internal_port INTEGER,
            external_port INTEGER,
            protocol TEXT,
            container_name TEXT,
            notes TEXT,
            created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
            updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
        )
    ''')
    conn.commit()
    conn.close()


def get_project(name):
    """Get project info by name, returns dict or None"""
    conn = sqlite3.connect(DB_PATH)
    conn.row_factory = sqlite3.Row
    cursor = conn.execute('SELECT * FROM projects WHERE name = ?', (name,))
    row = cursor.fetchone()
    conn.close()
    return dict(row) if row else None


def set_project(data):
    """Save or update project info from dict"""
    conn = sqlite3.connect(DB_PATH)
    conn.execute('''
        INSERT INTO projects (name, domain, internal_port, external_port, protocol, container_name, notes)
        VALUES (:name, :domain, :internal_port, :external_port, :protocol, :container_name, :notes)
        ON CONFLICT(name) DO UPDATE SET
            domain=excluded.domain,
            internal_port=excluded.internal_port,
            external_port=excluded.external_port,
            protocol=excluded.protocol,
            container_name=excluded.container_name,
            notes=excluded.notes,
            updated_at=CURRENT_TIMESTAMP
    ''', data)
    conn.commit()
    conn.close()
    return "saved"


def list_projects():
    """List all projects, returns list of tuples"""
    conn = sqlite3.connect(DB_PATH)
    conn.row_factory = sqlite3.Row
    rows = conn.execute(
        'SELECT name, domain, external_port, protocol FROM projects ORDER BY name'
    ).fetchall()
    conn.close()
    return rows


def main():
    if len(sys.argv) < 2:
        print("Usage: deploy_db.py <get|set|list> [args]", file=sys.stderr)
        sys.exit(1)
    
    command = sys.argv[1]
    
    # Ensure DB exists
    DB_PATH.parent.mkdir(parents=True, exist_ok=True)
    init_db()
    
    if command == "get":
        if len(sys.argv) < 3:
            print("Usage: deploy_db.py get <project>", file=sys.stderr)
            sys.exit(1)
        project = sys.argv[2]
        result = get_project(project)
        print(json.dumps(result) if result else "null")
    
    elif command == "set":
        if len(sys.argv) < 3:
            print("Usage: deploy_db.py set '<json>'", file=sys.stderr)
            sys.exit(1)
        data = json.loads(sys.argv[2])
        result = set_project(data)
        print(result)
    
    elif command == "list":
        rows = list_projects()
        for r in rows:
            print(f"{r['name']:20} {r['domain'] or '-':25} port={r['external_port'] or '-'}  {r['protocol']}")
    
    else:
        print(f"Unknown command: {command}", file=sys.stderr)
        print("Usage: deploy_db.py <get|set|list> [args]", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
