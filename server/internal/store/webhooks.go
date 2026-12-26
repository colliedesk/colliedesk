package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/standardwebhooks"
	"github.com/jackc/pgx/v5"
)

// oldWebhookSecretFor is how long a rotated secret still signs beside the new one.
const oldWebhookSecretFor = 24 * time.Hour

// oldWebhookSecretsKept bounds the signature header of a webhook rotated over and over.
const oldWebhookSecretsKept = 10

// oldWebhookSecret is a sealed secret a rotation replaced, as webhooks.old_secrets holds it.
type oldWebhookSecret struct {
	KeyID  string    `json:"key_id"`
	Sealed []byte    `json:"sealed"`
	Until  time.Time `json:"until"`
}

func stillSigning(secrets []oldWebhookSecret, now time.Time) []oldWebhookSecret {
	return slices.DeleteFunc(secrets, func(secret oldWebhookSecret) bool { return !now.Before(secret.Until) })
}

func webhookSecretContext(workspaceID, webhookID string) string {
	return "webhook:" + workspaceID + ":" + webhookID
}

// CanStoreWebhookSecrets says whether the server has the keys a webhook's secret is sealed with.
func (s *Store) CanStoreWebhookSecrets() bool { return s.sealKeys.Configured() }

const webhookColumns = `w.id::text,w.name,w.url,w.events,w.include_message,w.enabled,w.off_reason,w.off_at,w.last_success_at,w.failing_since,
	(SELECT count(*) FROM webhook_deliveries d WHERE d.webhook_id=w.id AND d.status='queued'),w.updated_at`

func scanWebhook(row pgx.CollectableRow) (domain.Webhook, error) {
	var hook domain.Webhook
	err := row.Scan(&hook.ID, &hook.Name, &hook.URL, &hook.Events, &hook.IncludeMessage, &hook.Enabled, &hook.OffReason, &hook.OffAt,
		&hook.LastSuccessAt, &hook.FailingSince, &hook.Waiting, &hook.UpdatedAt)
	hook.OffAt, hook.LastSuccessAt, hook.FailingSince, hook.UpdatedAt = utc(hook.OffAt), utc(hook.LastSuccessAt), utc(hook.FailingSince), hook.UpdatedAt.UTC()
	return hook, err
}

func utc(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	value := at.UTC()
	return &value
}

// ListWebhooks returns the workspace's webhooks, oldest first.
func (s *Store) ListWebhooks(ctx context.Context, workspaceID string) ([]domain.Webhook, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) ([]domain.Webhook, error) {
		rows, err := tx.Query(ctx, `SELECT `+webhookColumns+` FROM webhooks w WHERE w.workspace_id=$1 ORDER BY w.created_at,w.id`, workspaceID)
		if err != nil {
			return nil, fmt.Errorf("list webhooks: %w", err)
		}
		return pgx.CollectRows(rows, scanWebhook)
	})
}

func webhookByID(ctx context.Context, tx pgx.Tx, workspaceID, id string) (domain.Webhook, error) {
	rows, err := tx.Query(ctx, `SELECT `+webhookColumns+` FROM webhooks w WHERE w.workspace_id=$1 AND w.id::text=$2`, workspaceID, id)
	if err != nil {
		return domain.Webhook{}, fmt.Errorf("read webhook: %w", err)
	}
	hook, err := pgx.CollectExactlyOneRow(rows, scanWebhook)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Webhook{}, domain.ErrWebhookNotFound
	}
	return hook, err
}

// Webhook returns one webhook of the workspace.
func (s *Store) Webhook(ctx context.Context, workspaceID, id string) (domain.Webhook, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.Webhook, error) { return webhookByID(ctx, tx, workspaceID, id) })
}

// NewWebhook is what a webhook is made from; the handler checked each value.
type NewWebhook struct {
	Name, URL      string
	Events         []string
	IncludeMessage bool
}

// CreateWebhook adds a webhook with a new secret, which is returned this once and kept sealed. Ten per
// workspace (domain.ErrWebhookLimit); ErrSealKeysMissing without the server's keys.
func (s *Store) CreateWebhook(ctx context.Context, workspaceID, agentID string, input NewWebhook) (domain.Webhook, string, error) {
	if !s.sealKeys.Configured() {
		return domain.Webhook{}, "", ErrSealKeysMissing
	}
	secret := standardwebhooks.NewSecret()
	hook, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.Webhook, error) {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "webhooks:"+workspaceID); err != nil {
			return domain.Webhook{}, fmt.Errorf("lock webhooks: %w", err)
		}
		var count int
		var id string
		if err := tx.QueryRow(ctx, `SELECT count(*),gen_random_uuid()::text FROM webhooks WHERE workspace_id=$1`, workspaceID).Scan(&count, &id); err != nil {
			return domain.Webhook{}, fmt.Errorf("count webhooks: %w", err)
		}
		if count >= domain.MaxWebhooks {
			return domain.Webhook{}, domain.ErrWebhookLimit
		}
		keyID, sealed, err := s.sealKeys.Seal([]byte(secret), webhookSecretContext(workspaceID, id))
		if err != nil {
			return domain.Webhook{}, fmt.Errorf("seal webhook secret: %w", err)
		}
		now := s.now()
		if _, err := tx.Exec(ctx, `INSERT INTO webhooks(id,workspace_id,name,url,events,include_message,sealed_secret,sealed_key_id,created_by_agent_id,created_at,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,'')::uuid,$10,$10)`,
			id, workspaceID, input.Name, input.URL, input.Events, input.IncludeMessage, sealed, keyID, agentID, now); err != nil {
			return domain.Webhook{}, fmt.Errorf("create webhook: %w", err)
		}
		return webhookByID(ctx, tx, workspaceID, id)
	})
	if err != nil {
		return domain.Webhook{}, "", err
	}
	return hook, secret, nil
}

// WebhookChange is what a person changes; nil fields stay. Seen is the updated_at they read.
type WebhookChange struct {
	Seen           time.Time
	Name, URL      *string
	Events         []string
	IncludeMessage *bool
	Enabled        *bool
}

// UpdateWebhook changes a webhook read at change.Seen (domain.ErrWebhookChanged otherwise). Turning it
// off keeps what waited as not sent; turning it on, or pointing it elsewhere, forgets earlier failures.
func (s *Store) UpdateWebhook(ctx context.Context, workspaceID, id string, change WebhookChange) (domain.Webhook, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.Webhook, error) {
		var updatedAt time.Time
		var enabled bool
		var address string
		err := tx.QueryRow(ctx, `SELECT updated_at,enabled,url FROM webhooks WHERE workspace_id=$1 AND id::text=$2 FOR UPDATE`, workspaceID, id).
			Scan(&updatedAt, &enabled, &address)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Webhook{}, domain.ErrWebhookNotFound
		}
		if err != nil {
			return domain.Webhook{}, fmt.Errorf("read webhook: %w", err)
		}
		if !updatedAt.Equal(change.Seen) {
			return domain.Webhook{}, domain.ErrWebhookChanged
		}
		now := s.now()
		turnOn := change.Enabled != nil && *change.Enabled && !enabled
		moved := change.URL != nil && *change.URL != address
		if _, err := tx.Exec(ctx, `UPDATE webhooks SET name=coalesce($3,name),url=coalesce($4,url),events=coalesce($5,events),
				include_message=coalesce($6,include_message),updated_at=$7,
				failing_since=CASE WHEN $8 THEN NULL ELSE failing_since END,failed_attempts=CASE WHEN $8 THEN 0 ELSE failed_attempts END,
				enabled=enabled OR $9,off_reason=CASE WHEN $9 THEN NULL ELSE off_reason END,off_at=CASE WHEN $9 THEN NULL ELSE off_at END,
				off_told_at=CASE WHEN $9 THEN NULL ELSE off_told_at END
			WHERE workspace_id=$1 AND id=$2`,
			workspaceID, id, change.Name, change.URL, change.Events, change.IncludeMessage, now, turnOn || moved, turnOn); err != nil {
			return domain.Webhook{}, fmt.Errorf("change webhook: %w", err)
		}
		if change.Enabled != nil && !*change.Enabled && enabled {
			if err := turnOffWebhook(ctx, tx, workspaceID, id, domain.WebhookOffPerson, now); err != nil {
				return domain.Webhook{}, err
			}
		}
		return webhookByID(ctx, tx, workspaceID, id)
	})
}

// turnOffWebhook turns a webhook off for reason; what waited to be sent is kept as not sent.
func turnOffWebhook(ctx context.Context, tx pgx.Tx, workspaceID, id, reason string, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE webhooks SET enabled=false,off_reason=$3,off_at=$4,updated_at=$4 WHERE workspace_id=$1 AND id=$2 AND enabled`,
		workspaceID, id, reason, now); err != nil {
		return fmt.Errorf("turn webhook off: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE webhook_deliveries SET status='not_sent',reason='turned_off',locked_until=NULL,claim_token=NULL
		WHERE workspace_id=$1 AND webhook_id=$2 AND status='queued'`, workspaceID, id); err != nil {
		return fmt.Errorf("stop waiting deliveries: %w", err)
	}
	return nil
}

// RotateWebhookSecret gives a webhook a new secret, returned this once. The one it replaces signs
// beside it until until, so the receiver can change over without refusing anything; so does every one
// replaced in the day before, because the receiver may still be on it (a second rotation after a secret
// that was not copied).
func (s *Store) RotateWebhookSecret(ctx context.Context, workspaceID, id string) (secret string, until time.Time, err error) {
	if !s.sealKeys.Configured() {
		return "", time.Time{}, ErrSealKeysMissing
	}
	secret = standardwebhooks.NewSecret()
	until = s.now().Add(oldWebhookSecretFor).Truncate(time.Second)
	_, err = scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		if _, err := webhookByID(ctx, tx, workspaceID, id); err != nil {
			return struct{}{}, err
		}
		keyID, sealed, err := s.sealKeys.Seal([]byte(secret), webhookSecretContext(workspaceID, id))
		if err != nil {
			return struct{}{}, fmt.Errorf("seal webhook secret: %w", err)
		}
		var current oldWebhookSecret
		var old []oldWebhookSecret
		if err := tx.QueryRow(ctx, `SELECT sealed_key_id,sealed_secret,old_secrets FROM webhooks WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, workspaceID, id).
			Scan(&current.KeyID, &current.Sealed, &old); err != nil {
			return struct{}{}, fmt.Errorf("read webhook secret: %w", err)
		}
		current.Until = until
		old = append(stillSigning(old, s.now()), current)
		if len(old) > oldWebhookSecretsKept {
			// The first stays: after many rotations it is still the likeliest one the receiver has.
			old = slices.Delete(old, 1, 2)
		}
		_, err = tx.Exec(ctx, `UPDATE webhooks SET old_secrets=$5,sealed_secret=$3,sealed_key_id=$4,updated_at=$6
			WHERE workspace_id=$1 AND id=$2`, workspaceID, id, sealed, keyID, old, s.now())
		return struct{}{}, err
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return secret, until, nil
}

// DeleteWebhook removes a webhook with its log.
func (s *Store) DeleteWebhook(ctx context.Context, workspaceID, id string) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		tag, err := tx.Exec(ctx, `DELETE FROM webhooks WHERE workspace_id=$1 AND id::text=$2`, workspaceID, id)
		if err == nil && tag.RowsAffected() == 0 {
			err = domain.ErrWebhookNotFound
		}
		return struct{}{}, err
	})
	return err
}
