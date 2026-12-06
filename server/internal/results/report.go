package results

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The team report (#121, docs/internals/results.md "Team report"): for a period of calendar days in the
// workspace's timezone, conversations created and resolved, first response time and time to resolve, in
// total, per assignee and per tag. It reads report_conversations, facts the worker refreshes every minute
// through the same definitions as the results page (liveFacts, loadChanges); the assignee and the tags
// are read live.

const (
	// ReportBatch is the most conversations one refresh transaction counts.
	ReportBatch = 5000
	// ReportMaxDays is the longest period a report covers.
	ReportMaxDays = 366
	// ReportDefaultDays is the period without from and to: the last 30 days, today included.
	ReportDefaultDays = 30
	// MaxReportTags bounds the tag rows of an answer; the CSV holds every tag.
	MaxReportTags = 200
	// reportOverlap is how far before its last mark a refresh looks again for changes, so a write
	// stamped just before the mark but committed after it is not missed.
	reportOverlap = time.Minute
	// reportLateArrival is how long before its last mark a refresh looks for a conversation stamped in
	// the past that it has no facts for (a message a channel received earlier and delivered late).
	reportLateArrival = 3 * Day
)

// ErrReportNotReady: the first count of a workspace's history is still running, so a list or file of
// the report would hold nothing and look like a real "0".
var ErrReportNotReady = errors.New("the team report is still counting the workspace's history")

// reportBatch is ReportBatch; a test makes it smaller.
var reportBatch = ReportBatch

// Report metrics name the counts a report row opens in the inbox (the report filter).
const (
	ReportCreated  = "created"
	ReportAnswered = "answered"
	ReportWaiting  = "waiting"
	ReportResolved = "resolved"
)

// ReportMetrics are the metrics of the report filter.
var ReportMetrics = []string{ReportCreated, ReportAnswered, ReportWaiting, ReportResolved}

// lastResolution is a conversation's last entry into resolved or closed from another status (a close of a
// resolved conversation does not move it), while its last status is still resolved or closed; nil otherwise.
func lastResolution(changes []StatusChange) *time.Time {
	if len(changes) == 0 || !resolvedStatus(changes[len(changes)-1].To) {
		return nil
	}
	for i := len(changes) - 1; i >= 0; i-- {
		if !resolvedStatus(changes[i].From) && resolvedStatus(changes[i].To) {
			at := changes[i].At
			return &at
		}
	}
	return nil
}

// PeriodError is a period the report cannot cover; its message says how to fix it.
type PeriodError struct{ Message string }

func (e *PeriodError) Error() string { return e.Message }

// periodFix is what a refused period answers.
const periodFix = "from and to are days (YYYY-MM-DD) in the workspace's timezone, from on or before to, to no later than today there, " +
	"at most 366 days apart; leave both out for the last 30 days."

// ReportPeriod is a period of calendar days in a timezone, [Start, End) as instants.
type ReportPeriod struct {
	From, To   string
	Start, End time.Time
}

// ParseReportPeriod reads from and to (either may be empty) as days in loc, today (at now) the latest.
func ParseReportPeriod(now time.Time, loc *time.Location, from, to string) (ReportPeriod, error) {
	local := now.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	day := func(value string) (time.Time, error) {
		parsed, err := time.ParseInLocation(DateLayout, value, loc)
		if err != nil || parsed.Format(DateLayout) != value {
			return time.Time{}, &PeriodError{fmt.Sprintf("%q is not a day. %s", value, periodFix)}
		}
		return parsed, nil
	}
	var first, last time.Time
	var err error
	switch {
	case to == "":
		last = today
	default:
		if last, err = day(to); err != nil {
			return ReportPeriod{}, err
		}
	}
	switch {
	case from == "":
		first = last.AddDate(0, 0, 1-ReportDefaultDays)
	default:
		if first, err = day(from); err != nil {
			return ReportPeriod{}, err
		}
	}
	if last.After(today) {
		return ReportPeriod{}, &PeriodError{fmt.Sprintf("to is after today (%s in %s). %s", today.Format(DateLayout), loc, periodFix)}
	}
	if first.After(last) {
		return ReportPeriod{}, &PeriodError{"from is after to. " + periodFix}
	}
	if days := daysBetween(first, last) + 1; days > ReportMaxDays {
		return ReportPeriod{}, &PeriodError{fmt.Sprintf("The period has %d days. %s", days, periodFix)}
	}
	end := time.Date(last.Year(), last.Month(), last.Day()+1, 0, 0, 0, 0, loc)
	return ReportPeriod{From: first.Format(DateLayout), To: last.Format(DateLayout), Start: first.UTC(), End: end.UTC()}, nil
}

// daysBetween counts calendar days from a to b, whatever the clock change between them.
func daysBetween(a, b time.Time) int {
	ua := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	ub := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(ub.Sub(ua) / Day)
}

// RefreshReport brings a workspace's report facts up to date, in the workspace's transaction. The first
// time it counts the workspace's history, ReportBatch conversations per call, going on from where the last
// call stopped; more says another call is needed. After that it counts again only the conversations that
// changed since its last mark (with an overlap), and sets the mark to the moment it started.
func RefreshReport(ctx context.Context, tx pgx.Tx, workspaceID string) (more bool, err error) {
	if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout='30s'`); err != nil {
		return false, err
	}
	var m time.Time
	var until, cursorCreated, since *time.Time
	var cursorID *string
	if err := tx.QueryRow(ctx, `SELECT now(),report_until,report_backfill_created,report_backfill_id::text,report_backfill_since
		FROM results_state WHERE workspace_id=$1`, workspaceID).Scan(&m, &until, &cursorCreated, &cursorID, &since); err != nil {
		return false, fmt.Errorf("read report state: %w", err)
	}
	m = m.UTC()
	if until == nil {
		return backfillReport(ctx, tx, workspaceID, m, cursorCreated, cursorID, since)
	}
	from := until.Add(-reportOverlap)
	// The changes queued by the triggers (an assignee, a tag): read first, so the facts written below see
	// them, and deleted by id at the end, so one queued meanwhile waits for the next refresh.
	queued, err := readQueuedChanges(ctx, tx, workspaceID)
	if err != nil {
		return false, err
	}
	// What changes a fact bumps the conversation's updated_at (a message, a move, a status, spam, a
	// merge), records a status change, or decides an AI draft that sent itself (the reply stops counting
	// as the team's); docs/internals/results.md lists each write. A channel opens a conversation stamped
	// with when its message was received, which may be before the mark: a recent conversation the report
	// would count and has no facts for is counted too.
	rows, err := tx.Query(ctx, `SELECT id::text FROM conversations WHERE workspace_id=$1 AND updated_at>$2
		UNION SELECT conversation_id::text FROM conversation_status_changes WHERE workspace_id=$1 AND changed_at>$2
		UNION SELECT conversation_id::text FROM ai_drafts WHERE workspace_id=$1 AND outcome='auto_sent' AND decided_at>$2
		UNION SELECT c.id::text FROM conversations c WHERE c.workspace_id=$1 AND c.created_at>$3 AND `+liveCohort+` AND c.merged_into_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM report_conversations r WHERE r.workspace_id=c.workspace_id AND r.conversation_id=c.id)
		UNION SELECT conversation_id::text FROM report_changes WHERE workspace_id=$1 AND id=ANY($4::bigint[])`,
		workspaceID, from, until.Add(-reportLateArrival), queued)
	if err != nil {
		return false, fmt.Errorf("find changed conversations: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return false, fmt.Errorf("find changed conversations: %w", err)
	}
	for start := 0; start < len(ids); start += reportBatch {
		if err := writeReportFacts(ctx, tx, workspaceID, ids[start:min(start+reportBatch, len(ids))], m); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE results_state SET report_until=$2 WHERE workspace_id=$1`, workspaceID, m); err != nil {
		return false, fmt.Errorf("mark the report refreshed: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM report_changes WHERE workspace_id=$1 AND id=ANY($2::bigint[])`, workspaceID, queued); err != nil {
		return false, fmt.Errorf("clear the report's queued changes: %w", err)
	}
	return false, nil
}

// readQueuedChanges are the ids of the changes the triggers queued for the report.
func readQueuedChanges(ctx context.Context, tx pgx.Tx, workspaceID string) ([]int64, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM report_changes WHERE workspace_id=$1`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("read the report's queued changes: %w", err)
	}
	queued, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, fmt.Errorf("read the report's queued changes: %w", err)
	}
	return queued, nil
}

func backfillReport(ctx context.Context, tx pgx.Tx, workspaceID string, m time.Time, cursorCreated *time.Time, cursorID *string, since *time.Time) (bool, error) {
	if since == nil {
		since = &m
	}
	query := `SELECT c.id::text,c.created_at FROM conversations c WHERE c.workspace_id=$1 AND ` + liveCohort
	args := []any{workspaceID, reportBatch}
	if cursorCreated != nil && cursorID != nil {
		query += ` AND (c.created_at,c.id)>($3,$4::uuid)`
		args = append(args, *cursorCreated, *cursorID)
	}
	rows, err := tx.Query(ctx, query+` ORDER BY c.created_at,c.id LIMIT $2`, args...)
	if err != nil {
		return false, fmt.Errorf("read conversations to count: %w", err)
	}
	var ids []string
	var lastCreated time.Time
	for rows.Next() {
		var id string
		if err := rows.Scan(&id, &lastCreated); err != nil {
			rows.Close()
			return false, fmt.Errorf("read conversations to count: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("read conversations to count: %w", err)
	}
	if err := writeReportFacts(ctx, tx, workspaceID, ids, m); err != nil {
		return false, err
	}
	if len(ids) < reportBatch {
		// Done: the next refresh looks for every change since the backfill began.
		_, err := tx.Exec(ctx, `UPDATE results_state SET report_until=$2,report_backfill_created=NULL,report_backfill_id=NULL,report_backfill_since=NULL
			WHERE workspace_id=$1`, workspaceID, *since)
		return false, err
	}
	_, err = tx.Exec(ctx, `UPDATE results_state SET report_backfill_created=$2,report_backfill_id=$3::uuid,report_backfill_since=$4 WHERE workspace_id=$1`,
		workspaceID, lastCreated, ids[len(ids)-1], *since)
	return true, err
}

// writeReportFacts counts ids again measured at m: a conversation the report counts gets its facts, any
// other (gone to Spam, merged into another, not started by a customer) leaves the table.
func writeReportFacts(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string, m time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, liveFacts+`
		WHERE c.workspace_id=$1 AND c.id=ANY($3::uuid[]) AND `+liveCohort+` AND c.merged_into_id IS NULL`, workspaceID, m, ids)
	if err != nil {
		return fmt.Errorf("read report facts: %w", err)
	}
	conversations, err := scanConversations(rows, nil, true)
	if err != nil {
		return err
	}
	if err := loadChanges(ctx, tx, workspaceID, conversations, m); err != nil {
		return err
	}
	kept := make([]string, len(conversations))
	created := make([]time.Time, len(conversations))
	incoming := make([]time.Time, len(conversations))
	replies := make([]*time.Time, len(conversations))
	answered := make([]bool, len(conversations))
	resolved := make([]*time.Time, len(conversations))
	for i, c := range conversations {
		kept[i], created[i], incoming[i], replies[i], answered[i] = c.ID, c.CreatedAt, c.FirstIncoming, c.FirstReply, c.AIAnswered
		resolved[i] = lastResolution(c.Changes)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM report_conversations WHERE workspace_id=$1 AND conversation_id=ANY($2::uuid[]) AND NOT conversation_id=ANY($3::uuid[])`,
		workspaceID, ids, kept); err != nil {
		return fmt.Errorf("remove report facts: %w", err)
	}
	// The assignee and the tags are read by this statement, after any change queued before it.
	if _, err := tx.Exec(ctx, `INSERT INTO report_conversations(workspace_id,conversation_id,created_at,first_incoming_at,first_reply_at,ai_answered,resolved_at,assignee_id,tag_ids)
		SELECT $1,u.id,u.created,u.incoming,u.reply,u.ai,u.resolved,c.assignee_id,
			ARRAY(SELECT t.tag_id FROM conversation_tags t WHERE t.workspace_id=c.workspace_id AND t.conversation_id=c.id ORDER BY t.tag_id)
		FROM unnest($2::uuid[],$3::timestamptz[],$4::timestamptz[],$5::timestamptz[],$6::boolean[],$7::timestamptz[]) u(id,created,incoming,reply,ai,resolved)
		JOIN conversations c ON c.workspace_id=$1 AND c.id=u.id
		ON CONFLICT (workspace_id,conversation_id) DO UPDATE SET created_at=EXCLUDED.created_at,first_incoming_at=EXCLUDED.first_incoming_at,
			first_reply_at=EXCLUDED.first_reply_at,ai_answered=EXCLUDED.ai_answered,resolved_at=EXCLUDED.resolved_at,
			assignee_id=EXCLUDED.assignee_id,tag_ids=EXCLUDED.tag_ids
		WHERE (report_conversations.created_at,report_conversations.first_incoming_at,report_conversations.first_reply_at,report_conversations.ai_answered,
				report_conversations.resolved_at,report_conversations.assignee_id,report_conversations.tag_ids)
			IS DISTINCT FROM (EXCLUDED.created_at,EXCLUDED.first_incoming_at,EXCLUDED.first_reply_at,EXCLUDED.ai_answered,EXCLUDED.resolved_at,
				EXCLUDED.assignee_id,EXCLUDED.tag_ids)`,
		workspaceID, kept, created, incoming, replies, answered, resolved); err != nil {
		return fmt.Errorf("write report facts: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM report_conversation_tags WHERE workspace_id=$1 AND conversation_id=ANY($2::uuid[])`, workspaceID, kept); err != nil {
		return fmt.Errorf("write report facts by tag: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO report_conversation_tags(workspace_id,conversation_id,tag_id,created_at,first_reply_seconds,ai_answered,resolved_at,resolve_seconds)
		SELECT r.workspace_id,r.conversation_id,t.tag_id,r.created_at,r.first_reply_seconds,r.ai_answered,r.resolved_at,r.resolve_seconds
		FROM report_conversations r LEFT JOIN LATERAL unnest(r.tag_ids) t(tag_id) ON true
		WHERE r.workspace_id=$1 AND r.conversation_id=ANY($2::uuid[])`, workspaceID, kept); err != nil {
		return fmt.Errorf("write report facts by tag: %w", err)
	}
	return nil
}

// ReportDuration is a median and p90 in whole seconds, nil below MinSample.
type ReportDuration struct {
	MedianSeconds *int64 `json:"median_seconds"`
	P90Seconds    *int64 `json:"p90_seconds"`
}

// ReportNumbers are one row of the report. Field names are the API's (ResultsReportNumbers).
type ReportNumbers struct {
	Created       int            `json:"created"`
	Answered      int            `json:"answered"`
	Waiting       int            `json:"waiting"`
	FirstResponse ReportDuration `json:"first_response"`
	Resolved      int            `json:"resolved"`
	Resolution    ReportDuration `json:"resolution"`
}

func (n ReportNumbers) empty() bool { return n.Created == 0 && n.Resolved == 0 }

// ReportAgent is a team member's row; Agent nil is Unassigned.
type ReportAgent struct {
	Agent  *AgentName `json:"agent"`
	Active bool       `json:"active"`
	ReportNumbers
}

// ReportTag is a tag's row; Tag nil is No tag.
type ReportTag struct {
	Tag *ReportTagName `json:"tag"`
	ReportNumbers
}

// ReportTagName is a tag by id and name.
type ReportTagName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Report is the team report of a period (contracts/openapi.yaml ResultsReport).
type Report struct {
	From         string        `json:"from"`
	To           string        `json:"to"`
	Timezone     string        `json:"timezone"`
	StartsAt     time.Time     `json:"starts_at"`
	EndsAt       time.Time     `json:"ends_at"`
	ResolvedFrom time.Time     `json:"resolved_from"`
	UpdatedAt    *time.Time    `json:"updated_at"`
	Ready        bool          `json:"ready"`
	Total        ReportNumbers `json:"total"`
	ByAgent      []ReportAgent `json:"by_agent"`
	ByTag        []ReportTag   `json:"by_tag"`
	TagsTotal    int           `json:"tags_total"`
}

// ReportSetting is what a report reads of the workspace before its period: its timezone, when its status
// history starts and when the facts were last refreshed.
type ReportSetting struct {
	Timezone     string
	HistorySince time.Time
	UpdatedAt    *time.Time
}

// ReadReportSetting reads a workspace's ReportSetting.
func ReadReportSetting(ctx context.Context, tx pgx.Tx, workspaceID string) (ReportSetting, error) {
	var setting ReportSetting
	if err := tx.QueryRow(ctx, `SELECT w.timezone,w.status_history_since,s.report_until FROM workspaces w
		LEFT JOIN results_state s ON s.workspace_id=w.id WHERE w.id=$1`, workspaceID).Scan(&setting.Timezone, &setting.HistorySince, &setting.UpdatedAt); err != nil {
		return setting, fmt.Errorf("read the report's workspace: %w", err)
	}
	setting.HistorySince, setting.UpdatedAt = setting.HistorySince.UTC(), utc(setting.UpdatedAt)
	return setting, nil
}

// ResolvedFrom is where a period's resolutions are counted from: its start, or the start of the
// workspace's status history when that is later.
func (s ReportSetting) ResolvedFrom(period ReportPeriod) time.Time {
	if s.HistorySince.After(period.Start) {
		return s.HistorySince
	}
	return period.Start
}

// reportFacts reads, in one pass, the facts of the conversations created in the period ($2 to $3) or
// resolved in it ($4 to $3), with their assignee and tags. Durations are the whole seconds the table keeps,
// as median and p90 take them in Go.
const reportFacts = `SELECT r.assignee_id,
		r.created_at>=$2 AND r.created_at<$3 AS created,r.first_reply_seconds AS reply,
		r.first_reply_seconds IS NULL AND NOT r.ai_answered AS waiting,
		r.resolved_at>=$4 AND r.resolved_at<$3 AS resolved,r.resolve_seconds AS resolve
	FROM report_conversations r
	WHERE r.workspace_id=$1 AND ((r.created_at>=$2 AND r.created_at<$3) OR (r.resolved_at>=$4 AND r.resolved_at<$3))`

// reportAggregates: of the created, the count, the answered, the waiting, the median (floor of the
// continuous median, the mean of the two middle values for an even count) and the nearest-rank p90 of
// the first reply; of the resolved, the count, the median and the p90 of the resolve.
const reportAggregates = `count(*) FILTER (WHERE f.created),count(f.reply) FILTER (WHERE f.created),count(*) FILTER (WHERE f.created AND f.waiting),
	floor(percentile_cont(0.5) WITHIN GROUP (ORDER BY f.reply) FILTER (WHERE f.created))::bigint,
	percentile_disc(0.9) WITHIN GROUP (ORDER BY f.reply) FILTER (WHERE f.created),
	count(*) FILTER (WHERE f.resolved),
	floor(percentile_cont(0.5) WITHIN GROUP (ORDER BY f.resolve) FILTER (WHERE f.resolved))::bigint,
	percentile_disc(0.9) WITHIN GROUP (ORDER BY f.resolve) FILTER (WHERE f.resolved)`

const (
	// reportTotalKey keys the total in the rows by assignee.
	reportTotalKey = "\x00total"
	// reportNoneKey keys Unassigned and No tag.
	reportNoneKey = ""
)

type reportGroup struct {
	count, timed, waiting int
	median, p90           *int64
}

// reportGroups are the created and resolved numbers of each assignee (and the total) and each tag.
type reportGroups struct {
	createdByAgent, resolvedByAgent, createdByTag, resolvedByTag map[string]reportGroup
}

const reportGroupsQuery = `WITH f AS (` + reportFacts + `),
	ft AS (SELECT r.tag_id,r.created_at>=$2 AND r.created_at<$3 AS created,r.first_reply_seconds AS reply,
			r.first_reply_seconds IS NULL AND NOT r.ai_answered AS waiting,r.resolved_at>=$4 AND r.resolved_at<$3 AS resolved,r.resolve_seconds AS resolve
		FROM report_conversation_tags r
		WHERE r.workspace_id=$1 AND ((r.created_at>=$2 AND r.created_at<$3) OR (r.resolved_at>=$4 AND r.resolved_at<$3)))
	SELECT false,COALESCE(f.assignee_id::text,''),GROUPING(f.assignee_id)=1,` + reportAggregates + ` FROM f GROUP BY GROUPING SETS ((f.assignee_id),())
	UNION ALL
	SELECT true,COALESCE(f.tag_id::text,''),false,` + reportAggregates + ` FROM ft f GROUP BY f.tag_id`

// readReportGroups reads every number of the report in one statement: the facts once, grouped by
// assignee with the total, and by tag.
func readReportGroups(ctx context.Context, tx pgx.Tx, workspaceID string, start, end, resolvedFrom time.Time) (reportGroups, error) {
	groups := reportGroups{map[string]reportGroup{}, map[string]reportGroup{}, map[string]reportGroup{}, map[string]reportGroup{}}
	// A year of a busy team is 100,000 facts sorted for each median: in the default work_mem (4 MB) the
	// sorts spill to disk and take twice the budget (docs/internals/performance.md "Team report budget").
	if _, err := tx.Exec(ctx, `SET LOCAL work_mem='32MB'`); err != nil {
		return groups, fmt.Errorf("read the team report: %w", err)
	}
	rows, err := tx.Query(ctx, reportGroupsQuery, workspaceID, start, end, resolvedFrom)
	if err != nil {
		return groups, fmt.Errorf("read the team report: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var byTag, total bool
		var key string
		var created, resolved reportGroup
		if err := rows.Scan(&byTag, &key, &total, &created.count, &created.timed, &created.waiting, &created.median, &created.p90,
			&resolved.count, &resolved.median, &resolved.p90); err != nil {
			return groups, fmt.Errorf("read the team report: %w", err)
		}
		resolved.timed = resolved.count
		for _, group := range []*reportGroup{&created, &resolved} {
			if group.timed < MinSample {
				group.median, group.p90 = nil, nil
			}
		}
		if total {
			key = reportTotalKey
		}
		if byTag {
			groups.createdByTag[key], groups.resolvedByTag[key] = created, resolved
		} else {
			groups.createdByAgent[key], groups.resolvedByAgent[key] = created, resolved
		}
	}
	return groups, rows.Err()
}

func reportNumbers(created, resolved reportGroup) ReportNumbers {
	return ReportNumbers{Created: created.count, Answered: created.timed, Waiting: created.waiting,
		FirstResponse: ReportDuration{MedianSeconds: created.median, P90Seconds: created.p90},
		Resolved:      resolved.count, Resolution: ReportDuration{MedianSeconds: resolved.median, P90Seconds: resolved.p90}}
}

// ReadReport reads the team report of period in tx; tagLimit bounds the tag rows (0: every tag).
func ReadReport(ctx context.Context, tx pgx.Tx, workspaceID string, setting ReportSetting, period ReportPeriod, tagLimit int) (Report, error) {
	report := Report{From: period.From, To: period.To, Timezone: setting.Timezone, StartsAt: period.Start, EndsAt: period.End,
		ResolvedFrom: setting.ResolvedFrom(period), UpdatedAt: setting.UpdatedAt, Ready: setting.UpdatedAt != nil,
		ByAgent: []ReportAgent{}, ByTag: []ReportTag{}}
	if !report.Ready {
		return report, nil
	}
	groups, err := readReportGroups(ctx, tx, workspaceID, period.Start, period.End, report.ResolvedFrom)
	if err != nil {
		return report, err
	}
	createdByAgent, resolvedByAgent, createdByTag, resolvedByTag := groups.createdByAgent, groups.resolvedByAgent, groups.createdByTag, groups.resolvedByTag
	report.Total = reportNumbers(createdByAgent[reportTotalKey], resolvedByAgent[reportTotalKey])

	// Every person on the team: the active ones always, one who left with a number in the period.
	rows, err := tx.Query(ctx, `SELECT id::text,COALESCE(NULLIF(display_name,''),email),deactivated_at IS NULL FROM agents WHERE workspace_id=$1`, workspaceID)
	if err != nil {
		return report, fmt.Errorf("read the team: %w", err)
	}
	for rows.Next() {
		var row ReportAgent
		var name AgentName
		if err := rows.Scan(&name.ID, &name.Name, &row.Active); err != nil {
			rows.Close()
			return report, fmt.Errorf("read the team: %w", err)
		}
		row.Agent, row.ReportNumbers = &name, reportNumbers(createdByAgent[name.ID], resolvedByAgent[name.ID])
		if row.Active || !row.empty() {
			report.ByAgent = append(report.ByAgent, row)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return report, fmt.Errorf("read the team: %w", err)
	}
	sortReportRows(report.ByAgent, func(row ReportAgent) (ReportNumbers, string, string) {
		return row.ReportNumbers, row.Agent.Name, row.Agent.ID
	})
	if unassigned := reportNumbers(createdByAgent[reportNoneKey], resolvedByAgent[reportNoneKey]); !unassigned.empty() {
		report.ByAgent = append(report.ByAgent, ReportAgent{Active: true, ReportNumbers: unassigned})
	}

	tagIDs, seen := []string{}, map[string]bool{}
	for _, groups := range []map[string]reportGroup{createdByTag, resolvedByTag} {
		for id := range groups {
			if id != reportNoneKey && !seen[id] {
				seen[id] = true
				tagIDs = append(tagIDs, id)
			}
		}
	}
	tags, err := tx.Query(ctx, `SELECT id::text,name FROM tags WHERE workspace_id=$1 AND id=ANY($2::uuid[])`, workspaceID, tagIDs)
	if err != nil {
		return report, fmt.Errorf("read tags: %w", err)
	}
	for tags.Next() {
		var name ReportTagName
		if err := tags.Scan(&name.ID, &name.Name); err != nil {
			tags.Close()
			return report, fmt.Errorf("read tags: %w", err)
		}
		report.ByTag = append(report.ByTag, ReportTag{Tag: &name, ReportNumbers: reportNumbers(createdByTag[name.ID], resolvedByTag[name.ID])})
	}
	tags.Close()
	if err := tags.Err(); err != nil {
		return report, fmt.Errorf("read tags: %w", err)
	}
	sortReportRows(report.ByTag, func(row ReportTag) (ReportNumbers, string, string) {
		return row.ReportNumbers, row.Tag.Name, row.Tag.ID
	})
	report.TagsTotal = len(report.ByTag)
	if tagLimit > 0 && len(report.ByTag) > tagLimit {
		report.ByTag = report.ByTag[:tagLimit]
	}
	if untagged := reportNumbers(createdByTag[reportNoneKey], resolvedByTag[reportNoneKey]); !untagged.empty() {
		report.ByTag = append(report.ByTag, ReportTag{ReportNumbers: untagged})
	}
	return report, nil
}

// sortReportRows orders rows by created, most first, then by name and id.
func sortReportRows[T any](rows []T, key func(T) (ReportNumbers, string, string)) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, an, ai := key(rows[i])
		b, bn, bi := key(rows[j])
		if a.Created != b.Created {
			return a.Created > b.Created
		}
		if la, lb := strings.ToLower(an), strings.ToLower(bn); la != lb {
			return la < lb
		}
		return ai < bi
	})
}

// IsPeriodError says err is a period the report refused.
func IsPeriodError(err error) (string, bool) {
	var target *PeriodError
	if errors.As(err, &target) {
		return target.Message, true
	}
	return "", false
}
