package domain_test

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// The apply route fills a saved reply's variables exactly as the web app's reply box does: both read
// the same cases (web/src/lib/saved-reply-variables.test.ts reads this file too).
func TestSavedReplyVariablesAreFilledAsTheReplyBoxFillsThem(t *testing.T) {
	raw, err := os.ReadFile("testdata/saved-reply-variables.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Render []struct {
			Body         string `json:"body"`
			CustomerName string `json:"customer_name"`
			AgentName    string `json:"agent_name"`
			Want         string `json:"want"`
		} `json:"render"`
		Signature []struct {
			DisplayName string `json:"display_name"`
			Email       string `json:"email"`
			Want        string `json:"want"`
		} `json:"signature"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Render) == 0 || len(cases.Signature) == 0 {
		t.Fatal("no cases read")
	}
	for _, c := range cases.Render {
		if got := domain.RenderSavedReply(c.Body, c.CustomerName, c.AgentName); got != c.Want {
			t.Errorf("RenderSavedReply(%q, %q, %q) = %q, want %q", c.Body, c.CustomerName, c.AgentName, got, c.Want)
		}
	}
	for _, c := range cases.Signature {
		if got := domain.AgentSignatureName(c.DisplayName, c.Email); got != c.Want {
			t.Errorf("AgentSignatureName(%q, %q) = %q, want %q", c.DisplayName, c.Email, got, c.Want)
		}
	}
}

func TestSavedReplyActionsAreCheckedBeforeTheyAreStored(t *testing.T) {
	status, spam := "resolved", "spam"
	tag := "0F8FAD5B-D9CB-469F-A165-70867728950E"
	other := "7c9e6679-7425-40de-944b-e07fc1f90ae7"
	for name, c := range map[string]struct {
		actions domain.SavedReplyActions
		ok      bool
	}{
		"plain":          {domain.SavedReplyActions{}, true},
		"status":         {domain.SavedReplyActions{Status: &status}, true},
		"spam refused":   {domain.SavedReplyActions{Status: &spam}, false},
		"tag twice":      {domain.SavedReplyActions{AddTagIDs: []string{tag, tag}}, false},
		"add and remove": {domain.SavedReplyActions{AddTagIDs: []string{tag}, RemoveTagIDs: []string{other, tag}}, false},
		"not an id":      {domain.SavedReplyActions{RemoveTagIDs: []string{"billing"}}, false},
		"agent not id":   {domain.SavedReplyActions{Assignee: &domain.SavedReplyAssignee{AgentID: "ben"}}, false},
		"too many tags":  {domain.SavedReplyActions{AddTagIDs: manyIDs(21)}, false},
		"twenty tags":    {domain.SavedReplyActions{AddTagIDs: manyIDs(20)}, true},
	} {
		err := domain.CheckSavedReplyActions(&c.actions)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok %v", name, err, c.ok)
		}
	}
	var assignee domain.SavedReplyAssignee
	for _, raw := range []string{`"someone"`, `{"agent_id":""}`, `{"agent_id":"x","name":"y"}`, `3`} {
		if err := json.Unmarshal([]byte(raw), &assignee); err == nil {
			t.Errorf("assignee %s read without error", raw)
		}
	}
	for _, raw := range []string{`"me"`, `"nobody"`, `{"agent_id":"` + other + `"}`} {
		if err := json.Unmarshal([]byte(raw), &assignee); err != nil {
			t.Errorf("assignee %s: %v", raw, err)
		}
		back, _ := json.Marshal(assignee)
		if string(back) != raw {
			t.Errorf("assignee %s written back as %s", raw, back)
		}
	}
}

func manyIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
	}
	return ids
}
