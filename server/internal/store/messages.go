package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/milestones"
	"github.com/jackc/pgx/v5"
)

// messageSelect returns timeline rows with their email delivery (outgoing) and envelope (incoming).
// author_name is resolved on read: the stored name (imported messages) wins, then the authoring team
// member's display name or email, then the conversation's contact name when the contact sent the email,
// then for a chat message the name the chat gave its sender (a group conversation holds several customers).
// A copied colleague who answers the thread is not the contact, so that message keeps no name.
const messageSelect = `SELECT m.id::text,m.conversation_id::text,m.author_agent_id::text,
	COALESCE(m.author_name,NULLIF(aa.display_name,''),aa.email,
		CASE WHEN m.kind='incoming' AND lower(ct.email)=lower(m.email_meta->>'from') THEN NULLIF(ct.name,'') END,
		CASE WHEN m.kind='incoming' AND m.channel_id IS NOT NULL THEN (SELECT NULLIF(i.sender_name,'') FROM channel_thread_items i
			WHERE i.workspace_id=m.workspace_id AND i.message_id=m.id AND i.role='customer' ORDER BY i.occurred_at,i.id LIMIT 1) END),
	m.kind,m.body,m.body_html,m.origin,m.created_at,m.email_meta,m.cc,
	o.status,o.attempts,o.last_error,o.sent_at,t.id::text,t.label,t.scope,COALESCE(NULLIF(ta.display_name,''),ta.email),m.agent_request_id::text,m.reply_number,
	m.ai_draft_id::text,ad.outcome,ad.source,dt.id::text,dt.label,COALESCE(NULLIF(da.display_name,''),da.email),m.channel_id::text,m.external_id,m.channel_meta,o.last_error_code,m.other_contact_id::text,m.intake_reply_kind,m.notice_kind,
	COALESCE(o.final,false),
	CASE WHEN ad.outcome='auto_sent' THEN jsonb_build_object('draft_id',ad.id,'check',CASE WHEN ad.auto_check_wanted THEN 'needed' ELSE 'not_needed' END,
		'verdict',ck.verdict,'checked_at',ck.checked_at,
		'feedback',fb.verdict,'feedback_at',fb.voted_at,'feedback_changed_from',fb.changed_from,'feedback_unassigned',COALESCE(fb.unassigned,false),
		'resolution',rs.kind,'resolved_at',rs.confirmed_at,
		'checked_by_name',(SELECT COALESCE(NULLIF(btrim(ca.display_name),''),ca.email) FROM agents ca WHERE ca.workspace_id=ck.workspace_id AND ca.id=ck.checked_by_agent_id),
		'articles',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',ka.id,'number',ka.number,'title',ka.title) ORDER BY ka.number) FROM ai_draft_sources ds
			JOIN kb_articles ka ON ka.workspace_id=ds.workspace_id AND ka.id=ds.kb_article_id WHERE ds.workspace_id=ad.workspace_id AND ds.draft_id=ad.id),'[]'::jsonb)) END,
	o.channel_type,o.fallback_from,o.fallback_reason,COALESCE(ct.email,'')<>'',COALESCE(o.simulated,false)
	FROM messages m JOIN conversations c ON c.id=m.conversation_id AND c.workspace_id=m.workspace_id
	LEFT JOIN agents aa ON aa.workspace_id=m.workspace_id AND aa.id=m.author_agent_id
	LEFT JOIN contacts ct ON ct.workspace_id=c.workspace_id AND ct.id=c.contact_id
	LEFT JOIN channel_outbox o ON o.workspace_id=m.workspace_id AND o.message_id=m.id
	LEFT JOIN sessions t ON t.workspace_id=m.workspace_id AND t.id=m.agent_token_id
	LEFT JOIN agents ta ON ta.workspace_id=t.workspace_id AND ta.id=t.agent_id
	LEFT JOIN ai_drafts ad ON ad.workspace_id=m.workspace_id AND ad.id=m.ai_draft_id
	LEFT JOIN ai_auto_answer_checks ck ON ck.workspace_id=ad.workspace_id AND ck.draft_id=ad.id
	LEFT JOIN ai_auto_answer_feedback fb ON fb.workspace_id=ad.workspace_id AND fb.draft_id=ad.id
	LEFT JOIN ai_auto_answer_resolutions rs ON rs.workspace_id=ad.workspace_id AND rs.draft_id=ad.id
	LEFT JOIN sessions dt ON dt.workspace_id=ad.workspace_id AND dt.id=ad.requested_by_token_id AND ad.source='written'
	LEFT JOIN agents da ON da.workspace_id=dt.workspace_id AND da.id=dt.agent_id`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanMessage(row rowScanner) (domain.Message, error) {
	var message domain.Message
	var meta []byte
	var status, lastError, tokenID, tokenLabel, tokenScope, tokenAgent, reasonCode *string
	var drafterID, drafterLabel, drafterAgent *string
	var channelMeta []byte
	var attempts *int32
	var sentAt *time.Time
	var final bool
	var autoAnswer []byte
	var outboxType, fallbackFrom, fallbackReason *string
	var hasEmail, simulated bool
	if err := row.Scan(&message.ID, &message.ConversationID, &message.AuthorAgentID, &message.AuthorName, &message.Kind, &message.Body,
		&message.BodyHTML, &message.Origin, &message.CreatedAt, &meta, &message.CC, &status, &attempts, &lastError, &sentAt,
		&tokenID, &tokenLabel, &tokenScope, &tokenAgent, &message.AgentRequestID, &message.ReplyNumber, &message.AIDraftID, &message.AIDraftOutcome, &message.AIDraftSource, &drafterID, &drafterLabel, &drafterAgent,
		&message.ChannelID, &message.ExternalID, &channelMeta, &reasonCode, &message.OtherContactID, &message.IntakeReplyKind, &message.NoticeKind, &final, &autoAnswer,
		&outboxType, &fallbackFrom, &fallbackReason, &hasEmail, &simulated); err != nil {
		return domain.Message{}, err
	}
	if autoAnswer != nil {
		message.AutoAnswer = &domain.MessageAutoAnswer{}
		if err := json.Unmarshal(autoAnswer, message.AutoAnswer); err != nil {
			return domain.Message{}, fmt.Errorf("decode the check of a reply AI sent: %w", err)
		}
		message.AutoAnswer.CheckedAt = domain.UTCOptional(message.AutoAnswer.CheckedAt)
		message.AutoAnswer.FeedbackAt = domain.UTCOptional(message.AutoAnswer.FeedbackAt)
		message.AutoAnswer.ResolvedAt = domain.UTCOptional(message.AutoAnswer.ResolvedAt)
	}
	message.CreatedAt = domain.UTC(message.CreatedAt)
	if drafterID != nil && drafterLabel != nil && drafterAgent != nil {
		message.DraftedBy = &domain.MessageToken{ID: *drafterID, Label: *drafterLabel, AgentName: *drafterAgent}
	}
	if tokenID != nil && tokenLabel != nil && tokenScope != nil && tokenAgent != nil {
		message.AgentToken = &domain.MessageToken{ID: *tokenID, Label: *tokenLabel, AgentName: *tokenAgent}
	}
	if channelMeta != nil {
		message.ChannelMeta = channelMeta
	}
	message.Attachments = []domain.Attachment{}
	message.Mentions = []domain.NoteMention{}
	if message.CC == nil {
		message.CC = []string{}
	}
	if status != nil && attempts != nil {
		message.Delivery = &domain.MessageDelivery{Status: *status, Attempts: int(*attempts), LastError: lastError, ReasonCode: reasonCode, SentAt: domain.UTCOptional(sentAt), Simulated: simulated}
		// A reply with no channel or no address to go to, or one that fails the same way each time, is no retry.
		code := ""
		if reasonCode != nil {
			code = *reasonCode
		}
		// A help chat visitor who left without an email gave one since: the reply can go by email now.
		noRecipient := code == "no_recipient" && (fallbackFrom == nil || !hasEmail)
		message.Delivery.Retryable = *status == "failed" && !final && code != "channel_removed" && !noRecipient
		// A help chat reply says whether it went into the open chat or by email, and why.
		switch {
		case fallbackFrom != nil && *fallbackFrom == domain.ChannelHelpChat:
			via := domain.DeliveryViaEmail
			message.Delivery.Via, message.Delivery.ViaReason = &via, fallbackReason
		case outboxType != nil && *outboxType == domain.ChannelHelpChat:
			via := domain.DeliveryViaChat
			message.Delivery.Via = &via
		}
	}
	if meta != nil {
		var envelope domain.IncomingEmail
		if err := json.Unmarshal(meta, &envelope); err != nil {
			return domain.Message{}, fmt.Errorf("decode email metadata: %w", err)
		}
		if envelope.Attachments == nil {
			envelope.Attachments = []domain.EmailAttachment{}
		}
		message.Email = &envelope
	}
	return message, nil
}

func (s *Store) ListMessages(ctx context.Context, workspaceID, conversationID string) ([]domain.Message, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.Message, error) {
		return listMessages(ctx, tx, workspaceID, conversationID)
	})
}

// Timeline is a conversation's timeline as a person opens it: its messages and the rules that ran on it.
type Timeline struct {
	Messages     []domain.Message
	ArrivalRules []domain.ArrivalRuleRun
	TimeRules    []domain.ArrivalRuleRun
}

// ListTimeline reads the messages and the rule runs of a conversation in one transaction, so a
// conversation opened from a list shows what its rules did without another request.
func (s *Store) ListTimeline(ctx context.Context, workspaceID, conversationID string) (Timeline, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (Timeline, error) {
		messages, err := listMessages(ctx, tx, workspaceID, conversationID)
		if err != nil {
			return Timeline{}, err
		}
		if err := nameMessageMentions(ctx, tx, workspaceID, conversationID, messages); err != nil {
			return Timeline{}, err
		}
		arrival, waited, err := arrivalRuleRuns(ctx, tx, workspaceID, conversationID)
		if err != nil {
			return Timeline{}, err
		}
		if arrival == nil {
			arrival = []domain.ArrivalRuleRun{}
		}
		if waited == nil {
			waited = []domain.ArrivalRuleRun{}
		}
		return Timeline{Messages: messages, ArrivalRules: arrival, TimeRules: waited}, nil
	})
}

func listMessages(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) ([]domain.Message, error) {
	// A chat message taken back to the intake queue is out of the timeline until it is decided again.
	rows, err := tx.Query(ctx, messageSelect+` WHERE m.workspace_id=$1 AND m.conversation_id=$2 AND m.detached_at IS NULL ORDER BY m.created_at,m.id`, workspaceID, conversationID)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()
	messages := make([]domain.Message, 0)
	for rows.Next() {
		message, err := scanMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate messages: %w", err)
	}
	rows.Close()
	if err := attachMentions(ctx, tx, workspaceID, messages); err != nil {
		return nil, err
	}
	if err := attachMessageSatisfaction(ctx, tx, workspaceID, messages); err != nil {
		return nil, err
	}
	return messages, attachConversationFiles(ctx, tx, workspaceID, conversationID, messages)
}

type messageQuerier interface {
	Querier
	rowsQuerier
}

func getMessage(ctx context.Context, query messageQuerier, workspaceID, messageID string) (domain.Message, error) {
	message, err := scanMessage(query.QueryRow(ctx, messageSelect+` WHERE m.workspace_id=$1 AND m.id=$2`, workspaceID, messageID))
	if err != nil {
		return domain.Message{}, fmt.Errorf("get message: %w", err)
	}
	if err := attachMessageFiles(ctx, query, workspaceID, &message); err != nil {
		return domain.Message{}, err
	}
	one := []domain.Message{message}
	if err := attachMentions(ctx, query, workspaceID, one); err != nil {
		return domain.Message{}, err
	}
	if err := attachMessageSatisfaction(ctx, query, workspaceID, one); err != nil {
		return domain.Message{}, err
	}
	return one[0], nil
}

// Actor is who wrote something: an agent, and the agent token they used when an AI agent wrote it
// for them. TokenID is empty for what a person did.
type Actor struct {
	AgentID string
	TokenID string
	// RequestID is the agent request whose approval writes the message; empty otherwise.
	RequestID string
	// AIDraftID is the AI draft a reply was written from; empty otherwise.
	AIDraftID string
	// AIDraftFileIDs are the files of that draft the reply carries; nil carries every one of them.
	AIDraftFileIDs *[]string
	// NoticeKind marks a reply the channel sends by itself (its received notice): no reply of the team.
	NoticeKind string
	// AutoSent marks the reply AI sends by itself from AIDraftID (SendAutoAnswer): its draft is recorded
	// as auto_sent there, never as sent by a person.
	AutoSent bool
	// Mentions are the teammates a note asks, each an agent id or email address; they are resolved to
	// active members of the workspace in the note's transaction (MentionRefusedError otherwise).
	Mentions []string
	// Via sends a notice through this chat channel, to the place the conversation's newest item of it is
	// in, whatever channel carries the conversation's replies (a chat message moved into a conversation
	// that came by email is told in its chat, never by email).
	Via *channels.Channel
	// ChannelID names a channel acting by itself (a help chat visitor's email merging contacts).
	ChannelID string
}

// CreateMessage stores a reply or note with files already written to attachment storage (only
// Filename, ContentType and Object are read). A reply is queued for email when the workspace has an
// email channel; a note never is. When it fails, the caller owns the stored bytes.
func (s *Store) CreateMessage(ctx context.Context, workspaceID, conversationID string, actor Actor, kind, body string, files ...NewAttachment) (domain.Message, error) {
	return s.CreateMessageWithCC(ctx, workspaceID, conversationID, actor, kind, body, nil, files...)
}

// ErrCCOnNote means a Cc list came with a private note: only a reply is emailed.
var ErrCCOnNote = errors.New("only a reply can be copied to other addresses")

// CreateMessageWithCC is CreateMessage for a reply copied to the given addresses. The caller has
// validated and de-duplicated them; the list is stored with the reply so every delivery attempt
// sends to the same people. On the trial it may name only addresses the customer already wrote from
// or copied.
func (s *Store) CreateMessageWithCC(ctx context.Context, workspaceID, conversationID string, actor Actor, kind, body string, cc []string, files ...NewAttachment) (domain.Message, error) {
	return s.CreateReply(ctx, workspaceID, conversationID, actor, kind, body, cc, nil, files...)
}

// CreateReply is CreateMessageWithCC for a sender who says which replies they had seen: with seen set,
// a reply (never a note) is refused with *domain.ReplyConflictError, and nothing stored, when the
// conversation has a reply numbered above seen. The numbering lock is held from the check to the insert
// (taken first, as every other writer of a reply takes it before any conversation row lock), so two
// replies sent at once with the same seen never both go.
func (s *Store) CreateReply(ctx context.Context, workspaceID, conversationID string, actor Actor, kind, body string, cc []string, seen *int, files ...NewAttachment) (domain.Message, error) {
	message, _, err := s.CreateReplyOnce(ctx, workspaceID, conversationID, "", actor, kind, body, cc, seen, files...)
	return message, err
}

// ErrIdempotencyKeyReused means a message key already names a message of the workspace that differs from
// this one (another conversation, kind, text, author, copies or files): the client reused a key for a new message.
var ErrIdempotencyKeyReused = errors.New("the idempotency key already names another message")

// CreateReplyOnce is CreateReply that remembers key, the client's name for this submit (empty: none).
// When the workspace already holds a message under key, it is returned with replayed true and nothing is
// stored, emailed or checked again; the files the caller stored for the repeat stay unreferenced. A key
// held by a different message is ErrIdempotencyKeyReused. A lock on the key makes requests that arrive at
// once wait for the first, so they find its message instead of storing their own.
func (s *Store) CreateReplyOnce(ctx context.Context, workspaceID, conversationID, key string, actor Actor, kind, body string, cc []string, seen *int, files ...NewAttachment) (message domain.Message, replayed bool, err error) {
	if len(cc) > 0 && kind != "outgoing" {
		return domain.Message{}, false, ErrCCOnNote
	}
	if len(cc) == 0 {
		cc = nil
	}
	tx, err := s.db.BeginWorkspace(ctx, workspaceID)
	if err != nil {
		return domain.Message{}, false, fmt.Errorf("begin message creation: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if key != "" {
		existing, found, err := messageForKey(ctx, tx, workspaceID, conversationID, key, actor, kind, body, cc, files)
		if err != nil || found {
			return existing, found, err
		}
	}
	if kind == "outgoing" {
		if err := checkReplySeen(ctx, tx, workspaceID, conversationID, seen, true); err != nil {
			return domain.Message{}, false, err
		}
	}
	// The files of the draft the reply is sent from go with it, as attachments on the same bytes; the
	// draft's own rows go in this transaction, so no file is counted twice.
	var draftFiles []NewAttachment
	var leftBehind []string
	if kind == "outgoing" {
		if draftFiles, leftBehind, err = draftFilesForReply(ctx, tx, workspaceID, conversationID, actor.AIDraftID, actor.AIDraftFileIDs, files); err != nil {
			return domain.Message{}, false, err
		}
	} else if actor.AIDraftFileIDs != nil && len(*actor.AIDraftFileIDs) > 0 {
		return domain.Message{}, false, ErrDraftFileUnknown
	}
	// The draft's rows go before the reply's attachment rows come: the storage cap then counts the kept
	// files once. Their keys stay locked (VerifyObjects) until the commit, so no cleanup takes the bytes.
	if kind == "outgoing" && actor.AIDraftID != "" && (len(draftFiles) > 0 || len(leftBehind) > 0) {
		keys := slices.Clone(leftBehind)
		for _, file := range draftFiles {
			keys = append(keys, file.Object.Key)
		}
		if err := lockObjects(ctx, tx, keys); err != nil {
			return domain.Message{}, false, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ai_draft_files WHERE workspace_id=$1 AND draft_id::text=$2`, workspaceID, actor.AIDraftID); err != nil {
			return domain.Message{}, false, fmt.Errorf("hand the draft's files to the reply: %w", err)
		}
	}
	message, err = s.createMessage(ctx, tx, workspaceID, conversationID, actor, kind, body, cc, append(slices.Clone(files), draftFiles...))
	if err != nil {
		return domain.Message{}, false, err
	}
	if key != "" {
		var selection *draftSelection
		if actor.AIDraftID != "" {
			selection = &draftSelection{Draft: actor.AIDraftID, Pick: sortedPick(actor.AIDraftFileIDs), Files: []selectedFile{}}
			for _, file := range draftFiles {
				selection.Files = append(selection.Files, selectedFile{Name: file.Filename, Size: file.Object.Size, SHA256: file.Object.SHA256})
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO message_idempotency_keys(workspace_id,key,message_id,draft_selection) VALUES($1,$2,$3,$4)`,
			workspaceID, key, message.ID, selection); err != nil {
			return domain.Message{}, false, fmt.Errorf("remember message key: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Message{}, false, fmt.Errorf("commit message creation: %w", err)
	}
	// The draft's files the person left out go, unless another row still uses the same bytes. A failure
	// keeps them: a stray file costs space, never data.
	for _, key := range slices.Compact(slices.Sorted(slices.Values(leftBehind))) {
		if err := s.DiscardObject(context.WithoutCancel(ctx), workspaceID, key); err != nil {
			slog.Error("discard a draft file left out of the reply", "error", err)
		}
	}
	return message, false, nil
}

// messageForKey takes the key's lock and reads the message the key already names, if any. The message must
// be this one: same conversation, kind, text, author, copies and files, else the key was reused.
func messageForKey(ctx context.Context, tx pgx.Tx, workspaceID, conversationID, key string, actor Actor, kind, body string, cc []string, files []NewAttachment) (domain.Message, bool, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "message-key:"+workspaceID+":"+key); err != nil {
		return domain.Message{}, false, fmt.Errorf("lock message key: %w", err)
	}
	var messageID, existingConversation, existingKind, existingBody, author string
	var selection *draftSelection
	err := tx.QueryRow(ctx, `SELECT m.id::text,m.conversation_id::text,m.kind,m.body,COALESCE(m.author_agent_id::text,''),k.draft_selection
		FROM message_idempotency_keys k JOIN messages m ON m.workspace_id=k.workspace_id AND m.id=k.message_id
		WHERE k.workspace_id=$1 AND k.key=$2`, workspaceID, key).Scan(&messageID, &existingConversation, &existingKind, &existingBody, &author, &selection)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Message{}, false, nil
	}
	if err != nil {
		return domain.Message{}, false, fmt.Errorf("read message key: %w", err)
	}
	if existingConversation != conversationID || existingKind != kind || existingBody != body || author != actor.AgentID {
		return domain.Message{}, false, ErrIdempotencyKeyReused
	}
	message, err := getMessage(ctx, tx, workspaceID, messageID)
	if err != nil {
		return domain.Message{}, false, err
	}
	// The copies are compared as they are stored: without the conversation's contact.
	cc, err = withoutContact(ctx, tx, workspaceID, conversationID, cc)
	if err != nil {
		return domain.Message{}, false, err
	}
	sent := make([]fileIdentity, 0, len(files))
	for _, file := range files {
		sent = append(sent, fileIdentity{name: file.Filename, size: file.Object.Size, sha256: file.Object.SHA256})
	}
	stored := make([]fileIdentity, 0, len(message.Attachments))
	for _, file := range message.Attachments {
		stored = append(stored, fileIdentity{name: file.Filename, size: file.Size, sha256: file.SHA256})
	}
	// A reply sent from a draft also carries the draft's files, which a repeat no longer finds on the
	// draft: the key remembers the draft, the files asked for and the ones that went, so a repeat must
	// name the same draft and files, and upload the same files besides.
	if selection != nil || actor.AIDraftID != "" {
		if selection == nil || selection.Draft != actor.AIDraftID || !samePick(selection.Pick, actor.AIDraftFileIDs) {
			return domain.Message{}, false, ErrIdempotencyKeyReused
		}
		for _, file := range selection.Files {
			if index := slices.Index(stored, fileIdentity{name: file.Name, size: file.Size, sha256: file.SHA256}); index >= 0 {
				stored = slices.Delete(stored, index, index+1)
			}
		}
	}
	if messageInputFingerprint(cc, sent) != messageInputFingerprint(message.CC, stored) {
		return domain.Message{}, false, ErrIdempotencyKeyReused
	}
	return message, true, nil
}

// draftSelection is what a reply sent from a draft took from it, kept with its Idempotency-Key: the
// draft, the files asked for (ai_draft_file_ids, sorted; nil for all of them) and the files that went.
type draftSelection struct {
	Draft string         `json:"draft"`
	Pick  *[]string      `json:"pick"`
	Files []selectedFile `json:"files"`
}

type selectedFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func sortedPick(pick *[]string) *[]string {
	if pick == nil {
		return nil
	}
	sorted := slices.Sorted(slices.Values(*pick))
	if sorted == nil {
		sorted = []string{}
	}
	return &sorted
}

func samePick(stored, asked *[]string) bool {
	asked = sortedPick(asked)
	if stored == nil || asked == nil {
		return stored == nil && asked == nil
	}
	return slices.Equal(*stored, *asked)
}

// fileIdentity is what makes two files of a message the same one: name, size and bytes.
type fileIdentity struct {
	name   string
	size   int64
	sha256 string
}

// messageInputFingerprint names the copies and files of a message: the copies in order, the files in any
// order. Each list is counted first and every part is length-prefixed, so no two inputs share a name.
func messageInputFingerprint(cc []string, files []fileIdentity) string {
	sorted := slices.Clone(files)
	slices.SortFunc(sorted, func(a, b fileIdentity) int {
		return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.size, b.size), cmp.Compare(a.sha256, b.sha256))
	})
	parts := append([]string{"cc", strconv.Itoa(len(cc))}, cc...)
	parts = append(parts, "files", strconv.Itoa(len(sorted)))
	for _, file := range sorted {
		parts = append(parts, file.name, strconv.FormatInt(file.size, 10), file.sha256)
	}
	return RequestFingerprint(parts...)
}

// createMessage writes a message, its files and its outbox row inside tx; see CreateMessageWithCC.
func (s *Store) createMessage(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string, actor Actor, kind, body string, cc []string, files []NewAttachment) (domain.Message, error) {
	if kind == "outgoing" {
		if importID, err := SyncedFromFreshdesk(ctx, tx, workspaceID, conversationID); err != nil {
			return domain.Message{}, err
		} else if importID != "" {
			return domain.Message{}, &domain.SyncedFromFreshdeskError{ImportID: importID}
		}
	}
	cc, err := withoutContact(ctx, tx, workspaceID, conversationID, cc)
	if err != nil {
		return domain.Message{}, err
	}
	var messageID string
	if actor.AIDraftID != "" && kind != "outgoing" {
		return domain.Message{}, domain.ErrAIDraftNotReady
	}
	// The draft is read and locked before the reply names it: another conversation's or another
	// workspace's id never reaches the insert.
	draft, err := lockAIDraft(ctx, tx, workspaceID, conversationID, actor.AIDraftID)
	if err != nil {
		return domain.Message{}, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO messages(workspace_id,conversation_id,author_agent_id,agent_token_id,agent_request_id,kind,body,cc,ai_draft_id,notice_kind)
		SELECT $1,c.id,NULLIF($3::text,'')::uuid,NULLIF($4,'')::uuid,NULLIF($8,'')::uuid,$5,$6,$7,NULLIF($9,'')::uuid,NULLIF($10,'') FROM conversations c WHERE c.workspace_id=$1 AND c.id=$2
		RETURNING id::text`, workspaceID, conversationID, actor.AgentID, actor.TokenID, kind, body, cc, actor.RequestID, actor.AIDraftID, actor.NoticeKind).Scan(&messageID)
	if err != nil {
		return domain.Message{}, fmt.Errorf("create message: %w", err)
	}
	if kind == "outgoing" {
		if err := recordAIDraftSend(ctx, tx, workspaceID, conversationID, actor, messageID, draft, body); err != nil {
			return domain.Message{}, err
		}
		if err := queueMissingInfoGaps(ctx, tx, workspaceID, conversationID, actor); err != nil {
			return domain.Message{}, err
		}
		if actor.NoticeKind == "" && actor.Via == nil {
			if err := s.recordKBArticleUses(ctx, tx, workspaceID, conversationID, messageID, body, actor.AIDraftID); err != nil {
				return domain.Message{}, err
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE conversations SET updated_at=now() WHERE workspace_id=$1 AND id=$2`, workspaceID, conversationID); err != nil {
		return domain.Message{}, fmt.Errorf("touch conversation: %w", err)
	}
	if err := s.insertMessageFiles(ctx, tx, workspaceID, messageID, files); err != nil {
		return domain.Message{}, err
	}
	if len(actor.Mentions) > 0 {
		if kind != "note" {
			return domain.Message{}, ErrMentionsOnlyOnNotes
		}
		if err := mention(ctx, tx, workspaceID, messageID, actor.AgentID, actor.Mentions); err != nil {
			return domain.Message{}, err
		}
	}
	if kind == "outgoing" && actor.Via != nil {
		if err := s.enqueueNotice(ctx, tx, workspaceID, conversationID, messageID, *actor.Via); err != nil {
			return domain.Message{}, err
		}
	} else if kind == "outgoing" {
		if err := s.enqueueReply(ctx, tx, workspaceID, conversationID, messageID, cc, actor.NoticeKind != SatisfactionNotice); err != nil {
			return domain.Message{}, err
		}
	}
	// Recorded after the delivery is queued, which decides whether the reply left: one saved with a failed
	// delivery is recorded when its retry queues it (retryDelivery). Taking the milestone's unique key before
	// enqueueReply would make two concurrent first replies wait on that key instead of the outbound cap lock
	// that checkTrialCap takes, and the cap test would no longer see them wait together.
	if kind == "outgoing" {
		if err := milestones.RecordReply(ctx, tx, workspaceID, messageID); err != nil {
			return domain.Message{}, err
		}
	}
	return getMessage(ctx, tx, workspaceID, messageID)
}

func (s *Store) insertMessageFiles(ctx context.Context, tx pgx.Tx, workspaceID, messageID string, files []NewAttachment) error {
	if len(files) == 0 {
		return nil
	}
	var total int64
	for _, file := range files {
		total += file.Object.Size
	}
	if err := s.CheckStorage(ctx, tx, workspaceID, total, s.now()); err != nil {
		return err
	}
	keys := make([]string, 0, len(files))
	for _, file := range files {
		keys = append(keys, file.Object.Key)
	}
	if err := VerifyObjects(ctx, tx, s.objects, keys...); err != nil {
		return err
	}
	for _, file := range files {
		file.MessageID = messageID
		if _, err := InsertAttachment(ctx, tx, workspaceID, file); err != nil {
			return err
		}
	}
	return nil
}

// CheckReplySeen refuses early, without a lock, a reply whose sender had seen replies up to seen when
// the conversation has a newer one, so a reply with files stores none of them. CreateReply checks
// again under the lock.
func (s *Store) CheckReplySeen(ctx context.Context, workspaceID, conversationID string, seen int) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		return struct{}{}, checkReplySeen(ctx, tx, workspaceID, conversationID, &seen, false)
	})
	return err
}

// lockReplyNumbers takes the transaction-scoped advisory lock the numbering trigger takes for the
// conversation (migration 20261022140100-reply-numbers: the same key), so no reply is numbered in it
// until this transaction ends.
func lockReplyNumbers(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('reply_number:'||$1::uuid::text||':'||$2::uuid::text,0))`, workspaceID, conversationID); err != nil {
		return fmt.Errorf("lock reply numbers: %w", err)
	}
	return nil
}

// latestReplyNumberSQL is the number of the newest reply of conversation $2 of workspace $1, 0 before the first.
const latestReplyNumberSQL = `SELECT coalesce(max(reply_number),0) FROM messages WHERE workspace_id=$1 AND conversation_id=$2 AND reply_number IS NOT NULL`

// checkReplySeen reads the conversation's latest reply number, after taking the numbering lock when lock
// is set (it is then held until the reply is stored), and returns *domain.ReplyConflictError when seen is
// set and older. A conversation that is not in the workspace is pgx.ErrNoRows.
func checkReplySeen(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string, seen *int, lock bool) error {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conversations WHERE workspace_id=$1 AND id=$2)`, workspaceID, conversationID).Scan(&exists); err != nil {
		return fmt.Errorf("find conversation: %w", err)
	}
	if !exists {
		return fmt.Errorf("find conversation: %w", pgx.ErrNoRows)
	}
	if lock {
		if err := lockReplyNumbers(ctx, tx, workspaceID, conversationID); err != nil {
			return err
		}
	}
	var latest int
	if err := tx.QueryRow(ctx, latestReplyNumberSQL, workspaceID, conversationID).Scan(&latest); err != nil {
		return fmt.Errorf("read latest reply number: %w", err)
	}
	if seen == nil || latest <= *seen {
		return nil
	}
	rows, err := tx.Query(ctx, messageSelect+` WHERE m.workspace_id=$1 AND m.conversation_id=$2 AND m.kind='outgoing' AND m.notice_kind IS NULL AND m.reply_number>$3
		ORDER BY m.created_at,m.id`, workspaceID, conversationID, *seen)
	if err != nil {
		return fmt.Errorf("list newer replies: %w", err)
	}
	defer rows.Close()
	newer := []domain.Message{}
	for rows.Next() {
		message, err := scanMessage(rows)
		if err != nil {
			return fmt.Errorf("scan newer reply: %w", err)
		}
		newer = append(newer, message)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list newer replies: %w", err)
	}
	// Only the channel's own notices came since: nobody of the team replied.
	if len(newer) == 0 {
		return nil
	}
	return &domain.ReplyConflictError{Latest: latest, Newer: newer}
}

// SentUnderKey returns the message a send with key stored in the conversation, or found false. It takes
// the key's lock first, so a send under the key that is still running is waited for and the answer is final.
func (s *Store) SentUnderKey(ctx context.Context, workspaceID, conversationID, key string) (domain.Message, bool, error) {
	var message domain.Message
	found := false
	err := s.db.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "message-key:"+workspaceID+":"+key); err != nil {
			return fmt.Errorf("lock message key: %w", err)
		}
		var messageID string
		err := tx.QueryRow(ctx, `SELECT k.message_id::text FROM message_idempotency_keys k JOIN messages m ON m.workspace_id=k.workspace_id AND m.id=k.message_id
			WHERE k.workspace_id=$1 AND k.key=$2 AND m.conversation_id=$3`, workspaceID, key, conversationID).Scan(&messageID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read message key: %w", err)
		}
		message, err = getMessage(ctx, tx, workspaceID, messageID)
		found = err == nil
		return err
	})
	return message, found, err
}
