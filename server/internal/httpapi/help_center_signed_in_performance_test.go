package httpapi_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// TestHelpCenterSignedInPagesLatencyBudget holds the pages of a visitor signed in to My requests to the
// same budget as TestHelpCenterPagesLatencyBudget, on the same fixture: each request checks the session
// (and that its address is still a customer's) before it reads, and the pages read the shown views with
// app.help_center_signed_in on. The budget is never loosened for it.
func TestHelpCenterSignedInPagesLatencyBudget(t *testing.T) {
	_, pool, _, slug := sharedKBBudget(t)
	storage, err := attachments.NewLocalDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	api, _, _, _ := testAPIOnPool(t, pool, func(config *httpapi.Config) { config.Attachments = storage })
	ctx := context.Background()
	workspaceID := queryString(t, pool, `SELECT id::text FROM workspaces WHERE slug=$1`, slug)
	helpCenterID := queryString(t, pool, `SELECT primary_help_center_id($1)::text`, workspaceID)
	token, hash, err := store.HelpCenterRequestToken()
	if err != nil {
		t.Fatal(err)
	}
	var channel, contact string
	if err := pool.QueryRow(ctx, `INSERT INTO channels(workspace_id,type,name,enabled,help_center_id) VALUES($1,'help_center_request','Budget requests',true,$2)
		RETURNING id::text`, workspaceID, helpCenterID).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO contacts(workspace_id,name,email) VALUES($1,'Budget reader','reader@budget.example') RETURNING id::text`,
		workspaceID).Scan(&contact); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO help_center_request_sessions(workspace_id,help_center_id,email,kind,token_hash,locale,page_address,site_title,expires_at)
		VALUES($1,$2,'reader@budget.example','session',$3,'en','https://budget.example/help','Budget',now()+interval '1 day')`, workspaceID, helpCenterID, hash); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, statement := range []string{`DELETE FROM help_center_request_sessions WHERE workspace_id=$1 AND email='reader@budget.example'`,
			`DELETE FROM channels WHERE workspace_id=$1 AND type='help_center_request'`, `DELETE FROM contacts WHERE workspace_id=$1 AND email='reader@budget.example'`} {
			if _, err := pool.Exec(context.Background(), statement, workspaceID); err != nil {
				t.Errorf("%s: %v", statement, err)
			}
		}
	})
	sum := sha256.Sum256([]byte(helpCenterID))
	// The test origin is https and the help center is below /help/<slug>: a __Secure- cookie.
	cookie := "__Secure-cd_requests_" + hex.EncodeToString(sum[:4]) + "=" + token
	site := helpCenterSite(api)
	signedIn := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		request.Header.Set("Cookie", cookie)
		site.ServeHTTP(response, request)
	})
	base := "/help/" + slug
	if response := visit(signedIn, base+"/a/1000-article-1000", "198.51.100.9"); response.Result().Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("the budget visitor is not signed in: Cache-Control=%q", response.Result().Header.Get("Cache-Control"))
	}
	word := queryString(t, pool, `SELECT substr(md5('1234'),1,6)`)
	for name, path := range map[string]string{
		"home":            base,
		"collection":      base + "/c/budget",
		"collection last": base + fmt.Sprintf("/c/budget?page=%d", domain.MaxKBArticles/2/50),
		"article":         base + "/a/1000-article-1000",
		"article 100k":    base + "/a/2-article-2",
		"search":          base + "/search?q=" + word,
		"suggest":         base + "/search/suggest?q=" + word,
		"fr collection":   base + "/fr/c/budget",
		"fr article":      base + "/fr/a/1000-article-fr-1000",
	} {
		p95 := helpCenterP95(t, signedIn, path)
		t.Logf("signed-in help center %s p95=%s", name, p95)
		if p95 > inboxLatencyBudget {
			t.Errorf("signed-in help center %s p95 %s exceeds %s", name, p95, inboxLatencyBudget)
		}
	}
}
