// Package storage persists time-series samples, analytics findings, control
// actions, eBPF events and experiment results in SQLite.
package storage

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"linux-resource-monitor/internal/domain"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS system_samples (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts TEXT NOT NULL,
	cpu REAL NOT NULL,
	mem REAL NOT NULL,
	mem_used INTEGER NOT NULL,
	swap REAL NOT NULL,
	load1 REAL NOT NULL,
	disk_read REAL NOT NULL,
	disk_write REAL NOT NULL,
	net_rx REAL NOT NULL,
	net_tx REAL NOT NULL,
	cores TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_system_samples_ts ON system_samples(ts);

CREATE TABLE IF NOT EXISTS findings (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts TEXT NOT NULL,
	rule_id TEXT NOT NULL,
	type TEXT NOT NULL,
	severity TEXT NOT NULL,
	pid INTEGER NOT NULL DEFAULT 0,
	process_name TEXT NOT NULL DEFAULT '',
	measured REAL NOT NULL,
	threshold REAL NOT NULL,
	unit TEXT NOT NULL,
	message TEXT NOT NULL,
	recommendation TEXT NOT NULL,
	explanation TEXT NOT NULL,
	active INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_findings_ts ON findings(ts);

CREATE TABLE IF NOT EXISTS actions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts TEXT NOT NULL,
	action TEXT NOT NULL,
	target TEXT NOT NULL,
	params TEXT NOT NULL,
	result TEXT NOT NULL,
	success INTEGER NOT NULL,
	error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_actions_ts ON actions(ts);

CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts TEXT NOT NULL,
	type TEXT NOT NULL,
	pid INTEGER NOT NULL,
	ppid INTEGER NOT NULL,
	tgid INTEGER NOT NULL,
	comm TEXT NOT NULL,
	exit_code INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_events_ts ON events(ts);

CREATE TABLE IF NOT EXISTS experiments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts TEXT NOT NULL,
	name TEXT NOT NULL,
	scenario TEXT NOT NULL,
	duration_sec REAL NOT NULL,
	parameters TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	finished INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS experiment_samples (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER NOT NULL,
	ts TEXT NOT NULL,
	cpu REAL NOT NULL,
	mem REAL NOT NULL,
	disk_read REAL NOT NULL,
	disk_write REAL NOT NULL,
	net_rx REAL NOT NULL,
	net_tx REAL NOT NULL,
	FOREIGN KEY(experiment_id) REFERENCES experiments(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_experiment_samples_exp ON experiment_samples(experiment_id);

CREATE TABLE IF NOT EXISTS experiment_results (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	experiment_id INTEGER NOT NULL,
	method TEXT NOT NULL,
	metric TEXT NOT NULL,
	value REAL NOT NULL,
	unit TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	FOREIGN KEY(experiment_id) REFERENCES experiments(id) ON DELETE CASCADE
);
`

func Open(path string) (*Store, error) {
	if path != "" && path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	dsn := path
	if path != ":memory:" {
		dsn = path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("create schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// SamplePoint is a persisted time-series row.
type SamplePoint struct {
	Timestamp time.Time `json:"timestamp"`
	CPU       float64   `json:"cpu"`
	Mem       float64   `json:"mem"`
	MemUsed   uint64    `json:"memUsed"`
	Swap      float64   `json:"swap"`
	Load1     float64   `json:"load1"`
	DiskRead  float64   `json:"diskRead"`
	DiskWrite float64   `json:"diskWrite"`
	NetRx     float64   `json:"netRx"`
	NetTx     float64   `json:"netTx"`
	PerCore   []float64 `json:"perCore,omitempty"`
}

func (s *Store) SaveSnapshot(snap domain.SystemSnapshot) error {
	cores := make([]float64, 0, len(snap.CPU.PerCore))
	for _, c := range snap.CPU.PerCore {
		cores = append(cores, c.UsagePercent)
	}
	coreJSON, _ := json.Marshal(cores)
	_, err := s.db.Exec(`INSERT INTO system_samples
		(ts, cpu, mem, mem_used, swap, load1, disk_read, disk_write, net_rx, net_tx, cores)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		snap.Timestamp.UTC().Format(time.RFC3339Nano),
		snap.CPU.UsagePercent, snap.Memory.UsagePercent, snap.Memory.Used,
		snap.Memory.SwapPercent, snap.CPU.LoadAvg[0],
		sumDisk(snap.Disk.IOs, true), sumDisk(snap.Disk.IOs, false),
		snap.Network.TotalRxBytesPerSec, snap.Network.TotalTxBytesPerSec,
		string(coreJSON))
	return err
}

func sumDisk(ios []domain.DiskIO, read bool) float64 {
	var total float64
	for _, io := range ios {
		if read {
			total += io.ReadBytesPerSec
		} else {
			total += io.WriteBytesPerSec
		}
	}
	return total
}

func (s *Store) History(limit int) ([]SamplePoint, error) {
	if limit <= 0 {
		limit = 300
	}
	rows, err := s.db.Query(`SELECT ts, cpu, mem, mem_used, swap, load1, disk_read, disk_write, net_rx, net_tx, cores
		FROM system_samples ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SamplePoint{}
	for rows.Next() {
		var ts, cores string
		var p SamplePoint
		if err := rows.Scan(&ts, &p.CPU, &p.Mem, &p.MemUsed, &p.Swap, &p.Load1, &p.DiskRead, &p.DiskWrite, &p.NetRx, &p.NetTx, &cores); err != nil {
			return nil, err
		}
		p.Timestamp, _ = time.Parse(time.RFC3339Nano, ts)
		_ = json.Unmarshal([]byte(cores), &p.PerCore)
		out = append(out, p)
	}
	// Return ascending by time for charts.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

func (s *Store) SaveFinding(f domain.Finding) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO findings
		(ts, rule_id, type, severity, pid, process_name, measured, threshold, unit, message, recommendation, explanation, active)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		f.Timestamp.UTC().Format(time.RFC3339Nano), f.RuleID, f.Type, string(f.Severity), f.PID,
		f.ProcessName, f.MeasuredValue, f.Threshold, f.Unit, f.Message, f.Recommendation, f.Explanation, boolInt(f.Active))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) ListFindings(limit int) ([]domain.Finding, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT id, ts, rule_id, type, severity, pid, process_name, measured, threshold, unit, message, recommendation, explanation, active
		FROM findings ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Finding{}
	for rows.Next() {
		var ts string
		var sev string
		var active int
		var f domain.Finding
		if err := rows.Scan(&f.ID, &ts, &f.RuleID, &f.Type, &sev, &f.PID, &f.ProcessName, &f.MeasuredValue, &f.Threshold, &f.Unit, &f.Message, &f.Recommendation, &f.Explanation, &active); err != nil {
			return nil, err
		}
		f.Timestamp, _ = time.Parse(time.RFC3339Nano, ts)
		f.Severity = domain.Severity(sev)
		f.Active = active == 1
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) SaveAction(a domain.ActionRecord) error {
	_, err := s.db.Exec(`INSERT INTO actions (ts, action, target, params, result, success, error)
		VALUES (?,?,?,?,?,?,?)`,
		a.Timestamp.UTC().Format(time.RFC3339Nano), a.Action, a.Target, a.Params, a.Result, boolInt(a.Success), a.Error)
	return err
}

func (s *Store) ListActions(limit int) ([]domain.ActionRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT id, ts, action, target, params, result, success, error FROM actions ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ActionRecord{}
	for rows.Next() {
		var ts string
		var success int
		var a domain.ActionRecord
		if err := rows.Scan(&a.ID, &ts, &a.Action, &a.Target, &a.Params, &a.Result, &success, &a.Error); err != nil {
			return nil, err
		}
		a.Timestamp, _ = time.Parse(time.RFC3339Nano, ts)
		a.Success = success == 1
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) SaveEvent(e domain.SystemEvent) error {
	_, err := s.db.Exec(`INSERT INTO events (ts, type, pid, ppid, tgid, comm, exit_code)
		VALUES (?,?,?,?,?,?,?)`,
		e.Timestamp.UTC().Format(time.RFC3339Nano), string(e.Type), e.PID, e.PPID, e.TGID, e.Comm, e.ExitCode)
	return err
}

func (s *Store) ListEvents(limit int) ([]domain.SystemEvent, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT ts, type, pid, ppid, tgid, comm, exit_code FROM events ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.SystemEvent{}
	for rows.Next() {
		var ts, typ string
		var e domain.SystemEvent
		if err := rows.Scan(&ts, &typ, &e.PID, &e.PPID, &e.TGID, &e.Comm, &e.ExitCode); err != nil {
			return nil, err
		}
		e.Timestamp, _ = time.Parse(time.RFC3339Nano, ts)
		e.Type = domain.EventType(typ)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Prune removes samples older than retention and keeps at most maxPoints of
// the newest samples. Events/findings/actions are also trimmed by retention.
func (s *Store) Prune(retention time.Duration, maxPoints int) error {
	cutoff := time.Now().Add(-retention).UTC().Format(time.RFC3339Nano)
	if _, err := s.db.Exec(`DELETE FROM system_samples WHERE ts < ?`, cutoff); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM findings WHERE ts < ?`, cutoff); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM actions WHERE ts < ?`, cutoff); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM events WHERE ts < ?`, cutoff); err != nil {
		return err
	}
	if maxPoints > 0 {
		if _, err := s.db.Exec(`DELETE FROM system_samples WHERE id NOT IN
			(SELECT id FROM system_samples ORDER BY id DESC LIMIT ?)`, maxPoints); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CountRows(table string) (int, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n)
	return n, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
