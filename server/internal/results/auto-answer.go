package results

import "time"

// Replies AI sent by itself on Results (#281, docs/user/results.md "AI answers by itself"): of the
// customer emails that needed a reply, how many AI answered on its own, and of those a person checked, how
// many were right. Counted as shadow is: by the calendar day the draft was written in the workspace's
// timezone, from drafts that ended. A share link leaves it out.

// AutoAnswer is one window of replies AI sent.
type AutoAnswer struct {
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Timezone string    `json:"timezone"`
	// On says drafts were at auto on an email channel when the numbers were worked out.
	On bool `json:"on"`
	// Questions are the automatic drafts for a customer email that needed a reply, replies AI sent included.
	Questions    int `json:"questions"`
	Sent         int `json:"sent"`
	CheckedRight int `json:"checked_right"`
	CheckedWrong int `json:"checked_wrong"`
	ToCheck      int `json:"to_check"`
	// Precision is CheckedRight of the checked, nil below MinSample checks.
	Precision *float64 `json:"precision"`
	// Confirmed are the replies AI sent that resolved the question: the customer said it helped (Helped) or
	// stayed quiet 7 days (Silent); Didnt asked for a person. Coverage is Confirmed of Questions.
	Confirmed int      `json:"confirmed"`
	Helped    int      `json:"helped"`
	Silent    int      `json:"silent"`
	Didnt     int      `json:"didnt"`
	Coverage  *float64 `json:"coverage"`
	// CostPerResolution is what writing the replies AI sent cost, per confirmed resolution, in micro-dollars;
	// nil without one. Nothing is charged per resolution yet (#262).
	CostPerResolution *int64          `json:"cost_per_resolution_micro_usd"`
	Days              []AutoAnswerDay `json:"days"`
}

// AutoAnswerDay is one calendar day of a window.
type AutoAnswerDay struct {
	Date         string `json:"date"`
	Questions    int    `json:"questions"`
	Sent         int    `json:"sent"`
	Confirmed    int    `json:"confirmed"`
	CheckedRight int    `json:"checked_right"`
	CheckedWrong int    `json:"checked_wrong"`
}

// Metric names of the replies AI sent, after "<window>.".
const (
	MetricAIAutoSent         = "ai_auto_sent"
	MetricAIAutoToCheck      = "ai_auto_to_check"
	MetricAIAutoCheckedRight = "ai_auto_checked_right"
	MetricAIAutoCheckedWrong = "ai_auto_checked_wrong"
	MetricAIAutoConfirmed    = "ai_auto_confirmed"
	MetricAIAutoDidnt        = "ai_auto_didnt"
)

func autoAnswer(in Input, n *Numbers, days int) *AutoAnswer {
	loc := Location(in.Timezone)
	from, to := Period(in.Measured, loc, days)
	a := &AutoAnswer{From: from, To: to, Timezone: loc.String(), On: in.AutoAnswerOn, Days: []AutoAnswerDay{}}
	index := map[string]int{}
	for day := from.In(loc); day.Before(to); day = time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, loc) {
		index[day.Format(DateLayout)] = len(a.Days)
		a.Days = append(a.Days, AutoAnswerDay{Date: day.Format(DateLayout)})
	}
	var cost int64
	seen := map[string]bool{}
	member := func(metric, id string) {
		if key := metric + " " + id; !seen[key] {
			seen[key] = true
			n.members[metric] = append(n.members[metric], id)
		}
	}
	for _, d := range in.ShadowDrafts {
		if d.ReadyAt.Before(from) || !d.ReadyAt.Before(to) || d.ReadyAt.After(in.Measured) {
			continue
		}
		day := &a.Days[index[d.ReadyAt.In(loc).Format(DateLayout)]]
		a.Questions++
		day.Questions++
		if !d.AutoSent {
			continue
		}
		a.Sent++
		day.Sent++
		member(MetricAIAutoSent, d.ConversationID)
		cost += d.CostMicroUSD
		switch {
		case d.Didnt:
			a.Didnt++
			member(MetricAIAutoDidnt, d.ConversationID)
		case d.Resolution != "":
			a.Confirmed++
			day.Confirmed++
			member(MetricAIAutoConfirmed, d.ConversationID)
			if d.Resolution == "helped" {
				a.Helped++
			} else {
				a.Silent++
			}
		}
		switch d.Check {
		case "right":
			a.CheckedRight++
			day.CheckedRight++
			member(MetricAIAutoCheckedRight, d.ConversationID)
		case "wrong":
			a.CheckedWrong++
			day.CheckedWrong++
			member(MetricAIAutoCheckedWrong, d.ConversationID)
		default:
			if d.CheckWanted {
				a.ToCheck++
				member(MetricAIAutoToCheck, d.ConversationID)
			}
		}
	}
	if checked := a.CheckedRight + a.CheckedWrong; checked >= MinSample {
		a.Precision = shareOf(a.CheckedRight, checked)
	}
	if a.Questions > 0 {
		a.Coverage = shareOf(a.Confirmed, a.Questions)
	}
	if a.Confirmed > 0 {
		per := cost / int64(a.Confirmed)
		a.CostPerResolution = &per
	}
	return a
}
