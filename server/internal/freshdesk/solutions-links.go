package freshdesk

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// Old Freshdesk help center links in imported articles and saved replies are pointed at the new help
// center (docs/internals/freshdesk-import.md, "Old help center links"). The help center's own
// redirect (helpcenter/legacy.go) reads the same addresses with the same parser.

// oldLinkPattern finds what may be a Freshdesk help center address in text: absolute (any host; the
// host is checked after) or a path, in any case, with its query and fragment. Whether it is one is
// decided by oldLink: the path must be the old portal's and a path must be a link's address.
var oldLinkPattern = regexp.MustCompile(`(?i)(?:https?://[a-z0-9.-]+(?::[0-9]+)?)?(?:/[a-z]{2,3}(?:-[a-z0-9]{2,8})?)?/support(?:[/?#][^\s()<>\[\]"'` + "`" + `]*)?`)

// solutionsPath is the knowledge base part of an old portal: on a host this run does not know, only
// these paths are surely Freshdesk's, so only they are listed.
var solutionsPath = regexp.MustCompile(`^(?i:(?:/[a-z]{2,3}(?:-[a-z0-9]{2,8})?)?/support/solutions(?:/|$))`)

// linkSite is the help centers links are pointed at.
type linkSite struct {
	// address is the primary help center's address ("" without the server's address).
	address string
	// open: the primary is on and its address is known, so links to its home and search may point
	// at it. origin: the run knows the server's address (APP_ORIGIN).
	open, origin bool
	// requests: the primary's request form is on, so a link to the old ticket form or ticket list may
	// point at its Submit a request and My requests pages.
	requests bool
	// centers are the workspace's live help centers, the primary first, then by handle; primary is
	// the primary's place there (-1 when the workspace has none yet).
	centers []linkHelpCenter
	primary int
	// hosts are the lower-case hosts (with port when not the default) whose /support/ addresses are
	// this account's: the API host, the account's domain, the old help center's domain when named and
	// every host claimed for one of the workspace's help centers (an old portal's custom domain often
	// becomes one).
	hosts map[string]bool
	// bases are the addresses an earlier run may have written links below, each with its help
	// center's place in centers; written finds such a link (writtenLinkPattern), nil without any.
	bases   map[string]int
	written *regexp.Regexp
	// writtenCollection finds a collection address an earlier run wrote below the primary's address
	// (writtenCollectionPattern), nil without one.
	writtenCollection *regexp.Regexp
}

func (s linkSite) knows(host string) bool {
	host = strings.ToLower(host)
	return s.hosts[host] || s.hosts[strings.TrimSuffix(strings.TrimSuffix(host, ":443"), ":80")]
}

// linkTarget is where a Freshdesk item's old address may lead: the help centers that show it (their
// places in linkSite.centers, in that order) with its path on each, or the reason it leads nowhere.
type linkTarget struct {
	reason  string
	centers []int
	paths   []string
}

// on adds help center index, which shows the item at path.
func (t *linkTarget) on(index int, path string) {
	at, found := slices.BinarySearch(t.centers, index)
	if found {
		return
	}
	t.centers, t.paths = slices.Insert(t.centers, at, index), slices.Insert(t.paths, at, path)
	t.reason = ""
}

func (t linkTarget) shownOn(index int) bool {
	_, found := slices.BinarySearch(t.centers, index)
	return found
}

// lead picks the help center an item's address leads to: the first that shows it, serves its address
// and shows context too (the article holding the link, so a reader stays on the same help center);
// else the first that shows it and serves; else none, with the reason. It returns the help center's
// place in centers (-1 for none), the item's address there, the reason, and for help_center_off the
// help centers that show the item but are off.
func (s linkSite) lead(target, context linkTarget) (int, string, string, []int) {
	if len(target.centers) == 0 {
		return -1, "", target.reason, nil
	}
	for _, both := range []bool{true, false} {
		for at, index := range target.centers {
			if s.centers[index].serves && (!both || context.shownOn(index)) {
				return index, s.centers[index].address + target.paths[at], "", nil
			}
		}
	}
	return -1, "", LinkHelpCenterOff, target.centers
}

// rewriteFreshdeskLinks points the old help center links of the imported articles and saved replies
// that nobody changed in Colliedesk at their new addresses, and builds the links report. It runs after
// every article and saved reply is written, so a link to an item imported later is found too.
func (r *run) rewriteFreshdeskLinks(ctx context.Context) error {
	site, err := r.linkSite(ctx)
	if err != nil {
		return err
	}
	targets, numbers, collections, err := r.linkTargets(ctx, site)
	if err != nil {
		return err
	}
	report := &LinksReport{HelpCenter: site.address, Left: []LeftLink{}}
	report.OldAddresses = r.oldAddresses(site, targets, report)
	links := linkContext{site: site, targets: targets, numbers: numbers, collections: collections}
	found := false
	// Each query reads the item's Freshdesk id (an article's and the language for a translation), its
	// id (the article's for a translation), the language, the text and whether it is unchanged since
	// the import. A translation has its own history: unchanged while the import wrote it last
	// (store.KBTranslationImportedLastSQL), whatever happened to the article.
	importedLast := store.KBImportedLastSQL("a")
	translationIsImport := store.KBTranslationImportedLastSQL("t")
	for _, item := range []struct{ entity, sql string }{
		{entityKBArticle, `SELECT i.source_id, a.id::text, '', a.body_md, ` + importedLast + `
			FROM import_items i JOIN kb_articles a ON a.workspace_id=i.workspace_id AND a.id=i.target_id
			WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_article' AND a.deleted_at IS NULL AND ` + mayHoldLinks("a.body_md") + `
			ORDER BY length(i.source_id), i.source_id`},
		{entityKBTranslation, `SELECT i.source_id || ':' || t.locale, a.id::text, t.locale, t.body_md, ` + translationIsImport + `
			FROM import_items i JOIN kb_articles a ON a.workspace_id=i.workspace_id AND a.id=i.target_id
			JOIN kb_article_translations t ON t.workspace_id=a.workspace_id AND t.article_id=a.id AND t.deleted_at IS NULL
			WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='kb_article' AND a.deleted_at IS NULL AND ` + mayHoldLinks("t.body_md") + `
			ORDER BY length(i.source_id), i.source_id, t.locale`},
		{entitySavedReply, `SELECT i.source_id, s.id::text, '', s.body, s.updated_at=s.created_at
			FROM import_items i JOIN saved_replies s ON s.workspace_id=i.workspace_id AND s.id=i.target_id
			WHERE i.workspace_id=$1 AND i.source=$2 AND i.entity='saved_reply' AND s.deleted_at IS NULL AND ` + mayHoldLinks("s.body") + `
			ORDER BY length(i.source_id), i.source_id`},
	} {
		items, err := r.linkedItems(ctx, item.sql)
		if err != nil {
			return err
		}
		for _, linked := range items {
			count, err := r.rewriteItem(ctx, item.entity, linked, links, report)
			if err != nil {
				return err
			}
			found = found || count > 0
		}
	}
	report.finish(site)
	if found || r.kb != nil && len(r.kb.categories) > 0 {
		r.links = report
	}
	return nil
}

// linkedItem is an imported article, translation (id is its article's, locale its language) or saved
// reply whose text may hold old links; unchanged is true while nobody changed it in Colliedesk since
// the import.
type linkedItem struct {
	sourceID, id, locale, text string
	unchanged                  bool
}

func (r *run) linkedItems(ctx context.Context, sql string) ([]linkedItem, error) {
	var items []linkedItem
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, sql, r.workspaceID, r.ledger.source)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (linkedItem, error) {
			var item linkedItem
			return item, row.Scan(&item.sourceID, &item.id, &item.locale, &item.text, &item.unchanged)
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read imported links: %w", err)
	}
	return items, nil
}

// mayHoldLinks is the SQL condition that text may hold an old help center address (/support) or an
// article or collection address an earlier run wrote (/a/, /c/).
func mayHoldLinks(text string) string {
	return `(strpos(lower(` + text + `), '/support') > 0 OR strpos(` + text + `, '/a/') > 0 OR strpos(` + text + `, '/c/') > 0)`
}

// linkContext is what resolving the links of one run reads: the help centers, the imported items
// (linkTargets) and the article each imported number is.
type linkContext struct {
	site        linkSite
	targets     map[string]linkTarget
	numbers     map[int64]string
	collections map[string]string
}

// holder is the item a link inside an imported article or translation sits in, so the link may lead
// to the help center showing it; nothing for a saved reply.
func (l linkContext) holder(entity, sourceID string) linkTarget {
	if entity == entitySavedReply {
		return linkTarget{}
	}
	article, _, _ := strings.Cut(sourceID, ":")
	return l.targets[entityKBArticle+":"+article]
}

// linkMatch is a link found in a text: an old help center address, or (written) an article address
// an earlier run wrote, with the help center's place and the article's number, or (collection) a
// collection address an earlier run wrote on the primary, its path (/c/...) starting at pathAt.
type linkMatch struct {
	start, end      int
	written         bool
	center          int
	number          int64
	collection      bool
	pathAt          int
	fragment, value string
}

// findLinks finds the old addresses and the written article addresses of text outside its code, in
// order; a match that continues as a longer word, or overlaps one before it, is not a link.
func (l linkContext) findLinks(text string) []linkMatch {
	code := codeRanges(text)
	var found []linkMatch
	add := func(match linkMatch) {
		raw := strings.TrimRight(text[match.start:match.end], ".,;:!?*")
		if code.contains(match.start) || wordContinues(text, match.start+len(raw)) {
			return
		}
		match.end, match.value = match.start+len(raw), raw
		found = append(found, match)
	}
	for _, match := range oldLinkPattern.FindAllStringIndex(text, -1) {
		add(linkMatch{start: match[0], end: match[1]})
	}
	if l.site.written != nil {
		for _, match := range l.site.written.FindAllStringSubmatchIndex(text, -1) {
			number, err := strconv.ParseInt(text[match[4]:match[5]], 10, 64)
			if err != nil {
				continue
			}
			add(linkMatch{start: match[0], end: match[1], written: true, center: l.site.bases[text[match[2]:match[3]]], number: number})
		}
	}
	if l.site.writtenCollection != nil {
		for _, match := range l.site.writtenCollection.FindAllStringSubmatchIndex(text, -1) {
			add(linkMatch{start: match[0], end: match[1], collection: true, pathAt: match[4] - match[0]})
		}
	}
	slices.SortStableFunc(found, func(a, b linkMatch) int { return a.start - b.start })
	links := found[:0]
	last := 0
	for _, match := range found {
		if match.start >= last {
			links, last = append(links, match), match.end
		}
	}
	return links
}

// rewriteItem rewrites the old links of one item it may change and records the others. It returns
// how many old links of this account the item holds.
func (r *run) rewriteItem(ctx context.Context, entity string, item linkedItem, links linkContext, report *LinksReport) (int, error) {
	var text strings.Builder
	var left []LeftLink
	count, rewritten, last := 0, 0, 0
	holder := links.holder(entity, item.sourceID)
	for _, match := range links.findLinks(item.text) {
		var address, reason string
		var ours bool
		switch {
		case match.written:
			address, reason, ours = links.resolveWritten(match, holder, item.unchanged, report)
		case match.collection:
			address, reason, ours = links.resolveWrittenCollection(match, holder, report)
		default:
			address, reason, ours = r.resolveLink(item.text, match.start, match.value, links, holder, report)
		}
		if !ours {
			continue
		}
		count++
		if !item.unchanged {
			address, reason = "", LinkChangedInColliedesk
		}
		if address == "" {
			left = append(left, LeftLink{Entity: entity, FreshdeskID: item.sourceID, URL: match.value, Reason: reason})
			continue
		}
		text.WriteString(item.text[last:match.start])
		text.WriteString(address)
		last, rewritten = match.end, rewritten+1
	}
	if rewritten > 0 {
		text.WriteString(item.text[last:])
		written, err := r.writeLinks(ctx, entity, item, text.String())
		switch {
		case err != nil:
			log.Printf("freshdesk import: rewrite links of %s %s: %v", entity, item.sourceID, err)
			left = append(left, LeftLink{Entity: entity, FreshdeskID: item.sourceID, URL: "(all links of this item)", Reason: LinkWriteFailed})
		case !written:
			// Changed in Colliedesk between the read and the write.
			left = append(left, LeftLink{Entity: entity, FreshdeskID: item.sourceID, URL: "(all links of this item)", Reason: LinkChangedInColliedesk})
		default:
			report.Rewritten.Links += rewritten
			switch entity {
			case entityKBArticle:
				report.Rewritten.Articles++
			case entityKBTranslation:
				report.Rewritten.Translations++
			default:
				report.Rewritten.SavedReplies++
			}
		}
	}
	report.Left = append(report.Left, left...)
	return count, nil
}

// resolveWritten reads an article address an earlier run wrote. ours is false unless the number is
// an article this account's import brought and the link should move: the help center in the address
// (X) no longer shows the article, or the article holding the link is not on X while a serving help
// center shows both (a run while the portal's help center was still off wrote the link to the
// primary; once it is on, the link joins the article holding it). A link that still leads to the
// article on the holder's own help center is left alone, also after that help center is turned off,
// so runs never move it back and forth, and so is a working link in an item someone changed (unchanged
// false). Otherwise address is where it leads now (with the old fragment), or reason says why nowhere.
func (l linkContext) resolveWritten(match linkMatch, holder linkTarget, unchanged bool, report *LinksReport) (address, reason string, ours bool) {
	key, imported := l.numbers[match.number]
	if !imported {
		return "", "", false
	}
	target := l.targets[key]
	if target.shownOn(match.center) {
		center, _, _, _ := l.site.lead(target, holder)
		// A link that works is no concern of an item someone changed: it is neither moved nor listed.
		if !unchanged || holder.shownOn(match.center) || center < 0 || !holder.shownOn(center) {
			return "", "", false
		}
	}
	address, reason = l.lead(target, holder, report)
	if _, fragment, found := strings.Cut(match.value, "#"); found && address != "" {
		address += "#" + fragment
	}
	return address, reason, true
}

// resolveWrittenCollection reads a collection address an earlier run wrote on the primary help center.
// ours is false unless its path is exactly the path of one collection this account's import brought,
// and the primary no longer shows that collection (a run took it off the primary, #768): a link that
// works, or a path no imported collection has, is left alone. Otherwise address is where it leads now
// (with the old query and fragment), or reason says why nowhere.
func (l linkContext) resolveWrittenCollection(match linkMatch, holder linkTarget, report *LinksReport) (address, reason string, ours bool) {
	// The path ends at the query or fragment, or where findLinks cut trailing punctuation off.
	path := match.value[min(match.pathAt, len(match.value)):]
	rest := ""
	if at := strings.IndexAny(path, "?#"); at >= 0 {
		path, rest = path[:at], path[at:]
	}
	key, imported := l.collections[path]
	if !imported || l.site.primary < 0 {
		return "", "", false
	}
	target := l.targets[key]
	if target.shownOn(l.site.primary) {
		return "", "", false
	}
	address, reason = l.lead(target, holder, report)
	if address != "" {
		address += rest
	}
	return address, reason, true
}

// lead is linkSite.lead for a link, recorded in the report.
func (l linkContext) lead(target, holder linkTarget, report *LinksReport) (string, string) {
	center, address, reason, blocked := l.site.lead(target, holder)
	if center >= 0 {
		report.lead(l.site, center)
	}
	report.block(l.site, blocked)
	return address, reason
}

func (r *run) writeLinks(ctx context.Context, entity string, item linkedItem, text string) (bool, error) {
	var written bool
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) (err error) {
		switch entity {
		case entityKBArticle:
			written, err = store.RewriteImportedKBArticleBody(ctx, tx, r.workspaceID, item.id, item.text, text)
		case entityKBTranslation:
			written, err = store.RewriteImportedKBTranslationBody(ctx, tx, r.workspaceID, item.id, item.locale, item.text, text)
		default:
			written, err = store.RewriteImportedSavedReplyBody(ctx, tx, r.workspaceID, item.id, item.text, text)
		}
		return err
	})
	return written, err
}

// resolveLink reads raw, found at start of text, as an old help center address of this account. ours
// is false for any other link, which is neither rewritten nor listed. Otherwise address is the new
// address (with the old fragment), or reason says why there is none. The home and the search are the
// primary help center's; an article or collection leads to a help center that shows it (linkSite.lead).
func (r *run) resolveLink(text string, start int, raw string, links linkContext, holder linkTarget, report *LinksReport) (address, reason string, ours bool) {
	site := links.site
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", false
	}
	// A path counts only as a link's address: of a Markdown link, "text (url)", or a quoted attribute.
	if u.Host == "" && (start == 0 || !strings.ContainsRune(`("'`, rune(text[start-1]))) {
		return "", "", false
	}
	old, ok := helpcenter.ParseLegacyPath(u.Path)
	switch {
	case !ok:
		return "", "", false
	case u.Host != "" && !site.knows(u.Host):
		if solutionsPath.MatchString(u.Path) {
			return "", LinkUnknownHost, true
		}
		return "", "", false
	case !site.origin:
		return "", LinkNoServerAddress, true
	}
	switch old.Kind {
	case helpcenter.LegacyHome, helpcenter.LegacySearch:
		if !site.open {
			return "", LinkHelpCenterOff, true
		}
		report.lead(site, site.primary)
		address = site.address
		if old.Kind == helpcenter.LegacySearch {
			address += helpcenter.SearchPath(u.Query().Get("term"))
		}
	case helpcenter.LegacyNewRequest, helpcenter.LegacyRequests:
		switch {
		case !site.open:
			return "", LinkHelpCenterOff, true
		case !site.requests:
			return "", LinkRequestFormOff, true
		}
		report.lead(site, site.primary)
		address = site.address + "/requests"
		if old.Kind == helpcenter.LegacyNewRequest {
			address += "/new"
		}
	case helpcenter.LegacyOther:
		return "", LinkNoNewPage, true
	default:
		target, found := links.targets[old.Entity()+":"+old.ID]
		if !found {
			return "", LinkNotImported, true
		}
		address, reason = links.lead(target, holder, report)
	}
	if address != "" && u.Fragment != "" {
		address += "#" + u.EscapedFragment()
	}
	return address, reason, true
}

// wordContinues reports whether the text at end goes on with the same word, as in /supporters or
// /support-team, or /support.html: then the match is not an old address.
func wordContinues(text string, end int) bool {
	if end >= len(text) {
		return false
	}
	isWord := func(c byte) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
	}
	return isWord(text[end]) || text[end] == '.' && end+1 < len(text) && isWord(text[end+1])
}

// textRanges are byte ranges [start, end) of a text.
type textRanges [][2]int

func (t textRanges) contains(offset int) bool {
	for _, r := range t {
		if offset >= r[0] && offset < r[1] {
			return true
		}
	}
	return false
}

// fenceOpen is a Markdown code fence line: up to three spaces, then three or more ` or ~.
var fenceOpen = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")

// codeRanges finds the code of a Markdown text: fenced blocks (to the end when never closed) and
// inline code spans. An address written there is an example of the old address, not a link.
func codeRanges(text string) textRanges {
	var ranges textRanges
	var fence string
	fenceStart, offset := 0, 0
	var prose []int // line starts outside fences, with their ends
	for _, line := range strings.SplitAfter(text, "\n") {
		marker := fenceOpen.FindStringSubmatch(line)
		switch {
		case fence == "" && marker != nil:
			fence, fenceStart = marker[1], offset
		case fence != "" && marker != nil && marker[1][0] == fence[0] && len(marker[1]) >= len(fence) && strings.TrimSpace(line[len(marker[0]):]) == "":
			ranges, fence = append(ranges, [2]int{fenceStart, offset + len(line)}), ""
		case fence == "":
			prose = append(prose, offset, offset+len(line))
		}
		offset += len(line)
	}
	if fence != "" {
		ranges = append(ranges, [2]int{fenceStart, len(text)})
	}
	for index := 0; index < len(prose); index += 2 {
		ranges = append(ranges, codeSpans(text, prose[index], prose[index+1])...)
	}
	return ranges
}

// codeSpans finds inline code in text[from:to]: a run of backticks up to the next run of the same
// length. A run with no partner is literal. A span does not cross lines here, which may miss a rare
// span over two lines; that link is then rewritten as any other.
func codeSpans(text string, from, to int) textRanges {
	var spans textRanges
	for index := from; index < to; {
		if text[index] != '`' {
			index++
			continue
		}
		run := index
		for run < to && text[run] == '`' {
			run++
		}
		width, closed := run-index, false
		for next := run; next < to; {
			if text[next] != '`' {
				next++
				continue
			}
			end := next
			for end < to && text[end] == '`' {
				end++
			}
			if end-next == width {
				spans, index, closed = append(spans, [2]int{index, end}), end, true
				break
			}
			next = end
		}
		if !closed {
			index = run
		}
	}
	return spans
}
