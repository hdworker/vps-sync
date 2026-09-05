package flow

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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

// Project is the repository-level deployment identity. Secrets do not belong
// in VariablesJSON; they are resolved from external secret_ref values.
type Project struct {
	ID             int64
	Name           string
	Repository     string
	RemotePath     string
	DeployTemplate string
	VariablesJSON  string
}

// ProjectTarget binds a project to one server and environment.
type ProjectTarget struct {
	ID            int64
	ProjectID     int64
	Project       string
	ServerID      int64
	Server        string
	Environment   string
	RemotePath    string
	VariablesJSON string
}

// Template is a named, reviewed Bash deployment body. It must not contain
// secret values; secrets are resolved separately by the deployment adapter.
type Template struct {
	ID   int64
	Name string
	Body string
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
	project_id INTEGER NOT NULL REFERENCES projects(id),
	server_id INTEGER NOT NULL REFERENCES servers(id),
	status TEXT NOT NULL,
	command TEXT,
	started_at TEXT,
	finished_at TEXT,
	output TEXT
);
CREATE TABLE IF NOT EXISTS project_targets (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES projects(id),
	server_id INTEGER NOT NULL REFERENCES servers(id),
	environment TEXT NOT NULL DEFAULT 'production',
	remote_path TEXT,
	variables_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(project_id, environment)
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

func (s *Store) UpsertProject(project Project) error {
	if project.Name == "" {
		return fmt.Errorf("project name is required")
	}
	if project.VariablesJSON == "" {
		project.VariablesJSON = "{}"
	}
	_, err := s.db.Exec(`
INSERT INTO projects (name, repository, remote_path, deploy_template, variables_json)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(name) DO UPDATE SET
repository=excluded.repository, remote_path=excluded.remote_path,
deploy_template=excluded.deploy_template, variables_json=excluded.variables_json,
updated_at=CURRENT_TIMESTAMP`, project.Name, project.Repository, project.RemotePath,
		project.DeployTemplate, project.VariablesJSON)
	if err != nil {
		return fmt.Errorf("save project: %w", err)
	}
	return nil
}

func (s *Store) ListProjects() ([]Project, error) {
	rows, err := s.db.Query(`SELECT id, name, COALESCE(repository, ''),
COALESCE(remote_path, ''), COALESCE(deploy_template, ''), variables_json
FROM projects ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()
	var result []Project
	for rows.Next() {
		var project Project
		if err := rows.Scan(&project.ID, &project.Name, &project.Repository,
			&project.RemotePath, &project.DeployTemplate, &project.VariablesJSON); err != nil {
			return nil, fmt.Errorf("read project: %w", err)
		}
		result = append(result, project)
	}
	return result, rows.Err()
}

func (s *Store) GetProject(name string) (Project, error) {
	var project Project
	err := s.db.QueryRow(`SELECT id, name, COALESCE(repository, ''),
COALESCE(remote_path, ''), COALESCE(deploy_template, ''), variables_json
FROM projects WHERE name = ?`, name).Scan(&project.ID, &project.Name,
		&project.Repository, &project.RemotePath, &project.DeployTemplate,
		&project.VariablesJSON)
	if err == sql.ErrNoRows {
		return Project{}, fmt.Errorf("project %q not found", name)
	}
	if err != nil {
		return Project{}, fmt.Errorf("get project: %w", err)
	}
	return project, nil
}

func (s *Store) FindProjectByRepository(repository string) (Project, error) {
	var project Project
	err := s.db.QueryRow(`SELECT id, name, COALESCE(repository, ''),
COALESCE(remote_path, ''), COALESCE(deploy_template, ''), variables_json
FROM projects WHERE repository = ?`, repository).Scan(&project.ID, &project.Name,
		&project.Repository, &project.RemotePath, &project.DeployTemplate,
		&project.VariablesJSON)
	if err == sql.ErrNoRows {
		return Project{}, fmt.Errorf("project with repository %q not found", repository)
	}
	if err != nil {
		return Project{}, fmt.Errorf("find project by repository: %w", err)
	}
	return project, nil
}

func (s *Store) UpsertProjectTarget(target ProjectTarget) error {
	if target.ProjectID == 0 || target.ServerID == 0 {
		return fmt.Errorf("project and server are required")
	}
	if target.Environment == "" {
		target.Environment = "production"
	}
	if target.VariablesJSON == "" {
		target.VariablesJSON = "{}"
	}
	_, err := s.db.Exec(`
INSERT INTO project_targets (project_id, server_id, environment, remote_path, variables_json)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(project_id, environment) DO UPDATE SET
server_id=excluded.server_id, remote_path=excluded.remote_path,
variables_json=excluded.variables_json, updated_at=CURRENT_TIMESTAMP`,
		target.ProjectID, target.ServerID, target.Environment, target.RemotePath,
		target.VariablesJSON)
	if err != nil {
		return fmt.Errorf("save project target: %w", err)
	}
	return nil
}

func (s *Store) ListProjectTargets(projectName, environment string) ([]ProjectTarget, error) {
	query := `SELECT t.id, t.project_id, p.name, t.server_id, s.name,
t.environment, COALESCE(t.remote_path, ''), t.variables_json
FROM project_targets t JOIN projects p ON p.id = t.project_id
JOIN servers s ON s.id = t.server_id`
	args := []any{}
	conditions := []string{}
	if projectName != "" {
		conditions = append(conditions, "p.name = ?")
		args = append(args, projectName)
	}
	if environment != "" {
		conditions = append(conditions, "t.environment = ?")
		args = append(args, environment)
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY p.name, t.environment"
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list project targets: %w", err)
	}
	defer rows.Close()
	var result []ProjectTarget
	for rows.Next() {
		var target ProjectTarget
		if err := rows.Scan(&target.ID, &target.ProjectID, &target.Project,
			&target.ServerID, &target.Server, &target.Environment,
			&target.RemotePath, &target.VariablesJSON); err != nil {
			return nil, fmt.Errorf("read project target: %w", err)
		}
		result = append(result, target)
	}
	return result, rows.Err()
}

func (s *Store) GetProjectTarget(projectID int64, serverName, environment string) (ProjectTarget, error) {
	var target ProjectTarget
	err := s.db.QueryRow(`SELECT t.id, t.project_id, p.name, t.server_id, s.name,
t.environment, COALESCE(t.remote_path, ''), t.variables_json
FROM project_targets t JOIN projects p ON p.id = t.project_id
JOIN servers s ON s.id = t.server_id
WHERE t.project_id = ? AND s.name = ? AND t.environment = ?`, projectID,
		serverName, environment).Scan(&target.ID, &target.ProjectID, &target.Project,
		&target.ServerID, &target.Server, &target.Environment, &target.RemotePath,
		&target.VariablesJSON)
	if err == sql.ErrNoRows {
		return ProjectTarget{}, fmt.Errorf("target for project %d, server %q and environment %q not found", projectID, serverName, environment)
	}
	if err != nil {
		return ProjectTarget{}, fmt.Errorf("get project target: %w", err)
	}
	return target, nil
}

func (s *Store) UpsertTemplate(template Template) error {
	if template.Name == "" || template.Body == "" {
		return fmt.Errorf("template name and body are required")
	}
	_, err := s.db.Exec(`
INSERT INTO templates (name, body) VALUES (?, ?)
ON CONFLICT(name) DO UPDATE SET body=excluded.body, updated_at=CURRENT_TIMESTAMP`,
		template.Name, template.Body)
	if err != nil {
		return fmt.Errorf("save template: %w", err)
	}
	return nil
}

func (s *Store) ListTemplates() ([]Template, error) {
	rows, err := s.db.Query(`SELECT id, name, body FROM templates ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	defer rows.Close()
	var result []Template
	for rows.Next() {
		var template Template
		if err := rows.Scan(&template.ID, &template.Name, &template.Body); err != nil {
			return nil, fmt.Errorf("read template: %w", err)
		}
		result = append(result, template)
	}
	return result, rows.Err()
}

func (s *Store) GetTemplate(name string) (Template, error) {
	var template Template
	err := s.db.QueryRow(`SELECT id, name, body FROM templates WHERE name = ?`, name).
		Scan(&template.ID, &template.Name, &template.Body)
	if err == sql.ErrNoRows {
		return Template{}, fmt.Errorf("template %q not found", name)
	}
	if err != nil {
		return Template{}, fmt.Errorf("get template: %w", err)
	}
	return template, nil
}
