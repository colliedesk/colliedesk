package results

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

var historyTo = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

// historyTickets builds tickets t<from>..t<to>, each solved or not with replies team replies.
func historyTickets(from, to int, solved bool, replies int) []HistoryTicket {
	var out []HistoryTicket
	for i := from; i <= to; i++ {
		out = append(out, HistoryTicket{ID: fmt.Sprintf("t%d", i), Solved: solved, Replies: replies, Created: historyTo.AddDate(0, 0, -30)})
	}
	return out
}

func ids(from, to int) []string {
	var out []string
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf("t%d", i))
	}
	return out
}

func scores(close, partly, off int) map[string]string {
	out := map[string]string{}
	n := 0
	for _, row := range []struct {
		score string
		count int
	}{{"close", close}, {"partly", partly}, {"off", off}} {
		for range row.count {
			n++
			out[fmt.Sprintf("row-%s-%d", row.score, n)] = row.score
		}
	}
	return out
}

// historyBase is a history worked out by hand: 36 tickets of 90 days, 30 of them solved with a reply.
func historyBase() HistoryInput {
	in := HistoryInput{Source: "freshdesk:account:1", Read: HistoryReady, From: historyTo.AddDate(0, 0, -90), To: historyTo,
		Oldest: historyTo.AddDate(0, 0, -100)}
	in.Tickets = slices.Concat(historyTickets(1, 30, true, 1), historyTickets(31, 33, true, 0), historyTickets(34, 36, false, 1))
	for i, minutes := range []int{10, 20, 6, 4, 30} {
		in.Tickets[i].LoggedMinutes = minutes
	}
	in.Tickets[1].Replies = 2
	in.Answered = map[string]string{}
	for _, id := range append(ids(1, 6), "t31") {
		in.Answered[id] = "art-pub"
	}
	in.Gaps = []HistoryGap{
		// t1 is already answered by an article: it counts once, under the article.
		{ID: "gap-none", Tickets: append(ids(7, 12), "t1")},
		{ID: "gap-draft", Article: &HistoryArticle{ID: "art-draft"}, Tickets: ids(13, 15)},
		{ID: "gap-later", Article: &HistoryArticle{ID: "art-later", Published: true}, Tickets: ids(17, 20)},
		// One ticket is no repeat question.
		{ID: "gap-one", Article: &HistoryArticle{ID: "art-other", Published: true}, Tickets: ids(16, 16)},
		// Solved without a reply: a question, but no minutes to save.
		{ID: "gap-silent", Tickets: ids(32, 33)},
	}
	// art-pub could be read before the tickets; the others only after them.
	in.ReadableSince = map[string]time.Time{"art-pub": historyTo.AddDate(0, 0, -200), "art-draft": historyTo, "art-later": historyTo, "art-other": historyTo}
	in.Backtest = &HistoryBacktest{ID: "run-1", Scores: scores(10, 10, 5)}
	in.Backtest.Scores["t1"], in.Backtest.Scores["t2"], in.Backtest.Scores["t7"] = "close", "partly", "close"
	delete(in.Backtest.Scores, "row-close-1")
	delete(in.Backtest.Scores, "row-partly-12")
	return in
}

func want[T comparable](t *testing.T, name string, got, expected T) {
	t.Helper()
	if got != expected {
		t.Errorf("%s = %v, want %v", name, got, expected)
	}
}

func deref[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

func TestHistoryAddsUpQuestionsArticlesAndCloseDrafts(t *testing.T) {
	history, members := ComputeHistory(historyBase())
	want(t, "days", history.Days, 90)
	want(t, "tickets", history.Tickets, 36)
	want(t, "questions", history.QuestionsTotal, 5)
	var listed []string
	for _, q := range history.Questions {
		listed = append(listed, fmt.Sprintf("%s:%d:%s:%d%%:%d/%d", q.ID, q.Tickets, q.State, q.SharePercent, q.Close, q.Replayed))
	}
	// Most asked first; the answered tickets and the gap of the same article are one question.
	if w := []string{"art-pub:7:article:19%:1/2", "gap-none:6:none:17%:1/1", "art-later:4:published:11%:0/0", "art-draft:3:draft:8%:0/0",
		"gap-silent:2:none:6%:0/0"}; !slices.Equal(listed, w) {
		t.Errorf("questions = %v, want %v", listed, w)
	}
	want(t, "repeat", history.Repeat, 22)
	want(t, "drafts ready", history.DraftsReady, 1)
	want(t, "articles still asked", history.ArticlesStillAsked, 1)
	want(t, "still asked tickets", history.StillAsked, 7)
	// Part 1: the solved tickets with a reply of the draft (t13..t15) and the article published since
	// (t17..t20). The still asked article has not stopped t1..t6, so no hours are promised for it.
	want(t, "article tickets", history.Article, 7)
	want(t, "uncovered", history.Uncovered, 6)
	// Part 2: the other solved tickets with a reply, t1..t6 among them.
	want(t, "other", history.Drafts.Other, 23)
	both := slices.Concat(members["history.article"], members["history.other"])
	slices.Sort(both)
	want(t, "the parts hold every solved ticket with a reply once", len(slices.Compact(both)), 30)
	want(t, "with no ticket in both", len(members["history.article"])+len(members["history.other"]), 30)
	want(t, "t1 is part 2's", slices.Contains(members["history.other"], "t1"), true)
	want(t, "drafts state", history.Drafts.State, HistoryReady)
	want(t, "scored", history.Drafts.Scored, 26)
	want(t, "close", history.Drafts.Close, 11)
	want(t, "partly", history.Drafts.Partly, 10)
	want(t, "off", history.Drafts.Off, 5)
	want(t, "close percent", deref(ClosePercent(history.Drafts.Close, history.Drafts.Scored)), any(42))
	// 23 tickets of which 11 of 26 drafts were close, a month of 90 days.
	want(t, "drafts a month", deref(DraftTicketsAMonth(history.Drafts.Other, history.Drafts.Close, history.Drafts.Scored, history.Days)), any(3))
	// Median of 10, 20/2, 6, 4 and 30 minutes a reply.
	want(t, "minutes", deref(history.MinutesMeasured), any(10.0))
	want(t, "timed", history.Timed, 5)

	for metric, n := range map[string]int{"tickets": 36, "repeat": 22, "article": 7, "uncovered": 6, "still_asked": 7, "other": 23,
		"timed": 5, "scored": 26, "close": 11, "partly": 10, "off": 5, "question.art-pub": 7, "question.gap-silent": 2} {
		got := members["history."+metric]
		sorted := slices.Sorted(slices.Values(got))
		if len(got) != n || len(slices.Compact(sorted)) != n {
			t.Errorf("history.%s lists %d conversations (%v), want %d, each once", metric, len(got), got, n)
		}
	}
	if _, ok := members["history.question.gap-one"]; ok {
		t.Error("a question of one ticket is listed")
	}
}

// Only the tickets that came once the article could be read are "still asked"; with none it is published.
func TestHistoryStillAskedNeedsTheArticleFirst(t *testing.T) {
	in := historyBase()
	in.Tickets[0].Created = historyTo.AddDate(0, 0, -1)
	in.ReadableSince["art-pub"] = historyTo.AddDate(0, 0, -2)
	history, members := ComputeHistory(in)
	want(t, "state", history.Questions[0].State, "article")
	want(t, "still asked", history.StillAsked, 1)
	want(t, "listed", len(members["history.still_asked"]), 1)
	want(t, "articles", history.ArticlesStillAsked, 1)
	// The whole question leaves part 1, not only the ticket that came after.
	want(t, "part 1 without it", history.Article, 7)

	in.ReadableSince["art-pub"] = historyTo
	history, members = ComputeHistory(in)
	want(t, "state", history.Questions[0].State, "published")
	want(t, "still asked", history.StillAsked+history.ArticlesStillAsked+len(members["history.still_asked"]), 0)
	want(t, "part 1 with it", history.Article, 13)
}

// A shorter history starts at its oldest ticket, so from and to are the days it says.
func TestHistoryWindowIsTheDaysItCounts(t *testing.T) {
	for _, row := range []struct {
		oldest, from time.Time
		days         int
	}{
		{historyTo.AddDate(0, 0, -76), historyTo.AddDate(0, 0, -76), 76},
		{historyTo.AddDate(0, 0, -200), historyTo.AddDate(0, 0, -90), 90},
		{time.Time{}, historyTo, 0},
	} {
		in := historyBase()
		in.Oldest = row.oldest
		history, _ := ComputeHistory(in)
		want(t, "days", history.Days, row.days)
		want(t, "from", history.From, row.from)
		want(t, "to", history.To, historyTo)
	}
}

func TestHistoryHoursAddTheRoundedParts(t *testing.T) {
	minutes := 10.0
	articles, drafts := 49, 111
	a, d, total := HistoryHours(&articles, &drafts, &minutes, false)
	// 49×10/60 = 8.17 and 111×5/60 = 9.25: the written 8.2 + 9.3 must make the total.
	want(t, "articles", deref(a), any(8.2))
	want(t, "drafts", deref(d), any(9.3))
	want(t, "total", deref(total), any(17.5))

	if a, d, total := HistoryHours(&articles, &drafts, nil, false); a != nil || d != nil || total != nil {
		t.Error("hours without minutes")
	}
	// A part that is ready has its hours at once; no total while the other is computing.
	a, d, total = HistoryHours(&articles, nil, &minutes, true)
	if a == nil || d != nil || total != nil {
		t.Errorf("while computing: %v %v %v, want the ready part and no total", deref(a), deref(d), deref(total))
	}
	// A part that cannot run counts nothing.
	_, _, total = HistoryHours(nil, &drafts, &minutes, false)
	want(t, "drafts only", deref(total), any(9.3))
	if _, _, total := HistoryHours(nil, nil, &minutes, false); total != nil {
		t.Error("a total with no part")
	}
}

func TestHistoryCountsAMonthOnlyFromThirtyDays(t *testing.T) {
	for _, test := range []struct {
		history time.Duration
		days    int
		month   any
	}{
		{29 * 24 * time.Hour, 29, nil},
		{29*24*time.Hour + time.Hour, 30, 7},
		{45 * 24 * time.Hour, 45, 5},
		{200 * 24 * time.Hour, 90, 2},
	} {
		in := historyBase()
		in.Oldest = historyTo.Add(-test.history)
		history, _ := ComputeHistory(in)
		want(t, "days", history.Days, test.days)
		want(t, fmt.Sprintf("article tickets a month over %d days", test.days), deref(PerMonth(history.Article, history.Days)), test.month)
	}
}

func TestHistoryGuessesNoMinutesBelowFiveTimedTickets(t *testing.T) {
	in := historyBase()
	in.Tickets[4].LoggedMinutes = 0
	history, _ := ComputeHistory(in)
	if history.MinutesMeasured != nil || history.Timed != 4 {
		t.Errorf("minutes %v over %d tickets, want none below 5", deref(history.MinutesMeasured), history.Timed)
	}
}

func TestHistoryDraftsPartSaysWhyItHasNoShare(t *testing.T) {
	for _, test := range []struct {
		name     string
		backtest *HistoryBacktest
		state    string
		stopped  bool
	}{
		{"no run", nil, HistoryNone, false},
		{"a run still going", &HistoryBacktest{ID: "r", Live: true, Scores: scores(30, 0, 0)}, HistoryComputing, false},
		{"19 scored", &HistoryBacktest{ID: "r", Scores: scores(19, 0, 0)}, HistoryTooFew, false},
		{"stopped at 20", &HistoryBacktest{ID: "r", Stopped: true, Scores: scores(20, 0, 0)}, HistoryReady, true},
	} {
		in := historyBase()
		in.Backtest = test.backtest
		history, members := ComputeHistory(in)
		want(t, test.name+" state", history.Drafts.State, test.state)
		want(t, test.name+" stopped", history.Drafts.Stopped, test.stopped)
		if test.state != HistoryReady && (history.Drafts.Scored != 0 || len(members["history.scored"]) != 0) {
			t.Errorf("%s: %d scored listed for a part that is %s", test.name, history.Drafts.Scored, history.Drafts.State)
		}
	}
}

// Until the import's questions are read (still reading, too few tickets, or an import older than this
// view), no question counts and the drafts part counts every solved ticket.
func TestHistoryWithoutTheQuestionsCountsNoArticlePart(t *testing.T) {
	for _, read := range []string{HistoryComputing, HistoryTooFew, HistoryImportAgain} {
		in := historyBase()
		in.Read = read
		history, members := ComputeHistory(in)
		want(t, read+" state", history.Articles, read)
		if history.QuestionsTotal != 0 || history.Article != 0 || history.Repeat != 0 || len(members["history.repeat"]) != 0 {
			t.Errorf("%s: questions counted: %+v", read, history)
		}
		want(t, read+" other", history.Drafts.Other, 30)
	}
}
