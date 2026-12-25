package results

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"time"
)

// history.go is "In your history" of the Results page (#350, docs/internals/results.md "In your
// history"): the counts behind it, from what an import left, with no database. history_load.go reads
// the input, the worker stores the result as a snapshot of kind history, and the request adds up the
// hours from it and the minutes in effect.

// The states of a part of the history. HistoryImportAgain is an import read before this view existed.
const (
	HistoryNone        = "none"
	HistoryComputing   = "computing"
	HistoryReady       = "ready"
	HistoryTooFew      = "too_few"
	HistoryImportAgain = "import_again"
)

const (
	// HistoryMinScored is how many tickets a backtest run scored before its close share is used.
	HistoryMinScored = 20
	// HistoryMaxQuestions is how many questions the view lists; QuestionsTotal counts every one.
	HistoryMaxQuestions = 20
	// historyWindowDays is the most days the history counts.
	historyWindowDays = 90
	// historyMonthDays is a month, and the least history a month's number is given for.
	historyMonthDays = 30
)

// HistoryMetrics are the names of the conversations behind the history's counts, after "history.";
// "question" takes a question's id.
var HistoryMetrics = []string{"tickets", "repeat", "article", "uncovered", "still_asked", "other", "timed", "scored", "close", "partly", "off", "question"}

// HistoryTicket is one imported ticket of the window.
type HistoryTicket struct {
	ID     string
	Solved bool
	// Replies are the team's replies on it; LoggedMinutes its time entries added up.
	Replies       int
	LoggedMinutes int
	// Created is when the customer asked.
	Created time.Time
}

// HistoryArticle is the article a question has: published, or a draft that is ready.
type HistoryArticle struct {
	ID        string
	Published bool
}

// HistoryGap is a knowledge gap the import's recurring topics filed: not dismissed, with its article.
type HistoryGap struct {
	ID      string
	Article *HistoryArticle
	Tickets []string
}

// HistoryBacktest is the run whose share of close drafts is used: its scored tickets, or Live while a
// run of the newest comparison still goes.
type HistoryBacktest struct {
	ID            string
	Live, Stopped bool
	// Scores is close, partly or off by conversation.
	Scores map[string]string
}

// HistoryInput is what the history is counted from.
type HistoryInput struct {
	Source string
	// Read is the state of the import's questions: HistoryReady, or why they are not counted.
	Read     string
	From, To time.Time
	// Oldest is when the oldest ticket of the source was made: a shorter history counts fewer days.
	Oldest  time.Time
	Tickets []HistoryTicket
	// Answered is the published article that answers a ticket's subject, by ticket.
	Answered map[string]string
	Gaps     []HistoryGap
	// ReadableSince is since when customers could read each of the questions' articles.
	ReadableSince map[string]time.Time
	Backtest      *HistoryBacktest
}

// History is the counts, as a snapshot keeps them: no title or word of anyone, only ids.
type History struct {
	Source   string    `json:"source"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Days     int       `json:"days"`
	Articles string    `json:"articles"`
	// MinutesMeasured is the median of the time entries, nil below MinSample tickets.
	MinutesMeasured *float64 `json:"minutes_measured"`
	Timed           int      `json:"timed"`
	Tickets         int      `json:"tickets"`
	// Repeat counts every ticket of a question; Article and Uncovered only solved tickets with a reply:
	// Article in questions with a ready draft or an article published since, Uncovered in questions with
	// none. A question still asked is in neither.
	Repeat             int               `json:"repeat"`
	Article            int               `json:"article"`
	Uncovered          int               `json:"uncovered"`
	StillAsked         int               `json:"still_asked"`
	DraftsReady        int               `json:"drafts_ready"`
	ArticlesStillAsked int               `json:"articles_still_asked"`
	Drafts             HistoryDrafts     `json:"drafts"`
	Questions          []HistoryQuestion `json:"questions"`
	QuestionsTotal     int               `json:"questions_total"`
}

// HistoryDrafts is the part AI drafts answer: Other are the solved tickets with a reply that Article
// does not count.
type HistoryDrafts struct {
	State      string `json:"state"`
	Stopped    bool   `json:"stopped"`
	BacktestID string `json:"backtest_id,omitempty"`
	Scored     int    `json:"scored"`
	Close      int    `json:"close"`
	Partly     int    `json:"partly"`
	Off        int    `json:"off"`
	Other      int    `json:"other"`
}

// HistoryQuestion is tickets that ask the same: named by its article, else by its gap.
type HistoryQuestion struct {
	ID           string `json:"id"`
	GapID        string `json:"gap_id,omitempty"`
	ArticleID    string `json:"article_id,omitempty"`
	Tickets      int    `json:"tickets"`
	SharePercent int    `json:"share_percent"`
	Replayed     int    `json:"replayed"`
	Close        int    `json:"close"`
	// State is article (published, and tickets still came once customers could read it), published
	// (readable only after these tickets), draft (ready) or none.
	State string `json:"state"`
}

type historyGroup struct {
	id, gap string
	article *HistoryArticle
	tickets []string
}

// ComputeHistory counts the history. members holds, for each count, the conversations it counts, keyed
// "history.<metric>", each conversation once.
func ComputeHistory(in HistoryInput) (History, map[string][]string) {
	from, days := historySpan(in)
	history := History{Source: in.Source, From: from, To: in.To, Days: days, Articles: in.Read, Tickets: len(in.Tickets),
		Questions: []HistoryQuestion{}}
	members := map[string][]string{}
	add := func(metric, id string) { members["history."+metric] = append(members["history."+metric], id) }

	tickets := make(map[string]HistoryTicket, len(in.Tickets))
	var rates []float64
	for _, ticket := range in.Tickets {
		tickets[ticket.ID] = ticket
		add("tickets", ticket.ID)
		if ticket.Replies > 0 && ticket.LoggedMinutes > 0 {
			rates = append(rates, float64(ticket.LoggedMinutes)/float64(ticket.Replies))
			add("timed", ticket.ID)
		}
	}
	history.Timed = len(rates)
	history.MinutesMeasured = medianMinutes(rates)

	// Part 1: questions with an article that can still save the reply.
	answered := map[string]bool{}
	if in.Read == HistoryReady {
		for _, group := range historyGroups(in, tickets) {
			history.addQuestion(group, in, tickets, add, answered)
		}
		slices.SortFunc(history.Questions, func(a, b HistoryQuestion) int {
			return cmp.Or(cmp.Compare(b.Tickets, a.Tickets), cmp.Compare(a.ID, b.ID))
		})
		history.QuestionsTotal = len(history.Questions)
		history.Questions = history.Questions[:min(len(history.Questions), HistoryMaxQuestions)]
	}

	// Part 2: every other solved ticket with a reply.
	for _, ticket := range in.Tickets {
		if ticket.Solved && ticket.Replies > 0 && !answered[ticket.ID] {
			history.Drafts.Other++
			add("other", ticket.ID)
		}
	}
	history.addBacktest(in.Backtest, add)
	return history, members
}

// historyGroups are the questions asked by two tickets or more, each ticket in one: the article that
// answers it first, then the gap with the most tickets. Gaps with the same article are one question.
func historyGroups(in HistoryInput, tickets map[string]HistoryTicket) []*historyGroup {
	groups := map[string]*historyGroup{}
	assigned := map[string]bool{}
	group := func(id string) *historyGroup {
		if groups[id] == nil {
			groups[id] = &historyGroup{id: id}
		}
		return groups[id]
	}
	for _, ticket := range slices.Sorted(maps.Keys(in.Answered)) {
		if _, ok := tickets[ticket]; !ok {
			continue
		}
		article := in.Answered[ticket]
		found := group(article)
		found.article, found.tickets, assigned[ticket] = &HistoryArticle{ID: article, Published: true}, append(found.tickets, ticket), true
	}
	gaps := slices.Clone(in.Gaps)
	slices.SortFunc(gaps, func(a, b HistoryGap) int {
		return cmp.Or(cmp.Compare(len(b.Tickets), len(a.Tickets)), cmp.Compare(a.ID, b.ID))
	})
	for _, gap := range gaps {
		id := gap.ID
		if gap.Article != nil {
			id = gap.Article.ID
		}
		for _, ticket := range gap.Tickets {
			if _, ok := tickets[ticket]; !ok || assigned[ticket] {
				continue
			}
			found := group(id)
			if found.gap == "" {
				found.gap = gap.ID
			}
			if gap.Article != nil && (found.article == nil || gap.Article.Published) {
				found.article = gap.Article
			}
			found.tickets, assigned[ticket] = append(found.tickets, ticket), true
		}
	}
	var asked []*historyGroup
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		if len(groups[id].tickets) >= 2 {
			asked = append(asked, groups[id])
		}
	}
	return asked
}

func (h *History) addQuestion(group *historyGroup, in HistoryInput, tickets map[string]HistoryTicket, add func(string, string), answered map[string]bool) {
	question := HistoryQuestion{ID: group.id, GapID: group.gap, Tickets: len(group.tickets), State: "none"}
	if group.article != nil {
		question.ArticleID, question.State = group.article.ID, "draft"
		if !group.article.Published {
			h.DraftsReady++
		} else {
			question.State = "published"
		}
	}
	// Only a ticket that came once customers could read the article could have been answered by it.
	var after map[string]bool
	if question.State == "published" {
		since := in.ReadableSince[question.ArticleID]
		after = map[string]bool{}
		for _, id := range group.tickets {
			if !since.IsZero() && tickets[id].Created.After(since) {
				after[id] = true
			}
		}
		if len(after) > 0 {
			question.State = "article"
			h.ArticlesStillAsked++
		}
	}
	question.SharePercent = percentOf(len(group.tickets), h.Tickets)
	h.Repeat += len(group.tickets)
	for _, id := range group.tickets {
		add("repeat", id)
		add("question."+group.id, id)
		if after[id] {
			h.StillAsked++
			add("still_asked", id)
		}
		if in.Backtest != nil && !in.Backtest.Live {
			if score, ok := in.Backtest.Scores[id]; ok {
				question.Replayed++
				if score == "close" {
					question.Close++
				}
			}
		}
		ticket := tickets[id]
		if !ticket.Solved || ticket.Replies == 0 {
			continue
		}
		switch question.State {
		case "none":
			h.Uncovered++
			add("uncovered", id)
		case "article":
			// The article has not stopped these tickets, so no hours are promised for it: they are part 2's.
		default:
			h.Article++
			add("article", id)
			answered[id] = true
		}
	}
	h.Questions = append(h.Questions, question)
}

func (h *History) addBacktest(run *HistoryBacktest, add func(string, string)) {
	switch {
	case run == nil:
		h.Drafts.State = HistoryNone
		return
	case run.Live:
		h.Drafts.State, h.Drafts.BacktestID = HistoryComputing, run.ID
		return
	case len(run.Scores) < HistoryMinScored:
		h.Drafts.State, h.Drafts.BacktestID = HistoryTooFew, run.ID
		return
	}
	h.Drafts.State, h.Drafts.BacktestID, h.Drafts.Stopped, h.Drafts.Scored = HistoryReady, run.ID, run.Stopped, len(run.Scores)
	for _, id := range slices.Sorted(maps.Keys(run.Scores)) {
		score := run.Scores[id]
		add("scored", id)
		add(score, id)
		switch score {
		case "close":
			h.Drafts.Close++
		case "partly":
			h.Drafts.Partly++
		default:
			h.Drafts.Off++
		}
	}
}

// historySpan is where the days counted start and how many they are, at most 90: a source whose oldest
// ticket is newer than the window started there.
func historySpan(in HistoryInput) (time.Time, int) {
	start := in.From
	if in.Oldest.After(start) {
		start = in.Oldest
	}
	if in.Oldest.IsZero() || !in.To.After(start) {
		return in.To, 0
	}
	return start, min(historyWindowDays, int(math.Ceil(in.To.Sub(start).Hours()/24)))
}

// medianMinutes is the median to one decimal; nil below MinSample, or when it rounds to nothing.
func medianMinutes(rates []float64) *float64 {
	if len(rates) < MinSample {
		return nil
	}
	sorted := slices.Sorted(slices.Values(rates))
	middle := len(sorted) / 2
	value := sorted[middle]
	if len(sorted)%2 == 0 {
		value = (sorted[middle-1] + value) / 2
	}
	value = roundTenth(value)
	if value <= 0 {
		return nil
	}
	return &value
}

func roundTenth(value float64) float64 { return math.Round(value*10) / 10 }

func percentOf(part, whole int) int {
	if whole == 0 {
		return 0
	}
	return int(math.Round(float64(part) * 100 / float64(whole)))
}

// ClosePercent is the share of the scored drafts that were close; nil with none scored.
func ClosePercent(close, scored int) *int {
	if scored == 0 {
		return nil
	}
	percent := percentOf(close, scored)
	return &percent
}

// PerMonth is a count of days scaled to a month, in whole tickets; nil below 30 days.
func PerMonth(count, days int) *int {
	if days < historyMonthDays {
		return nil
	}
	month := int(math.Round(float64(count) * historyMonthDays / float64(days)))
	return &month
}

// DraftTicketsAMonth is the month's tickets AI drafts answer closely: other × the close share.
func DraftTicketsAMonth(other, close, scored, days int) *int {
	if days < historyMonthDays || scored == 0 {
		return nil
	}
	month := int(math.Round(float64(other) * float64(close) * historyMonthDays / float64(scored) / float64(days)))
	return &month
}

// HistoryHours adds up the hours a month from each part's tickets a month (nil for a part that is not
// ready) and the minutes a reply takes: an article saves them all, a close draft half (a person still
// reads it). Each part is rounded to one decimal and the total adds the rounded parts, so the written
// sum is right. No total without minutes, while a part is computing, or with no part.
func HistoryHours(articles, drafts *int, minutes *float64, computing bool) (articleHours, draftHours, total *float64) {
	if minutes == nil {
		return nil, nil, nil
	}
	hours := func(tickets *int, share float64) *float64 {
		if tickets == nil {
			return nil
		}
		value := roundTenth(float64(*tickets) * *minutes * share / 60)
		return &value
	}
	articleHours, draftHours = hours(articles, 1), hours(drafts, 0.5)
	if computing || (articleHours == nil && draftHours == nil) {
		return articleHours, draftHours, nil
	}
	sum := 0.0
	for _, part := range []*float64{articleHours, draftHours} {
		if part != nil {
			sum += *part
		}
	}
	sum = roundTenth(sum)
	return articleHours, draftHours, &sum
}
