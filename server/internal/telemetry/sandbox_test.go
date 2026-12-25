package telemetry_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/auth"
)

// A sandbox is test data: a server with one workspace and its sandbox reports one workspace, and nothing
// the sandbox holds, its sample email channel above all, counts as the server's.
func TestASandboxIsInNoUsageNumber(t *testing.T) {
	db := newDB(t)
	ctx := context.Background()
	workspace, _, err := auth.NewWithDB(db, "https://help.acme.com").CreateWorkspace(ctx, "Acme Support", "owner@example.com")
	if err != nil {
		t.Fatal(err)
	}
	const made = `WITH s AS (INSERT INTO workspaces(slug,name,trial_ends_at,sandbox_of)
			SELECT slug||'-sandbox',name||' sandbox',timestamptz '2126-01-01',id FROM workspaces WHERE id=$1 RETURNING id),
		a AS (INSERT INTO agents(workspace_id,email,role) SELECT s.id,'owner@example.com','admin' FROM s RETURNING workspace_id,id),
		se AS (INSERT INTO sessions(workspace_id,agent_id,token_hash,role_ceiling,label,last_seen_at,expires_at)
			SELECT workspace_id,id,convert_to(gen_random_uuid()::text,'UTF8'),'admin','test',now(),now()+interval '30 days' FROM a RETURNING 1),
		c AS (INSERT INTO channels(workspace_id,type,name,is_default) SELECT id,'email','Email',true FROM s RETURNING workspace_id,id),
		d AS (INSERT INTO email_domains(workspace_id,domain,verification_token) SELECT id,'sandbox.invalid','token' FROM s RETURNING 1),
		e AS (INSERT INTO email_channels(workspace_id,channel_id,support_address,sender_name,hosted_local) SELECT workspace_id,id,'support@sandbox.invalid','Sandbox','support' FROM c RETURNING 1),
		w AS (INSERT INTO channels(workspace_id,type,name,is_default) SELECT id,'web_form','Web form',true FROM s RETURNING workspace_id,id),
		wf AS (INSERT INTO web_form_channels(workspace_id,channel_id,legacy_slug) SELECT workspace_id,id,false FROM w RETURNING 1),
		p AS (INSERT INTO contacts(workspace_id,name,email) SELECT id,'Buyer','buyer@example.com' FROM s RETURNING workspace_id,id),
		v AS (INSERT INTO conversations(workspace_id,contact_id,subject) SELECT workspace_id,id,'Order' FROM p RETURNING workspace_id,id),
		m AS (INSERT INTO messages(workspace_id,conversation_id,author_agent_id,kind,body) SELECT v.workspace_id,v.id,a.id,'outgoing','Hello' FROM v JOIN a USING (workspace_id) RETURNING 1)
		INSERT INTO import_items(workspace_id,source,entity,source_id,status) SELECT id,'freshdesk:account:1','ticket','1','done' FROM s`
	execSQL(t, db, made, workspace.ID)

	recorded := &capture{}
	server := recorded.server(t)
	if err := cloudReporter(db, server).SendOnce(ctx); err != nil {
		t.Fatalf("SendOnce: %v", err)
	}

	heart := decode(t, recorded.bodyAt(t, "POST /i/v0/e/")).Properties
	for name, want := range map[string]any{"workspaces": float64(1), "agents_active_30d": float64(0), "replies_30d": float64(0),
		"email_channel": false, "web_form": false, "freshdesk_import": false} {
		if heart[name] != want {
			t.Errorf("%s = %v, want %v", name, heart[name], want)
		}
	}
	var sent batch
	if err := json.Unmarshal(recorded.bodyAt(t, "POST /batch/"), &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent.Batch) != 1 || sent.Batch[0].DistinctID != workspace.ID {
		t.Errorf("snapshots = %d, want the one workspace's", len(sent.Batch))
	}
}
