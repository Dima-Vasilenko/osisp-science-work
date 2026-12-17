// Package config loads application configuration from defaults, an optional
// JSON file and environment variable overrides.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"linux-resource-monitor/internal/domain"
)

type Config struct {
	ListenAddr             string                 `json:"listenAddr"`
	ProcRoot               string                 `json:"procRoot"`
	SysRoot                string                 `json:"sysRoot"`
	DBPath                 string                 `json:"dbPath"`
	StaticDir              string                 `json:"staticDir"`
	SampleInterval         time.Duration          `json:"-"`
	SampleIntervalMs       int                    `json:"sampleIntervalMs"`
	PersistenceInterval    time.Duration          `json:"-"`
	PersistenceIntervalSec int                    `json:"persistenceIntervalSec"`
	HistoryRetention       time.Duration          `json:"-"`
	HistoryRetentionHours  int                    `json:"historyRetentionHours"`
	HistoryPointLimit      int                    `json:"historyPointLimit"`
	EBPFObject             string                 `json:"ebpfObject"`
	EBPFEnabled            bool                   `json:"ebpfEnabled"`
	CgroupRoot             string                 `json:"cgroupRoot"`
	CgroupTestPrefix       string                 `json:"cgroupTestPrefix"`
	Analytics              domain.AnalyticsConfig `json:"analytics"`
}

func Default() Config {
	return Config{
		ListenAddr:             "127.0.0.1:8080",
		ProcRoot:               "/proc",
		SysRoot:                "/sys",
		DBPath:                 "data/monitor.db",
		StaticDir:              "frontend/dist",
		SampleIntervalMs:       1000,
		PersistenceIntervalSec: 5,
		HistoryRetentionHours:  24,
		HistoryPointLimit:      720,
		EBPFObject:             "ebpf/proc_events.bpf.o",
		EBPFEnabled:            true,
		CgroupRoot:             "/sys/fs/cgroup",
		CgroupTestPrefix:       "lrm-test-",
		Analytics: domain.AnalyticsConfig{
			CPUThresholdPercent:        85,
			CPUSustainSamples:          3,
			MemoryThresholdPercent:     90,
			ProcessCPUThresholdPercent: 60,
			MemoryGrowthMBPerMin:       50,
			MemoryGrowthSamples:        5,
			DiskReadMBPerSec:           200,
			DiskWriteMBPerSec:          200,
			NetworkMBPerSec:            100,
			CooldownSeconds:            60,
		},
	}
}

// Load reads defaults, then applies a JSON config file if path is non-empty,
// then applies environment overrides.
func Load(path string) (Config, error) {
	cfg := Default()
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return cfg, fmt.Errorf("read config %s: %w", path, err)
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			return cfg, fmt.Errorf("parse config %s: %w", path, err)
		}
	}
	applyEnv(&cfg)
	cfg.normalize()
	return cfg, nil
}

func (c *Config) normalize() {
	if c.SampleIntervalMs <= 0 {
		c.SampleIntervalMs = 1000
	}
	if c.PersistenceIntervalSec <= 0 {
		c.PersistenceIntervalSec = 5
	}
	if c.HistoryRetentionHours <= 0 {
		c.HistoryRetentionHours = 24
	}
	if c.HistoryPointLimit <= 0 {
		c.HistoryPointLimit = 720
	}
	c.SampleInterval = time.Duration(c.SampleIntervalMs) * time.Millisecond
	c.PersistenceInterval = time.Duration(c.PersistenceIntervalSec) * time.Second
	c.HistoryRetention = time.Duration(c.HistoryRetentionHours) * time.Hour
}

func applyEnv(c *Config) {
	set := func(key string, fn func(string)) {
		if v, ok := os.LookupEnv(key); ok && v != "" {
			fn(v)
		}
	}
	set("LRM_LISTEN_ADDR", func(v string) { c.ListenAddr = v })
	set("LRM_PROC_ROOT", func(v string) { c.ProcRoot = v })
	set("LRM_SYS_ROOT", func(v string) { c.SysRoot = v })
	set("LRM_DB_PATH", func(v string) { c.DBPath = v })
	set("LRM_STATIC_DIR", func(v string) { c.StaticDir = v })
	set("LRM_EBPF_OBJECT", func(v string) { c.EBPFObject = v })
	set("LRM_CGROUP_ROOT", func(v string) { c.CgroupRoot = v })
	set("LRM_SAMPLE_INTERVAL_MS", func(v string) {
		if n, err := strconv.Atoi(v); err == nil {
			c.SampleIntervalMs = n
		}
	})
	set("LRM_EBPF_ENABLED", func(v string) {
		c.EBPFEnabled = v == "1" || v == "true"
	})
}

// Settings returns the API-facing settings derived from the config.
func (c Config) Settings() domain.Settings {
	return domain.Settings{
		SampleIntervalMs:       c.SampleIntervalMs,
		HistoryPointLimit:      c.HistoryPointLimit,
		HistoryRetentionHours:  c.HistoryRetentionHours,
		PersistenceIntervalSec: c.PersistenceIntervalSec,
		Analytics:              c.Analytics,
		EBPFEnabled:            c.EBPFEnabled,
	}
}
