// Package api exposes the HTTP REST API, WebSocket stream and static frontend.
package api

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"linux-resource-monitor/internal/config"
	"linux-resource-monitor/internal/engine"
)

type Server struct {
	eng *engine.Engine
	cfg config.Config
	mux *http.ServeMux
}

func New(eng *engine.Engine, cfg config.Config) *Server {
	s := &Server{eng: eng, cfg: cfg, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return withCORS(withLogging(s.mux))
}

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /api/v1/health", s.handleHealth)
	m.HandleFunc("GET /api/v1/system/info", s.handleSystemInfo)
	m.HandleFunc("GET /api/v1/dashboard", s.handleDashboard)

	m.HandleFunc("GET /api/v1/processes", s.handleProcesses)
	m.HandleFunc("GET /api/v1/processes/{pid}", s.handleProcessDetail)
	m.HandleFunc("GET /api/v1/processes/{pid}/priority", s.handleGetPriority)
	m.HandleFunc("POST /api/v1/processes/{pid}/renice", s.handleRenice)
	m.HandleFunc("POST /api/v1/processes/{pid}/signal", s.handleSignal)

	m.HandleFunc("GET /api/v1/analytics", s.handleAnalytics)
	m.HandleFunc("GET /api/v1/analytics/history", s.handleAnalyticsHistory)
	m.HandleFunc("GET /api/v1/actions", s.handleActions)
	m.HandleFunc("GET /api/v1/events", s.handleEvents)

	m.HandleFunc("GET /api/v1/ebpf/status", s.handleEBPFStatus)
	m.HandleFunc("GET /api/v1/cgroups/status", s.handleCgroupStatus)
	m.HandleFunc("POST /api/v1/cgroups", s.handleCgroupCreate)
	m.HandleFunc("POST /api/v1/cgroups/{name}/limits", s.handleCgroupLimits)
	m.HandleFunc("POST /api/v1/cgroups/{name}/pids", s.handleCgroupAddPID)
	m.HandleFunc("GET /api/v1/cgroups/{name}/stats", s.handleCgroupStats)
	m.HandleFunc("DELETE /api/v1/cgroups/{name}", s.handleCgroupDelete)

	m.HandleFunc("GET /api/v1/settings", s.handleGetSettings)
	m.HandleFunc("PUT /api/v1/settings", s.handleUpdateSettings)

	m.HandleFunc("GET /api/v1/experiments", s.handleListExperiments)
	m.HandleFunc("POST /api/v1/experiments", s.handleCreateExperiment)
	m.HandleFunc("POST /api/v1/experiments/run", s.handleRunExperiment)
	m.HandleFunc("GET /api/v1/experiments/{id}", s.handleGetExperiment)
	m.HandleFunc("POST /api/v1/experiments/{id}/finish", s.handleFinishExperiment)
	m.HandleFunc("POST /api/v1/experiments/{id}/results", s.handleAddExperimentResult)
	m.HandleFunc("GET /api/v1/experiments/{id}/export.csv", s.handleExperimentCSV)

	m.HandleFunc("GET /ws", s.handleWS)

	s.registerStatic(m)
}

func (s *Server) registerStatic(m *http.ServeMux) {
	dist := s.cfg.StaticDir
	index := filepath.Join(dist, "index.html")
	if _, err := os.Stat(index); err != nil {
		m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/ws" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<html><body style="font-family:sans-serif;padding:2rem">
<h2>Linux Resource Monitor API</h2>
<p>Frontend build not found at <code>`+dist+`</code>.</p>
<p>Build it with <code>make frontend</code> or run the Vite dev server and use the API at <code>/api/v1</code>.</p>
</body></html>`)
		})
		return
	}
	fs := http.FileServer(http.Dir(dist))
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/ws" {
			http.NotFound(w, r)
			return
		}
		clean := filepath.Clean(r.URL.Path)
		candidate := filepath.Join(dist, clean)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		// SPA fallback.
		http.ServeFile(w, r, index)
	})
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write json: %v", err)
	}
}

type apiError struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst interface{}) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/ws" {
			log.Printf("%s %s %s", r.Method, r.URL.Path, r.RemoteAddr)
		}
		next.ServeHTTP(w, r)
	})
}
