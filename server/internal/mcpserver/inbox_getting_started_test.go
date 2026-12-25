package mcpserver_test

import (
	"strings"
	"testing"
)

// A new workspace has nothing in its inbox until the team's mail reaches it. An AI app that only lists
// the inbox sees an empty list and stops, so the answer itself names the step that opens a first
// conversation.
func TestEmptyWorkspaceInboxSearchNamesTheFirstStep(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Brand New Desk", "admin@brand-new.example.com")
	session := e.connect(w.read, "")

	// An order leaves nothing out, so a sorted list of an empty workspace says the same.
	for label, args := range map[string]map[string]any{"no arguments": nil, "sorted": {"sort": "waiting_longest", "limit": 5}} {
		out := e.ok(session, "colliedesk_inbox_search", args)
		if count := out["count"]; count != float64(0) {
			t.Fatalf("%s: count = %v, want 0", label, count)
		}
		next, _ := out["getting_started"].(string)
		for _, tool := range []string{"colliedesk_setup_progress_get", "colliedesk_email_channel_update", "colliedesk_email_test_message_send"} {
			if !strings.Contains(next, tool) {
				t.Errorf("%s: getting_started does not name %s: %q", label, tool, next)
			}
		}
	}
}

// An empty answer to a filter or a search says nothing about the workspace being new, and a workspace
// that has conversations is past the first step; neither gets the hint.
func TestInboxSearchGivesTheFirstStepOnlyToAnEmptyWorkspace(t *testing.T) {
	e := newEnv(t)
	empty := e.newWorkspace("Filtered Desk", "admin@filtered.example.com")
	filtered := e.ok(e.connect(empty.read, ""), "colliedesk_inbox_search", map[string]any{"q": "no-such-words"})
	if _, ok := filtered["getting_started"]; ok {
		t.Errorf("a search with no match got getting_started: %v", filtered)
	}

	f := seedInbox(t, e)
	session := e.connect(f.w.read, "")
	for label, args := range map[string]map[string]any{"all": nil, "no match": {"q": "no-such-words"}} {
		if out := e.ok(session, "colliedesk_inbox_search", args); out["getting_started"] != nil {
			t.Errorf("%s: a workspace with conversations got getting_started: %v", label, out["getting_started"])
		}
	}
}

// The hint is offered with and without an email channel, and the test email needs one. Followed from either
// state, the steps it names must end in a first conversation.
func TestTheFirstStepOfAnEmptyWorkspaceWorksFromTheStateItIsOfferedIn(t *testing.T) {
	e := newEnv(t)
	for name, connected := range map[string]bool{"no email channel": false, "email channel connected": true} {
		t.Run(name, func(t *testing.T) {
			e := e.in(t)
			host := strings.ReplaceAll(name, " ", "-") + ".example.com"
			w := e.newWorkspace(name, "admin@"+host)
			session := e.connect(w.adminTier, "")
			if connected {
				e.ok(session, "colliedesk_email_channel_update", map[string]any{"support_address": "support@" + host})
			}

			next, _ := e.ok(session, "colliedesk_inbox_search", nil)["getting_started"].(string)
			condition := "while the email step of the setup is none, connect one first with colliedesk_email_channel_update"
			if !strings.Contains(next, condition) {
				t.Fatalf("getting_started does not say %q: %q", condition, next)
			}
			setup := e.ok(session, "colliedesk_setup_progress_get", nil)
			state := ""
			for _, step := range at(t, setup, "steps").([]any) {
				if at(t, step, "key") == "email" {
					state = at(t, step, "state").(string)
				}
			}
			if (state == "none") == connected {
				t.Fatalf("the email step is %q with connected=%v: the condition in getting_started is wrong", state, connected)
			}
			if state == "none" {
				e.fails(session, "colliedesk_email_test_message_send", nil)
				e.ok(session, "colliedesk_email_channel_update", map[string]any{"support_address": "support@" + host})
			}
			sent := e.ok(session, "colliedesk_email_test_message_send", nil)

			inbox := e.ok(session, "colliedesk_inbox_search", nil)
			if got := conversationIDs(t, inbox); len(got) != 1 || got[0] != sent["conversation_id"] {
				t.Errorf("inbox after the test email = %v, want only %v", got, sent["conversation_id"])
			}
			if inbox["getting_started"] != nil {
				t.Errorf("getting_started is still there after the first conversation: %v", inbox["getting_started"])
			}
		})
	}
}

// An unfiltered list leaves spam out, so a workspace whose conversations are all in Spam answers an empty
// page too. It is not new: the answer says where its conversations are, and the calls it names reach them.
func TestAnInboxWithOnlySpamIsNotCalledAWorkspaceWithoutConversations(t *testing.T) {
	e := newEnv(t)
	f := seedInbox(t, e)
	session := e.connect(f.w.draft, "")
	all := []string{f.c1, f.c2, f.c3}
	e.ok(session, "colliedesk_conversations_spam", map[string]any{"conversation_ids": all, "spam": true})

	out := e.ok(session, "colliedesk_inbox_search", nil)
	if out["count"] != float64(0) {
		t.Fatalf("count = %v, want 0: an unfiltered list leaves spam out", out["count"])
	}
	next, _ := out["getting_started"].(string)
	if strings.Contains(next, "no conversations yet") || strings.Contains(next, "colliedesk_email_test_message_send") {
		t.Errorf("a workspace with conversations in Spam is called new: %q", next)
	}
	for _, want := range []string{"Spam", "status spam", "colliedesk_conversations_spam"} {
		if !strings.Contains(next, want) {
			t.Errorf("getting_started does not mention %q: %q", want, next)
		}
	}
	if spam := e.ok(session, "colliedesk_inbox_search", map[string]any{"status": "spam"}); spam["count"] != float64(len(all)) || spam["getting_started"] != nil {
		t.Errorf("the Spam list = %v, want its %d conversations and no hint", spam, len(all))
	}

	// Another workspace's spam says nothing about this one.
	empty := e.newWorkspace("Empty Next To Spam", "admin@next-to-spam.example.com")
	if next, _ := e.ok(e.connect(empty.read, ""), "colliedesk_inbox_search", nil)["getting_started"].(string); !strings.Contains(next, "no conversations yet") {
		t.Errorf("an empty workspace next to one with spam: %q", next)
	}
}
