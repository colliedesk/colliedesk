package httpapi_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// Results counts the requests avoided per calendar day and week in the workspace's timezone and per
// article, beside the views and conversations, without changing the self-service score; the article's
// stats count the same; another workspace's are never counted.
func TestResultsCountRequestsAvoidedPerWeekAndArticle(t *testing.T) {
	now := time.Date(2026, 11, 19, 15, 0, 0, 0, time.UTC) // Thursday 10:00 in New York
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) { config.Now = func() time.Time { return now } })
	admin := createSession(t, api, service, "Avoided Desk", "admin@avoided.example.com")
	other := createSession(t, api, service, "Other Avoided Desk", "admin@other-avoided.example.com")
	workspace, otherWorkspace := workspaceID(t, api, admin), workspaceID(t, api, other)
	seedSQL(t, pool, `UPDATE workspaces SET timezone='America/New_York' WHERE id=$1`, workspace)
	enableHelpCenter(t, api, admin, "Avoided help", true)
	enableHelpCenter(t, api, other, "Other help", true)
	collection := kbCollection(t, api, admin, map[string]any{"name": "Guides"})
	refund := kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Refund a charge", "status": "published", "body_md": "Press refund."})
	wifi := kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Join the wifi", "status": "published", "body_md": "Pick the network."})
	otherCollection := kbCollection(t, api, other, map[string]any{"name": "Guides"})
	elsewhere := kbArticle(t, api, other, map[string]any{"collection_id": otherCollection.ID, "title": "Elsewhere", "status": "published", "body_md": "Not here."})

	n := 0
	avoid := func(workspace, article, via, at string) {
		n++
		nonce := sha256.Sum256([]byte(fmt.Sprint("nonce ", n)))
		seedSQL(t, pool, `INSERT INTO kb_requests_avoided(workspace_id,nonce_hash,kb_article_id,help_center_id,via,created_at)
			VALUES($1,$2,$3,primary_help_center_id($1),$4,$5)`, workspace, nonce[:], article, via, at)
	}
	// Monday and Tuesday of this week, Thursday 23:30 New York (Friday in UTC, still today here),
	// Sunday 22:00 New York (the week before, though Monday in UTC), and one 40 days ago.
	avoid(workspace, refund.ID, "request_form", "2026-11-16T15:00:00Z")
	avoid(workspace, refund.ID, "web_form", "2026-11-17T15:00:00Z")
	avoid(workspace, wifi.ID, "request_form", "2026-11-20T04:30:00Z")
	avoid(workspace, refund.ID, "request_form", "2026-11-16T03:00:00Z")
	avoid(workspace, wifi.ID, "web_form", "2026-10-10T15:00:00Z")
	avoid(otherWorkspace, elsewhere.ID, "request_form", "2026-11-17T15:00:00Z")

	var page struct {
		HelpCenter struct {
			Windows map[string]struct {
				RequestsAvoided int64    `json:"requests_avoided"`
				Score           *float64 `json:"score"`
				Weeks           []struct {
					FirstDay        string `json:"first_day"`
					RequestsAvoided int64  `json:"requests_avoided"`
				} `json:"weeks"`
				Days []struct {
					Day             string `json:"day"`
					RequestsAvoided int64  `json:"requests_avoided"`
				} `json:"days"`
				Articles []struct {
					Title           string `json:"title"`
					RequestsAvoided int64  `json:"requests_avoided"`
				} `json:"articles"`
			} `json:"windows"`
		} `json:"help_center"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/results", nil, admin, nil), &page)
	week, month := page.HelpCenter.Windows["7d"], page.HelpCenter.Windows["30d"]
	if month.RequestsAvoided != 4 || week.RequestsAvoided != 4 {
		t.Fatalf("requests avoided: 30 days %d, 7 days %d; want 4 and 4", month.RequestsAvoided, week.RequestsAvoided)
	}
	if month.Score != nil {
		t.Fatalf("requests avoided changed the self-service score: %v", *month.Score)
	}
	weeks := map[string]int64{}
	for _, w := range month.Weeks {
		weeks[w.FirstDay] = w.RequestsAvoided
	}
	if weeks["2026-11-16"] != 3 || weeks["2026-11-09"] != 1 {
		t.Fatalf("requests avoided per week = %v, want 3 this week and 1 the week before", weeks)
	}
	days := map[string]int64{}
	for _, d := range month.Days {
		days[d.Day] = d.RequestsAvoided
	}
	if days["2026-11-15"] != 1 || days["2026-11-16"] != 1 || days["2026-11-17"] != 1 || days["2026-11-19"] != 1 {
		t.Fatalf("requests avoided per day = %v", days)
	}
	articles := map[string]int64{}
	for _, a := range month.Articles {
		articles[a.Title] = a.RequestsAvoided
	}
	if articles["Refund a charge"] != 3 || articles["Join the wifi"] != 1 || len(articles) != 2 {
		t.Fatalf("requests avoided per article = %v, want Refund 3 and wifi 1 (an article with only avoided requests listed too)", articles)
	}

	var stats struct {
		RequestsAvoided int64 `json:"requests_avoided"`
		Days            []struct {
			Day             string `json:"day"`
			RequestsAvoided int64  `json:"requests_avoided"`
		} `json:"days"`
	}
	decode(t, request(t, api, http.MethodGet, "/api/v1/kb/articles/"+refund.ID+"/stats", nil, admin, nil), &stats)
	if stats.RequestsAvoided != 3 {
		t.Fatalf("the article's stats count %d requests avoided, want 3", stats.RequestsAvoided)
	}
	if response := request(t, api, http.MethodGet, "/api/v1/kb/articles/"+refund.ID+"/stats", nil, other, nil); response.Code != http.StatusNotFound {
		t.Fatalf("another workspace read the article's stats: %d", response.Code)
	}
}
