package results

import (
	"strings"
	"time"
)

// Shared is what a share link shows to someone without a seat (POST /api/v1/results/shared): totals,
// medians and sample sizes only. It carries no snapshot id (so no list of conversations), no ledger
// source (it names an account) and no compute error. A test pins every key it may hold.
type Shared struct {
	WorkspaceName string     `json:"workspace_name"`
	ComputedAt    *time.Time `json:"computed_at"`
	BaselineFrom  *string    `json:"baseline_from"`
	// BaselineImportStatus is UNVERIFIED when the baseline's import could not check every ticket arrived,
	// so the page labels it as the team's page does; OK otherwise, null for an earlier import or none.
	BaselineImportStatus *string                `json:"baseline_import_status"`
	Current              *SharedSide            `json:"current"`
	Baseline             *SharedSide            `json:"baseline"`
	HoursSaved           map[string]*HoursSaved `json:"hours_saved"`
	// History is the totals of "In your history" (#350), null without an import to count.
	History *SharedHistory `json:"history"`
}

// SharedSide is one side's windows, as the page shows them.
type SharedSide struct {
	MeasuredAt time.Time           `json:"measured_at"`
	Windows    map[string]*Numbers `json:"windows"`
}

// SharedFrom keeps of a page what a share link may show. A baseline from a failed import is not shown,
// as on the page.
func SharedFrom(page Page, workspaceName string) Shared {
	shared := Shared{WorkspaceName: workspaceName, HoursSaved: map[string]*HoursSaved{}}
	if page.Current != nil {
		shared.ComputedAt = &page.Current.ComputedAt
		shared.Current = &SharedSide{MeasuredAt: page.Current.MeasuredAt, Windows: withoutShadow(page.Current.Windows)}
	}
	if page.Baseline != nil && page.BaselineState == "ready" && page.Baseline.ImportStatus != "FAILED" {
		from := "freshdesk"
		if strings.HasPrefix(page.Baseline.Source, "helpscout:") {
			from = "helpscout"
		}
		shared.BaselineFrom = &from
		if status := page.Baseline.ImportStatus; status != "" {
			shared.BaselineImportStatus = &status
		}
		shared.Baseline = &SharedSide{MeasuredAt: page.Baseline.MeasuredAt, Windows: page.Baseline.Windows}
		shared.HoursSaved = page.HoursSaved
	}
	for _, window := range Windows {
		if _, ok := shared.HoursSaved[window.Key]; !ok {
			shared.HoursSaved[window.Key] = nil
		}
	}
	return shared
}

// withoutShadow copies windows without shadow auto-answer and the replies AI sent, which only the team's
// page shows (#281 Q16).
func withoutShadow(windows map[string]*Numbers) map[string]*Numbers {
	out := make(map[string]*Numbers, len(windows))
	for key, numbers := range windows {
		if numbers != nil && numbers.AI != nil && (numbers.AI.Shadow != nil || numbers.AI.AutoAnswer != nil) {
			copied, ai := *numbers, *numbers.AI
			ai.Shadow, ai.AutoAnswer = nil, nil
			copied.AI = &ai
			numbers = &copied
		}
		// Nor the names of the team behind the ratings (#120 Q6): only the totals.
		if numbers != nil && numbers.Satisfaction != nil {
			copied, ratings := *numbers, *numbers.Satisfaction
			ratings.ByAgent = []SatisfactionAgent{}
			copied.Satisfaction = &ratings
			numbers = &copied
		}
		out[key] = numbers
	}
	return out
}

// SharedHistory is what a share link shows of "In your history": totals only, no id, title or word of
// anyone, no plan and no switch step.
type SharedHistory struct {
	SourceName string        `json:"source_name"`
	Window     HistoryWindow `json:"window"`
	Minutes    struct {
		Value *float64 `json:"value"`
	} `json:"minutes"`
	HoursAMonth *float64 `json:"hours_a_month"`
	Articles    struct {
		TicketsAMonth *int     `json:"tickets_a_month"`
		HoursAMonth   *float64 `json:"hours_a_month"`
	} `json:"articles"`
	Drafts struct {
		TicketsAMonth *int     `json:"tickets_a_month"`
		HoursAMonth   *float64 `json:"hours_a_month"`
		ClosePercent  *int     `json:"close_percent"`
	} `json:"drafts"`
	Totals struct {
		Tickets            *int `json:"tickets"`
		Questions          *int `json:"questions"`
		RepeatTickets      *int `json:"repeat_tickets"`
		DraftsReady        *int `json:"drafts_ready"`
		ArticlesStillAsked *int `json:"articles_still_asked"`
	} `json:"totals"`
}

// SharedHistoryFrom keeps of the history what a share link may show; nil with nothing counted.
func SharedHistoryFrom(page HistoryPage) *SharedHistory {
	if page.SourceName == nil || page.Window == nil {
		return nil
	}
	shared := &SharedHistory{SourceName: *page.SourceName, Window: *page.Window, HoursAMonth: page.HoursAMonth}
	shared.Minutes.Value = page.Minutes.Value
	shared.Articles.TicketsAMonth, shared.Articles.HoursAMonth = page.Articles.TicketsAMonth, page.Articles.HoursAMonth
	shared.Drafts.TicketsAMonth, shared.Drafts.HoursAMonth, shared.Drafts.ClosePercent = page.Drafts.TicketsAMonth, page.Drafts.HoursAMonth, page.Drafts.ClosePercent
	count := func(c *HistoryCount) *int {
		if c == nil {
			return nil
		}
		return &c.Count
	}
	totals := page.Totals
	shared.Totals.Tickets, shared.Totals.RepeatTickets = count(totals.Tickets), count(totals.RepeatTickets)
	shared.Totals.Questions, shared.Totals.DraftsReady, shared.Totals.ArticlesStillAsked = totals.Questions, totals.DraftsReady, totals.ArticlesStillAsked
	return shared
}
