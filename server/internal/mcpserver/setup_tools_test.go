package mcpserver_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/mcpserver"
)

// An agent reads the whole setup in one call: every step by its name, and the reply targets presets with the
// one that fits, ready for colliedesk_response_targets_set.
func TestSetupProgressToolNamesEveryStepAndOffersTheReplyTargetsPresets(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Setup Tool Desk", "admin@setup-tool.example.com")
	session := e.connect(w.read, "")
	out := e.ok(session, "colliedesk_setup_progress_get", nil)
	var keys, names []string
	for _, step := range out["steps"].([]any) {
		keys = append(keys, at(t, step, "key").(string))
		names = append(names, at(t, step, "name").(string))
	}
	if want := []string{"email", "import", "ai_drafts", "reply_targets", "agent", "invite", "saved_replies", "tags", "first_reply"}; !slices.Equal(keys, want) {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	if want := []string{"Receive customer email", "Import your history", "Turn on AI drafts", "Set reply targets", "Connect your AI agent", "Invite your team", "Add a saved reply", "Add reason tags", "Answer your first email"}; !slices.Equal(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	// The agent asking holds a token: the workspace has an AI agent connected.
	if state := at(t, out, "steps", 4, "state"); state != "connected" {
		t.Fatalf("agent step state = %v, want connected", state)
	}
	// A read token may not change the targets: no suggestion is read for it. The Admin tier gets one, with the
	// hours a preset applies with.
	if out["reply_target_suggestion"] != nil {
		t.Fatalf("read token suggestion = %v, want null", out["reply_target_suggestion"])
	}
	admin := e.ok(e.connect(w.adminTier, ""), "colliedesk_setup_progress_get", nil)
	if at(t, admin, "reply_target_suggestion", "preset") != "same_day" || at(t, admin, "reply_target_suggestion", "basis") != "no_history" {
		t.Fatalf("suggestion = %v", admin["reply_target_suggestion"])
	}
	if at(t, admin, "reply_target_hours", "kept") != false || at(t, admin, "reply_target_hours", "day_minutes") != float64(540) ||
		at(t, admin, "reply_target_hours", "hours", 0, "from") != "09:00" {
		t.Fatalf("hours = %v", admin["reply_target_hours"])
	}
	if at(t, out, "reply_target_presets", 1, "name") != "Same day" || at(t, out, "reply_target_presets", 1, "targets", "normal", "first_response_minutes") != float64(480) {
		t.Fatalf("presets = %v", out["reply_target_presets"])
	}
}

// The description says how to finish each new step in one call: which slot source to send, and which hours.
func TestSetupProgressToolSaysHowToTurnOnDraftsAndWhichHoursToKeep(t *testing.T) {
	for _, spec := range mcpserver.Catalog() {
		if spec.Name != "colliedesk_setup_progress_get" {
			continue
		}
		for _, want := range []string{"source server", "source provider with provider_id", "reply_target_hours", "kept", "agent (none, connected)"} {
			if !strings.Contains(spec.Description, want) {
				t.Errorf("description lacks %q: %s", want, spec.Description)
			}
		}
		return
	}
	t.Fatal("colliedesk_setup_progress_get is not in the catalog")
}

// An AI agent records the About your team answers, reads the plan they shape, dismisses a step and brings it
// back, and turns the trial emails off, in one call each (#242).
func TestSetupPlanToolsAnswerDismissAndTrialEmails(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Plan Tool Desk", "admin@plan-tool.example.com")
	other := e.newWorkspace("Other Plan Desk", "admin@other-plan.example.com")
	admin := e.connect(w.adminTier, "")
	answers := e.ok(admin, "colliedesk_onboarding_answers_set", map[string]any{"agent_count": 5, "current_tool": "freshdesk", "renewal_month": "2026-12"})
	if answers["agent_count"] != float64(5) || answers["current_tool"] != "freshdesk" || answers["answered_at"] == nil {
		t.Fatalf("answers = %v", answers)
	}
	plan := e.ok(admin, "colliedesk_setup_progress_get", nil)
	if summary, _ := plan["summary"].(string); !strings.HasPrefix(summary, "5 agents, moving from Freshdesk, renewal in December") {
		t.Fatalf("summary = %v", plan["summary"])
	}
	if got := fmt.Sprint(plan["plan"]); got != "[email import invite saved_replies tags first_reply]" {
		t.Fatalf("plan = %s", got)
	}
	dismissed := e.ok(admin, "colliedesk_setup_step_dismiss", map[string]any{"step": "tags", "dismissed": true})
	if status := stepStatus(t, dismissed, "tags"); status != "dismissed" {
		t.Fatalf("tags after dismiss = %s", status)
	}
	if status := stepStatus(t, e.ok(e.connect(other.adminTier, ""), "colliedesk_setup_progress_get", nil), "tags"); status != "not_started" {
		t.Fatalf("another workspace's tags = %s", status)
	}
	restored := e.ok(admin, "colliedesk_setup_step_dismiss", map[string]any{"step": "tags", "dismissed": false})
	if status := stepStatus(t, restored, "tags"); status != "not_started" {
		t.Fatalf("tags after bring back = %s", status)
	}
	if out := e.ok(admin, "colliedesk_my_settings_set", map[string]any{"trial_emails": false}); out["trial_emails"] != false {
		t.Fatalf("trial emails = %v", out)
	}
	// A read token may not change the team's answers.
	e.refused(e.connect(w.read, ""), "colliedesk_onboarding_answers_set", map[string]any{"agent_count": 2})
}

func stepStatus(t *testing.T, progress map[string]any, key string) string {
	t.Helper()
	for _, step := range progress["steps"].([]any) {
		if step.(map[string]any)["key"] == key {
			return step.(map[string]any)["status"].(string)
		}
	}
	t.Fatalf("no step %s", key)
	return ""
}
