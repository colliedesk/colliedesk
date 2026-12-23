package domain

// An in-app import is done once its full pass ended: finished, or kept in sync with Freshdesk (#98)
// and syncing, paused, waiting for its key or switching after it (phase sync or switch). Every count
// of "the workspace imported" uses these, so an import kept in sync is never read as still running.

// ImportDoneSQL is true for a row of import_jobs (alias a) whose import is done.
func ImportDoneSQL(a string) string {
	return `(` + a + `.kind='import' AND (` + a + `.state='finished' OR ` + a + `.phase IN ('sync','switch')))`
}

// ImportDoneAtSQL is when that import was done: the end of the full pass of an import kept in sync,
// else the end of the job.
func ImportDoneAtSQL(a string) string {
	return `COALESCE(` + a + `.full_pass_finished_at,` + a + `.finished_at)`
}

// ImportUnderwaySQL is true for an import (alias a) still being previewed or brought in: not yet done,
// not ended.
func ImportUnderwaySQL(a string) string {
	return `(` + a + `.kind='import' AND ` + a + `.state IN ('previewing','previewed','queued','running','retry_wait','waiting_key') AND ` +
		a + `.phase NOT IN ('sync','switch'))`
}

// SolvedStatusesSQL are the statuses of a solved conversation c: resolved, or closed (a Freshdesk ticket
// closed imports as closed).
const SolvedStatusesSQL = `('resolved','closed')`

// ConversationAskedAtSQL is when a conversation c was asked or answered last: its newest public message,
// which an import keeps from the source, else when it was made.
const ConversationAskedAtSQL = `COALESCE(c.last_public_at, c.created_at)`

// SolvedConversationsSQL picks, for $1 the workspace, the conversations c resolved or closed whose last
// public message is in ($2, $3]; with $4, a source, only those that import brought in. The recurring
// topics and "In your history" count these.
const SolvedConversationsSQL = `c.workspace_id=$1 AND c.status IN ` + SolvedStatusesSQL + ` AND ` + ConversationAskedAtSQL + ` > $2 AND ` + ConversationAskedAtSQL + ` <= $3
	AND ($4 = '' OR c.id IN (SELECT i.target_id FROM import_items i WHERE i.workspace_id=$1 AND i.source=$4 AND i.entity='ticket' AND i.target_id IS NOT NULL))`
