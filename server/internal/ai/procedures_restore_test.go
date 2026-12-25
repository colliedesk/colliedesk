package ai_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
)

// restore-workspace.sh brings a workspace back with nothing running by itself: its procedures come
// back not live, for an admin to turn on again. The block it runs on the restored copy runs here
// (tests/upgrade-test.sh runs the whole script).
func TestARestoredWorkspaceHasNoLiveProcedure(t *testing.T) {
	script, err := os.ReadFile("../../../restore-workspace.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, block, found := strings.Cut(string(script), "\nDO \\$\\$\n")
	block, _, ends := strings.Cut(block, "\n\\$\\$;\n")
	if !found || !ends {
		t.Fatal("restore-workspace.sh has no DO block to run on the restored copy")
	}
	l := newProcedureEnv(t)
	mine := l.live(t, refunds)
	yes := true
	theirs, err := l.service.CreateProcedure(context.Background(), l.b.id, l.actor(l.b), ai.ProcedureInput{Name: "B's", UseWhen: "Always.", Steps: "B's steps."})
	if err == nil {
		theirs, err = l.service.UpdateProcedure(context.Background(), l.b.id, l.actor(l.b), theirs.ID, ai.ProcedureEdit{Seen: theirs.UpdatedAt, Live: &yes})
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.pool.Exec(context.Background(), "DO $$\n"+strings.ReplaceAll(block, "$wid", l.a.id)+"\n$$;"); err != nil {
		t.Fatal(err)
	}
	live := func(id string) bool {
		return l.count(t, `SELECT count(*) FROM ai_procedures WHERE id=$1 AND live_version IS NOT NULL`, id) == 1
	}
	if live(mine.ID) || !live(theirs.ID) {
		t.Fatalf("after the restore: the restored workspace's live=%v, another's live=%v", live(mine.ID), live(theirs.ID))
	}
}
