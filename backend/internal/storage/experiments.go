package storage

import (
	"time"

	"linux-resource-monitor/internal/domain"
)

type Experiment struct {
	ID          int64                  `json:"id"`
	Timestamp   time.Time              `json:"timestamp"`
	Name        string                 `json:"name"`
	Scenario    string                 `json:"scenario"`
	DurationSec float64                `json:"durationSec"`
	Parameters  map[string]interface{} `json:"parameters"`
	Notes       string                 `json:"notes"`
	Finished    bool                   `json:"finished"`
	Results     []ExperimentResult     `json:"results,omitempty"`
	Samples     int                    `json:"samples"`
}

type ExperimentResult struct {
	Method string  `json:"method"`
	Metric string  `json:"metric"`
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
	Notes  string  `json:"notes"`
}

func (s *Store) CreateExperiment(name, scenario string, durationSec float64, params map[string]interface{}) (int64, error) {
	paramsJSON := marshalParams(params)
	res, err := s.db.Exec(`INSERT INTO experiments (ts, name, scenario, duration_sec, parameters, notes, finished)
		VALUES (?,?,?,?,?,?,0)`,
		time.Now().UTC().Format(time.RFC3339Nano), name, scenario, durationSec, paramsJSON, "")
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) SaveExperimentSample(experimentID int64, snap domain.SystemSnapshot) error {
	_, err := s.db.Exec(`INSERT INTO experiment_samples
		(experiment_id, ts, cpu, mem, disk_read, disk_write, net_rx, net_tx)
		VALUES (?,?,?,?,?,?,?,?)`,
		experimentID, snap.Timestamp.UTC().Format(time.RFC3339Nano),
		snap.CPU.UsagePercent, snap.Memory.UsagePercent,
		sumDisk(snap.Disk.IOs, true), sumDisk(snap.Disk.IOs, false),
		snap.Network.TotalRxBytesPerSec, snap.Network.TotalTxBytesPerSec)
	return err
}

func (s *Store) FinishExperiment(id int64, notes string) error {
	_, err := s.db.Exec(`UPDATE experiments SET finished=1, notes=? WHERE id=?`, notes, id)
	return err
}

func (s *Store) AddExperimentResult(id int64, r ExperimentResult) error {
	_, err := s.db.Exec(`INSERT INTO experiment_results (experiment_id, method, metric, value, unit, notes)
		VALUES (?,?,?,?,?,?)`, id, r.Method, r.Metric, r.Value, r.Unit, r.Notes)
	return err
}

func (s *Store) ListExperiments(limit int) ([]Experiment, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT e.id, e.ts, e.name, e.scenario, e.duration_sec, e.parameters, e.notes, e.finished,
		(SELECT COUNT(*) FROM experiment_samples s WHERE s.experiment_id=e.id)
		FROM experiments e ORDER BY e.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Experiment{}
	for rows.Next() {
		var e Experiment
		var ts, params string
		var finished int
		if err := rows.Scan(&e.ID, &ts, &e.Name, &e.Scenario, &e.DurationSec, &params, &e.Notes, &finished, &e.Samples); err != nil {
			return nil, err
		}
		e.Timestamp, _ = time.Parse(time.RFC3339Nano, ts)
		e.Finished = finished == 1
		e.Parameters = unmarshalParams(params)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) GetExperiment(id int64) (Experiment, error) {
	var e Experiment
	var ts, params string
	var finished int
	err := s.db.QueryRow(`SELECT id, ts, name, scenario, duration_sec, parameters, notes, finished FROM experiments WHERE id=?`, id).
		Scan(&e.ID, &ts, &e.Name, &e.Scenario, &e.DurationSec, &params, &e.Notes, &finished)
	if err != nil {
		return e, err
	}
	e.Timestamp, _ = time.Parse(time.RFC3339Nano, ts)
	e.Finished = finished == 1
	e.Parameters = unmarshalParams(params)
	results, err := s.experimentResults(id)
	if err != nil {
		return e, err
	}
	e.Results = results
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM experiment_samples WHERE experiment_id=?`, id).Scan(&e.Samples); err != nil {
		return e, err
	}
	return e, nil
}

func (s *Store) experimentResults(id int64) ([]ExperimentResult, error) {
	rows, err := s.db.Query(`SELECT method, metric, value, unit, notes FROM experiment_results WHERE experiment_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExperimentResult{}
	for rows.Next() {
		var r ExperimentResult
		if err := rows.Scan(&r.Method, &r.Metric, &r.Value, &r.Unit, &r.Notes); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ExperimentSamplesCSV returns raw samples for an experiment as CSV rows.
func (s *Store) ExperimentSamplesCSV(id int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT ts, cpu, mem, disk_read, disk_write, net_rx, net_tx FROM experiment_samples WHERE experiment_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{"timestamp,cpu_percent,mem_percent,disk_read_bytes_per_sec,disk_write_bytes_per_sec,net_rx_bytes_per_sec,net_tx_bytes_per_sec"}
	for rows.Next() {
		var ts string
		var cpu, mem, dr, dw, nr, nt float64
		if err := rows.Scan(&ts, &cpu, &mem, &dr, &dw, &nr, &nt); err != nil {
			return nil, err
		}
		out = append(out, csvLine(ts, cpu, mem, dr, dw, nr, nt))
	}
	return out, rows.Err()
}

func csvLine(ts string, vals ...float64) string {
	line := ts
	for _, v := range vals {
		line += "," + formatFloat(v)
	}
	return line
}

func formatFloat(v float64) string {
	// Stable, locale-independent formatting.
	return trimFloat(v)
}

func marshalParams(p map[string]interface{}) string {
	if p == nil {
		return "{}"
	}
	b, err := jsonMarshal(p)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func unmarshalParams(s string) map[string]interface{} {
	out := map[string]interface{}{}
	if s == "" {
		return out
	}
	_ = jsonUnmarshal([]byte(s), &out)
	return out
}
