package freshdesk

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

// Freshdesk folder visibility codes that Colliedesk has a visibility for. Every other code (4 selected
// companies, 6 and 7 contact or company segments) limits a folder to some customers, which Colliedesk
// cannot yet (#926), so it is kept for agents only.
const (
	visibilityAllUsers = 1
	visibilityLoggedIn = 2
	visibilityAgents   = 3
	visibilityBots     = 5
)

// folderVisibility maps a Freshdesk folder visibility code; limited is true for a code that keeps the
// folder to some customers.
func folderVisibility(code int) (visibility string, limited bool) {
	switch code {
	case visibilityAllUsers:
		return domain.KBVisibleEveryone, false
	case visibilityLoggedIn:
		return domain.KBVisibleSignedIn, false
	case visibilityAgents:
		return domain.KBVisibleAgents, false
	case visibilityBots:
		return domain.KBVisibleHelpChat, false
	}
	return domain.KBVisibleAgents, true
}

// collectionVisibility is the visibility of folder's collection: the folder's own, and for a folder
// flattened beside its parents (collectionPlacement) the most restrictive of it and the folders it no
// longer sits in. The collections above it carry the rest.
func (kb *knowledgeBase) collectionVisibility(folder *kbFolder) string {
	chain := kb.path(folder)
	if len(chain) < kbCollectionLevelMax {
		return mostRestrictive(chain[len(chain)-1:])
	}
	return mostRestrictive(chain[1:])
}

// mostRestrictive holds every restriction of the folders: logged-in users with bots only is agents only.
func mostRestrictive(folders []*kbFolder) string {
	rank := 0
	for _, folder := range folders {
		own, _ := folderVisibility(folder.Visibility)
		rank |= domain.KBVisibilityRank(own)
	}
	return domain.KBVisibilityName(rank)
}

// publicInFreshdesk is whether a portal showed article to everyone: published, in a category of a
// portal and in folders all visible to all users.
func (kb *knowledgeBase) publicInFreshdesk(article kbArticle) bool {
	return kb.draftReason(article) == "" && mostRestrictive(kb.path(article.folder)) == domain.KBVisibleEveryone
}

// restrictKBCollection gives an imported collection the visibility of its folder in Freshdesk when that
// is more restrictive than the collection's now. An import never shows a collection to more people.
func (r *run) restrictKBCollection(ctx context.Context, key, target, visibility string) error {
	if r.opts.DryRun || visibility == domain.KBVisibleEveryone {
		return nil
	}
	var restricted bool
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) (err error) {
		restricted, err = store.RestrictImportedKBCollection(ctx, tx, r.workspaceID, target, visibility)
		return err
	})
	if err != nil {
		r.itemFailed(ctx, entityKBFolder, key, target, fmt.Errorf("restrict the collection to %s: %w", visibility, err))
		return r.internalErr
	}
	if restricted {
		r.warn("kb_collection_restricted", "Freshdesk now shows this folder to fewer people, so its collection was restricted to match. An import never shows a collection to more people; change it in Colliedesk if it should be.", key)
	}
	return nil
}

// warnSignedInFolders reports the folders for logged-in users while the primary help center takes no
// customer requests after the import: customers sign in through Customer requests, so nobody reads
// those collections until it is on.
func (r *run) warnSignedInFolders(ctx context.Context) error {
	if len(r.signedInFolders) == 0 {
		return nil
	}
	var on bool
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) (err error) {
		on, err = store.HelpCenterRequestFormOn(ctx, tx, r.workspaceID, "")
		return err
	})
	if err != nil {
		return fmt.Errorf("read whether the help center takes requests: %w", err)
	}
	if on {
		return nil
	}
	for _, key := range r.signedInFolders {
		r.warn("kb_folder_for_signed_in_customers", "This folder is for logged-in users in Freshdesk, so its collection is for Signed-in customers. "+
			"Customers sign in through Customer requests, which is off: nobody reads it until you turn it on in "+requestFormPath+".", key)
	}
	return nil
}
