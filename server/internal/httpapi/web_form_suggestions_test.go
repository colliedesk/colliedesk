package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// postFormPage posts JSON to a web form page's route as a browser on origin does.
func postFormPage(api http.Handler, path, body, origin, agent string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	if agent != "" {
		req.Header.Set("User-Agent", agent)
	}
	return serve(api, req)
}

type webFormSuggestions struct {
	Articles []struct {
		Number     int64  `json:"number"`
		Title      string `json:"title"`
		Collection string `json:"collection"`
		Excerpt    string `json:"excerpt"`
		URL        string `json:"url"`
	} `json:"articles"`
	Token       *string `json:"token"`
	HelpChatURL *string `json:"help_chat_url"`
}

// A web form's page asks for the articles that may answer what a visitor writes: up to three of the
// primary help center's articles everyone may read, linked on it, never stored or cached, and readable
// only from the form's own origins. "This answered my question" counts once per list, never from the
// app (the team trying the form) nor for a bot; the request sent after all takes it back. A list of one
// workspace's form counts nothing on another's, and a form that turned suggestions off answers none.
func TestWebFormSuggestionsCORSAndCrossWorkspace(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, nil)
	alpha := createSession(t, api, service, "Alpha Suggest", "admin@alpha-suggest.example.com")
	bravo := createSession(t, api, service, "Bravo Suggest", "admin@bravo-suggest.example.com")
	shop := "https://shop.example.com"
	forms := map[string]formChannel{}
	for name, admin := range map[string]string{"alpha": alpha, "bravo": bravo} {
		connectEmail(t, api, admin, "support@"+name+"-suggest.example.com")
		enableHelpCenter(t, api, admin, name+" help", true)
		billing := kbCollection(t, api, admin, map[string]any{"name": "Billing"})
		kbArticle(t, api, admin, map[string]any{"collection_id": billing.ID, "title": "Refund a duplicate charge " + name, "status": "published",
			"body_md": "Open the invoice and press refund for the duplicate charge."})
		forms[name] = addWebForm(t, api, admin, "Contact form", []string{shop})
	}
	staff := kbCollection(t, api, alpha, map[string]any{"name": "Staff", "visibility": "agents"})
	kbArticle(t, api, alpha, map[string]any{"collection_id": staff.ID, "title": "Refund duplicate charge override", "status": "published", "body_md": "Refund duplicate charge."})
	path := func(name, route string) string { return "/api/v1/public/web-forms/" + forms[name].ID + "/" + route }
	ask := func(name, body, origin string) (webFormSuggestions, *httptest.ResponseRecorder) {
		t.Helper()
		response := postFormPage(api, path(name, "suggestions"), body, origin, "")
		if response.Code != http.StatusOK {
			t.Fatalf("suggestions of %s: %d %s", name, response.Code, response.Body.String())
		}
		var answer webFormSuggestions
		if err := json.Unmarshal(response.Body.Bytes(), &answer); err != nil {
			t.Fatal(err)
		}
		return answer, response
	}
	avoided := func(workspace string) string {
		return queryString(t, pool, `SELECT count(*)::text FROM kb_requests_avoided WHERE workspace_id=$1`, workspace)
	}
	words := `{"subject":"Charged twice","message":"Please refund the duplicate charge on my card."}`

	answer, response := ask("alpha", words, shop)
	if len(answer.Articles) != 1 || answer.Articles[0].Title != "Refund a duplicate charge alpha" || answer.Token == nil || answer.HelpChatURL != nil {
		t.Fatalf("alpha's suggestions = %+v", answer)
	}
	if !strings.HasPrefix(answer.Articles[0].URL, "http") || !strings.Contains(answer.Articles[0].URL, fmt.Sprintf("/a/%d-", answer.Articles[0].Number)) ||
		answer.Articles[0].Collection != "Billing" || answer.Articles[0].Excerpt == "" {
		t.Fatalf("the suggestion's link, collection or excerpt: %+v", answer.Articles[0])
	}
	if response.Header().Get("Access-Control-Allow-Origin") != shop || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("CORS %q, Cache-Control %q", response.Header().Get("Access-Control-Allow-Origin"), response.Header().Get("Cache-Control"))
	}
	if _, other := ask("alpha", words, "https://evil.example"); other.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("an origin the form does not list may read the suggestions")
	}
	if short, _ := ask("alpha", `{"subject":"Refund"}`, shop); len(short.Articles) != 0 || short.Token != nil {
		t.Fatalf("fewer than 12 characters suggest %+v", short)
	}
	if response := postFormPage(api, "/api/v1/public/web-forms/00000000-0000-4000-8000-000000000000/suggestions", words, shop, ""); response.Code != http.StatusNotFound {
		t.Fatalf("an unknown form: %d, want 404", response.Code)
	}

	press := func(name, token string, number int64, origin, agent string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"token": token, "article": number})
		return postFormPage(api, path(name, "avoided"), string(body), origin, agent)
	}
	token, number := *answer.Token, answer.Articles[0].Number
	for range 2 {
		if response := press("alpha", token, number, shop, browserAgent); response.Code != http.StatusNoContent {
			t.Fatalf("avoided: %d %s", response.Code, response.Body.String())
		}
	}
	workspaceA := workspaceID(t, api, alpha)
	if got := avoided(workspaceA); got != "1" {
		t.Fatalf("two presses of one list counted %s, want 1", got)
	}
	if response := press("alpha", token, number+100, shop, browserAgent); response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "invalid_suggestion_token") {
		t.Fatalf("an article the list did not show: %d %s", response.Code, response.Body.String())
	}
	// Another workspace's form refuses the token; nothing counts there.
	if response := press("bravo", token, number, shop, browserAgent); response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("alpha's token on bravo's form: %d, want 422", response.Code)
	}
	if got := avoided(workspaceID(t, api, bravo)); got != "0" {
		t.Fatalf("bravo counted %s", got)
	}
	// The team trying the form from the app, and a bot, count nothing.
	fresh, _ := ask("alpha", words, shop)
	press("alpha", *fresh.Token, number, testOrigin, browserAgent)
	press("alpha", *fresh.Token, number, shop, "curl/8.6.0")
	if got := avoided(workspaceA); got != "1" {
		t.Fatalf("the team's or a bot's press counted: %s", got)
	}

	// Sent after all: the request goes and the list's count is taken back.
	sent := postFormPage(api, path("alpha", "")[:len(path("alpha", ""))-1], `{"email":"jane@example.com","message":"Refund please","suggestion_token":`+fmt.Sprintf("%q", token)+`}`, shop, browserAgent)
	if sent.Code != http.StatusAccepted {
		t.Fatalf("submit: %d %s", sent.Code, sent.Body.String())
	}
	if got := avoided(workspaceA); got != "0" {
		t.Fatalf("a request sent after all left %s requests avoided", got)
	}

	// Turned off, the form suggests nothing.
	if response := request(t, api, http.MethodPatch, "/api/v1/channels/"+forms["alpha"].ID, map[string]any{"config": map[string]any{"request_suggestions": false}}, alpha, nil); response.Code != http.StatusOK {
		t.Fatalf("turn suggestions off: %d %s", response.Code, response.Body.String())
	}
	if off, _ := ask("alpha", words, shop); len(off.Articles) != 0 {
		t.Fatalf("a form with suggestions off suggested %+v", off)
	}
	var channel struct {
		Config struct {
			RequestSuggestions bool     `json:"request_suggestions"`
			AllowedOrigins     []string `json:"allowed_origins"`
		} `json:"config"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/channels/"+forms["alpha"].ID, nil, alpha, nil), &channel)
	if channel.Config.RequestSuggestions || len(channel.Config.AllowedOrigins) != 1 {
		t.Fatalf("the form after turning suggestions off: %+v (its origins must stay)", channel.Config)
	}
}
