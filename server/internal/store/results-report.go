package store

import (
	"context"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/jackc/pgx/v5"
)

// ReadReport returns the group of the team report of the days from to to in the workspace's timezone
// (either may be empty: the last 30 days), with at most tagLimit tag rows (0: every tag). A period it
// cannot cover is a *results.PeriodError. Everything is read in one transaction.
func (s *Store) ReadReport(ctx context.Context, workspaceID, from, to string, group results.ReportGroup, tagLimit int, now time.Time) (results.Report, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (results.Report, error) {
		setting, err := results.ReadReportSetting(ctx, tx, workspaceID)
		if err != nil {
			return results.Report{}, err
		}
		period, err := results.ParseReportPeriod(now, results.Location(setting.Timezone), from, to)
		if err != nil {
			return results.Report{}, err
		}
		return results.ReadReport(ctx, tx, workspaceID, setting, period, group, tagLimit)
	})
}
