package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"linux-resource-monitor/internal/domain"
)

// Messages sent over WebSocket must contain arrays, never null. A nil findings
// slice previously serialized to null and crashed the dashboard after the first
// live update. This guards the normalization that prevents a regression.
func TestNormalizeTickDataNoNulls(t *testing.T) {
	var snap domain.SystemSnapshot
	procs, findings := normalizeTickData(&snap, nil, nil)

	update := SnapshotUpdate{
		Snapshot:     snap,
		TopProcesses: topByCPU(procs, 12),
		ProcessCount: len(procs),
		Findings:     findings,
		EBPF:         domain.EBPFStatus{Tracepoints: []string{}},
		Cgroup:       domain.CgroupStatus{Controllers: []string{}},
	}
	raw, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, want := range []string{
		`"perCore":[]`,
		`"mounts":[]`,
		`"ios":[]`,
		`"interfaces":[]`,
		`"topProcesses":[]`,
		`"findings":[]`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("serialized update missing %s\n%s", want, body)
		}
	}
}

func TestNormalizeTickDataPreservesValues(t *testing.T) {
	var snap domain.SystemSnapshot
	snap.Disk.IOs = []domain.DiskIO{{Device: "sda"}}
	procs := []domain.ProcessInfo{{PID: 42, Name: "worker"}}
	findings := []domain.Finding{{RuleID: "high_cpu"}}

	gotProcs, gotFindings := normalizeTickData(&snap, procs, findings)
	if len(gotProcs) != 1 || gotProcs[0].PID != 42 {
		t.Fatalf("procs were altered: %+v", gotProcs)
	}
	if len(gotFindings) != 1 || gotFindings[0].RuleID != "high_cpu" {
		t.Fatalf("findings were altered: %+v", gotFindings)
	}
	if len(snap.Disk.IOs) != 1 || snap.Disk.IOs[0].Device != "sda" {
		t.Fatalf("existing disk IO was replaced: %+v", snap.Disk.IOs)
	}
}
