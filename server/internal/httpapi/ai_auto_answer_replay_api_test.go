package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// check is a replay to seed: who started it (purpose), on which model (empty: the one drafts use now),
// and how many questions of each kind it found.
type check struct {
	purpose, model, knowledge, state, finished string
	sendable, handed, wrong, noReply, lookup   int
}

// seedCheck writes a finished replay of workspace A over imported conversations no earlier seeded run
// replayed: sendable rows cite the jam article and are close, handed ones found information missing, wrong
// ones are partly right, noReply ones needed no reply; lookup of the drafted ones needed a lookup.
func (d draftDesk) seedCheck(t *testing.T, c check) string {
	t.Helper()
	ctx := context.Background()
	if c.purpose == "" {
		c.purpose = autoanswer.ReplayGatePurpose
	}
	if c.knowledge == "" {
		c.knowledge = "as_of_reply"
	}
	if c.state == "" {
		c.state = "finished"
	}
	if c.finished == "" {
		c.finished = "now()"
	}
	var source, provider, model string
	if err := d.pool.QueryRow(ctx, `SELECT CASE WHEN uses_server THEN 'server' ELSE 'provider' END,COALESCE(provider_id::text,''),model FROM ai_slots
		WHERE workspace_id=$1 AND slot='draft'`, d.workspaceA).Scan(&source, &provider, &model); err != nil {
		t.Fatal(err)
	}
	if c.model != "" {
		model = c.model
	}
	finished := "NULL"
	if c.state == "finished" || c.state == "failed" || c.state == "cancelled" {
		finished = c.finished
	}
	var run string
	if err := d.pool.QueryRow(ctx, `INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,draft_source,
			draft_provider_id,draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,created_at,started_at,finished_at,purpose)
		VALUES($1,$2,'manual',$3,400,400,400,400,$4,NULLIF($5,'')::uuid,'Team key',$6,'low','server','Colliedesk AI','claude-haiku-5-5','grade-1',now(),now(),`+finished+`,$7)
		RETURNING id::text`, d.workspaceA, c.state, c.knowledge, source, provider, model, c.purpose).Scan(&run); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	// Positions: the ones needing no reply first, then sendable, handed, wrong.
	a := c.noReply
	b := a + c.sendable
	h := b + c.handed
	total := h + c.wrong
	if _, err := d.pool.Exec(ctx, `WITH pick AS (
			SELECT cv.id, (SELECT m.id FROM messages m WHERE m.workspace_id=cv.workspace_id AND m.conversation_id=cv.id AND m.kind='outgoing' LIMIT 1) AS reply,
				row_number() OVER (ORDER BY cv.id) AS n
			FROM conversations cv WHERE cv.workspace_id=$1 AND cv.channel='imported'
				AND NOT EXISTS (SELECT 1 FROM ai_backtest_rows x WHERE x.workspace_id=cv.workspace_id AND x.conversation_id=cv.id)
			ORDER BY cv.id LIMIT $3)
		INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,reply_needed,has_missing_info,score,cause)
		SELECT $1,$2,id,n,reply,now()-interval '1 day','scored',n>$4,n>$5 AND n<=$6,CASE WHEN n<=$6 THEN 'close' ELSE 'partly' END,
			CASE WHEN n>$4 AND n<=$4+$7 THEN 'needed_lookup' END
		FROM pick`, d.workspaceA, run, total, a, b, h, c.lookup); err != nil {
		t.Fatalf("seed rows: %v", err)
	}
	if _, err := d.pool.Exec(ctx, `INSERT INTO ai_backtest_sources(workspace_id,run_id,conversation_id,position,kb_article_id)
		SELECT workspace_id,run_id,conversation_id,1,$3 FROM ai_backtest_rows WHERE workspace_id=$1 AND run_id=$2 AND reply_needed`, d.workspaceA, run, d.articleA); err != nil {
		t.Fatalf("seed sources: %v", err)
	}
	if got := queryString(t, d.pool, `SELECT count(*)::text FROM ai_backtest_rows WHERE run_id=$1`, run); got != fmt.Sprint(total) {
		t.Fatalf("seeded %s rows of %d: seed more imported conversations", got, total)
	}
	return run
}

func workspaceGate(t *testing.T, d draftDesk) store.AutoAnswerWorkspaceGate {
	t.Helper()
	return d.readiness(t, d.adminA).Workspace
}

// A workspace with history earns its check only from "Run the replay": the newest finished one on the
// model drafts use now, with 300 drafted and none wrong. A newer check with a wrong closes it again, and a
// backtest people start themselves never opens or closes it (owner decision 29/11/2026, #281 Q19, Q22).
func TestTheWorkspaceGateOpensOnlyOnAReplayOfThreeHundredWithNoneWrong(t *testing.T) {
	d := newDraftDesk(t)
	d.seedImported(t, d.workspaceA, d.contactA, 2500)
	if w := workspaceGate(t, d); !w.HasImport || w.Source != store.WorkspaceGateReplay || w.Gate != store.GateClosed || w.Replay != nil ||
		strings.Join(w.Missing, ",") != store.ReplayMissing {
		t.Fatalf("before any check = %+v", w)
	}
	// 299 drafted: too few, whatever the judge said.
	few := d.seedCheck(t, check{sendable: 250, handed: 49, noReply: 40, finished: "now()-interval '5 days'"})
	if w := workspaceGate(t, d); w.Gate != store.GateClosed || strings.Join(w.Missing, ",") != store.ReplayTooFew || w.Replay == nil || w.Replay.RunID != few ||
		w.Replay.Drafted != 299 || w.Replay.Sendable != 250 || w.Replay.Handed != 49 || w.Replay.Wrong != 0 {
		t.Fatalf("299 drafted = %+v %+v", w, w.Replay)
	}
	// 300 and one partly right: wrong.
	d.seedCheck(t, check{sendable: 250, handed: 50, wrong: 1, finished: "now()-interval '4 days'"})
	if w := workspaceGate(t, d); w.Gate != store.GateClosed || strings.Join(w.Missing, ",") != store.ReplayHadWrong || w.Replay.Wrong != 1 || w.Replay.Drafted != 301 {
		t.Fatalf("one wrong = %+v %+v", w, w.Replay)
	}
	// A backtest people started, newer and perfect, decides nothing.
	backtest := d.seedCheck(t, check{purpose: "backtest", sendable: 300, finished: "now()-interval '3 days'"})
	if w := workspaceGate(t, d); w.Gate != store.GateClosed || w.Replay.RunID == backtest {
		t.Fatalf("a backtest decided the gate: %+v", w)
	}
	// Nor does a check that read today's articles, or one still running.
	d.seedCheck(t, check{knowledge: "current", sendable: 300, finished: "now()-interval '2 days'"})
	d.seedCheck(t, check{state: "running", sendable: 300})
	if w := workspaceGate(t, d); w.Gate != store.GateClosed || strings.Join(w.Missing, ",") != store.ReplayHadWrong {
		t.Fatalf("a check of today's articles or a live one decided it: %+v", w)
	}
	pass := d.seedCheck(t, check{sendable: 280, handed: 20, noReply: 30, finished: "now()-interval '1 day'"})
	open := workspaceGate(t, d)
	if open.Gate != store.GateOpen || len(open.Missing) != 0 || open.Replay.RunID != pass || open.Replay.Drafted != 300 || open.Source != store.WorkspaceGateReplay {
		t.Fatalf("300 drafted, none wrong = %+v %+v", open, open.Replay)
	}
	if open.Replay.Drafted != open.Replay.Sendable+open.Replay.Handed+open.Replay.Wrong {
		t.Fatalf("drafted is not handed + sendable + wrong: %+v", open.Replay)
	}
	// A newer check with a wrong closes it again.
	d.seedCheck(t, check{sendable: 299, wrong: 1})
	if w := workspaceGate(t, d); w.Gate != store.GateClosed || strings.Join(w.Missing, ",") != store.ReplayHadWrong {
		t.Fatalf("a newer wrong check = %+v", w)
	}
}

// openReplayGate gives workspace A imported history and a check that passed, so auto-answer may send.
func (d draftDesk) openReplayGate(t *testing.T) string {
	t.Helper()
	d.seedImported(t, d.workspaceA, d.contactA, 1000)
	run := d.seedCheck(t, check{sendable: 300})
	if w := workspaceGate(t, d); w.Gate != store.GateOpen {
		t.Fatalf("the check did not open the gate: %+v", w)
	}
	return run
}

// Another model of the same provider keeps the level an admin chose, and closes the workspace's check
// until a check passes on the new model; then AI sends again without anyone raising it (#281 Q23).
func TestAModelChangeKeepsTheLevelAndClosesTheReplayGateUntilANewRunPasses(t *testing.T) {
	d := newDraftDesk(t)
	checked := d.openReplayGate(t)
	d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 10, "2 days"), "sent_unchanged")
	d.autoSendOn(t)
	conversation, held := d.heldDraft(t)
	provider := d.providerID(t, d.adminA)
	kbCall(t, d.api, http.MethodPatch, "/api/v1/ai/providers/"+provider, map[string]any{"models": []string{"claude-sonnet-5-5", "claude-opus-5-5"}}, d.adminA, http.StatusOK, nil)
	kbCall(t, d.api, http.MethodPut, "/api/v1/ai/slots/draft", map[string]any{"source": "provider", "provider_id": provider, "enabled": true, "model": "claude-opus-5-5"},
		d.adminA, http.StatusOK, nil)
	if level := queryString(t, d.pool, `SELECT default_level FROM ai_slots WHERE workspace_id=$1 AND slot='draft'`, d.workspaceA); level != "auto" {
		t.Fatalf("another model changed the level to %s", level)
	}
	w := workspaceGate(t, d)
	if w.Gate != store.GateClosed || strings.Join(w.Missing, ",") != store.ReplayOtherModel || w.Replay == nil || w.Replay.RunID != checked ||
		w.Replay.Model != "claude-sonnet-5-5" || w.DraftsModel == nil || *w.DraftsModel != "claude-opus-5-5" {
		t.Fatalf("after another model = %+v", w)
	}
	var r store.AutoAnswerReadiness
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &r)
	if r.AutoSend.LockedReason == nil || *r.AutoSend.LockedReason != "workspace_not_ready" {
		t.Fatalf("locked reason = %v", r.AutoSend.LockedReason)
	}
	// The reply on hold stops: its model was never checked.
	d.dueNow(t, held.ID)
	d.sendDue(t)
	if row := d.autoSendOf(t, held.ID); row.Reason == nil || *row.Reason != "workspace_not_ready" || outgoing(t, d, conversation) != "0" {
		t.Fatalf("the hold on another model = %+v", row)
	}
	// A check on the new model opens it again, with the level as it was.
	d.seedCheck(t, check{sendable: 300})
	if w := workspaceGate(t, d); w.Gate != store.GateOpen || w.Replay.Model != "claude-opus-5-5" {
		t.Fatalf("after a check on the new model = %+v", w)
	}
	_, again := d.heldDraft(t)
	if row := d.autoSendOf(t, again.ID); row.At == nil {
		t.Fatalf("AI does not hold a reply again: %+v", row)
	}
}

// "Auto-answer can be switched on only when that replay has 0 wrong answers" (owner): when the checks that
// did not pass leave too little history for another, a workspace whose last check had a wrong answer stays
// locked, keeps that check shown (so its wrong answers can be read and their articles fixed) and says how
// many more resolved conversations a new check needs. Once that many resolved, it may check again.
func TestWhenTheHistoryIsUsedUpAfterAWrongAnswerAutoStaysLockedUntilEnoughNewConversationsResolve(t *testing.T) {
	d := newDraftDesk(t)
	d.seedImported(t, d.workspaceA, d.contactA, 650)
	d.seedCheck(t, check{sendable: 290, wrong: 10, finished: "now()-interval '2 days'"})
	if w := workspaceGate(t, d); w.Gate != store.GateClosed || w.HistoryUsedUp || w.ResolvedToRecheck != 0 {
		t.Fatalf("350 left = %+v", w)
	}
	last := d.seedCheck(t, check{sendable: 296, wrong: 4})
	w := workspaceGate(t, d)
	if w.Gate != store.GateClosed || !w.HistoryUsedUp || w.Source != store.WorkspaceGateReplay || strings.Join(w.Missing, ",") != store.ReplayHadWrong ||
		w.Replay == nil || w.Replay.RunID != last || w.Replay.Wrong != 4 || w.ResolvedToRecheck != 249 {
		// 51 left: the 50 imported ones and the desk's own solved conversation.
		t.Fatalf("51 left = %+v %+v", w, w.Replay)
	}
	var r store.AutoAnswerReadiness
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &r)
	if r.AutoSend.LockedReason == nil || *r.AutoSend.LockedReason != "workspace_not_ready" {
		t.Fatalf("locked reason = %v", r.AutoSend.LockedReason)
	}
	// Its wrong answers are listed.
	var page struct {
		Total int `json:"total"`
	}
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+last+"/rows?auto_answer=wrong", nil, d.adminA, nil), &page)
	if page.Total != 4 {
		t.Fatalf("wrong rows = %d", page.Total)
	}
	// 250 more resolved: a new check can run (still locked until it passes).
	d.seedImported(t, d.workspaceA, d.contactA, 250)
	if w := workspaceGate(t, d); w.Gate != store.GateClosed || w.HistoryUsedUp || w.ResolvedToRecheck != 0 || strings.Join(w.Missing, ",") != store.ReplayHadWrong {
		t.Fatalf("300 left = %+v", w)
	}
}

// A cheap check that drafted too few after a wrong one never lifts the lock: with the history used up, any
// earlier check with a wrong answer keeps it closed, and readiness shows that check (#281 B10).
func TestACheckThatDraftedTooFewAfterAWrongOneNeverLiftsTheLock(t *testing.T) {
	d := newDraftDesk(t)
	d.seedImported(t, d.workspaceA, d.contactA, 600)
	wrong := d.seedCheck(t, check{sendable: 290, wrong: 10, finished: "now()-interval '2 days'"})
	d.seedCheck(t, check{sendable: 150, handed: 20, noReply: 80, finished: "now()-interval '1 day'"})
	w := workspaceGate(t, d)
	if w.Gate != store.GateClosed || strings.Join(w.Missing, ",") != store.ReplayHadWrong || !w.HistoryUsedUp || w.Source != store.WorkspaceGateReplay ||
		w.Replay == nil || w.Replay.RunID != wrong || w.Replay.Wrong != 10 || w.ResolvedToRecheck != 249 {
		t.Fatalf("too few after a wrong one = %+v %+v", w, w.Replay)
	}
	// Even on another model: no check since passed.
	if _, err := d.pool.Exec(context.Background(), `UPDATE ai_slots SET model='claude-opus-5-5' WHERE workspace_id=$1 AND slot='draft'`, d.workspaceA); err != nil {
		t.Fatal(err)
	}
	if w := workspaceGate(t, d); w.Gate != store.GateClosed || strings.Join(w.Missing, ",") != store.ReplayHadWrong {
		t.Fatalf("another model after a wrong check = %+v", w)
	}
}

// "At least 300 past questions" (owner): a check with no wrong answer that drafted too few proves nothing
// either. With the history used up it stays locked, shown with what a new check needs; only a workspace
// without that history earns the gate from its articles alone.
func TestWhenTheHistoryIsUsedUpAfterACheckThatDraftedTooFewAutoStaysLocked(t *testing.T) {
	d := newDraftDesk(t)
	d.seedImported(t, d.workspaceA, d.contactA, 320)
	few := d.seedCheck(t, check{sendable: 200, handed: 20, noReply: 80})
	w := workspaceGate(t, d)
	if w.Gate != store.GateClosed || !w.HistoryUsedUp || w.Source != store.WorkspaceGateReplay || strings.Join(w.Missing, ",") != store.ReplayTooFew ||
		w.Replay == nil || w.Replay.RunID != few || w.Replay.Drafted != 220 || w.ResolvedToRecheck != 279 {
		// 21 left: the 20 imported ones and the desk's own solved conversation.
		t.Fatalf("too few, none wrong, 21 left = %+v %+v", w, w.Replay)
	}
	var r store.AutoAnswerReadiness
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/draft/readiness", nil, d.adminA, nil), &r)
	if r.AutoSend.LockedReason == nil || *r.AutoSend.LockedReason != "workspace_not_ready" {
		t.Fatalf("locked reason = %v", r.AutoSend.LockedReason)
	}
}

// A replayed question is judged by the same rules, in the same order, as a live draft (autoanswer.Excluded):
// the SQL that counts a check and lists its rows gives every combination of facts the class Excluded gives.
func TestReplayCoverageAndPrecisionUseTheSameCandidateRulesAsLive(t *testing.T) {
	d := newDraftDesk(t)
	ctx := context.Background()
	d.seedImported(t, d.workspaceA, d.contactA, 100)
	run := d.seedCheck(t, check{})
	excluded := kbArticle(t, d.api, d.adminA, map[string]any{"collection_id": queryString(t, d.pool, `SELECT id::text FROM kb_collections WHERE workspace_id=$1 LIMIT 1`, d.workspaceA),
		"title": "Team only", "body_md": "Internal.", "status": "published"})
	kbCall(t, d.api, http.MethodPost, "/api/v1/kb/articles/"+excluded.ID+"/ai-exclusion", nil, d.adminA, http.StatusOK, nil)
	conversations, err := d.pool.Query(ctx, `SELECT c.id::text,(SELECT m.id::text FROM messages m WHERE m.conversation_id=c.id AND m.kind='outgoing' LIMIT 1)
		FROM conversations c WHERE c.workspace_id=$1 AND c.channel='imported' ORDER BY c.id`, d.workspaceA)
	if err != nil {
		t.Fatal(err)
	}
	type pick struct{ id, reply string }
	var picks []pick
	for conversations.Next() {
		var p pick
		if err := conversations.Scan(&p.id, &p.reply); err != nil {
			t.Fatal(err)
		}
		picks = append(picks, p)
	}
	conversations.Close()
	type source struct {
		name             string
		article, locale  string
		fromConversation bool
	}
	sources := []source{{name: "public article", article: d.articleA}, {name: "a hidden translation", article: d.articleA, locale: "fr"},
		{name: "a solved conversation", fromConversation: true}, {name: "nothing"}, {name: "an article AI may not use", article: excluded.ID}}
	want := map[string]int{}
	n := 0
	for _, needed := range []bool{true, false} {
		for _, missing := range []bool{false, true} {
			for _, warnings := range []int{0, 1} {
				for _, s := range sources {
					for _, score := range []string{"close", "partly"} {
						p := picks[n]
						n++
						if _, err := d.pool.Exec(ctx, `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,reply_needed,
								has_missing_info,warning_count,score) VALUES($1,$2,$3,$4,$5,now()-interval '1 day','scored',$6,$7,$8,$9)`,
							d.workspaceA, run, p.id, n, p.reply, needed, missing, warnings, score); err != nil {
							t.Fatal(err)
						}
						if s.article != "" || s.fromConversation {
							if _, err := d.pool.Exec(ctx, `INSERT INTO ai_backtest_sources(workspace_id,run_id,conversation_id,position,kb_article_id,kb_locale,source_conversation_id)
								VALUES($1,$2,$3,1,NULLIF($4,'')::uuid,NULLIF($5,''),CASE WHEN $6 THEN $7::uuid END)`,
								d.workspaceA, run, p.id, s.article, s.locale, s.fromConversation, d.solvedA); err != nil {
								t.Fatal(err)
							}
						}
						facts := autoanswer.Facts{ReplyNeeded: needed, Email: true, MissingInfo: missing, Warnings: warnings, Open: true, SenderOK: true,
							Public: s.name == "public article" || s.name == "nothing"}
						if s.article != "" {
							facts.Articles = 1
						}
						class := ""
						switch {
						case !needed:
						case autoanswer.Excluded(facts) != "":
							class = autoanswer.ReplayHanded
						case score == "close":
							class = autoanswer.ReplaySendable
						default:
							class = autoanswer.ReplayWrong
						}
						want[p.id] = len(want)
						got := queryString(t, d.pool, `SELECT COALESCE((`+autoanswer.ReplayRowSQL+`),'') FROM ai_backtest_rows b WHERE b.run_id=$1 AND b.conversation_id=$2`, run, p.id)
						if got != class {
							t.Errorf("needed %v, missing %v, %d warnings, %s, %s: %q, Excluded says %q", needed, missing, warnings, s.name, score, got, class)
						}
					}
				}
			}
		}
	}
	// A reply written under a procedure is never sent by AI, however good the rest of it is (#825).
	procedural := picks[n]
	if _, err := d.pool.Exec(ctx, `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,reply_needed,
			has_missing_info,warning_count,score,procedure_id,procedure_version) VALUES($1,$2,$3,$4,$5,now()-interval '1 day','scored',true,false,0,'close',gen_random_uuid(),1)`,
		d.workspaceA, run, procedural.id, n+1, procedural.reply); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(ctx, `INSERT INTO ai_backtest_sources(workspace_id,run_id,conversation_id,position,kb_article_id) VALUES($1,$2,$3,1,$4)`,
		d.workspaceA, run, procedural.id, d.articleA); err != nil {
		t.Fatal(err)
	}
	want[procedural.id] = len(want)
	class := autoanswer.ReplayHanded
	if autoanswer.Excluded(autoanswer.Facts{ReplyNeeded: true, Email: true, Procedure: true, Articles: 1, Public: true, Open: true, SenderOK: true}) == "" {
		class = autoanswer.ReplaySendable
	}
	if got := queryString(t, d.pool, `SELECT `+autoanswer.ReplayRowSQL+` FROM ai_backtest_rows b WHERE b.run_id=$1 AND b.conversation_id=$2`, run, procedural.id); got != class {
		t.Errorf("under a procedure: %q, Excluded says %q", got, class)
	}
	// The report's numbers and the lists they open agree.
	var replay store.AutoAnswerReplay
	decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run+"/auto-answer", nil, d.adminA, nil), &replay)
	if replay.Drafted != replay.Sendable+replay.Handed+replay.Wrong || replay.Drafted != 41 || replay.Sendable != 1 || replay.Wrong != 1 {
		t.Fatalf("replay = %+v", replay)
	}
	for class, number := range map[string]int{"sendable": replay.Sendable, "handed": replay.Handed, "wrong": replay.Wrong} {
		var page struct {
			Total int `json:"total"`
		}
		decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run+"/rows?auto_answer="+class, nil, d.adminA, nil), &page)
		if page.Total != number {
			t.Errorf("%s lists %d, counts %d", class, page.Total, number)
		}
	}
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run+"/rows?auto_answer=maybe", nil, d.adminA, nil), http.StatusBadRequest, "invalid_request")
}

// The report of a replay says what auto-answer reads from it: its four numbers, whether it decides and
// opens the workspace's check, why a backtest never does, and that over a fifth of its questions needed a
// lookup or an action (#281 R7, #104). Workspace B reads none of A's.
func TestReplayReportCountsTicketsThatNeedAnActionSeparately(t *testing.T) {
	d := newDraftDesk(t)
	d.seedImported(t, d.workspaceA, d.contactA, 1200)
	backtest := d.seedCheck(t, check{purpose: "backtest", sendable: 280, handed: 20, lookup: 60})
	gate := d.seedCheck(t, check{sendable: 290, handed: 10, lookup: 61, noReply: 5})
	read := func(run, token string) store.AutoAnswerReplay {
		var replay store.AutoAnswerReplay
		decode(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+run+"/auto-answer", nil, token, nil), &replay)
		return replay
	}
	b := read(backtest, d.adminA)
	if b.NotAGate != "backtest" || b.Decides || b.Opens || b.NeedsAction != 60 || b.NeedsActions || b.Needed != 300 {
		t.Fatalf("a backtest = %+v", b)
	}
	g := read(gate, d.adminA)
	if g.JudgeModel != "claude-haiku-5-5" || g.NotAGate != "" || !g.Decides || !g.Opens || g.Drafted != 300 || g.NeedsAction != 61 || !g.NeedsActions || g.Workspace.Gate != store.GateOpen {
		t.Fatalf("the check = %+v", g)
	}
	for _, path := range []string{"/auto-answer", "/rows?auto_answer=wrong"} {
		wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/"+gate+path, nil, d.adminB, nil), http.StatusNotFound, "not_found")
	}
	wantResponse(t, request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/not-a-run/auto-answer", nil, d.adminA, nil), http.StatusNotFound, "not_found")
	if w := d.readiness(t, d.adminB).Workspace; w.Replay != nil || w.HasImport {
		t.Fatalf("B reads A's check: %+v", w)
	}
}

// Replayed questions prove the workspace, never an article: an article earns its part only from live
// drafts a person sent as written (owner decision 29/11/2026, point 2).
func TestReplayNeverCountsForAnArticle(t *testing.T) {
	d := newDraftDesk(t)
	d.openReplayGate(t)
	d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 1, "2 days"), "sent_unchanged")
	if a := articleGate(d.readiness(t, d.adminA), d.articleA); a == nil || a.SentAsWritten != 1 || a.Gate != store.GateClosed {
		t.Fatalf("300 replayed questions citing it = %+v", a)
	}
}

// "Run the replay" checks the workspace on conversations no earlier check that did not pass replayed (the
// same ones would repeat the same answers), as of each reply, with the model drafts use; the estimate says
// how many it leaves out. A backtest people start takes the newest conversations, as always (#281 Q22).
func TestAGateRunSkipsWhatAFailedCheckReplayedAndABacktestTakesTheNewest(t *testing.T) {
	d := newBacktestDesk(t)
	ctx := context.Background()
	// An earlier check, which did not pass, replayed the two newest.
	var failed string
	if err := d.pool.QueryRow(ctx, `INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,draft_source,
			draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,started_at,finished_at,purpose)
		VALUES($1,'finished','manual','as_of_reply',400,2,22,22,'provider','Team key','claude-sonnet-5-5','low','server','Colliedesk AI','claude-haiku-5-5','grade-1',
			now(),now(),'auto_answer_gate') RETURNING id::text`, d.workspaceA).Scan(&failed); err != nil {
		t.Fatal(err)
	}
	for i, conversation := range d.replayed[:2] {
		if _, err := d.pool.Exec(ctx, `INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,reply_needed,has_missing_info,score)
			SELECT $1,$2,$3,$4,id,created_at,'scored',true,false,'partly' FROM messages WHERE conversation_id=$3 AND kind='outgoing' ORDER BY created_at LIMIT 1`,
			d.workspaceA, failed, conversation, i+1); err != nil {
			t.Fatal(err)
		}
	}
	backtest := d.estimate(t, d.adminA, nil)
	if backtest.Purpose != "backtest" || backtest.SkippedChecked != 0 || backtest.Available != 22 {
		t.Fatalf("a backtest's estimate = %+v", backtest)
	}
	gate := d.estimate(t, d.adminA, map[string]any{"purpose": "auto_answer_gate"})
	if gate.Purpose != "auto_answer_gate" || gate.SkippedChecked != 2 || gate.Available != 20 || gate.RequestedSize != 400 || gate.SampleSize != 20 ||
		gate.Knowledge != "as_of_reply" {
		t.Fatalf("a check's estimate = %+v", gate)
	}
	// The check grades with the drafts' own judge: a lenient one of a person's choosing would prove nothing.
	for _, query := range []string{"purpose=auto_answer_gate&sample_size=50", "purpose=auto_answer_gate&knowledge=current", "purpose=auto_answer_gate&sample_of=" + failed,
		"purpose=auto_answer_gate&judge_source=server&judge_model=claude-haiku-5-5", "purpose=maybe"} {
		response := request(t, d.api, http.MethodGet, "/api/v1/ai/backtests/estimate?"+query, nil, d.adminA, nil)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "purpose") && !strings.Contains(response.Body.String(), "leave sample_size") {
			t.Errorf("%s: %d %s", query, response.Code, response.Body.String())
		}
	}
	run := d.start(t, d.adminA, map[string]any{"purpose": "auto_answer_gate"})
	if run.Purpose != "auto_answer_gate" || run.Knowledge != "as_of_reply" {
		t.Fatalf("the check = %+v", run)
	}
	replayed := func(run string) string {
		return queryString(t, d.pool, `SELECT count(*) FILTER (WHERE conversation_id::text = ANY($2))::text||'/'||count(*)::text FROM ai_backtest_rows WHERE run_id=$1`,
			run, d.replayed[:2])
	}
	if got := replayed(run.ID); got != "0/20" {
		t.Fatalf("the check replayed %s of the skipped ones", got)
	}
	kbCall(t, d.api, http.MethodPatch, "/api/v1/ai/backtests/"+run.ID, map[string]any{"state": "cancelled"}, d.adminA, http.StatusOK, nil)
	if newest := d.start(t, d.adminA, nil); newest.Purpose != "backtest" || replayed(newest.ID) != "2/22" {
		t.Fatalf("a backtest after a check = %+v, %s", newest, replayed(newest.ID))
	}
}

// Once the workspace's check passed, a wrong answer AI sent later starts its articles over and leaves the
// workspace's check open: only another model or a newer check with a wrong closes it (#281 §11.8).
func TestAWrongAfterTheWorkspaceGateOpenedResetsOnlyItsArticles(t *testing.T) {
	d := newDraftDesk(t)
	d.openReplayGate(t)
	d.decide(t, d.seedCandidates(t, d.workspaceA, d.contactA, []string{d.articleA}, 10, "2 days"), "sent_unchanged")
	d.autoSendOn(t)
	conversation, draft, _ := d.sentByAI(t)
	kbCall(t, d.api, http.MethodPut, "/api/v1/conversations/"+conversation+"/ai-drafts/"+draft+"/check", map[string]any{"verdict": "wrong"}, d.adminA, http.StatusOK, nil)
	r := d.readiness(t, d.adminA)
	if a := articleGate(r, d.articleA); a.SentAsWritten != 0 || a.SinceReason == nil || *a.SinceReason != "check_wrong" || a.Gate != store.GateClosed {
		t.Fatalf("the article after a wrong = %+v", a)
	}
	if r.Workspace.Gate != store.GateOpen || r.Workspace.Source != store.WorkspaceGateReplay {
		t.Fatalf("a wrong answer closed the workspace's check: %+v", r.Workspace)
	}
}
