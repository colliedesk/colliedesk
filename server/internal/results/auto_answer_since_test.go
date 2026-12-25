package results

import (
	"testing"
	"time"
)

// The first 7 days count each question on the day it arrived in the workspace's timezone: confirmed
// resolutions, replies AI sent waiting for their confirmation, and questions that needed a person (an
// undecided draft included); a day is final 7 days after it (#281 Q17).
func TestSinceStartCountsByArrivalDayAndShowsAwaitingConfirmation(t *testing.T) {
	la, _ := time.LoadLocation("America/Los_Angeles")
	at := func(day, hour int) time.Time { return time.Date(2026, 10, day, hour, 0, 0, 0, la).UTC() }
	started := at(20, 9)
	in := Input{Side: Live, Measured: at(23, 12), End: at(23, 12), HistorySince: ago(60), Timezone: "America/Los_Angeles", StartedAt: started, StartedFrom: "import",
		ShadowDrafts: []ShadowDraft{
			// Arrived at 23:30 on the 20th in Los Angeles, written after midnight: day 1.
			{ConversationID: "a", ArrivedAt: at(20, 23).Add(30 * time.Minute), ReadyAt: at(21, 0).Add(10 * time.Minute), AutoSent: true, Resolution: "helped"},
			{ConversationID: "b", ArrivedAt: at(20, 10), ReadyAt: at(20, 10), AutoSent: true},
			{ConversationID: "c", ArrivedAt: at(20, 11), ReadyAt: at(20, 11), AutoSent: true, Didnt: true},
			{ConversationID: "d", ArrivedAt: at(22, 11), ReadyAt: at(22, 11), Undecided: true},
			// Before the start: not counted.
			{ConversationID: "e", ArrivedAt: at(19, 11), ReadyAt: at(19, 11), AutoSent: true, Resolution: "silent"},
		}}
	s := Compute(in)["7d"].AI.AutoAnswer.SinceStart
	if s == nil || s.Day != 4 || s.Of != 7 || s.Target != 0.8 || s.From != "import" || s.Timezone != "America/Los_Angeles" || len(s.Days) != 4 {
		t.Fatalf("since start = %+v", s)
	}
	day1 := s.Days[0]
	if day1.Date != "2026-10-20" || day1.Questions != 3 || day1.Confirmed != 1 || day1.Awaiting != 1 || day1.NeededPerson != 1 ||
		day1.Coverage == nil || *day1.Coverage != 0.333 || day1.Final || day1.FinalOn != "2026-10-27" {
		t.Fatalf("day 1 = %+v", day1)
	}
	if s.Days[2].NeededPerson != 1 || s.Days[3].Questions != 0 || s.Days[3].Coverage != nil {
		t.Fatalf("days = %+v", s.Days)
	}
	if s.Questions != 4 || s.Confirmed != 1 || s.Awaiting != 1 || s.NeededPerson != 2 {
		t.Fatalf("totals = %+v", s)
	}
	// The shadow and live numbers never count an undecided draft.
	if Compute(in)["7d"].AI.AutoAnswer.Questions != 4 {
		t.Fatalf("live questions count an undecided draft")
	}
	// After day 30 the first 7 days are no longer shown; day 8 shows the 7 days, all final once 7 more passed.
	in.Measured, in.End = at(20, 9).AddDate(0, 0, 30), at(20, 9).AddDate(0, 0, 30)
	if s := sinceStart(in); s != nil {
		t.Fatalf("day 31 = %+v", s)
	}
	in.Measured = at(20, 9).AddDate(0, 0, 14)
	if s := sinceStart(in); s == nil || len(s.Days) != 7 || !s.Days[6].Final {
		t.Fatalf("day 15 = %+v", s)
	}
}
