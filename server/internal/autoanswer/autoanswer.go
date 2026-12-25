// Package autoanswer holds the rules of shadow auto-answer (#281, docs/internals/ai.md "Would have
// sent by itself"): what makes an automatic draft a send candidate, how a person's decision labels it,
// and what a knowledge base article must earn before AI would send a reply that cites it. Nothing here
// sends: the AI worker sends a reply by itself only where an admin raised drafts to auto
// (docs/internals/ai.md "Sends by itself"); elsewhere AI only marks what it would have sent.
//
// Results (shadow precision) reads labels with LabelSQL; the gate counts drafts sent as written with
// ArticleGateSQL (owner decision 29/11/2026, docs/internals/ai.md "Would have sent by itself").
package autoanswer

import (
	"hash/fnv"
	"strings"
	"time"
)

// The gate (owner decision 29/11/2026: how auto-answer earns trust). A workspace with history to replay
// earns its part from a replay of it (#99): the newest valid run drafted at least
// WorkspaceReplayDraftedNeeded questions with none wrong. A workspace without that history (fewer than
// ImportedConversationsForReplay imported conversations a person answered) needs no replay: its articles
// earn it one by one. An article earns its part with ArticleSentAsWrittenNeeded drafts that cite it and that
// a person sent nearly as written, since its last reset (a published edit, a person's Wrong on a reply AI
// sent, a customer's "It didn't"). 300 and 10 are the first values: a change names the daily numbers that
// made it. They are constants, never a setting (#281 "Why").
const (
	WorkspaceReplayDraftedNeeded   = 300
	ImportedConversationsForReplay = 300
	ArticleSentAsWrittenNeeded     = 10
)

// HoldWindow is how long a reply AI would send waits for anyone to stop it (#281 Q2). A constant, like
// the gate: no setting trades it away.
const HoldWindow = 5 * time.Minute

// Sampled checks of replies AI sent (#281 Q25): every reply that cites an article is checked until that
// article has CheckEveryUntilArticleSent replies AI sent since its last reset and the workspace has
// CheckEveryUntilWorkspaceChecked replies AI sent that a person checked; then one in CheckOneIn.
const (
	CheckEveryUntilArticleSent      = 10
	CheckEveryUntilWorkspaceChecked = 300
	CheckOneIn                      = 10
)

// CheckWanted says whether a person is asked to check the reply AI sent from draft id, given how many
// replies AI sent the workspace has checked and the fewest replies AI sent since its last reset of any
// article it cites. One in CheckOneIn by the draft id, so the same draft always gets the same answer.
func CheckWanted(draftID string, workspaceChecked, fewestArticleSent int) bool {
	if workspaceChecked < CheckEveryUntilWorkspaceChecked || fewestArticleSent < CheckEveryUntilArticleSent {
		return true
	}
	sum := fnv.New32a()
	_, _ = sum.Write([]byte(draftID))
	return sum.Sum32()%CheckOneIn == 0
}

// Why a reply waiting to be sent by AI did not go: Stop, a person used or discarded the draft, someone
// replied or the customer wrote, drafts left auto, a cited article's gate closed, the workspace's check
// closed (another model, or a newer replay with a wrong answer), the conversation is no longer open, the
// mail did not pass an aligned DMARC check, a cited article is no longer public, the trial's limit, the
// reply could not be written, or the conversation is kept in sync with Freshdesk.
const (
	StoppedByPerson          = "stopped"
	StoppedUsed              = "used_or_discarded"
	StoppedAgentReplied      = "agent_replied"
	StoppedCustomer          = "customer_wrote"
	StoppedSwitchedOff       = "switched_off"
	StoppedGateClosed        = "gate_closed"
	StoppedWorkspaceNotReady = "workspace_not_ready"
	StoppedNotOpen           = "not_open"
	StoppedUnaligned         = "sender_unaligned"
	StoppedNotPublic         = "not_public"
	StoppedTrialLimit        = "trial_limit"
	StoppedSendFailed        = "send_failed"
	// StoppedSyncedFromFreshdesk: the conversation is kept in sync with Freshdesk, where the team answers
	// until it switches (#98); nothing failed.
	StoppedSyncedFromFreshdesk = "synced_from_freshdesk"
	// StoppedLookedUp: the draft read data from another system; a person checks it (#104).
	StoppedLookedUp = "looked_up"
	// StoppedProcedure: the draft was written under a procedure, or AI could not choose one; a person
	// checks it (#825).
	StoppedProcedure  = "procedure"
	StoppedPickFailed = "procedure_pick_failed"
)

// Why an automatic draft would not have been sent: the first rule it failed, in this order. A draft
// that is a candidate fails only the gate (ExcludedWorkspaceNotReady, ExcludedArticleNotReady).
const (
	ExcludedNoReplyNeeded     = "no_reply_needed"
	ExcludedNotEmail          = "not_email"
	ExcludedLookedUp          = "looked_up"
	ExcludedProcedure         = "procedure"
	ExcludedPickFailed        = "procedure_pick_failed"
	ExcludedMissingInfo       = "missing_info"
	ExcludedWarnings          = "warnings"
	ExcludedNoArticle         = "no_article"
	ExcludedNotPublic         = "not_public"
	ExcludedNotOpen           = "not_open"
	ExcludedSenderUnverified  = "sender_unverified"
	ExcludedWorkspaceNotReady = "workspace_not_ready"
	ExcludedArticleNotReady   = "article_not_ready"
)

// Labels a person's decision gives a candidate.
const (
	LabelRight = "right"
	LabelWrong = "wrong"
)

// PublicSourcesSQL is true when everything the draft d cites may reach a customer without a person
// (owner rule 2026-11-05, docs/internals/ai-retrieval.md: what reaches a customer is published, in a
// shown language): only knowledge base articles, each one the AI chat may tell customers (published,
// allowed for the help chat), and a cited translation published in a language the help center shows.
// A solved conversation or a team-only article keeps the reply for a person.
const PublicSourcesSQL = `NOT EXISTS (SELECT 1 FROM jsonb_array_elements(d.sources) s
	WHERE s->>'kind' IS DISTINCT FROM 'kb_article'
	OR NOT EXISTS (SELECT 1 FROM kb_help_chat_articles a JOIN kb_articles k
		ON k.workspace_id=a.workspace_id AND k.id=a.id AND NOT k.ai_excluded
		WHERE a.workspace_id=d.workspace_id AND a.id::text=s->>'id')
	OR (COALESCE(s->>'locale','')<>'' AND NOT EXISTS (SELECT 1 FROM kb_help_chat_translations t
		JOIN help_center_languages l ON l.workspace_id=t.workspace_id AND l.locale=t.locale AND l.visible
		WHERE t.workspace_id=d.workspace_id AND t.article_id::text=s->>'id' AND t.locale=s->>'locale')))`

// LabelSQL is the label of the candidate draft d. A reply AI sent is labelled only by a person's check of
// it (ai_auto_answer_checks), or wrong when the customer said it did not help, never by itself (#232). Otherwise: right when a person sent it nearly
// unchanged; wrong
// when it was sent edited, when any other reply went out between its ready_at and its end (an agent
// wrote their own words, whatever happened to the draft afterwards), or when a person pressed Discard;
// NULL otherwise: silence, a discard by resolving or closing, a newer draft (superseded) or expiry say
// nothing about whether it was right.
const LabelSQL = `CASE
	WHEN d.outcome='auto_sent' THEN CASE WHEN EXISTS (SELECT 1 FROM ai_auto_answer_feedback f
		WHERE f.workspace_id=d.workspace_id AND f.draft_id=d.id AND f.verdict='didnt') THEN 'wrong'
		ELSE (SELECT k.verdict FROM ai_auto_answer_checks k WHERE k.workspace_id=d.workspace_id AND k.draft_id=d.id) END
	WHEN d.outcome='sent_unchanged' THEN 'right'
	WHEN d.outcome='sent_edited' THEN 'wrong'
	WHEN EXISTS (SELECT 1 FROM messages m WHERE m.workspace_id=d.workspace_id
		AND m.conversation_id=d.conversation_id AND m.kind='outgoing' AND m.notice_kind IS NULL
		AND m.detached_at IS NULL AND m.created_at>=d.ready_at
		AND (d.decided_at IS NULL OR m.created_at<=d.decided_at) AND m.ai_draft_id IS DISTINCT FROM d.id) THEN 'wrong'
	WHEN d.outcome='discarded' AND d.decided_by_agent_id IS NOT NULL THEN 'wrong'
END`

// MeasuringSQL is true while drafts write themselves for workspace $1, on the workspace or on a
// channel, so new automatic drafts are measured.
const MeasuringSQL = `SELECT ai_level($1,NULL,'','draft') IN ('suggest','auto')
	OR EXISTS (SELECT 1 FROM channels ch WHERE ch.workspace_id=$1 AND ai_level($1,ch.id,'','draft') IN ('suggest','auto'))`

// OnSQL is true while AI sends by itself in workspace $1: drafts are at auto on an email channel, its
// own level or followed from the workspace. AI answers only email (ExcludedNotEmail), so a workspace
// default at auto with no email channel sends nothing.
const OnSQL = `SELECT EXISTS (SELECT 1 FROM channels ch WHERE ch.workspace_id=$1 AND ch.type='email'
	AND ai_level($1,ch.id,'','draft')='auto')`

// Why an article's count started over: a published edit, a person's Wrong on a reply AI sent that cited
// it, a customer's "It didn't".
const (
	ResetEdited     = "edited"
	ResetCheckWrong = "check_wrong"
	ResetDidnt      = "didnt"
)

// articleResets returns the queries of every moment an article's count starts over, for the articles of the
// CTE "wanted" (article_id) of workspace $1: article_id, at, reason. A published edit: the article's first
// published version is no edit, a translation's first published version is (text nobody proved yet), and a
// version of kind draft holds unpublished changes nobody reads yet.
func articleResets() []string {
	return []string{
		`SELECT article_id,created_at AS at,'` + ResetEdited + `' AS reason FROM (
		SELECT v.article_id,v.locale,v.created_at,v.status,v.title,v.body_md,
			lag(v.status) OVER w AS prev_status,lag(v.title) OVER w AS prev_title,lag(v.body_md) OVER w AS prev_body
		FROM (SELECT article_id,''::text AS locale,version,created_at,status,title,body_md FROM kb_article_versions
				WHERE workspace_id=$1 AND kind<>'draft' AND article_id IN (SELECT article_id FROM wanted)
			UNION ALL SELECT article_id,locale,version,created_at,status,title,body_md FROM kb_article_translation_versions
				WHERE workspace_id=$1 AND kind<>'draft' AND article_id IN (SELECT article_id FROM wanted)) v
		WINDOW w AS (PARTITION BY v.article_id,v.locale ORDER BY v.version)) e
	WHERE status='published' AND (prev_status IS NULL AND locale<>''
		OR prev_status IS NOT NULL AND (prev_status<>'published' OR prev_title<>title OR prev_body<>body_md))`,
		// A person's Wrong on a reply AI sent that cites the article.
		`SELECT s.kb_article_id,k.checked_at,'` + ResetCheckWrong + `' FROM ai_auto_answer_checks k
		JOIN ai_draft_sources s ON s.workspace_id=k.workspace_id AND s.draft_id=k.draft_id
		WHERE k.workspace_id=$1 AND k.verdict='wrong' AND s.kb_article_id IN (SELECT article_id FROM wanted)`,
		// A customer's "It didn't" under a reply AI sent that cites the article.
		`SELECT s.kb_article_id,f.voted_at,'` + ResetDidnt + `' FROM ai_auto_answer_feedback f
		JOIN ai_draft_sources s ON s.workspace_id=f.workspace_id AND s.draft_id=f.draft_id
		WHERE f.workspace_id=$1 AND f.verdict='didnt' AND s.kb_article_id IN (SELECT article_id FROM wanted)`,
	}
}

// ArticleGateSQL counts, per article of wanted (a query of article_id in workspace $1), the drafts AI wrote
// (source ai, asked for or automatic) that cite it and that a person sent nearly as written after its last
// reset: article_id, sent_as_written, since (the last reset, NULL without one), since_reason. A draft AI
// sent by itself never counts (#232), nor does one sent edited or discarded (it resets nothing either),
// nor one that looked something up: it may be right because of that data, not the article (#104). A draft
// written under a procedure, or whose procedure could not be chosen, does not count either (#825).
// $2 is now.
func ArticleGateSQL(wanted string) string {
	return `WITH wanted AS (` + wanted + `),
		resets AS (` + strings.Join(articleResets(), "\n\t\tUNION ALL ") + `),
		last AS (SELECT DISTINCT ON (article_id) article_id,at,reason FROM resets WHERE at<=$2 ORDER BY article_id,at DESC,reason)
	SELECT x.article_id,
		(SELECT count(DISTINCT d.id) FROM ai_draft_sources s JOIN ai_drafts d ON d.workspace_id=s.workspace_id AND d.id=s.draft_id
			WHERE s.workspace_id=$1 AND s.kb_article_id=x.article_id AND d.source='ai' AND d.outcome='sent_unchanged' AND NOT d.looked_up
				AND d.procedure_version IS NULL AND d.procedure_pick IS DISTINCT FROM 'failed'
				AND d.decided_at<=$2 AND (l.at IS NULL OR d.decided_at>l.at)),
		l.at,l.reason
	FROM wanted x LEFT JOIN last l ON l.article_id=x.article_id`
}

// Facts are what decides whether a draft is a send candidate, live or replayed.
type Facts struct {
	ReplyNeeded bool
	// Email: the message came by email (live only; a replay is of an email conversation or not at all).
	Email bool
	// LookedUp: the draft asked a lookup server about the customer (live only; a replay looks nothing up).
	LookedUp bool
	// Procedure: the draft was written under one; PickFailed: AI could not choose one (live only).
	Procedure, PickFailed bool
	MissingInfo           bool
	Warnings              int
	Articles              int
	// Public: every source is an article a customer may read (PublicSourcesSQL).
	Public bool
	// Open and SenderOK are the conversation's state and the sender check now (live only).
	Open, SenderOK bool
}

// Excluded is the first rule a draft fails, "" for a send candidate. Live drafts (ai.recordAutoAnswer)
// and replayed ones are judged by this one function. A replay has no conversation state or sender to
// check: it passes Email, Open and SenderOK.
func Excluded(f Facts) string {
	switch {
	case !f.ReplyNeeded:
		return ExcludedNoReplyNeeded
	case !f.Email:
		return ExcludedNotEmail
	case f.LookedUp:
		return ExcludedLookedUp
	case f.Procedure:
		return ExcludedProcedure
	case f.PickFailed:
		return ExcludedPickFailed
	case f.MissingInfo:
		return ExcludedMissingInfo
	case f.Warnings > 0:
		return ExcludedWarnings
	case f.Articles == 0:
		return ExcludedNoArticle
	case !f.Public:
		return ExcludedNotPublic
	case !f.Open:
		return ExcludedNotOpen
	case !f.SenderOK:
		return ExcludedSenderUnverified
	}
	return ""
}

// A replay (#99) checks the workspace on its own past conversations (owner decision 29/11/2026). Each
// question that needed a reply and was scored is one of: handed to a person (AI would not have sent it:
// the first rule of Excluded it fails), sendable as written (AI would have sent it and the judge found it
// close to the team's reply), or wrong (AI would have sent it, partly right or off). drafted is the three
// together.
const (
	ReplayHanded   = "handed"
	ReplaySendable = "sendable"
	ReplayWrong    = "wrong"
)

// ReplayGatePurpose marks a run started to check the workspace for auto-answer ("Run the replay"): only
// such runs prove the workspace's gate, and only they skip the conversations an earlier one of them
// answered wrong. ReplayGateSampleSize is how many conversations it replays, so that at least
// WorkspaceReplayDraftedNeeded of them need a reply.
const (
	ReplayGatePurpose    = "auto_answer_gate"
	ReplayGateSampleSize = 400
)

// ReplayPublicSQL is PublicSourcesSQL for the row b of a replay: every source is an article the AI chat may
// tell customers today (a replay cannot know what was public when the reply was written; today is what AI
// would send), and a cited translation is published in a language the help center shows. A solved
// conversation as a source keeps the question for a person.
const ReplayPublicSQL = `NOT EXISTS (SELECT 1 FROM ai_backtest_sources s WHERE s.workspace_id=b.workspace_id AND s.run_id=b.run_id
		AND s.conversation_id=b.conversation_id AND (s.kb_article_id IS NULL
	OR NOT EXISTS (SELECT 1 FROM kb_help_chat_articles a JOIN kb_articles k
		ON k.workspace_id=a.workspace_id AND k.id=a.id AND NOT k.ai_excluded
		WHERE a.workspace_id=s.workspace_id AND a.id=s.kb_article_id)
	OR (COALESCE(s.kb_locale,'')<>'' AND NOT EXISTS (SELECT 1 FROM kb_help_chat_translations t
		JOIN help_center_languages l ON l.workspace_id=t.workspace_id AND l.locale=t.locale AND l.visible
		WHERE t.workspace_id=s.workspace_id AND t.article_id=s.kb_article_id AND t.locale=s.kb_locale))))`

// ReplayRowSQL is the class of the replayed row b (ReplayHanded, ReplaySendable, ReplayWrong), NULL for a
// row that needed no reply or is not scored yet. The rules are Excluded's, in its order, on the row's facts
// (TestReplayCoverageAndPrecisionUseTheSameCandidateRulesAsLive): a replay is of an email conversation,
// with no state or sender to check now.
const ReplayRowSQL = `CASE WHEN b.reply_needed IS NOT TRUE OR b.score IS NULL THEN NULL
	WHEN b.procedure_version IS NOT NULL OR b.has_missing_info IS NOT FALSE OR b.warning_count>0
		OR NOT EXISTS (SELECT 1 FROM ai_backtest_sources s0 WHERE s0.workspace_id=b.workspace_id AND s0.run_id=b.run_id
			AND s0.conversation_id=b.conversation_id AND s0.kb_article_id IS NOT NULL)
		OR NOT ` + ReplayPublicSQL + ` THEN '` + ReplayHanded + `'
	WHEN b.score='close' THEN '` + ReplaySendable + `' ELSE '` + ReplayWrong + `' END`

// ReplayCandidatesSQL are the conversations of workspace $1 a replay (#99) can replay, newest reply first:
// resolved or closed, with a first agent reply (not a channel's notice) that answers a customer message.
// Columns c.id, reply_id, replay_at.
const ReplayCandidatesSQL = `SELECT c.id, r.id AS reply_id, r.created_at AS replay_at FROM conversations c
	CROSS JOIN LATERAL (SELECT m.id, m.created_at FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND m.kind='outgoing'
		AND m.notice_kind IS NULL AND m.detached_at IS NULL ORDER BY m.created_at, m.id LIMIT 1) r
	WHERE c.workspace_id=$1 AND c.status IN ('resolved','closed')
		AND EXISTS (SELECT 1 FROM messages i WHERE i.workspace_id=c.workspace_id AND i.conversation_id=c.id AND i.kind='incoming'
			AND i.detached_at IS NULL AND i.created_at<r.created_at)`

// ReplayGateFailedSQL are the finished runs g of workspace $1 that checked the workspace and did not pass:
// a wrong answer, or fewer than WorkspaceReplayDraftedNeeded questions drafted. A new check replays other
// conversations (ReplaySkippedSQL): the same ones would repeat the same answers.
const ReplayGateFailedSQL = `SELECT g.id FROM ai_backtest_runs g WHERE g.workspace_id=$1 AND g.purpose='` + ReplayGatePurpose + `'
	AND g.state='finished' AND g.knowledge='as_of_reply' AND (SELECT count(*) FILTER (WHERE x.class='` + ReplayWrong + `')>0 OR count(x.class)<` + replayNeededText + `
		FROM (SELECT ` + ReplayRowSQL + ` AS class FROM ai_backtest_rows b WHERE b.workspace_id=g.workspace_id AND b.run_id=g.id) x)`

// ReplaySkippedSQL is true for a conversation c of workspace $1 a check of the workspace leaves out: one
// that a run of failedRuns (a uuid[] parameter, read first with ReplayGateFailedSQL) replayed. Reading the
// runs first keeps their four numbers out of the per-conversation plan.
func ReplaySkippedSQL(failedRuns string) string {
	return `EXISTS (SELECT 1 FROM ai_backtest_rows k WHERE k.workspace_id=c.workspace_id AND k.conversation_id=c.id
	AND k.run_id=ANY(` + failedRuns + `))`
}

// ReplayGateFailedIDsSQL reads ReplayGateFailedSQL's runs as one uuid[] (never NULL).
const ReplayGateFailedIDsSQL = `SELECT COALESCE(array_agg(id),'{}')::uuid[] FROM (` + ReplayGateFailedSQL + `) f`

const replayNeededText = "300"
