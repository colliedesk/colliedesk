package results

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// The oldest conversation a window reads: the 30-day resolution window starts 37 days before its end.
const lookback = 30*Day + Settle

// customerStarted selects, for conversations c already filtered, the first public message (it must be
// incoming: the conversation was started by a customer) and the first reply at or after it, up to $M.
// Indexed by messages(workspace_id, conversation_id, created_at).
const customerStarted = `
	JOIN LATERAL (SELECT m.kind,m.created_at FROM messages m
		WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND m.kind<>'note' AND m.created_at<=$2
		ORDER BY m.created_at,m.id LIMIT 1) f ON f.kind='incoming'
	LEFT JOIN LATERAL (SELECT m.created_at FROM messages m
		WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND m.kind='outgoing' AND m.notice_kind IS NULL AND m.created_at>=f.created_at AND m.created_at<=$2
			AND NOT EXISTS (SELECT 1 FROM ai_drafts ad WHERE ad.workspace_id=m.workspace_id AND ad.id=m.ai_draft_id AND ad.outcome='auto_sent')
		ORDER BY m.created_at LIMIT 1) r ON true`

// aiAnswered finds, for the conversations customerStarted selected, the last reply AI sent by itself
// before the team's first reply (or $2), and the customer's first message after it: the team's first
// response is measured from that message, and a conversation AI answered that the customer did not write
// to again owes the team nothing (#281 Q12: first response measures the team).
const aiAnswered = `
	LEFT JOIN LATERAL (SELECT max(a.created_at) AS at FROM messages a
		JOIN ai_drafts ad ON ad.workspace_id=a.workspace_id AND ad.id=a.ai_draft_id AND ad.outcome='auto_sent'
		WHERE a.workspace_id=c.workspace_id AND a.conversation_id=c.id AND a.created_at<=COALESCE(r.created_at,$2)) ai ON true
	LEFT JOIN LATERAL (SELECT min(i.created_at) AS at FROM messages i
		WHERE ai.at IS NOT NULL AND i.workspace_id=c.workspace_id AND i.conversation_id=c.id AND i.kind='incoming'
			AND i.created_at>ai.at AND i.created_at<=COALESCE(r.created_at,$2)) again ON true`

// liveFacts selects, for each conversation c a WHERE clause keeps, what the rules read of it measured
// at $2 (scanConversations with live): it keeps only conversations a customer started. The results page
// and the team report read conversations through it, so both count by the same definition.
const liveFacts = `SELECT c.id::text,c.created_at,
			CASE WHEN ai.at IS NULL THEN f.created_at ELSE COALESCE(again.at,f.created_at) END,r.created_at,
			ai.at IS NOT NULL AND again.at IS NULL
		FROM conversations c ` + customerStarted + aiAnswered

// liveCohort keeps, of a workspace's conversations, those Colliedesk's numbers count: not created by an
// import or a problem report, and not in Spam.
const liveCohort = `c.channel NOT IN ('imported','problem_report') AND c.status<>'spam'`

// loadChanges reads the status history of conversations up to m, without the stretches in Spam (a
// conversation back from Spam is where it was before), into each one's Changes, in order.
func loadChanges(ctx context.Context, tx pgx.Tx, workspaceID string, conversations []Conversation, m time.Time) error {
	index := make(map[string]int, len(conversations))
	ids := make([]string, len(conversations))
	for i, c := range conversations {
		index[c.ID], ids[i] = i, c.ID
	}
	changes, err := tx.Query(ctx, `SELECT conversation_id::text,from_status,to_status,changed_at FROM conversation_status_changes
		WHERE workspace_id=$1 AND conversation_id=ANY($2::uuid[]) AND source='colliedesk' AND changed_at<=$3 AND 'spam'<>ALL(ARRAY[from_status,to_status])
		ORDER BY conversation_id,changed_at,id`, workspaceID, ids, m)
	if err != nil {
		return fmt.Errorf("read status history: %w", err)
	}
	defer changes.Close()
	for changes.Next() {
		var id string
		var change StatusChange
		if err := changes.Scan(&id, &change.From, &change.To, &change.At); err != nil {
			return fmt.Errorf("read status history: %w", err)
		}
		change.At = change.At.UTC()
		conversations[index[id]].Changes = append(conversations[index[id]].Changes, change)
	}
	if err := changes.Err(); err != nil {
		return fmt.Errorf("read status history: %w", err)
	}
	return nil
}

// LoadLive reads the Colliedesk side measured at m: customer-started conversations not created by an
// import or a problem report and not in Spam, their status history without the stretches in Spam (a
// conversation back from Spam is where it was before), and the AI drafts decided in the last 30 days.
func LoadLive(ctx context.Context, tx pgx.Tx, workspaceID string, m time.Time) (Input, error) {
	in := Input{Side: Live, Measured: m, End: m}
	if err := tx.QueryRow(ctx, `SELECT status_history_since FROM workspaces WHERE id=$1`, workspaceID).Scan(&in.HistorySince); err != nil {
		return in, fmt.Errorf("read status history start: %w", err)
	}
	// Volume counts weeks from the first conversation in Colliedesk when it came after a window began
	// (index conversations_live_created).
	if err := tx.QueryRow(ctx, `SELECT min(created_at) FROM conversations
		WHERE workspace_id=$1 AND channel NOT IN ('imported','problem_report') AND status<>'spam'`, workspaceID).Scan(&in.First); err != nil {
		return in, fmt.Errorf("read the first conversation: %w", err)
	}
	in.HistorySince, in.First = in.HistorySince.UTC(), utc(in.First)
	rows, err := tx.Query(ctx, liveFacts+`
		WHERE c.workspace_id=$1 AND `+liveCohort+` AND c.created_at>$3 AND c.created_at<=$2`,
		workspaceID, m, m.Add(-lookback))
	if err != nil {
		return in, fmt.Errorf("read conversations: %w", err)
	}
	conversations, err := scanConversations(rows, nil, true)
	if err != nil {
		return in, err
	}
	if err := loadChanges(ctx, tx, workspaceID, conversations, m); err != nil {
		return in, err
	}
	in.Conversations = conversations
	drafts, err := tx.Query(ctx, `SELECT conversation_id::text,outcome,decided_at FROM ai_drafts
		WHERE workspace_id=$1 AND source='ai' AND outcome IN ('sent_unchanged','sent_edited','discarded') AND decided_at>$2 AND decided_at<=$3`,
		workspaceID, m.Add(-30*Day), m)
	if err != nil {
		return in, fmt.Errorf("read AI drafts: %w", err)
	}
	defer drafts.Close()
	for drafts.Next() {
		var d Draft
		if err := drafts.Scan(&d.ConversationID, &d.Outcome, &d.DecidedAt); err != nil {
			return in, fmt.Errorf("read AI drafts: %w", err)
		}
		d.DecidedAt = d.DecidedAt.UTC()
		in.Drafts = append(in.Drafts, d)
	}
	if err := drafts.Err(); err != nil {
		return in, err
	}
	if err := loadSurveys(ctx, tx, workspaceID, m, &in); err != nil {
		return in, err
	}
	return in, loadShadow(ctx, tx, workspaceID, m, &in)
}

// loadShadow reads the workspace's timezone, whether drafts write themselves now, and the automatic
// drafts shadow auto-answer counts, written in the 31 days before m: measured (rows from before #281 are
// not), for a customer's email that needed a reply. A draft still waiting (Undecided) counts only as a
// question of the first 7 days: it is in no shadow or live number and no list, so opening one never tells
// the person deciding what AI would have done.
func loadShadow(ctx context.Context, tx pgx.Tx, workspaceID string, m time.Time, in *Input) error {
	if err := tx.QueryRow(ctx, `SELECT timezone FROM workspaces WHERE id=$1`, workspaceID).Scan(&in.Timezone); err != nil {
		return fmt.Errorf("read the timezone: %w", err)
	}
	if err := tx.QueryRow(ctx, autoanswer.MeasuringSQL, workspaceID).Scan(&in.ShadowMeasuring); err != nil {
		return fmt.Errorf("read where drafts write themselves: %w", err)
	}
	if err := tx.QueryRow(ctx, autoanswer.OnSQL, workspaceID).Scan(&in.AutoAnswerOn); err != nil {
		return fmt.Errorf("read where AI sends by itself: %w", err)
	}
	// The start is the newest import that finished and was not undone (an undo is a job of its own), else
	// the workspace's creation.
	imports := `FROM import_jobs j WHERE j.workspace_id=$1 AND ` + domain.ImportDoneSQL("j") + ` AND ` + domain.ImportDoneAtSQL("j") + `<=$2
		AND NOT EXISTS (SELECT 1 FROM import_jobs u WHERE u.workspace_id=j.workspace_id AND u.undo_of=j.id AND u.state='finished' AND u.finished_at<=$2)`
	var imported bool
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT max(`+domain.ImportDoneAtSQL("j")+`) `+imports+`),created_at),EXISTS (SELECT 1 `+imports+`)
		FROM workspaces WHERE id=$1`, workspaceID, m).Scan(&in.StartedAt, &imported); err != nil {
		return fmt.Errorf("read when the workspace started: %w", err)
	}
	in.StartedAt, in.StartedFrom = in.StartedAt.UTC(), "workspace"
	if imported {
		in.StartedFrom = "import"
	}
	rows, err := tx.Query(ctx, `SELECT d.conversation_id::text,d.ready_at,
			COALESCE((SELECT q.created_at FROM messages q WHERE q.workspace_id=d.workspace_id AND q.id=d.answers_message_id),d.ready_at),
			d.outcome IS NULL,d.would_auto_send,COALESCE(`+autoanswer.LabelSQL+`,''),
			COALESCE(d.outcome='auto_sent',false),COALESCE(d.auto_check_wanted,false),
			COALESCE((SELECT k.verdict FROM ai_auto_answer_checks k WHERE k.workspace_id=d.workspace_id AND k.draft_id=d.id),''),
			COALESCE((SELECT r.kind FROM ai_auto_answer_resolutions r WHERE r.workspace_id=d.workspace_id AND r.draft_id=d.id),''),
			EXISTS (SELECT 1 FROM ai_auto_answer_feedback f WHERE f.workspace_id=d.workspace_id AND f.draft_id=d.id AND f.verdict='didnt'),
			CASE WHEN d.outcome='auto_sent' THEN COALESCE((SELECT sum(u.cost_micro_usd) FROM ai_usage u
				WHERE u.workspace_id=d.workspace_id AND u.task_id=d.task_id),0) ELSE 0 END
		FROM ai_drafts d
		WHERE d.workspace_id=$1 AND d.automatic AND d.source='ai' AND d.status='ready' AND d.would_auto_send IS NOT NULL
			AND d.reply_needed AND d.auto_send_excluded IS DISTINCT FROM 'not_email'
			AND d.ready_at>$2 AND d.ready_at<=$3`, workspaceID, m.Add(-31*Day), m)
	if err != nil {
		return fmt.Errorf("read shadow auto-answer: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var d ShadowDraft
		if err := rows.Scan(&d.ConversationID, &d.ReadyAt, &d.ArrivedAt, &d.Undecided, &d.WouldSend, &d.Label, &d.AutoSent, &d.CheckWanted, &d.Check, &d.Resolution, &d.Didnt, &d.CostMicroUSD); err != nil {
			return fmt.Errorf("read shadow auto-answer: %w", err)
		}
		d.ReadyAt, d.ArrivedAt = d.ReadyAt.UTC(), d.ArrivedAt.UTC()
		in.ShadowDrafts = append(in.ShadowDrafts, d)
	}
	return rows.Err()
}

// LoadBaseline reads the imported side of source measured at the anchor: its customer-started
// conversations (through the import ledger, so only that account), their imported stats and time
// entries. The windows end at the newest customer-started ticket created by the anchor.
func LoadBaseline(ctx context.Context, tx pgx.Tx, workspaceID, source string, anchor time.Time) (Input, error) {
	in := Input{Side: Baseline, Measured: anchor}
	const imported = `FROM import_items i JOIN conversations c ON c.workspace_id=i.workspace_id AND c.id=i.target_id `
	var newest *time.Time
	// The span of the customer-started history: a ticket the team started does not move where the
	// windows end. One message lookup per imported ticket (100,000 take a few hundred milliseconds).
	if err := tx.QueryRow(ctx, `SELECT min(c.created_at),max(c.created_at) `+imported+customerStarted+`
		WHERE i.workspace_id=$1 AND i.source=$3 AND i.entity='ticket' AND c.created_at<=$2`,
		workspaceID, anchor, source).Scan(&in.First, &newest); err != nil {
		return in, fmt.Errorf("read the imported history: %w", err)
	}
	in.First = utc(in.First)
	in.End = anchor
	if newest != nil && newest.Before(anchor) {
		in.End = newest.UTC()
	}
	rows, err := tx.Query(ctx, `SELECT c.id::text,c.created_at,f.created_at,r.created_at,c.origin->'stats',
		(SELECT COALESCE(sum(t.minutes),0) FROM time_entries t WHERE t.workspace_id=c.workspace_id AND t.conversation_id=c.id
			AND t.deleted_at IS NULL AND EXISTS (SELECT 1 FROM import_items k WHERE k.workspace_id=t.workspace_id AND k.target_id=t.id
				AND k.entity='time_entry' AND k.source=$3)) `+imported+customerStarted+`
		WHERE i.workspace_id=$1 AND i.source=$3 AND i.entity='ticket' AND c.created_at>$4 AND c.created_at<=$5`,
		workspaceID, anchor, source, in.End.Add(-lookback), in.End)
	if err != nil {
		return in, fmt.Errorf("read imported conversations: %w", err)
	}
	in.Conversations, err = scanConversations(rows, func(c *Conversation, stats []byte, minutes int) error {
		c.HandleMinutes = minutes
		if len(stats) == 0 {
			return nil
		}
		var read struct {
			Status     string     `json:"status"`
			ResolvedAt *time.Time `json:"resolved_at"`
		}
		if err := json.Unmarshal(stats, &read); err != nil {
			return fmt.Errorf("read ticket stats of %s: %w", c.ID, err)
		}
		c.Stats = &Stats{Status: read.Status, ResolvedAt: utc(read.ResolvedAt)}
		return nil
	})
	return in, err
}

func scanConversations(rows pgx.Rows, baseline func(*Conversation, []byte, int) error, live ...bool) ([]Conversation, error) {
	defer rows.Close()
	var out []Conversation
	for rows.Next() {
		var c Conversation
		var stats []byte
		var minutes int
		targets := []any{&c.ID, &c.CreatedAt, &c.FirstIncoming, &c.FirstReply}
		if baseline != nil {
			targets = append(targets, &stats, &minutes)
		}
		if len(live) > 0 && live[0] {
			targets = append(targets, &c.AIAnswered)
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, fmt.Errorf("read conversations: %w", err)
		}
		c.CreatedAt, c.FirstIncoming, c.FirstReply = c.CreatedAt.UTC(), c.FirstIncoming.UTC(), utc(c.FirstReply)
		if baseline != nil {
			if err := baseline(&c, stats, minutes); err != nil {
				return nil, err
			}
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read conversations: %w", err)
	}
	return out, nil
}

// utc keeps every time the API returns in UTC (the database session may run in any zone).
func utc(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	value := at.UTC()
	return &value
}
