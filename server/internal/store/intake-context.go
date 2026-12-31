package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// What a card to be decided comes with, so a person decides it from one read (docs/user/review.md): what was
// said around it in the same place, whether the team answered since, and what each conversation it may join
// is about.

// How much of the place a card carries: the messages before it, those of others between its own, and those
// after it.
const (
	contextBefore  = 10
	contextBetween = 20
	contextAfter   = 3
)

// previewLength is how much of the first message a card's preview holds, in characters (gatheringColumns).
const previewLength = 280

// candidateMessageLength is how much of a conversation's last message a candidate shows, in characters.
const candidateMessageLength = 200

// IntakeTeamReply is the team's last answer in the place after the card's last message.
type IntakeTeamReply struct {
	Name *string   `json:"name"`
	At   time.Time `json:"at"`
	// CustomerWroteSince: the card's customer wrote again after it, on another card or none.
	CustomerWroteSince bool `json:"customer_wrote_since"`
}

// IntakeCandidateMessage is the last public message of a conversation a card may join.
type IntakeCandidateMessage struct {
	Body     string    `json:"body"`
	FromTeam bool      `json:"from_team"`
	At       time.Time `json:"at"`
}

// placeItems reads messages of a place that are not the card's and not the channel's own notices, each with
// its writer's name: the teammate's when the reply was sent from the desk.
func placeItems(ctx context.Context, tx pgx.Tx, workspaceID, threadID, gatheringID, where string, args ...any) ([]ChatItem, error) {
	rows, err := tx.Query(ctx, `SELECT `+chatItemColumns+`,(SELECT COALESCE(NULLIF(a.display_name,''),a.email) FROM agents a WHERE a.workspace_id=i.workspace_id AND a.id=i.agent_id)
		FROM channel_thread_items i WHERE i.workspace_id=$1 AND i.thread_id=$2::uuid AND i.gathering_id IS DISTINCT FROM $3::uuid AND i.role<>'bot' AND `+where,
		append([]any{workspaceID, threadID, gatheringID}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("read messages around a card: %w", err)
	}
	defer rows.Close()
	items := []ChatItem{}
	for rows.Next() {
		var agent *string
		item, err := scanChatItem(rows, &agent)
		if err != nil {
			return nil, fmt.Errorf("read messages around a card: %w", err)
		}
		if item.Sender.Name == nil {
			item.Sender.Name = agent
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// gatheringContext reads what was said around a card to be decided, oldest first, and the team's last answer
// after it.
func gatheringContext(ctx context.Context, tx pgx.Tx, workspaceID string, detail *IntakeGatheringDetail) error {
	detail.Context = []ChatItem{}
	if (detail.State != GatheringDeciding && detail.State != GatheringReview) || len(detail.Items) == 0 {
		return nil
	}
	first, last := detail.Items[0], detail.Items[len(detail.Items)-1]
	read := func(where string, args ...any) ([]ChatItem, error) {
		return placeItems(ctx, tx, workspaceID, first.ThreadID, detail.ID, where, args...)
	}
	before, err := read(`(i.occurred_at,i.id)<($4,$5::uuid) ORDER BY i.occurred_at DESC,i.id DESC LIMIT $6`, first.OccurredAt, first.ID, contextBefore)
	if err != nil {
		return err
	}
	slices.Reverse(before)
	between, err := read(`(i.occurred_at,i.id)>($4,$5::uuid) AND (i.occurred_at,i.id)<($6,$7::uuid) ORDER BY i.occurred_at,i.id LIMIT $8`,
		first.OccurredAt, first.ID, last.OccurredAt, last.ID, contextBetween)
	if err != nil {
		return err
	}
	after, err := read(`(i.occurred_at,i.id)>($4,$5::uuid) ORDER BY i.occurred_at,i.id LIMIT $6`, last.OccurredAt, last.ID, contextAfter)
	if err != nil {
		return err
	}
	detail.Context = append(append(detail.Context, before...), append(between, after...)...)

	var reply IntakeTeamReply
	err = tx.QueryRow(ctx, `WITH reply AS (SELECT i.occurred_at,i.id,i.sender_name,i.agent_id FROM channel_thread_items i
				WHERE i.workspace_id=$1 AND i.thread_id=$2::uuid AND i.role='staff' AND (i.occurred_at,i.id)>($3,$4::uuid) ORDER BY i.occurred_at DESC,i.id DESC LIMIT 1)
		SELECT COALESCE(r.sender_name,(SELECT COALESCE(NULLIF(a.display_name,''),a.email) FROM agents a WHERE a.workspace_id=$1 AND a.id=r.agent_id)),r.occurred_at,
			EXISTS(SELECT 1 FROM channel_thread_items l WHERE l.workspace_id=$1 AND l.thread_id=$2::uuid AND l.role='customer' AND l.sender_kind=$5 AND l.sender_value=$6 AND (l.occurred_at,l.id)>(r.occurred_at,r.id))
		FROM reply r`, workspaceID, first.ThreadID, last.OccurredAt, last.ID, detail.Sender.Kind, detail.Sender.Value).
		Scan(&reply.Name, &reply.At, &reply.CustomerWroteSince)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("read the team's answer after a card: %w", err)
	}
	reply.At = domain.UTC(reply.At)
	detail.TeamReply = &reply
	return nil
}

// describeCandidates gives each conversation a card may join its code, who has it, how many messages its
// customer and the team wrote and the last one. The channel's own notices are neither.
func describeCandidates(ctx context.Context, tx pgx.Tx, workspaceID string, candidates []IntakeCandidate) error {
	if len(candidates) == 0 {
		return nil
	}
	at := make(map[string]int, len(candidates))
	ids := make([]string, len(candidates))
	for i, candidate := range candidates {
		at[candidate.ConversationID], ids[i] = i, candidate.ConversationID
	}
	rows, err := tx.Query(ctx, `SELECT c.id::text,NULLIF(c.display_ref,''),c.assignee_id::text,
			(SELECT COALESCE(NULLIF(a.display_name,''),a.email) FROM agents a WHERE a.workspace_id=c.workspace_id AND a.id=c.assignee_id),
			(SELECT count(*) FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND m.kind IN ('incoming','outgoing') AND m.notice_kind IS NULL AND m.detached_at IS NULL),
			l.body,l.kind,l.created_at
		FROM conversations c LEFT JOIN LATERAL (SELECT left(m.body,$3) AS body,m.kind,m.created_at FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id
			AND m.kind IN ('incoming','outgoing') AND m.notice_kind IS NULL AND m.detached_at IS NULL ORDER BY m.created_at DESC,m.id DESC LIMIT 1) l ON true
		WHERE c.workspace_id=$1 AND c.id=ANY($2::uuid[])`, workspaceID, ids, candidateMessageLength)
	if err != nil {
		return fmt.Errorf("describe intake candidates: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var ref, assigneeID, assigneeName, body, kind *string
		var count int
		var sent *time.Time
		if err := rows.Scan(&id, &ref, &assigneeID, &assigneeName, &count, &body, &kind, &sent); err != nil {
			return fmt.Errorf("describe intake candidates: %w", err)
		}
		c := &candidates[at[id]]
		c.ConversationRef, c.AssigneeID, c.AssigneeName, c.MessageCount = ref, assigneeID, assigneeName, count
		if body != nil {
			c.LastMessage = &IntakeCandidateMessage{Body: *body, FromTeam: *kind == "outgoing", At: domain.UTC(*sent)}
		}
	}
	return rows.Err()
}

// A mention as a chat channel writes it in a message: the person's id on the channel ("[@2435403143937537556]").
var (
	// cutMention is one at the end of a text that was cut before its end, by the channel (a subject), by AI's limits or
	// by the query. Its id is digits, so words a person typed after "[@" stay.
	cutMention    = regexp.MustCompile(`\s*\[@[0-9]+$`)
	mentionMark   = regexp.MustCompile(`\[@([^\[\]\s]{1,200})\]`)
	channelUserID = regexp.MustCompile(`^[0-9]{6,}$`)
)

// unknownMention stands for someone mentioned who never wrote on the channel, so no name is known.
const unknownMention = "@someone"

// nameMentions writes the mentions in what a card of the channel shows as names ("@Tu"): of the people who
// wrote on the channel, or of the channel's own account.
func nameMentions(ctx context.Context, tx pgx.Tx, workspaceID, channel string, texts []*string) error {
	var ids []string
	for _, text := range texts {
		*text = cutMention.ReplaceAllString(*text, "")
		for _, mark := range mentionMark.FindAllStringSubmatch(*text, -1) {
			if !slices.Contains(ids, mark[1]) {
				ids = append(ids, mark[1])
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT s.sender_value,s.name FROM channel_senders s WHERE s.workspace_id=$1 AND s.channel_id=$2::uuid AND s.sender_value=ANY($3) AND s.name IS NOT NULL
		UNION ALL SELECT c.external_account,c.name FROM channels c WHERE c.workspace_id=$1 AND c.id=$2::uuid AND c.external_account=ANY($3)`, workspaceID, channel, ids)
	if err != nil {
		return fmt.Errorf("read who is mentioned: %w", err)
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return fmt.Errorf("read who is mentioned: %w", err)
		}
		names[id] = name
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, text := range texts {
		*text = mentionMark.ReplaceAllStringFunc(*text, func(mark string) string {
			id := mentionMark.FindStringSubmatch(mark)[1]
			if name, known := names[id]; known {
				return "@" + name
			}
			if channelUserID.MatchString(id) {
				return unknownMention
			}
			return mark
		})
	}
	return nil
}

// cardTexts are the texts of a card a mention may stand in.
func cardTexts(g *IntakeGathering) []*string {
	texts := []*string{&g.Preview}
	if g.AIDecision != nil && g.AIDecision.Reason != nil {
		texts = append(texts, g.AIDecision.Reason)
	}
	if g.Suggestion != nil {
		for _, text := range []*string{g.Suggestion.Subject, g.Suggestion.Reason, g.Suggestion.TargetSubject, g.Suggestion.RunnerUpSubject} {
			if text != nil {
				texts = append(texts, text)
			}
		}
	}
	return texts
}

func detailTexts(detail *IntakeGatheringDetail) []*string {
	texts := cardTexts(&detail.IntakeGathering)
	for i := range detail.Items {
		texts = append(texts, &detail.Items[i].Body)
	}
	for i := range detail.Context {
		texts = append(texts, &detail.Context[i].Body)
	}
	for i := range detail.Decisions {
		for _, text := range []*string{detail.Decisions[i].Subject, detail.Decisions[i].Reason} {
			if text != nil {
				texts = append(texts, text)
			}
		}
	}
	for i := range detail.Candidates {
		texts = append(texts, &detail.Candidates[i].Subject)
		if detail.Candidates[i].LastMessage != nil {
			texts = append(texts, &detail.Candidates[i].LastMessage.Body)
		}
	}
	return texts
}

// nameCardMentions names the mentions of a page of cards, one read per channel.
func nameCardMentions(ctx context.Context, tx pgx.Tx, workspaceID string, cards []IntakeGathering) error {
	byChannel := map[string][]*string{}
	for i := range cards {
		byChannel[cards[i].ChannelID] = append(byChannel[cards[i].ChannelID], cardTexts(&cards[i])...)
	}
	for channel, texts := range byChannel {
		if err := nameMentions(ctx, tx, workspaceID, channel, texts); err != nil {
			return err
		}
	}
	for i := range cards {
		cards[i].Preview = clip(cards[i].Preview, previewLength)
	}
	return nil
}

// nameDetailMentions names the mentions of everything a card's detail shows.
func nameDetailMentions(ctx context.Context, tx pgx.Tx, workspaceID string, detail *IntakeGatheringDetail) error {
	if err := nameMentions(ctx, tx, workspaceID, detail.ChannelID, detailTexts(detail)); err != nil {
		return err
	}
	// A name may be longer than the id it stands for.
	detail.Preview = clip(detail.Preview, previewLength)
	for i := range detail.Candidates {
		if last := detail.Candidates[i].LastMessage; last != nil {
			last.Body = clip(last.Body, candidateMessageLength)
		}
	}
	return nil
}

// nameMessageMentions names the mentions in the messages of a conversation of a chat channel, as they are read; what
// is stored stays as the channel wrote it. A channel without chats (email) has no such mentions.
func nameMessageMentions(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string, messages []domain.Message) error {
	var texts []*string
	for i := range messages {
		if messages[i].Kind != "note" && mentionMark.MatchString(messages[i].Body) {
			texts = append(texts, &messages[i].Body)
		}
	}
	if len(texts) == 0 {
		return nil
	}
	var channel string
	err := tx.QueryRow(ctx, `SELECT c.channel_id::text FROM conversations c WHERE c.workspace_id=$1 AND c.id=$2::uuid
		AND EXISTS(SELECT 1 FROM channel_threads t WHERE t.workspace_id=c.workspace_id AND t.channel_id=c.channel_id)`, workspaceID, conversationID).Scan(&channel)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the conversation's chat channel: %w", err)
	}
	return nameMentions(ctx, tx, workspaceID, channel, texts)
}

// gatheringDetail reads all of a card: its items, oldest first, its decisions, newest first, and, while it is
// to be decided, what was said around it, the conversations it may join as of now and the channel's commands.
func (s *Store) gatheringDetail(ctx context.Context, tx pgx.Tx, workspaceID string, g IntakeGathering, now time.Time) (IntakeGatheringDetail, error) {
	detail := IntakeGatheringDetail{IntakeGathering: g}
	var err error
	if detail.Items, err = gatheringItems(ctx, tx, workspaceID, g.ID); err != nil {
		return detail, err
	}
	if detail.Decisions, err = gatheringDecisions(ctx, tx, workspaceID, []string{g.ID}); err != nil {
		return detail, err
	}
	if err = gatheringContext(ctx, tx, workspaceID, &detail); err != nil {
		return detail, err
	}
	if detail.Candidates, err = s.gatheringCandidates(ctx, tx, workspaceID, g, now); err != nil {
		return detail, err
	}
	if err = describeCandidates(ctx, tx, workspaceID, detail.Candidates); err != nil {
		return detail, err
	}
	if err = nameDetailMentions(ctx, tx, workspaceID, &detail); err != nil {
		return detail, err
	}
	detail.Commands, err = s.openCommands(ctx, tx, workspaceID, g.ChannelID)
	return detail, err
}

// MaxIntakeDetailPage is the most cards a page with detail holds: each carries up to candidateLimit
// conversations and what was said around it.
const MaxIntakeDetailPage = 10

// IntakeGatheringDetailPage is a page of cards, each with its detail.
type IntakeGatheringDetailPage struct {
	Items []IntakeGatheringDetail `json:"items"`
	Next  *string                 `json:"next_cursor"`
}

// IntakeGatheringDetails is IntakeGatherings with the detail of every card, at most MaxIntakeDetailPage.
func (s *Store) IntakeGatheringDetails(ctx context.Context, workspaceID, list, channelID, scope, decidedBy, cursor string, limit int, now time.Time) (IntakeGatheringDetailPage, error) {
	if limit <= 0 || limit > MaxIntakeDetailPage {
		limit = MaxIntakeDetailPage
	}
	page := IntakeGatheringDetailPage{Items: []IntakeGatheringDetail{}}
	cards, err := s.IntakeGatherings(ctx, workspaceID, list, channelID, scope, decidedBy, cursor, limit)
	if err != nil || len(cards.Items) == 0 {
		return page, err
	}
	page.Next = cards.Next
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (IntakeGatheringDetailPage, error) {
		for _, card := range cards.Items {
			detail, err := s.gatheringDetail(ctx, tx, workspaceID, card, now)
			if err != nil {
				return page, err
			}
			page.Items = append(page.Items, detail)
		}
		return page, nil
	})
}
