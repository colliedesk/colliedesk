package httpapi_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/store"
)

// conversationSeedBatch is how many conversations a large fixture inserts per transaction: numbering one
// updates a row of its workspace, and each dead copy of that row slows the next until the transaction ends.
const conversationSeedBatch = 250

// TestHelpCenterRequestPagesLatencyBudget holds the request pages to the help center budget (100 ms
// p95, HTML included) on a busy workspace: 50,000 conversations of 5,000 contacts, the signed-in address
// with 200 of them (each with its own mail, some replied to, notes among them), one of 100 messages; and
// a second workspace where the same address has 200 more. It times Submit a request, the sign-in form, My
// requests' first and last page and the request of 100 messages.
func TestHelpCenterRequestPagesLatencyBudget(t *testing.T) {
	api, service, pool, _ := testAPIWithConfig(t, mailingConfig)
	site := helpCenterSite(api)
	ctx := context.Background()
	adminA := createSession(t, api, service, "Requests Budget", "admin@requests-budget.example.com")
	adminB := createSession(t, api, service, "Requests Budget Other", "admin@requests-budget-other.example.com")
	turnRequestsOn(t, api, adminA)
	turnRequestsOn(t, api, adminB)
	workspaceA, workspaceB := workspaceID(t, api, adminA), workspaceID(t, api, adminB)
	base := "/help/" + workspaceSlug(t, api, adminA)
	for _, seed := range []struct {
		workspace     string
		conversations int
	}{{workspaceA, 50000}, {workspaceB, 2000}} {
		if _, err := pool.Exec(ctx, `INSERT INTO contacts(workspace_id,name,email) SELECT $1,'Customer '||n,'customer'||n||'@budget.example' FROM generate_series(1,5000) n WHERE $2::int > 0`, seed.workspace, seed.conversations); err != nil {
			t.Fatal(err)
		}
		// As one transaction this took 82 of the test's 88 seconds.
		for first := 0; first < seed.conversations; first += conversationSeedBatch {
			if _, err := pool.Exec(ctx, `INSERT INTO conversations(workspace_id,contact_id,subject,channel,status,created_at,updated_at)
				SELECT $1,k.id,'Question '||n,'email',(ARRAY['open','pending','resolved','closed'])[1+n%4],now()-n*interval '1 minute',now()-n*interval '1 minute'
				FROM generate_series($2::int+1,least($2::int+$3::int,$4::int)) n JOIN contacts k ON k.workspace_id=$1 AND k.email='customer'||(1+n%5000)||'@budget.example'`,
				seed.workspace, first, conversationSeedBatch, seed.conversations); err != nil {
				t.Fatal(err)
			}
		}
		for _, statement := range []string{
			`INSERT INTO contacts(workspace_id,name,email) SELECT $1,'Jane','jane@example.com' WHERE $2::int > 0`,
			`INSERT INTO conversations(workspace_id,contact_id,subject,channel,status,created_at,updated_at)
				SELECT $1,k.id,'Jane question '||n,'email',(ARRAY['open','pending','resolved','closed'])[1+n%4],now()-n*interval '7 minutes',now()-n*interval '7 minutes'
				FROM generate_series(1,200) n JOIN contacts k ON k.workspace_id=$1 AND k.email='jane@example.com' WHERE $2::int > 0`,
			`INSERT INTO messages(workspace_id,conversation_id,kind,body,email_meta,created_at)
				SELECT c.workspace_id,c.id,'incoming','Hello, '||c.subject,jsonb_build_object('from',k.email,'authentication','pass','via','platform','attachments','[]'::jsonb),c.created_at
				FROM conversations c JOIN contacts k ON k.id=c.contact_id WHERE c.workspace_id=$1 AND $2::int > 0`,
			`INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
				SELECT c.workspace_id,c.id,'note','Internal note',c.created_at+interval '1 second' FROM conversations c
				WHERE c.workspace_id=$1 AND c.subject LIKE 'Jane%' AND $2::int > 0`,
		} {
			if _, err := pool.Exec(ctx, statement, seed.workspace, seed.conversations); err != nil {
				t.Fatal(err)
			}
		}
	}
	long := queryString(t, pool, `SELECT id::text FROM conversations WHERE workspace_id=$1 AND subject='Jane question 1'`, workspaceA)
	for _, statement := range []string{
		`WITH m AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
			SELECT $1,$2,CASE WHEN n%2=0 THEN 'outgoing' ELSE 'incoming' END,repeat('A long line of the thread. ',40)||n,now()-interval '1 hour'+n*interval '1 second'
			FROM generate_series(1,99) n RETURNING id,kind)
		INSERT INTO channel_outbox(workspace_id,message_id,channel_type,channel_id,status,sent_at)
			SELECT $1,m.id,'email',(SELECT id FROM channels WHERE workspace_id=$1 AND type='help_center_request'),'sent',now() FROM m WHERE m.kind='outgoing'`,
		`UPDATE messages SET email_meta=jsonb_build_object('from','jane@example.com','authentication','pass','via','platform','attachments','[]'::jsonb)
			WHERE workspace_id=$1 AND conversation_id=$2 AND kind='incoming' AND email_meta IS NULL`,
	} {
		if _, err := pool.Exec(ctx, statement, workspaceA, long); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `ANALYZE conversations; ANALYZE messages; ANALYZE contacts; ANALYZE channel_outbox`); err != nil {
		t.Fatal(err)
	}
	number := queryString(t, pool, `SELECT number::text FROM conversations WHERE id=$1`, long)
	token, err := store.New(pool).OpenHelpCenterRequestSession(ctx, workspaceA, "", "jane@example.com", store.HelpCenterRequestPage{Locale: "en", Address: testOrigin + base, Title: "Budget"})
	if err != nil {
		t.Fatal(err)
	}
	// The session cookie of the primary help center, as the confirmation page sets it.
	primary := queryString(t, pool, `SELECT id::text FROM help_centers WHERE workspace_id=$1 AND primary_help_center`, workspaceA)
	sum := sha256.Sum256([]byte(primary))
	session := &http.Cookie{Name: "__Secure-cd_requests_" + hex.EncodeToString(sum[:4]), Value: token}
	if list := visitWith(site, base+"/requests", "198.51.100.201", session); list.Code != http.StatusOK || !strings.Contains(list.Body.String(), "Jane question 1") {
		t.Fatalf("My requests of the budget fixture: %d %.300s", list.Code, list.Body.String())
	}
	if detail := visitWith(site, base+"/requests/"+number, "198.51.100.202", session); detail.Code != http.StatusOK || strings.Contains(detail.Body.String(), "Internal note") ||
		!strings.Contains(detail.Body.String(), "A long line of the thread. A long line of the thread. ") {
		t.Fatalf("the request of 100 messages: %d", detail.Code)
	}
	paths := map[string]*http.Cookie{
		base + "/requests/new":                      nil,
		base + "/requests":                          nil,
		base + "/requests?signed=in":                session,
		base + fmt.Sprintf("/requests?page=%d", 10): session,
		base + "/requests/" + number:                session,
	}
	for path, cookie := range paths {
		durations := make([]time.Duration, 50)
		for index := range durations {
			started := time.Now()
			var response = visitWith(site, path, fmt.Sprintf("198.51.100.%d", index+1))
			if cookie != nil {
				response = visitWith(site, path, fmt.Sprintf("198.51.100.%d", index+1), cookie)
			}
			durations[index] = time.Since(started)
			if response.Code != http.StatusOK {
				t.Fatalf("GET %s status=%d body=%.300s", path, response.Code, response.Body.String())
			}
		}
		sort.Slice(durations, func(left, right int) bool { return durations[left] < durations[right] })
		p95 := durations[(len(durations)*95+99)/100-1]
		t.Logf("request page %s p95=%s", path, p95)
		if p95 > inboxLatencyBudget {
			t.Errorf("request page %s p95 %s exceeds %s", path, p95, inboxLatencyBudget)
		}
	}
}
