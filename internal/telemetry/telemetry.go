// Package telemetry gathers lightweight host metrics without CGO.
package telemetry

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Snapshot mirrors the fields expected by MateBot's node heartbeat.
type Data struct {
	CPUCount   int      `json:"cpu_count,omitempty"`
	CPULoad    *float64 `json:"cpu_load"`
	RAMUsedMB  *int64   `json:"ram_used_mb"`
	RAMTotalMB *int64   `json:"ram_total_mb"`
	DiskFreeMB *int64   `json:"disk_free_mb"`
	UptimeSec  *int64   `json:"uptime_sec"`
	OS         string   `json:"os"`
	Arch       string   `json:"arch"`
	Hostname   string   `json:"hostname"`
	Runner     string   `json:"runner"`
}

// Snapshot collects host data. Every probe is best-effort and never panics.
func Snapshot(version string) Data {
	host, _ := os.Hostname()
	disk := diskFreeMB()
	s := Data{
		CPUCount:   runtime.NumCPU(),
		DiskFreeMB: disk,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		Hostname:   host,
		Runner:     version,
	}
	s.CPULoad, s.RAMUsedMB, s.RAMTotalMB, s.UptimeSec = hostMetrics()
	return s
}

func hostMetrics() (*float64, *int64, *int64, *int64) {
	switch runtime.GOOS {
	case "linux":
		return linuxMetrics()
	case "darwin":
		return darwinMetrics()
	default:
		return nil, nil, nil, nil
	}
}

func linuxMetrics() (*float64, *int64, *int64, *int64) {
	var load *float64
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		if fields := strings.Fields(string(raw)); len(fields) > 0 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				rounded := float64(int(v*100+0.5)) / 100
				load = &rounded
			}
		}
	}

	var used, total *int64
	if f, err := os.Open("/proc/meminfo"); err == nil {
		defer f.Close()
		var totalKB, availKB int64
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "MemTotal:"):
				totalKB = parseKB(line)
			case strings.HasPrefix(line, "MemAvailable:"):
				availKB = parseKB(line)
			}
		}
		if totalKB > 0 {
			t := totalKB / 1024
			u := (totalKB - availKB) / 1024
			total, used = &t, &u
		}
	}

	var uptime *int64
	if raw, err := os.ReadFile("/proc/uptime"); err == nil {
		if fields := strings.Fields(string(raw)); len(fields) > 0 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				u := int64(v)
				uptime = &u
			}
		}
	}
	return load, used, total, uptime
}

func parseKB(line string) int64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	v, _ := strconv.ParseInt(fields[1], 10, 64)
	return v
}

func darwinMetrics() (*float64, *int64, *int64, *int64) {
	var load *float64
	if out, err := runShort("sysctl", "-n", "vm.loadavg"); err == nil {
		fields := strings.Fields(strings.Trim(out, "{} "))
		if len(fields) > 0 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				rounded := float64(int(v*100+0.5)) / 100
				load = &rounded
			}
		}
	}

	var total *int64
	if out, err := runShort("sysctl", "-n", "hw.memsize"); err == nil {
		if v, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64); err == nil {
			mb := v / 1048576
			total = &mb
		}
	}
	return load, nil, total, nil
}

func runShort(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}
