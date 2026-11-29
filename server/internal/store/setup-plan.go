package store

import (
	"fmt"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// tagsWanted is how many tags the reason tags step asks for.
const tagsWanted = 3

// setupPlan is the setup plan the answers call for (#242), in order: connect the support address, import
// from the tool they named (not for email only), invite the teammates (not for a team of one), saved
// replies, reason tags, the first answer. With no answer it is the whole plan.
func setupPlan(answers domain.OnboardingAnswers) []string {
	plan := []string{SetupEmail}
	if answers.CurrentTool == nil || *answers.CurrentTool != "email_only" {
		plan = append(plan, SetupImport)
	}
	if answers.AgentCount == nil || *answers.AgentCount > 1 {
		plan = append(plan, SetupInvite)
	}
	return append(plan, SetupSavedReplies, SetupTags, SetupFirstReply)
}

// teammatesWanted is how many teammates the invite step waits for: those the team said it has besides the
// person who signed up, or one when it did not say.
func teammatesWanted(answers domain.OnboardingAnswers) int {
	if answers.AgentCount != nil && *answers.AgentCount > 1 {
		return *answers.AgentCount - 1
	}
	return 1
}

var toolNames = map[string]string{"freshdesk": "Freshdesk", "helpscout": "Help Scout", "zendesk": "Zendesk"}

// setupName is the step as the plan names it: the import after the help desk of the latest Move my data
// request, else the one the team uses, the invite with the
// number of teammates it gave.
func setupName(key string, answers domain.OnboardingAnswers, migration *SetupMigrationRequest) string {
	switch key {
	case SetupImport:
		tool := answers.CurrentTool
		if migration != nil {
			// A Move my data request names the help desk the data is really in.
			tool = &migration.Tool
		}
		if tool == nil {
			return "Import your history"
		}
		switch *tool {
		case "helpscout":
			return "Import from Help Scout"
		case "zendesk":
			return "Move your Zendesk data"
		case "other":
			return "Move your data"
		}
	case SetupInvite:
		if answers.AgentCount != nil && *answers.AgentCount > 2 {
			return fmt.Sprintf("Invite your %d teammates", *answers.AgentCount-1)
		}
		if answers.AgentCount != nil && *answers.AgentCount == 2 {
			return "Invite your teammate"
		}
	}
	return setupNames[key]
}

// setupCounts are the numbers the statuses read besides each step's state.
type setupCounts struct {
	teammates, wanted, tags int
	migration               bool
}

// setupStatus is a step's status, the same five for every step, and how far a counted step is.
func setupStatus(step SetupStep, counts setupCounts) (string, *StepProgress) {
	switch step.Key {
	case SetupEmail:
		switch step.State {
		case channels.StateWorking:
			return StatusDone, nil
		case channels.StateWaiting:
			return StatusRunning, nil
		case channels.StateNeedsAttention:
			return StatusNeedsAttention, nil
		}
	case SetupImport:
		switch {
		case step.State == "done":
			return StatusDone, nil
		case step.State == "running" || counts.migration:
			return StatusRunning, nil
		}
	case SetupInvite:
		progress := &StepProgress{Done: min(counts.teammates, counts.wanted), Total: counts.wanted}
		switch {
		case counts.teammates >= counts.wanted:
			return StatusDone, progress
		case counts.teammates > 0 || step.State == "invited":
			return StatusRunning, progress
		}
		return StatusNotStarted, progress
	case SetupTags:
		progress := &StepProgress{Done: min(counts.tags, tagsWanted), Total: tagsWanted}
		switch {
		case counts.tags >= tagsWanted:
			return StatusDone, progress
		case counts.tags > 0:
			return StatusRunning, progress
		}
		return StatusNotStarted, progress
	case SetupSavedReplies:
		if step.State == "added" {
			return StatusDone, nil
		}
	default:
		if setupDone(step) {
			return StatusDone, nil
		}
	}
	return StatusNotStarted, nil
}

var ticketPhrases = map[string]string{"under_100": "under 100 tickets a month", "100_500": "100–500 tickets a month",
	"500_2000": "500–2,000 tickets a month", "over_2000": "over 2,000 tickets a month"}

// SetupSummary says the answers back in the team's terms, for example "5 agents, moving from Freshdesk,
// renewal in December."; an answer not given is left out, and nil means none was given. What hurts most is
// never said back. The month carries its year when it is not this year (UTC).
func SetupSummary(answers domain.OnboardingAnswers, now time.Time) *string {
	var parts []string
	if answers.AgentCount != nil {
		if *answers.AgentCount == 1 {
			parts = append(parts, "1 agent")
		} else {
			parts = append(parts, fmt.Sprintf("%d agents", *answers.AgentCount))
		}
	}
	if answers.CurrentTool != nil {
		switch tool := *answers.CurrentTool; tool {
		case "email_only":
			parts = append(parts, "answering from an email inbox")
		case "other":
			parts = append(parts, "moving from another help desk")
		default:
			parts = append(parts, "moving from "+toolNames[tool])
		}
	}
	if answers.TicketsPerMonth != nil {
		parts = append(parts, ticketPhrases[*answers.TicketsPerMonth])
	}
	if answers.RenewalMonth != nil {
		if month, err := time.Parse("2006-01", *answers.RenewalMonth); err == nil {
			if month.Year() != now.UTC().Year() {
				parts = append(parts, "renewal in "+month.Format("January 2006"))
			} else {
				parts = append(parts, "renewal in "+month.Format("January"))
			}
		}
	}
	if len(parts) == 0 {
		return nil
	}
	line := strings.Join(parts, ", ") + "."
	line = strings.ToUpper(line[:1]) + line[1:]
	return &line
}
