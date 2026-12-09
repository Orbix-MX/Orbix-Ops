package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

// WaitHealthy polls http://127.0.0.1:<port><cfg.Path> until a 2xx response is returned
// or the configured health-check budget expires.
func WaitHealthy(ctx context.Context, port int, cfg core.HealthCheckConfig, logWriter io.Writer) error {
	path := cfg.Path
	if path == "" {
		path = "/health"
	}
	timeoutSec := cfg.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 5
	}
	intervalSec := cfg.IntervalSec
	if intervalSec <= 0 {
		intervalSec = 10
	}
	retries := cfg.Retries
	if retries <= 0 {
		retries = 3
	}

	budget := time.Duration(intervalSec*retries) * time.Second
	if budget < 5*time.Second {
		budget = 5 * time.Second
	}

	targetURL := fmt.Sprintf("http://127.0.0.1:%d%s", port, path)
	if logWriter != nil {
		fmt.Fprintf(logWriter, "[healthcheck] polling %s (budget=%s)\n", targetURL, budget)
	}

	client := &http.Client{
		Timeout: time.Duration(timeoutSec) * time.Second,
	}

	deadline := time.Now().Add(budget)
	var lastErr error
	attempt := 0

	for time.Now().Before(deadline) {
		attempt++
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return fmt.Errorf("build healthcheck request: %w", err)
		}
		resp, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				if logWriter != nil {
					fmt.Fprintf(logWriter, "[healthcheck] healthy (HTTP %d on attempt %d)\n", resp.StatusCode, attempt)
				}
				return nil
			}
			lastErr = fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
		} else {
			lastErr = err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}

	return fmt.Errorf("health check failed after %d attempts (%s): %v", attempt, targetURL, lastErr)
}
