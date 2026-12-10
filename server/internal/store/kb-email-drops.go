package store

import (
	"context"
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// RecordKBEmailDrop counts mail to the knowledge base address from the member senderID dropped over a
// cap before it reached CreateKBEmailDraft: reason is domain.KBEmailSenderHourlyCap or
// domain.KBEmailWorkspaceHourlyCap, and limit that cap.
func (s *Store) RecordKBEmailDrop(ctx context.Context, workspaceID, reason, senderID string, limit int) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		return struct{}{}, recordKBEmailDrop(ctx, tx, workspaceID, reason, senderID, limit)
	})
	if err != nil {
		return fmt.Errorf("record dropped knowledge base mail: %w", err)
	}
	return nil
}

// recordKBEmailDrop adds a dropped mail to the row of its reason, member and hour (UTC), so a loop
// adds a row an hour, and deletes the workspace's rows older than 30 days. Two writers at once meet
// on the row's unique key, so no lock is needed.
func recordKBEmailDrop(ctx context.Context, tx pgx.Tx, workspaceID, reason, senderID string, limit int) error {
	_, err := tx.Exec(ctx, `WITH old AS (DELETE FROM kb_email_drops WHERE workspace_id=$1 AND last_at < clock_timestamp() - interval '30 days')
		INSERT INTO kb_email_drops AS d (workspace_id,reason,sender_agent_id,hour,"limit",count,first_at,last_at)
		VALUES($1,$2,$3,date_trunc('hour',clock_timestamp(),'UTC'),$4,1,clock_timestamp(),clock_timestamp())
		ON CONFLICT (workspace_id,reason,sender_agent_id,hour) DO UPDATE SET count=d.count+1,"limit"=EXCLUDED."limit",last_at=EXCLUDED.last_at`,
		workspaceID, reason, optionalID(senderID), limit)
	return err
}

// kbEmailDropsJSON is a JSON array of the domain.KBEmailDrop rows the email settings list: the last
// domain.KBEmailDropsSince, newest first, at most domain.KBEmailDropsShown; $1 is the workspace.
var kbEmailDropsJSON = fmt.Sprintf(`(SELECT COALESCE(json_agg(json_build_object('reason',d.reason,
		'sender',CASE WHEN a.id IS NOT NULL THEN json_build_object('id',a.id,'name',COALESCE(NULLIF(a.display_name,''),a.email)) END,
		'limit',d."limit",'count',d.count,'first_at',d.first_at,'last_at',d.last_at) ORDER BY d.last_at DESC, d.reason, d.sender_agent_id),'[]')
	FROM (SELECT * FROM kb_email_drops WHERE workspace_id=$1 AND last_at > clock_timestamp() - interval '%d seconds'
		ORDER BY last_at DESC, reason, sender_agent_id LIMIT %d) d
	LEFT JOIN agents a ON a.workspace_id=d.workspace_id AND a.id=d.sender_agent_id)`,
	int(domain.KBEmailDropsSince.Seconds()), domain.KBEmailDropsShown)
