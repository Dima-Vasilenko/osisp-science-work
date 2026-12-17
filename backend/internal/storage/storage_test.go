package storage

import (
	"testing"
	"time"

	"linux-resource-monitor/internal/domain"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func sample(ts time.Time, cpu float64) domain.SystemSnapshot {
	return domain.SystemSnapshot{
		Timestamp: ts,
		CPU: domain.CPUStats{
			UsagePercent: cpu,
			PerCore:      []domain.CPUCore{{ID: 0, UsagePercent: cpu}, {ID: 1, UsagePercent: cpu / 2}},
		},
		Memory:  domain.MemoryStats{UsagePercent: 40, Used: 8 << 30},
		Disk:    domain.DiskStats{IOs: []domain.DiskIO{{ReadBytesPerSec: 1024, WriteBytesPerSec: 2048}}},
		Network: domain.NetworkStats{TotalRxBytesPerSec: 10, TotalTxBytesPerSec: 20},
	}
}

func TestEmptyListsAreNotNil(t *testing.T) {
	s := openTestStore(t)
	if h, err := s.History(10); err != nil || h == nil {
		t.Fatalf("History empty = %v, err=%v", h, err)
	}
	if f, err := s.ListFindings(10); err != nil || f == nil {
		t.Fatalf("ListFindings empty = %v, err=%v", f, err)
	}
	if a, err := s.ListActions(10); err != nil || a == nil {
		t.Fatalf("ListActions empty = %v, err=%v", a, err)
	}
	if e, err := s.ListEvents(10); err != nil || e == nil {
		t.Fatalf("ListEvents empty = %v, err=%v", e, err)
	}
	if x, err := s.ListExperiments(10); err != nil || x == nil {
		t.Fatalf("ListExperiments empty = %v, err=%v", x, err)
	}
}

func TestSnapshotHistoryRoundTrip(t *testing.T) {
	s := openTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	if err := s.SaveSnapshot(sample(now, 12.5)); err != nil {
		t.Fatal(err)
	}
	h, err := s.History(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 1 {
		t.Fatalf("history len = %d, want 1", len(h))
	}
	if h[0].CPU != 12.5 || h[0].Mem != 40 {
		t.Errorf("unexpected row: %+v", h[0])
	}
	if len(h[0].PerCore) != 2 || h[0].PerCore[1] != 6.25 {
		t.Errorf("per-core not preserved: %+v", h[0].PerCore)
	}
	if n, _ := s.CountRows("system_samples"); n != 1 {
		t.Errorf("row count = %d", n)
	}
}

func TestFindingsActionsEvents(t *testing.T) {
	s := openTestStore(t)
	now := time.Now()

	f := domain.Finding{
		RuleID: "high_cpu", Type: "cpu", Severity: domain.SeverityWarning,
		MeasuredValue: 91, Threshold: 85, Unit: "%", Message: "m",
		Recommendation: "r", Explanation: "e", Timestamp: now, Active: true,
	}
	if _, err := s.SaveFinding(f); err != nil {
		t.Fatal(err)
	}
	findings, err := s.ListFindings(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].RuleID != "high_cpu" || !findings[0].Active {
		t.Fatalf("findings round-trip failed: %+v", findings)
	}

	a := domain.ActionRecord{
		Timestamp: now, Action: "renice", Target: "pid 555", Params: `{"nice":10}`,
		Result: "ok", Success: true,
	}
	if err := s.SaveAction(a); err != nil {
		t.Fatal(err)
	}
	actions, err := s.ListActions(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 || actions[0].Action != "renice" || !actions[0].Success {
		t.Fatalf("actions round-trip failed: %+v", actions)
	}

	e := domain.SystemEvent{Timestamp: now, Type: domain.EventExec, PID: 42, PPID: 1, TGID: 42, Comm: "ls"}
	if err := s.SaveEvent(e); err != nil {
		t.Fatal(err)
	}
	events, err := s.ListEvents(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Type != domain.EventExec || events[0].Comm != "ls" {
		t.Fatalf("events round-trip failed: %+v", events)
	}
}

func TestExperimentLifecycle(t *testing.T) {
	s := openTestStore(t)
	id, err := s.CreateExperiment("cpu-load-test", "high-cpu", 20, map[string]interface{}{"workload": "cpu", "workers": 2})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := s.SaveExperimentSample(id, sample(now, 80)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveExperimentSample(id, sample(now.Add(time.Second), 90)); err != nil {
		t.Fatal(err)
	}
	if err := s.AddExperimentResult(id, ExperimentResult{Method: "proc-poll", Metric: "avg_cpu", Value: 85, Unit: "%"}); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishExperiment(id, "done"); err != nil {
		t.Fatal(err)
	}

	exp, err := s.GetExperiment(id)
	if err != nil {
		t.Fatal(err)
	}
	if !exp.Finished {
		t.Error("experiment should be finished")
	}
	if exp.Samples != 2 {
		t.Errorf("samples = %d, want 2", exp.Samples)
	}
	if len(exp.Results) != 1 || exp.Results[0].Method != "proc-poll" {
		t.Errorf("results = %+v", exp.Results)
	}
	if exp.Parameters["workload"] != "cpu" {
		t.Errorf("parameters not preserved: %+v", exp.Parameters)
	}

	list, err := s.ListExperiments(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != id {
		t.Fatalf("list = %+v", list)
	}

	csv, err := s.ExperimentSamplesCSV(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(csv) != 3 { // header + 2 samples
		t.Fatalf("csv lines = %d, want 3: %v", len(csv), csv)
	}
}

func TestPruneRemovesOldSamples(t *testing.T) {
	s := openTestStore(t)
	old := time.Now().Add(-48 * time.Hour)
	if err := s.SaveSnapshot(sample(old, 10)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSnapshot(sample(time.Now(), 20)); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(24*time.Hour, 100); err != nil {
		t.Fatal(err)
	}
	h, err := s.History(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 1 || h[0].CPU != 20 {
		t.Fatalf("prune kept wrong rows: %+v", h)
	}
}
