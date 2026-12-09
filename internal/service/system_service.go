package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/metrics"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

type SystemStore interface {
	Ping(ctx context.Context) error
	CountApplications(ctx context.Context) (int64, error)
	BackupTo(ctx context.Context, destPath string) (int64, error)
}

type SystemHealth struct {
	Status    string
	Version   string
	DBOK      bool
	UptimeSec int64
	Timestamp time.Time
}

type SystemInfo struct {
	Build             core.BuildInfo
	Hostname          string
	DataDir           string
	AdminAddr         string
	UptimeSec         int64
	ApplicationCount  int64
	CPUCores          int
	MemoryTotalBytes  uint64
	MemoryUsedPercent float64
	DiskTotalBytes    uint64
	DiskUsedPercent   float64
	GPUs              []metrics.GPUInfo
}

type SystemService struct {
	store     SystemStore
	dataDir   string
	adminAddr string
	startedAt time.Time
}

func NewSystemService(store SystemStore, dataDir, adminAddr string) *SystemService {
	return &SystemService{
		store:     store,
		dataDir:   dataDir,
		adminAddr: adminAddr,
		startedAt: time.Now().UTC(),
	}
}

func (s *SystemService) Health(ctx context.Context) SystemHealth {
	dbOK := s.store.Ping(ctx) == nil
	status := "ok"
	if !dbOK {
		status = "degraded"
	}
	return SystemHealth{
		Status:    status,
		Version:   core.Version,
		DBOK:      dbOK,
		UptimeSec: int64(time.Since(s.startedAt).Seconds()),
		Timestamp: time.Now().UTC(),
	}
}

func (s *SystemService) Info(ctx context.Context) (SystemInfo, error) {
	appCount, err := s.store.CountApplications(ctx)
	if err != nil {
		return SystemInfo{}, err
	}

	hostname, _ := os.Hostname()
	info := SystemInfo{
		Build:            core.CurrentBuildInfo(),
		Hostname:         hostname,
		DataDir:          s.dataDir,
		AdminAddr:        s.adminAddr,
		UptimeSec:        int64(time.Since(s.startedAt).Seconds()),
		ApplicationCount: appCount,
		CPUCores:         runtime.NumCPU(),
	}

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm != nil {
		info.MemoryTotalBytes = vm.Total
		info.MemoryUsedPercent = vm.UsedPercent
	}
	if du, err := disk.UsageWithContext(ctx, s.dataDir); err == nil && du != nil {
		info.DiskTotalBytes = du.Total
		info.DiskUsedPercent = du.UsedPercent
	}
	info.GPUs = metrics.ProbeNVIDIA(ctx)

	return info, nil
}

type BackupResult struct {
	Path      string
	SizeBytes int64
	CreatedAt time.Time
}

func (s *SystemService) Backup(ctx context.Context, destPath string) (BackupResult, error) {
	now := time.Now().UTC()
	target := strings.TrimSpace(destPath)
	if target == "" {
		target = filepath.Join(s.dataDir, "backups", fmt.Sprintf("orbix-%s.db", now.Format("20060102-150405")))
	}
	size, err := s.store.BackupTo(ctx, target)
	if err != nil {
		return BackupResult{}, err
	}
	abs, _ := filepath.Abs(target)
	return BackupResult{
		Path:      abs,
		SizeBytes: size,
		CreatedAt: now,
	}, nil
}
