//go:build e2e

package main

import (
	"os"
	"strconv"
	"time"
)

// End-to-end builds can refresh the team report sooner, so a journey sees a reply or a resolve in
// the report without waiting a minute.
//
//	COLLIEDESK_E2E_REPORT_EVERY_SECONDS   how often a workspace's team report facts are refreshed
func init() {
	if seconds, err := strconv.Atoi(os.Getenv("COLLIEDESK_E2E_REPORT_EVERY_SECONDS")); err == nil && seconds > 0 {
		reportEvery = time.Duration(seconds) * time.Second
	}
}
