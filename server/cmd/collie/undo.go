package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/freshdesk"
	"github.com/jackc/pgx/v5/pgxpool"
)

const undoUsage = "usage: collie import undo --workspace <slug> [--source freshdesk:account:<id>|helpscout:mailbox:<id>|bundle:<name>] [--dry-run]"

// undoCommand removes what a Freshdesk or Help Scout import created in a workspace.
func undoCommand(ctx context.Context, pool *pgxpool.Pool, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("import undo", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	workspace := flags.String("workspace", "", "workspace slug")
	source := flags.String("source", "", "import to undo when the workspace holds several")
	dryRun := flags.Bool("dry-run", false, "show what would be removed without removing it")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *workspace == "" {
		return errors.New(undoUsage)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		return err
	}
	storage, err := attachmentStorage()
	if err != nil {
		return err
	}
	result, err := freshdesk.Undo(ctx, pool, storage, freshdesk.UndoOptions{WorkspaceSlug: *workspace, Source: *source, DryRun: *dryRun})
	if err != nil {
		return err
	}
	verb := "Removed"
	if *dryRun {
		verb = "Would remove"
	}
	kept := "none"
	if len(result.KeptConversationTickets) > 0 {
		kept = strings.Join(result.KeptConversationTickets, ", ")
	}
	keptReplies := "none"
	if len(result.KeptSavedReplies) > 0 {
		keptReplies = strings.Join(result.KeptSavedReplies, ", ")
	}
	if strings.HasPrefix(result.Source, "bundle:") {
		_, err = fmt.Fprintf(output, "%s from %s: %d conversations, %d contacts, %d tags, %d stored files.\nKept because they have messages written or time logged or changed after the import (bundle conversation ids): %s\n",
			verb, result.Source, result.Conversations, result.Contacts, result.Tags, result.Files, kept)
		return err
	}
	if strings.HasPrefix(result.Source, "helpscout:") {
		_, err = fmt.Fprintf(output, "%s from %s: %d conversations, %d contacts, %d tags, %d stored files.\nKept because they have messages written or time logged or changed after the import (Help Scout conversation ids): %s\n",
			verb, result.Source, result.Conversations, result.Contacts, result.Tags, result.Files, kept)
		return err
	}
	keptArticles := "none"
	if len(result.KeptKBArticles) > 0 {
		keptArticles = strings.Join(result.KeptKBArticles, ", ")
	}
	_, err = fmt.Fprintf(output, "%s from %s: %d conversations, %d contacts, %d tags, %d saved replies, %d stored files.\nKept because they have messages written or time logged or changed after the import (Freshdesk ticket ids): %s\nSaved replies kept because an agent edited them (Freshdesk canned response ids): %s\n"+
		"Knowledge base: %d articles, %d collections, %d images, %d files. Articles kept because they were changed in Colliedesk (Freshdesk ids): %s\n",
		verb, result.Source, result.Conversations, result.Contacts, result.Tags, result.SavedReplies, result.Files, kept, keptReplies,
		result.KBArticles, result.KBCollections, result.KBImages, result.KBFiles, keptArticles)
	if err == nil && len(result.KeptGroups) > 0 {
		_, err = fmt.Fprintf(output, "Groups kept because conversations, rules or saved views use them, the team changed them or added people: %s\n", strings.Join(result.KeptGroups, ", "))
	}
	if err == nil && result.KeptKBImages > 0 {
		_, err = fmt.Fprintf(output, "Images kept because a person kept them in the media library: %d\n", result.KeptKBImages)
	}
	if err == nil && result.KeptKBFiles > 0 {
		_, err = fmt.Fprintf(output, "Files kept because a person kept them in the media library or replaced them: %d\n", result.KeptKBFiles)
	}
	return err
}
