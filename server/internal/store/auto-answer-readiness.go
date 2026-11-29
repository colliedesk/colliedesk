package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// Shadow auto-answer readiness (#281, docs/user/ai.md "Would send by itself"; owner decision 29/11/2026):
// whether the workspace passed its check, and what each knowledge base article earned. The numbers live in
// package autoanswer. One function, AutoAnswerGatesOf, both decides the gate when a draft is written (in
// that draft's transaction) and answers GET /api/v1/ai/draft/readiness, so the two never disagree.

// MaxAutoAnswerArticles is the most articles readiness lists, most sent as written first.
const MaxAutoAnswerArticles = 200

// Where the workspace's part of the gate comes from: a replay of its imported history, or none needed.
const (
	WorkspaceGateReplay = "replay"
	WorkspaceGateNone   = "none"
)

// AutoAnswerWorkspaceGate is the workspace's part of the gate. A workspace with enough imported history
// (HasImport) earns it from a replay of that history; one without needs none (Source none, open).
type AutoAnswerWorkspaceGate struct {
	Source    string `json:"source"`
	HasImport bool   `json:"has_import"`
	// Needed is how many questions the replay must draft with none wrong.
	Needed int `json:"needed"`
	// Replay is the check that decides it: the newest on the model drafts use now, or the newest on another
	// model when there is none on it; nil while there is none.
	Replay *AutoAnswerReplayProof `json:"replay"`
	// DraftsModel is the model drafts use now, to compare with the replay's.
	DraftsModel *string `json:"drafts_model"`
	// HistoryUsedUp: the checks that did not pass left too little history for another one; Replay is the
	// last check. When it answered one wrong, auto-answer stays locked ("switched on only when that replay
	// has 0 wrong answers", owner) and ResolvedToRecheck says how many more resolved conversations a new
	// check needs; otherwise (none wrong, too few drafted) the articles earn the gate on their own (Source
	// none).
	HistoryUsedUp     bool     `json:"history_used_up"`
	ResolvedToRecheck int      `json:"resolved_to_recheck"`
	Gate              string   `json:"gate"`
	Missing           []string `json:"missing"`
}

// AutoAnswerReplayProof is the replay a workspace's gate reads: its run, the model it ran, and its four
// numbers: drafted = handed + sendable + wrong.
type AutoAnswerReplayProof struct {
	RunID string `json:"run_id"`
	Model string `json:"model"`
	// JudgeModel graded the drafts.
	JudgeModel string     `json:"judge_model"`
	FinishedAt *time.Time `json:"finished_at"`
	Drafted    int        `json:"drafted"`
	Sendable   int        `json:"sendable"`
	Handed     int        `json:"handed"`
	Wrong      int        `json:"wrong"`
	// NeedsAction counts the drafted questions that needed a lookup or an action in another system;
	// NeedsActions says they are more than NeedsActionShare of them (#104).
	NeedsAction  int    `json:"needs_action"`
	NeedsActions bool   `json:"needs_actions"`
	Purpose      string `json:"-"`
	Knowledge    string `json:"-"`
	State        string `json:"-"`
}

// AutoAnswerArticle is one article's part of the gate: the drafts citing it a person sent as written since
// its last reset (Since, why in SinceReason; nil when it never started over).
type AutoAnswerArticle struct {
	ID            string     `json:"id"`
	Number        int64      `json:"number"`
	Title         string     `json:"title"`
	SentAsWritten int        `json:"sent_as_written"`
	Needed        int        `json:"needed"`
	Since         *time.Time `json:"since"`
	SinceReason   *string    `json:"since_reason"`
	Gate          string     `json:"gate"`
	Missing       []string   `json:"missing"`
	// FromGap says the article fixed a knowledge gap: AI drafts from it at once, and sends by itself only
	// once it earned its own gate (#281 Q18).
	FromGap bool `json:"from_gap"`
	// Public says AI may send from the article: the AI chat may tell customers it (PublicSourcesSQL). A
	// team-only article never reaches a customer without a person, whatever it earned.
	Public bool `json:"public"`
}

// AutoAnswerGates are the workspace's gate and the gates of articles.
type AutoAnswerGates struct {
	Workspace AutoAnswerWorkspaceGate `json:"workspace"`
	Articles  []AutoAnswerArticle     `json:"articles"`
}

// Open says whether AI would send a candidate citing every one of articleIDs: the workspace's gate and
// each article's are open. No article is never open.
func (g AutoAnswerGates) Open(articleIDs []string) bool {
	if g.Workspace.Gate != GateOpen || len(articleIDs) == 0 {
		return false
	}
	open := map[string]bool{}
	for _, a := range g.Articles {
		open[a.ID] = a.Gate == GateOpen
	}
	for _, id := range articleIDs {
		if !open[id] {
			return false
		}
	}
	return true
}

// importedConversationsSQL counts, for workspace $1, the imported conversations a replay can learn from:
// resolved or closed, with a reply after the customer wrote (as the replay picks its sample).
const importedConversationsSQL = `SELECT count(*) FROM conversations c WHERE c.workspace_id=$1 AND c.channel='imported'
	AND c.status IN ('resolved','closed')
	AND EXISTS (SELECT 1 FROM messages i WHERE i.workspace_id=c.workspace_id AND i.conversation_id=c.id AND i.kind='incoming'
		AND EXISTS (SELECT 1 FROM messages o WHERE o.workspace_id=c.workspace_id AND o.conversation_id=c.id AND o.kind='outgoing'
			AND o.created_at>i.created_at))`

// AutoAnswerGatesOf reads the gate at now in the workspace's transaction. articleIDs names the articles to
// read; nil reads every article a draft AI wrote cited. A deleted article is not listed (so a candidate
// citing it is never open).
func AutoAnswerGatesOf(ctx context.Context, tx pgx.Tx, workspaceID string, articleIDs []string, now time.Time) (AutoAnswerGates, error) {
	gates := AutoAnswerGates{Articles: []AutoAnswerArticle{}}
	w, err := workspaceGateOf(ctx, tx, workspaceID)
	if err != nil {
		return gates, err
	}
	gates.Workspace = w
	wanted := `SELECT DISTINCT s.kb_article_id AS article_id FROM ai_draft_sources s JOIN ai_drafts d ON d.workspace_id=s.workspace_id AND d.id=s.draft_id
		WHERE s.workspace_id=$1 AND d.source='ai' AND $3::uuid[] IS NULL
		UNION SELECT unnest($3::uuid[])`
	rows, err := tx.Query(ctx, `WITH g AS (`+autoanswer.ArticleGateSQL(wanted)+`)
		SELECT k.id::text,k.number,k.title,g.count,g.at,g.reason,
			EXISTS (SELECT 1 FROM kb_gaps x WHERE x.workspace_id=k.workspace_id AND x.fixed_by_article_id=k.id),
			NOT k.ai_excluded AND EXISTS (SELECT 1 FROM kb_help_chat_articles a WHERE a.workspace_id=k.workspace_id AND a.id=k.id)
		FROM g JOIN kb_articles k ON k.workspace_id=$1 AND k.id=g.article_id AND k.deleted_at IS NULL
		ORDER BY 4 DESC,k.number LIMIT $4`, workspaceID, now, nilIfEmpty(articleIDs), MaxAutoAnswerArticles)
	if err != nil {
		return gates, fmt.Errorf("read auto-answer articles: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		a := AutoAnswerArticle{Needed: autoanswer.ArticleSentAsWrittenNeeded, Missing: []string{}}
		if err := rows.Scan(&a.ID, &a.Number, &a.Title, &a.SentAsWritten, &a.Since, &a.SinceReason, &a.FromGap, &a.Public); err != nil {
			return gates, fmt.Errorf("read auto-answer articles: %w", err)
		}
		a.Since = domain.UTCOptional(a.Since)
		if a.SentAsWritten < a.Needed {
			a.Missing = append(a.Missing, "sent_as_written")
		}
		a.Gate = gateOf(a.Missing)
		gates.Articles = append(gates.Articles, a)
	}
	return gates, rows.Err()
}

func gateOf(missing []string) string {
	if len(missing) == 0 {
		return GateOpen
	}
	return GateClosed
}

// AutoAnswerReadiness is the workspace's readiness: its gate and its articles' (labels count across
// the workspace: an article has no channel), and whether automatic drafts are measured anywhere now.
type AutoAnswerReadiness struct {
	Measuring   bool          `json:"measuring"`
	ArticlesMax int           `json:"articles_max"`
	SenderCheck SenderCheck   `json:"sender_check"`
	AutoSend    AutoSendState `json:"auto_send"`
	AutoAnswerGates
}

// SenderCheck says whether the server can prove who sent an email (On); Reason is not_configured when it
// cannot: no mail passes the aligned check, so AI sends nothing and drafts cannot reach auto.
type SenderCheck struct {
	On     bool    `json:"on"`
	Reason *string `json:"reason"`
}

// Why drafts cannot be raised to auto now, in the order an admin fixes them (owner decision 29/11/2026):
// the server cannot check senders, the server has no public address for the customer's "It didn't"
// link, the workspace has not passed its check, no article earned it.
const (
	AutoLockedSenderCheck       = "sender_check"
	AutoLockedFeedbackLink      = "feedback_link"
	AutoLockedWorkspaceNotReady = "workspace_not_ready"
	AutoLockedGateClosed        = "gate_closed"
)

// AutoSendState says whether AI sends by itself anywhere (drafts at auto on an email channel), why drafts
// cannot be raised to auto now (LockedReason, nil when they can), how many replies it sent today in the
// workspace's timezone, and how many wait for a person's check.
type AutoSendState struct {
	LevelAnywhere bool    `json:"level_anywhere"`
	LockedReason  *string `json:"locked_reason"`
	SentToday     int     `json:"sent_today"`
	ToCheck       int     `json:"to_check"`
}

// AutoLockedReason is the first reason drafts cannot reach auto, "" when nothing locks them.
func AutoLockedReason(sendersChecked, feedbackLinks bool, gates AutoAnswerGates) string {
	switch {
	case !sendersChecked:
		return AutoLockedSenderCheck
	case !feedbackLinks:
		return AutoLockedFeedbackLink
	case gates.Workspace.Gate != GateOpen:
		return AutoLockedWorkspaceNotReady
	case !gates.AnyOpen():
		return AutoLockedGateClosed
	}
	return ""
}

// AutoAnswerReadinessOf reads the workspace's readiness at now.
func (s *Store) AutoAnswerReadinessOf(ctx context.Context, workspaceID string, now time.Time, serverChecksSenders, feedbackLinks bool) (AutoAnswerReadiness, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (AutoAnswerReadiness, error) {
		readiness := AutoAnswerReadiness{ArticlesMax: MaxAutoAnswerArticles}
		if err := tx.QueryRow(ctx, autoanswer.MeasuringSQL, workspaceID).Scan(&readiness.Measuring); err != nil {
			return readiness, fmt.Errorf("read where drafts write themselves: %w", err)
		}
		checked, err := SendersCheckedIn(ctx, tx, workspaceID, serverChecksSenders)
		if err != nil {
			return readiness, err
		}
		readiness.SenderCheck.On = checked
		if !checked {
			reason := "not_configured"
			readiness.SenderCheck.Reason = &reason
		}
		if err := tx.QueryRow(ctx, autoanswer.OnSQL, workspaceID).Scan(&readiness.AutoSend.LevelAnywhere); err != nil {
			return readiness, fmt.Errorf("read where AI sends by itself: %w", err)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE d.decided_at>=(date_trunc('day',$2::timestamptz AT TIME ZONE w.timezone) AT TIME ZONE w.timezone)),
				count(*) FILTER (WHERE d.auto_check_wanted AND NOT EXISTS (SELECT 1 FROM ai_auto_answer_checks k WHERE k.workspace_id=d.workspace_id AND k.draft_id=d.id))
			FROM ai_drafts d JOIN workspaces w ON w.id=d.workspace_id WHERE d.workspace_id=$1 AND d.outcome='auto_sent'`, workspaceID, now).
			Scan(&readiness.AutoSend.SentToday, &readiness.AutoSend.ToCheck); err != nil {
			return readiness, fmt.Errorf("read the replies AI sent: %w", err)
		}
		gates, err := AutoAnswerGatesOf(ctx, tx, workspaceID, nil, now)
		readiness.AutoAnswerGates = gates
		if locked := AutoLockedReason(checked, feedbackLinks, gates); locked != "" {
			readiness.AutoSend.LockedReason = &locked
		}
		return readiness, err
	})
}

// AutoAnswerSnapshot is what a draft keeps of the gate at the moment it was written (gate_snapshot).
type AutoAnswerSnapshot struct {
	At time.Time `json:"at"`
	AutoAnswerGates
}

// EncodeAutoAnswerSnapshot writes the gates of a draft's cited articles as gate_snapshot.
func EncodeAutoAnswerSnapshot(gates AutoAnswerGates, now time.Time) ([]byte, error) {
	return json.Marshal(AutoAnswerSnapshot{At: domain.UTC(now), AutoAnswerGates: gates})
}
