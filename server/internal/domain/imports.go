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
