package freshdesk

import (
	"context"
	"errors"
	"fmt"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/results"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type UndoOptions struct {
	WorkspaceSlug string
	// Source is the ledger source, for example freshdesk:account:777 or helpscout:mailbox:501;
	// empty selects the only import in the workspace.
	Source string
	DryRun bool
}

type UndoResult struct {
	Source        string `json:"source"`
	Conversations int    `json:"conversations"`
	Contacts      int    `json:"contacts"`
	Tags          int    `json:"tags"`
	SavedReplies  int    `json:"saved_replies"`
	// KeptFields are the conversation fields the import made that stay: they hold a value, a saved view
	// filters by them, or the team changed them.
	KeptFields []string `json:"kept_fields"`
	// KeptGroups are the groups the import made that stay: they hold a conversation, a rule or saved view
	// uses them, the team changed them or added people to them.
	KeptGroups []string `json:"kept_groups"`
	// KeptGroupsTotal counts them in an in-app undo's report, which names only the first of them.
	KeptGroupsTotal int `json:"kept_groups_total"`
	// KeptSavedReplies are the Freshdesk ids of imported saved replies an agent edited since; they stay.
	KeptSavedReplies        []string `json:"kept_saved_replies"`
	Files                   int      `json:"files"`
	KeptConversationTickets []string `json:"kept_conversation_tickets"`
	// KBArticles, KBCollections and KBImages count the knowledge base rows removed. KeptKBArticles are
	// the Freshdesk ids of imported articles changed in Colliedesk since (an edit, a restore, a delete);
	// they stay, with the collections that hold them.
	KBArticles    int `json:"kb_articles"`
	KBCollections int `json:"kb_collections"`
	KBImages      int `json:"kb_images"`
	// KBFiles counts the files of the media library the import brought for articles' lists and removed.
	KBFiles        int      `json:"kb_files"`
	KeptKBArticles []string `json:"kept_kb_articles"`
	// KBTranslations counts the imported translations removed from articles that stay; KBCollectionNames
	// the collection names in other languages; KBLanguages the help center languages the import added
	// that hold nothing any more. KeptKBTranslations ("<article>:<language>") were changed in Colliedesk
	// and stay, with their article.
	KBTranslations     int      `json:"kb_translations"`
	KBCollectionNames  int      `json:"kb_collection_names"`
	KBLanguages        int      `json:"kb_languages"`
	KeptKBTranslations []string `json:"kept_kb_translations"`
	// KBPrimaryLanguage is the primary language undo gave the help center back (the one it had before
	// the import made the source's its own); KeptKBPrimaryLanguage the one it left because a person
	// changed it since, or the old one is now another language of the help center.
	KBPrimaryLanguage     string `json:"kb_primary_language,omitempty"`
	KeptKBPrimaryLanguage string `json:"kept_kb_primary_language,omitempty"`
	// KeptKBImages counts imported images no article shows any more that stay because a person kept
	// them in the media library.
	KeptKBImages int `json:"kept_kb_images"`
	// KeptKBFiles counts imported files no article lists any more that stay because a person kept them
	// in the media library or replaced their bytes.
	KeptKBFiles int `json:"kept_kb_files"`
	// KBHelpCenters counts the help centers the import made from Freshdesk portals and moved to the
	// trash; KeptKBHelpCenters names those it left because the team gave them a custom domain or
	// pointed a help chat or web form at them.
	KBHelpCenters     int      `json:"kb_help_centers"`
	KeptKBHelpCenters []string `json:"kept_kb_help_centers"`
	// KBCollectionsBackOnPrimary counts the collections a run took off the primary help center (Freshdesk
	// showed their category only on another portal) that undo put back there; KeptKBCollectionsOffPrimary
	// names those it left off because a person chose where they are shown since.
	KBCollectionsBackOnPrimary  int      `json:"kb_collections_back_on_primary"`
	KeptKBCollectionsOffPrimary []string `json:"kept_kb_collections_off_primary"`
	// SuggestedProcedures counts the procedures suggested from the import's history that nobody had
	// edited or turned on, moved to the trash; KeptSuggestedProcedures names the others, which stay.
	SuggestedProcedures     int                   `json:"suggested_procedures"`
	KeptSuggestedProcedures []store.KeptProcedure `json:"kept_suggested_procedures"`
}

// targetExists tells whether the Colliedesk row a ledger row points at still exists.
const targetExists = `CASE i.entity
	WHEN 'ticket' THEN EXISTS(SELECT 1 FROM conversations x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'description' THEN EXISTS(SELECT 1 FROM messages x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'conversation' THEN EXISTS(SELECT 1 FROM messages x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'thread' THEN EXISTS(SELECT 1 FROM messages x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'attachment' THEN EXISTS(SELECT 1 FROM attachments x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'inline_image' THEN EXISTS(SELECT 1 FROM attachments x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'time_entry' THEN EXISTS(SELECT 1 FROM time_entries x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'contact' THEN EXISTS(SELECT 1 FROM contacts x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'identity' THEN EXISTS(SELECT 1 FROM contact_identities x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'ticket_field' THEN EXISTS(SELECT 1 FROM conversation_fields x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'ticket_group' THEN EXISTS(SELECT 1 FROM agent_groups x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'tag' THEN EXISTS(SELECT 1 FROM tags x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'saved_reply' THEN EXISTS(SELECT 1 FROM saved_replies x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'kb_category' THEN EXISTS(SELECT 1 FROM kb_collections x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'kb_folder' THEN EXISTS(SELECT 1 FROM kb_collections x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'kb_article' THEN EXISTS(SELECT 1 FROM kb_articles x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'kb_translation' THEN EXISTS(SELECT 1 FROM kb_article_translations x WHERE x.workspace_id=i.workspace_id AND x.article_id=i.target_id
		AND x.locale=split_part(i.source_id,':',2))
	WHEN 'kb_collection_name' THEN EXISTS(SELECT 1 FROM kb_collection_translations x WHERE x.workspace_id=i.workspace_id AND x.collection_id=i.target_id
		AND x.locale=split_part(i.source_id,':',2))
	WHEN 'kb_primary_language' THEN EXISTS(SELECT 1 FROM help_centers x WHERE x.workspace_id=i.workspace_id AND x.primary_help_center AND x.locale=i.source_id)
	WHEN 'kb_language' THEN EXISTS(SELECT 1 FROM help_center_languages x WHERE x.workspace_id=i.workspace_id AND x.help_center_id=primary_help_center_id(i.workspace_id) AND x.locale=i.source_id)
	WHEN 'kb_image' THEN EXISTS(SELECT 1 FROM kb_media x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'kb_file' THEN EXISTS(SELECT 1 FROM kb_media x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'kb_help_center' THEN EXISTS(SELECT 1 FROM help_centers x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id
		AND x.deleted_at IS NULL AND NOT x.primary_help_center)
	WHEN 'chat' THEN EXISTS(SELECT 1 FROM channel_threads x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	WHEN 'chat_item' THEN EXISTS(SELECT 1 FROM channel_thread_items x WHERE x.workspace_id=i.workspace_id AND x.id=i.target_id)
	ELSE false END`

// Undo removes what one import (Freshdesk, Help Scout or a bundle: all write the same ledger entities, a
// Help Scout thread being "thread") created in a workspace: its conversations
// (with their messages, attachments and time entries), and the contacts and
// tags it created that nothing else uses. A conversation that gained a
// message after the import, time logged in Colliedesk, or a change to imported
// time is kept with its ledger rows, so work done in Colliedesk is never lost
// and a later import does not duplicate it.
// Markdown is the undo as a person reads it: what was removed, and what stayed because the team
// changed it since the import.
func (u UndoResult) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Freshdesk import undone\n\n- Source: %s\n- Conversations removed: %d\n- Contacts removed: %d\n- Tags removed: %d\n- Saved replies removed: %d\n- Stored files removed: %d\n",
		u.Source, u.Conversations, u.Contacts, u.Tags, u.SavedReplies, u.Files)
	fmt.Fprintf(&b, "- Knowledge base removed: %d articles, %d collections, %d images, %d files, %d translations of kept articles, %d collection names, %d languages\n",
		u.KBArticles, u.KBCollections, u.KBImages, u.KBFiles, u.KBTranslations, u.KBCollectionNames, u.KBLanguages)
	kept := []struct {
		what string
		ids  []string
	}{
		{"Conversations kept because they have messages written or time logged or changed after the import (Freshdesk ticket ids)", u.KeptConversationTickets},
		{"Conversation fields kept because they hold values, a saved view uses them or the team changed them", u.KeptFields},
		{"Groups kept because conversations, rules or saved views use them, the team changed them or added people", u.KeptGroups},
		{"Saved replies kept because an agent edited them (Freshdesk canned response ids)", u.KeptSavedReplies},
		{"Articles kept because they or one of their translations were changed in Colliedesk (Freshdesk article ids)", u.KeptKBArticles},
		{"Translations kept because they were changed in Colliedesk (Freshdesk article id:language)", u.KeptKBTranslations},
	}
	for _, item := range kept {
		if len(item.ids) > 0 {
			fmt.Fprintf(&b, "- %s: %s\n", item.what, strings.Join(item.ids, ", "))
		}
	}
	if len(u.KeptConversationTickets) > 0 {
		b.WriteString("- A group or a conversation field set or cleared in Colliedesk keeps its conversation too\n")
	}
	if u.SuggestedProcedures > 0 {
		fmt.Fprintf(&b, "- Suggested procedures moved to the trash: %d (written from the imported history, never edited or turned on)\n", u.SuggestedProcedures)
	}
	if len(u.KeptSuggestedProcedures) > 0 {
		names := []string{}
		for _, p := range u.KeptSuggestedProcedures {
			if p.Live {
				p.Name += " (live)"
			}
			names = append(names, p.Name)
		}
		fmt.Fprintf(&b, "- Suggested procedures kept because a person edited them or turned them on: %s; check them in Settings, Procedures\n", strings.Join(names, ", "))
	}
	if u.KBHelpCenters > 0 {
		fmt.Fprintf(&b, "- Help centers removed: %d (made from Freshdesk portals; they are in the trash)\n", u.KBHelpCenters)
	}
	if len(u.KeptKBHelpCenters) > 0 {
		fmt.Fprintf(&b, "- Help centers kept because they have a custom domain or a channel serves them: %s; delete them in Settings, Help centers\n", strings.Join(u.KeptKBHelpCenters, ", "))
	}
	if u.KBCollectionsBackOnPrimary > 0 {
		fmt.Fprintf(&b, "- Collections back on the primary help center: %d (the import had taken them off, as Freshdesk showed them only on another portal)\n", u.KBCollectionsBackOnPrimary)
	}
	if len(u.KeptKBCollectionsOffPrimary) > 0 {
		fmt.Fprintf(&b, "- Collections kept off the primary help center because a person chose where they are shown: %s; change their \"Shown on\" setting to show them there\n", strings.Join(u.KeptKBCollectionsOffPrimary, ", "))
	}
	if u.KBPrimaryLanguage != "" {
		fmt.Fprintf(&b, "- Help center primary language given back: %s\n", u.KBPrimaryLanguage)
	}
	if u.KeptKBPrimaryLanguage != "" {
		fmt.Fprintf(&b, "- Primary language kept as %s: it changed since the import, or the earlier one is now another language of the help center; change it in Settings, Help center\n", u.KeptKBPrimaryLanguage)
	}
	if u.KeptKBImages > 0 {
		fmt.Fprintf(&b, "- Images kept because a person kept them in the media library: %d\n", u.KeptKBImages)
	}
	if u.KeptKBFiles > 0 {
		fmt.Fprintf(&b, "- Files kept because a person kept them in the media library or replaced them: %d\n", u.KeptKBFiles)
	}
	return b.String()
}

func Undo(ctx context.Context, pool *pgxpool.Pool, storage attachments.Storage, options UndoOptions) (UndoResult, error) {
	db := database.New(pool)
	workspaceID, err := db.WorkspaceIDBySlug(ctx, options.WorkspaceSlug)
	if err != nil {
		return UndoResult{}, err
	}
	release, err := acquireRunLock(ctx, db, workspaceID)
	if err != nil {
		return UndoResult{}, err
	}
	defer release()
	// Undo usually follows an import within minutes, before autovacuum has analyzed the rows it
	// wrote; with stale statistics the keep query below took 37 s for a 300-ticket import.
	if err := db.RefreshStatistics(ctx, "import_items", "conversations", "messages", "attachments", "contacts", "tags", "conversation_tags", "time_entries", "saved_replies",
		"kb_articles", "kb_article_versions", "kb_collections", "kb_media", "kb_article_media", "kb_article_translations",
		"kb_article_translation_versions", "kb_collection_translations", "help_center_languages", "agent_groups", "agent_group_members", "agent_group_waiting"); err != nil {
		return UndoResult{}, err
	}
	tx, err := db.BeginWorkspace(ctx, workspaceID)
	if err != nil {
		return UndoResult{}, fmt.Errorf("begin undo: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	source, err := undoSource(ctx, tx, workspaceID, options.Source)
	if err != nil {
		return UndoResult{}, err
	}
	result, orphans, err := undoRows(ctx, tx, workspaceID, source)
	if err != nil {
		return UndoResult{}, err
	}
	result.Files = len(orphans)
	if options.DryRun {
		return result, nil
	}
	if err := results.MarkImportUndone(ctx, tx, workspaceID, source); err != nil {
		return UndoResult{}, err
	}
	if err := store.ForgetKBImportDrafts(ctx, tx, workspaceID, source); err != nil {
		return UndoResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return UndoResult{}, fmt.Errorf("commit undo: %w", err)
	}
	for _, key := range orphans {
		if err := store.DiscardObject(ctx, db, storage, workspaceID, key); err != nil {
			return result, fmt.Errorf("undo committed, but a stored file could not be removed: %w", err)
		}
	}
	return result, nil
}

func undoSource(ctx context.Context, tx pgx.Tx, workspaceID, requested string) (string, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT source FROM import_items WHERE workspace_id=$1 AND (source LIKE 'freshdesk:%' OR source LIKE 'helpscout:%' OR source LIKE 'bundle:%') ORDER BY 1`, workspaceID)
	if err != nil {
		return "", fmt.Errorf("list imports: %w", err)
	}
	sources, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", fmt.Errorf("list imports: %w", err)
	}
	switch {
	case requested != "":
		for _, source := range sources {
			if source == requested {
				return source, nil
			}
		}
		return "", fmt.Errorf("%w from %s", ErrNoImport, requested)
	case len(sources) == 0:
		return "", ErrNoImport
	case len(sources) > 1:
		return "", fmt.Errorf("the workspace holds several imports (%s); choose one with --source", strings.Join(sources, ", "))
	}
	return sources[0], nil
}

func undoRows(ctx context.Context, tx pgx.Tx, workspaceID, source string) (UndoResult, []string, error) {
	result := UndoResult{Source: source, KeptConversationTickets: []string{}, KeptSavedReplies: []string{}, KeptKBArticles: []string{}, KeptKBTranslations: []string{},
		KeptKBHelpCenters: []string{}, KeptKBCollectionsOffPrimary: []string{}, KeptFields: []string{}, KeptGroups: []string{}}
	// Groups are locked before any conversation, the order a move takes them in.
	if err := lockImportedGroups(ctx, tx, workspaceID, source); err != nil {
		return result, nil, err
	}
	rows, err := tx.Query(ctx, `SELECT i.source_id FROM import_items i JOIN conversations c ON c.workspace_id=i.workspace_id AND c.id=i.target_id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket' AND (EXISTS (
			SELECT 1 FROM messages m WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id AND NOT EXISTS (
				SELECT 1 FROM import_items j WHERE j.workspace_id=$1 AND j.source=$2 AND j.entity IN ('description','conversation','thread') AND j.target_id=m.id))
			-- Time logged in Colliedesk, or imported time changed there, is the team's work too.
			OR EXISTS (SELECT 1 FROM time_entries t WHERE t.workspace_id=c.workspace_id AND t.conversation_id=c.id AND t.deleted_at IS NULL
				AND (t.updated_at IS NOT NULL OR NOT EXISTS (
					SELECT 1 FROM import_items k WHERE k.workspace_id=$1 AND k.source=$2 AND k.entity='time_entry' AND k.target_id=t.id)))
			-- So is a group a person or an agent set or cleared.
			OR c.group_source IN ('person','token')
			-- So is a conversation field a person or an agent set or cleared.
			OR EXISTS (SELECT 1 FROM conversation_field_values v WHERE v.workspace_id=c.workspace_id AND v.conversation_id=c.id AND v.source<>'import'))
		ORDER BY length(i.source_id),i.source_id`, workspaceID, source)
	if err != nil {
		return result, nil, fmt.Errorf("find conversations to keep: %w", err)
	}
	if result.KeptConversationTickets, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return result, nil, fmt.Errorf("find conversations to keep: %w", err)
	}
	rows, err = tx.Query(ctx, `SELECT i.source_id FROM import_items i JOIN saved_replies s ON s.workspace_id=i.workspace_id AND s.id=i.target_id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='saved_reply' AND s.updated_at > s.created_at
		ORDER BY length(i.source_id),i.source_id`, workspaceID, source)
	if err != nil {
		return result, nil, fmt.Errorf("find saved replies to keep: %w", err)
	}
	if result.KeptSavedReplies, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return result, nil, fmt.Errorf("find saved replies to keep: %w", err)
	}
	steps := []struct {
		count *int
		sql   string
		args  []any
	}{
		{&result.Conversations, `DELETE FROM conversations c USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket'
			AND c.workspace_id=i.workspace_id AND c.id=i.target_id AND i.source_id <> ALL($3)`, []any{workspaceID, source, result.KeptConversationTickets}},
		// A bundle's chat items go with their messages, and the chats it created with their last item.
		{new(int), `DELETE FROM channel_thread_items x USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='chat_item'
			AND x.workspace_id=i.workspace_id AND x.id=i.target_id AND x.message_id IS NULL`, []any{workspaceID, source}},
		// The senders only its items named go with them.
		{new(int), `DELETE FROM channel_senders s WHERE s.workspace_id=$1
			AND s.channel_id IN (SELECT split_part(i.source_id,':',1)::uuid FROM import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='chat')
			AND NOT EXISTS (SELECT 1 FROM channel_thread_items n WHERE n.workspace_id=s.workspace_id AND n.channel_id=s.channel_id AND n.sender_kind=s.sender_kind AND n.sender_value=s.sender_value)`,
			[]any{workspaceID, source}},
		{new(int), `DELETE FROM channel_threads x USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='chat'
			AND (i.meta->>'created')::boolean AND x.workspace_id=i.workspace_id AND x.id=i.target_id
			AND NOT EXISTS (SELECT 1 FROM channel_thread_items n WHERE n.workspace_id=x.workspace_id AND n.thread_id=x.id)`, []any{workspaceID, source}},
		// A bundle's identities it added to a contact that stays (one known before, or kept) go too, unless
		// a conversation that stays came through them.
		{new(int), `DELETE FROM contact_identities x USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='identity'
			AND (i.meta->>'created')::boolean AND x.workspace_id=i.workspace_id AND x.id=i.target_id
			AND NOT EXISTS (SELECT 1 FROM conversations v WHERE v.workspace_id=x.workspace_id AND v.contact_id=x.contact_id AND v.channel_id=x.channel_id)`, []any{workspaceID, source}},
		{&result.Contacts, `DELETE FROM contacts c USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='contact'
			AND (i.meta->>'created')::boolean AND c.workspace_id=i.workspace_id AND c.id=i.target_id AND c.merged_into_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM conversations v WHERE v.workspace_id=c.workspace_id AND v.contact_id=c.id)`, []any{workspaceID, source}},
		{&result.SavedReplies, `DELETE FROM saved_replies s USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='saved_reply'
			AND s.workspace_id=i.workspace_id AND s.id=i.target_id AND i.source_id <> ALL($3)`, []any{workspaceID, source, result.KeptSavedReplies}},
		{&result.Tags, `DELETE FROM tags t USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='tag'
			AND (i.meta->>'created')::boolean AND t.workspace_id=i.workspace_id AND t.id=i.target_id
			AND NOT EXISTS (SELECT 1 FROM conversation_tags ct WHERE ct.workspace_id=t.workspace_id AND ct.tag_id=t.id)`, []any{workspaceID, source}},
	}
	// Before the conversations go, and with them the record of what each suggestion was written from.
	if result.SuggestedProcedures, result.KeptSuggestedProcedures, err = store.UndoImportSuggestions(ctx, tx, workspaceID, source); err != nil {
		return result, nil, err
	}
	var orphanCandidates []string
	// The files of the import's tickets and the thumbnails the web app made of them.
	keys, err := tx.Query(ctx, `SELECT DISTINCT k.key FROM attachments a JOIN messages m ON m.workspace_id=a.workspace_id AND m.id=a.message_id
		JOIN import_items i ON i.workspace_id=m.workspace_id AND i.target_id=m.conversation_id AND i.entity='ticket'
		CROSS JOIN LATERAL (VALUES (a.storage_key), (NULLIF(a.thumb_storage_key,''))) AS k(key)
		WHERE a.workspace_id=$1 AND i.source=$2 AND k.key IS NOT NULL`, workspaceID, source)
	if err != nil {
		return result, nil, fmt.Errorf("list stored files: %w", err)
	}
	if orphanCandidates, err = pgx.CollectRows(keys, pgx.RowTo[string]); err != nil {
		return result, nil, fmt.Errorf("list stored files: %w", err)
	}
	// The files of reply drafts on those conversations go with them too.
	draftKeys, err := tx.Query(ctx, `SELECT DISTINCT f.storage_key FROM ai_draft_files f JOIN ai_drafts d ON d.workspace_id=f.workspace_id AND d.id=f.draft_id
		JOIN import_items i ON i.workspace_id=d.workspace_id AND i.target_id=d.conversation_id AND i.entity='ticket'
		WHERE f.workspace_id=$1 AND i.source=$2`, workspaceID, source)
	if err != nil {
		return result, nil, fmt.Errorf("list stored draft files: %w", err)
	}
	draftFiles, err := pgx.CollectRows(draftKeys, pgx.RowTo[string])
	if err != nil {
		return result, nil, fmt.Errorf("list stored draft files: %w", err)
	}
	orphanCandidates = append(orphanCandidates, draftFiles...)
	for _, step := range steps {
		tag, err := tx.Exec(ctx, step.sql, step.args...)
		if err != nil {
			return result, nil, fmt.Errorf("undo import: %w", err)
		}
		*step.count = int(tag.RowsAffected())
	}
	if result.KeptFields, err = undoTicketFields(ctx, tx, workspaceID, source); err != nil {
		return result, nil, err
	}
	if result.KeptGroups, err = undoTicketGroups(ctx, tx, workspaceID, source); err != nil {
		return result, nil, err
	}
	kbKeys, err := undoKnowledgeBase(ctx, tx, workspaceID, source, &result)
	if err != nil {
		return result, nil, err
	}
	orphanCandidates = append(orphanCandidates, kbKeys...)
	if _, err := tx.Exec(ctx, `DELETE FROM import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND NOT (`+targetExists+`)`, workspaceID, source); err != nil {
		return result, nil, fmt.Errorf("clean import ledger: %w", err)
	}
	var orphans []string
	for _, key := range orphanCandidates {
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM attachments WHERE storage_key=$1 OR thumb_storage_key=$1)
			OR EXISTS(SELECT 1 FROM ai_draft_files WHERE storage_key=$1)
			OR EXISTS(SELECT 1 FROM kb_media WHERE storage_key=$1 OR thumb_storage_key=$1 OR poster_storage_key=$1)`, key).Scan(&used); err != nil {
			return result, nil, fmt.Errorf("check stored file: %w", err)
		}
		if !used {
			orphans = append(orphans, key)
		}
	}
	return result, orphans, nil
}

// undoKnowledgeBase removes the imported articles nobody changed in Colliedesk since (the import wrote
// them last, store.KBImportedLastSQL; updated_at cannot tell, an article carries Freshdesk's timestamps), then the
// imported collections left with no article and no collection, then the images the import added that
// no article links and nobody kept in the library. It returns the storage keys of the images removed
// and of their thumbnails.
func undoKnowledgeBase(ctx context.Context, tx pgx.Tx, workspaceID, source string, result *UndoResult) ([]string, error) {
	// A translation is the import's while the import wrote it last (store.KBTranslationImportedLastSQL).
	translationChanged := `NOT ` + store.KBTranslationImportedLastSQL("t")
	rows, err := tx.Query(ctx, `SELECT i.source_id FROM import_items i JOIN kb_articles a ON a.workspace_id=i.workspace_id AND a.id=i.target_id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_article'
			AND (NOT `+store.KBImportedLastSQL("a")+`
				OR EXISTS (SELECT 1 FROM kb_article_translations t WHERE t.workspace_id=a.workspace_id AND t.article_id=a.id AND `+translationChanged+`))
		ORDER BY length(i.source_id),i.source_id`, workspaceID, source)
	if err != nil {
		return nil, fmt.Errorf("find knowledge base articles to keep: %w", err)
	}
	if result.KeptKBArticles, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return nil, fmt.Errorf("find knowledge base articles to keep: %w", err)
	}
	tag, err := tx.Exec(ctx, `DELETE FROM kb_articles a USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_article'
		AND a.workspace_id=i.workspace_id AND a.id=i.target_id AND i.source_id <> ALL($3)`, workspaceID, source, result.KeptKBArticles)
	if err != nil {
		return nil, fmt.Errorf("undo knowledge base articles: %w", err)
	}
	result.KBArticles = int(tag.RowsAffected())
	// The articles that stay keep the translations a person changed, and lose those only the import wrote.
	rows, err = tx.Query(ctx, `SELECT i.source_id FROM import_items i JOIN kb_article_translations t ON t.workspace_id=i.workspace_id AND t.article_id=i.target_id
			AND t.locale=split_part(i.source_id,':',2)
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_translation' AND `+translationChanged+`
		ORDER BY length(i.source_id),i.source_id`, workspaceID, source)
	if err != nil {
		return nil, fmt.Errorf("find knowledge base translations to keep: %w", err)
	}
	if result.KeptKBTranslations, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return nil, fmt.Errorf("find knowledge base translations to keep: %w", err)
	}
	tag, err = tx.Exec(ctx, `DELETE FROM kb_article_translations t USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_translation'
		AND t.workspace_id=i.workspace_id AND t.article_id=i.target_id AND t.locale=split_part(i.source_id,':',2) AND NOT (`+translationChanged+`)`, workspaceID, source)
	if err != nil {
		return nil, fmt.Errorf("undo knowledge base translations: %w", err)
	}
	result.KBTranslations = int(tag.RowsAffected())
	// Names a person set again (source_meta cleared) stay.
	tag, err = tx.Exec(ctx, `DELETE FROM kb_collection_translations t USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_collection_name'
		AND t.workspace_id=i.workspace_id AND t.collection_id=i.target_id AND t.locale=split_part(i.source_id,':',2) AND t.source_meta IS NOT NULL`, workspaceID, source)
	if err != nil {
		return nil, fmt.Errorf("undo knowledge base collection names: %w", err)
	}
	result.KBCollectionNames = int(tag.RowsAffected())
	// Deepest first: a collection goes once the collections in it went.
	for range domain.MaxKBDepth {
		tag, err := tx.Exec(ctx, `DELETE FROM kb_collections c USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity IN ('kb_category','kb_folder')
			AND c.workspace_id=i.workspace_id AND c.id=i.target_id
			AND NOT EXISTS (SELECT 1 FROM kb_articles a WHERE a.workspace_id=c.workspace_id AND a.collection_id=c.id)
			AND NOT EXISTS (SELECT 1 FROM kb_collections k WHERE k.workspace_id=c.workspace_id AND k.parent_id=c.id)`, workspaceID, source)
		if err != nil {
			return nil, fmt.Errorf("undo knowledge base collections: %w", err)
		}
		result.KBCollections += int(tag.RowsAffected())
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM kb_media k JOIN import_items i ON i.workspace_id=k.workspace_id AND i.target_id=k.id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_image' AND (i.meta->>'created')::boolean AND k.kept
		AND NOT EXISTS (SELECT 1 FROM kb_article_media l WHERE l.workspace_id=k.workspace_id AND l.media_id=k.id)`, workspaceID, source).Scan(&result.KeptKBImages); err != nil {
		return nil, fmt.Errorf("count kept knowledge base images: %w", err)
	}
	rows, err = tx.Query(ctx, `DELETE FROM kb_media k USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_image'
		AND (i.meta->>'created')::boolean AND k.workspace_id=i.workspace_id AND k.id=i.target_id AND NOT k.kept
		AND NOT EXISTS (SELECT 1 FROM kb_article_media l WHERE l.workspace_id=k.workspace_id AND l.media_id=k.id)
		RETURNING k.storage_key, COALESCE(k.thumb_storage_key,'')`, workspaceID, source)
	if err != nil {
		return nil, fmt.Errorf("undo knowledge base images: %w", err)
	}
	var keys []string
	var key, thumb string
	if _, err := pgx.ForEachRow(rows, []any{&key, &thumb}, func() error {
		result.KBImages++
		keys = append(keys, key)
		if thumb != "" {
			keys = append(keys, thumb)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("undo knowledge base images: %w", err)
	}
	fileKeys, err := undoKBFiles(ctx, tx, workspaceID, source, result)
	if err != nil {
		return nil, err
	}
	keys = append(keys, fileKeys...)
	if err := undoKBHelpCenters(ctx, tx, workspaceID, source, result); err != nil {
		return nil, err
	}
	if err := undoKBOffPrimary(ctx, tx, workspaceID, source, result); err != nil {
		return nil, err
	}
	// The languages the import added go once nothing is written in them.
	tag, err = tx.Exec(ctx, `DELETE FROM help_center_languages l USING import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_language'
		AND (i.meta->>'created')::boolean AND l.workspace_id=i.workspace_id AND l.locale=i.source_id
		AND l.help_center_id=primary_help_center_id($1)
		AND NOT EXISTS (SELECT 1 FROM kb_article_translations t WHERE t.workspace_id=l.workspace_id AND t.locale=l.locale)
		AND NOT EXISTS (SELECT 1 FROM kb_collection_translations t WHERE t.workspace_id=l.workspace_id AND t.locale=l.locale)`, workspaceID, source)
	if err != nil {
		return nil, fmt.Errorf("undo help center languages: %w", err)
	}
	result.KBLanguages = int(tag.RowsAffected())
	// The primary language the import set goes back to the one before, while it is still the import's
	// and the earlier one is not now another language of the help center (a primary language never is).
	// After the languages the import added are gone: the earlier one is often one the source supports too.
	var set, previous, current string
	err = tx.QueryRow(ctx, `SELECT i.source_id, i.meta->>'previous', COALESCE((SELECT locale FROM help_centers WHERE workspace_id=$1 AND primary_help_center), 'en')
		FROM import_items i WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_primary_language' AND COALESCE(i.meta->>'previous','') <> ''
		ORDER BY i.updated_at DESC LIMIT 1`, workspaceID, source).Scan(&set, &previous, &current)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return nil, fmt.Errorf("read the primary language the import set: %w", err)
	default:
		var listed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM help_center_languages WHERE workspace_id=$1 AND help_center_id=primary_help_center_id($1) AND lower(locale)=lower($2))`, workspaceID, previous).Scan(&listed); err != nil {
			return nil, fmt.Errorf("read the help center languages: %w", err)
		}
		if current == set && !listed {
			if _, err := tx.Exec(ctx, `UPDATE help_centers SET locale=$2, content_version=content_version+1, updated_at=clock_timestamp() WHERE workspace_id=$1 AND primary_help_center`,
				workspaceID, previous); err != nil {
				return nil, fmt.Errorf("give back the primary language: %w", err)
			}
			result.KBPrimaryLanguage = previous
		} else {
			result.KeptKBPrimaryLanguage = current
		}
	}
	if result.KBArticles+result.KBCollections+result.KBImages+result.KBFiles+result.KBTranslations+result.KBCollectionNames+result.KBLanguages > 0 {
		// A help center page cached under the old content version is stale now.
		if _, err := tx.Exec(ctx, `UPDATE help_centers SET content_version=content_version+1, updated_at=clock_timestamp() WHERE workspace_id=$1 AND primary_help_center`, workspaceID); err != nil {
			return nil, fmt.Errorf("bump knowledge base version: %w", err)
		}
	}
	return keys, nil
}

// undoTicketFields removes the conversation fields the import made that hold no value, that no view
// filters by and that nobody changed, and names those that stay.
func undoTicketFields(ctx context.Context, tx pgx.Tx, workspaceID, source string) ([]string, error) {
	kept := []string{}
	if err := store.LockConversationFields(ctx, tx, workspaceID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT f.id::text,f.name,f.updated_at>f.created_at FROM import_items i
		JOIN conversation_fields f ON f.workspace_id=i.workspace_id AND f.id=i.target_id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='ticket_field' AND (i.meta->>'created')::boolean
		ORDER BY f.name FOR UPDATE OF f`, workspaceID, source)
	if err != nil {
		return nil, fmt.Errorf("find imported fields: %w", err)
	}
	type made struct {
		id, name string
		changed  bool
	}
	fields, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (made, error) {
		var field made
		return field, row.Scan(&field.id, &field.name, &field.changed)
	})
	if err != nil {
		return nil, fmt.Errorf("find imported fields: %w", err)
	}
	for _, field := range fields {
		used := field.changed
		if !used {
			if used, err = store.ConversationFieldUsed(ctx, tx, workspaceID, field.id); err != nil {
				return nil, err
			}
		}
		if used {
			kept = append(kept, field.name)
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM conversation_fields WHERE workspace_id=$1 AND id=$2`, workspaceID, field.id); err != nil {
			return nil, fmt.Errorf("remove imported field: %w", err)
		}
	}
	return kept, nil
}

// lockImportedGroups keeps people from moving conversations into the groups of the import while it is
// undone.
func lockImportedGroups(ctx context.Context, tx pgx.Tx, workspaceID, source string) error {
	if err := store.LockGroups(ctx, tx, workspaceID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM agent_groups g WHERE g.workspace_id=$1 AND EXISTS(SELECT 1 FROM import_items i
			WHERE i.workspace_id=g.workspace_id AND i.source=$2 AND i.entity=$3 AND i.target_id=g.id)
		ORDER BY g.id FOR UPDATE`, workspaceID, source, entityTicketGroup); err != nil {
		return fmt.Errorf("lock imported groups: %w", err)
	}
	return nil
}

// undoTicketGroups removes the groups the import made that nothing uses and nobody changed, and the
// people it added to the groups the team had. It names the groups that stay.
func undoTicketGroups(ctx context.Context, tx pgx.Tx, workspaceID, source string) ([]string, error) {
	kept := []string{}
	rows, err := tx.Query(ctx, `SELECT g.id::text,g.name,g.updated_at>g.created_at,(i.meta->>'created') IS NOT DISTINCT FROM 'true',
			EXISTS(SELECT 1 FROM agent_group_members m WHERE m.workspace_id=g.workspace_id AND m.group_id=g.id AND m.removed_at IS NULL AND m.source<>'import')
		FROM import_items i JOIN agent_groups g ON g.workspace_id=i.workspace_id AND g.id=i.target_id
		WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity=$3 ORDER BY g.name FOR UPDATE OF g`, workspaceID, source, entityTicketGroup)
	if err != nil {
		return nil, fmt.Errorf("find imported groups: %w", err)
	}
	type imported struct {
		id, name                 string
		changed, created, joined bool
	}
	groups, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (imported, error) {
		var group imported
		return group, row.Scan(&group.id, &group.name, &group.changed, &group.created, &group.joined)
	})
	if err != nil {
		return nil, fmt.Errorf("find imported groups: %w", err)
	}
	for _, group := range groups {
		if !group.created {
			// The team's own group loses only the people the import added.
			if _, err := tx.Exec(ctx, `DELETE FROM agent_group_members m WHERE m.workspace_id=$1 AND m.group_id=$2 AND m.source='import' AND m.removed_at IS NULL
				AND EXISTS(SELECT 1 FROM agent_group_waiting w WHERE w.workspace_id=m.workspace_id AND w.group_id=m.group_id AND w.agent_id=m.agent_id AND w.source=$3)`,
				workspaceID, group.id, source); err != nil {
				return nil, fmt.Errorf("remove imported group members: %w", err)
			}
			continue
		}
		used := group.changed || group.joined
		if !used {
			if used, err = store.GroupUsed(ctx, tx, workspaceID, group.id); err != nil {
				return nil, err
			}
		}
		if used {
			kept = append(kept, group.name)
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agent_groups WHERE workspace_id=$1 AND id=$2`, workspaceID, group.id); err != nil {
			return nil, fmt.Errorf("remove imported group: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM agent_group_waiting WHERE workspace_id=$1 AND source=$2`, workspaceID, source); err != nil {
		return nil, fmt.Errorf("remove waiting group members: %w", err)
	}
	return kept, nil
}
