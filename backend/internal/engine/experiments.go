package engine

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strconv"
	"time"

	"linux-resource-monitor/internal/monitoring"
	"linux-resource-monitor/internal/storage"
)

// workload describes one allow-listed test load. Commands are fixed; user
// input only selects a workload by name and supplies numeric parameters, so the
// API never executes arbitrary shell commands.
type workload struct {
	script string
	build  func(durationSec int, params map[string]interface{}) []string
}

var workloadDir = "experiments/workloads"

func numParam(params map[string]interface{}, key string, def float64) float64 {
	if params == nil {
		return def
	}
	switch v := params[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case string:
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

var workloads = map[string]workload{
	"cpu": {
		script: "cpu_burn.py",
		build: func(d int, p map[string]interface{}) []string {
			return []string{"--duration", strconv.Itoa(d), "--workers", strconv.Itoa(int(numParam(p, "workers", 1)))}
		},
	},
	"memory": {
		script: "mem_grow.py",
		build: func(d int, p map[string]interface{}) []string {
			return []string{"--duration", strconv.Itoa(d), "--mb", strconv.Itoa(int(numParam(p, "mb", 256))), "--rate", fmt.Sprintf("%g", numParam(p, "mbPerSec", 32))}
		},
	},
	"io": {
		script: "io_burn.py",
		build: func(d int, p map[string]interface{}) []string {
			return []string{"--duration", strconv.Itoa(d), "--mb", strconv.Itoa(int(numParam(p, "mb", 64)))}
		},
	},
	"fork": {
		script: "fork_storm.py",
		build: func(d int, p map[string]interface{}) []string {
			return []string{"--duration", strconv.Itoa(d), "--rate", strconv.Itoa(int(numParam(p, "rate", 20)))}
		},
	},
}

type RunRequest struct {
	Name        string                 `json:"name"`
	Scenario    string                 `json:"scenario"`
	Workload    string                 `json:"workload"`
	DurationSec float64                `json:"durationSec"`
	Parameters  map[string]interface{} `json:"parameters"`
}

var errExperimentRunning = fmt.Errorf("another experiment is already running")

// RunExperiment starts an allow-listed workload and records system samples for
// its duration. It returns immediately with the experiment id; results are
// finalized in the background.
func (e *Engine) RunExperiment(req RunRequest) (int64, error) {
	wl, ok := workloads[req.Workload]
	if !ok {
		return 0, fmt.Errorf("unknown workload %q (allowed: cpu, memory, io, fork)", req.Workload)
	}
	if req.DurationSec < 2 || req.DurationSec > 3600 {
		return 0, fmt.Errorf("durationSec must be in [2, 3600]")
	}
	scriptPath := workloadDir + "/" + wl.script
	if _, err := os.Stat(scriptPath); err != nil {
		return 0, fmt.Errorf("workload script %q not found (run from the repository root): %w", scriptPath, err)
	}

	e.expMu.Lock()
	if e.expRunning {
		e.expMu.Unlock()
		return 0, errExperimentRunning
	}
	e.expRunning = true
	e.expMu.Unlock()

	params := req.Parameters
	if params == nil {
		params = map[string]interface{}{}
	}
	params["workload"] = req.Workload
	id, err := e.CreateExperiment(req.Name, req.Scenario, req.DurationSec, params)
	if err != nil {
		e.expMu.Lock()
		e.expRunning = false
		e.expMu.Unlock()
		return 0, err
	}

	duration := int(req.DurationSec)
	args := wl.build(duration, params)
	go e.runExperiment(id, scriptPath, args, req.DurationSec, req.Workload)
	return id, nil
}

func (e *Engine) runExperiment(id int64, script string, args []string, durationSec float64, workloadName string) {
	defer func() {
		e.expMu.Lock()
		e.expRunning = false
		e.expMu.Unlock()
	}()

	// Use an independent monitor so experiment sampling does not disturb the
	// main dashboard's counter baselines.
	mon := monitoring.New(e.cfg.ProcRoot, e.cfg.SysRoot)
	// Prime the counters so the first experiment sample has a valid delta.
	mon.Sample()
	time.Sleep(time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(durationSec+10)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "python3", append([]string{script}, args...)...)
	cmd.Env = os.Environ()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		e.FinishExperiment(id, "failed to start workload: "+err.Error())
		return
	}

	type acc struct {
		cpuSum, cpuMax, memSum, memMax, diskMax, netMax float64
		n                                               int
	}
	a := &acc{}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	deadline := time.After(time.Duration(durationSec) * time.Second)

loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case <-deadline:
			break loop
		case <-ticker.C:
			snap, err := mon.Sample()
			if err != nil {
				log.Printf("experiment %d sample: %v", id, err)
			}
			_ = e.RecordExperimentSample(id, snap)
			a.cpuSum += snap.CPU.UsagePercent
			a.memSum += snap.Memory.UsagePercent
			if snap.CPU.UsagePercent > a.cpuMax {
				a.cpuMax = snap.CPU.UsagePercent
			}
			if snap.Memory.UsagePercent > a.memMax {
				a.memMax = snap.Memory.UsagePercent
			}
			var dr, dw float64
			for _, io := range snap.Disk.IOs {
				dr += io.ReadBytesPerSec
				dw += io.WriteBytesPerSec
			}
			if v := maxf(dr, dw); v > a.diskMax {
				a.diskMax = v
			}
			if v := snap.Network.TotalRxBytesPerSec + snap.Network.TotalTxBytesPerSec; v > a.netMax {
				a.netMax = v
			}
			a.n++
		}
	}

	// Stop the workload.
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()

	notes := fmt.Sprintf("workload=%s duration=%.0fs samples=%d", workloadName, durationSec, a.n)
	if stderr.Len() > 0 {
		msg := stderr.String()
		if len(msg) > 400 {
			msg = msg[:400] + "..."
		}
		notes += " stderr=" + msg
	}
	// Record a summary under the polling method.
	if a.n > 0 {
		addResult := func(metric string, value float64, unit, note string) {
			_ = e.AddExperimentResult(id, storage.ExperimentResult{Method: "proc-poll", Metric: metric, Value: round2(value), Unit: unit, Notes: note})
		}
		addResult("cpu_avg_percent", a.cpuSum/float64(a.n), "%", "average aggregate CPU during experiment")
		addResult("cpu_max_percent", a.cpuMax, "%", "peak aggregate CPU during experiment")
		addResult("mem_avg_percent", a.memSum/float64(a.n), "%", "average memory usage")
		addResult("mem_max_percent", a.memMax, "%", "peak memory usage")
		addResult("disk_max_bytes_per_sec", a.diskMax, "B/s", "peak combined disk throughput")
		addResult("net_max_bytes_per_sec", a.netMax, "B/s", "peak combined network throughput")
		addResult("sample_count", float64(a.n), "samples", "samples captured by polling")
	}
	_ = e.FinishExperiment(id, notes)
	log.Printf("experiment %d finished: %s", id, notes)
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func round2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }

// ExperimentRunning reports whether a workload is currently executing.
func (e *Engine) ExperimentRunning() bool {
	e.expMu.Lock()
	defer e.expMu.Unlock()
	return e.expRunning
}
