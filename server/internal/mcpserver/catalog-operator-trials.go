package mcpserver

import (
	"fmt"
	"net/http"
	"net/url"
)

// The operator tools of the trial emails (#242): the Trials screen of the console. Reading is granted to an
// operator token; a send, a discard or a pause always becomes a request an operator approves.

const askOutput = `{"type":"object","required":["agent_request"],"properties":{"agent_request":{"type":"object"},"next":{"type":"string"}}}`

var lifecycleKeyEnum = `"enum":["E0","E1","E2","E3","E4","E5","E6","E7","E8","E9","P1","P3","P7","paid_d14"]`

func operatorTrialsSpecs() []Spec {
	return []Spec{
		operatorRead("colliedesk_operator_trials_list", "List the trials in the trial emails",
			"List the cloud sign-ups whose trial runs or ended less than 8 days ago, newest first, with their names, plan, trial end, whether the sign-up was internal, "+
				"when they were activated, until when their trial emails are paused, and each trial email (key, status, time).",
			"/api/v1/operator/trials", []string{"limit"}),
		operatorRead("colliedesk_operator_trials_activation_get", "Show activation by sign-up week",
			"Show, per sign-up week (Monday, UTC), how many cloud sign-ups there were, how many were activated within 7 days (support address working and a customer who wrote in answered), "+
				"that share and the median hours to activation. Internal sign-ups are left out. from and to are dates (YYYY-MM-DD); the default is the last 12 weeks.",
			"/api/v1/operator/trials/activation", []string{"from", "to"}),
		operatorRead("colliedesk_operator_lifecycle_emails_list", "List the trial emails",
			"List the trial emails, newest first. status drafted lists the E3 help center drafts waiting for an operator, with subject and body; sent, rejected and discarded the others. "+
				"workspace_id narrows them to one workspace.",
			"/api/v1/operator/lifecycle-emails", []string{"status", "workspace_id", "limit"}),
		{
			Name: "colliedesk_operator_lifecycle_email_send", Title: "Ask to send a drafted trial email",
			Description: `Ask an operator to send one drafted trial email (E3) to the workspace's team, as drafted or with your subject and body. It always becomes a request; ` +
				`it is never sent by itself. Find drafts with colliedesk_operator_lifecycle_emails_list (status drafted).` + operatorToolNote,
			Operator: true,
			REST:     []string{"POST /api/v1/operator/lifecycle-emails/{workspace_id}/{key}/send"},
			Input: `{"type":"object","additionalProperties":false,"required":["workspace_id","key"],"properties":{"workspace_id":{"type":"string",` + uuid + `},` +
				`"key":{"type":"string",` + lifecycleKeyEnum + `},"subject":{"type":"string","minLength":1,"maxLength":200},"body":{"type":"string","minLength":1,"maxLength":20000}}}`,
			Output: askOutput,
			run: func(c *call, arguments map[string]any) (any, error) {
				body := map[string]any{}
				for _, name := range []string{"subject", "body"} {
					if value, ok := arguments[name]; ok {
						body[name] = value
					}
				}
				if err := mustBeDraft(c, arguments); err != nil {
					return nil, err
				}
				return ask(c, http.MethodPost, lifecycleEmailPath(arguments)+"/send", body)
			},
		},
		{
			Name: "colliedesk_operator_lifecycle_email_discard", Title: "Ask to discard a drafted trial email",
			Description: `Ask an operator to drop one drafted trial email (E3) without sending it; it is never drafted again for that workspace. It always becomes a request.` + operatorToolNote,
			Operator:    true,
			REST:        []string{"POST /api/v1/operator/lifecycle-emails/{workspace_id}/{key}/discard"},
			Input: `{"type":"object","additionalProperties":false,"required":["workspace_id","key"],"properties":{"workspace_id":{"type":"string",` + uuid + `},` +
				`"key":{"type":"string",` + lifecycleKeyEnum + `}}}`,
			Output: askOutput,
			run: func(c *call, arguments map[string]any) (any, error) {
				if err := mustBeDraft(c, arguments); err != nil {
					return nil, err
				}
				return ask(c, http.MethodPost, lifecycleEmailPath(arguments)+"/discard", nil)
			},
		},
		{
			Name: "colliedesk_operator_trial_pause", Title: "Ask to pause or resume a trial's emails",
			Description: `Ask an operator to pause the automatic trial emails of one workspace (paused true, for hours, 1 to 720, default 48), for example while its team is answered by hand, ` +
				`or to resume them (paused false; an email whose window passed is skipped, never sent late). It always becomes a request.` + operatorToolNote,
			Operator: true,
			REST:     []string{"PUT /api/v1/operator/trials/{workspace_id}/pause", "DELETE /api/v1/operator/trials/{workspace_id}/pause"},
			Input: `{"type":"object","additionalProperties":false,"required":["workspace_id","paused"],"properties":{"workspace_id":{"type":"string",` + uuid + `},` +
				`"paused":{"type":"boolean"},"hours":{"type":"integer","minimum":1,"maximum":720}}}`,
			Output: askOutput,
			run: func(c *call, arguments map[string]any) (any, error) {
				path := "/api/v1/operator/trials/" + url.PathEscape(fmt.Sprint(arguments["workspace_id"])) + "/pause"
				if paused, _ := arguments["paused"].(bool); !paused {
					return ask(c, http.MethodDelete, path, nil)
				}
				body := map[string]any{}
				if hours, ok := arguments["hours"]; ok {
					body["hours"] = hours
				}
				return ask(c, http.MethodPut, path, body)
			},
		},
	}
}

// mustBeDraft refuses a send or a discard of an email that is not a draft before it becomes a request an
// operator could only reject.
func mustBeDraft(c *call, arguments map[string]any) error {
	var drafts struct {
		Items []struct {
			Key string `json:"key"`
		} `json:"items"`
	}
	values := url.Values{"status": {"drafted"}, "workspace_id": {fmt.Sprint(arguments["workspace_id"])}, "limit": {"200"}}
	if err := c.get("/api/v1/operator/lifecycle-emails", values, &drafts); err != nil {
		return err
	}
	for _, draft := range drafts.Items {
		if draft.Key == fmt.Sprint(arguments["key"]) {
			return nil
		}
	}
	return &toolError{fmt.Sprintf("%v of that workspace is not a draft (it was sent, discarded or never drafted). "+
		"List the drafts with colliedesk_operator_lifecycle_emails_list (status drafted).", arguments["key"])}
}

func lifecycleEmailPath(arguments map[string]any) string {
	return "/api/v1/operator/lifecycle-emails/" + url.PathEscape(fmt.Sprint(arguments["workspace_id"])) + "/" + url.PathEscape(fmt.Sprint(arguments["key"]))
}
