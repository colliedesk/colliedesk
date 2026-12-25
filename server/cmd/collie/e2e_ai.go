//go:build e2e

package main

import (
	"os"
	"strconv"
	"time"
)

// End-to-end builds can look for due AI tasks sooner, so a journey sees a draft written without
// waiting out the worker's tick (5 s shipped).
//
//	COLLIEDESK_E2E_AI_TICK_SECONDS   how often the AI worker looks for due tasks
func init() {
	if seconds, err := strconv.Atoi(os.Getenv("COLLIEDESK_E2E_AI_TICK_SECONDS")); err == nil && seconds > 0 {
		aiTickEvery = time.Duration(seconds) * time.Second
	}
}
