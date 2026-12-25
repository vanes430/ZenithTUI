package tui

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// hostStats holds sampled host/process metrics for the dashboard.
type hostStats struct {
	hostRAMUsedMB  int64
	hostRAMTotalMB int64
	hostRAMPct     float64
	load1          float64
	load5          float64
	load15         float64
	procAllocMB    int64
	procSysMB      int64
	goroutines     int
	startTime      time.Time
}

// sampleStats reads /proc once and returns the current snapshot. Every field
// degrades gracefully when /proc is unavailable (e.g. non-Linux hosts).
func sampleStats() hostStats {
	stats := hostStats{
		startTime: time.Now(),
	}

	var memoryStats runtime.MemStats
	runtime.ReadMemStats(&memoryStats)
	stats.procAllocMB = int64(memoryStats.Alloc) / (1024 * 1024)
	stats.procSysMB = int64(memoryStats.Sys) / (1024 * 1024)
	stats.goroutines = runtime.NumGoroutine()

	stats.sampleMemoryInfo()
	stats.sampleLoadAverage()
	return stats
}

// sampleMemoryInfo parses /proc/meminfo for MemTotal/MemAvailable.
func (stats *hostStats) sampleMemoryInfo() {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return
	}
	defer file.Close()

	var totalKB, availKB int64
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "MemTotal:"):
			totalKB = parseMeminfoKB(line)
		case strings.HasPrefix(line, "MemAvailable:"):
			availKB = parseMeminfoKB(line)
		}
		if totalKB > 0 && availKB > 0 {
			break
		}
	}
	if totalKB <= 0 {
		return
	}
	stats.hostRAMTotalMB = totalKB / 1024
	usedKB := totalKB - availKB
	if usedKB < 0 {
		usedKB = 0
	}
	stats.hostRAMUsedMB = usedKB / 1024
	stats.hostRAMPct = 100 * float64(usedKB) / float64(totalKB)
}

// parseMeminfoKB extracts the kB value from a "/proc/meminfo" line such as
// "MemTotal:       16384000 kB".
func parseMeminfoKB(line string) int64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	value, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return value
}

// sampleLoadAverage parses /proc/loadavg for the 1/5/15 minute averages.
func (stats *hostStats) sampleLoadAverage() {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return
	}
	if value, err := strconv.ParseFloat(fields[0], 64); err == nil {
		stats.load1 = value
	}
	if value, err := strconv.ParseFloat(fields[1], 64); err == nil {
		stats.load5 = value
	}
	if value, err := strconv.ParseFloat(fields[2], 64); err == nil {
		stats.load15 = value
	}
}

// uptime formats the process uptime as HH:MM:SS.
func (stats hostStats) uptime() time.Duration {
	return time.Since(stats.startTime)
}
