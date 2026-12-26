package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/milestones"
	"github.com/colliedesk/colliedesk/server/internal/satisfaction"
	"github.com/jackc/pgx/v5"
)

// Customer ratings after the team resolves (#120, docs/internals/satisfaction.md). Setting an open or
// pending conversation of an email customer to resolved or closed, unless quietly (notify:false), schedules
// one request an hour later; going back to open, pending or spam before then cancels it (a trigger on the
// status history, migration 20261130200000). The worker sends it as a message of the conversation
// (notice_kind satisfaction_survey) by email; the outbox writes the two links into the email, derived from
// a server secret, so the database holds only their hash and the timeline no link.

const (
	// SatisfactionDelay is how long after the resolve the request goes.
	SatisfactionDelay = time.Hour
	// SatisfactionLinkDays is how long its links work and the rating may change.
	SatisfactionLinkDays = 30
	// SatisfactionRepeatDays: a conversation asked within it is not asked again.
	SatisfactionRepeatDays = 7
	// SatisfactionNotice is the notice_kind of the request on the timeline.
	SatisfactionNotice = "satisfaction_survey"
	// MaxSatisfactionComment is the longest comment, in characters.
	MaxSatisfactionComment = 1000
	// The customer's two answers.
	RatingGood = "good"
	RatingBad  = "bad"
	// Why a request was cancelled.
	SatisfactionCancelReopened  = "reopened"
	SatisfactionCancelTurnedOff = "turned_off"
	SatisfactionCancelNotAsked  = "not_asked"
	// Why an enabled workspace sends no request.
	SatisfactionBlockedNoPublicAddress = "no_public_address"
	SatisfactionBlockedNoEmailChannel  = "no_email_channel"
)

const satisfactionSecretName = "satisfaction_survey"

// satisfactionAttempts is how many rounds may fail to send a request before it is given up (not_asked).
const satisfactionAttempts = 5

// WithSurveyLinks returns a store that asks for ratings: links is whether this server has an address a
// customer can open (netguard.LinkableOrigin of APP_ORIGIN). Without it no request is scheduled or sent.
func (s *Store) WithSurveyLinks(links bool) *Store {
	copy := *s
	copy.surveyLinks = links
	return &copy
}

// SatisfactionToken is the link token of a request the outbox writes into its email.
func (s *Store) SatisfactionToken(ctx context.Context, workspaceID, surveyID string) (string, error) {
	secret, err := s.ServerSecret(ctx, satisfactionSecretName)
	if err != nil {
		return "", err
	}
	return feedbackToken(secret, workspaceID, surveyID), nil
}

// satisfactionTokenHash has its own prefix: a feedback link's token never finds a request.
func satisfactionTokenHash(token string) []byte {
	sum := sha256.Sum256([]byte("satisfaction:" + token))
	return sum[:]
}

// surveyCandidate is true for a conversation c of workspace w whose customer may be asked: one the
// customer started (its first public message is theirs, as Results reads it), not imported nor a problem
// report, a team reply that left Colliedesk, a customer with an email address, and no request sent in the
// last SatisfactionRepeatDays ($R) nor one waiting (other than $S, the request being sent).
func surveyCandidate(repeat, self string) string {
	return `w.satisfaction_survey AND c.channel NOT IN ('imported','problem_report')
	AND COALESCE(k.email,'')<>''
	AND (SELECT m.kind FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND m.kind<>'note'
		ORDER BY m.created_at,m.id LIMIT 1)='incoming'
	AND EXISTS(SELECT 1 FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND ` + milestones.TeamReplySQL + `)
	AND NOT EXISTS(SELECT 1 FROM satisfaction_surveys v WHERE v.workspace_id=c.workspace_id AND v.conversation_id=c.id
		AND v.id IS DISTINCT FROM ` + self + `::uuid AND (v.state='scheduled' OR (v.state='sent' AND v.sent_at>` + repeat + ` AND ` + SurveyLeftSQL + `)))`
}

// SurveyLeftSQL is true for a sent request v whose email left (or waits to): an outbox row of its message
// that has not failed, as a team reply counts (milestones queuedAt). One whose email failed was never
// asked: it does not count in Reports nor hold off the next request; a retry that queues it counts it.
const SurveyLeftSQL = `EXISTS(SELECT 1 FROM channel_outbox o WHERE o.workspace_id=v.workspace_id AND o.message_id=v.message_id AND o.status<>'failed')`

// surveyCandidates are the conversations among ids, open or pending now, whose customer resolving them would
// ask, before the reply route is read. Nothing on a server with no public address.
func (s *Store) surveyCandidates(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string) (map[string]bool, error) {
	found := map[string]bool{}
	if !s.surveyLinks || len(ids) == 0 {
		return found, nil
	}
	rows, err := tx.Query(ctx, `SELECT c.id::text FROM conversations c JOIN workspaces w ON w.id=c.workspace_id
		JOIN contacts k ON k.workspace_id=c.workspace_id AND k.id=c.contact_id
		WHERE c.workspace_id=$1 AND c.id::text=ANY($2) AND c.status IN ('open','pending') AND `+surveyCandidate("$3", "NULL"),
		workspaceID, ids, s.now().AddDate(0, 0, -SatisfactionRepeatDays))
	if err != nil {
		return nil, fmt.Errorf("find who a resolve would ask for a rating: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		found[id] = true
	}
	return found, rows.Err()
}

// surveyRoute is the email channel the conversation's replies leave through, live and on; nil when they
// leave through another channel or none.
func (s *Store) surveyRoute(ctx context.Context, tx pgx.Tx, workspaceID, conversationID string) (*channels.Channel, error) {
	route, err := s.replyRoute(ctx, tx, workspaceID, conversationID)
	if err != nil {
		return nil, err
	}
	return emailRoute(route.Channel), nil
}

func emailRoute(channel *channels.Channel) *channels.Channel {
	if channel == nil || string(channel.Type) != domain.ChannelEmail || !channel.Live() || !channel.Enabled {
		return nil
	}
	return channel
}

// surveyAsked is who setting the conversations to status would ask for a rating, each with the email
// channel it goes through, in the order of ids. The one rule the preview, the gate on tokens and the
// scheduling read.
type surveyAsked struct {
	ConversationID string
	Channel        channels.Channel
}

func (s *Store) surveysAsked(ctx context.Context, tx pgx.Tx, workspaceID string, ids []string, status string) ([]surveyAsked, error) {
	if status != "resolved" && status != "closed" {
		return nil, nil
	}
	candidates, err := s.surveyCandidates(ctx, tx, workspaceID, ids)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}
	routes, err := s.emailRoutes(ctx, tx, workspaceID, candidates)
	if err != nil {
		return nil, err
	}
	var asked []surveyAsked
	for _, id := range ids {
		if channel := routes[id]; channel != nil && candidates[id] {
			asked = append(asked, surveyAsked{ConversationID: id, Channel: *channel})
			candidates[id] = false
		}
	}
	return asked, nil
}

// emailRoutes is surveyRoute for many conversations in a fixed number of queries, whatever their number (a
// bulk resolve of 50 costs what one does): the conversations, the workspace's channels, its mailboxes.
func (s *Store) emailRoutes(ctx context.Context, tx pgx.Tx, workspaceID string, ids map[string]bool) (map[string]*channels.Channel, error) {
	if s.channels == nil {
		return nil, channels.ErrNoRegistry
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	type conversation struct {
		ID, Origin string
		Own, Pin   *string
		Mailboxes  []string
	}
	rows, err := tx.Query(ctx, `SELECT id::text,channel,channel_id::text,reply_channel_id::text,
			COALESCE(ARRAY(SELECT jsonb_array_elements_text(CASE WHEN jsonb_typeof(origin->'mailboxes')='array' THEN origin->'mailboxes' END)),'{}')
		FROM conversations WHERE workspace_id=$1 AND id::text=ANY($2)`, workspaceID, list)
	if err != nil {
		return nil, fmt.Errorf("load conversation channels: %w", err)
	}
	conversations, err := pgx.CollectRows(rows, pgx.RowToStructByPos[conversation])
	if err != nil {
		return nil, fmt.Errorf("load conversation channels: %w", err)
	}
	rows, err = tx.Query(ctx, `SELECT `+channelRowColumns+` FROM channels WHERE workspace_id=$1`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("load channels: %w", err)
	}
	byID := map[string]*channels.Channel{}
	defaults := map[channels.Type]*channels.Channel{}
	for rows.Next() {
		channel, err := s.scanChannelRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		byID[channel.ID] = &channel
		if channel.IsDefault {
			defaults[channel.Type] = &channel
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var mailboxes map[string]*channels.Channel
	routes := make(map[string]*channels.Channel, len(conversations))
	for _, item := range conversations {
		choice := replyChoice{origin: channels.Type(item.Origin), mailboxes: item.Mailboxes}
		if item.Own != nil {
			choice.own = byID[*item.Own]
		}
		if item.Pin != nil {
			choice.pin = byID[*item.Pin]
		}
		route, err := routeReply(s.channels, choice, channelFinder{
			defaultOf: func(kind channels.Type) (*channels.Channel, error) { return defaults[kind], nil },
			mailbox: func(addresses []string) (*channels.Channel, error) {
				if mailboxes == nil {
					keys, err := mailboxKeys(ctx, tx, workspaceID)
					if err != nil {
						return nil, err
					}
					mailboxes = map[string]*channels.Channel{}
					for key, id := range keys {
						if channel := byID[id]; channel != nil && channel.Live() {
							mailboxes[key] = channel
						}
					}
				}
				for _, address := range addresses {
					if channel := mailboxes[email.MailboxKey(address)]; channel != nil {
						return channel, nil
					}
				}
				return nil, nil
			},
		})
		if err != nil {
			return nil, err
		}
		routes[item.ID] = emailRoute(route.Channel)
	}
	return routes, nil
}

// surveyPreview is what a status change would ask the customers it asks for a rating, for the person who
// approves it: the email channel, the request as one of them reads it and how many it asks.
func (s *Store) surveyPreview(ctx context.Context, tx pgx.Tx, workspaceID string, asked []surveyAsked) (*domain.StatusNoticePreview, error) {
	if len(asked) == 0 {
		return nil, nil
	}
	var subject, ref, locale string
	if err := tx.QueryRow(ctx, `SELECT c.subject,COALESCE(c.display_ref,''),`+primaryLocale+` FROM conversations c WHERE c.workspace_id=$1 AND c.id=$2`,
		workspaceID, asked[0].ConversationID).Scan(&subject, &ref, &locale); err != nil {
		return nil, fmt.Errorf("read the rating request: %w", err)
	}
	return &domain.StatusNoticePreview{ChannelID: asked[0].Channel.ID, ChannelName: asked[0].Channel.Name + " rating request", ExampleRef: ref,
		Text: SatisfactionRequestText(locale, subject), Told: len(asked)}, nil
}

// primaryLocale is the language of the primary help center of the conversation c's workspace, else en.
const primaryLocale = `COALESCE((SELECT h.locale FROM help_centers h WHERE h.workspace_id=c.workspace_id AND h.primary_help_center),'en')`

// SatisfactionRequestText is the request as the timeline keeps it: no link (SatisfactionEmailText adds them).
func SatisfactionRequestText(locale, subject string) string {
	words := satisfaction.TextFor(locale)
	return fmt.Sprintf(words.Resolved, subjectCut(subject)) + "\n\n" + words.StillNeed
}

// SatisfactionEmailText is the email of a request, with its two links to page (origin + "/r/" + token).
func SatisfactionEmailText(locale, subject, page string) string {
	words := satisfaction.TextFor(locale)
	return fmt.Sprintf(words.Resolved, subjectCut(subject)) + "\n\n" + words.GoodLink + "\n" + page + "?v=good\n" + words.BadLink + "\n" +
		page + "?v=bad\n\n" + words.OneClick + "\n" + words.StillNeed
}

// subjectCut cuts a long subject at 80 characters with "…".
func subjectCut(subject string) string {
	if utf8.RuneCountInString(subject) <= 80 {
		return subject
	}
	return string([]rune(subject)[:80]) + "…"
}

// scheduleSurveys asks, an hour from now, the customers of asked whose conversation the change just set
// resolved or closed, counted for its assignee and tied to that status change.
func (s *Store) scheduleSurveys(ctx context.Context, tx pgx.Tx, workspaceID string, asked []surveyAsked) error {
	if len(asked) == 0 {
		return nil
	}
	ids := make([]string, len(asked))
	for i, item := range asked {
		ids[i] = item.ConversationID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO satisfaction_surveys(workspace_id,conversation_id,status_change_id,agent_id,due_at)
		SELECT c.workspace_id,c.id,h.id,c.assignee_id,$3 FROM conversations c
		JOIN LATERAL (SELECT h.id FROM conversation_status_changes h WHERE h.workspace_id=c.workspace_id AND h.conversation_id=c.id
			ORDER BY h.changed_at DESC,h.id DESC LIMIT 1) h ON true
		WHERE c.workspace_id=$1 AND c.id::text=ANY($2) AND c.status IN ('resolved','closed')`,
		workspaceID, ids, s.now().Add(SatisfactionDelay)); err != nil {
		return fmt.Errorf("schedule the rating requests: %w", err)
	}
	return nil
}

// SendDueSatisfactionSurveys sends the requests whose hour is over, each in a transaction of its own that
// takes it: two servers send it once. A conversation that no longer qualifies (asked in the meantime, its
// customer's address gone, its replies on another channel) cancels its request. It returns how many it
// sent and cancelled.
func (s *Store) SendDueSatisfactionSurveys(ctx context.Context, now time.Time, limit int) (int, error) {
	type due struct{ WorkspaceID, SurveyID string }
	var list []due
	err := s.db.Privileged(ctx, database.PrivilegeSatisfactionClaim, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT workspace_id::text,id::text FROM satisfaction_surveys WHERE state='scheduled' AND due_at<=$1
			ORDER BY due_at,id LIMIT $2`, now, limit)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[due])
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("list rating requests to send: %w", err)
	}
	done := 0
	var failed error
	for _, item := range list {
		took, err := scoped(ctx, s, item.WorkspaceID, func(tx pgx.Tx) (bool, error) {
			return s.sendSurvey(ctx, tx, item.WorkspaceID, item.SurveyID, now)
		})
		if err != nil {
			// One that fails waits longer each round and is given up after 5, so it never holds up the others.
			failed = errors.Join(failed, fmt.Errorf("send a rating request: %w", err))
			if _, retryErr := scoped(ctx, s, item.WorkspaceID, func(tx pgx.Tx) (bool, error) {
				_, err := tx.Exec(ctx, `UPDATE satisfaction_surveys SET attempts=attempts+1,
						due_at=$3::timestamptz+make_interval(mins=>5*power(2,attempts)::int),
						state=CASE WHEN attempts+1>=$4 THEN 'cancelled' ELSE state END,
						cancel_reason=CASE WHEN attempts+1>=$4 THEN 'not_asked' END,
						cancelled_at=CASE WHEN attempts+1>=$4 THEN $3::timestamptz END
					WHERE workspace_id=$1 AND id=$2 AND state='scheduled'`, item.WorkspaceID, item.SurveyID, now, satisfactionAttempts)
				return err == nil, err
			}); retryErr != nil {
				failed = errors.Join(failed, fmt.Errorf("put a rating request off: %w", retryErr))
			}
			continue
		}
		if took {
			done++
		}
	}
	return done, failed
}

func (s *Store) sendSurvey(ctx context.Context, tx pgx.Tx, workspaceID, surveyID string, now time.Time) (bool, error) {
	var conversationID, status string
	err := tx.QueryRow(ctx, `SELECT v.conversation_id::text,c.status FROM satisfaction_surveys v
		JOIN conversations c ON c.workspace_id=v.workspace_id AND c.id=v.conversation_id
		WHERE v.workspace_id=$1 AND v.id=$2 AND v.state='scheduled' FOR UPDATE OF v,c`, workspaceID, surveyID).Scan(&conversationID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	cancel := func(reason string) (bool, error) {
		_, err := tx.Exec(ctx, `UPDATE satisfaction_surveys SET state='cancelled',cancel_reason=$3,cancelled_at=$4 WHERE workspace_id=$1 AND id=$2`, workspaceID, surveyID, reason, now)
		return err == nil, err
	}
	// A conversation reopened since cancelled its request (the trigger); one still resolved, or closed
	// since, is asked.
	if status != "resolved" && status != "closed" {
		return cancel(SatisfactionCancelReopened)
	}
	if !s.surveyLinks {
		return cancel(SatisfactionCancelNotAsked)
	}
	var subject, locale string
	err = tx.QueryRow(ctx, `SELECT c.subject,`+primaryLocale+` FROM conversations c JOIN workspaces w ON w.id=c.workspace_id
		JOIN contacts k ON k.workspace_id=c.workspace_id AND k.id=c.contact_id
		WHERE c.workspace_id=$1 AND c.id=$2 AND `+surveyCandidate("$3", "$4"),
		workspaceID, conversationID, now.AddDate(0, 0, -SatisfactionRepeatDays), surveyID).Scan(&subject, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return cancel(SatisfactionCancelNotAsked)
	}
	if err != nil {
		return false, fmt.Errorf("check the rating request: %w", err)
	}
	channel, err := s.surveyRoute(ctx, tx, workspaceID, conversationID)
	if err != nil {
		return false, err
	}
	if channel == nil {
		return cancel(SatisfactionCancelNotAsked)
	}
	message, err := s.createMessage(ctx, tx, workspaceID, conversationID, Actor{NoticeKind: SatisfactionNotice}, "outgoing",
		SatisfactionRequestText(locale, subject), nil, nil)
	if errors.Is(err, domain.ErrSyncedFromFreshdesk) {
		// Freshdesk is where the customer is answered until the team switches: it asks for ratings there.
		return cancel(SatisfactionCancelNotAsked)
	}
	if err != nil {
		return false, err
	}
	secret, err := s.ServerSecret(ctx, satisfactionSecretName)
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE satisfaction_surveys SET state='sent',message_id=$3,sent_at=$4,expires_at=$5,token_hash=$6
		WHERE workspace_id=$1 AND id=$2`, workspaceID, surveyID, message.ID, now, now.AddDate(0, 0, SatisfactionLinkDays),
		satisfactionTokenHash(feedbackToken(secret, workspaceID, surveyID))); err != nil {
		return false, fmt.Errorf("mark the rating request sent: %w", err)
	}
	return true, nil
}

// SurveyOfMessage is the request a message of the outbox carries; "" for any other message.
func SurveyOfMessage(ctx context.Context, tx pgx.Tx, workspaceID, messageID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM satisfaction_surveys WHERE workspace_id=$1 AND message_id=$2`, workspaceID, messageID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// ErrSatisfactionLinkGone means the link no longer works: unknown, expired, or made with a replaced secret.
// The page says the same for all of them and names no workspace.
var ErrSatisfactionLinkGone = errors.New("this rating link no longer works")

// ErrSatisfactionTeamMember means a team member of the workspace, signed in, pressed the button: their
// rating is not recorded (ratings come from customers).
var ErrSatisfactionTeamMember = errors.New("ratings come from customers")

// SatisfactionPage is what the customer's page shows: the team, the subject, the primary help center's
// language, and the rating and comment so far.
type SatisfactionPage struct {
	WorkspaceID, ConversationID, WorkspaceName, Subject, Locale string
	Rating, Comment                                             string
}

// satisfactionLink finds the workspace and request of a link (the one read that crosses workspaces: only
// the ids leave it), then checks the token against the server's secret now.
func (s *Store) satisfactionLink(ctx context.Context, token string) (workspaceID, surveyID string, err error) {
	if token == "" || len(token) > 64 {
		return "", "", ErrSatisfactionLinkGone
	}
	err = s.db.Privileged(ctx, database.PrivilegeSatisfactionLink, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT workspace_id::text,id::text FROM satisfaction_surveys WHERE token_hash=$1`, satisfactionTokenHash(token)).
			Scan(&workspaceID, &surveyID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrSatisfactionLinkGone
	}
	if err != nil {
		return "", "", fmt.Errorf("find the rating link: %w", err)
	}
	secret, err := s.ServerSecret(ctx, satisfactionSecretName)
	if err != nil {
		return "", "", err
	}
	if !hmac.Equal([]byte(feedbackToken(secret, workspaceID, surveyID)), []byte(token)) {
		return "", "", ErrSatisfactionLinkGone
	}
	return workspaceID, surveyID, nil
}

// SatisfactionLinkWorkspace is the workspace whose request a rating link opens, or ErrSatisfactionLinkGone.
func (s *Store) SatisfactionLinkWorkspace(ctx context.Context, token string) (string, error) {
	workspaceID, _, err := s.satisfactionLink(ctx, token)
	return workspaceID, err
}

func readSatisfactionPage(ctx context.Context, tx pgx.Tx, workspaceID, surveyID string, now time.Time) (SatisfactionPage, error) {
	page := SatisfactionPage{WorkspaceID: workspaceID}
	var expires time.Time
	err := tx.QueryRow(ctx, `SELECT c.id::text,w.name,c.subject,`+primaryLocale+`,v.expires_at,COALESCE(v.rating,''),COALESCE(v.comment,'')
		FROM satisfaction_surveys v JOIN conversations c ON c.workspace_id=v.workspace_id AND c.id=v.conversation_id
		JOIN workspaces w ON w.id=v.workspace_id
		WHERE v.workspace_id=$1 AND v.id=$2 AND v.state='sent' FOR UPDATE OF v`, workspaceID, surveyID).
		Scan(&page.ConversationID, &page.WorkspaceName, &page.Subject, &page.Locale, &expires, &page.Rating, &page.Comment)
	if errors.Is(err, pgx.ErrNoRows) {
		return SatisfactionPage{}, ErrSatisfactionLinkGone
	}
	if err != nil {
		return SatisfactionPage{}, fmt.Errorf("read the rating request: %w", err)
	}
	if !now.Before(expires) {
		return SatisfactionPage{}, ErrSatisfactionLinkGone
	}
	return page, nil
}

// SatisfactionPageOf reads the page of a link. Opening it records nothing (a link checker opens links too).
func (s *Store) SatisfactionPageOf(ctx context.Context, token string, now time.Time) (SatisfactionPage, error) {
	workspaceID, surveyID, err := s.satisfactionLink(ctx, token)
	if err != nil {
		return SatisfactionPage{}, err
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (SatisfactionPage, error) {
		return readSatisfactionPage(ctx, tx, workspaceID, surveyID, now)
	})
}

// RatingInput is what the customer pressed: the rating, and the comment when they sent the form with one
// (nil keeps the one they wrote before; empty removes it). SignedInTo is the workspace of a Colliedesk
// session the browser carries, "" without one: a team member of the request's workspace records nothing.
type RatingInput struct {
	Rating     string
	Comment    *string
	SignedInTo string
}

// RecordSatisfaction records the customer's rating and returns the page as it stands. The rating may change
// until the link expires; Reports count the last one.
func (s *Store) RecordSatisfaction(ctx context.Context, token string, in RatingInput, now time.Time) (SatisfactionPage, error) {
	if in.Rating != RatingGood && in.Rating != RatingBad {
		return SatisfactionPage{}, fmt.Errorf("record the rating: rating %q", in.Rating)
	}
	if in.Comment != nil {
		// A browser sends a line break of a text area as CRLF and counts it as one character (maxlength).
		comment := strings.TrimSpace(SatisfactionCommentText(*in.Comment))
		if utf8.RuneCountInString(comment) > MaxSatisfactionComment {
			return SatisfactionPage{}, ErrSatisfactionCommentTooLong
		}
		in.Comment = &comment
	}
	workspaceID, surveyID, err := s.satisfactionLink(ctx, token)
	if err != nil {
		return SatisfactionPage{}, err
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (SatisfactionPage, error) {
		page, err := readSatisfactionPage(ctx, tx, workspaceID, surveyID, now)
		if err != nil {
			return page, err
		}
		if in.SignedInTo == workspaceID {
			return page, ErrSatisfactionTeamMember
		}
		var comment any = page.Comment
		if in.Comment != nil {
			comment = *in.Comment
		}
		if comment == "" {
			comment = nil
		}
		if _, err := tx.Exec(ctx, `UPDATE satisfaction_surveys SET rating=$3,comment=$4,rated_at=$5,
				changed=changed OR (rating IS NOT NULL AND rating<>$3)
			WHERE workspace_id=$1 AND id=$2`, workspaceID, surveyID, in.Rating, comment, now); err != nil {
			return page, fmt.Errorf("record the rating: %w", err)
		}
		page.Rating, page.Comment = in.Rating, ""
		if text, ok := comment.(string); ok {
			page.Comment = text
		}
		return page, nil
	})
}

// SatisfactionCommentText is a comment as it is kept and counted: each line break one "\n".
// A NUL or bytes that are not UTF-8 (which the database refuses) are dropped or replaced.
func SatisfactionCommentText(text string) string {
	text = strings.ReplaceAll(strings.ToValidUTF8(text, "\uFFFD"), "\x00", "")
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

// ErrSatisfactionCommentTooLong means the comment has more than MaxSatisfactionComment characters.
var ErrSatisfactionCommentTooLong = errors.New("a comment is at most 1000 characters")

// SatisfactionSettingsOf is whether the workspace asks for ratings and whether a request can go out now.
func (s *Store) SatisfactionSettingsOf(ctx context.Context, workspaceID string) (domain.SatisfactionSettings, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.SatisfactionSettings, error) {
		return s.satisfactionSettings(ctx, tx, workspaceID)
	})
}

func (s *Store) satisfactionSettings(ctx context.Context, tx pgx.Tx, workspaceID string) (domain.SatisfactionSettings, error) {
	settings := domain.SatisfactionSettings{DelayMinutes: int(SatisfactionDelay / time.Minute), LinkDays: SatisfactionLinkDays, RepeatDays: SatisfactionRepeatDays}
	var email bool
	if err := tx.QueryRow(ctx, `SELECT w.satisfaction_survey,EXISTS(SELECT 1 FROM channels ch WHERE ch.workspace_id=w.id AND ch.type='email'
			AND ch.enabled AND ch.deleted_at IS NULL) FROM workspaces w WHERE w.id=$1`, workspaceID).Scan(&settings.Enabled, &email); err != nil {
		return settings, fmt.Errorf("read the rating settings: %w", err)
	}
	var reason string
	switch {
	case !settings.Enabled:
	case !s.surveyLinks:
		reason = SatisfactionBlockedNoPublicAddress
	case !email:
		reason = SatisfactionBlockedNoEmailChannel
	default:
		settings.Sends = true
	}
	if reason != "" {
		settings.BlockedReason = &reason
	}
	return settings, nil
}

// SetSatisfaction turns ratings on or off. Off cancels the requests still waiting; links already sent keep
// working until they expire. Safe to repeat.
func (s *Store) SetSatisfaction(ctx context.Context, workspaceID string, enabled bool) (domain.SatisfactionSettings, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.SatisfactionSettings, error) {
		if _, err := tx.Exec(ctx, `UPDATE workspaces SET satisfaction_survey=$2 WHERE id=$1`, workspaceID, enabled); err != nil {
			return domain.SatisfactionSettings{}, fmt.Errorf("turn ratings on or off: %w", err)
		}
		cancelled := 0
		if !enabled {
			tag, err := tx.Exec(ctx, `UPDATE satisfaction_surveys SET state='cancelled',cancel_reason='turned_off',cancelled_at=$2
				WHERE workspace_id=$1 AND state='scheduled'`, workspaceID, s.now())
			if err != nil {
				return domain.SatisfactionSettings{}, fmt.Errorf("cancel the waiting rating requests: %w", err)
			}
			cancelled = int(tag.RowsAffected())
		}
		settings, err := s.satisfactionSettings(ctx, tx, workspaceID)
		settings.Cancelled = &cancelled
		return settings, err
	})
}

// satisfactionColumns reads a request v with its agent a as a domain.Satisfaction (scanSatisfaction).
const satisfactionColumns = `v.id::text,CASE WHEN v.rating IS NOT NULL THEN 'rated' ELSE v.state END,v.rating,v.comment,v.changed,v.created_at,v.due_at,v.sent_at,
	v.rated_at,v.expires_at,v.cancel_reason,v.cancelled_at,v.agent_id::text,COALESCE(NULLIF(a.display_name,''),a.email,''),v.message_id::text`

func scanSatisfaction(row pgx.Row, prefix ...any) (domain.Satisfaction, error) {
	var item domain.Satisfaction
	var agentID *string
	var agentName string
	if err := row.Scan(append(prefix, &item.ID, &item.State, &item.Rating, &item.Comment, &item.Changed, &item.CreatedAt, &item.DueAt, &item.SentAt, &item.RatedAt,
		&item.ExpiresAt, &item.CancelReason, &item.CancelledAt, &agentID, &agentName, &item.MessageID)...); err != nil {
		return item, err
	}
	item.DueAt, item.CreatedAt, item.CancelledAt = domain.UTC(item.DueAt), domain.UTC(item.CreatedAt), domain.UTCOptional(item.CancelledAt)
	item.SentAt, item.RatedAt, item.ExpiresAt = domain.UTCOptional(item.SentAt), domain.UTCOptional(item.RatedAt), domain.UTCOptional(item.ExpiresAt)
	if agentID != nil {
		item.Agent = &domain.SatisfactionAgent{ID: *agentID, Name: agentName}
	}
	return item, nil
}

// attachSatisfaction gives each conversation its newest rating request, in one query.
func attachSatisfaction(ctx context.Context, tx pgx.Tx, workspaceID string, items []domain.Conversation) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, len(items))
	at := make(map[string]int, len(items))
	for index, item := range items {
		ids[index], at[item.ID] = item.ID, index
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (v.conversation_id) v.conversation_id::text,`+satisfactionColumns+`
		FROM satisfaction_surveys v LEFT JOIN agents a ON a.workspace_id=v.workspace_id AND a.id=v.agent_id
		WHERE v.workspace_id=$1 AND v.conversation_id=ANY($2::uuid[]) ORDER BY v.conversation_id,v.created_at DESC,v.id DESC`, workspaceID, ids)
	if err != nil {
		return fmt.Errorf("read rating requests: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		item, err := scanSatisfaction(rows, &id)
		if err != nil {
			return fmt.Errorf("read rating requests: %w", err)
		}
		items[at[id]].Satisfaction = &item
	}
	return rows.Err()
}

// attachMessageSatisfaction gives each rating request on the timeline its request and the customer's answer.
func attachMessageSatisfaction(ctx context.Context, q rowsQuerier, workspaceID string, messages []domain.Message) error {
	ids := make([]string, 0)
	at := map[string]int{}
	for index, message := range messages {
		if message.NoticeKind != nil && *message.NoticeKind == SatisfactionNotice {
			ids = append(ids, message.ID)
			at[message.ID] = index
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT v.message_id::text,`+satisfactionColumns+`
		FROM satisfaction_surveys v LEFT JOIN agents a ON a.workspace_id=v.workspace_id AND a.id=v.agent_id
		WHERE v.workspace_id=$1 AND v.message_id=ANY($2::uuid[])`, workspaceID, ids)
	if err != nil {
		return fmt.Errorf("read rating requests: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		item, err := scanSatisfaction(rows, &id)
		if err != nil {
			return fmt.Errorf("read rating requests: %w", err)
		}
		messages[at[id]].Satisfaction = &item
	}
	return rows.Err()
}
