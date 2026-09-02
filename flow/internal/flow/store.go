package flow

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Server contains connection metadata. SecretValue is deliberately not part
// of this model: credentials live in a local SecretStore/config reference.
type Server struct {
	ID         int64
	Name       string
	Host       string
	Port       string
	User       string
	AuthMethod string
	KeyPath    string
	KnownHosts string
	SecretRef  string
}

type Store struct {
	db *sql.DB
}

type FlowRun struct {
	ID         int64
	ServerID   int64
	Server     string
	Kind       string
	Status     string
	Config     string
	StartedAt  string
	FinishedAt string
}

type FlowStep struct {
	ID       int64
	RunID    int64
	Position int
	Name     string
	Script   string
	Status   string
	Stdout   string
	Stderr   string
}

func DefaultStorePath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".vps-sync", "flow.db")
}

func OpenStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create store directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	db.SetMaxOpenConns(1)
	store := &Store{db: db}
	if err := store.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS servers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	host TEXT NOT NULL,
	port TEXT NOT NULL DEFAULT '22',
	user TEXT NOT NULL,
	auth_method TEXT NOT NULL DEFAULT 'key',
	key_path TEXT,
	known_hosts TEXT,
	secret_ref TEXT,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS projects (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	repository TEXT,
	remote_path TEXT,
	deploy_template TEXT,
	variables_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS templates (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	body TEXT NOT NULL,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS deployments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES projects(tid),
	server_id INTEGER NOT NULL REFERENCES servers(tid),
	status TEXT NOT NULL,
	command TEXT,
	started_at TEXT,
	finished_at TEXT,
	output TEXT
);
CREATE TABLE IF NOT EXISTS flow_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	server_id INTEGER NOT NULL REFERENCES servers(id),
	kind TEXT NOT NULL,
	status TEXT NOT NULL,
	config_json TEXT NOT NULL,
	started_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	finished_at TEXT
);
CREATE TABLE IF NOT EXISTS flow_steps (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	run_id INTEGER NOT NULL REFERENCES flow_runs(id),
	position INTEGER NOT NULL,
	name TEXT NOT NULL,
	script TEXT NOT NULL,
	status TEXT NOT NULL,
	stdout TEXT NOT NULL DEFAULT '',
	stderr TEXT NOT NULL DEFAULT '',
	started_at TEXT,
	finished_at TEXT,
	UNIQUE(run_id, position)
);`)
	if err != nil {
		return fmt.Errorf("migrate store: %w", err)
	}
	return nil
}

func (s *Store) CreateFlowRun(serverID int64, kind, status, config string) (int64, error) {
	result, err := s.db.Exec(`INSERT INTO flow_runs (server_id, kind, status, config_json)
VALUES (?, ?, ?, ?)`, serverID, kind, status, config)
	if err != nil {
		return 0, fmt.Errorf("create flow run: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read flow run id: %w", err)
	}
	return id, nil
}

func (s *Store) CompleteFlowRun(runID int64, status string) error {
	_, err := s.db.Exec(`UPDATE flow_runs SET status = ?, finished_at = CURRENT_TIMESTAMP WHERE id = ?`, status, runID)
	if err != nil {
		return fmt.Errorf("complete flow run: %w", err)
	}
	return nil
}

func (s *Store) CreateFlowStep(step FlowStep) (int64, error) {
	result, err := s.db.Exec(`INSERT INTO flow_steps (run_id, position, name, script, status, started_at)
VALUES (?, ?, ?, ?, ?, CASE WHEN ? = 'running' THEN CURRENT_TIMESTAMP END)`,
		step.RunID, step.Position, step.Name, step.Script, step.Status, step.Status)
	if err != nil {
		return 0, fmt.Errorf("create flow step: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read flow step id: %w", err)
	}
	return id, nil
}

func (s *Store) CompleteFlowStep(stepID int64, status, stdout, stderr string) error {
	_, err := s.db.Exec(`UPDATE flow_steps
SET status = ?, stdout = ?, stderr = ?, finished_at = CURRENT_TIMESTAMP WHERE id = ?`,
		status, stdout, stderr, stepID)
	if err != nil {
		return fmt.Errorf("complete flow step: %w", err)
	}
	return nil
}

func (s *Store) ListFlowRuns() ([]FlowRun, error) {
	rows, err := s.db.Query(`SELECT r.id, r.server_id, s.name, r.kind, r.status,
r.config_json, r.started_at, COALESCE(r.finished_at, '')
FROM flow_runs r JOIN servers s ON s.id = r.server_id ORDER BY r.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list flow runs: %w", err)
	}
	defer rows.Close()
	var runs []FlowRun
	for rows.Next() {
		var run FlowRun
		if err := rows.Scan(&run.ID, &run.ServerID, &run.Server, &run.Kind, &run.Status, &run.Config, &run.StartedAt, &run.FinishedAt); err != nil {
			return nil, fmt.Errorf("read flow run: %w", err)
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (s *Store) GetFlowSteps(runID int64) ([]FlowStep, error) {
	rows, err := s.db.Query(`SELECT id, run_id, position, name, script, status, stdout, stderr
FROM flow_steps WHERE run_id = ? ORDER BY position`, runID)
	if err != nil {
		return nil, fmt.Errorf("list flow steps: %w", err)
	}
	defer rows.Close()
	var steps []FlowStep
	for rows.Next() {
		var step FlowStep
		if err := rows.Scan(&step.ID, &step.RunID, &step.Position, &step.Name, &step.Script, &step.Status, &step.Stdout, &step.Stderr); err != nil {
			return nil, fmt.Errorf("read flow step: %w", err)
		}
		steps = append(steps, step)
	}
	return steps, rows.Err()
}

func (s *Store) UpsertServer(server Server) error {
	if server.Name == "" || server.Host == "" || server.User == "" {
		return fmt.Errorf("server name, host and user are required")
	}
	if server.Port == "" {
		server.Port = "22"
	}
	if server.AuthMethod == "" {
		server.AuthMethod = "key"
	}
	_, err := s.db.Exec(`
INSERT INTO servers (name, host, port, user, auth_method, key_path, known_hosts, secret_ref)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(name) DO UPDATE SET
host=excluded.host, port=excluded.port, user=excluded.user,
auth_method=excluded.auth_method, key_path=excluded.key_path,
known_hosts=excluded.known_hosts, secret_ref=excluded.secret_ref,
updated_at=CURRENT_TIMESTAMP`, server.Name, server.Host, server.Port,
		server.User, server.AuthMethod, server.KeyPath, server.KnownHosts, server.SecretRef)
	if err != nil {
		return fmt.Errorf("save server: %w", err)
	}
	return nil
}

func (s *Store) ListServers() ([]Server, error) {
	rows, err := s.db.Query(`SELECT id, name, host, port, user, auth_method,
key_path, known_hosts, secret_ref FROM servers ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list servers: %w", err)
	}
	defer rows.Close()
	var result []Server
	for rows.Next() {
		var server Server
		if err := rows.Scan(&server.ID, &server.Name, &server.Host, &server.Port,
			&server.User, &server.AuthMethod, &server.KeyPath,
			&server.KnownHosts, &server.SecretRef); err != nil {
			return nil, fmt.Errorf("read server: %w", err)
		}
		result = append(result, server)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate servers: %w", err)
	}
	return result, nil
}

func (s *Store) GetServer(name string) (Server, error) {
	var server Server
	err := s.db.QueryRow(`SELECT id, name, host, port, user, auth_method,
key_path, known_hosts, secret_ref FROM servers WHERE name = ?`, name).Scan(
		&server.ID, &server.Name, &server.Host, &server.Port, &server.User,
		&server.AuthMethod, &server.KeyPath, &server.KnownHosts, &server.SecretRef)
	if err == sql.ErrNoRows {
		return Server{}, fmt.Errorf("server %q not found", name)
	}
	if err != nil {
		return Server{}, fmt.Errorf("get server: %w", err)
	}
	return server, nil
}
