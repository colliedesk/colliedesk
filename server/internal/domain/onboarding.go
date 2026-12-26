package domain

import (
	"slices"
	"time"
)

// The answers a cloud sign-up may give; the lists match contracts/openapi.yaml and the CHECK
// constraints of workspace_onboarding.
var (
	OnboardingGoals   = []string{"leave_helpdesk", "shared_inbox", "lower_cost", "ai_agents", "other"}
	OnboardingRoles   = []string{"founder", "support_lead", "support_agent", "developer", "other"}
	OnboardingSources = []string{"x", "email", "search", "ai_chatgpt", "ai_claude", "ai_gemini", "ai_perplexity", "ai_other", "tiktok", "youtube", "reddit", "github", "referral", "other"}
)

// Onboarding holds what a person said about their team at cloud sign-up. A nil field was not answered.
type Onboarding struct {
	Goal   *string
	Role   *string
	Source *string
}

// Valid reports whether every given answer is one of its listed values.
func (o Onboarding) Valid() bool {
	return validAnswer(o.Goal, OnboardingGoals) && validAnswer(o.Role, OnboardingRoles) && validAnswer(o.Source, OnboardingSources)
}

// Properties returns the given answers by name, for the trial_started funnel event; nil when none were given.
func (o Onboarding) Properties() map[string]any {
	var properties map[string]any
	for name, value := range map[string]*string{"goal": o.Goal, "role": o.Role, "source": o.Source} {
		if value == nil {
			continue
		}
		if properties == nil {
			properties = map[string]any{}
		}
		properties[name] = *value
	}
	return properties
}

func validAnswer(value *string, allowed []string) bool {
	return value == nil || slices.Contains(allowed, *value)
}

// The About your team answers (#242); the lists match contracts/openapi.yaml and the CHECK
// constraints of workspace_onboarding.
var (
	OnboardingCurrentTools    = []string{"freshdesk", "helpscout", "zendesk", "email_only", "other"}
	OnboardingTicketsPerMonth = []string{"under_100", "100_500", "500_2000", "over_2000"}
	OnboardingPains           = []string{"cost", "slow_replies", "too_complex", "missing_features", "switching_effort", "other"}
)

// Onboarding answer limits.
const (
	MinOnboardingAgents = 1
	MaxOnboardingAgents = 1000
)

// OnboardingAnswers are what a team said on About your team and in Move my data for me. A nil field was not
// answered; RenewalMonth is "YYYY-MM". AnsweredAt is when the team last answered or skipped them.
type OnboardingAnswers struct {
	AgentCount      *int       `json:"agent_count"`
	CurrentTool     *string    `json:"current_tool"`
	TicketsPerMonth *string    `json:"tickets_per_month"`
	RenewalMonth    *string    `json:"renewal_month"`
	Pain            *string    `json:"pain"`
	AnsweredAt      *time.Time `json:"answered_at"`
}

// Properties returns the given answers by name, for the setup step funnel events; nil values are left out.
func (o OnboardingAnswers) Properties() map[string]any {
	properties := map[string]any{}
	if o.AgentCount != nil {
		properties["agent_count"] = *o.AgentCount
	}
	for name, value := range map[string]*string{"current_tool": o.CurrentTool, "tickets_per_month": o.TicketsPerMonth,
		"renewal_month": o.RenewalMonth, "pain": o.Pain} {
		if value != nil {
			properties[name] = *value
		}
	}
	return properties
}
