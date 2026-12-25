package store_test

import (
	"context"
	"crypto/sha256"
	"slices"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

func suggestionTitles(t *testing.T, s *store.Store, workspace, subject, message string) []string {
	t.Helper()
	articles, err := s.HelpCenterRequestSuggestions(context.Background(), workspace, "", "", "en", subject, message, 3)
	if err != nil {
		t.Fatal(err)
	}
	titles := []string{}
	for _, a := range articles {
		if a.Excerpt == "" {
			t.Errorf("suggestion %q has no excerpt", a.Title)
		}
		titles = append(titles, a.Title)
	}
	return titles
}

// What a customer writes finds the articles closest to it in words, the subject's words counting
// twice, at most three and only those that share a word: never an article no reader may open (a draft,
// one for the team or for help chat only) nor another workspace's.
func TestRequestSuggestionsRankTheWordsTypedAndFollowVisibility(t *testing.T) {
	pool := databasetest.Pool(t)
	ctx := context.Background()
	s := store.New(pool)
	k := relatedKB{t, ctx, s, testWorkspace(t, pool, "kb-request-suggest")}
	billing := k.collection("Billing", nil, "")
	internal := k.collection("Internal", nil, domain.KBVisibleAgents)
	chatOnly := k.collection("Chat notes", nil, domain.KBVisibleHelpChat)
	k.article(billing, refundTitle, refundBody, "published")
	k.article(billing, "Change the invoice address", "Open settings and type the address printed on every invoice.", "published")
	k.article(billing, "Export your data", "Download an archive of every conversation.", "published")
	k.article(billing, "Refund draft secret", "A refund duplicate charge draft.", "draft")
	k.article(internal, "Refund duplicate charge for staff", refundBody, "published")
	k.article(chatOnly, "Refund duplicate charge chat notes", refundBody, "published")
	other := relatedKB{t, ctx, s, testWorkspace(t, pool, "kb-request-suggest-other")}
	otherBilling := other.collection("Billing", nil, "")
	other.article(otherBilling, "Refund duplicate charge elsewhere", refundBody, "published")

	got := suggestionTitles(t, s, k.workspace, "I was charged twice", "Please refund the duplicate charge on my card.")
	if len(got) == 0 || got[0] != refundTitle {
		t.Fatalf("suggestions = %v, want %q first", got, refundTitle)
	}
	for _, title := range got {
		if title != refundTitle && title != "Change the invoice address" {
			t.Errorf("suggestion %q is not one a reader may open or shares no word: %v", title, got)
		}
	}
	if got := suggestionTitles(t, s, k.workspace, "Hello there", "Nothing matching whatsoever zzz."); len(got) != 0 {
		t.Errorf("words no article holds suggest %v, want none", got)
	}
	// The subject's words count twice: an invoice subject puts the invoice article first.
	if got := suggestionTitles(t, s, k.workspace, "invoice address", "refund"); len(got) == 0 || got[0] != "Change the invoice address" {
		t.Errorf("subject words did not lead: %v", got)
	}
}

// A suggestion counts one request avoided whatever is pressed after it, only for an article a reader of
// the help center may open, and a request sent with it after all takes it back.
func TestRequestAvoidedCountsOncePerSuggestionAndIsTakenBack(t *testing.T) {
	pool := databasetest.Pool(t)
	ctx := context.Background()
	s := store.New(pool)
	k := relatedKB{t, ctx, s, testWorkspace(t, pool, "kb-avoided")}
	billing := k.collection("Billing", nil, "")
	internal := k.collection("Internal", nil, domain.KBVisibleAgents)
	refund := k.article(billing, refundTitle, refundBody, "published")
	export := k.article(billing, "Export your data", "Download an archive.", "published")
	secret := k.article(internal, "Staff notes", "Internal.", "published")
	other := relatedKB{t, ctx, s, testWorkspace(t, pool, "kb-avoided-other")}

	count := func(workspace string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM kb_requests_avoided WHERE workspace_id=$1`, workspace).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	nonce := sha256.Sum256([]byte("suggestion one"))
	for i, number := range []int64{refund.Number, refund.Number, export.Number} {
		counted, err := s.RecordKBRequestAvoided(ctx, k.workspace, "", nonce[:], number, store.AvoidedOnRequestForm)
		if err != nil {
			t.Fatal(err)
		}
		if counted != (i == 0) {
			t.Errorf("press %d counted = %v", i, counted)
		}
	}
	if n := count(k.workspace); n != 1 {
		t.Fatalf("one suggestion counted %d requests avoided, want 1", n)
	}
	// An article no reader may open, and an article number of another workspace, count nothing.
	hidden := sha256.Sum256([]byte("hidden"))
	if counted, err := s.RecordKBRequestAvoided(ctx, k.workspace, "", hidden[:], secret.Number, store.AvoidedOnWebForm); err != nil || counted {
		t.Errorf("an agents-only article counted = %v, %v", counted, err)
	}
	if counted, err := s.RecordKBRequestAvoided(ctx, other.workspace, "", nonce[:], refund.Number, store.AvoidedOnWebForm); err != nil || counted {
		t.Errorf("another workspace counted an article it does not have: %v, %v", counted, err)
	}
	if n := count(other.workspace); n != 0 {
		t.Errorf("the other workspace has %d requests avoided", n)
	}
	// Another workspace cannot take this one's back.
	if err := s.TakeBackKBRequestAvoided(ctx, other.workspace, "", nonce[:]); err != nil {
		t.Fatal(err)
	}
	if n := count(k.workspace); n != 1 {
		t.Fatalf("another workspace took back a request avoided: %d left", n)
	}
	if err := s.TakeBackKBRequestAvoided(ctx, k.workspace, "", nonce[:]); err != nil {
		t.Fatal(err)
	}
	if n := count(k.workspace); n != 0 {
		t.Errorf("sending the request after all left %d requests avoided", n)
	}
	var columns []string
	rows, err := pool.Query(ctx, `SELECT column_name FROM information_schema.columns WHERE table_name='kb_requests_avoided' ORDER BY column_name`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		columns = append(columns, c)
	}
	if want := []string{"created_at", "help_center_id", "kb_article_id", "nonce_hash", "via", "workspace_id"}; !slices.Equal(columns, want) {
		t.Errorf("kb_requests_avoided keeps %v; it must keep nothing a customer typed (%v)", columns, want)
	}
}

// On a small knowledge base, words every request has ("and", "the", "can you", "for me") match no
// article: they are dropped as the language's stop words, and a word shorter than 3 letters never
// counts. Words of the help center's other languages are dropped in them too.
func TestRequestSuggestionsIgnoreFunctionWordsOnASmallKnowledgeBase(t *testing.T) {
	pool := databasetest.Pool(t)
	ctx := context.Background()
	s := store.New(pool)
	k := relatedKB{t, ctx, s, testWorkspace(t, pool, "kb-request-stopwords")}
	billing := k.collection("Billing", nil, "")
	k.article(billing, "Refund for a late parcel", "If the parcel is late and the box is wet, we refund it. You can ask for it.", "published")
	k.article(billing, "Reset your password", "Open the sign-in page and press Forgot password. It can take a minute.", "published")
	k.article(billing, "Change the invoice address", "Type the address printed on every invoice.", "published")
	for _, words := range [][2]string{
		{"and the", "and the and the and the"},
		{"Hello there", "I would like to know what you can do for me"},
		{"Question", "Can you do it for me? It is on the way."},
	} {
		if got := suggestionTitles(t, s, k.workspace, words[0], words[1]); len(got) != 0 {
			t.Errorf("function words %q suggest %v, want none", words, got)
		}
	}
	if got := suggestionTitles(t, s, k.workspace, "My parcel is late", "and the box was wet"); len(got) == 0 || got[0] != "Refund for a late parcel" {
		t.Errorf("a request about a late parcel suggests %v", got)
	}
}

// Words of two letters count: a Korean noun is often two syllables (환불, refund), and "QR" or "ID"
// may be all a request names.
func TestRequestSuggestionsKeepShortWordsOfOtherScripts(t *testing.T) {
	pool := databasetest.Pool(t)
	ctx := context.Background()
	s := store.New(pool)
	k := relatedKB{t, ctx, s, testWorkspace(t, pool, "kb-request-korean")}
	billing := k.collection("결제", nil, "")
	k.article(billing, "환불 요청 방법", "주문 내역에서 환불 버튼을 누르세요.", "published")
	k.article(billing, "배송 조회", "배송 상태는 주문 페이지에서 확인합니다.", "published")
	k.article(billing, "Scan the QR code", "Open the app and point it at the code.", "published")
	articles, err := s.HelpCenterRequestSuggestions(ctx, k.workspace, "", "", "ko", "환불 요청", "환불 해주세요", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(articles) == 0 || articles[0].Title != "환불 요청 방법" {
		t.Errorf("a Korean request about a refund suggests %+v", articles)
	}
	if got := suggestionTitles(t, s, k.workspace, "QR", "It does not scan"); len(got) == 0 || got[0] != "Scan the QR code" {
		t.Errorf("a request naming QR suggests %v", got)
	}
}
