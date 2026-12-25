package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// newKBCapDesk is newKBMailDesk whose hot settings the test changes, as an operator would.
func newKBCapDesk(t *testing.T, settings httpapi.HotSettings) (kbMailDesk, *httpapi.Hot) {
	t.Helper()
	root := t.TempDir()
	storage, err := attachments.NewLocalDisk(root)
	if err != nil {
		t.Fatal(err)
	}
	hot := httpapi.NewHot(settings)
	api, service, pool, _ := testAPIWithConfig(t, func(config *httpapi.Config) {
		hostedConfig(config)
		config.Attachments = storage
		carry := httpapi.NewCarry(*config)
		carry.Hot = hot
		config.Carry = carry
	})
	return kbMailDesk{api: api, service: service, pool: pool, files: root}, hot
}

type kbDropView struct {
	Reason string `json:"reason"`
	Sender *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"sender"`
	Limit   int       `json:"limit"`
	Count   int       `json:"count"`
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
}

type kbDropsView struct {
	Channel        *struct{}     `json:"channel"`
	KBAddress      *string       `json:"kb_address"`
	KBAddressDrops *[]kbDropView `json:"kb_address_drops"`
}

// kbDropsOf reads the email settings' list of mail dropped over a cap, checked against the contract.
func kbDropsOf(t *testing.T, api http.Handler, token string) kbDropsView {
	t.Helper()
	response := request(t, api, http.MethodGet, "/api/v1/channels/email", nil, token, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("GET email channel status=%d body=%s", response.Code, response.Body.String())
	}
	validateContractResponse(t, newRequest(t, http.MethodGet, "/api/v1/channels/email", nil, token, nil), response)
	var view kbDropsView
	decode(t, response, &view)
	return view
}

func kbCapForward(t *testing.T, api http.Handler, slug, from, messageID string) kbInboundResult {
	t.Helper()
	return kbInbound(t, api, kbForward(slug, from, messageID, alignedStamp(slug+".example.com")))
}

func wantKBStatus(t *testing.T, what string, got kbInboundResult, status, reason string) {
	t.Helper()
	gotReason := ""
	if got.Reason != nil {
		gotReason = *got.Reason
	}
	if got.Status != status || gotReason != reason {
		t.Fatalf("%s = %+v (reason %q), want %s %q", what, got, gotReason, status, reason)
	}
	if status == "dropped" && got.ArticleID != nil {
		t.Fatalf("%s dropped with article %s", what, *got.ArticleID)
	}
}

// Mail from one member over kb_email.max_per_sender_per_hour is dropped with sender_hourly_cap: no
// draft, no stored bytes, and one row of the email settings counts every such mail of the hour, with
// the member's name and the cap. A duplicate still answers its draft, a raised cap applies to the next
// mail at once, and mail older than an hour no longer counts. The workspace has no email channel.
func TestKBEmailOverTheSenderCapIsDroppedWithItsReason(t *testing.T) {
	desk, hot := newKBCapDesk(t, httpapi.HotSettings{KBEmailPerSender: 2, KBEmailPerWorkspace: 100})
	admin := createSession(t, desk.api, desk.service, "KB Cap", "admin@kb-cap.example.com")
	kbCollection(t, desk.api, admin, map[string]any{"name": "Guides"})
	agentSession(t, desk.api, admin, "ann@kb-cap.example.com")
	ws := workspaceID(t, desk.api, admin)

	if view := kbDropsOf(t, desk.api, admin); view.KBAddressDrops == nil || len(*view.KBAddressDrops) != 0 || view.Channel != nil {
		t.Fatalf("drops before any mail = %+v, want [] on a workspace without an email channel", view)
	}
	first := kbCapForward(t, desk.api, "kb-cap", "ann@kb-cap.example.com", "cap-1@kb-cap.example.com")
	wantKBStatus(t, "mail 1", first, "created", "")
	wantKBStatus(t, "mail 2", kbCapForward(t, desk.api, "kb-cap", "ann@kb-cap.example.com", "cap-2@kb-cap.example.com"), "created", "")
	stored := desk.storedFiles(t)

	wantKBStatus(t, "mail 3", kbCapForward(t, desk.api, "kb-cap", "ann@kb-cap.example.com", "cap-3@kb-cap.example.com"), "dropped", "sender_hourly_cap")
	if count := queryString(t, desk.pool, `SELECT count(*)::text FROM kb_articles WHERE workspace_id=$1`, ws); count != "2" {
		t.Fatalf("drafts after mail over the cap = %s, want 2", count)
	}
	if files := desk.storedFiles(t); files != stored {
		t.Fatalf("stored files after mail over the cap = %d, want %d", files, stored)
	}
	// The admin is another sender: the member's cap does not stop them.
	wantKBStatus(t, "the admin's mail", kbCapForward(t, desk.api, "kb-cap", "admin@kb-cap.example.com", "cap-admin@kb-cap.example.com"), "created", "")
	for _, id := range []string{"cap-4", "cap-5"} {
		wantKBStatus(t, id, kbCapForward(t, desk.api, "kb-cap", "ann@kb-cap.example.com", id+"@kb-cap.example.com"), "dropped", "sender_hourly_cap")
	}
	again := kbCapForward(t, desk.api, "kb-cap", "ann@kb-cap.example.com", "cap-1@kb-cap.example.com")
	if again.Status != "duplicate" || again.ArticleID == nil || *again.ArticleID != *first.ArticleID {
		t.Fatalf("mail 1 again over the cap = %+v, want duplicate of %s", again, *first.ArticleID)
	}

	view := kbDropsOf(t, desk.api, admin)
	if view.KBAddressDrops == nil || len(*view.KBAddressDrops) != 1 {
		t.Fatalf("drops = %+v, want one row for the member's hour", view.KBAddressDrops)
	}
	drop := (*view.KBAddressDrops)[0]
	ann := queryString(t, desk.pool, `SELECT id::text FROM agents WHERE workspace_id=$1 AND email='ann@kb-cap.example.com'`, ws)
	if drop.Reason != "sender_hourly_cap" || drop.Sender == nil || drop.Sender.ID != ann || drop.Sender.Name == "" || drop.Limit != 2 || drop.Count != 3 {
		t.Fatalf("drop = %+v (sender %+v), want sender_hourly_cap of %s, limit 2, count 3", drop, drop.Sender, ann)
	}
	if drop.FirstAt.IsZero() || drop.LastAt.Before(drop.FirstAt) || drop.LastAt.Location() != time.UTC {
		t.Fatalf("drop times = %s .. %s, want UTC first ≤ last", drop.FirstAt, drop.LastAt)
	}

	hot.Store(httpapi.HotSettings{KBEmailPerSender: 3, KBEmailPerWorkspace: 100})
	wantKBStatus(t, "mail under the raised cap", kbCapForward(t, desk.api, "kb-cap", "ann@kb-cap.example.com", "cap-6@kb-cap.example.com"), "created", "")
	wantKBStatus(t, "mail over the raised cap", kbCapForward(t, desk.api, "kb-cap", "ann@kb-cap.example.com", "cap-7@kb-cap.example.com"), "dropped", "sender_hourly_cap")
	if drops := *kbDropsOf(t, desk.api, admin).KBAddressDrops; len(drops) != 1 || drops[0].Limit != 3 || drops[0].Count != 4 {
		t.Fatalf("drops after the raised cap = %+v, want one row, limit 3, count 4", drops)
	}

	// An hour later the drafts no longer count.
	if _, err := desk.pool.Exec(t.Context(), `UPDATE kb_email_articles SET created_at=created_at-interval '61 minutes' WHERE workspace_id=$1`, ws); err != nil {
		t.Fatal(err)
	}
	wantKBStatus(t, "mail an hour later", kbCapForward(t, desk.api, "kb-cap", "ann@kb-cap.example.com", "cap-8@kb-cap.example.com"), "created", "")
}

// Mail over kb_email.max_per_workspace_per_hour is dropped with workspace_hourly_cap, whoever sends
// it, and listed once per sender. Another workspace, in the same hour and with a member at the same
// address, is not stopped, and never sees the first workspace's drops.
func TestKBEmailOverTheWorkspaceCapIsDroppedWithItsReason(t *testing.T) {
	desk, _ := newKBCapDesk(t, httpapi.HotSettings{KBEmailPerSender: 20, KBEmailPerWorkspace: 3})
	alpha := createSession(t, desk.api, desk.service, "KB Full", "admin@kb-full.example.com")
	kbCollection(t, desk.api, alpha, map[string]any{"name": "Guides"})
	agentSession(t, desk.api, alpha, "ann@kb-full.example.com")
	beta := createSession(t, desk.api, desk.service, "KB Room", "admin@kb-room.example.com")
	kbCollection(t, desk.api, beta, map[string]any{"name": "Guides"})
	agentSession(t, desk.api, beta, "ann@kb-full.example.com")

	for index, from := range []string{"admin@kb-full.example.com", "admin@kb-full.example.com", "ann@kb-full.example.com"} {
		wantKBStatus(t, fmt.Sprint("mail ", index+1), kbCapForward(t, desk.api, "kb-full", from, fmt.Sprintf("full-%d@kb-full.example.com", index)), "created", "")
	}
	wantKBStatus(t, "the member's mail over the cap", kbCapForward(t, desk.api, "kb-full", "ann@kb-full.example.com", "full-ann@kb-full.example.com"), "dropped", "workspace_hourly_cap")
	wantKBStatus(t, "the admin's mail over the cap", kbCapForward(t, desk.api, "kb-full", "admin@kb-full.example.com", "full-admin@kb-full.example.com"), "dropped", "workspace_hourly_cap")
	wantKBStatus(t, "the same member's mail to the other workspace",
		kbInbound(t, desk.api, kbForward("kb-room", "ann@kb-full.example.com", "room-1@kb-full.example.com", alignedStamp("kb-full.example.com"))), "created", "")

	drops := *kbDropsOf(t, desk.api, alpha).KBAddressDrops
	if len(drops) != 2 {
		t.Fatalf("alpha drops = %+v, want one row per sender", drops)
	}
	senders := map[string]bool{}
	for _, drop := range drops {
		if drop.Reason != "workspace_hourly_cap" || drop.Limit != 3 || drop.Count != 1 || drop.Sender == nil {
			t.Fatalf("drop = %+v, want workspace_hourly_cap, limit 3, count 1, with its sender", drop)
		}
		senders[drop.Sender.ID] = true
	}
	if len(senders) != 2 {
		t.Fatalf("drop senders = %v, want the member and the admin", senders)
	}
	if got := *kbDropsOf(t, desk.api, beta).KBAddressDrops; len(got) != 0 {
		t.Fatalf("beta sees alpha's drops: %+v", got)
	}
}

// Two mails delivered at once with one draft left under the cap make one draft: the other is dropped
// over the cap and counted once.
func TestKBEmailsAtOnceOverTheCapMakeOneDraft(t *testing.T) {
	desk, _ := newKBCapDesk(t, httpapi.HotSettings{KBEmailPerSender: 1, KBEmailPerWorkspace: 100})
	admin := createSession(t, desk.api, desk.service, "KB Race", "admin@kb-race.example.com")
	kbCollection(t, desk.api, admin, map[string]any{"name": "Guides"})
	ws := workspaceID(t, desk.api, admin)

	results := make([]kbInboundResult, 2)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for index := range results {
		raw := kbForward("kb-race", "admin@kb-race.example.com", fmt.Sprintf("race-%d@kb-race.example.com", index), alignedStamp("kb-race.example.com"))
		wg.Add(1)
		go func() {
			defer wg.Done()
			response := inbound(t, desk.api, platformSecret, raw)
			codes[index] = response.Code
			_ = json.Unmarshal(response.Body.Bytes(), &results[index])
		}()
	}
	wg.Wait()
	statuses := map[string]int{}
	for index, result := range results {
		if codes[index] != http.StatusOK {
			t.Fatalf("mail %d status %d", index, codes[index])
		}
		key := result.Status
		if result.Reason != nil {
			key += " " + *result.Reason
		}
		statuses[key]++
	}
	if statuses["created"] != 1 || statuses["dropped sender_hourly_cap"] != 1 {
		t.Fatalf("results = %v, want one created and one dropped sender_hourly_cap", statuses)
	}
	if count := queryString(t, desk.pool, `SELECT count(*)::text FROM kb_articles WHERE workspace_id=$1`, ws); count != "1" {
		t.Fatalf("drafts = %s, want 1", count)
	}
	if got := queryString(t, desk.pool, `SELECT count(*)::text || ' ' || sum(count)::text FROM kb_email_drops WHERE workspace_id=$1`, ws); got != "1 1" {
		t.Fatalf("drop rows and count = %s, want 1 1", got)
	}
}

// A server without the knowledge base address lists no drops: null, as kb_address is.
func TestKBAddressDropsAreNullWithoutTheAddress(t *testing.T) {
	plain, service, _, _ := testAPIWithConfig(t, nil)
	admin := createSession(t, plain, service, "KB Nowhere", "admin@kb-nowhere.example.com")
	if view := kbDropsOf(t, plain, admin); view.KBAddress != nil || view.KBAddressDrops != nil {
		t.Fatalf("view = %+v, want kb_address and kb_address_drops null", view)
	}
}
