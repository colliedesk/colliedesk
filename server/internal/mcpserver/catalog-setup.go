package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/url"
)

func setupProgressGet(c *call, _ map[string]any) (any, error) {
	var progress json.RawMessage
	if err := c.get("/api/v1/workspace/setup", nil, &progress); err != nil {
		return nil, err
	}
	return progress, nil
}

func setupGuideSet(c *call, arguments map[string]any) (any, error) {
	var out map[string]any
	if err := c.send(http.MethodPut, "/api/v1/agents/me/setup-guide", map[string]any{"hidden": arguments["hidden"]}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// setupProgressOutput is GET /api/v1/workspace/setup, which the dismiss tool answers too.
const setupProgressOutput = `{"type":"object","required":["steps","plan","summary","answers","migration_request","complete","recommended","reply_target_presets","reply_target_hours","reply_target_suggestion"],"properties":{` +
	`"steps":{"type":"array","items":{"type":"object","required":["key","name","state","status","progress","detail"],` +
	`"properties":{"key":{"type":"string"},"name":{"type":"string"},"state":{"type":"string"},` +
	`"status":{"type":"string","enum":["not_started","running","done","needs_attention","dismissed"]},` +
	`"progress":{"type":["object","null"],"properties":{"done":{"type":"integer"},"total":{"type":"integer"}}},"detail":{"type":["string","null"]}}}},` +
	`"plan":{"type":"array","items":{"type":"string"}},"summary":{"type":["string","null"]},` +
	`"answers":{"type":"object","properties":{"agent_count":{"type":["integer","null"]},"current_tool":{"type":["string","null"]},"tickets_per_month":{"type":["string","null"]},` +
	`"renewal_month":{"type":["string","null"]},"pain":{"type":["string","null"]},"answered_at":{"type":["string","null"]}}},` +
	`"migration_request":{"type":["object","null"],"properties":{"tool":{"type":"string"},"tool_name":{"type":["string","null"]},"requested_at":{"type":"string"}}},` +
	`"complete":{"type":"boolean"},"recommended":{"type":["string","null"]},` +
	`"reply_target_presets":{"type":"array","items":{"type":"object","required":["key","name","targets"],"properties":{"key":{"type":"string"},"name":{"type":"string"},"targets":{"type":"object"}}}},` +
	`"reply_target_hours":{"type":"object","required":["kept","day_minutes","hours"],"properties":{"kept":{"type":"boolean"},"day_minutes":{"type":"integer"},` +
	`"hours":{"type":"array","items":{"type":"object","required":["day","open"],"properties":{"day":{"type":"string"},"open":{"type":"boolean"},"from":{"type":"string"},"to":{"type":"string"}}}}}},` +
	`"reply_target_suggestion":{"type":["object","null"],"required":["preset","basis","median_first_reply_minutes"],"properties":{"preset":{"type":"string"},"basis":{"type":"string"},"median_first_reply_minutes":{"type":["integer","null"]}}}}}`

func setupProgressGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_setup_progress_get",
		Title: "Show the workspace's setup plan",
		Description: `Show the setup plan and every getting-started step. plan lists, in order, the core steps the team's About your team answers call for ` +
			`(email, import unless the team answers email only, invite unless it is a team of one, saved_replies, tags, first_reply); summary says the answers back ` +
			`("5 agents, moving from Freshdesk, renewal in December."); answers holds them (change them with colliedesk_onboarding_answers_set). ` +
			`Each step has a name, a status that means the same for every step (not_started, running, done, needs_attention with detail saying why, or dismissed: ` +
			`set aside with colliedesk_setup_step_dismiss) and its detailed state: email (none, waiting, working, needs_attention), ` +
			`import (none, running, done; running status also while a Move my data for me request waits, see migration_request), ai_drafts (none, on, nothing_to_read: off with no import and no published article to draft from, ` +
			`unavailable: off with no built-in AI on this server and no provider of the workspace's own), reply_targets (none, on), ` +
			`agent (none, connected), connected for a live agent token or an app connected with OAuth such as yours, invite (alone, invited, joined; progress counts the teammates joined of those the team said it has), ` +
			`saved_replies (none, added: a saved reply exists), tags (none, added; progress counts them of 3, done at 3) and first_reply (none, sent; a delivered reply, never a note). ` +
			`The steps come in the order the sign-up goal suggests, and recommended names the one it puts first while it is not done. complete is true when every step of plan is done or dismissed: ` +
			`ai_drafts, reply_targets and agent are offers that never hold the setup back. ` +
			`reply_target_presets lists the reply targets presets in business minutes, a day being reply_target_hours.day_minutes; ` +
			`reply_target_suggestion names the one that fits the team (from the median first reply of the imported history), or is null when ` +
			`reply targets are on or this token may not change them. ` +
			`To finish ai_drafts call colliedesk_ai_slot_set (slot draft, enabled true, default_level suggest) with source server when ` +
			`colliedesk_ai_settings_get shows the server's built-in AI offers drafts (included in the plan), else source provider with provider_id ` +
			`(one of the workspace's own providers, which bills the workspace); a slot that already has a source keeps it. To finish reply_targets ` +
			`call colliedesk_response_targets_set with a preset's targets, enabled true, warn_before_minutes 30 and the hours in reply_target_hours: ` +
			`when kept is true they are the hours already set in Settings, which a preset never replaces; otherwise Monday to Friday, 09:00 to 18:00. ` +
			`To ask Colliedesk to move the data, use colliedesk_billing_action (action migration_request). Computed on every call.`,
		REST:   []string{"GET /api/v1/workspace/setup"},
		Input:  noArguments,
		Output: setupProgressOutput,
		run:    setupProgressGet,
	}
}

func onboardingAnswersSetSpec() Spec {
	return Spec{
		Name:  "colliedesk_onboarding_answers_set",
		Title: "Record what the team said about itself",
		Description: `Record the About your team answers that shape the setup plan: agent_count (1 to 1000, everyone who answers customers), current_tool ` +
			`(freshdesk, helpscout, zendesk, email_only, other), tickets_per_month (under_100, 100_500, 500_2000, over_2000), renewal_month (YYYY-MM, when the ` +
			`current help desk plan renews) and pain (cost, slow_replies, too_complex, missing_features, switching_effort, other). Only the answers given change; ` +
			`null clears one; no answer at all records that the team skipped the questions. Answers the stored answers; colliedesk_setup_progress_get then shows the plan they shape. ` +
			`A value that is not listed is refused with fields naming how to fix it. Safe to repeat.`,
		Idempotent: true,
		REST:       []string{"PATCH /api/v1/workspace/onboarding"},
		Input: `{"type":"object","additionalProperties":false,"properties":{` +
			`"agent_count":{"type":["integer","null"],"minimum":1,"maximum":1000},` +
			`"current_tool":{"type":["string","null"],"enum":["freshdesk","helpscout","zendesk","email_only","other",null]},` +
			`"tickets_per_month":{"type":["string","null"],"enum":["under_100","100_500","500_2000","over_2000",null]},` +
			`"renewal_month":{"type":["string","null"],"pattern":"^[0-9]{4}-(0[1-9]|1[0-2])$"},` +
			`"pain":{"type":["string","null"],"enum":["cost","slow_replies","too_complex","missing_features","switching_effort","other",null]}}}`,
		Output: `{"type":"object","required":["agent_count","current_tool","tickets_per_month","renewal_month","pain","answered_at"],"properties":{` +
			`"agent_count":{"type":["integer","null"]},"current_tool":{"type":["string","null"]},"tickets_per_month":{"type":["string","null"]},` +
			`"renewal_month":{"type":["string","null"]},"pain":{"type":["string","null"]},"answered_at":{"type":["string","null"]}}}`,
		run: func(c *call, arguments map[string]any) (any, error) {
			var out map[string]any
			if err := c.send(http.MethodPatch, "/api/v1/workspace/onboarding", arguments, &out); err != nil {
				return nil, err
			}
			return out, nil
		},
	}
}

func setupStepDismissSpec() Spec {
	return Spec{
		Name:  "colliedesk_setup_step_dismiss",
		Title: "Dismiss a setup step, or bring it back",
		Description: `Set one setup step aside for the whole team (dismissed true): while it is not done its status is dismissed and the plan counts as complete ` +
			`without it. dismissed false brings it back with its real status. step is a key of colliedesk_setup_progress_get (email, import, invite, saved_replies, ` +
			`tags, first_reply, ai_drafts, reply_targets, agent). Answers the setup progress, as colliedesk_setup_progress_get does. Safe to repeat.`,
		Idempotent: true,
		REST:       []string{"PUT /api/v1/workspace/setup/steps/{step}/dismissal", "DELETE /api/v1/workspace/setup/steps/{step}/dismissal"},
		Input: `{"type":"object","additionalProperties":false,"required":["step","dismissed"],"properties":{` +
			`"step":{"type":"string","enum":["email","import","invite","saved_replies","tags","first_reply","ai_drafts","reply_targets","agent"]},` +
			`"dismissed":{"type":"boolean"}}}`,
		Output: setupProgressOutput,
		run: func(c *call, arguments map[string]any) (any, error) {
			step, _ := arguments["step"].(string)
			method := http.MethodPut
			if dismissed, _ := arguments["dismissed"].(bool); !dismissed {
				method = http.MethodDelete
			}
			var progress json.RawMessage
			if err := c.send(method, "/api/v1/workspace/setup/steps/"+url.PathEscape(step)+"/dismissal", nil, &progress); err != nil {
				return nil, err
			}
			return progress, nil
		},
	}
}

func trialEmailsSetSpec() Spec {
	return Spec{
		Name:  "colliedesk_trial_emails_set",
		Title: "Turn the trial emails on or off",
		Description: `Turn the emails from Chinh about the trial on or off for the team member this token acts as (subscribed false stops all of them but the ` +
			`notice two days before the trial ends). Others keep their own choice. Works on a locked workspace too. Safe to repeat.`,
		Idempotent: true,
		REST:       []string{"PUT /api/v1/agents/me/trial-emails"},
		Input:      `{"type":"object","additionalProperties":false,"required":["subscribed"],"properties":{"subscribed":{"type":"boolean"}}}`,
		Output:     `{"type":"object","required":["subscribed"],"properties":{"subscribed":{"type":"boolean"}}}`,
		run: func(c *call, arguments map[string]any) (any, error) {
			var out map[string]any
			if err := c.send(http.MethodPut, "/api/v1/agents/me/trial-emails", map[string]any{"subscribed": arguments["subscribed"]}, &out); err != nil {
				return nil, err
			}
			return out, nil
		},
	}
}

func setupGuideSetSpec() Spec {
	return Spec{
		Name:  "colliedesk_setup_guide_set",
		Title: "Hide or show the setup guide in the inbox",
		Description: `Hide the setup guide from the inbox of the team member this token acts as, or show it again. Other team members keep their own choice. ` +
			`Safe to repeat.`,
		Idempotent: true,
		REST:       []string{"PUT /api/v1/agents/me/setup-guide"},
		Input:      `{"type":"object","additionalProperties":false,"required":["hidden"],"properties":{"hidden":{"type":"boolean"}}}`,
		Output:     `{"type":"object","required":["hidden"],"properties":{"hidden":{"type":"boolean"}}}`,
		run:        setupGuideSet,
	}
}
