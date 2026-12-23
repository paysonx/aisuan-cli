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
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("初始化数据库表失败: %w", err)
		}
	}
	return nil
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
