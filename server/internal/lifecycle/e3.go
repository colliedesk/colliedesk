package lifecycle

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// A finding of the help center check E3 reports: a reader-visible problem in a published article. The check
// reads the workspace's own articles only and calls nothing outside (docs/internals/lifecycle-emails.md).
type finding struct {
	short, line string
}

// shortArticle is the length under which a published article reads as empty.
const shortArticle = 80

var freshdeskLink = regexp.MustCompile(`https?://[a-z0-9-]+\.freshdesk\.com/[^\s)\]>"']*`)

type article struct{ title, slug, body string }

// helpCenterFindings checks the published articles: links to the old Freshdesk help center (gone once the
// team moved), titles two articles share, and articles too short to answer anything. The article closest to
// a dead link's words is suggested in its place.
func helpCenterFindings(articles []article) []finding {
	var findings []finding
	for _, a := range articles {
		if dead := freshdeskLink.FindString(a.body); dead != "" {
			replacement := closest(articles, dead, a.title)
			line := fmt.Sprintf("%q links to %s, which no longer exists.", a.title, dead)
			if replacement != "" {
				line += fmt.Sprintf(" The closest live page is %q.", replacement)
			}
			findings = append(findings, finding{short: fmt.Sprintf("%q links to a page that no longer exists", a.title), line: line})
			break
		}
	}
	seen := map[string]string{}
	for _, a := range articles {
		key := strings.ToLower(strings.TrimSpace(a.title))
		if first, ok := seen[key]; ok {
			findings = append(findings, finding{short: fmt.Sprintf("Two articles are both called %q", first),
				line: fmt.Sprintf("Two articles are both called %q, so readers cannot tell which one answers them.", first)})
			break
		}
		seen[key] = a.title
	}
	for _, a := range articles {
		if utf8.RuneCountInString(strings.TrimSpace(a.body)) < shortArticle {
			findings = append(findings, finding{short: fmt.Sprintf("%q is almost empty", a.title),
				line: fmt.Sprintf("%q is almost empty: a reader who opens it finds no answer.", a.title)})
			break
		}
	}
	return findings
}

// closest is the title of the article whose title shares most words with the dead address, other than skip.
func closest(articles []article, address, skip string) string {
	words := strings.FieldsFunc(strings.ToLower(address), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
	best, score := "", 0
	for _, a := range articles {
		if a.title == skip {
			continue
		}
		title := strings.ToLower(a.title + " " + a.slug)
		n := 0
		for _, word := range words {
			if len(word) > 3 && strings.Contains(title, word) {
				n++
			}
		}
		if n > score {
			best, score = a.title, n
		}
	}
	return best
}

var countWords = map[int]string{1: "One thing", 2: "Two things", 3: "Three things"}

// draftE3 writes E3 as a draft for an operator when the check finds something; it never sends it. With
// nothing found no row is written, so a later pass inside the window checks again.
func (s *Service) draftE3(ctx context.Context, f *facts, now time.Time) error {
	if !f.kbImported || f.recipient == nil {
		return nil
	}
	var articles []article
	err := s.config.DB.InWorkspace(ctx, f.id, func(tx pgx.Tx) error {
		// What the public help center shows (kb_public_articles): an article kept for the team is no finding.
		rows, err := tx.Query(ctx, `SELECT a.title, a.slug, a.body_md FROM kb_articles a
			JOIN kb_public_articles p ON p.workspace_id=a.workspace_id AND p.id=a.id
			WHERE a.workspace_id=$1 ORDER BY a.published_at, a.id LIMIT 2000`, f.id)
		if err != nil {
			return err
		}
		articles, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (article, error) {
			var a article
			return a, row.Scan(&a.title, &a.slug, &a.body)
		})
		return err
	})
	if err != nil {
		return err
	}
	findings := helpCenterFindings(articles)
	if len(findings) == 0 {
		return nil
	}
	var lines strings.Builder
	for i, found := range findings {
		fmt.Fprintf(&lines, "%d. %s\n", i+1, found.line)
	}
	subject := findings[0].short
	body := fmt.Sprintf(`%s

Since your help center is now in Colliedesk, I ran a check on its %d articles. %s your readers can see today:

%s
The full list, with a suggested fix for each, is here: %s

You approve every change; nothing is published without you.

Chinh
`, greeting(f), len(articles), countWords[len(findings)], lines.String(), link(s.origin(f)+"/knowledge", KeyE3))
	return s.config.DB.InWorkspace(ctx, f.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO lifecycle_emails(workspace_id,email_key,status,agent_id,subject,body,created_at,updated_at)
			VALUES($1,'E3','drafted',$2,$3,$4,$5,$5) ON CONFLICT DO NOTHING`, f.id, f.recipient.id, subject, body, now)
		return err
	})
}
