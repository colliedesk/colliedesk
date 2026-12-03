package mcpserver

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// DefaultToolset is the toolset /mcp always lists, and the only one when the URL names none: the
// daily inbox work and the first-run setup the server instructions point an agent to.
const DefaultToolset = "inbox"

// allToolsets is the toolsets value that lists every tool.
const allToolsets = "all"

// Toolset is a group of tools a client loads together. A client adds one to the default by naming it
// in its connector URL (/mcp?toolsets=kb,help_center). The list decides what a client sees, never
// what a token may do: a tool outside the loaded toolsets still answers a call by its name.
type Toolset struct {
	Name string
	// Doc says what the toolset is for, in a few words, for colliedesk_whoami and the user guide.
	Doc   string
	Tools []string
}

// toolsets is every workspace tool, each in exactly one toolset (TestEveryToolBelongsToExactlyOneToolset).
// The default comes first. The tool list a client loads stays within its budget because a client that
// does not ask for more loads the default only (docs/internals/performance.md, "MCP tool list budget").
var toolsets = []Toolset{
	{Name: DefaultToolset, Doc: "daily inbox work: conversations, replies, notes, drafts, customers, tags, saved replies to use, reading the knowledge base, and the first-run setup", Tools: []string{
		"colliedesk_whoami", "colliedesk_inbox_search", "colliedesk_inbox_activity", "colliedesk_live_chats", "colliedesk_conversation_get",
		"colliedesk_conversation_presence", "colliedesk_time_entries_list", "colliedesk_attachment_get", "colliedesk_conversation_update",
		"colliedesk_conversations_bulk_update", "colliedesk_conversations_spam", "colliedesk_note_add", "colliedesk_note_mention",
		"colliedesk_mentions_list", "colliedesk_mentions_mark_read", "colliedesk_reply_send", "colliedesk_reply_retry", "colliedesk_reply_draft",
		"colliedesk_reply_draft_restore", "colliedesk_conversation_create", "colliedesk_conversation_start",
		"colliedesk_messages_move", "colliedesk_message_moves_list", "colliedesk_message_move_undo",
		"colliedesk_contacts_find", "colliedesk_contact_get", "colliedesk_contact_create", "colliedesk_contact_update", "colliedesk_contact_merge",
		"colliedesk_contact_unmerge", "colliedesk_tags_list", "colliedesk_tag_rename", "colliedesk_tag_delete", "colliedesk_agents_list",
		"colliedesk_saved_replies_list", "colliedesk_saved_reply_get", "colliedesk_saved_reply_create", "colliedesk_saved_views_list",
		"colliedesk_kb_collections_list", "colliedesk_kb_articles_search", "colliedesk_kb_article_get", "colliedesk_kb_article_ask",
		"colliedesk_kb_article_ask_withdraw", "colliedesk_docs_search", "colliedesk_problem_report",
		"colliedesk_setup_progress_get", "colliedesk_setup_step_dismiss", "colliedesk_onboarding_answers_set", "colliedesk_setup_guide_set",
		"colliedesk_email_channel_get", "colliedesk_email_channel_update", "colliedesk_email_domain_verify", "colliedesk_email_test_message_send",
		"colliedesk_email_forwarding_confirmation_get", "colliedesk_gmail_connect", "colliedesk_microsoft_connect", "colliedesk_invite_create",
	}},
	{Name: "kb", Doc: "writing the knowledge base: articles, drafts, reviews, collections, templates, translations, images, files and videos, knowledge gaps and article statistics", Tools: []string{
		"colliedesk_kb_collection_create", "colliedesk_kb_collection_update", "colliedesk_kb_collection_delete", "colliedesk_kb_collections_trash",
		"colliedesk_kb_collection_undelete", "colliedesk_kb_order_set", "colliedesk_kb_templates_list", "colliedesk_kb_template_get",
		"colliedesk_kb_template_create", "colliedesk_kb_template_update", "colliedesk_kb_template_delete", "colliedesk_kb_template_undelete",
		"colliedesk_kb_template_history", "colliedesk_kb_template_version_restore", "colliedesk_kb_articles_export", "colliedesk_kb_tags_list",
		"colliedesk_kb_article_create", "colliedesk_kb_article_update", "colliedesk_kb_article_delete", "colliedesk_kb_articles_trash",
		"colliedesk_kb_article_undelete", "colliedesk_kb_article_history", "colliedesk_kb_article_version_restore", "colliedesk_kb_article_ai_exclude",
		"colliedesk_kb_article_ai_include", "colliedesk_kb_article_draft_publish", "colliedesk_kb_article_draft_discard", "colliedesk_kb_article_votes_get",
		"colliedesk_kb_article_votes_reset", "colliedesk_kb_article_conflicts_list", "colliedesk_kb_article_conflicts_clear", "colliedesk_kb_article_stats",
		"colliedesk_kb_search_report", "colliedesk_kb_gaps_list", "colliedesk_kb_gap_get", "colliedesk_kb_gap_update", "colliedesk_kb_gap_draft",
		"colliedesk_kb_gap_article_start", "colliedesk_kb_article_from_reply", "colliedesk_kb_article_send_for_review", "colliedesk_kb_reviews_list",
		"colliedesk_kb_review_get", "colliedesk_kb_review_approve", "colliedesk_kb_review_request_changes", "colliedesk_kb_review_withdraw",
		"colliedesk_kb_articles_publish", "colliedesk_kb_articles_bulk", "colliedesk_kb_articles_bulk_undo", "colliedesk_kb_image_upload",
		"colliedesk_kb_image_import", "colliedesk_kb_image_get", "colliedesk_kb_media_list", "colliedesk_kb_media_get", "colliedesk_kb_media_update",
		"colliedesk_kb_media_trash", "colliedesk_kb_media_trash_list", "colliedesk_kb_media_undelete", "colliedesk_kb_media_purge",
		"colliedesk_kb_media_replace", "colliedesk_kb_media_replace_undo", "colliedesk_kb_file_upload", "colliedesk_kb_article_attachments_set",
		"colliedesk_kb_video_upload_start", "colliedesk_kb_video_upload_part", "colliedesk_kb_video_upload_status", "colliedesk_kb_video_upload_list",
		"colliedesk_kb_video_upload_cancel", "colliedesk_kb_video_upload_complete", "colliedesk_kb_video_poster_set",
		"colliedesk_kb_translations_list", "colliedesk_kb_translations_trash", "colliedesk_kb_translation_create", "colliedesk_kb_translation_get",
		"colliedesk_kb_translation_update", "colliedesk_kb_translation_delete", "colliedesk_kb_translation_undelete", "colliedesk_kb_translation_history",
		"colliedesk_kb_translation_version_restore", "colliedesk_kb_collection_translation_set", "colliedesk_kb_collection_translation_delete",
		"colliedesk_my_kb_editor_set", "colliedesk_my_kb_list_columns_set",
	}},
	{Name: "help_center", Doc: "the public help centers: create, address and domain, languages, theme, analytics and Search Console", Tools: []string{
		"colliedesk_help_centers_list", "colliedesk_help_center_get", "colliedesk_help_center_create", "colliedesk_help_center_update",
		"colliedesk_help_center_delete", "colliedesk_help_center_languages_get", "colliedesk_help_center_languages_set",
		"colliedesk_help_center_theme_get", "colliedesk_help_center_theme_check", "colliedesk_help_center_theme_update",
		"colliedesk_help_center_search_console_get", "colliedesk_help_center_search_console_update", "colliedesk_help_center_analytics_get",
		"colliedesk_help_center_analytics_set", "colliedesk_help_center_analytics_test", "colliedesk_help_center_freshdesk_redirect_get",
		"colliedesk_help_center_domain_get", "colliedesk_help_center_domain_set", "colliedesk_help_center_domain_check", "colliedesk_help_center_domain_remove",
	}},
	{Name: "ai", Doc: "Colliedesk's own AI: providers and models, AI drafts and triage, automatic answers and their checks, backtests, the help chat AI and its usage", Tools: []string{
		"colliedesk_ai_settings_get", "colliedesk_ai_models_list", "colliedesk_ai_provider_add", "colliedesk_ai_provider_update",
		"colliedesk_ai_provider_key_set", "colliedesk_ai_provider_check", "colliedesk_ai_provider_remove", "colliedesk_ai_slot_set",
		"colliedesk_ai_usage_get", "colliedesk_ai_automatic_limits_set", "colliedesk_ai_backtest_start", "colliedesk_ai_backtest_get",
		"colliedesk_ai_backtest_rows_list", "colliedesk_ai_backtest_cancel", "colliedesk_ai_backtest_delete", "colliedesk_ai_chat_usage_get",
		"colliedesk_ai_chat_sessions_list", "colliedesk_ai_chat_session_get", "colliedesk_ai_chat_session_delete", "colliedesk_ai_chat_preview",
		"colliedesk_channel_ai_get", "colliedesk_channel_ai_set", "colliedesk_ai_source_consent_set", "colliedesk_ai_source_consent_remove",
		"colliedesk_channel_ai_intake_readiness_get", "colliedesk_channel_ai_intake_evaluations_list", "colliedesk_channel_ai_intake_evaluation_record",
		"colliedesk_ai_auto_answer_readiness_get", "colliedesk_ai_auto_answer_replay_get", "colliedesk_ai_draft_auto_send_stop",
		"colliedesk_ai_auto_answer_check_set", "colliedesk_ai_auto_answer_feedback_list", "colliedesk_ai_draft_create", "colliedesk_ai_draft_get",
		"colliedesk_ai_drafts_list", "colliedesk_ai_draft_discard", "colliedesk_ai_triage_get", "colliedesk_ai_triage_create",
		"colliedesk_ai_triage_accept", "colliedesk_ai_triage_dismiss", "colliedesk_ai_triage_undo",
	}},
	{Name: "channels", Doc: "channels and routing: chat and messaging channels and their intake queue, the web form, the help chat, rules, and disconnecting a mailbox", Tools: []string{
		"colliedesk_channels_list", "colliedesk_channels_get", "colliedesk_channels_events", "colliedesk_channels_create", "colliedesk_channels_update",
		"colliedesk_channels_check", "colliedesk_channels_held_replay", "colliedesk_channels_credentials_set", "colliedesk_channels_delete",
		"colliedesk_channels_held_discard", "colliedesk_conversation_chat_get", "colliedesk_channel_threads_list", "colliedesk_channel_thread_items",
		"colliedesk_channel_senders", "colliedesk_channel_unresolved_items", "colliedesk_intake_list", "colliedesk_intake_get",
		"colliedesk_intake_decide", "colliedesk_intake_requeue", "colliedesk_intake_summary", "colliedesk_intake_stats",
		"colliedesk_conversation_intake_get", "colliedesk_web_form_get", "colliedesk_web_form_update", "colliedesk_help_chat_get",
		"colliedesk_help_chat_live_set", "colliedesk_rules_list", "colliedesk_rule_save", "colliedesk_rule_trash",
		"colliedesk_email_channel_disconnect", "colliedesk_email_secret_rotate", "colliedesk_gmail_disconnect", "colliedesk_microsoft_disconnect",
	}},
	{Name: "library", Doc: "keeping saved replies and saved views: write, change, delete, restore and their history", Tools: []string{
		"colliedesk_saved_reply_update", "colliedesk_saved_reply_delete", "colliedesk_saved_reply_history", "colliedesk_saved_reply_version_restore",
		"colliedesk_saved_replies_trash", "colliedesk_saved_reply_undelete", "colliedesk_saved_view_create", "colliedesk_saved_view_update",
		"colliedesk_saved_view_delete", "colliedesk_saved_view_restore",
	}},
	{Name: "imports", Doc: "moving data in from another helpdesk: preview, run, report and undo an import", Tools: []string{
		"colliedesk_imports_list", "colliedesk_import_get", "colliedesk_import_preview", "colliedesk_import_start", "colliedesk_import_cancel",
		"colliedesk_import_key_set", "colliedesk_import_report", "colliedesk_import_undo", "colliedesk_import_people_list",
		"colliedesk_import_person_link", "colliedesk_import_person_unlink",
	}},
	{Name: "autofix", Doc: "Autofix: fixes a coding agent writes from conversations, the GitHub repositories and coding agents they use", Tools: []string{
		"colliedesk_autofix_status", "colliedesk_fixes_list", "colliedesk_fix_get", "colliedesk_conversation_fixes_list",
		"colliedesk_autofix_settings_get", "colliedesk_github_repositories_list", "colliedesk_github_connect", "colliedesk_github_disconnect",
		"colliedesk_autofix_repo_connect", "colliedesk_autofix_repo_update", "colliedesk_autofix_repo_disconnect",
		"colliedesk_autofix_repo_notes_include_set", "colliedesk_autofix_repo_notes_exclude", "colliedesk_fix_preview", "colliedesk_fix_send",
		"colliedesk_fix_retry", "colliedesk_fix_cancel", "colliedesk_fix_mark_deployed", "colliedesk_fix_unmark_deployed", "colliedesk_fix_pr_link",
		"colliedesk_fix_pr_unlink", "colliedesk_coding_agent_enable", "colliedesk_coding_agent_disable", "colliedesk_coding_agent_check",
		"colliedesk_cursor_key_set", "colliedesk_cursor_key_remove",
	}},
	{Name: "team", Doc: "the team: invites, roles and members, sign-in sessions and tokens", Tools: []string{
		"colliedesk_invites_list", "colliedesk_invite_revoke", "colliedesk_sessions_list", "colliedesk_session_revoke", "colliedesk_token_revoke",
		"colliedesk_roles_list", "colliedesk_role_create", "colliedesk_role_update", "colliedesk_role_delete", "colliedesk_role_reset",
		"colliedesk_role_restore", "colliedesk_member_roles_set", "colliedesk_team_member_update",
	}},
	{Name: "workspace", Doc: "the workspace and your account: settings, name and address, reply targets, numbering, results, billing, export and your own preferences", Tools: []string{
		"colliedesk_workspace_settings_get", "colliedesk_workspace_settings_update", "colliedesk_workspace_rename", "colliedesk_workspace_slug_change",
		"colliedesk_workspace_export", "colliedesk_billing_get", "colliedesk_billing_action", "colliedesk_trial_offer_accept",
		"colliedesk_number_series_list", "colliedesk_number_series_set", "colliedesk_response_targets_get", "colliedesk_response_targets_set",
		"colliedesk_results_get", "colliedesk_results_share_link_get", "colliedesk_results_share_link_create", "colliedesk_results_share_link_revoke",
		"colliedesk_results_email_set", "colliedesk_trial_emails_set", "colliedesk_my_timezone_set", "colliedesk_my_display_name_set",
		"colliedesk_my_sla_alerts_set", "colliedesk_my_mention_email_set",
	}},
}

// Toolsets lists every toolset, the default first.
func Toolsets() []Toolset {
	out := make([]Toolset, len(toolsets))
	for i, set := range toolsets {
		out[i] = Toolset{Name: set.Name, Doc: set.Doc, Tools: slices.Clone(set.Tools)}
	}
	return out
}

// toolsetOf is the toolset of each tool. A tool named twice keeps its first; the test says which.
var toolsetOf = sync.OnceValue(func() map[string]string {
	of := map[string]string{}
	for _, set := range toolsets {
		for _, tool := range set.Tools {
			if _, named := of[tool]; !named {
				of[tool] = set.Name
			}
		}
	}
	return of
})

// toolsetNames are the names a URL may give, in the order of toolsets, then all.
func toolsetNames() []string {
	names := make([]string, 0, len(toolsets)+1)
	for _, set := range toolsets {
		names = append(names, set.Name)
	}
	return append(names, allToolsets)
}

// errUnknownToolset names the toolsets a URL may give.
type errUnknownToolset struct {
	names   []string
	tooMany int // the number of names given, when there are more than toolsets
}

// unknownShown bounds the unknown names a refusal repeats, and the length of each.
const unknownShown, unknownNameShown = 3, 40

func (err errUnknownToolset) Error() string {
	if err.tooMany > 0 {
		return fmt.Sprintf("The connector URL names %d toolsets; Colliedesk has %d. Name each at most once from: %s, or toolsets=all for every tool.",
			err.tooMany, len(toolsets)+1, strings.Join(toolsetNames(), ", "))
	}
	var quoted []string
	for _, name := range err.names[:min(len(err.names), unknownShown)] {
		if len(name) > unknownNameShown {
			name = name[:unknownNameShown] + "…"
		}
		quoted = append(quoted, fmt.Sprintf("%q", name))
	}
	return fmt.Sprintf("Colliedesk has no toolset %s. Name toolsets in the connector URL from: %s, for example %s?toolsets=kb,help_center, or toolsets=all for every tool. "+
		"%s is always loaded.", strings.Join(quoted, ", "), strings.Join(toolsetNames(), ", "), Path, DefaultToolset)
}

// selectedToolsets reads the toolsets a request names in ?toolsets= (comma-separated, and the parameter
// may repeat), in any case. The answer always holds the default, follows the order of toolsets and is
// every toolset when it names all, so two URLs that list the same tools give the same answer.
func selectedToolsets(query url.Values) ([]string, error) {
	asked := map[string]bool{DefaultToolset: true}
	var unknown []string
	seen := map[string]bool{}
	known := toolsetNames()
	// A URL names each toolset at most once, so more names than there are toolsets is refused before
	// any of them is looked at: a long query costs no work and is never echoed back.
	given := 0
	for _, value := range query["toolsets"] {
		given += strings.Count(value, ",") + 1
	}
	if given > len(known) {
		return nil, errUnknownToolset{tooMany: given}
	}
	for _, value := range query["toolsets"] {
		for _, name := range strings.Split(value, ",") {
			name = strings.ToLower(strings.TrimSpace(name))
			switch {
			case name == "":
			case slices.Contains(known, name):
				asked[name] = true
			case !seen[name]:
				seen[name] = true
				unknown = append(unknown, name)
			}
		}
	}
	if len(unknown) > 0 {
		return nil, errUnknownToolset{names: unknown}
	}
	var selected []string
	for _, set := range toolsets {
		if asked[set.Name] || asked[allToolsets] {
			selected = append(selected, set.Name)
		}
	}
	return selected, nil
}
