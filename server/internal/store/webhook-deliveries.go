package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

const (
	// webhookUntriedFor is how long a delivery nothing ever tried stays worth sending: a server that was
	// down for longer, or restored from a backup, does not announce old news.
	webhookUntriedFor = 72 * time.Hour
	// A webhook nothing succeeded on for this long, over at least this many tries, turns itself off.
	webhookFailingFor      = 72 * time.Hour
	webhookFailingAttempts = 10
	// webhookLogKept is how long a delivery stays in the log.
	webhookLogKept = 30 * 24 * time.Hour
	// webhookAttemptsKept is how many tries of one delivery its log holds.
	webhookAttemptsKept = 20
	// webhookPerWorkspace is how many deliveries of one workspace are held at once; a webhook holds one.
	webhookPerWorkspace = 2
	// A try this long or longer makes its webhook slow for an hour, and slow webhooks together hold at
	// most 4 deliveries at once (half of what a server process sends), so receivers that hang cannot
	// keep every slot from the others. An hour, so one quick answer between hangs does not clear it.
	webhookSlowTry   = 2 * time.Second
	webhookSlowFor   = time.Hour
	webhookSlowSlots = 4
	// And one of a workspace's two, so that its hanging receivers do not delay its healthy ones.
	webhookSlowPerWorkspace = 1
	webhookLogPage          = 30
)

// WebhookClaim is one delivery a worker holds until the lease ends.
type WebhookClaim struct {
	DeliveryID, WorkspaceID, WebhookID, ClaimToken string
	// Attempts counts this try.
	Attempts int
	Type     string
}

// ClaimDueWebhooks leases up to limit due deliveries: at most one of a webhook and two of a workspace
// held at a time, over every server process. Webhooks take turns, the one served longest ago first; the
// slow ones hold at most one of their workspace's two and webhookSlowSlots of them all. A lease that ends without a result makes the row due again:
// delivery is at least once, and the event id lets the receiver drop it.
func (s *Store) ClaimDueWebhooks(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]WebhookClaim, error) {
	var claimed []WebhookClaim
	err := s.db.Privileged(ctx, database.PrivilegeWebhookClaim, func(tx pgx.Tx) error {
		// One claim at a time, so two servers cannot each take a delivery of the same webhook.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('webhook-claim',0))`); err != nil {
			return fmt.Errorf("lock webhook claims: %w", err)
		}
		// The webhooks are updated before their deliveries, the order every other writer locks them in.
		rows, err := tx.Query(ctx, `WITH held AS MATERIALIZED (
				SELECT q.workspace_id,q.webhook_id,coalesce(w.slow_at>$5,false) AS slow
				FROM webhook_deliveries q JOIN webhooks w ON w.id=q.webhook_id WHERE q.status='queued' AND q.locked_until>$1
			), load AS (
				SELECT workspace_id,count(*) AS n,count(*) FILTER (WHERE slow) AS slow FROM held GROUP BY workspace_id
			), waiting AS (
				SELECT d.id,d.next_attempt_at,w.id AS webhook_id,w.workspace_id,w.last_claimed_at,coalesce(w.slow_at>$5,false) AS slow
				FROM webhooks w
				CROSS JOIN LATERAL (SELECT id,next_attempt_at FROM webhook_deliveries q WHERE q.webhook_id=w.id AND q.status='queued' AND q.next_attempt_at<=$1
					ORDER BY q.next_attempt_at,q.id LIMIT 1) d
				WHERE w.enabled AND NOT EXISTS (SELECT 1 FROM held WHERE held.webhook_id=w.id)
			), alike AS (
				SELECT waiting.*,row_number() OVER (PARTITION BY workspace_id,slow ORDER BY last_claimed_at NULLS FIRST,next_attempt_at,id) AS nth
				FROM waiting
			), placed AS (
				-- A slow one over its workspace's share takes no place from the others.
				SELECT a.*,row_number() OVER (PARTITION BY a.workspace_id ORDER BY a.last_claimed_at NULLS FIRST,a.next_attempt_at,a.id)+coalesce(load.n,0) AS place
				FROM alike a LEFT JOIN load ON load.workspace_id=a.workspace_id
				WHERE NOT a.slow OR a.nth+coalesce(load.slow,0)<=$7
			), ranked AS (
				SELECT id,webhook_id,slow,last_claimed_at,next_attempt_at,
					row_number() OVER (PARTITION BY slow ORDER BY last_claimed_at NULLS FIRST,next_attempt_at,id)
						+(SELECT count(*) FROM held WHERE held.slow) AS lane
				FROM placed WHERE place<=$3
			), due AS (
				SELECT id,webhook_id FROM ranked WHERE NOT slow OR lane<=$6 ORDER BY last_claimed_at NULLS FIRST,next_attempt_at,id LIMIT $2
			), turn AS (
				UPDATE webhooks w SET last_claimed_at=$1 FROM due WHERE w.id=due.webhook_id RETURNING due.id AS delivery_id
			)
			UPDATE webhook_deliveries d SET locked_until=$4,claim_token=gen_random_uuid(),attempts=d.attempts+1 FROM turn
			WHERE d.id=turn.delivery_id AND d.status='queued'
			RETURNING d.id::text,d.workspace_id::text,d.webhook_id::text,d.claim_token::text,d.attempts,d.type`,
			now, limit, webhookPerWorkspace, now.Add(lease), now.Add(-webhookSlowFor), webhookSlowSlots, webhookSlowPerWorkspace)
		if err != nil {
			return fmt.Errorf("claim webhook deliveries: %w", err)
		}
		claimed, err = pgx.CollectRows(rows, pgx.RowToStructByPos[WebhookClaim])
		return err
	})
	return claimed, err
}

// ExpireWebhookDeliveries keeps as not sent the deliveries nothing tried for 3 days since they were due.
func (s *Store) ExpireWebhookDeliveries(ctx context.Context, now time.Time) (int64, error) {
	var expired int64
	err := s.db.Privileged(ctx, database.PrivilegeWebhookClaim, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE webhook_deliveries SET status='not_sent',reason='expired'
			WHERE status='queued' AND attempts=0 AND next_attempt_at<$1`, now.Add(-webhookUntriedFor))
		expired = tag.RowsAffected()
		return err
	})
	return expired, err
}

// PruneWebhookDeliveries forgets the deliveries older than 30 days.
func (s *Store) PruneWebhookDeliveries(ctx context.Context) (int64, error) {
	var pruned int64
	err := s.db.Privileged(ctx, database.PrivilegeWebhookPrune, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM webhook_deliveries WHERE created_at<$1`, s.now().Add(-webhookLogKept))
		pruned = tag.RowsAffected()
		return err
	})
	return pruned, err
}

// WebhookSend is what one try sends.
type WebhookSend struct {
	URL, EventID, Type string
	// Secrets sign the body: the current one, and those it replaced while they still count.
	Secrets []string
	Body    []byte
}

// LoadWebhookSend reads what a claimed delivery sends. The body is built and committed here before the
// first try, so every try sends the same bytes. It returns nil when there is nothing to send any more:
// the claim is stale, the webhook is off, or the workspace is locked, which the row then says.
// deskURL is the address of the workspace's desk, for the conversation's link.
func (s *Store) LoadWebhookSend(ctx context.Context, claim WebhookClaim, deskURL func(slug string) string) (*WebhookSend, error) {
	return scoped(ctx, s, claim.WorkspaceID, func(tx pgx.Tx) (*WebhookSend, error) {
		var send WebhookSend
		var enabled, includeMessage bool
		var sealed []byte
		var keyID string
		var body, conversationID, messageID *string
		var old []oldWebhookSecret
		var changes []byte
		var occurred time.Time
		var workspace domain.WebhookWorkspace
		err := tx.QueryRow(ctx, `SELECT w.enabled,w.url,w.include_message,w.sealed_secret,w.sealed_key_id,w.old_secrets,
				d.event_id::text,d.type,d.conversation_id::text,d.message_id::text,d.changes,d.occurred_at,d.body,o.id::text,o.slug,o.name
			FROM webhook_deliveries d JOIN webhooks w ON w.workspace_id=d.workspace_id AND w.id=d.webhook_id JOIN workspaces o ON o.id=d.workspace_id
			WHERE d.workspace_id=$1 AND d.id=$2 AND d.claim_token=$3 AND d.status='queued' FOR UPDATE OF d`,
			claim.WorkspaceID, claim.DeliveryID, claim.ClaimToken).
			Scan(&enabled, &send.URL, &includeMessage, &sealed, &keyID, &old,
				&send.EventID, &send.Type, &conversationID, &messageID, &changes, &occurred, &body, &workspace.ID, &workspace.Slug, &workspace.Name)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read webhook delivery: %w", err)
		}
		reason := ""
		if s.limits {
			access, err := workspaceAccess(ctx, tx, claim.WorkspaceID, s.now())
			if err != nil {
				return nil, err
			}
			if access.Locked {
				reason = domain.WebhookWorkspaceLocked
			}
		}
		// The test button works on a webhook that is off, to check it before turning it on.
		if reason == "" && !enabled && send.Type != domain.WebhookTest {
			reason = domain.WebhookTurnedOff
		}
		if reason != "" {
			_, err := tx.Exec(ctx, `UPDATE webhook_deliveries SET status='not_sent',reason=$3,locked_until=NULL,claim_token=NULL WHERE workspace_id=$1 AND id=$2`,
				claim.WorkspaceID, claim.DeliveryID, reason)
			return nil, err
		}
		if body != nil {
			send.Body = []byte(*body)
			// What the customer wrote goes only while the webhook still includes it: a retry or "Send
			// again" of a body frozen before the switch went off drops it, and the log follows.
			if !includeMessage {
				stripped, changed, err := withoutMessageText(send.Body)
				if err != nil {
					return nil, err
				}
				if changed {
					send.Body = stripped
					if err := keepWebhookBody(ctx, tx, claim, stripped); err != nil {
						return nil, err
					}
				}
			}
		} else {
			if conversationID == nil {
				return nil, fmt.Errorf("webhook delivery %s has neither a body nor a conversation", claim.DeliveryID)
			}
			event := domain.WebhookEvent{ID: send.EventID, Type: send.Type, Version: 1, CreatedAt: occurred.UTC(), Workspace: workspace}
			if err := fillWebhookData(ctx, tx, &event, webhookQueued{conversationID: *conversationID, messageID: messageID, changes: changes, includeMessage: includeMessage},
				deskURL(workspace.Slug)); err != nil {
				return nil, err
			}
			if send.Body, err = json.Marshal(event); err != nil {
				return nil, fmt.Errorf("write webhook event: %w", err)
			}
			if err := keepWebhookBody(ctx, tx, claim, send.Body); err != nil {
				return nil, err
			}
		}
		current, err := s.sealKeys.Open(keyID, sealed, webhookSecretContext(claim.WorkspaceID, claim.WebhookID))
		if err != nil {
			return nil, fmt.Errorf("open webhook secret: %w", err)
		}
		send.Secrets = []string{string(current)}
		for _, replaced := range stillSigning(old, s.now()) {
			secret, err := s.sealKeys.Open(replaced.KeyID, replaced.Sealed, webhookSecretContext(claim.WorkspaceID, claim.WebhookID))
			if err != nil {
				return nil, fmt.Errorf("open webhook secret: %w", err)
			}
			send.Secrets = append(send.Secrets, string(secret))
		}
		return &send, nil
	})
}

func keepWebhookBody(ctx context.Context, tx pgx.Tx, claim WebhookClaim, body []byte) error {
	if _, err := tx.Exec(ctx, `UPDATE webhook_deliveries SET body=$3 WHERE workspace_id=$1 AND id=$2`, claim.WorkspaceID, claim.DeliveryID, string(body)); err != nil {
		return fmt.Errorf("keep webhook body: %w", err)
	}
	return nil
}

// WebhookOutcome is how one try ended and what follows: Status is sent, queued (Next says when it goes
// again) or failed (Reason says why).
type WebhookOutcome struct {
	Attempt        domain.WebhookAttempt
	Status, Reason string
	Next           time.Time
}

// FinishWebhookDelivery records a try of a claimed delivery, and what it says about the webhook: a 410
// turns it off at once, and so do 3 days and 10 tries without a success. A claim that is stale records
// nothing. A failed test says nothing about the webhook.
func (s *Store) FinishWebhookDelivery(ctx context.Context, claim WebhookClaim, outcome WebhookOutcome) error {
	entry, err := json.Marshal([]domain.WebhookAttempt{outcome.Attempt})
	if err != nil {
		return err
	}
	now := s.now()
	_, err = scoped(ctx, s, claim.WorkspaceID, func(tx pgx.Tx) (struct{}, error) {
		// The webhook first, the order UpdateWebhook locks in too.
		var failingSince *time.Time
		var failed int
		err := tx.QueryRow(ctx, `SELECT failing_since,failed_attempts FROM webhooks WHERE workspace_id=$1 AND id=$2 FOR UPDATE`,
			claim.WorkspaceID, claim.WebhookID).Scan(&failingSince, &failed)
		if errors.Is(err, pgx.ErrNoRows) {
			return struct{}{}, nil
		}
		if err != nil {
			return struct{}{}, fmt.Errorf("read webhook: %w", err)
		}
		var next *time.Time
		if outcome.Status == domain.WebhookQueued {
			next = &outcome.Next
		}
		var kind string
		err = tx.QueryRow(ctx, `UPDATE webhook_deliveries SET status=$4,reason=NULLIF($5,''),next_attempt_at=coalesce($6,next_attempt_at),
				locked_until=NULL,claim_token=NULL,last_code=$7,last_error=$8,last_ms=$9,last_attempt_at=$10,
				log=(SELECT coalesce(jsonb_agg(e.value ORDER BY e.n),'[]') FROM (SELECT value,n FROM jsonb_array_elements(log||$11::jsonb) WITH ORDINALITY AS x(value,n)
					ORDER BY n DESC LIMIT $12) e)
			WHERE workspace_id=$1 AND id=$2 AND claim_token=$3 RETURNING type`,
			claim.WorkspaceID, claim.DeliveryID, claim.ClaimToken, outcome.Status, outcome.Reason, next,
			outcome.Attempt.Code, outcome.Attempt.Error, outcome.Attempt.MS, outcome.Attempt.At, string(entry), webhookAttemptsKept).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return struct{}{}, nil
		}
		if err != nil {
			return struct{}{}, fmt.Errorf("record webhook try: %w", err)
		}
		if time.Duration(outcome.Attempt.MS)*time.Millisecond >= webhookSlowTry {
			if _, err := tx.Exec(ctx, `UPDATE webhooks SET slow_at=$3 WHERE workspace_id=$1 AND id=$2`,
				claim.WorkspaceID, claim.WebhookID, outcome.Attempt.At); err != nil {
				return struct{}{}, fmt.Errorf("record slow webhook: %w", err)
			}
		}
		if outcome.Status == domain.WebhookSent {
			_, err := tx.Exec(ctx, `UPDATE webhooks SET failing_since=NULL,failed_attempts=0,last_success_at=$3 WHERE workspace_id=$1 AND id=$2`,
				claim.WorkspaceID, claim.WebhookID, outcome.Attempt.At)
			return struct{}{}, err
		}
		if kind == domain.WebhookTest {
			return struct{}{}, nil
		}
		if failingSince == nil {
			failingSince = &outcome.Attempt.At
		}
		failed++
		if _, err := tx.Exec(ctx, `UPDATE webhooks SET failing_since=$3,failed_attempts=$4 WHERE workspace_id=$1 AND id=$2`,
			claim.WorkspaceID, claim.WebhookID, failingSince, failed); err != nil {
			return struct{}{}, fmt.Errorf("record webhook failure: %w", err)
		}
		switch {
		case outcome.Reason == domain.WebhookGone:
			return struct{}{}, turnOffWebhook(ctx, tx, claim.WorkspaceID, claim.WebhookID, domain.WebhookOffGone, now)
		case failed >= webhookFailingAttempts && !failingSince.After(now.Add(-webhookFailingFor)):
			return struct{}{}, turnOffWebhook(ctx, tx, claim.WorkspaceID, claim.WebhookID, domain.WebhookOffFailing, now)
		}
		return struct{}{}, nil
	})
	return err
}

// ClaimWebhookTest adds a test delivery, already held by the caller so no worker takes it, with a
// sample of what an event looks like.
func (s *Store) ClaimWebhookTest(ctx context.Context, workspaceID, webhookID string, lease time.Duration, deskURL func(slug string) string) (WebhookClaim, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (WebhookClaim, error) {
		claim := WebhookClaim{WorkspaceID: workspaceID, Attempts: 1, Type: domain.WebhookTest}
		var workspace domain.WebhookWorkspace
		var eventID string
		err := tx.QueryRow(ctx, `SELECT w.id::text,o.id::text,o.slug,o.name,gen_random_uuid()::text FROM webhooks w JOIN workspaces o ON o.id=w.workspace_id
			WHERE w.workspace_id=$1 AND w.id::text=$2`, workspaceID, webhookID).
			Scan(&claim.WebhookID, &workspace.ID, &workspace.Slug, &workspace.Name, &eventID)
		if errors.Is(err, pgx.ErrNoRows) {
			return claim, domain.ErrWebhookNotFound
		}
		if err != nil {
			return claim, fmt.Errorf("read webhook: %w", err)
		}
		now := s.now()
		body, err := json.Marshal(sampleWebhookEvent(eventID, workspace, deskURL(workspace.Slug), now))
		if err != nil {
			return claim, fmt.Errorf("write webhook event: %w", err)
		}
		err = tx.QueryRow(ctx, `INSERT INTO webhook_deliveries(workspace_id,webhook_id,event_id,type,occurred_at,body,attempts,next_attempt_at,locked_until,claim_token,created_at)
			VALUES($1,$2,$3,$4,$5,$6,1,$5,$7,gen_random_uuid(),$5) RETURNING id::text,claim_token::text`,
			workspaceID, webhookID, eventID, domain.WebhookTest, now, string(body), now.Add(lease)).Scan(&claim.DeliveryID, &claim.ClaimToken)
		return claim, err
	})
}

const webhookDeliveryColumns = `d.id::text,d.event_id::text,d.type,d.conversation_id::text,coalesce(c.display_ref,''),d.status,d.reason,d.attempts,d.log,
	CASE WHEN d.status='queued' THEN d.next_attempt_at END,d.body,d.occurred_at`

const webhookDeliveryFrom = ` FROM webhook_deliveries d LEFT JOIN conversations c ON c.workspace_id=d.workspace_id AND c.id=d.conversation_id `

func scanWebhookDelivery(row pgx.CollectableRow) (domain.WebhookDelivery, error) {
	var delivery domain.WebhookDelivery
	var conversationID *string
	var ref string
	var log []byte
	if err := row.Scan(&delivery.ID, &delivery.EventID, &delivery.Type, &conversationID, &ref, &delivery.Status, &delivery.Reason, &delivery.Attempts,
		&log, &delivery.NextAttemptAt, &delivery.Body, &delivery.CreatedAt); err != nil {
		return delivery, err
	}
	if conversationID != nil {
		delivery.Conversation = &domain.WebhookConversationRef{ID: *conversationID, Ref: ref}
	}
	delivery.NextAttemptAt, delivery.CreatedAt = utc(delivery.NextAttemptAt), delivery.CreatedAt.UTC()
	return delivery, json.Unmarshal(log, &delivery.Log)
}

// WebhookDelivery returns one delivery of the workspace.
func (s *Store) WebhookDelivery(ctx context.Context, workspaceID, id string) (domain.WebhookDelivery, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.WebhookDelivery, error) {
		rows, err := tx.Query(ctx, `SELECT `+webhookDeliveryColumns+webhookDeliveryFrom+`WHERE d.workspace_id=$1 AND d.id=$2`, workspaceID, id)
		if err != nil {
			return domain.WebhookDelivery{}, fmt.Errorf("read webhook delivery: %w", err)
		}
		delivery, err := pgx.CollectExactlyOneRow(rows, scanWebhookDelivery)
		if errors.Is(err, pgx.ErrNoRows) {
			return delivery, domain.ErrWebhookNotFound
		}
		return delivery, err
	})
}

// WebhookDeliveries returns a page of a webhook's log, newest first, of the statuses named (all of them
// for none), and whether an older page follows.
func (s *Store) WebhookDeliveries(ctx context.Context, workspaceID, webhookID string, statuses []string, page int) ([]domain.WebhookDelivery, bool, error) {
	items, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.WebhookDelivery, error) {
		if _, err := webhookByID(ctx, tx, workspaceID, webhookID); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT `+webhookDeliveryColumns+webhookDeliveryFrom+`WHERE d.workspace_id=$1 AND d.webhook_id=$2
			AND (cardinality($3::text[])=0 OR d.status=ANY($3)) ORDER BY d.created_at DESC,d.id DESC LIMIT $4 OFFSET $5`,
			workspaceID, webhookID, append([]string{}, statuses...), webhookLogPage+1, (page-1)*webhookLogPage)
		if err != nil {
			return nil, fmt.Errorf("list webhook deliveries: %w", err)
		}
		return pgx.CollectRows(rows, scanWebhookDelivery)
	})
	if err != nil {
		return nil, false, err
	}
	if len(items) > webhookLogPage {
		return items[:webhookLogPage], true, nil
	}
	return items, false, nil
}

// ResendWebhookDeliveries queues deliveries again, with the same event id and body: the ones named, or
// with allFailed every failed or unsent one but the tests. A named one that waits for its next try is
// tried now; one a worker holds is on its way already. It returns how many; domain.ErrWebhookOff for a
// webhook that is off.
func (s *Store) ResendWebhookDeliveries(ctx context.Context, workspaceID, webhookID string, ids []string, allFailed bool) (int, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (int, error) {
		var enabled bool
		err := tx.QueryRow(ctx, `SELECT enabled FROM webhooks WHERE workspace_id=$1 AND id::text=$2 FOR UPDATE`, workspaceID, webhookID).Scan(&enabled)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, domain.ErrWebhookNotFound
		}
		if err != nil {
			return 0, fmt.Errorf("read webhook: %w", err)
		}
		if !enabled {
			return 0, domain.ErrWebhookOff
		}
		tag, err := tx.Exec(ctx, `UPDATE webhook_deliveries SET status='queued',reason=NULL,attempts=0,next_attempt_at=$5,locked_until=NULL,claim_token=NULL
			WHERE workspace_id=$1 AND webhook_id=$2
			AND ((id::text=ANY($3) AND (status<>'queued' OR (attempts>0 AND (locked_until IS NULL OR locked_until<=$5))))
				OR ($4 AND status IN ('failed','not_sent') AND type<>'webhook.test'))`,
			workspaceID, webhookID, append([]string{}, ids...), allFailed, s.now())
		return int(tag.RowsAffected()), err
	})
}

// UntoldWebhook is a webhook that turned itself off and whose admins were not told yet.
type UntoldWebhook struct{ WorkspaceID, WebhookID string }

// UntoldWebhooks lists the webhooks of every workspace to tell admins about.
func (s *Store) UntoldWebhooks(ctx context.Context) ([]UntoldWebhook, error) {
	var untold []UntoldWebhook
	err := s.db.Privileged(ctx, database.PrivilegeWebhookClaim, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT workspace_id::text,id::text FROM webhooks WHERE off_reason='failing' AND off_told_at IS NULL`)
		if err != nil {
			return fmt.Errorf("list webhooks that turned off: %w", err)
		}
		untold, err = pgx.CollectRows(rows, pgx.RowToStructByPos[UntoldWebhook])
		return err
	})
	return untold, err
}

// WebhookOffNotice is what the email about a webhook that turned itself off needs.
type WebhookOffNotice struct {
	Name, WorkspaceName, Slug, Timezone string
	FailingSince                        time.Time
	Recipients                          []string
}

// ClaimWebhookOffNotice marks the admins of a webhook as told and returns who to write to: the people
// who may change the workspace's settings. Nil when another pass took it or the webhook is on again.
func (s *Store) ClaimWebhookOffNotice(ctx context.Context, untold UntoldWebhook) (*WebhookOffNotice, error) {
	return scoped(ctx, s, untold.WorkspaceID, func(tx pgx.Tx) (*WebhookOffNotice, error) {
		var notice WebhookOffNotice
		err := tx.QueryRow(ctx, `UPDATE webhooks k SET off_told_at=$3 FROM workspaces o
			WHERE k.workspace_id=$1 AND k.id=$2 AND o.id=k.workspace_id AND k.off_reason='failing' AND k.off_told_at IS NULL
			RETURNING k.name,o.name,o.slug,o.timezone,coalesce(k.failing_since,k.off_at)`, untold.WorkspaceID, untold.WebhookID, s.now()).
			Scan(&notice.Name, &notice.WorkspaceName, &notice.Slug, &notice.Timezone, &notice.FailingSince)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("claim webhook notice: %w", err)
		}
		rows, err := tx.Query(ctx, `SELECT lower(a.email) FROM agents a WHERE a.workspace_id=$1 AND a.deactivated_at IS NULL AND `+HoldsPermission("$2")+` ORDER BY 1`,
			untold.WorkspaceID, "workspace:update")
		if err != nil {
			return nil, fmt.Errorf("read who to tell: %w", err)
		}
		notice.Recipients, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return &notice, err
	})
}

// ReturnWebhookOffNotice gives the notice back for a later pass, when no email of it could be sent.
func (s *Store) ReturnWebhookOffNotice(ctx context.Context, untold UntoldWebhook) error {
	_, err := scoped(ctx, s, untold.WorkspaceID, func(tx pgx.Tx) (struct{}, error) {
		_, err := tx.Exec(ctx, `UPDATE webhooks SET off_told_at=NULL WHERE workspace_id=$1 AND id=$2 AND off_reason='failing'`, untold.WorkspaceID, untold.WebhookID)
		return struct{}{}, err
	})
	return err
}
