package httpapi_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestHelpCenterRequestSuggestionsLatencyBudget holds the articles suggested while a customer writes a
// request to the inbox budget at the article cap (the shared fixture of TestHelpCenterPagesLatencyBudget:
// two workspaces of domain.MaxKBArticles articles, half published, 20 of them 100,000 characters long,
// French translations of every one): a web form's suggestions for a subject and a long message, in the
// primary language and in French, words that match nothing, and Before you send, the help center's
// Submit a request answered with its suggestions, HTML included.
func TestHelpCenterRequestSuggestionsLatencyBudget(t *testing.T) {
	_, pool, token, slug := sharedKBBudget(t)
	api, _, _, _ := testAPIOnPool(t, pool, mailingConfig)
	site := helpCenterSite(api)
	shop := "https://shop.budget.example"
	var form struct {
		ChannelID string `json:"channel_id"`
	}
	kbCall(t, api, http.MethodPut, "/api/v1/channels/web-form", map[string]any{"enabled": true, "allowed_origins": []string{shop}}, token, http.StatusOK, &form)
	turnRequestsOn(t, api, token)
	t.Cleanup(func() {
		kbCall(t, api, http.MethodPut, "/api/v1/channels/web-form", map[string]any{"enabled": false, "allowed_origins": []string{shop}}, token, http.StatusOK, nil)
		kbCall(t, api, http.MethodPut, "/api/v1/help-center", map[string]any{"enabled": true, "title": "KB Budget A", "locale": "en", "request_form": false}, token, http.StatusOK, nil)
	})
	word := queryString(t, pool, `SELECT substr(md5('1234'),1,6)`)
	other := queryString(t, pool, `SELECT substr(md5('777'),1,5)`)
	message := strings.Repeat("I tried everything in the settings and it still does not work for our team. ", 60) + word + " " + other
	path := "/api/v1/public/web-forms/" + form.ChannelID + "/suggestions"
	bodies := map[string]string{
		"web form":          fmt.Sprintf(`{"subject":"Article 1998 %s","message":%q}`, word, message),
		"web form french":   fmt.Sprintf(`{"subject":"Article fr 1998 %s","message":%q,"locale":"fr"}`, word, message),
		"web form no match": `{"subject":"Zzzzqqqq xxxyyy","message":"Qqqqzzzz wwwvvv uuuttt sssrrr."}`,
	}
	for name, body := range bodies {
		durations := make([]time.Duration, 30)
		for index := range durations {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", shop)
			req.RemoteAddr = fmt.Sprintf("198.51.100.%d:4242", index+1)
			started := time.Now()
			response := serve(api, req)
			durations[index] = time.Since(started)
			if response.Code != http.StatusOK {
				t.Fatalf("%s: %d %.300s", name, response.Code, response.Body.String())
			}
			if index == 0 && name != "web form no match" && !strings.Contains(response.Body.String(), `"number"`) {
				t.Fatalf("%s suggests nothing on the budget fixture: %.300s", name, response.Body.String())
			}
		}
		sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
		p95 := durations[(len(durations)*95+99)/100-1]
		t.Logf("request suggestions %s p95=%s", name, p95)
		if p95 > inboxLatencyBudget {
			t.Errorf("request suggestions %s p95 %s exceeds %s", name, p95, inboxLatencyBudget)
		}
	}

	request := [][2]string{{"email", "jane@example.com"}, {"subject", "Article 1998 " + word}, {"description", message}}
	durations := make([]time.Duration, 30)
	for index := range durations {
		started := time.Now()
		response := postRequestPage(site, "/help/"+slug+"/requests/new", request, nil, browserAgent, fmt.Sprintf("198.51.100.%d", index+1))
		durations[index] = time.Since(started)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Before you send") {
			t.Fatalf("Before you send on the budget fixture: %d %.300s", response.Code, response.Body.String())
		}
	}
	sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
	p95 := durations[(len(durations)*95+99)/100-1]
	t.Logf("request suggestions before you send p95=%s", p95)
	if p95 > inboxLatencyBudget {
		t.Errorf("Before you send p95 %s exceeds %s", p95, inboxLatencyBudget)
	}
}
