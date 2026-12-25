package mcpserver

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// toolError is a failure the model should read and act on. It becomes an isError result, never a
// protocol error, so the model can correct itself.
type toolError struct{ message string }

func (e *toolError) Error() string { return e.message }

// refuse turns a failure of a REST call into the message a model sees. notFound is the text for a
// 404, which only the tool knows how to word. Each refusal records its kind for the tool call log line.
func (c *call) refuse(err error, notFound string) error {
	if errors.Is(err, errTooLarge) {
		return c.refusal("too_large", "The answer is too large to return in one call (over 16 MiB). Open this in the web app, or ask an admin to export the data.")
	}
	failure, ok := err.(*restError)
	if !ok {
		return err // nil, a *toolError or an unplanned failure: nothing to translate
	}
	switch {
	case failure.Status == 403 && (failure.Code == "permission_missing" || failure.Code == "role_exceeds_yours" || failure.Code == "member_outranks_you"):
		return c.refusal("permission_missing", permissionText(c, failure))
	case failure.Status == 403 && failure.Code == "person_only":
		return c.refusal("person_only", personOnlyText(failure))
	case failure.Status == 401:
		return c.refusal("token_invalid", "This Colliedesk token is no longer valid: it was revoked or it expired. Ask the person you work for to create a new one in Settings → External AI agents.")
	case failure.Status == 402 && failure.Code == "workspace_locked":
		return c.refusal("workspace_locked", "This workspace is locked: its trial ended and no plan is active. Only exporting the data works until someone with billing:manage chooses a plan, so no inbox tool can read or change anything now.")
	case failure.Status == 402:
		return c.refusal("plan_refused", "Colliedesk refused because of the plan: "+failure.Message)
	case failure.Status == 403:
		return c.refusal("forbidden", "Colliedesk refused this: "+failure.Message)
	case failure.Status == 404 && notFound != "":
		return c.refusal("not_found", notFound)
	case failure.Status == 404:
		return c.refusal("not_found", "Colliedesk could not find that.")
	case failure.Status == 410 && failure.Code == "results_refreshed":
		// A number's list is kept a day; the same call can never work again.
		return c.refusal("not_found", "These numbers were refreshed, so this result no longer opens anything. Read them again and use the new result: "+
			"colliedesk_results_history_get for a result with :history., colliedesk_results_get for one with :30d. or :7d.")
	case failure.Status == 409 && failure.Code == "synced_from_freshdesk":
		return c.refusal("conflict", "Nothing was sent: this conversation is kept in sync with Freshdesk, which is still where the team answers customers. "+
			"Write a note instead with colliedesk_note_add, or answer in Freshdesk. Once the support email reaches Colliedesk, an admin switches with "+
			"colliedesk_import_switch (import_id "+failure.ImportID+"), and replies work here.")
	case failure.Status == 409 && failure.Code == "required_fields_missing":
		return c.refusal("conflict", c.missingFieldsText(failure))
	case failure.Status == 409 && failure.Code == "field_in_use":
		return c.refusal("conflict", "Nothing was deleted: a conversation holds a value of this field, or a saved view filters by it. "+
			"Archive it instead with colliedesk_conversation_field_save (action archive): it comes off conversations and its values are kept.")
	case failure.Status == 409 && failure.Code == "group_in_use":
		return c.refusal("conflict", "Nothing was deleted: a conversation is in this group, or a saved view or a rule names it (the trash included). "+
			"Archive it instead with colliedesk_group_save (action archive): its conversations keep it.")
	case (failure.Status == 400 || failure.Status == 422) && c.archivedGroup != "" &&
		(failure.Message == domain.UnknownGroup().Error() || failure.Fields["actions.group_id"] != ""):
		return c.refusal("rejected", fmt.Sprintf("Nothing was changed: the group %q is archived, so nothing new can go into it. "+
			"Bring it back with colliedesk_group_save (action restore), or pick another from colliedesk_groups_list.", c.archivedGroup))
	case failure.Status == 400 && failure.Message == domain.UnknownGroup().Error():
		return c.refusal("rejected", "Nothing was changed: no group in use with that id in this workspace. List them with colliedesk_groups_list.")
	case failure.Status == 409 && failure.Code == "conversation_spam":
		return c.refusal("conflict", "A conversation in Spam keeps its status, so nothing was changed. Take it out with colliedesk_conversations_spam (spam: false), "+
			"which puts it back in the status it had; then change it.")
	case failure.Status == 409 && failure.Code == "template_in_trash":
		return c.refusal("conflict", "The template is in the trash; undelete it or pick another: colliedesk_kb_template_trash (restore) brings it back, "+
			"colliedesk_kb_templates_list lists the others.")
	case failure.Status == 409 && failure.Code == "approval_required":
		return c.refusal("conflict", "A collection of this article needs an approved version of exactly this text before it is published. "+
			"Send it for review with colliedesk_kb_article_send_for_review (reviewer_ids: teammates who may publish, from colliedesk_agents_list; "+
			"locale for a translation, which must be a draft first); once one approves it, publish it. colliedesk_kb_reviews_list shows its reviews.")
	case failure.Status == 409 && failure.Code == "media_kept":
		return c.refusal("conflict", "Colliedesk refused this: "+failure.Message+" colliedesk_kb_media_replace_undo (replacement_id) undoes it; "+
			"then purge the items again, leaving them in the trash until then.")
	case failure.Status == 409 && failure.Code == "lookup_tool_changed":
		return c.refusal("conflict", "Colliedesk refused this: "+failure.Message+" colliedesk_ai_lookup_server_check reads the server again, "+
			"colliedesk_ai_lookup_servers_get shows the tool with its new fingerprint.")
	case failure.Status == 409:
		return c.refusal("conflict", "Colliedesk refused this: "+failure.Message)
	case failure.Status == 400 || failure.Status == 422:
		// Each refused field with why, so the next call fixes it.
		text := "Colliedesk rejected the request: " + failure.Message
		for _, field := range slices.Sorted(maps.Keys(failure.Fields)) {
			text += " " + field + ": " + failure.Fields[field]
		}
		return c.refusal("rejected", text)
	case failure.Status == 503 && failure.Message != "":
		return c.refusal("unavailable", "Colliedesk cannot do this right now: "+failure.Message)
	case failure.Status == 429:
		wait := ""
		if failure.RetryAfter != "" {
			wait = " Try again in " + failure.RetryAfter + " seconds."
		}
		// Only this email waits: the rest of the workspace goes on, and so does a link.
		if failure.Code == "resend_too_soon" || failure.Code == "email_limit" {
			return c.refusal("rate_limited", "Nothing was sent: "+failure.Message+wait+` delivery "link" makes a link to pass on now.`)
		}
		return c.refusal("rate_limited", "Colliedesk is rate limiting this workspace."+wait)
	}
	return failure
}

// refusal is a planned refusal with message, remembered with its kind (a short fixed word such as
// not_found) so the tool call log line can name why the call failed without its text.
func (c *call) refusal(kind, message string) error {
	refused := &toolError{message}
	if c.refusals == nil {
		c.refusals = map[*toolError]string{}
	}
	c.refusals[refused] = kind
	return refused
}

// permissionText keeps Colliedesk's own sentence (it names the permission and how to get it) and adds
// what a model needs to act on it: the permissions by name, and whether the token or its person lacks them.
func permissionText(c *call, failure *restError) string {
	text := "Colliedesk refused this: " + failure.Message
	if len(failure.MissingPermissions) > 0 {
		text += " Missing: " + strings.Join(failure.MissingPermissions, ", ") + "."
	}
	it := "it"
	if len(failure.MissingPermissions) > 1 {
		it = "them"
	}
	switch failure.MissingFrom {
	case "token":
		text += " Your person holds " + it + " but this token was not given " + it + ": tell them, so they can make a token that includes " + it + " (Settings → External AI agents). Do not try the call again with this token."
	case "person":
		text += " The person you act for does not hold " + it + " either"
		if len(failure.Ask) > 0 {
			text += "; " + strings.Join(failure.Ask, ", ") + " can give them a role that includes " + it
		}
		text += ". Tell them; do not try the call again until they have it."
	}
	return text
}

// personOnlyText says that only a person does this, and where in the web app.
func personOnlyText(failure *restError) string {
	text := "Colliedesk refused this: " + failure.Message
	if failure.Where != "" {
		text += " A person does it in the web app at " + failure.Where + "."
	}
	return text + " No agent token can do it; tell the person you work for."
}

// failureText is what the model reads when a tool failed. A tool that changed data before it failed
// says so: the model must not believe that nothing changed, and must know whether repeating is safe.
func failureText(c *call, err error) string {
	message, planned := "", false
	if toolErr, ok := err.(*toolError); ok {
		message, planned = toolErr.message, true
	} else {
		message = "Colliedesk hit an internal problem while running " + c.spec.Name + "."
	}
	switch {
	case c.wrote && c.spec.Idempotent:
		message += " Some changes of this call may already be applied. It is safe to repeat the call: you state the result you want, so a repeat applies only what is missing."
	case c.wrote:
		message += " Part of this call may already be saved. Read the conversation before you call this tool again, so nothing is added twice."
	case !planned:
		message += " Nothing is known to have changed. Try again; if it keeps failing, tell a workspace admin."
	}
	return message
}
