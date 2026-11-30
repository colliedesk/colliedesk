package httpapi_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// helpChatSetupBudget bounds the read of Settings → Help chat: the page opens on it.
const helpChatSetupBudget = 100 * time.Millisecond

// TestHelpChatSetupReadLatencyBudget holds GET /api/v1/help-chat to 100 ms p95 on the knowledge base
// budget's fixture (1,000 published articles): the help center, the AI it would answer with, how many
// articles it answers from and the two read most, which it counts as the chat reads them.
func TestHelpChatSetupReadLatencyBudget(t *testing.T) {
	_, pool, token, _ := sharedKBBudget(t)
	api, _, _, _ := testAPIOnPool(t, pool, func(config *httpapi.Config) { config.AI.Server = chatServerProvider() })
	var setup helpChatSetupView
	kbCall(t, api, http.MethodGet, "/api/v1/help-chat", nil, token, http.StatusOK, &setup)
	if setup.Articles < 1000 || len(setup.Defaults.Suggestions) != 2 {
		t.Fatalf("fixture setup: %d articles, suggestions %v", setup.Articles, setup.Defaults.Suggestions)
	}
	took := bestOf(3, helpChatSetupBudget, func() time.Duration {
		durations := make([]time.Duration, 0, 30)
		for range 30 {
			started := time.Now()
			if response := request(t, api, http.MethodGet, "/api/v1/help-chat", nil, token, nil); response.Code != http.StatusOK {
				t.Fatalf("status=%d", response.Code)
			}
			durations = append(durations, time.Since(started))
		}
		return p95(durations)
	})
	t.Logf("GET /api/v1/help-chat p95=%s", took)
	if took > helpChatSetupBudget {
		t.Errorf("GET /api/v1/help-chat p95 %s exceeds %s", took, helpChatSetupBudget)
	}
}
