package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// QueueKBImportDrafts asks, in the importer's transaction, for the offer of drafts of a full import
// that finished (status OK or UNVERIFIED; a FAILED run offers nothing): an offer waiting for its
// topics and the queue row the gaps worker reads them from (docs/internals/knowledge-base.md "Drafts
// after an import"). A run again while one waits moves its finish; while one runs, it changes nothing.
func QueueKBImportDrafts(ctx context.Context, tx pgx.Tx, workspaceID, source, status string, finishedAt time.Time) error {
	if status != "OK" && status != "UNVERIFIED" {
		return nil
	}
	var running bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM kb_import_drafts WHERE workspace_id=$1 AND source=$2 AND status='running')`,
		workspaceID, source).Scan(&running); err != nil || running {
		return err
	}
	var id string
	if err := tx.QueryRow(ctx, `INSERT INTO kb_import_drafts(workspace_id, source, import_finished_at) VALUES ($1, $2, $3)
		ON CONFLICT (workspace_id, source) WHERE status='waiting' DO UPDATE SET import_finished_at=EXCLUDED.import_finished_at
		RETURNING id::text`, workspaceID, source, finishedAt.UTC()).Scan(&id); err != nil {
		return fmt.Errorf("queue the drafts after the import: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO kb_gap_pending(workspace_id, kind, source_id) SELECT $1, 'import_finished', $2
		WHERE NOT EXISTS (SELECT 1 FROM kb_gap_pending WHERE workspace_id=$1 AND kind='import_finished' AND source_id=$2)`, workspaceID, id); err != nil {
		return fmt.Errorf("queue the drafts after the import: %w", err)
	}
	return nil
}

// ForgetKBImportDrafts removes the offers of an import that is undone, in the undo's transaction;
// the articles they drafted stay (they are the team's now) and their tasks go with them.
func ForgetKBImportDrafts(ctx context.Context, tx pgx.Tx, workspaceID, source string) error {
	for _, table := range []string{"kb_import_drafts", "kb_import_reads", "kb_import_answered"} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE workspace_id=$1 AND source=$2`, workspaceID, source); err != nil {
			return fmt.Errorf("forget the drafts of the import: %w", err)
		}
	}
	return nil
}

// recordKBImportRead keeps the window of an import's topics read and how many tickets it read: "In your
// history" counts that window (docs/internals/results.md).
func recordKBImportRead(ctx context.Context, tx pgx.Tx, workspaceID, source string, from, to time.Time, conversations int) error {
	_, err := tx.Exec(ctx, `INSERT INTO kb_import_reads(workspace_id, source, window_from, window_to, conversations, read_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (workspace_id, source) DO UPDATE SET window_from=EXCLUDED.window_from, window_to=EXCLUDED.window_to,
			conversations=EXCLUDED.conversations, read_at=EXCLUDED.read_at`, workspaceID, source, from.UTC(), to.UTC(), conversations)
	if err != nil {
		return fmt.Errorf("keep the read of the import: %w", err)
	}
	return nil
}

// kbImportTopicsPerPass is how many of an import's conversations one transaction files.
const kbImportTopicsPerPass = 200

// kbImportTopicCandidates bounds the gaps read for an offer before the published titles are compared.
const kbImportTopicCandidates = 50

// readKBImportTopics files the import's solved conversations of the 90 days before it finished as
// recurring topics, kbImportTopicsPerPass at a time (false until the last share), and keeps the most
// asked ones as the offer's topics. A gap drafted from, or offered
// by an earlier offer, is never offered again; a later offer with nothing new is dropped, so the
// earlier one stays on Knowledge gaps. It is done once the offer no longer waits.
func readKBImportTopics(ctx context.Context, tx pgx.Tx, workspaceID, runID string) (bool, error) {
	var source string
	var finished time.Time
	var filed int
	err := tx.QueryRow(ctx, `SELECT source, import_finished_at, conversations_read FROM kb_import_drafts WHERE workspace_id=$1 AND id=$2::uuid AND status='waiting'
		FOR UPDATE`, workspaceID, runID).Scan(&source, &finished, &filed)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	from := finished.AddDate(0, 0, -domain.KBImportDraftsDays)
	var total int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM conversations c WHERE `+domain.SolvedConversationsSQL, workspaceID, from, finished, source).Scan(&total); err != nil {
		return false, err
	}
	// A new read replaces what the last one found a published article answers.
	if filed == 0 || total < domain.KBImportDraftsMinConversations {
		if _, err := tx.Exec(ctx, `DELETE FROM kb_import_answered WHERE workspace_id=$1 AND source=$2`, workspaceID, source); err != nil {
			return false, err
		}
	}
	if total < domain.KBImportDraftsMinConversations {
		if err := recordKBImportRead(ctx, tx, workspaceID, source, from, finished, total); err != nil {
			return false, err
		}
		_, err := tx.Exec(ctx, `UPDATE kb_import_drafts SET status='too_few', conversations_read=$3 WHERE workspace_id=$1 AND id=$2`,
			workspaceID, runID, total)
		return true, err
	}
	// A large import is filed a share at a time, each in its own transaction, so the gaps lock and
	// the transaction stay short; conversations_read says how far it got while the offer waits.
	if filed < total {
		share, err := solvedConversations(ctx, tx, workspaceID, from, finished, source, filed, kbImportTopicsPerPass)
		if err != nil {
			return false, err
		}
		answered := func(conversationID, articleID string) error {
			_, err := tx.Exec(ctx, `INSERT INTO kb_import_answered(workspace_id, source, conversation_id, kb_article_id) VALUES ($1, $2, $3, $4)
				ON CONFLICT (workspace_id, source, conversation_id) DO UPDATE SET kb_article_id=EXCLUDED.kb_article_id`,
				workspaceID, source, conversationID, articleID)
			return err
		}
		if err := fileRecurringTopics(ctx, tx, workspaceID, share, answered); err != nil {
			return false, err
		}
		if next := filed + len(share); next < total && len(share) > 0 {
			_, err := tx.Exec(ctx, `UPDATE kb_import_drafts SET conversations_read=$3 WHERE workspace_id=$1 AND id=$2`, workspaceID, runID, next)
			return false, err
		}
	}
	if err := recordKBImportRead(ctx, tx, workspaceID, source, from, finished, total); err != nil {
		return false, err
	}
	// An earlier offer of this import nobody started gives way: its topics are weighed again with the
	// new ones. An offer someone started keeps its topics, which are never offered again.
	if _, err := tx.Exec(ctx, `DELETE FROM kb_import_drafts r WHERE r.workspace_id=$1 AND r.source=$2 AND r.id<>$3 AND r.status IN ('ready','too_few')
		AND NOT EXISTS (SELECT 1 FROM kb_import_draft_topics t WHERE t.workspace_id=r.workspace_id AND t.run_id=r.id AND t.status<>'pending')`,
		workspaceID, source, runID); err != nil {
		return false, err
	}
	rows, err := tx.Query(ctx, `SELECT g.id::text, g.title, count(DISTINCT k.source_id)::int, count(DISTINCT k.asker_key)::int
		FROM kb_gap_signals k JOIN kb_gaps g ON g.workspace_id=k.workspace_id AND g.id=k.gap_id
		WHERE k.workspace_id=$1 AND k.kind='recurring_topic' AND g.status='open'
			AND k.source_id IN (SELECT c.id::text FROM conversations c WHERE `+domain.SolvedConversationsSQL+`)
			AND NOT EXISTS (SELECT 1 FROM kb_import_draft_topics t WHERE t.workspace_id=g.workspace_id AND t.gap_id=g.id)
			AND NOT EXISTS (SELECT 1 FROM kb_articles a WHERE a.workspace_id=g.workspace_id AND a.source_meta->'gap'->>'id'=g.id::text)
		GROUP BY g.id, g.title HAVING count(DISTINCT k.source_id) >= 2
		ORDER BY 4 DESC, 3 DESC, g.id LIMIT $5`, workspaceID, from, finished, source, kbImportTopicCandidates)
	if err != nil {
		return false, err
	}
	type topic struct {
		gap, title            string
		conversations, askers int
	}
	candidates, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (topic, error) {
		var t topic
		return t, row.Scan(&t.gap, &t.title, &t.conversations, &t.askers)
	})
	if err != nil {
		return false, err
	}
	keys, err := publishedKBTitleKeys(ctx, tx, workspaceID)
	if err != nil {
		return false, err
	}
	rank := 0
	for _, c := range candidates {
		if rank == domain.KBImportDraftsMax {
			break
		}
		if answeredByAny(kbGapKey(c.title), keys) {
			continue
		}
		rank++
		if _, err := tx.Exec(ctx, `INSERT INTO kb_import_draft_topics(workspace_id, run_id, gap_id, rank, conversations, askers)
			VALUES ($1, $2, $3, $4, $5, $6)`, workspaceID, runID, c.gap, rank, c.conversations, c.askers); err != nil {
			return false, err
		}
	}
	if rank == 0 {
		var earlier bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM kb_import_drafts WHERE workspace_id=$1 AND id<>$2 AND status<>'waiting')`,
			workspaceID, runID).Scan(&earlier); err != nil {
			return false, err
		}
		if earlier {
			_, err := tx.Exec(ctx, `DELETE FROM kb_import_drafts WHERE workspace_id=$1 AND id=$2`, workspaceID, runID)
			return true, err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE kb_import_drafts SET status='ready', conversations_read=$3 WHERE workspace_id=$1 AND id=$2`,
		workspaceID, runID, total)
	return true, err
}

// ShownKBImportDrafts is the offer Knowledge gaps shows, in the caller's transaction: one running or
// waiting for its topics first (its Stop never goes away), else the newest one, unless it ended (or was made and never started) more than domain.KBImportDraftsShownDays ago, or it
// waits for a start and none of its topics is still open. found is false when there is none.
func ShownKBImportDrafts(ctx context.Context, tx pgx.Tx, workspaceID string) (drafts domain.KBImportDrafts, found bool, err error) {
	var id string
	err = tx.QueryRow(ctx, `SELECT r.id::text FROM kb_import_drafts r WHERE r.workspace_id=$1
			AND (r.status IN ('running', 'waiting') OR COALESCE(r.finished_at, r.created_at) > now() - make_interval(days => $2))
			AND (r.status NOT IN ('ready', 'stopped') OR EXISTS (SELECT 1 FROM kb_import_draft_topics t
				JOIN kb_gaps g ON g.workspace_id=t.workspace_id AND g.id=t.gap_id
				WHERE t.workspace_id=r.workspace_id AND t.run_id=r.id AND (g.status='open' OR t.status='drafted')))
		ORDER BY r.status IN ('running', 'waiting') DESC, r.created_at DESC, r.id LIMIT 1`, workspaceID, domain.KBImportDraftsShownDays).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return drafts, false, nil
	}
	if err != nil {
		return drafts, false, err
	}
	drafts, err = ReadKBImportDrafts(ctx, tx, workspaceID, id)
	return drafts, err == nil, err
}

// KBGapNoLongerNeeded says, in the caller's transaction, why a gap no longer needs its article:
// domain.KBImportTopicClosed when it is not open any more (fixed or dismissed, or gone),
// domain.KBImportTopicCovered when a published article's title matches it now; "" while it does.
func KBGapNoLongerNeeded(ctx context.Context, tx pgx.Tx, workspaceID, gapID string) (string, error) {
	var title, status string
	err := tx.QueryRow(ctx, `SELECT title, status FROM kb_gaps WHERE workspace_id=$1 AND id=$2::uuid`, workspaceID, gapID).Scan(&title, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.KBImportTopicClosed, nil
	}
	if err != nil {
		return "", err
	}
	if status != "open" {
		return domain.KBImportTopicClosed, nil
	}
	keys, err := publishedKBTitleKeys(ctx, tx, workspaceID)
	if err != nil || !answeredByAny(kbGapKey(title), keys) {
		return "", err
	}
	return domain.KBImportTopicCovered, nil
}

// KBImportDrafts is one offer of the workspace with its topics, the drafts they got and their gaps'
// titles. domain.ErrKBImportDraftsNotFound for an offer of another workspace.
func (s *Store) KBImportDrafts(ctx context.Context, workspaceID, id string) (domain.KBImportDrafts, error) {
	if !savedReplyID.MatchString(id) {
		return domain.KBImportDrafts{}, domain.ErrKBImportDraftsNotFound
	}
	var d domain.KBImportDrafts
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		var err error
		d, err = ReadKBImportDrafts(ctx, tx, workspaceID, id)
		return err
	})
	if errors.Is(err, domain.ErrKBImportDraftsNotFound) {
		return d, err
	}
	return d, kbError("read the drafts after an import", err)
}

// ReadKBImportDrafts is KBImportDrafts in the caller's transaction.
func ReadKBImportDrafts(ctx context.Context, tx pgx.Tx, workspaceID, id string) (domain.KBImportDrafts, error) {
	d := domain.KBImportDrafts{MinConversations: domain.KBImportDraftsMinConversations, Topics: []domain.KBImportDraftsTopic{}}
	var source string
	var hidden *time.Time
	var stopperID, stopperName *string
	err := tx.QueryRow(ctx, `SELECT r.id::text, r.source, r.import_finished_at, r.status, r.stop_reason, r.hidden_at, r.conversations_read, r.collection_id::text,
			r.started_at, r.finished_at, r.chosen, r.ended, p.id::text, COALESCE(NULLIF(p.display_name, ''), p.email)
		FROM kb_import_drafts r LEFT JOIN agents p ON p.workspace_id=r.workspace_id AND p.id=r.stopped_by_agent_id
		WHERE r.workspace_id=$1 AND r.id=$2::uuid`, workspaceID, id).
		Scan(&d.ID, &source, &d.ImportFinishedAt, &d.Status, &d.StopReason, &hidden, &d.ConversationsRead, &d.CollectionID, &d.StartedAt, &d.FinishedAt,
			&d.Chosen, &d.Ended, &stopperID, &stopperName)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, domain.ErrKBImportDraftsNotFound
	}
	if err != nil {
		return d, err
	}
	d.SourceName, _, _ = strings.Cut(source, ":")
	d.Hidden = hidden != nil
	d.StoppedBy = savedReplyPerson(stopperID, stopperName)
	d.ImportFinishedAt = d.ImportFinishedAt.UTC()
	for _, at := range []**time.Time{&d.StartedAt, &d.FinishedAt} {
		if *at != nil {
			utc := (**at).UTC()
			*at = &utc
		}
	}
	// A topic not started whose gap was fixed or dismissed meanwhile no longer needs its article.
	rows, err := tx.Query(ctx, `SELECT t.rank, t.gap_id::text, g.title, t.conversations, t.askers,
			CASE WHEN t.status IN ('pending','failed') AND g.status<>'open' THEN 'skipped_closed' ELSE t.status END, a.id::text, a.title, a.status,
			CASE WHEN t.status IN ('pending','failed') AND g.status<>'open' THEN NULL ELSE t.error_code END
		FROM kb_import_draft_topics t JOIN kb_gaps g ON g.workspace_id=t.workspace_id AND g.id=t.gap_id
		LEFT JOIN kb_articles a ON a.workspace_id=t.workspace_id AND a.id=t.kb_article_id AND a.deleted_at IS NULL
		WHERE t.workspace_id=$1 AND t.run_id=$2::uuid ORDER BY t.rank`, workspaceID, id)
	if err != nil {
		return d, err
	}
	d.Topics, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.KBImportDraftsTopic, error) {
		var t domain.KBImportDraftsTopic
		var articleID, articleTitle, articleStatus *string
		err := row.Scan(&t.Rank, &t.GapID, &t.Title, &t.Conversations, &t.Askers, &t.Status, &articleID, &articleTitle, &articleStatus, &t.ErrorCode)
		if articleID != nil {
			t.Article = &domain.KBImportDraftsArticle{ID: *articleID, Title: *articleTitle, Status: *articleStatus}
		}
		return t, err
	})
	return d, err
}
