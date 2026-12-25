package domain

import (
	"errors"
	"time"
)

const (
	// KBImportDraftsMax is how many topics an import's offer of drafts holds at most.
	KBImportDraftsMax = 10
	// KBImportDraftsDays is the window of an import's offer: the conversations resolved or closed in
	// the 90 days before the import finished.
	KBImportDraftsDays = 90
	// KBImportDraftsMinConversations is how many solved conversations an offer needs to name topics.
	KBImportDraftsMinConversations = 20
	// KBImportDraftsShownDays is how long an offer stays on Knowledge gaps after it ended, or after it
	// was made when nobody started it.
	KBImportDraftsShownDays = 30
)

// KBImportDraftsNextStep is the line an import's report and notice add after a full run that did not
// fail: where its offer of drafts shows (#349).
const KBImportDraftsNextStep = "Knowledge → Gaps offers drafts for the most frequent questions of the solved conversations of the last 90 days, within a minute; nothing is drafted until someone starts it"

// The states of an offer of drafts after an import, and of its topics.
const (
	KBImportDraftsWaiting = "waiting"
	KBImportDraftsTooFew  = "too_few"
	KBImportDraftsReady   = "ready"
	KBImportDraftsRunning = "running"
	KBImportDraftsDone    = "done"
	KBImportDraftsStopped = "stopped"

	KBImportTopicPending = "pending"
	KBImportTopicQueued  = "queued"
	KBImportTopicDrafted = "drafted"
	KBImportTopicCovered = "skipped_covered"
	// KBImportTopicClosed: its gap was fixed or dismissed, so it needs no article.
	KBImportTopicClosed = "skipped_closed"
	KBImportTopicFailed = "failed"
)

// ErrKBImportDraftsNotFound means the offer is not one of the workspace's.
var ErrKBImportDraftsNotFound = errors.New("no offer of drafts after an import with that id in this workspace")

// KBImportDraftsArticle is the draft an offer wrote for a topic.
type KBImportDraftsArticle struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

// KBImportDraftsTopic is one topic of an offer: a gap the import's conversations asked often.
type KBImportDraftsTopic struct {
	Rank          int                    `json:"rank"`
	GapID         string                 `json:"gap_id"`
	Title         string                 `json:"title"`
	Conversations int                    `json:"conversations"`
	Askers        int                    `json:"askers"`
	Status        string                 `json:"status"`
	Article       *KBImportDraftsArticle `json:"article"`
	ErrorCode     *string                `json:"error_code"`
}

// KBImportDraftsEstimate is what drafting an offer's topics costs: one reply-draft call each.
type KBImportDraftsEstimate struct {
	Drafts                int    `json:"drafts"`
	CostMicroUSD          *int64 `json:"cost_micro_usd"`
	PerDraftMicroUSD      *int64 `json:"per_draft_micro_usd"`
	InputTokens           int64  `json:"input_tokens"`
	OutputTokens          int64  `json:"output_tokens"`
	BilledTo              string `json:"billed_to"`
	AllowanceLeftMicroUSD *int64 `json:"allowance_left_micro_usd"`
	Fits                  *int   `json:"fits"`
}

// KBImportDraftsAI says whether a model writes reply drafts, which an offer's start needs.
type KBImportDraftsAI struct {
	On bool `json:"on"`
}

// KBImportDrafts is the offer of drafts an import made: its topics, its state and its cost.
type KBImportDrafts struct {
	ID               string    `json:"id"`
	SourceName       string    `json:"source_name"`
	ImportFinishedAt time.Time `json:"import_finished_at"`
	Status           string    `json:"status"`
	StopReason       *string   `json:"stop_reason"`
	// StoppedBy is the team member who stopped it; nil when nobody did, or the server did.
	StoppedBy *SavedReplyPerson `json:"stopped_by"`
	// Chosen is how many topics the last start drafted; 0 before one.
	Chosen int `json:"chosen"`
	// Ended is how many of the last start's topics ended: drafted, skipped or failed.
	Ended             int                    `json:"ended"`
	Hidden            bool                   `json:"hidden"`
	ConversationsRead int                    `json:"conversations_read"`
	MinConversations  int                    `json:"min_conversations"`
	Topics            []KBImportDraftsTopic  `json:"topics"`
	Estimate          KBImportDraftsEstimate `json:"estimate"`
	AI                KBImportDraftsAI       `json:"ai"`
	CollectionID      *string                `json:"collection_id"`
	StartedAt         *time.Time             `json:"started_at"`
	FinishedAt        *time.Time             `json:"finished_at"`
}

// Draftable is how many of its topics a start would draft: the pending and failed ones.
func (d KBImportDrafts) Draftable() []string {
	ids := []string{}
	for _, topic := range d.Topics {
		if topic.Status == KBImportTopicPending || topic.Status == KBImportTopicFailed {
			ids = append(ids, topic.GapID)
		}
	}
	return ids
}
