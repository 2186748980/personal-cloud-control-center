package main

// Local /proc collection for real mode. Chosen over the Beszel hub API:
// unauthenticated Beszel record lists return empty (verified 2026-12-22
// against 127.0.0.1:8090), authenticated scraping would require storing
// the Beszel password in this panel and breaks once MFA is bound. /proc
// needs no credential and no extra agent; Beszel stays the history UI.

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type cpuSample struct {
	total uint64
	idle  uint64
	at    time.Time
}

type netSample struct {
	rxBytes uint64
	txBytes uint64
	at      time.Time
}

func readProcFile(root, name string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, name))
	return string(b), err
}

// parseCPUStat returns total and idle jiffies from the aggregate cpu line.
func parseCPUStat(content string) (total, idle uint64, ok bool) {
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "cpu" {
			continue
		}
		for i, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				return 0, 0, false
			}
			total += v
			if i == 3 || i == 4 { // idle + iowait
				idle += v
			}
		}
		return total, idle, total > 0
	}
	return 0, 0, false
}

func cpuPercent(prev, cur cpuSample) float64 {
	if cur.total <= prev.total {
		return 0
	}
	dTotal := float64(cur.total - prev.total)
	dIdle := float64(cur.idle - prev.idle)
	pct := (1 - dIdle/dTotal) * 100
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// parseMeminfo returns total and available KiB.
func parseMeminfo(content string) (totalKB, availKB uint64) {
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, _ := strconv.ParseUint(fields[1], 10, 64)
		switch fields[0] {
		case "MemTotal:":
			totalKB = v
		case "MemAvailable:":
			availKB = v
		}
	}
	return totalKB, availKB
}

// parseNetDev sums rx/tx bytes over non-loopback interfaces.
func parseNetDev(content string) (rx, tx uint64) {
	for _, line := range strings.Split(content, "\n") {
		name, rest, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" || name == "lo" {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		r, err1 := strconv.ParseUint(fields[0], 10, 64)
		t, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 == nil && err2 == nil {
			rx += r
			tx += t
		}
	}
	return rx, tx
}

func parseUptime(content string) float64 {
	fields := strings.Fields(content)
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}

func parseLoad1(content string) float64 {
	fields := strings.Fields(content)
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}

func formatUptime(seconds float64) string {
	if seconds <= 0 {
		return ""
	}
	d := int(seconds) / 86400
	h := (int(seconds) % 86400) / 3600
	m := (int(seconds) % 3600) / 60
	switch {
	case d > 0:
		return fmt.Sprintf("%d days, %d hours", d, h)
	case h > 0:
		return fmt.Sprintf("%d hours, %d minutes", h, m)
	default:
		return fmt.Sprintf("%d minutes", m)
	}
}

const gib = 1024 * 1024 * 1024

func diskUsage(path string) (usedGB, totalGB float64, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	total := float64(st.Blocks) * float64(st.Bsize)
	free := float64(st.Bavail) * float64(st.Bsize)
	return (total - free) / gib, total / gib, nil
}

func parseOSRelease(content string) string {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			return strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
		}
	}
	return ""
}
