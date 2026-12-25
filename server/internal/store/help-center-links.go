package store

import (
	"context"
	"errors"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// CarriedHelpCenterLinks says which groups of links a carry-over set.
type CarriedHelpCenterLinks struct {
	Header, Footer, Social, Linkback bool
}

// CarryOverHelpCenterLinks sets the primary help center's header, footer and social links and its
// website link (linkback_url) in tx, each only while the help center has none, and reports which it
// set; an empty list, no social address or a nil linkback carries nothing. What the help center has is
// never replaced. A change bumps content_version once, since every page shows the links; without one
// nothing is written. The links must pass domain.CleanTheme's rules; the column checks bound the lists.
func CarryOverHelpCenterLinks(ctx context.Context, tx pgx.Tx, workspaceID string, header, footer []domain.ThemeLink,
	social domain.ThemeSocial, linkback *string) (CarriedHelpCenterLinks, error) {
	var current domain.HelpCenterTheme
	err := tx.QueryRow(ctx, `SELECT header_links, footer_links, social_links, linkback_url FROM help_centers
		WHERE workspace_id=$1 AND primary_help_center FOR UPDATE`, workspaceID).
		Scan(&current.HeaderLinks, &current.FooterLinks, &current.SocialLinks, &current.LinkbackURL)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return CarriedHelpCenterLinks{}, err
	}
	set := CarriedHelpCenterLinks{
		Header:   len(header) > 0 && len(current.HeaderLinks) == 0,
		Footer:   len(footer) > 0 && len(current.FooterLinks) == 0,
		Social:   !social.Empty() && current.SocialLinks.Empty(),
		Linkback: linkback != nil && current.LinkbackURL == nil,
	}
	if set == (CarriedHelpCenterLinks{}) {
		return set, nil
	}
	primary, err := resolveHelpCenter(ctx, tx, workspaceID, "", true)
	if err != nil {
		return CarriedHelpCenterLinks{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE help_centers SET
			header_links=CASE WHEN $3 THEN $4::jsonb ELSE header_links END,
			footer_links=CASE WHEN $5 THEN $6::jsonb ELSE footer_links END,
			social_links=CASE WHEN $7 THEN $8::jsonb ELSE social_links END,
			linkback_url=CASE WHEN $9 THEN $10 ELSE linkback_url END,
			updated_at=clock_timestamp()
		WHERE workspace_id=$1 AND id=$2`, workspaceID, primary, set.Header, domain.ThemeLinksOrNone(header), set.Footer, domain.ThemeLinksOrNone(footer),
		set.Social, social, set.Linkback, linkback); err != nil {
		return CarriedHelpCenterLinks{}, err
	}
	return set, bumpKB(ctx, tx, workspaceID)
}
