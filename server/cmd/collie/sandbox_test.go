package main

import (
	"context"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/auth"
)

func TestSandboxCommands(t *testing.T) {
	env := newTrialEnv(t, "Shell Desk")
	t.Setenv("ATTACHMENTS_DIR", t.TempDir())
	const admin = "admin@shelldesk.example.com"

	if _, err := env.run("sandbox", "open", "--workspace", "shell-desk", "--email", admin); err == nil || !strings.Contains(err.Error(), "sandbox create") {
		t.Fatalf("open before create: %v", err)
	}
	printed := env.mustRun("sandbox", "create", "--workspace", "shell-desk")
	if !strings.Contains(printed, "shell-desk-sandbox") {
		t.Fatalf("create printed %q", printed)
	}
	if again := env.mustRun("sandbox", "create", "--workspace", "shell-desk"); !strings.Contains(again, "already") {
		t.Errorf("create again printed %q", again)
	}
	link := strings.TrimSpace(env.mustRun("sandbox", "open", "--workspace", "shell-desk", "--email", admin))
	_, token, found := strings.Cut(link, "/sign-in#handoff=")
	if !found {
		t.Fatalf("open printed %q", link)
	}
	redeemed, err := auth.New(env.pool, trialTestOrigin).Redeem(context.Background(), token, "", "", false)
	if err != nil || !redeemed.Workspace.Sandbox {
		t.Fatalf("redeem = %+v %v", redeemed.Workspace, err)
	}
	for name, args := range map[string][]string{
		"no email":           {"sandbox", "open", "--workspace", "shell-desk"},
		"the sandbox's slug": {"sandbox", "reset", "--workspace", "shell-desk-sandbox"},
		"delete unconfirmed": {"sandbox", "delete", "--workspace", "shell-desk"},
		"unknown verb":       {"sandbox", "close", "--workspace", "shell-desk"},
	} {
		if _, err := env.run(args...); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	env.mustRun("sandbox", "reset", "--workspace", "shell-desk")
	env.mustRun("sandbox", "delete", "--workspace", "shell-desk", "--yes")
	var left int
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*) FROM workspaces WHERE sandbox_of IS NOT NULL`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("sandboxes left = %d %v", left, err)
	}
	if printed := env.mustRun("sandbox", "delete", "--workspace", "shell-desk", "--yes"); !strings.Contains(printed, "no sandbox") {
		t.Errorf("delete again printed %q", printed)
	}
}
