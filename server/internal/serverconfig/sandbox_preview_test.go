package serverconfig_test

import (
	"context"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/serverconfig"
	"github.com/jackc/pgx/v5"
)

// The operator console counts teams: a sandbox is test data and is in none of its numbers.
func TestPreviewCountsNoSandbox(t *testing.T) {
	ctx := context.Background()
	db := database.New(databasetest.Pool(t))
	now := time.Now().UTC()
	if err := db.Privileged(ctx, database.PrivilegeMigrate, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `WITH parent AS (INSERT INTO workspaces(slug,name,trial_ends_at) VALUES('acme','Acme',$1) RETURNING id),
			sandbox AS (INSERT INTO workspaces(slug,name,trial_ends_at,sandbox_of) SELECT 'acme-sandbox','Acme sandbox',$2,id FROM parent RETURNING id),
			agent AS (INSERT INTO agents(workspace_id,email,role) SELECT id,'owner@acme.test','admin' FROM sandbox RETURNING workspace_id,id)
			INSERT INTO ai_slots(workspace_id,slot,uses_server,model,effort,enabled,default_level,auto_parts,consented_by,consented_at,updated_by,updated_at)
			SELECT workspace_id,'draft',true,'m','low',true,'off','{}',id,now(),id,now() FROM agent`, now.Add(48*time.Hour), now.Add(-48*time.Hour))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	preview := serverconfig.NewPreview(db)

	if count, err := preview.LockedWithBilling(ctx, now); err != nil || count != 0 {
		t.Errorf("locked with billing = %d %v, want 0", count, err)
	}
	if count, err := preview.ServerAIWorkspaces(ctx); err != nil || count != 0 {
		t.Errorf("workspaces on the server's AI = %d %v, want 0", count, err)
	}
}
