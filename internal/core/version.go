package core

import "runtime"

// Build-time metadata overridden via -ldflags.
var (
	Version   = "0.1.0-dev"
	Commit    = "local"
	BuildDate = "unknown"
)

type BuildInfo struct {
	Version   string
	Commit    string
	BuildDate string
	GoVersion string
	OS        string
	Arch      string
}

func CurrentBuildInfo() BuildInfo {
	return BuildInfo{
		Version:   Version,
		Commit:    Commit,
		BuildDate: BuildDate,
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}
