package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/ai"
	"github.com/colliedesk/colliedesk/server/internal/aiprovider"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Shadow auto-answer (#281): AI marks which automatic drafts it would have sent; a person still sends.

func shadowAnswer(reply string, sources []string, missing string, replyNeeded bool) aiprovider.FakeReply {
	answer := draftAnswer(reply, sources, missing)
	encoded, _ := json.Marshal(map[string]any{"reply_text": reply, "source_ids": sources, "missing_info": missing, "reply_needed": replyNeeded})
	answer.Response.Text, answer.Response.JSON = string(encoded), string(encoded)
	return answer
}

// emailIn is mail from a customer through door via with its sender check.
// emailIn stores a customer's email; a passed check vouches for the From domain (DMARC aligned) unless
// emailInUnaligned says it did not.
func (d draftDesk) emailIn(t *testing.T, workspace, conversation, body, from, authentication, via string) {
	t.Helper()
	d.emailInAligned(t, workspace, conversation, body, from, authentication, via, authentication == "pass")
}

func (d draftDesk) emailInAligned(t *testing.T, workspace, conversation, body, from, authentication, via string, aligned bool) {
	t.Helper()
	meta, _ := json.Marshal(map[string]any{"from": from, "authentication": authentication, "via": via, "sender_aligned": aligned})
	if _, err := d.pool.Exec(context.Background(), `INSERT INTO messages(workspace_id,conversation_id,kind,body,email_meta) VALUES($1,$2,'incoming',$3,$4)`,
		workspace, conversation, body, meta); err != nil {
		t.Fatal(err)
	}
}

type shadowRow struct {
	Candidate, Would *bool
	Excluded         *string
	Snapshot         *string
}

func (d draftDesk) shadowOf(t *testing.T, draftID string) shadowRow {
	t.Helper()
	var row shadowRow
	if err := d.pool.QueryRow(context.Background(), `SELECT auto_send_candidate,would_auto_send,auto_send_excluded,gate_snapshot::text FROM ai_drafts WHERE id=$1`, draftID).
		Scan(&row.Candidate, &row.Would, &row.Excluded, &row.Snapshot); err != nil {
		t.Fatal(err)
	}
	return row
}

func (d draftDesk) writeAutomaticDraft(t *testing.T, conversation string, answer aiprovider.FakeReply) *ai.Draft {
	t.Helper()
	d.fake.Script(answer)
	d.due(t, conversation)
	d.run(t)
	draft := d.automaticDraft(t, d.adminA, conversation)
	if draft == nil || draft.Status != ai.DraftReady {
		t.Fatalf("automatic draft = %+v", draft)
	}
	return draft
}

func TestAnAutomaticDraftIsASendCandidateOnlyWhenEveryRuleHolds(t *testing.T) {
	d := newDraftDesk(t)
	d.autoDraftsOn(t)
	const ada = "ada@customer-a.example"
	good := shadowAnswer("Hi Ada, open tray two and pull the paper out gently.", []string{"kb1"}, "", true)
	for _, c := range []struct {
		name, from, auth, via, status, visibility string
		unaligned                                 bool
		answer                                    aiprovider.FakeReply
		want                                      string
	}{
		{name: "every rule holds", from: ada, auth: "pass", via: "platform", answer: good, want: ""},
		{name: "no reply needed", from: ada, auth: "pass", via: "platform", answer: shadowAnswer("You are welcome, Ada.", []string{"kb1"}, "", false), want: "no_reply_needed"},
		{name: "a web form", from: ada, auth: "none", via: "web_form", answer: good, want: "not_email"},
		{name: "no email at all", answer: good, want: "not_email"},
		{name: "missing info", from: ada, auth: "pass", via: "platform", answer: shadowAnswer("Hi Ada, open tray two.", []string{"kb1"}, "Which printer model?", true), want: "missing_info"},
		{name: "warnings", from: ada, auth: "pass", via: "platform", answer: shadowAnswer("Hi Ada, write to help@elsewhere.example about tray two.", []string{"kb1"}, "", true), want: "warnings"},
		{name: "no article", from: ada, auth: "pass", via: "platform", answer: shadowAnswer("Hi Ada, pull the paper out of tray two.", []string{"past1"}, "", true), want: "no_article"},
		// What reaches a customer without a person is published: a team-only article keeps the reply for a person.
		{name: "team-only article", from: ada, auth: "pass", via: "platform", visibility: "agents", answer: good, want: "not_public"},
		{name: "not open", from: ada, auth: "pass", via: "platform", status: "pending", answer: good, want: "not_open"},
		{name: "another sender", from: "someone@else.example", auth: "none", via: "platform", answer: good, want: "sender_unverified"},
		// As live: only mail whose check vouches for the From domain itself (DMARC aligned), never SPF alone
		// or no Authentication-Results at all, so the shadow numbers never promise more than AI would send.
		{name: "a check that does not vouch for the From domain", from: ada, auth: "pass", unaligned: true, via: "platform", answer: good, want: "sender_unverified"},
		{name: "no authentication results", from: ada, auth: "none", via: "platform", answer: good, want: "sender_unverified"},
	} {
		t.Run(c.name, func(t *testing.T) {
			conversation := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Printer jam"})
			if c.via != "" {
				d.emailInAligned(t, d.workspaceA, conversation, "My printer jams on tray two.", c.from, c.auth, c.via, c.auth == "pass" && !c.unaligned)
			} else {
				d.customerWrites(t, d.workspaceA, conversation, "My printer jams on tray two.", nil)
			}
			if c.status != "" {
				if _, err := d.pool.Exec(context.Background(), `UPDATE conversations SET status=$2 WHERE id=$1`, conversation, c.status); err != nil {
					t.Fatal(err)
				}
			}
			if c.visibility != "" {
				if _, err := d.pool.Exec(context.Background(), `UPDATE kb_articles SET visibility=$2 WHERE id=$1`, d.articleA, c.visibility); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					_, _ = d.pool.Exec(context.Background(), `UPDATE kb_articles SET visibility='everyone' WHERE id=$1`, d.articleA)
				})
			}
			draft := d.writeAutomaticDraft(t, conversation, c.answer)
			// Nothing says whether AI would have sent it before a person decides (it would sway them).
			if draft.WouldAutoSend != nil || draft.AutoSendExcluded != nil || draft.AutoSendCandidate != nil || string(draft.GateSnapshot) != "null" {
				t.Fatalf("an undecided draft shows its shadow mark: %+v", draft)
			}
			row := d.shadowOf(t, draft.ID)
			if row.Candidate == nil || *row.Candidate != (c.want == "") || row.Would == nil || *row.Would {
				t.Fatalf("candidate = %+v", row)
			}
			// A candidate fails only the gate here: no label exists yet.
			want := c.want
			if want == "" {
				want = "article_not_ready"
				if row.Snapshot == nil || !strings.Contains(*row.Snapshot, `"title": "Printer paper jams"`) {
					t.Fatalf("a candidate kept no gate snapshot naming its article: %v", row.Snapshot)
				}
			} else if row.Snapshot != nil {
				t.Fatalf("a draft that is no candidate kept a snapshot: %s", *row.Snapshot)
			}
			if row.Excluded == nil || *row.Excluded != want {
				t.Fatalf("excluded = %v, want %s", row.Excluded, want)
			}
			// Once a person decided, the API says it.
			kbCall(t, d.api, http.MethodPost, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draft.ID+"/discard", nil, d.adminA, http.StatusOK, nil)
			decided := d.get(t, d.adminA, conversation, draft.ID)
			if decided.AutoSendExcluded == nil || *decided.AutoSendExcluded != want || decided.WouldAutoSend == nil || *decided.WouldAutoSend {
				t.Fatalf("decided draft = %+v", decided)
			}
			if sent := queryString(t, d.pool, `SELECT count(*)::text FROM messages WHERE conversation_id=$1 AND kind='outgoing'`, conversation); sent != "0" {
				t.Fatalf("%s replies were sent", sent)
			}
		})
	}

	// A draft a person asked for is never measured.
	d.fake.Script(draftAnswer("Hi Ada, open tray two.", []string{"kb1"}, ""))
	asked := d.ask(t, d.adminA, d.conversationA, "")
	d.run(t)
	if row := d.shadowOf(t, asked.ID); row.Candidate != nil || row.Would != nil || row.Excluded != nil {
		t.Fatalf("a person's draft was measured: %+v", row)
	}
}

// seedCandidates adds n automatic drafts that were send candidates citing articles, each on its own
// conversation of contact, ready ago before now.
func (d draftDesk) seedCandidates(t *testing.T, workspace, contact string, articles []string, n int, ago string) []string {
	t.Helper()
	rows, err := d.pool.Query(context.Background(), `WITH c AS (
			INSERT INTO conversations(workspace_id,contact_id,subject) SELECT $1,$2,'Seeded '||g FROM generate_series(1,$3) g RETURNING id),
		dr AS (
			INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,created_at,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_excluded)
			SELECT $1,id,'ready',true,'Seeded draft',now()-$4::interval,now()-$4::interval,true,true,false,'workspace_not_ready' FROM c RETURNING id),
		s AS (
			INSERT INTO ai_draft_sources(workspace_id,draft_id,kb_article_id,created_at) SELECT $1,dr.id,a::uuid,now() FROM dr, unnest($5::text[]) a)
		SELECT id::text FROM dr`, workspace, contact, n, ago, articles)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

// decide gives seeded drafts how they ended.
func (d draftDesk) decide(t *testing.T, ids []string, how string) {
	t.Helper()
	statements := map[string]string{
		"sent_unchanged": `UPDATE ai_drafts SET outcome='sent_unchanged',similarity=1,decided_at=ready_at+interval '1 minute' WHERE id=ANY($1::uuid[])`,
		"sent_edited":    `UPDATE ai_drafts SET outcome='sent_edited',similarity=0.5,decided_at=ready_at+interval '1 minute' WHERE id=ANY($1::uuid[])`,
		"discarded": `UPDATE ai_drafts d SET outcome='discarded',decided_at=ready_at+interval '1 minute',
			decided_by_agent_id=(SELECT id FROM agents a WHERE a.workspace_id=d.workspace_id ORDER BY created_at LIMIT 1) WHERE id=ANY($1::uuid[])`,
		"resolved":   `UPDATE ai_drafts SET outcome='discarded',decided_at=ready_at+interval '2 minutes' WHERE id=ANY($1::uuid[])`,
		"superseded": `UPDATE ai_drafts SET outcome='superseded',decided_at=ready_at+interval '2 minutes' WHERE id=ANY($1::uuid[])`,
		"expired":    `UPDATE ai_drafts SET outcome='expired',decided_at=ready_at+interval '7 days' WHERE id=ANY($1::uuid[])`,
		// An agent answers in their own words; the draft is resolved away afterwards.
		"own_words": `WITH m AS (INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
				SELECT workspace_id,conversation_id,'outgoing','My own words',ready_at+interval '30 seconds' FROM ai_drafts WHERE id=ANY($1::uuid[]))
			UPDATE ai_drafts SET outcome='discarded',decided_at=ready_at+interval '2 minutes' WHERE id=ANY($1::uuid[])`,
	}
	if _, err := d.pool.Exec(context.Background(), statements[how], ids); err != nil {
		t.Fatal(err)
	}
}

func (d draftDesk) readiness(t *testing.T, token string) store.AutoAnswerReadiness {
	t.Helper()
	var readiness store.AutoAnswerReadiness
	kbCall(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, token, http.StatusOK, &readiness)
	return readiness
}

func articleGate(readiness store.AutoAnswerReadiness, id string) *store.AutoAnswerArticle {
	for i := range readiness.Articles {
		if readiness.Articles[i].ID == id {
			return &readiness.Articles[i]
		}
	}
	return nil
}

// seedImported adds n imported conversations of the contact that a person answered, resolved, as a replay
// can learn from.
func (d draftDesk) seedImported(t *testing.T, workspace, contact string, n int) {
	t.Helper()
	if _, err := d.pool.Exec(context.Background(), `WITH c AS (
			INSERT INTO conversations(workspace_id,contact_id,subject,channel,status) SELECT $1,$2,'Imported '||g,'imported','resolved'
			FROM generate_series(1,$3) g RETURNING id)
		INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
			SELECT $1,id,'incoming','It jams',now()-interval '2 days' FROM c UNION ALL SELECT $1,id,'outgoing','Pull it out',now()-interval '1 day' FROM c`,
		workspace, contact, n); err != nil {
		t.Fatal(err)
	}
}

// heldCandidate writes an automatic draft for the customer's email citing the jam article.
func (d draftDesk) candidate(t *testing.T) *ai.Draft {
	t.Helper()
	conversation := create(t, d.api, d.adminA, "/api/v1/conversations", map[string]any{"contact_id": d.contactA, "subject": "Printer jam"})
	d.emailIn(t, d.workspaceA, conversation, "My printer jams on tray two.", "ada@customer-a.example", "pass", "platform")
	return d.writeAutomaticDraft(t, conversation, shadowAnswer("Hi Ada, open tray two and pull the paper out gently.", []string{"kb1"}, "", true))
}

// An article opens after 10 drafts citing it that a person sent nearly as written; a published edit starts
// it over; the next candidate is marked by the gate as it stands (owner decision 29/11/2026).
func TestAnArticleOpensAfterTenDraftsSentAsWrittenAndAnEditStartsItOver(t *testing.T) {
	d := newDraftDesk(t)
	d.autoDraftsOn(t)
	empty := d.readiness(t, d.adminA)
	if empty.Workspace.Gate != store.GateOpen || empty.Workspace.Source != store.WorkspaceGateNone || empty.Workspace.HasImport || len(empty.Articles) != 0 || !empty.Measuring {
		t.Fatalf("empty readiness = %+v", empty)
	}
	d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 9, "3 days"), "sent_unchanged")
	jam := articleGate(d.readiness(t, d.adminA), d.articleA)
	if jam == nil || jam.Title != "Printer paper jams" || jam.Number != d.articleANumber || jam.SentAsWritten != 9 || jam.Needed != 10 || jam.Gate != store.GateClosed {
		t.Fatalf("9 sent as written = %+v", jam)
	}
	if !jam.Public {
		t.Fatalf("a published article for everyone is not public: %+v", jam)
	}
	// A team-only article is listed with what it earned, and says AI never sends from it.
	if _, err := d.pool.Exec(context.Background(), `UPDATE kb_articles SET visibility='agents' WHERE id=$1`, d.articleA); err != nil {
		t.Fatal(err)
	}
	if teamOnly := articleGate(d.readiness(t, d.adminA), d.articleA); teamOnly == nil || teamOnly.Public || teamOnly.SentAsWritten != 9 {
		t.Fatalf("a team-only article = %+v", teamOnly)
	}
	if _, err := d.pool.Exec(context.Background(), `UPDATE kb_articles SET visibility='everyone' WHERE id=$1`, d.articleA); err != nil {
		t.Fatal(err)
	}
	if row := d.shadowOf(t, d.candidate(t).ID); row.Excluded == nil || *row.Excluded != "article_not_ready" {
		t.Fatalf("a candidate of a closed article = %+v", row)
	}
	// A draft a person asked for counts too: every draft AI wrote.
	asked := d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 1, "2 days")
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET automatic=false,auto_send_candidate=NULL,would_auto_send=NULL,auto_send_excluded=NULL WHERE id=$1`, asked[0]); err != nil {
		t.Fatal(err)
	}
	d.decide(t, asked, "sent_unchanged")
	if jam := articleGate(d.readiness(t, d.adminA), d.articleA); jam.SentAsWritten != 10 || jam.Gate != store.GateOpen || jam.Since != nil {
		t.Fatalf("10 sent as written = %+v", jam)
	}
	candidate := d.candidate(t)
	row := d.shadowOf(t, candidate.ID)
	if row.Would == nil || !*row.Would || row.Snapshot == nil || !strings.Contains(*row.Snapshot, `"sent_as_written": 10`) {
		t.Fatalf("a candidate of an open article = %+v", row)
	}
	// A published edit starts the article over.
	updatedAt := queryString(t, d.pool, `SELECT to_char(updated_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"') FROM kb_articles WHERE id=$1`, d.articleA)
	kbCall(t, d.api, http.MethodPatch, "/api/v1/kb/articles/"+d.articleA, map[string]any{"body_md": "Open tray two, then pull the paper out gently.", "updated_at": updatedAt}, d.adminA, http.StatusOK, nil)
	if unpublished := articleGate(d.readiness(t, d.adminA), d.articleA); unpublished.Since != nil || unpublished.Gate != store.GateOpen {
		t.Fatalf("an unpublished change started it over: %+v", unpublished)
	}
	var pending struct {
		UpdatedAt string `json:"updated_at"`
	}
	kbCall(t, d.api, http.MethodGet, "/api/v1/kb/articles/"+d.articleA, nil, d.adminA, http.StatusOK, &pending)
	kbCall(t, d.api, http.MethodPost, "/api/v1/kb/articles/"+d.articleA+"/draft/publish", map[string]any{"updated_at": pending.UpdatedAt}, d.adminA, http.StatusOK, nil)
	edited := articleGate(d.readiness(t, d.adminA), d.articleA)
	if edited.SentAsWritten != 0 || edited.Since == nil || edited.SinceReason == nil || *edited.SinceReason != "edited" || edited.Gate != store.GateClosed {
		t.Fatalf("after a published edit = %+v", edited)
	}
	// The edit was ten minutes ago; ten drafts sent as written since open it again.
	if _, err := d.pool.Exec(context.Background(), `UPDATE kb_article_versions SET created_at=created_at-interval '10 minutes' WHERE article_id=$1 AND created_at>now()-interval '1 minute'`, d.articleA); err != nil {
		t.Fatal(err)
	}
	d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 10, "5 minutes"), "sent_unchanged")
	if again := articleGate(d.readiness(t, d.adminA), d.articleA); again.SentAsWritten != 10 || again.Gate != store.GateOpen {
		t.Fatalf("10 after the edit = %+v", again)
	}
	// A translation's first published version is text nobody proved yet: it starts the article over too.
	// One kept as a draft does not.
	kbCall(t, d.api, http.MethodPut, "/api/v1/help-center/languages", map[string]any{"languages": []map[string]any{{"locale": "fr", "visible": true}, {"locale": "de", "visible": true}}}, d.adminA, http.StatusOK, nil)
	kbCall(t, d.api, http.MethodPost, "/api/v1/kb/articles/"+d.articleA+"/translations", map[string]any{"locale": "de", "title": "Papierstau", "body_md": "Fach zwei öffnen."}, d.adminA, http.StatusCreated, nil)
	if drafted := articleGate(d.readiness(t, d.adminA), d.articleA); drafted.Gate != store.GateOpen {
		t.Fatalf("a translation kept as a draft started it over: %+v", drafted)
	}
	kbCall(t, d.api, http.MethodPost, "/api/v1/kb/articles/"+d.articleA+"/translations", map[string]any{"locale": "fr", "title": "Bourrage papier", "status": "published",
		"body_md": "Ouvrez le bac deux."}, d.adminA, http.StatusCreated, nil)
	if translated := articleGate(d.readiness(t, d.adminA), d.articleA); translated.SentAsWritten != 0 || translated.SinceReason == nil || *translated.SinceReason != "edited" || translated.Gate != store.GateClosed {
		t.Fatalf("after a new translation = %+v", translated)
	}
}

// A draft sent edited, discarded, or answered with another reply neither counts toward an article nor starts
// it over: only what a person sent as written proves it.
func TestAnEditedOrDiscardedDraftNeitherCountsNorResetsTheArticle(t *testing.T) {
	d := newDraftDesk(t)
	d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 10, "3 days"), "sent_unchanged")
	for _, how := range []string{"sent_edited", "discarded", "own_words", "resolved", "superseded", "expired"} {
		d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 1, "1 day"), how)
	}
	if jam := articleGate(d.readiness(t, d.adminA), d.articleA); jam.SentAsWritten != 10 || jam.Gate != store.GateOpen || jam.Since != nil {
		t.Fatalf("after edits and discards = %+v", jam)
	}
}

// A workspace with 300 imported conversations a person answered must pass a replay of them before AI sends;
// one with 299 needs none (owner decision 29/11/2026; the replay comes with #281 PR5).
func TestAWorkspaceWithFewerThanThreeHundredImportedRepliesNeedsNoReplay(t *testing.T) {
	d := newDraftDesk(t)
	d.autoDraftsOn(t)
	d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 10, "3 days"), "sent_unchanged")
	d.seedImported(t, d.workspaceA, d.contactA, 299)
	few := d.readiness(t, d.adminA)
	if few.Workspace.HasImport || few.Workspace.Source != "none" || few.Workspace.Gate != store.GateOpen || few.Workspace.Replay != nil {
		t.Fatalf("299 imported = %+v", few.Workspace)
	}
	if row := d.shadowOf(t, d.candidate(t).ID); row.Would == nil || !*row.Would {
		t.Fatalf("a candidate without enough history to replay = %+v", row)
	}
	d.seedImported(t, d.workspaceA, d.contactA, 1)
	enough := d.readiness(t, d.adminA)
	if !enough.Workspace.HasImport || enough.Workspace.Source != "replay" || enough.Workspace.Gate != store.GateClosed ||
		strings.Join(enough.Workspace.Missing, ",") != "replay" || enough.Workspace.Needed != 300 {
		t.Fatalf("300 imported = %+v", enough.Workspace)
	}
	if row := d.shadowOf(t, d.candidate(t).ID); row.Excluded == nil || *row.Excluded != "workspace_not_ready" {
		t.Fatalf("a candidate of a workspace that needs a replay = %+v", row)
	}
	// Workspace B, with no history, needs none.
	if b := d.readiness(t, d.adminB); b.Workspace.HasImport || b.Workspace.Gate != store.GateOpen {
		t.Fatalf("B = %+v", b.Workspace)
	}
}

// Readiness counts only its own workspace: B's page shows none of A's articles, and a token without
// ai_settings:read is refused.
func TestAutoAnswerReadinessNeverCrossesWorkspaces(t *testing.T) {
	d := newDraftDesk(t)
	d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 30, "1 day"), "sent_unchanged")
	if a := d.readiness(t, d.adminA); len(a.Articles) != 1 || a.Articles[0].SentAsWritten != 30 {
		t.Fatalf("A = %+v", a)
	}
	if b := d.readiness(t, d.adminB); len(b.Articles) != 0 || b.Measuring {
		t.Fatalf("B sees A's articles: %+v", b)
	}
	token := customToken(t, d.api, d.adminA, "Reader", "conversations:read")
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, token, nil), http.StatusForbidden, "permission_missing")
	reader := customToken(t, d.api, d.adminA, "AI reader", "ai_settings:read")
	var readiness store.AutoAnswerReadiness
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, reader, nil), &readiness)
	if len(readiness.Articles) != 1 || readiness.Articles[0].SentAsWritten != 30 {
		t.Fatalf("token readiness = %+v", readiness)
	}
}

// Results shows the shadow numbers to the team, from the drafts a person decided, with the conversations
// behind each number; a share link and the other workspace see none of them.
func TestResultsShowShadowNumbersToTheTeamOnly(t *testing.T) {
	d := newDraftDesk(t)
	right := d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 3, "1 day")
	d.decide(t, right, "sent_unchanged")
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET would_auto_send=true,auto_send_excluded=NULL WHERE id=ANY($1::uuid[])`, right); err != nil {
		t.Fatal(err)
	}
	d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 2, "1 day"), "sent_edited")
	// Still waiting for a person: counted nowhere.
	d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 4, "1 day")
	runResultsWorker(t, d.pool)

	var page struct {
		Current struct {
			ID      string `json:"id"`
			Windows map[string]struct {
				AI struct {
					Shadow *struct {
						Eligible  int    `json:"eligible"`
						WouldSend int    `json:"would_send"`
						Right     int    `json:"right"`
						Timezone  string `json:"timezone"`
						Coverage  *float64
						Days      []struct {
							Date     string `json:"date"`
							Eligible int    `json:"eligible"`
						}
					} `json:"shadow"`
				} `json:"ai"`
			} `json:"windows"`
		} `json:"current"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/results", nil, d.adminA, nil), &page)
	shadow := page.Current.Windows["7d"].AI.Shadow
	if shadow == nil || shadow.Eligible != 5 || shadow.WouldSend != 3 || shadow.Right != 3 || shadow.Coverage == nil || *shadow.Coverage != 0.6 || len(shadow.Days) != 7 {
		t.Fatalf("7d shadow = %+v", shadow)
	}
	if code, listed := listedIDs(t, d.api, d.adminA, "result="+page.Current.ID+":7d.ai_shadow_would_send"); code != http.StatusOK || len(listed) != 3 {
		t.Fatalf("conversations behind would_send = %d %v", code, listed)
	}
	if code, listed := listedIDs(t, d.api, d.adminB, "result="+page.Current.ID+":7d.ai_shadow_would_send"); code == http.StatusOK && len(listed) != 0 {
		t.Fatalf("B lists A's conversations: %v", listed)
	}

	shared := openShared(t, d.api, createShareLink(t, d.api, d.adminA))
	if strings.Contains(shared.Body.String(), "shadow") {
		t.Fatalf("the share link shows shadow numbers: %s", shared.Body.String())
	}
	var other struct {
		Current *struct {
			Windows map[string]struct {
				AI *struct {
					Shadow *struct{ Eligible int } `json:"shadow"`
				} `json:"ai"`
			} `json:"windows"`
		} `json:"current"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/results", nil, d.adminB, nil), &other)
	if other.Current != nil {
		if ai := other.Current.Windows["7d"].AI; ai != nil && ai.Shadow != nil && ai.Shadow.Eligible != 0 {
			t.Fatalf("B counts A's drafts: %+v", ai.Shadow)
		}
	}
}

// The export keeps what shadow auto-answer recorded on each draft, gate included (no lock-in).
func TestTheExportKeepsTheShadowMarks(t *testing.T) {
	d := newDraftDesk(t)
	ids := d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 1, "1 day")
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_drafts SET would_auto_send=true,auto_send_excluded=NULL,
		gate_snapshot='{"at":"2026-11-28T10:00:00Z","workspace":{"labels":300},"articles":[]}' WHERE id=$1`, ids[0]); err != nil {
		t.Fatal(err)
	}
	response := request(t, d.api, http.MethodGet, "/api/v1/export", nil, d.adminA, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("export = %d", response.Code)
	}
	for _, line := range ndjsonLines(t, unzip(t, response.Body.Bytes())["ai-drafts.ndjson"]) {
		if line["id"] != ids[0] {
			continue
		}
		snapshot, _ := line["gate_snapshot"].(map[string]any)
		if line["auto_send_candidate"] != true || line["would_auto_send"] != true || line["auto_send_excluded"] != nil || snapshot == nil || snapshot["at"] != "2026-11-28T10:00:00Z" {
			t.Fatalf("exported draft = %v", line)
		}
		return
	}
	t.Fatal("the export lost the draft")
}
