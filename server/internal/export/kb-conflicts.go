package export

import "time"

// KBArticleConflict is one out-of-date flag of an article: a sent reply (MessageID) that the model said
// contradicts the article, with its masked reason, open until someone clears it. A flag cleared through
// an AI agent's token names that token; the label stays when the token is gone.
type KBArticleConflict struct {
	ID                  string     `json:"id"`
	ArticleID           string     `json:"article_id"`
	MessageID           string     `json:"message_id"`
	Reason              string     `json:"reason"`
	CreatedAt           time.Time  `json:"created_at"`
	ClearedAt           *time.Time `json:"cleared_at"`
	ClearedByAgentID    *string    `json:"cleared_by_agent_id"`
	ClearedByTokenID    *string    `json:"cleared_by_token_id"`
	ClearedByTokenLabel *string    `json:"cleared_by_token_label"`
}

func (w *Writer) KBArticleConflict(record KBArticleConflict) error {
	return w.record("kb-article-conflicts.ndjson", record)
}
