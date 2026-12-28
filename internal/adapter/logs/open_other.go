//go:build !windows

package logs

import "os"

func openShared(path string) (*os.File, error) { return os.Open(path) }
