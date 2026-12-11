/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package shared

import (
	"context"
	"fmt"
	"time"
)

func PollMetrics(ctx context.Context, interval time.Duration, check func() error) error {
	var last error
	for {
		if ctx.Err() != nil {
			return fmt.Errorf("metrics check timed out or canceled: %w (last error: %v)", ctx.Err(), last)
		}
		last = check()
		if last == nil {
			return nil
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}
