package metrics

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type GPUInfo struct {
	Index           int
	Name            string
	UtilizationPct  float64
	MemoryUsedMB    uint64
	MemoryTotalMB   uint64
	TemperatureC    float64
}

// ProbeNVIDIA collects real NVIDIA GPU telemetry via nvidia-smi when available.
// If no NVIDIA GPU or driver is present, it returns an empty slice cleanly without error.
func ProbeNVIDIA(ctx context.Context) []GPUInfo {
	smi, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	out, err := exec.CommandContext(probeCtx, smi,
		"--query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu",
		"--format=csv,noheader,nounits",
	).Output()
	if err != nil {
		return nil
	}

	var gpus []GPUInfo
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 6 {
			continue
		}
		idx, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
		util, _ := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		memUsed, _ := strconv.ParseUint(strings.TrimSpace(parts[3]), 10, 64)
		memTotal, _ := strconv.ParseUint(strings.TrimSpace(parts[4]), 10, 64)
		temp, _ := strconv.ParseFloat(strings.TrimSpace(parts[5]), 64)
		gpus = append(gpus, GPUInfo{
			Index:          idx,
			Name:           strings.TrimSpace(parts[1]),
			UtilizationPct: util,
			MemoryUsedMB:   memUsed,
			MemoryTotalMB:  memTotal,
			TemperatureC:   temp,
		})
	}
	return gpus
}
