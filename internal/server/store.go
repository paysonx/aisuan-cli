package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aisuan/internal/contract"

	_ "modernc.org/sqlite"
)

// ErrNotFound 表示请求的记录不存在。
var ErrNotFound = errors.New("记录不存在")

// Store 封装 SQLite（modernc.org/sqlite，纯 Go、CGO-free）持久层。
// 所有写操作串行执行（SetMaxOpenConns(1)），避免 SQLite 写锁竞争。
type Store struct {
	db      *sql.DB
	dataDir string
	reports string
	now     func() time.Time
}

// Node 是上报节点在服务器端的持久化视图。
type Node struct {
	MachineID string    `json:"machine_id"`
	Hostname  string    `json:"hostname"`
	IPs       []string  `json:"ips"`
	OS        string    `json:"os"`
	LastSeen  time.Time `json:"last_seen"`
	CreatedAt time.Time `json:"created_at"`
}

// Credentials 是节点 SSH 登录凭据（只存本地 sqlite，不随 API 返回明文）。
type Credentials struct {
	MachineID  string    `json:"machine_id"`
	Username   string    `json:"username"`
	AuthType   string    `json:"auth_type"` // password | key
	Password   string    `json:"-"`
	PrivateKey string    `json:"-"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// ExecResult 是一次 SSH 下发命令的执行结果。
type ExecResult struct {
	ID         int64     `json:"id"`
	MachineID  string    `json:"machine_id"`
	Cmd        string    `json:"cmd"`
	ExitCode   int       `json:"exit_code"`
	Stdout     string    `json:"stdout"`
	Stderr     string    `json:"stderr"`
	DurationMs int64     `json:"duration_ms"`
	CreatedAt  time.Time `json:"created_at"`
}

// Report 是归档的证据包元数据。
type Report struct {
	ID         int64           `json:"id"`
	MachineID  string          `json:"machine_id"`
	Filename   string          `json:"filename"`
	Size       int64           `json:"size"`
	UploadedAt time.Time       `json:"uploaded_at"`
	Manifest   json.RawMessage `json:"manifest,omitempty"`
	StoredPath string          `json:"-"`
}

const sqliteDSNParams = "_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_txlock=immediate"

// OpenStore 打开（必要时创建）dataDir 下的 SQLite 数据库。
// 数据目录权限强制 0700：凭据仅存本地 sqlite 文件。
func OpenStore(dataDir string) (*Store, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("data-dir 不能为空")
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("解析数据目录失败: %w", err)
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	if err := os.Chmod(abs, 0o700); err != nil {
		return nil, fmt.Errorf("设置数据目录权限失败: %w", err)
	}
	reportsDir := filepath.Join(abs, "reports")
	if err := os.MkdirAll(reportsDir, 0o700); err != nil {
		return nil, fmt.Errorf("创建报告归档目录失败: %w", err)
	}

	dbPath := filepath.Join(abs, "server.db")
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(dbPath)}
	dsn := u.String() + "?" + sqliteDSNParams
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("连接 SQLite 失败: %w", err)
	}
	s := &Store{db: db, dataDir: abs, reports: reportsDir, now: time.Now}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	// SQLite 主文件与 WAL 文件仅属主可读写。
	for _, f := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Stat(f); err == nil {
			_ = os.Chmod(f, 0o600)
		}
	}
	return s, nil
}

func (s *Store) DataDir() string    { return s.dataDir }
func (s *Store) ReportsDir() string { return s.reports }

// Close 关闭数据库连接。
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS nodes (
			machine_id TEXT PRIMARY KEY,
			hostname TEXT NOT NULL,
			ips TEXT NOT NULL,
			os TEXT NOT NULL,
			last_seen INTEGER NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS reports (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			machine_id TEXT NOT NULL,
			filename TEXT NOT NULL,
			size INTEGER NOT NULL,
			uploaded_at INTEGER NOT NULL,
			manifest TEXT NOT NULL,
			stored_path TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS ssh_credentials (
			machine_id TEXT PRIMARY KEY,
			username TEXT NOT NULL,
			auth_type TEXT NOT NULL,
			password TEXT NOT NULL,
			private_key TEXT NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS exec_results (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			machine_id TEXT NOT NULL,
			cmd TEXT NOT NULL,
			exit_code INTEGER NOT NULL,
			stdout TEXT NOT NULL,
			stderr TEXT NOT NULL,
			duration_ms INTEGER NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_exec_machine_created ON exec_results(machine_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_reports_uploaded ON reports(uploaded_at DESC)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS audit_log (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			actor TEXT NOT NULL,
			action TEXT NOT NULL,
			target TEXT NOT NULL DEFAULT '',
			machine_id TEXT NOT NULL DEFAULT '',
			detail TEXT NOT NULL DEFAULT '',
			result TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_log(created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS delivery_steps (
			machine_id TEXT NOT NULL,
			step TEXT NOT NULL,
			status TEXT NOT NULL,
			detail TEXT NOT NULL DEFAULT '',
			started_at INTEGER,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY(machine_id, step)
		)`,
		`CREATE TABLE IF NOT EXISTS tasks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			machine_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			status TEXT NOT NULL,
			remote_id TEXT NOT NULL DEFAULT '',
			log TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_machine_created ON tasks(machine_id, created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS delivery_reports (
			machine_id TEXT NOT NULL,
			step TEXT NOT NULL,
			report_json TEXT NOT NULL,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY(machine_id, step)
		)`,
		`CREATE TABLE IF NOT EXISTS presets (
			name TEXT PRIMARY KEY,
			profile TEXT NOT NULL,
			builtin INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("初始化数据库表失败: %w", err)
		}
	}
	// 旧库迁移：tasks 表补充结构化结果列。
	hasResult, err := s.tableHasColumn("tasks", "result_json")
	if err != nil {
		return err
	}
	if !hasResult {
		if _, err := s.db.Exec(`ALTER TABLE tasks ADD COLUMN result_json TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("迁移 tasks.result_json 失败: %w", err)
		}
	}
	return nil
}

func (s *Store) tableHasColumn(table, column string) (bool, error) {
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, fmt.Errorf("查询表结构失败: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid        int
			name, typ  string
			notNull    int
			defaultVal any
			pk         int
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultVal, &pk); err != nil {
			return false, fmt.Errorf("扫描表结构失败: %w", err)
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func unixNano(t time.Time) int64 { return t.UTC().UnixNano() }
func fromUnixNano(n int64) time.Time {
	return time.Unix(0, n).UTC()
}

// UpsertNode 幂等写入节点心跳：按 machine_id upsert，刷新 last_seen。
func (s *Store) UpsertNode(rep contract.NodeReport) error {
	return s.UpsertNodeAt(rep, s.now())
}

// UpsertNodeAt 同 UpsertNode，但使用调用方给定的时间戳（用于回填历史数据）。
func (s *Store) UpsertNodeAt(rep contract.NodeReport, at time.Time) error {
	if strings.TrimSpace(rep.MachineID) == "" {
		return errors.New("machine_id 不能为空")
	}
	ips := rep.IPs
	if ips == nil {
		ips = []string{}
	}
	ipsJSON, err := json.Marshal(ips)
	if err != nil {
		return fmt.Errorf("序列化 IP 列表失败: %w", err)
	}
	now := unixNano(at.UTC())
	_, err = s.db.Exec(`INSERT INTO nodes(machine_id, hostname, ips, os, last_seen, created_at)
		VALUES(?, ?, ?, ?, ?, ?)
		ON CONFLICT(machine_id) DO UPDATE SET
			hostname = excluded.hostname,
			ips = excluded.ips,
			os = excluded.os,
			last_seen = excluded.last_seen`,
		rep.MachineID, rep.Hostname, string(ipsJSON), rep.OS, now, now)
	if err != nil {
		return fmt.Errorf("写入节点失败: %w", err)
	}
	return nil
}

// ListNodes 返回全部节点，按最近心跳倒序。
func (s *Store) ListNodes() ([]Node, error) {
	rows, err := s.db.Query(`SELECT machine_id, hostname, ips, os, last_seen, created_at
		FROM nodes ORDER BY last_seen DESC, machine_id ASC`)
	if err != nil {
		return nil, fmt.Errorf("查询节点列表失败: %w", err)
	}
	defer rows.Close()
	nodes := make([]Node, 0)
	for rows.Next() {
		var n Node
		var ipsJSON string
		var lastSeen, createdAt int64
		if err := rows.Scan(&n.MachineID, &n.Hostname, &ipsJSON, &n.OS, &lastSeen, &createdAt); err != nil {
			return nil, fmt.Errorf("扫描节点失败: %w", err)
		}
		if err := json.Unmarshal([]byte(ipsJSON), &n.IPs); err != nil {
			n.IPs = []string{}
		}
		if n.IPs == nil {
			n.IPs = []string{}
		}
		n.LastSeen = fromUnixNano(lastSeen)
		n.CreatedAt = fromUnixNano(createdAt)
		nodes = append(nodes, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历节点失败: %w", err)
	}
	return nodes, nil
}

// GetNode 返回单个节点，不存在时返回 ErrNotFound。
func (s *Store) GetNode(machineID string) (Node, error) {
	var n Node
	var ipsJSON string
	var lastSeen, createdAt int64
	err := s.db.QueryRow(`SELECT machine_id, hostname, ips, os, last_seen, created_at
		FROM nodes WHERE machine_id = ?`, machineID).
		Scan(&n.MachineID, &n.Hostname, &ipsJSON, &n.OS, &lastSeen, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Node{}, ErrNotFound
	}
	if err != nil {
		return Node{}, fmt.Errorf("查询节点失败: %w", err)
	}
	if err := json.Unmarshal([]byte(ipsJSON), &n.IPs); err != nil || n.IPs == nil {
		n.IPs = []string{}
	}
	n.LastSeen = fromUnixNano(lastSeen)
	n.CreatedAt = fromUnixNano(createdAt)
	return n, nil
}

// SaveCredentials 按 machine_id upsert 节点 SSH 凭据。
func (s *Store) SaveCredentials(c Credentials) error {
	if strings.TrimSpace(c.MachineID) == "" {
		return errors.New("machine_id 不能为空")
	}
	now := unixNano(s.now())
	_, err := s.db.Exec(`INSERT INTO ssh_credentials(machine_id, username, auth_type, password, private_key, updated_at)
		VALUES(?, ?, ?, ?, ?, ?)
		ON CONFLICT(machine_id) DO UPDATE SET
			username = excluded.username,
			auth_type = excluded.auth_type,
			password = excluded.password,
			private_key = excluded.private_key,
			updated_at = excluded.updated_at`,
		c.MachineID, c.Username, c.AuthType, c.Password, c.PrivateKey, now)
	if err != nil {
		return fmt.Errorf("保存凭据失败: %w", err)
	}
	return nil
}

// GetCredentials 返回节点的 SSH 凭据，不存在时返回 ErrNotFound。
func (s *Store) GetCredentials(machineID string) (Credentials, error) {
	var c Credentials
	var updatedAt int64
	err := s.db.QueryRow(`SELECT machine_id, username, auth_type, password, private_key, updated_at
		FROM ssh_credentials WHERE machine_id = ?`, machineID).
		Scan(&c.MachineID, &c.Username, &c.AuthType, &c.Password, &c.PrivateKey, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Credentials{}, ErrNotFound
	}
	if err != nil {
		return Credentials{}, fmt.Errorf("查询凭据失败: %w", err)
	}
	c.UpdatedAt = fromUnixNano(updatedAt)
	return c, nil
}

// SaveExecResult 持久化一次 SSH 命令执行结果。
func (s *Store) SaveExecResult(machineID, cmd string, exitCode int, stdout, stderr string, durationMs int64) (ExecResult, error) {
	return s.SaveExecResultAt(machineID, cmd, exitCode, stdout, stderr, durationMs, s.now().UTC())
}

// SaveExecResultAt 同 SaveExecResult，但使用指定时间戳（用于回填历史数据）。
func (s *Store) SaveExecResultAt(machineID, cmd string, exitCode int, stdout, stderr string, durationMs int64, at time.Time) (ExecResult, error) {
	now := at.UTC()
	res, err := s.db.Exec(`INSERT INTO exec_results(machine_id, cmd, exit_code, stdout, stderr, duration_ms, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?)`, machineID, cmd, exitCode, stdout, stderr, durationMs, unixNano(now))
	if err != nil {
		return ExecResult{}, fmt.Errorf("保存执行结果失败: %w", err)
	}
	id, _ := res.LastInsertId()
	return ExecResult{
		ID: id, MachineID: machineID, Cmd: cmd, ExitCode: exitCode,
		Stdout: stdout, Stderr: stderr, DurationMs: durationMs, CreatedAt: now,
	}, nil
}

// GetExecResult 返回单条执行历史，不存在时返回 ErrNotFound。
func (s *Store) GetExecResult(id int64) (ExecResult, error) {
	var r ExecResult
	var created int64
	err := s.db.QueryRow(`SELECT id, machine_id, cmd, exit_code, stdout, stderr, duration_ms, created_at
		FROM exec_results WHERE id = ?`, id).
		Scan(&r.ID, &r.MachineID, &r.Cmd, &r.ExitCode, &r.Stdout, &r.Stderr, &r.DurationMs, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return ExecResult{}, ErrNotFound
	}
	if err != nil {
		return ExecResult{}, fmt.Errorf("查询执行历史失败：%w", err)
	}
	r.CreatedAt = fromUnixNano(created)
	return r, nil
}

// DeleteExecResult 删除单条执行历史，不存在时返回 ErrNotFound。
func (s *Store) DeleteExecResult(id int64) error {
	res, err := s.db.Exec(`DELETE FROM exec_results WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("删除执行历史失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("删除执行历史失败: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListExecResults 返回某节点最近 limit 条执行历史（最新在前）。
func (s *Store) ListExecResults(machineID string, limit int) ([]ExecResult, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(`SELECT id, machine_id, cmd, exit_code, stdout, stderr, duration_ms, created_at
		FROM exec_results WHERE machine_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, machineID, limit)
	if err != nil {
		return nil, fmt.Errorf("查询执行历史失败: %w", err)
	}
	defer rows.Close()
	out := make([]ExecResult, 0)
	for rows.Next() {
		var r ExecResult
		var created int64
		if err := rows.Scan(&r.ID, &r.MachineID, &r.Cmd, &r.ExitCode, &r.Stdout, &r.Stderr, &r.DurationMs, &created); err != nil {
			return nil, fmt.Errorf("扫描执行历史失败: %w", err)
		}
		r.CreatedAt = fromUnixNano(created)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListAllExecResults 返回全局最近 limit 条执行历史（跨节点，最新在前），供演示版任务管理视图使用。
func (s *Store) ListAllExecResults(limit int) ([]ExecResult, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT id, machine_id, cmd, exit_code, stdout, stderr, duration_ms, created_at
		FROM exec_results ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询执行历史失败: %w", err)
	}
	defer rows.Close()
	out := make([]ExecResult, 0)
	for rows.Next() {
		var r ExecResult
		var created int64
		if err := rows.Scan(&r.ID, &r.MachineID, &r.Cmd, &r.ExitCode, &r.Stdout, &r.Stderr, &r.DurationMs, &created); err != nil {
			return nil, fmt.Errorf("扫描执行历史失败: %w", err)
		}
		r.CreatedAt = fromUnixNano(created)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveReport 写入报告归档元数据。
func (s *Store) SaveReport(machineID, filename string, size int64, manifest []byte, storedPath string) (Report, error) {
	return s.SaveReportAt(machineID, filename, size, manifest, storedPath, s.now().UTC())
}

// SaveReportAt 同 SaveReport，但使用指定时间戳（用于回填历史数据）。
func (s *Store) SaveReportAt(machineID, filename string, size int64, manifest []byte, storedPath string, at time.Time) (Report, error) {
	if strings.TrimSpace(machineID) == "" {
		return Report{}, errors.New("machine_id 不能为空")
	}
	if len(manifest) == 0 {
		manifest = []byte(`{}`)
	}
	now := at.UTC()
	res, err := s.db.Exec(`INSERT INTO reports(machine_id, filename, size, uploaded_at, manifest, stored_path)
		VALUES(?, ?, ?, ?, ?, ?)`, machineID, filename, size, unixNano(now), string(manifest), storedPath)
	if err != nil {
		return Report{}, fmt.Errorf("保存报告失败: %w", err)
	}
	id, _ := res.LastInsertId()
	return Report{
		ID: id, MachineID: machineID, Filename: filename, Size: size,
		UploadedAt: now, Manifest: append(json.RawMessage(nil), manifest...), StoredPath: storedPath,
	}, nil
}

// ListReports 返回全部报告，最新在前。
func (s *Store) ListReports() ([]Report, error) {
	return s.queryReports(`SELECT id, machine_id, filename, size, uploaded_at, manifest, stored_path
		FROM reports ORDER BY uploaded_at DESC, id DESC LIMIT ?`, 100)
}

// RecentReports 返回某节点最近 limit 条报告。
func (s *Store) RecentReports(machineID string, limit int) ([]Report, error) {
	if limit <= 0 {
		limit = 5
	}
	return s.queryReports(`SELECT id, machine_id, filename, size, uploaded_at, manifest, stored_path
		FROM reports WHERE machine_id = ? ORDER BY uploaded_at DESC, id DESC LIMIT ?`, machineID, limit)
}

func (s *Store) queryReports(query string, args ...any) ([]Report, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询报告失败: %w", err)
	}
	defer rows.Close()
	out := make([]Report, 0)
	for rows.Next() {
		var r Report
		var uploaded int64
		var manifest string
		if err := rows.Scan(&r.ID, &r.MachineID, &r.Filename, &r.Size, &uploaded, &manifest, &r.StoredPath); err != nil {
			return nil, fmt.Errorf("扫描报告失败: %w", err)
		}
		r.UploadedAt = fromUnixNano(uploaded)
		r.Manifest = json.RawMessage(manifest)
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetReport 返回单个报告，不存在时返回 ErrNotFound。
func (s *Store) GetReport(id int64) (Report, error) {
	var r Report
	var uploaded int64
	var manifest string
	err := s.db.QueryRow(`SELECT id, machine_id, filename, size, uploaded_at, manifest, stored_path
		FROM reports WHERE id = ?`, id).
		Scan(&r.ID, &r.MachineID, &r.Filename, &r.Size, &uploaded, &manifest, &r.StoredPath)
	if errors.Is(err, sql.ErrNoRows) {
		return Report{}, ErrNotFound
	}
	if err != nil {
		return Report{}, fmt.Errorf("查询报告失败: %w", err)
	}
	r.UploadedAt = fromUnixNano(uploaded)
	r.Manifest = json.RawMessage(manifest)
	return r, nil
}

// DeleteReport 删除单条报告元数据，不存在时返回 ErrNotFound。
func (s *Store) DeleteReport(id int64) error {
	res, err := s.db.Exec(`DELETE FROM reports WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("删除报告失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("删除报告失败: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteNode 删除节点及其凭据（同一事务）；执行历史与报告保留。
// 节点不存在时返回 ErrNotFound。
func (s *Store) DeleteNode(machineID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("开启事务失败：%w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM ssh_credentials WHERE machine_id = ?`, machineID); err != nil {
		return fmt.Errorf("删除节点凭据失败：%w", err)
	}
	res, err := tx.Exec(`DELETE FROM nodes WHERE machine_id = ?`, machineID)
	if err != nil {
		return fmt.Errorf("删除节点失败：%w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("删除节点失败：%w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交删除节点事务失败：%w", err)
	}
	return nil
}

// GetSetting 读取系统设置项，不存在时返回 ErrNotFound。
func (s *Store) GetSetting(key string) (string, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("查询设置失败：%w", err)
	}
	return value, nil
}

// SetSetting 写入或覆盖系统设置项。
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings(key, value, updated_at) VALUES(?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, unixNano(s.now()))
	if err != nil {
		return fmt.Errorf("保存设置失败：%w", err)
	}
	return nil
}

// ---- 角色与账号 ----

// Role 是 Web 平台账号角色。
type Role string

const (
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleReviewer Role = "reviewer"
	RoleViewer   Role = "viewer"
)

// User 是平台账号（PasswordHash 永不随 JSON 返回）。
type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	Role         Role      `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

const userColumns = `id, username, password_hash, role, created_at, updated_at`

func scanUser(row *sql.Row) (User, error) {
	var u User
	var role string
	var created, updated int64
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &role, &created, &updated); err != nil {
		return User{}, err
	}
	u.Role = Role(role)
	u.CreatedAt = fromUnixNano(created)
	u.UpdatedAt = fromUnixNano(updated)
	return u, nil
}

// CreateUser 新建账号，用户名重复时返回错误。
func (s *Store) CreateUser(username, passwordHash string, role Role) (User, error) {
	if strings.TrimSpace(username) == "" {
		return User{}, errors.New("username 不能为空")
	}
	if strings.TrimSpace(passwordHash) == "" {
		return User{}, errors.New("password_hash 不能为空")
	}
	if strings.TrimSpace(string(role)) == "" {
		return User{}, errors.New("role 不能为空")
	}
	now := s.now().UTC()
	res, err := s.db.Exec(`INSERT INTO users(username, password_hash, role, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?)`,
		username, passwordHash, string(role), unixNano(now), unixNano(now))
	if err != nil {
		return User{}, fmt.Errorf("创建用户失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, fmt.Errorf("创建用户失败: %w", err)
	}
	return User{
		ID: id, Username: username, PasswordHash: passwordHash, Role: role,
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

// ListUsers 返回全部账号，按 id 升序。
func (s *Store) ListUsers() ([]User, error) {
	rows, err := s.db.Query(`SELECT ` + userColumns + ` FROM users ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("查询用户列表失败: %w", err)
	}
	defer rows.Close()
	out := make([]User, 0)
	for rows.Next() {
		var u User
		var role string
		var created, updated int64
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &role, &created, &updated); err != nil {
			return nil, fmt.Errorf("扫描用户失败: %w", err)
		}
		u.Role = Role(role)
		u.CreatedAt = fromUnixNano(created)
		u.UpdatedAt = fromUnixNano(updated)
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历用户失败: %w", err)
	}
	return out, nil
}

// GetUserByUsername 按用户名查询账号，不存在时返回 ErrNotFound。
func (s *Store) GetUserByUsername(username string) (User, error) {
	u, err := scanUser(s.db.QueryRow(`SELECT `+userColumns+` FROM users WHERE username = ?`, username))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("查询用户失败: %w", err)
	}
	return u, nil
}

// GetUser 按 id 查询账号，不存在时返回 ErrNotFound。
func (s *Store) GetUser(id int64) (User, error) {
	u, err := scanUser(s.db.QueryRow(`SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("查询用户失败: %w", err)
	}
	return u, nil
}

// UpdateUser 更新密码哈希与/或角色（nil 表示保持不变），不存在时返回 ErrNotFound。
func (s *Store) UpdateUser(id int64, passwordHash *string, role *Role) (User, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return User{}, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	u, err := scanUser(tx.QueryRow(`SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("查询用户失败: %w", err)
	}
	if passwordHash != nil {
		if strings.TrimSpace(*passwordHash) == "" {
			return User{}, errors.New("password_hash 不能为空")
		}
		u.PasswordHash = *passwordHash
	}
	if role != nil {
		if strings.TrimSpace(string(*role)) == "" {
			return User{}, errors.New("role 不能为空")
		}
		u.Role = *role
	}
	now := s.now().UTC()
	if _, err := tx.Exec(`UPDATE users SET password_hash = ?, role = ?, updated_at = ? WHERE id = ?`,
		u.PasswordHash, string(u.Role), unixNano(now), id); err != nil {
		return User{}, fmt.Errorf("更新用户失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("提交更新用户事务失败: %w", err)
	}
	u.UpdatedAt = now
	return u, nil
}

// DeleteUser 删除账号，不存在时返回 ErrNotFound。
func (s *Store) DeleteUser(id int64) error {
	res, err := s.db.Exec(`DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("删除用户失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("删除用户失败: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- 审计日志（只追加，不提供删改方法） ----

const auditColumns = `id, actor, action, target, machine_id, detail, result, created_at`

// AuditEntry 是一条审计记录（只追加、不可改不可删）。
type AuditEntry struct {
	ID        int64     `json:"id"`
	Actor     string    `json:"actor"`
	Action    string    `json:"action"`
	Target    string    `json:"target,omitempty"`
	MachineID string    `json:"machine_id,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	Result    string    `json:"result,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// AppendAudit 追加一条审计记录，时间戳由 Store 生成。
func (s *Store) AppendAudit(e AuditEntry) (AuditEntry, error) {
	if strings.TrimSpace(e.Actor) == "" {
		return AuditEntry{}, errors.New("actor 不能为空")
	}
	if strings.TrimSpace(e.Action) == "" {
		return AuditEntry{}, errors.New("action 不能为空")
	}
	now := s.now().UTC()
	res, err := s.db.Exec(`INSERT INTO audit_log(actor, action, target, machine_id, detail, result, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?)`,
		e.Actor, e.Action, e.Target, e.MachineID, e.Detail, e.Result, unixNano(now))
	if err != nil {
		return AuditEntry{}, fmt.Errorf("写入审计日志失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return AuditEntry{}, fmt.Errorf("写入审计日志失败: %w", err)
	}
	e.ID = id
	e.CreatedAt = now
	return e, nil
}

// ListAudit 按时间倒序返回审计记录；actor/action 非空时精确过滤。
func (s *Store) ListAudit(limit int, actor, action string) ([]AuditEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	query := `SELECT ` + auditColumns + ` FROM audit_log`
	conds := make([]string, 0, 2)
	args := make([]any, 0, 3)
	if actor != "" {
		conds = append(conds, "actor = ?")
		args = append(args, actor)
	}
	if action != "" {
		conds = append(conds, "action = ?")
		args = append(args, action)
	}
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询审计日志失败: %w", err)
	}
	defer rows.Close()
	out := make([]AuditEntry, 0)
	for rows.Next() {
		var e AuditEntry
		var created int64
		if err := rows.Scan(&e.ID, &e.Actor, &e.Action, &e.Target, &e.MachineID, &e.Detail, &e.Result, &created); err != nil {
			return nil, fmt.Errorf("扫描审计日志失败: %w", err)
		}
		e.CreatedAt = fromUnixNano(created)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历审计日志失败: %w", err)
	}
	return out, nil
}

// ---- 交付六步状态 ----

// DeliveryStep 是交付流程的步骤标识。
type DeliveryStep string

const (
	StepPrecheck      DeliveryStep = "precheck"
	StepCollect       DeliveryStep = "collect"
	StepStressPlan    DeliveryStep = "stress-plan"
	StepStress        DeliveryStep = "stress"
	StepSecondCollect DeliveryStep = "second-collect"
	StepReview        DeliveryStep = "review"
)

// StepStatus 是交付步骤状态。
type StepStatus string

const (
	StepPending        StepStatus = "pending"
	StepRunning        StepStatus = "running"
	StepSuccess        StepStatus = "success"
	StepPartialSuccess StepStatus = "partial_success"
	StepFailed         StepStatus = "failed"
	// StepReviewPending 仅用于 review 步：待人工复核。
	// 契约 §3 中该常量与 DeliveryStep StepReview 同名，Go 不允许同包重名，
	// 故步骤常量保留 StepReview，状态常量命名为 StepReviewPending（取值仍为 "review"）。
	StepReviewPending StepStatus = "review"
)

// DeliveryStepState 是某台机器某一步的持久化状态。
type DeliveryStepState struct {
	MachineID string       `json:"machine_id"`
	Step      DeliveryStep `json:"step"`
	Status    StepStatus   `json:"status"`
	Detail    string       `json:"detail,omitempty"`
	StartedAt *time.Time   `json:"started_at,omitempty"`
	UpdatedAt time.Time    `json:"updated_at"`
}

// UpsertStep 按 (machine_id, step) 写入或覆盖步骤状态。
// StartedAt 为空时保留已记录的开始时间；UpdatedAt 由 Store 生成。
func (s *Store) UpsertStep(state DeliveryStepState) error {
	if strings.TrimSpace(state.MachineID) == "" {
		return errors.New("machine_id 不能为空")
	}
	if strings.TrimSpace(string(state.Step)) == "" {
		return errors.New("step 不能为空")
	}
	status := state.Status
	if strings.TrimSpace(string(status)) == "" {
		status = StepPending
	}
	var startedAt any
	if state.StartedAt != nil {
		startedAt = unixNano(state.StartedAt.UTC())
	}
	updated := s.now().UTC()
	_, err := s.db.Exec(`INSERT INTO delivery_steps(machine_id, step, status, detail, started_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?)
		ON CONFLICT(machine_id, step) DO UPDATE SET
			status = excluded.status,
			detail = excluded.detail,
			started_at = COALESCE(excluded.started_at, delivery_steps.started_at),
			updated_at = excluded.updated_at`,
		state.MachineID, string(state.Step), string(status), state.Detail, startedAt, unixNano(updated))
	if err != nil {
		return fmt.Errorf("保存交付步骤失败: %w", err)
	}
	return nil
}

func scanStep(scanner interface{ Scan(...any) error }) (DeliveryStepState, error) {
	var st DeliveryStepState
	var step, status string
	var started sql.NullInt64
	var updated int64
	if err := scanner.Scan(&st.MachineID, &step, &status, &st.Detail, &started, &updated); err != nil {
		return DeliveryStepState{}, err
	}
	st.Step = DeliveryStep(step)
	st.Status = StepStatus(status)
	if started.Valid {
		t := fromUnixNano(started.Int64)
		st.StartedAt = &t
	}
	st.UpdatedAt = fromUnixNano(updated)
	return st, nil
}

// GetStep 查询某台机器的某一步，不存在时返回 ErrNotFound。
func (s *Store) GetStep(machineID string, step DeliveryStep) (DeliveryStepState, error) {
	st, err := scanStep(s.db.QueryRow(`SELECT machine_id, step, status, detail, started_at, updated_at
		FROM delivery_steps WHERE machine_id = ? AND step = ?`, machineID, string(step)))
	if errors.Is(err, sql.ErrNoRows) {
		return DeliveryStepState{}, ErrNotFound
	}
	if err != nil {
		return DeliveryStepState{}, fmt.Errorf("查询交付步骤失败: %w", err)
	}
	return st, nil
}

// ListSteps 返回某台机器的全部已记录步骤，按交付流程顺序排列。
func (s *Store) ListSteps(machineID string) ([]DeliveryStepState, error) {
	rows, err := s.db.Query(`SELECT machine_id, step, status, detail, started_at, updated_at
		FROM delivery_steps WHERE machine_id = ?
		ORDER BY CASE step
			WHEN 'precheck' THEN 1
			WHEN 'collect' THEN 2
			WHEN 'stress-plan' THEN 3
			WHEN 'stress' THEN 4
			WHEN 'second-collect' THEN 5
			WHEN 'review' THEN 6
			ELSE 7 END, step ASC`, machineID)
	if err != nil {
		return nil, fmt.Errorf("查询交付步骤失败: %w", err)
	}
	defer rows.Close()
	out := make([]DeliveryStepState, 0)
	for rows.Next() {
		st, err := scanStep(rows)
		if err != nil {
			return nil, fmt.Errorf("扫描交付步骤失败: %w", err)
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历交付步骤失败: %w", err)
	}
	return out, nil
}

// ListAllSteps 返回所有机器的全部已记录步骤，按机器和交付流程顺序排列。
func (s *Store) ListAllSteps() ([]DeliveryStepState, error) {
	rows, err := s.db.Query(`SELECT machine_id, step, status, detail, started_at, updated_at
		FROM delivery_steps
		ORDER BY machine_id ASC, CASE step
			WHEN 'precheck' THEN 1
			WHEN 'collect' THEN 2
			WHEN 'stress-plan' THEN 3
			WHEN 'stress' THEN 4
			WHEN 'second-collect' THEN 5
			WHEN 'review' THEN 6
			ELSE 7 END, step ASC`)
	if err != nil {
		return nil, fmt.Errorf("查询交付步骤失败: %w", err)
	}
	defer rows.Close()
	out := make([]DeliveryStepState, 0)
	for rows.Next() {
		st, err := scanStep(rows)
		if err != nil {
			return nil, fmt.Errorf("扫描交付步骤失败: %w", err)
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历交付步骤失败: %w", err)
	}
	return out, nil
}

// SaveDeliveryReport 按 (machine_id, step) 写入或覆盖交付报告 JSON 文本。
// report_json 由调用方序列化（contract.Report），本层只负责存取；updated_at 由 Store 生成。
// 与证据归档的 SaveReport 区分命名。
func (s *Store) SaveDeliveryReport(machineID, step string, reportJSON string) error {
	if strings.TrimSpace(machineID) == "" {
		return errors.New("machine_id 不能为空")
	}
	if strings.TrimSpace(step) == "" {
		return errors.New("step 不能为空")
	}
	updated := s.now().UTC()
	_, err := s.db.Exec(`INSERT INTO delivery_reports(machine_id, step, report_json, updated_at)
		VALUES(?, ?, ?, ?)
		ON CONFLICT(machine_id, step) DO UPDATE SET
			report_json = excluded.report_json,
			updated_at = excluded.updated_at`,
		machineID, step, reportJSON, unixNano(updated))
	if err != nil {
		return fmt.Errorf("保存交付报告失败: %w", err)
	}
	return nil
}

// GetDeliveryReport 查询某台机器某一步的交付报告 JSON 文本，不存在时返回 ErrNotFound。
// 与证据归档的 GetReport 区分命名。
func (s *Store) GetDeliveryReport(machineID, step string) (string, error) {
	var reportJSON string
	err := s.db.QueryRow(`SELECT report_json FROM delivery_reports WHERE machine_id = ? AND step = ?`,
		machineID, step).Scan(&reportJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("查询交付报告失败: %w", err)
	}
	return reportJSON, nil
}

// ---- 任务 ----

// TaskStatus 是后台任务状态。
type TaskStatus string

const (
	TaskPending        TaskStatus = "pending"
	TaskRunning        TaskStatus = "running"
	TaskSuccess        TaskStatus = "success"
	TaskPartialSuccess TaskStatus = "partial_success"
	TaskFailed         TaskStatus = "failed"
	TaskCanceled       TaskStatus = "canceled"
)

// Task 是一次下发的后台任务（precheck/collect/stress/second-collect/report 等）。
type Task struct {
	ID        int64      `json:"id"`
	MachineID string     `json:"machine_id"`
	Kind      string     `json:"kind"` // precheck|collect|stress|second-collect|report
	Status    TaskStatus `json:"status"`
	RemoteID  string     `json:"remote_id,omitempty"`
	Log       string     `json:"log,omitempty"`
	// Result 是任务完成后服务端生成的结构化结果摘要（JSON 对象），旧任务为空。
	Result    json.RawMessage `json:"result,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

const taskColumns = `id, machine_id, kind, status, remote_id, log, result_json, created_at, updated_at`

func scanTask(scanner interface{ Scan(...any) error }) (Task, error) {
	var t Task
	var status, resultJSON string
	var created, updated int64
	if err := scanner.Scan(&t.ID, &t.MachineID, &t.Kind, &status, &t.RemoteID, &t.Log, &resultJSON, &created, &updated); err != nil {
		return Task{}, err
	}
	t.Status = TaskStatus(status)
	if strings.TrimSpace(resultJSON) != "" {
		t.Result = json.RawMessage(resultJSON)
	}
	t.CreatedAt = fromUnixNano(created)
	t.UpdatedAt = fromUnixNano(updated)
	return t, nil
}

// CreateTask 新建后台任务，CreatedAt/UpdatedAt 由 Store 生成。
func (s *Store) CreateTask(t Task) (Task, error) {
	if strings.TrimSpace(t.MachineID) == "" {
		return Task{}, errors.New("machine_id 不能为空")
	}
	if strings.TrimSpace(t.Kind) == "" {
		return Task{}, errors.New("kind 不能为空")
	}
	status := t.Status
	if strings.TrimSpace(string(status)) == "" {
		status = TaskPending
	}
	now := s.now().UTC()
	res, err := s.db.Exec(`INSERT INTO tasks(machine_id, kind, status, remote_id, log, result_json, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		t.MachineID, t.Kind, string(status), t.RemoteID, t.Log, string(t.Result), unixNano(now), unixNano(now))
	if err != nil {
		return Task{}, fmt.Errorf("创建任务失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Task{}, fmt.Errorf("创建任务失败: %w", err)
	}
	return Task{
		ID: id, MachineID: t.MachineID, Kind: t.Kind, Status: status,
		RemoteID: t.RemoteID, Log: t.Log, Result: t.Result, CreatedAt: now, UpdatedAt: now,
	}, nil
}

// GetTask 按 id 查询任务，不存在时返回 ErrNotFound。
func (s *Store) GetTask(id int64) (Task, error) {
	t, err := scanTask(s.db.QueryRow(`SELECT `+taskColumns+` FROM tasks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, fmt.Errorf("查询任务失败: %w", err)
	}
	return t, nil
}

// UpdateTask 覆盖任务可变字段（machine_id/kind/status/remote_id/log），刷新 updated_at。
// 不存在时返回 ErrNotFound。
func (s *Store) UpdateTask(t Task) error {
	if t.ID <= 0 {
		return ErrNotFound
	}
	status := t.Status
	if strings.TrimSpace(string(status)) == "" {
		status = TaskPending
	}
	updated := s.now().UTC()
	res, err := s.db.Exec(`UPDATE tasks SET machine_id = ?, kind = ?, status = ?, remote_id = ?, log = ?, result_json = ?, updated_at = ?
		WHERE id = ?`,
		t.MachineID, t.Kind, string(status), t.RemoteID, t.Log, string(t.Result), unixNano(updated), t.ID)
	if err != nil {
		return fmt.Errorf("更新任务失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("更新任务失败: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListTasks 返回任务列表（最新在前）；machineID 为空表示不限机器，limit<=0 用默认 50。
func (s *Store) ListTasks(machineID string, limit int) ([]Task, error) {
	if limit <= 0 {
		limit = 50
	}
	query := `SELECT ` + taskColumns + ` FROM tasks`
	args := make([]any, 0, 2)
	if machineID != "" {
		query += " WHERE machine_id = ?"
		args = append(args, machineID)
	}
	query += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询任务列表失败: %w", err)
	}
	defer rows.Close()
	out := make([]Task, 0)
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("扫描任务失败: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历任务失败: %w", err)
	}
	return out, nil
}

// HasActiveTask 判断某机器某类型是否已有 running/pending 的任务。
// 已结束（success/failed/canceled/partial_success）不计入，避免误杀合法重试。
func (s *Store) HasActiveTask(machineID, kind string) (bool, error) {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM tasks WHERE machine_id = ? AND kind = ? AND status IN ('running','pending') LIMIT 1`,
		machineID, kind).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("查询进行中任务失败: %w", err)
	}
	return true, nil
}

// ---- 压测档位 ----

// StressPreset 是持久化的压测档位（profile 列存 contract.StressProfile 的 JSON）。
type StressPreset struct {
	Name      string                 `json:"name"`
	Profile   contract.StressProfile `json:"profile"`
	Builtin   bool                   `json:"builtin"`
	CreatedAt time.Time              `json:"created_at"`
	UpdatedAt time.Time              `json:"updated_at"`
}

const presetColumns = `name, profile, builtin, created_at, updated_at`

func scanPreset(scanner interface{ Scan(...any) error }) (StressPreset, error) {
	var p StressPreset
	var profileJSON string
	var builtin int64
	var created, updated int64
	if err := scanner.Scan(&p.Name, &profileJSON, &builtin, &created, &updated); err != nil {
		return StressPreset{}, err
	}
	if err := json.Unmarshal([]byte(profileJSON), &p.Profile); err != nil {
		return StressPreset{}, fmt.Errorf("解析压测档位失败: %w", err)
	}
	p.Builtin = builtin != 0
	p.CreatedAt = fromUnixNano(created)
	p.UpdatedAt = fromUnixNano(updated)
	return p, nil
}

// UpsertPreset 按 name 写入或覆盖档位；已存在的 builtin 标记不会被清除。
// CreatedAt/UpdatedAt 由 Store 生成。
func (s *Store) UpsertPreset(p StressPreset) error {
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("档位名称不能为空")
	}
	profileJSON, err := json.Marshal(p.Profile)
	if err != nil {
		return fmt.Errorf("序列化压测档位失败: %w", err)
	}
	builtin := 0
	if p.Builtin {
		builtin = 1
	}
	now := s.now().UTC()
	_, err = s.db.Exec(`INSERT INTO presets(name, profile, builtin, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			profile = excluded.profile,
			builtin = MAX(presets.builtin, excluded.builtin),
			updated_at = excluded.updated_at`,
		p.Name, string(profileJSON), builtin, unixNano(now), unixNano(now))
	if err != nil {
		return fmt.Errorf("保存压测档位失败: %w", err)
	}
	return nil
}

// GetPreset 按名称查询档位，不存在时返回 ErrNotFound。
func (s *Store) GetPreset(name string) (StressPreset, error) {
	p, err := scanPreset(s.db.QueryRow(`SELECT `+presetColumns+` FROM presets WHERE name = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return StressPreset{}, ErrNotFound
	}
	if err != nil {
		return StressPreset{}, fmt.Errorf("查询压测档位失败: %w", err)
	}
	return p, nil
}

// ListPresets 返回全部档位，按创建时间升序。
func (s *Store) ListPresets() ([]StressPreset, error) {
	rows, err := s.db.Query(`SELECT ` + presetColumns + ` FROM presets ORDER BY created_at ASC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("查询压测档位列表失败: %w", err)
	}
	defer rows.Close()
	out := make([]StressPreset, 0)
	for rows.Next() {
		p, err := scanPreset(rows)
		if err != nil {
			return nil, fmt.Errorf("扫描压测档位失败: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历压测档位失败: %w", err)
	}
	return out, nil
}

// DeletePreset 删除档位，不存在时返回 ErrNotFound。
func (s *Store) DeletePreset(name string) error {
	res, err := s.db.Exec(`DELETE FROM presets WHERE name = ?`, name)
	if err != nil {
		return fmt.Errorf("删除压测档位失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("删除压测档位失败: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
