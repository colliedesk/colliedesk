package results

import (
	"math"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/autoanswer"
)

// Shadow auto-answer on Results (#281, docs/user/results.md "Would have sent by itself"): of the
// automatic drafts written for a customer's email that needed a reply, how many AI would have sent on
// its own (coverage), and of those how many a person then sent nearly unchanged, of those that got a
// label (precision, an upper bound: the person read the draft before deciding). Only drafts a person
// decided, or that ended, count. Counted by the calendar day the draft was written in the workspace's
// timezone. A share link leaves it out (#281 Q16).

// ShadowDraft is an automatic draft that is counted: written for an email that needed a reply.
type ShadowDraft struct {
	ConversationID string
	ReadyAt        time.Time
	// ArrivedAt is when the customer's message it answers arrived (its question's day, #281 Q17).
	ArrivedAt time.Time
	// Undecided: nobody decided on it yet and it did not end. Only the first 7 days count it (a question
	// waiting for a person); shadow and live numbers never do (it would sway the person deciding).
	Undecided bool
	WouldSend bool
	// Label is autoanswer.LabelRight, LabelWrong or "" (no label yet, or none).
	Label string
	// AutoSent: AI sent it by itself (outcome auto_sent); CheckWanted: a person is asked to check it;
	// Check is that person's check (right, wrong), "" while nobody checked it. The shadow numbers leave
	// such a draft out: only AutoAnswer counts it.
	AutoSent, CheckWanted bool
	Check                 string
	// Resolution is how AI's reply was confirmed (helped, silent), "" while it is not; Didnt says the
	// customer asked for a person; CostMicroUSD is what writing the draft cost.
	Resolution   string
	Didnt        bool
	CostMicroUSD int64
}

// Shadow is one window: the last window-many calendar days in Timezone, today included, as [From, To).
type Shadow struct {
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Timezone string    `json:"timezone"`
	// Measuring says drafts wrote themselves somewhere when the numbers were worked out.
	Measuring  bool `json:"measuring"`
	Eligible   int  `json:"eligible"`
	WouldSend  int  `json:"would_send"`
	Right      int  `json:"right"`
	Wrong      int  `json:"wrong"`
	Unlabelled int  `json:"unlabelled"`
	// Precision is Right of Right+Wrong, nil below MinSample labels; Coverage is WouldSend of Eligible,
	// nil without an eligible draft. Shares 0 to 1, three decimals.
	Precision *float64    `json:"precision"`
	Coverage  *float64    `json:"coverage"`
	Days      []ShadowDay `json:"days"`
}

// ShadowDay is one calendar day of a window.
type ShadowDay struct {
	Date      string `json:"date"`
	Eligible  int    `json:"eligible"`
	WouldSend int    `json:"would_send"`
	Right     int    `json:"right"`
	Wrong     int    `json:"wrong"`
}

// Metric names of the shadow numbers, after "<window>.".
const (
	MetricAIShadowEligible   = "ai_shadow_eligible"
	MetricAIShadowWouldSend  = "ai_shadow_would_send"
	MetricAIShadowPrecision  = "ai_shadow_precision"
	MetricAIShadowRight      = "ai_shadow_right"
	MetricAIShadowWrong      = "ai_shadow_wrong"
	MetricAIShadowUnlabelled = "ai_shadow_unlabelled"
)

// shareOf is part of whole, 0 to 1 with three decimals.
func shareOf(part, whole int) *float64 {
	value := math.Round(float64(part)/float64(whole)*1000) / 1000
	return &value
}

func shadow(in Input, n *Numbers, days int) *Shadow {
	loc := Location(in.Timezone)
	from, to := Period(in.Measured, loc, days)
	s := &Shadow{From: from, To: to, Timezone: loc.String(), Measuring: in.ShadowMeasuring, Days: []ShadowDay{}}
	index := map[string]int{}
	for day := from.In(loc); day.Before(to); day = time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, loc) {
		index[day.Format(DateLayout)] = len(s.Days)
		s.Days = append(s.Days, ShadowDay{Date: day.Format(DateLayout)})
	}
	seen := map[string]bool{}
	member := func(metric, id string) {
		if key := metric + " " + id; !seen[key] {
			seen[key] = true
			n.members[metric] = append(n.members[metric], id)
		}
	}
	for _, d := range in.ShadowDrafts {
		if d.Undecided || d.AutoSent || d.ReadyAt.Before(from) || !d.ReadyAt.Before(to) || d.ReadyAt.After(in.Measured) {
			continue
		}
		day := &s.Days[index[d.ReadyAt.In(loc).Format(DateLayout)]]
		s.Eligible++
		day.Eligible++
		member(MetricAIShadowEligible, d.ConversationID)
		if !d.WouldSend {
			continue
		}
		s.WouldSend++
		day.WouldSend++
		member(MetricAIShadowWouldSend, d.ConversationID)
		switch d.Label {
		case autoanswer.LabelRight:
			s.Right++
			day.Right++
			member(MetricAIShadowRight, d.ConversationID)
			member(MetricAIShadowPrecision, d.ConversationID)
		case autoanswer.LabelWrong:
			s.Wrong++
			day.Wrong++
			member(MetricAIShadowWrong, d.ConversationID)
			member(MetricAIShadowPrecision, d.ConversationID)
		default:
			s.Unlabelled++
			member(MetricAIShadowUnlabelled, d.ConversationID)
		}
	}
	if labelled := s.Right + s.Wrong; labelled >= MinSample {
		s.Precision = shareOf(s.Right, labelled)
	}
	if s.Eligible > 0 {
		s.Coverage = shareOf(s.WouldSend, s.Eligible)
	}
	return s
}
