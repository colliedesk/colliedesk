package autoanswer

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"
)

// A draft is a send candidate only when every rule holds; otherwise the first rule it fails is named, in
// the order the timeline and readiness explain them.
func TestExcludedNamesTheFirstRuleADraftFails(t *testing.T) {
	ok := Facts{ReplyNeeded: true, Email: true, Articles: 1, Public: true, Open: true, SenderOK: true}
	if got := Excluded(ok); got != "" {
		t.Fatalf("a draft that passes every rule is excluded: %q", got)
	}
	for _, c := range []struct {
		want string
		bend func(*Facts)
	}{
		{ExcludedNoReplyNeeded, func(f *Facts) { f.ReplyNeeded = false; f.Email = false }},
		{ExcludedNotEmail, func(f *Facts) { f.Email = false; f.MissingInfo = true }},
		{ExcludedLookedUp, func(f *Facts) { f.LookedUp = true; f.MissingInfo = true }},
		{ExcludedMissingInfo, func(f *Facts) { f.MissingInfo = true; f.Warnings = 1 }},
		{ExcludedWarnings, func(f *Facts) { f.Warnings = 2; f.Articles = 0 }},
		{ExcludedNoArticle, func(f *Facts) { f.Articles = 0; f.Public = false }},
		{ExcludedNotPublic, func(f *Facts) { f.Public = false; f.Open = false }},
		{ExcludedNotOpen, func(f *Facts) { f.Open = false; f.SenderOK = false }},
		{ExcludedSenderUnverified, func(f *Facts) { f.SenderOK = false }},
	} {
		f := ok
		c.bend(&f)
		if got := Excluded(f); got != c.want {
			t.Errorf("%+v: excluded %q, want %q", f, got, c.want)
		}
	}
}

// The numbers are the owner's (29/11/2026: a replay of 300 with none wrong, 10 drafts sent as written per
// article) and constants: no setting, config key or environment variable can lower them (#281 "Why").
func TestGateThresholdsAreNotASetting(t *testing.T) {
	if WorkspaceReplayDraftedNeeded != 300 || ImportedConversationsForReplay != 300 || ArticleSentAsWrittenNeeded != 10 {
		t.Fatalf("gate is %d / %d / %d", WorkspaceReplayDraftedNeeded, ImportedConversationsForReplay, ArticleSentAsWrittenNeeded)
	}
	source, err := os.ReadFile("autoanswer.go")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`(?m)^\s*(var|func \(.*\) Set)`).Match(source) || regexp.MustCompile(`os\.Getenv|config\.`).Match(source) {
		t.Fatal("autoanswer.go must keep the gate as constants, read from nothing")
	}
}

// Every reply AI sends is checked until each article it cites has 10 replies AI sent since its last reset
// and the workspace 300 checked (#281 Q25), then about one in ten, always the same answer for the same draft.
func TestSampledChecksTakeEveryAnswerUntilTheArticleHasTenAndTheWorkspaceThreeHundredChecked(t *testing.T) {
	for _, c := range []struct{ workspace, article int }{{0, 0}, {299, 100}, {1000, 9}} {
		for i := 0; i < 50; i++ {
			if !CheckWanted(fmt.Sprintf("draft-%d", i), c.workspace, c.article) {
				t.Fatalf("checked %+v: draft %d is not checked", c, i)
			}
		}
	}
	picked := 0
	for i := 0; i < 10000; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		if CheckWanted(id, 300, 10) != CheckWanted(id, 300, 10) {
			t.Fatal("the same draft got two answers")
		}
		if CheckWanted(id, 300, 10) {
			picked++
		}
	}
	if picked < 800 || picked > 1200 {
		t.Fatalf("picked %d of 10000, want about 1000", picked)
	}
}

// The SQL that finds the checks that did not pass reads the same 300 as the gate.
func TestTheReplaySQLReadsTheGateNumbers(t *testing.T) {
	if replayNeededText != strconv.Itoa(WorkspaceReplayDraftedNeeded) || ReplayGateSampleSize <= WorkspaceReplayDraftedNeeded {
		t.Fatalf("replayNeededText %s, gate %d, sample %d", replayNeededText, WorkspaceReplayDraftedNeeded, ReplayGateSampleSize)
	}
}
