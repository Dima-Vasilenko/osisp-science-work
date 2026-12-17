package api

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"linux-resource-monitor/internal/domain"
	"linux-resource-monitor/internal/engine"
	"linux-resource-monitor/internal/storage"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":  "ok",
		"time":    time.Now(),
		"version": s.eng.SystemInfo().AppVersion,
	})
}

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.eng.SystemInfo())
}

type dashboardResponse struct {
	Snapshot       domain.SystemSnapshot `json:"snapshot"`
	TopProcesses   []domain.ProcessInfo  `json:"topProcesses"`
	ProcessCount   int                   `json:"processCount"`
	Findings       []domain.Finding      `json:"findings"`
	RecentFindings []domain.Finding      `json:"recentFindings"`
	History        []storage.SamplePoint `json:"history"`
	SystemInfo     domain.SystemInfo     `json:"systemInfo"`
	EBPF           domain.EBPFStatus     `json:"ebpf"`
	Cgroup         domain.CgroupStatus   `json:"cgroup"`
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	procs := s.eng.LatestProcesses()
	top := make([]domain.ProcessInfo, len(procs))
	copy(top, procs)
	sort.Slice(top, func(i, j int) bool { return top[i].CPUPercent > top[j].CPUPercent })
	if len(top) > 15 {
		top = top[:15]
	}
	history, err := s.eng.History(180)
	if err != nil {
		history = nil
	}
	recent, err := s.eng.FindingsHistory(25)
	if err != nil {
		recent = nil
	}
	resp := dashboardResponse{
		Snapshot:       s.eng.LatestSnapshot(),
		TopProcesses:   top,
		ProcessCount:   len(procs),
		Findings:       s.eng.CurrentFindings(),
		RecentFindings: recent,
		History:        history,
		SystemInfo:     s.eng.SystemInfo(),
		EBPF:           s.eng.EBPFStatus(),
		Cgroup:         s.eng.CgroupStatus(),
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sortKey := q.Get("sort")
	if sortKey == "" {
		sortKey = "cpu"
	}
	order := q.Get("order")
	if order == "" {
		order = "desc"
	}
	search := strings.ToLower(strings.TrimSpace(q.Get("search")))
	limit := 0
	if v := q.Get("limit"); v != "" {
		limit, _ = strconv.Atoi(v)
	}

	procs := s.eng.LatestProcesses()
	if search != "" {
		filtered := procs[:0:0]
		pidNeedle := strings.TrimPrefix(search, "pid:")
		for _, p := range procs {
			if strings.Contains(strings.ToLower(p.Name), search) ||
				strconv.Itoa(p.PID) == pidNeedle ||
				strconv.Itoa(p.PID) == search ||
				strings.Contains(strings.ToLower(p.User), search) {
				filtered = append(filtered, p)
			}
		}
		procs = filtered
	}

	less := func(i, j int) bool { return procs[i].CPUPercent > procs[j].CPUPercent }
	switch sortKey {
	case "mem":
		less = func(i, j int) bool { return procs[i].RSS > procs[j].RSS }
	case "pid":
		less = func(i, j int) bool { return procs[i].PID < procs[j].PID }
	case "name":
		less = func(i, j int) bool { return strings.ToLower(procs[i].Name) < strings.ToLower(procs[j].Name) }
	case "time":
		less = func(i, j int) bool { return procs[i].UptimeSeconds > procs[j].UptimeSeconds }
	case "user":
		less = func(i, j int) bool { return procs[i].User < procs[j].User }
	}
	sort.Slice(procs, func(i, j int) bool {
		if order == "asc" {
			return less(j, i)
		}
		return less(i, j)
	})
	if limit > 0 && len(procs) > limit {
		procs = procs[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"processes": procs,
		"count":     len(procs),
		"timestamp": time.Now(),
	})
}

func (s *Server) pidParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	pid, err := strconv.Atoi(r.PathValue("pid"))
	if err != nil || pid <= 0 {
		writeError(w, http.StatusBadRequest, "invalid pid")
		return 0, false
	}
	return pid, true
}

func (s *Server) handleProcessDetail(w http.ResponseWriter, r *http.Request) {
	pid, ok := s.pidParam(w, r)
	if !ok {
		return
	}
	d, err := s.eng.ProcessDetail(pid)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleGetPriority(w http.ResponseWriter, r *http.Request) {
	pid, ok := s.pidParam(w, r)
	if !ok {
		return
	}
	prio, err := s.eng.GetPriority(pid)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"pid": pid, "nice": prio})
}

func (s *Server) handleRenice(w http.ResponseWriter, r *http.Request) {
	pid, ok := s.pidParam(w, r)
	if !ok {
		return
	}
	var req struct {
		Nice    int  `json:"nice"`
		Confirm bool `json:"confirm"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "operation requires explicit confirmation (confirm=true)")
		return
	}
	got, err := s.eng.Renice(pid, req.Nice)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"pid": pid, "nice": got, "success": true})
}

func (s *Server) handleSignal(w http.ResponseWriter, r *http.Request) {
	pid, ok := s.pidParam(w, r)
	if !ok {
		return
	}
	var req struct {
		Signal  string `json:"signal"`
		Confirm bool   `json:"confirm"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "operation requires explicit confirmation (confirm=true)")
		return
	}
	if err := s.eng.Signal(pid, req.Signal); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"pid": pid, "signal": req.Signal, "success": true})
}

func (s *Server) handleAnalytics(w http.ResponseWriter, r *http.Request) {
	writeSettings := s.eng.Settings()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"current":     s.eng.CurrentFindings(),
		"config":      writeSettings.Analytics,
		"description": analyticsDescription(),
	})
}

func analyticsDescription() []map[string]string {
	return []map[string]string{
		{"rule": "high_cpu", "logic": "aggregate /proc/stat busy ratio >= threshold for N consecutive samples"},
		{"rule": "high_memory", "logic": "MemTotal-MemAvailable usage >= threshold"},
		{"rule": "process_high_cpu", "logic": "per-process CPU delta (normalised to one core) >= threshold for N consecutive samples"},
		{"rule": "process_memory_growth", "logic": "least-squares RSS slope over N samples >= MB/min threshold"},
		{"rule": "high_disk_io", "logic": "/proc/diskstats sector deltas >= MB/s threshold for N consecutive samples"},
		{"rule": "high_network", "logic": "/proc/net/dev byte deltas >= MB/s threshold for N consecutive samples"},
	}
}

func (s *Server) handleAnalyticsHistory(w http.ResponseWriter, r *http.Request) {
	limit := parseLimit(r, 100)
	items, err := s.eng.FindingsHistory(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"findings": items})
}

func (s *Server) handleActions(w http.ResponseWriter, r *http.Request) {
	limit := parseLimit(r, 100)
	items, err := s.eng.Actions(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"actions": items})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	limit := parseLimit(r, 200)
	items, err := s.eng.Events(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"events": items,
		"status": s.eng.EBPFStatus(),
	})
}

func (s *Server) handleEBPFStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.eng.EBPFStatus())
}

func (s *Server) handleCgroupStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.eng.CgroupStatus())
}

func (s *Server) handleCgroupCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name    string `json:"name"`
		Confirm bool   `json:"confirm"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "operation requires explicit confirmation (confirm=true)")
		return
	}
	name, err := s.eng.CgroupCreate(req.Name)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"name": name, "success": true})
}

func (s *Server) cgroupName(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := r.PathValue("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "missing cgroup name")
		return "", false
	}
	return name, true
}

func (s *Server) handleCgroupLimits(w http.ResponseWriter, r *http.Request) {
	name, ok := s.cgroupName(w, r)
	if !ok {
		return
	}
	var req struct {
		CPUPercent  float64 `json:"cpuPercent"`
		MemoryBytes *uint64 `json:"memoryBytes"`
		Confirm     bool    `json:"confirm"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "operation requires explicit confirmation (confirm=true)")
		return
	}
	if req.CPUPercent <= 0 && req.MemoryBytes == nil {
		writeError(w, http.StatusBadRequest, "nothing to apply: provide cpuPercent and/or memoryBytes")
		return
	}
	err := s.eng.CgroupSetLimits(name, req.CPUPercent, req.MemoryBytes)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	stats, _ := s.eng.CgroupStats(name)
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "stats": stats})
}

func (s *Server) handleCgroupAddPID(w http.ResponseWriter, r *http.Request) {
	name, ok := s.cgroupName(w, r)
	if !ok {
		return
	}
	var req struct {
		PID     int  `json:"pid"`
		Confirm bool `json:"confirm"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "operation requires explicit confirmation (confirm=true)")
		return
	}
	if err := s.eng.CgroupAddPID(name, req.PID); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	stats, _ := s.eng.CgroupStats(name)
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "stats": stats})
}

func (s *Server) handleCgroupStats(w http.ResponseWriter, r *http.Request) {
	name, ok := s.cgroupName(w, r)
	if !ok {
		return
	}
	stats, err := s.eng.CgroupStats(name)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleCgroupDelete(w http.ResponseWriter, r *http.Request) {
	name, ok := s.cgroupName(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("confirm") != "true" {
		writeError(w, http.StatusBadRequest, "operation requires explicit confirmation (confirm=true)")
		return
	}
	if err := s.eng.CgroupDelete(name); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.eng.Settings())
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req domain.Settings
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if err := s.eng.UpdateSettings(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.eng.Settings())
}

func (s *Server) handleListExperiments(w http.ResponseWriter, r *http.Request) {
	limit := parseLimit(r, 50)
	items, err := s.eng.ListExperiments(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"experiments": items})
}

func (s *Server) handleCreateExperiment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string                 `json:"name"`
		Scenario    string                 `json:"scenario"`
		DurationSec float64                `json:"durationSec"`
		Parameters  map[string]interface{} `json:"parameters"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	id, err := s.eng.CreateExperiment(req.Name, req.Scenario, req.DurationSec, req.Parameters)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"id": id})
}

func (s *Server) handleRunExperiment(w http.ResponseWriter, r *http.Request) {
	var req engine.RunRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.Name == "" {
		req.Name = "experiment-" + time.Now().Format("20060102-150405")
	}
	id, err := s.eng.RunExperiment(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]interface{}{"id": id, "running": true})
}

func (s *Server) handleGetExperiment(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	exp, err := s.eng.GetExperiment(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

func (s *Server) handleFinishExperiment(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	var req struct {
		Notes string `json:"notes"`
	}
	_ = decodeJSON(w, r, &req)
	if err := s.eng.FinishExperiment(id, req.Notes); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

func (s *Server) handleAddExperimentResult(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	var req struct {
		Results []storage.ExperimentResult `json:"results"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	for _, res := range req.Results {
		if err := s.eng.AddExperimentResult(id, res); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

func (s *Server) handleExperimentCSV(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	lines, err := s.eng.ExperimentCSV(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=experiment-%d.csv", id))
	for _, line := range lines {
		fmt.Fprintln(w, line)
	}
}

func parseLimit(r *http.Request, def int) int {
	v := r.URL.Query().Get("limit")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	if n > 5000 {
		n = 5000
	}
	return n
}
