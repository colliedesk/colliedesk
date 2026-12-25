package results

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Shadow auto-answer is counted by the calendar day the draft was written in the workspace's timezone:
// a draft written at 23:30 in Los Angeles on 22 October belongs to that day, though it is 23 October
// in UTC. Coverage is would-send of eligible; precision waits for MinSample labels.
func TestShadowCountsByCalendarDayInTheWorkspaceTimezone(t *testing.T) {
	la, _ := time.LoadLocation("America/Los_Angeles")
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 10, day, hour, minute, 0, 0, la).UTC() }
	in := Input{Side: Live, Measured: measured, End: measured, HistorySince: ago(60), Timezone: "America/Los_Angeles", ShadowMeasuring: true,
		ShadowDrafts: []ShadowDraft{
			{ConversationID: "a", ReadyAt: at(22, 23, 30), WouldSend: true, Label: "right"},
			{ConversationID: "b", ReadyAt: at(22, 9, 0), WouldSend: true, Label: "wrong"},
			{ConversationID: "c", ReadyAt: at(21, 9, 0), WouldSend: false},
			{ConversationID: "d", ReadyAt: at(20, 9, 0), WouldSend: true},
			// Outside the 7-day window, inside the 30-day one.
			{ConversationID: "e", ReadyAt: at(10, 9, 0), WouldSend: true, Label: "right"},
		}}
	windows := Compute(in)
	week := windows["7d"].AI.Shadow
	if week.Timezone != "America/Los_Angeles" || !week.Measuring || week.Eligible != 4 || week.WouldSend != 3 || week.Right != 1 || week.Wrong != 1 ||
		week.Unlabelled != 1 || week.Precision != nil || week.Coverage == nil || *week.Coverage != 0.75 || len(week.Days) != 7 {
		t.Fatalf("7d shadow = %+v", week)
	}
	byDate := map[string]ShadowDay{}
	for _, day := range week.Days {
		byDate[day.Date] = day
	}
	if day := byDate["2026-10-22"]; day.Eligible != 2 || day.Right != 1 || day.Wrong != 1 {
		t.Fatalf("22 October (Los Angeles) = %+v, days %+v", day, week.Days)
	}
	if day := byDate["2026-10-23"]; day.Eligible != 0 {
		t.Fatalf("23 October holds a draft written on the 22nd in Los Angeles: %+v", day)
	}
	month := windows["30d"].AI.Shadow
	if month.Eligible != 5 || len(month.Days) != 30 || sorted(windows["30d"].members[MetricAIShadowRight])[1] != "e" {
		t.Fatalf("30d shadow = %+v, members %v", month, windows["30d"].members)
	}
	// Five labels show a precision, at most.
	for _, id := range []string{"f", "g", "h"} {
		in.ShadowDrafts = append(in.ShadowDrafts, ShadowDraft{ConversationID: id, ReadyAt: at(23, 1, 0), WouldSend: true, Label: "right"})
	}
	if p := Compute(in)["7d"].AI.Shadow.Precision; p == nil || *p != 0.8 {
		t.Fatalf("precision of 4 right, 1 wrong = %v", p)
	}
}

// A share link never shows shadow numbers (#281 Q16): they are an upper bound only the team reads.
func TestShadowNumbersLeaveTheShareLink(t *testing.T) {
	in := Input{Side: Live, Measured: measured, End: measured, HistorySince: ago(60), Timezone: "UTC",
		ShadowDrafts: []ShadowDraft{{ConversationID: "a", ReadyAt: ago(1), WouldSend: true, Label: "right"}}}
	page := Page{Current: &Snapshot{MeasuredAt: measured, Data: Data{Windows: Compute(in)}}}
	shared, err := json.Marshal(SharedFrom(page, "Acme"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(shared), "shadow") || strings.Contains(string(shared), "would_send") {
		t.Fatalf("the share link shows shadow numbers: %s", shared)
	}
	if page.Current.Windows["7d"].AI.Shadow == nil {
		t.Fatal("the team's page lost its shadow numbers")
	}
}

// A reply AI sent by itself is no shadow number (its own label is a check, never a person's send): it is
// counted under auto_answer, with its check, and the shadow window leaves it out.
func TestShadowNumbersLeaveOutAnswersAISent(t *testing.T) {
	in := Input{Side: Live, Measured: measured, End: measured, HistorySince: ago(60), Timezone: "UTC", AutoAnswerOn: true,
		ShadowDrafts: []ShadowDraft{
			{ConversationID: "a", ReadyAt: ago(1), WouldSend: true, Label: "right"},
			{ConversationID: "b", ReadyAt: ago(1), WouldSend: true, AutoSent: true, CheckWanted: true},
			{ConversationID: "c", ReadyAt: ago(1), WouldSend: true, AutoSent: true, CheckWanted: true, Check: "right", Label: "right"},
			{ConversationID: "d", ReadyAt: ago(2), WouldSend: true, AutoSent: true, Check: "wrong", Label: "wrong"},
			{ConversationID: "e", ReadyAt: ago(2), WouldSend: true, AutoSent: true},
		}}
	week := Compute(in)["7d"]
	if s := week.AI.Shadow; s.Eligible != 1 || s.WouldSend != 1 || s.Right != 1 {
		t.Fatalf("shadow counts replies AI sent: %+v", s)
	}
	a := week.AI.AutoAnswer
	if !a.On || a.Questions != 5 || a.Sent != 4 || a.CheckedRight != 1 || a.CheckedWrong != 1 || a.ToCheck != 1 || a.Precision != nil || len(a.Days) != 7 {
		t.Fatalf("auto answer = %+v", a)
	}
	if got := sorted(week.members[MetricAIAutoToCheck]); len(got) != 1 || got[0] != "b" {
		t.Fatalf("to check members = %v", got)
	}
}
