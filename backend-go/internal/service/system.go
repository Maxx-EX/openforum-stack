package service

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/logbuf"
)

// LogBuffer is injected from main so the admin console can show logs.
var LogBuffer = logbuf.New(800)

// SystemStats returns host metrics used by the admin dashboard.
func (s *Service) SystemStats(ctx context.Context) map[string]interface{} {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	totalMem, freeMem := readMemInfo()
	load1, load5, load15 := readLoadAvg()
	diskTotal, diskFree := readDisk("/")

	stats := map[string]interface{}{
		"uptime_seconds": int64(time.Since(startedAt).Seconds()),
		"go_version":     runtime.Version(),
		"go_routines":    runtime.NumGoroutine(),
		"heap_used_mb":   float64(m.HeapAlloc) / (1 << 20),
		"mem_total_mb":   totalMem / (1 << 10),
		"mem_free_mb":    freeMem / (1 << 10),
		"cpu_cores":      runtime.NumCPU(),
		"load1":          load1,
		"load5":          load5,
		"load15":         load15,
		"disk_total_gb":  float64(diskTotal) / (1 << 30),
		"disk_free_gb":   float64(diskFree) / (1 << 30),
		"started_at":     startedAt,
		"edition":        s.Cfg.App.Edition,
		"version":        s.Cfg.App.Version,
	}
	return stats
}

var startedAt = time.Now()

func readMemInfo() (total, free int64) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, _ := strconv.ParseInt(fields[1], 10, 64)
		switch fields[0] {
		case "MemTotal:":
			total = v * 1024
		case "MemAvailable:":
			free = v * 1024
		}
	}
	return
}

func readLoadAvg() (float64, float64, float64) {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0, 0
	}
	fields := strings.Fields(string(b))
	if len(fields) < 3 {
		return 0, 0, 0
	}
	a, _ := strconv.ParseFloat(fields[0], 64)
	c, _ := strconv.ParseFloat(fields[1], 64)
	d, _ := strconv.ParseFloat(fields[2], 64)
	return a, c, d
}

// HealthReport is the /system/health payload.
type HealthReport struct {
	Status   string                    `json:"status"`
	Checks   map[string]ComponentCheck `json:"checks"`
	Uptime   int64                     `json:"uptime_seconds"`
	Version  string                    `json:"version"`
}

// ComponentCheck describes one dependency.
type ComponentCheck struct {
	OK        bool    `json:"ok"`
	LatencyMS float64 `json:"latency_ms"`
	Detail    string  `json:"detail,omitempty"`
}

// Health probes every dependency in parallel-ish and reports degraded state.
func (s *Service) Health(ctx context.Context) *HealthReport {
	rep := &HealthReport{Status: "ok", Checks: map[string]ComponentCheck{},
		Uptime: int64(time.Since(startedAt).Seconds()), Version: s.Cfg.App.Version}
	probe := func(name string, fn func(context.Context) error) {
		start := time.Now()
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		err := fn(cctx)
		c := ComponentCheck{OK: err == nil, LatencyMS: float64(time.Since(start).Microseconds()) / 1000}
		if err != nil {
			c.Detail = truncate(err.Error(), 200)
			rep.Status = "degraded"
			if name == "database" {
				rep.Status = "down"
			}
		}
		rep.Checks[name] = c
	}
	probe("database", func(ctx context.Context) error {
		sqlDB, err := s.DB.DB()
		if err != nil {
			return err
		}
		return sqlDB.PingContext(ctx)
	})
	probe("cache", func(ctx context.Context) error {
		if !s.Cache.Healthy(ctx) {
			return errors.New("cache backend unreachable")
		}
		return s.Cache.Set(ctx, "health:ping", "1", time.Minute)
	})
	probe("storage", func(ctx context.Context) error { return s.Media.Healthy(ctx) })
	probe("ai", func(ctx context.Context) error {
		if !s.Cfg.ModuleEnabled("ai_moderation") || s.AI == nil {
			return nil
		}
		return s.AI.Health(ctx)
	})
	if rep.Status == "ok" && LogBuffer != nil {
		// Surface the last error line, if any, in the detail payload.
		lines := LogBuffer.Tail(50)
		for i := len(lines) - 1; i >= 0; i-- {
			if strings.Contains(lines[i], `"level":"error"`) {
				rep.Checks["last_error"] = ComponentCheck{OK: true, Detail: truncate(lines[i], 300)}
				break
			}
		}
	}
	return rep
}

func isNotExist(err error) bool {
	return strings.Contains(err.Error(), "not found") || strings.Contains(err.Error(), "NoSuchKey") ||
		os.IsNotExist(err)
}

// RecentLogs exposes the in-memory ring for the admin console.
func (s *Service) RecentLogs(lines int) []string {
	if lines <= 0 || lines > 500 {
		lines = 200
	}
	return LogBuffer.Tail(lines)
}

// EnabledModules reports the resolved module graph to the frontend.
func (s *Service) EnabledModules(ctx context.Context) map[string]interface{} {
	out := map[string]interface{}{"edition": s.Cfg.App.Edition, "modules": map[string]bool{}}
	enabled := map[string]bool{}
	for _, name := range config.AllModules {
		on := s.Cfg.ModuleEnabled(name)
		enabled[name] = on
		out["modules"].(map[string]bool)[name] = on
	}
	return out
}

