package database

import (
	"context"
	"testing"
)

const aiAutoSendMigration = "20261129111000-ai-auto-send.up.sql"

// Rolling back AI sending by itself leaves nothing that would send or read as a person's label: drafts at
// auto go back to suggest, a reply AI sent becomes a draft discarded by nobody (no label), its message
// stays, and AI's status change is kept as the channel's own.
func TestAIAutoSendMigrationRollsBackToNothingThatSends(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var workspace, conversation, channel, draft string
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces(slug,name) VALUES('auto-send','Auto send') RETURNING id::text`).Scan(&workspace); err != nil {
		t.Fatal(err)
	}
	steps := []string{
		`INSERT INTO ai_slots(workspace_id,slot,uses_server,model,enabled,default_level,auto_parts,consented_at) VALUES($1,'draft',true,'model-1',true,'auto','{}',now())`,
		`INSERT INTO channels(workspace_id,type,name) VALUES($1,'email','Support')`,
	}
	for _, step := range steps {
		if _, err := pool.Exec(ctx, step, workspace); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	if err := pool.QueryRow(ctx, `SELECT id::text FROM channels WHERE workspace_id=$1`, workspace).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO channel_ai_levels(workspace_id,channel_id,scope,slot,level) VALUES($1,$2,'','draft','auto')`, workspace, channel); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `WITH c AS (INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Ann','ann@example.com') RETURNING id)
		INSERT INTO conversations(workspace_id,contact_id,subject,channel) SELECT $1,id,'Printing fails','email' FROM c RETURNING id::text`, workspace).Scan(&conversation); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,ready_at,reply_needed,auto_send_candidate,would_auto_send,
			outcome,decided_at,auto_send_at,auto_check_wanted) VALUES($1,$2,'ready',true,'Open tray two.',now()-interval '10 minutes',true,true,true,
			'auto_sent',now()-interval '5 minutes',now()-interval '5 minutes',true) RETURNING id::text`, workspace, conversation).Scan(&draft); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO messages(workspace_id,conversation_id,kind,body,ai_draft_id) VALUES($1,$2,'outgoing','Open tray two.',$3)`, workspace, conversation, draft); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ai_auto_answer_checks(workspace_id,draft_id,verdict) VALUES($1,$2,'right')`, workspace, draft); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `SELECT set_config('app.status_cause','auto_answer',false)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO conversation_status_changes(workspace_id,conversation_id,from_status,to_status,changed_at,source,cause)
		VALUES($1,$2,'open','pending',now(),'colliedesk','auto_answer')`, workspace, conversation); err != nil {
		t.Fatal(err)
	}

	if err := rollbackThrough(ctx, pool, aiAutoSendMigration); err != nil {
		t.Fatalf("roll back: %v", err)
	}
	var slot, level, outcome, cause string
	var decidedBy *string
	var messages int
	if err := pool.QueryRow(ctx, `SELECT (SELECT default_level FROM ai_slots WHERE workspace_id=$1 AND slot='draft'),
			(SELECT level FROM channel_ai_levels WHERE workspace_id=$1 AND slot='draft'),
			(SELECT outcome FROM ai_drafts WHERE id=$2),(SELECT decided_by_agent_id::text FROM ai_drafts WHERE id=$2),
			(SELECT cause FROM conversation_status_changes WHERE workspace_id=$1 ORDER BY changed_at DESC LIMIT 1),
			(SELECT count(*) FROM messages WHERE ai_draft_id=$2)`, workspace, draft).Scan(&slot, &level, &outcome, &decidedBy, &cause, &messages); err != nil {
		t.Fatal(err)
	}
	if slot != "suggest" || level != "suggest" || outcome != "discarded" || decidedBy != nil || cause != "auto_close" || messages != 1 {
		t.Fatalf("after rollback: slot %s, channel %s, outcome %s by %v, cause %s, messages %d", slot, level, outcome, decidedBy, cause, messages)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("upgrade again: %v", err)
	}
}
