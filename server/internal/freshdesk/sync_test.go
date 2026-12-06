package freshdesk_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
)

// syncAfter is a Freshdesk updated_at after every fixture ticket: what changes in Freshdesk after the
// import carries it.
const syncAfter = "2025-06-01T09:00:00Z"

const newFileBody = "NEW-REPLY-FILE"

// importThenWatermark runs the full import and returns where the first sync pass lists from.
func importThenWatermark(t *testing.T, env *importEnv) time.Time {
	t.Helper()
	full := env.mustRun(t)
	if full.Status != freshdesk.StatusOK || full.ListedUpTo == nil {
		t.Fatalf("full import status=%s listed_up_to=%v missing=%v failures=%+v", full.Status, full.ListedUpTo, full.Missing, full.Failures)
	}
	return *full.ListedUpTo
}

func (e *importEnv) syncPass(t *testing.T, since time.Time, mutate func(*freshdesk.Options)) *freshdesk.Report {
	t.Helper()
	from := since.Add(-10 * time.Minute)
	report, err := e.run(t, context.Background(), func(o *freshdesk.Options) {
		o.Mode, o.Since = freshdesk.ModeSync, &from
		if mutate != nil {
			mutate(o)
		}
	})
	if err != nil {
		t.Fatalf("sync pass: %v", err)
	}
	return report
}

// changeTicket6 is a customer reply with a file, the ticket resolved and tagged in Freshdesk.
func changeTicket6(env *importEnv) {
	env.fake.fileBody["9004"] = newFileBody
	env.fake.change(func(c *fakeChanges) {
		c.tickets["6"] = map[string]any{"updated_at": syncAfter, "status": 4, "tags": []any{"vendor", "escalated"}}
		c.conversations["6"] = []map[string]any{{"id": 7010, "body": "<p>Here is the invoice</p>", "body_text": "Here is the invoice", "incoming": true, "private": false,
			"user_id": 299, "source": 0, "ticket_id": 6, "created_at": syncAfter, "updated_at": syncAfter,
			"attachments": []any{map[string]any{"id": 9004, "name": "invoice.pdf", "content_type": "application/pdf", "size": len(newFileBody),
				"attachment_url": env.fake.files.URL + "/9004", "created_at": syncAfter, "updated_at": syncAfter}}}}
	})
}

func TestSyncBringsNewReplyStatusAndAttachment(t *testing.T) {
	env := newImportEnv(t)
	watermark := importThenWatermark(t, env)
	before := env.tableCounts(t)
	changeTicket6(env)

	report := env.syncPass(t, watermark, nil)
	if !report.Interim || report.Status != freshdesk.StatusInterim || report.Changed != 1 {
		t.Fatalf("sync pass interim=%v status=%s changed=%d failures=%+v", report.Interim, report.Status, report.Changed, report.Failures)
	}
	conversation := env.target(t, "ticket", "6")
	var status string
	var tags []string
	if err := env.pool.QueryRow(context.Background(), `SELECT c.status, ARRAY(SELECT t.name FROM conversation_tags ct JOIN tags t ON t.id=ct.tag_id WHERE ct.conversation_id=c.id ORDER BY t.name)
		FROM conversations c WHERE c.id=$1`, conversation).Scan(&status, &tags); err != nil {
		t.Fatal(err)
	}
	if status != "resolved" || strings.Join(tags, ",") != "escalated,vendor" {
		t.Fatalf("after the sync status=%s tags=%v, want resolved and escalated,vendor", status, tags)
	}
	var body, sum string
	if err := env.pool.QueryRow(context.Background(), `SELECT m.body, a.sha256 FROM messages m JOIN attachments a ON a.message_id=m.id
		WHERE m.conversation_id=$1 AND a.filename='invoice.pdf'`, conversation).Scan(&body, &sum); err != nil {
		t.Fatalf("the new reply and its file: %v", err)
	}
	want := sha256.Sum256([]byte(newFileBody))
	if !strings.Contains(body, "Here is the invoice") || sum != hex.EncodeToString(want[:]) {
		t.Fatalf("reply body=%q sha256=%s", body, sum)
	}
	if after := env.tableCounts(t); after == before {
		t.Fatalf("nothing changed: %s", after)
	}
}

func TestSyncTwiceNeverDuplicates(t *testing.T) {
	env := newImportEnv(t)
	watermark := importThenWatermark(t, env)
	changeTicket6(env)
	first := env.syncPass(t, watermark, nil)
	counts := env.tableCounts(t) + " " + env.ledgerCount(t)
	second := env.syncPass(t, *first.ListedUpTo, nil)
	if second.Changed != 0 {
		t.Fatalf("second pass changed %d tickets, want 0", second.Changed)
	}
	again := env.syncPass(t, watermark, nil)
	if again.Changed != 0 {
		t.Fatalf("a pass over the same window changed %d tickets, want 0", again.Changed)
	}
	if after := env.tableCounts(t) + " " + env.ledgerCount(t); after != counts {
		t.Fatalf("rows after two more passes = %s, want %s", after, counts)
	}
}

func (e *importEnv) ledgerCount(t *testing.T) string {
	t.Helper()
	return "import_items=" + strconv.Itoa(e.count(t, "import_items"))
}

func TestSyncRetriesFailedTicketPastWatermark(t *testing.T) {
	env := newImportEnv(t)
	watermark := importThenWatermark(t, env)
	changeTicket6(env)
	env.fake.failAttachment = "9004"
	first := env.syncPass(t, watermark, nil)
	if first.Status != freshdesk.StatusFailed || first.ListedUpTo == nil {
		t.Fatalf("first pass status=%s, want FAILED with the file refused", first.Status)
	}
	// The list of the next pass starts after ticket 6; the failed ticket comes with the pass anyway.
	env.fake.failAttachment = ""
	second := env.syncPass(t, first.ListedUpTo.Add(time.Hour), nil)
	if second.Status != freshdesk.StatusInterim || second.Changed != 1 {
		t.Fatalf("second pass status=%s changed=%d failures=%+v, want the failed ticket done", second.Status, second.Changed, second.Failures)
	}
	var failed int
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*) FROM import_items WHERE workspace_id=$1 AND status='failed'`, env.workspaceID).Scan(&failed); err != nil {
		t.Fatal(err)
	}
	if failed != 0 {
		t.Fatalf("%d ledger items still failed", failed)
	}
}

func TestSyncDoesNotListAccountWideCompaniesOrTimeEntries(t *testing.T) {
	env := newImportEnv(t)
	watermark := importThenWatermark(t, env)
	var mu sync.Mutex
	var paths []string
	env.fake.onRequest = func(path string) {
		mu.Lock()
		paths = append(paths, path)
		mu.Unlock()
	}
	idle := env.syncPass(t, watermark, nil)
	mu.Lock()
	idlePaths := append([]string{}, paths...)
	paths = nil
	mu.Unlock()
	// The account (which proves the key is still this account's), one page of agents and one page of
	// tickets on a real account (100 a page; the fake pages by two).
	for _, path := range idlePaths {
		if path != "/api/v2/account" && path != "/api/v2/agents" && path != "/api/v2/tickets" {
			t.Errorf("an idle pass called %s; it reads only the account, the agents and the changed tickets", path)
		}
	}
	if n := countOf(idlePaths, "/api/v2/account"); n != 1 {
		t.Errorf("an idle pass read the account %d times, want once", n)
	}
	if idle.Changed != 0 {
		t.Fatalf("idle pass changed %d", idle.Changed)
	}
	changeTicket6(env)
	env.syncPass(t, watermark, nil)
	mu.Lock()
	defer mu.Unlock()
	for _, path := range paths {
		if path == "/api/v2/companies" || path == "/api/v2/time_entries" || path == "/api/v2/contacts" {
			t.Errorf("a sync pass listed %s account-wide", path)
		}
	}
	if !contains(paths, "/api/v2/tickets/6/time_entries") {
		t.Errorf("the changed ticket's time entries were not read by ticket: %v", paths)
	}
}

func countOf(list []string, item string) int {
	n := 0
	for _, value := range list {
		if value == item {
			n++
		}
	}
	return n
}

func contains(list []string, item string) bool {
	for _, value := range list {
		if value == item {
			return true
		}
	}
	return false
}

func TestSyncListedUpToIsFreshdeskClock(t *testing.T) {
	env := newImportEnv(t)
	watermark := importThenWatermark(t, env)
	if want := time.Date(2025, 4, 1, 6, 45, 0, 0, time.UTC); !watermark.Equal(want) {
		t.Fatalf("full import listed up to %s, want the newest Freshdesk updated_at %s", watermark, want)
	}
	idle := env.syncPass(t, watermark, nil)
	if idle.ListedUpTo == nil || !idle.ListedUpTo.Equal(watermark) {
		t.Fatalf("idle pass listed up to %v, want %s (the overlap lists the newest ticket again)", idle.ListedUpTo, watermark)
	}
	changeTicket6(env)
	changed := env.syncPass(t, watermark, nil)
	if want, _ := time.Parse(time.RFC3339, syncAfter); changed.ListedUpTo == nil || !changed.ListedUpTo.Equal(want) {
		t.Fatalf("pass listed up to %v, want Freshdesk's %s", changed.ListedUpTo, syncAfter)
	}
}

func TestSyncNewRequesterAndCompanyByID(t *testing.T) {
	env := newImportEnv(t)
	watermark := importThenWatermark(t, env)
	env.fake.change(func(c *fakeChanges) {
		c.newTickets = append(c.newTickets, map[string]any{"id": 8, "subject": "New after the import", "status": 2, "priority": 1, "source": 1,
			"spam": false, "deleted": false, "requester_id": 300, "responder_id": nil, "company_id": 903, "group_id": nil, "tags": []any{},
			"description": "<p>Hello from a new customer</p>", "description_text": "Hello from a new customer", "attachments": []any{},
			"created_at": syncAfter, "updated_at": syncAfter, "cc_emails": []any{}, "fwd_emails": []any{}, "to_emails": []any{}})
		c.contacts["300"] = map[string]any{"id": 300, "name": "Nina New", "email": "nina@new.example", "company_id": 903, "active": true,
			"other_emails": []any{}, "created_at": syncAfter, "updated_at": syncAfter}
		c.companies["903"] = map[string]any{"id": 903, "name": "Newco", "domains": []any{}, "created_at": syncAfter, "updated_at": syncAfter}
	})
	report := env.syncPass(t, watermark, nil)
	if report.Changed != 1 || report.Status != freshdesk.StatusInterim {
		t.Fatalf("pass changed=%d status=%s failures=%+v", report.Changed, report.Status, report.Failures)
	}
	var subject, name, organization string
	if err := env.pool.QueryRow(context.Background(), `SELECT c.subject, ct.name, ct.organization FROM conversations c JOIN contacts ct ON ct.id=c.contact_id
		WHERE c.id=$1`, env.target(t, "ticket", "8")).Scan(&subject, &name, &organization); err != nil {
		t.Fatal(err)
	}
	if subject != "New after the import" || name != "Nina New" || organization != "Newco" {
		t.Fatalf("new ticket subject=%q contact=%q organization=%q", subject, name, organization)
	}
	if n := env.fake.count("/api/v2/companies/903"); n != 1 {
		t.Fatalf("company 903 read %d times, want once", n)
	}
}

func TestSyncRecreatesDeletedConversationWhenTicketChanges(t *testing.T) {
	env := newImportEnv(t)
	watermark := importThenWatermark(t, env)
	deleted := env.target(t, "ticket", "6")
	if _, err := env.pool.Exec(context.Background(), `DELETE FROM conversations WHERE id=$1`, deleted); err != nil {
		t.Fatal(err)
	}
	// Unchanged in Freshdesk: the pass leaves it deleted.
	env.syncPass(t, watermark, nil)
	var n int
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*) FROM conversations WHERE workspace_id=$1 AND origin->>'external_id'='6'`, env.workspaceID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("an unchanged ticket brought its deleted conversation back (%d)", n)
	}
	changeTicket6(env)
	env.syncPass(t, watermark, nil)
	recreated := env.target(t, "ticket", "6")
	if recreated == deleted {
		t.Fatal("the ledger still names the deleted conversation")
	}
	// The messages deleted with it stay deleted (their ledger rows are done, as on any re-run); what is
	// new in Freshdesk comes with it.
	var bodies []string
	if err := env.pool.QueryRow(context.Background(), `SELECT ARRAY(SELECT body FROM messages WHERE conversation_id=$1)`, recreated).Scan(&bodies); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 1 || !strings.Contains(bodies[0], "Here is the invoice") {
		t.Fatalf("the recreated conversation holds %q, want the new reply", bodies)
	}
}

func TestSyncPassStopsAtItsLimitAndWatermarkFollowsDone(t *testing.T) {
	env := newImportEnv(t)
	watermark := importThenWatermark(t, env)
	changeTicket6(env)
	env.fake.change(func(c *fakeChanges) {
		c.tickets["1"] = map[string]any{"updated_at": "2025-05-01T09:00:00Z", "status": 3}
	})
	limited := func(o *freshdesk.Options) { o.SyncMaxTickets = 1 }
	first := env.syncPass(t, watermark, limited)
	if !first.More || first.Changed != 1 || first.ListedUpTo == nil || first.ListedUpTo.Format(time.RFC3339) != "2025-05-01T09:00:00Z" {
		t.Fatalf("first pass more=%v changed=%d listed_up_to=%v, want it to stop after ticket 1", first.More, first.Changed, first.ListedUpTo)
	}
	if first.Status == freshdesk.StatusFailed {
		t.Fatalf("a pass cut at its limit reported what it did not reach as missing: %v", first.Missing)
	}
	second := env.syncPass(t, *first.ListedUpTo, limited)
	if second.More || second.Changed != 1 || second.ListedUpTo.Format(time.RFC3339) != syncAfter {
		t.Fatalf("second pass more=%v changed=%d listed_up_to=%v, want ticket 6", second.More, second.Changed, second.ListedUpTo)
	}
}
