package freshdesk

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// Where the old help center addresses of an imported account lead now: the help centers links point
// at (linkSite), the help centers that show each imported knowledge base item (linkTargets) and the
// old portal's public addresses (oldAddresses). An item leads to a help center that shows it
// (docs/internals/freshdesk-import.md, "Old help center links").

// linkHelpCenter is a live help center of the workspace an old address or link may lead to.
type linkHelpCenter struct {
	id, name, address string
	// enabled: it is on; serves: it is on and serves its address (store.ServingHelpCenterSQL; on the
	// hosted cloud, not on a custom domain during the trial and not at all while locked), and the run
	// knows the server's address.
	primary, enabled, serves bool
}

// linkSite reads the workspace's help centers, the primary first and then by handle (the order of
// GET /api/v1/help-centers), their addresses, whether each serves it, the hosts of this account's
// links and the addresses an earlier run may have written for each help center.
func (r *run) linkSite(ctx context.Context) (linkSite, error) {
	site := linkSite{origin: r.opts.Origin != "", primary: -1, hosts: map[string]bool{strings.ToLower(r.client.base.Host): true}}
	for _, host := range []string{r.accountDomain, r.opts.OldHelpCenterDomain} {
		if host != "" {
			site.hosts[host] = true
		}
	}
	type row struct {
		id, name, handle, custom string
		primary, enabled, serves bool
	}
	var slug, primaryHost string
	var rows []row
	// On the hosted cloud a trial workspace serves on no custom domain yet, and a locked one serves
	// nothing (OpenHelpCenterAt): its links go to the addresses that serve now. A custom domain still
	// names the help center whose links an earlier run wrote there (bases).
	customDomains, locked := true, false
	if err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		if r.opts.Cloud {
			access, err := store.WorkspaceAccess(ctx, tx, r.workspaceID, r.now())
			if err != nil {
				return err
			}
			customDomains, locked = store.CustomDomainsServe(true, access), access.Locked
		}
		requests, err := store.HelpCenterRequestFormOn(ctx, tx, r.workspaceID, "")
		if err != nil {
			return err
		}
		site.requests = requests
		if err := tx.QueryRow(ctx, `SELECT w.slug, COALESCE((SELECT hostname FROM help_center_domains d WHERE d.workspace_id=w.id
				AND d.help_center_id=primary_help_center_id(w.id) AND d.status='active'), '')
			FROM workspaces w WHERE w.id=$1`, r.workspaceID).Scan(&slug, &primaryHost); err != nil {
			return err
		}
		// A help center without a name shows as its title, or the workspace's name, in the app.
		found, err := tx.Query(ctx, `SELECT h.id::text, COALESCE(NULLIF(h.name, ''), NULLIF(h.title, ''), (SELECT w.name FROM workspaces w WHERE w.id=h.workspace_id)), COALESCE(h.handle, ''), COALESCE((SELECT hostname FROM help_center_domains d
				WHERE d.workspace_id=h.workspace_id AND d.help_center_id=h.id AND d.status='active'), ''), h.primary_help_center, h.enabled, `+store.ServingHelpCenterSQL("h", customDomains)+`
			FROM help_centers h WHERE h.workspace_id=$1 AND h.deleted_at IS NULL ORDER BY h.primary_help_center DESC, h.handle`, r.workspaceID)
		if err != nil {
			return err
		}
		if rows, err = pgx.CollectRows(found, func(found pgx.CollectableRow) (row, error) {
			var got row
			return got, found.Scan(&got.id, &got.name, &got.handle, &got.custom, &got.primary, &got.enabled, &got.serves)
		}); err != nil {
			return err
		}
		// Every host claimed for a help center of the workspace, verified or not: an old portal's
		// custom domain often becomes one.
		claimed, err := tx.Query(ctx, `SELECT d.hostname FROM help_center_domains d JOIN help_centers h ON h.workspace_id=d.workspace_id AND h.id=d.help_center_id
			WHERE d.workspace_id=$1 AND h.deleted_at IS NULL`, r.workspaceID)
		if err != nil {
			return err
		}
		hosts, err := pgx.CollectRows(claimed, pgx.RowTo[string])
		for _, host := range hosts {
			site.hosts[host] = true
		}
		return err
	}); err != nil {
		return site, fmt.Errorf("read the help centers' addresses: %w", err)
	}
	servingHost := func(host string) string {
		if customDomains {
			return host
		}
		return ""
	}
	if site.origin {
		site.address = helpcenter.SiteURL(r.opts.Origin, r.opts.HelpCenterDomain, slug, servingHost(primaryHost))
	}
	// The addresses of the primary an earlier run may have written: on the workspace's own address,
	// on the server's path address (before a help center domain was set) and on its custom domain.
	var primaryBases []string
	if site.origin {
		primaryBases = []string{helpcenter.SiteURL(r.opts.Origin, r.opts.HelpCenterDomain, slug, ""), helpcenter.URL(r.opts.Origin, "", slug)}
		if primaryHost != "" {
			primaryBases = append(primaryBases, helpcenter.SiteURL(r.opts.Origin, r.opts.HelpCenterDomain, slug, primaryHost))
		}
	}
	bases := map[string]int{}
	for index, got := range rows {
		center := linkHelpCenter{id: got.id, name: got.name, primary: got.primary, enabled: got.enabled, serves: got.serves && site.origin && !locked}
		if center.primary {
			site.primary, site.open = index, center.serves
		}
		if !site.origin {
			site.centers = append(site.centers, center)
			continue
		}
		center.address = helpcenter.HelpCenterAddress(r.opts.Origin, r.opts.HelpCenterDomain,
			domain.HelpCenterSite{Slug: slug, Handle: got.handle, CustomHost: servingHost(got.custom), PrimaryHost: servingHost(primaryHost)})
		site.centers = append(site.centers, center)
		own := []string{}
		if got.primary {
			own = primaryBases
		} else {
			for _, base := range primaryBases {
				own = append(own, base+"/"+got.handle)
			}
			if got.custom != "" {
				own = append(own, helpcenter.SiteURL(r.opts.Origin, r.opts.HelpCenterDomain, slug, got.custom))
			}
		}
		for _, base := range own {
			if _, taken := bases[base]; !taken {
				bases[base] = index
			}
		}
	}
	site.written = writtenLinkPattern(bases)
	site.bases = bases
	site.writtenCollection = writtenCollectionPattern(primaryBases)
	return site, nil
}

// writtenLinkPattern finds an article address an earlier run wrote below one of bases:
// <base>/a/<number>, its slug and fragment. Group 1 is the base, group 2 the number. Longer bases go
// first, so a help center below the primary's address is never read as the primary.
func writtenLinkPattern(bases map[string]int) *regexp.Regexp {
	if len(bases) == 0 {
		return nil
	}
	quoted := make([]string, 0, len(bases))
	for base := range bases {
		quoted = append(quoted, regexp.QuoteMeta(base))
	}
	slices.SortFunc(quoted, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return regexp.MustCompile(`(` + strings.Join(quoted, "|") + `)/a/([0-9]+)(?:-[^\s()<>\[\]"'#?` + "`" + `]*)?(?:#[^\s()<>\[\]"'` + "`" + `]*)?`)
}

// writtenCollectionPattern finds a collection address an earlier run wrote below one of the primary's
// bases: <base>/c/<path>, its query and fragment. Group 1 is the base, group 2 the path below /c/. A
// portal help center's address below the primary's (<base>/<handle>/c/...) is not one.
func writtenCollectionPattern(primaryBases []string) *regexp.Regexp {
	if len(primaryBases) == 0 {
		return nil
	}
	quoted := make([]string, 0, len(primaryBases))
	for _, base := range primaryBases {
		quoted = append(quoted, regexp.QuoteMeta(base))
	}
	slices.SortFunc(quoted, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return regexp.MustCompile(`(` + strings.Join(quoted, "|") + `)(/c/[^\s()<>\[\]"'#?` + "`" + `]+)(?:\?[^\s()<>\[\]"'#` + "`" + `]*)?(?:#[^\s()<>\[\]"'` + "`" + `]*)?`)
}

// linkTargets maps "<entity>:<Freshdesk id>" of every knowledge base item this account's ledger
// holds to the help centers (by their place in site.centers) that show it and its path on each: an
// article the help center shows, or a collection with such an article in or below it; else the
// reason it leads nowhere. numbers maps each imported article's number to its key; collections maps
// each path an imported collection has on a help center (/c/...) to its key: a path names one live
// collection of the workspace (kb_collections_slug_idx), whichever help center shows it.
func (r *run) linkTargets(ctx context.Context, site linkSite) (map[string]linkTarget, map[int64]string, map[string]string, error) {
	data := store.NewWithDB(r.db)
	// paths[center][collection id] is the collection's path on that help center.
	paths := make([]map[string]string, len(site.centers))
	place := map[string]int{}
	for index, center := range site.centers {
		collections, err := data.HelpCenterCollectionsIn(ctx, r.workspaceID, center.id, "")
		if err != nil {
			return nil, nil, nil, err
		}
		paths[index], place[center.id] = helpcenter.PublicCollectionPaths(collections), index
	}
	targets, numbers, collections := map[string]linkTarget{}, map[int64]string{}, map[string]string{}
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		// placed: every collection each live help center shows, at any depth; shown: the help centers
		// each article is on, by its home collection or another one it is listed in.
		rows, err := tx.Query(ctx, `WITH RECURSIVE placed AS (SELECT p.help_center_id AS hc, p.collection_id AS id FROM kb_collection_help_centers p
				JOIN help_centers h ON h.workspace_id=p.workspace_id AND h.id=p.help_center_id AND h.deleted_at IS NULL WHERE p.workspace_id=$1
				UNION SELECT s.hc, c.id FROM kb_collections c JOIN placed s ON c.parent_id=s.id WHERE c.workspace_id=$1),
			shown AS (SELECT a.id AS article, pl.hc FROM kb_articles a JOIN placed pl ON pl.id=a.collection_id WHERE a.workspace_id=$1
				UNION SELECT x.article_id, pl.hc FROM kb_article_collections x JOIN placed pl ON pl.id=x.collection_id WHERE x.workspace_id=$1),
			centers AS (SELECT article, array_agg(hc::text) AS hcs FROM shown GROUP BY article)
			SELECT i.entity, i.source_id, i.status='done', a.number, a.slug,
				EXISTS (SELECT 1 FROM kb_public_articles kp WHERE kp.workspace_id=a.workspace_id AND kp.id=a.id), COALESCE(ac.hcs, '{}'), c.id::text
			FROM import_items i
			LEFT JOIN kb_articles a ON i.entity='kb_article' AND a.workspace_id=i.workspace_id AND a.id=i.target_id
			LEFT JOIN centers ac ON ac.article=a.id
			LEFT JOIN kb_collections c ON i.entity IN ('kb_category','kb_folder') AND c.workspace_id=i.workspace_id AND c.id=i.target_id
			WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity IN ('kb_category','kb_folder','kb_article')`, r.workspaceID, r.ledger.source)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var entity, sourceID string
			var done bool
			var number *int64
			var slug, collection *string
			var published *bool
			var centers []string
			if err := rows.Scan(&entity, &sourceID, &done, &number, &slug, &published, &centers, &collection); err != nil {
				return err
			}
			key := entity + ":" + sourceID
			target := linkTarget{reason: LinkNotImported}
			switch {
			case !done:
			case number != nil:
				numbers[*number] = key
				target.reason = LinkNotPublic
				if published != nil && *published {
					path := helpcenter.ArticlePath(*number, *slug)
					for _, id := range centers {
						if index, live := place[id]; live {
							target.on(index, path)
						}
					}
				}
			case collection != nil:
				target.reason = LinkNotPublic
				for index := range site.centers {
					if path := paths[index][*collection]; path != "" {
						target.on(index, path)
						collections[path] = key
					}
				}
			}
			targets[key] = target
		}
		return rows.Err()
	})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read the imported knowledge base: %w", err)
	}
	return targets, numbers, collections, nil
}

// oldAddresses counts the old portal's public addresses and where each leads (OldAddresses), each
// item's to the help center it leads to (linkSite.lead, without a page holding it).
func (r *run) oldAddresses(site linkSite, targets map[string]linkTarget, report *LinksReport) OldAddresses {
	result := OldAddresses{Languages: []string{}, Unmapped: []UnmappedAddress{}}
	paths := []string{"/support/home", "/support/solutions"}
	entities := []string{"", ""}
	kb := r.kb
	if kb != nil {
		if kb.settings != nil && len(kb.settings.PortalLanguages) > 0 {
			for _, language := range append([]string{kb.settings.PrimaryLanguage}, kb.settings.PortalLanguages...) {
				if language != "" && !slices.Contains(result.Languages, language) {
					result.Languages = append(result.Languages, language)
				}
			}
		}
		publicCategories := map[int64]bool{}
		var folders []string
		for _, id := range kb.order {
			folder := kb.folders[id]
			if kb.publicInFreshdesk(kbArticle{fdSolutionArticle: fdSolutionArticle{Status: 2}, folder: folder}) {
				publicCategories[folder.categoryID] = true
				folders = append(folders, strconv.FormatInt(id, 10))
			}
		}
		for _, category := range kb.categories {
			if publicCategories[category.ID] {
				paths, entities = append(paths, "/support/solutions/"+strconv.FormatInt(category.ID, 10)), append(entities, entityKBCategory)
			}
		}
		for _, id := range folders {
			paths, entities = append(paths, "/support/solutions/folders/"+id), append(entities, entityKBFolder)
		}
		for _, article := range kb.articles {
			if kb.publicInFreshdesk(article) {
				paths, entities = append(paths, "/support/solutions/articles/"+strconv.FormatInt(article.ID, 10)), append(entities, entityKBArticle)
			}
		}
	}
	copies := 1 + len(result.Languages)
	for index, path := range paths {
		result.Found += copies
		reason, center := "", site.primary
		if !site.open {
			center = -1
		}
		if entity := entities[index]; entity != "" {
			id := path[strings.LastIndex(path, "/")+1:]
			target, found := targets[entity+":"+id]
			switch {
			case !found:
				reason = LinkNotImported
			default:
				var blocked []int
				center, _, reason, blocked = site.lead(target, linkTarget{})
				// An item the primary shows, while it is off, is counted as the primary's own
				// addresses are: neither redirected nor listed. One only help centers that are off show
				// is listed, with the help centers to turn on.
				// Without the server's address nothing is counted, as before.
				if reason == LinkHelpCenterOff && (!site.origin || slices.Contains(blocked, site.primary)) {
					reason = ""
				} else {
					report.block(site, blocked)
				}
			}
		}
		switch {
		case reason != "":
			result.Unmapped = append(result.Unmapped, UnmappedAddress{Path: path, Reason: reason})
		case center >= 0:
			result.Redirected += copies
			report.lead(site, center).Redirected += copies
		}
	}
	return result
}
