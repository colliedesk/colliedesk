package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// kbMediaNamedByHelpCenter is true for a library item, on rows aliased m, that the help center shows as
// its logo or favicon. The purge never deletes one and the library never calls it unused.
const kbMediaNamedByHelpCenter = `EXISTS(SELECT 1 FROM help_centers h WHERE h.workspace_id=m.workspace_id
	AND (h.logo_media_id=m.id OR h.favicon_media_id=m.id))`

// helpCenterThemeColumns are the theme's columns in the order of domain.HelpCenterTheme; the read
// casts the media ids to text.
const helpCenterThemeColumns = `logo_media_id,favicon_media_id,logo_alt,linkback_url,contact_url,contact_phone,
	color_primary,color_header,color_header_text,color_background,color_text,color_link,color_footer,body_font,heading_font,custom_css,
	home_label,solutions_label`

// helpCenterContactDefault is the support address of the default email channel of workspace %s, on
// and not removed, or NULL: the contact link of a help center that sets none (domain.ContactDefaultLink).
// Email channels serve every help center of the workspace, so each help center has the same default.
const helpCenterContactDefault = `(SELECT e.support_address FROM channels dc JOIN email_channels e ON e.workspace_id=dc.workspace_id AND e.channel_id=dc.id
	WHERE dc.workspace_id=%s AND dc.type='email' AND dc.is_default AND dc.enabled AND dc.deleted_at IS NULL)`

// helpCenterLinkColumns are the header, footer and social links of a help center (domain.ThemeLink,
// domain.ThemeSocial), read in this order.
const helpCenterLinkColumns = `header_links,footer_links,social_links`

// putHelpCenterLinks saves the links of the theme on help center target, in the save's transaction
// with the row locked; a field the call left out (theme.Kept) keeps what is saved.
func putHelpCenterLinks(ctx context.Context, tx pgx.Tx, workspaceID, target string, theme domain.HelpCenterTheme) error {
	_, err := tx.Exec(ctx, `UPDATE help_centers SET header_links=CASE WHEN $3 THEN header_links ELSE $4::jsonb END,
		footer_links=CASE WHEN $5 THEN footer_links ELSE $6::jsonb END, social_links=CASE WHEN $7 THEN social_links ELSE $8::jsonb END
		WHERE workspace_id=$1 AND id=$2`, workspaceID, target,
		theme.Kept.HeaderLinks, domain.ThemeLinksOrNone(theme.HeaderLinks), theme.Kept.FooterLinks, domain.ThemeLinksOrNone(theme.FooterLinks),
		theme.Kept.SocialLinks, theme.SocialLinks)
	return err
}

// keptOrChanged is the new value of a nullable boolean column whose NULL reads false (a setting
// nobody set, which an import may still turn on): the column as it is when the call left the field
// out (kept) or sent the value already in effect, else the value sent. A form or an agent sends false
// back for a box it did not touch, and that must leave NULL as NULL.
func keptOrChanged(column, kept, value string) string {
	return `CASE WHEN ` + kept + ` OR ` + value + `::boolean IS NOT DISTINCT FROM COALESCE(` + column + `, false) THEN ` + column + ` ELSE ` + value + `::boolean END`
}

// GetHelpCenterTheme returns the brand of the primary help center (GetHelpCenterThemeIn).
func (s *Store) GetHelpCenterTheme(ctx context.Context, workspaceID string) (domain.HelpCenterThemeView, error) {
	return s.GetHelpCenterThemeIn(ctx, workspaceID, "")
}

// GetHelpCenterThemeIn returns the brand of help center helpCenterID ("" the primary one) with its
// contrast checks; a workspace without a help center row has the default look.
func (s *Store) GetHelpCenterThemeIn(ctx context.Context, workspaceID, helpCenterID string) (domain.HelpCenterThemeView, error) {
	view, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.HelpCenterThemeView, error) {
		target, err := resolveHelpCenter(ctx, tx, workspaceID, helpCenterID, false)
		if err != nil {
			return domain.HelpCenterThemeView{}, err
		}
		return readHelpCenterTheme(ctx, tx, workspaceID, target)
	})
	if err != nil {
		return domain.HelpCenterThemeView{}, themeStoreError("get help center theme", err)
	}
	return view, nil
}

func readHelpCenterTheme(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string) (domain.HelpCenterThemeView, error) {
	var view domain.HelpCenterThemeView
	theme, colors := &view.HelpCenterTheme, &view.Colors
	var contactDefault *string
	err := tx.QueryRow(ctx, `SELECT logo_media_id::text,favicon_media_id::text,`+strings.TrimPrefix(helpCenterThemeColumns, "logo_media_id,favicon_media_id,")+`,`+helpCenterLinkColumns+`,`+helpCenterContentVersion+`,updated_at,locale,
		contact_off, `+fmt.Sprintf(helpCenterContactDefault, "$1")+`, COALESCE(show_article_counts, false) FROM help_centers WHERE workspace_id=$1 AND id=NULLIF($2,'')::uuid`, workspaceID, helpCenterID).Scan(
		&theme.LogoMediaID, &theme.FaviconMediaID, &theme.LogoAlt, &theme.LinkbackURL, &theme.ContactURL, &theme.ContactPhone,
		&colors.Primary, &colors.Header, &colors.HeaderText, &colors.Background, &colors.Text, &colors.Link, &colors.Footer,
		&theme.BodyFont, &theme.HeadingFont, &theme.CustomCSS, &theme.HomeLabel, &theme.SolutionsLabel, &theme.HeaderLinks, &theme.FooterLinks, &theme.SocialLinks, &view.ContentVersion, &view.UpdatedAt, &view.Locale,
		&theme.ContactOff, &contactDefault, &theme.ShowArticleCounts)
	if errors.Is(err, pgx.ErrNoRows) {
		view.Locale = "en"
		// A workspace without a help center row still has the default its first help center will show.
		err = tx.QueryRow(ctx, `SELECT `+fmt.Sprintf(helpCenterContactDefault, "$1"), workspaceID).Scan(&contactDefault)
	}
	if err != nil {
		return domain.HelpCenterThemeView{}, err
	}
	if contactDefault != nil {
		view.ContactDefault = domain.ContactDefaultLink(*contactDefault)
	}
	theme.HeaderLinks, theme.FooterLinks = domain.ThemeLinksOrNone(theme.HeaderLinks), domain.ThemeLinksOrNone(theme.FooterLinks)
	view.UpdatedAt = domain.UTCOptional(view.UpdatedAt)
	view.Checks, _ = domain.ThemeContrast(view.Colors)
	return view, nil
}

// CheckHelpCenterThemeMedia, for help center helpCenterID ("" the primary one), refuses a logo or favicon that is not an image of the workspace's library,
// or that is in its trash without being the one the same field already names, with a
// domain.ThemeError media_not_found. It changes nothing.
func (s *Store) CheckHelpCenterThemeMedia(ctx context.Context, workspaceID, helpCenterID string, theme domain.HelpCenterTheme) error {
	_, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		target, err := resolveHelpCenter(ctx, tx, workspaceID, helpCenterID, false)
		if err != nil {
			return struct{}{}, err
		}
		_, err = checkThemeMedia(ctx, tx, workspaceID, target, theme, false)
		return struct{}{}, err
	})
	return themeStoreError("check help center theme", err)
}

// checkThemeMedia reads each library item the theme names and refuses one that is missing (in this
// workspace), not an image, or in the trash. An item in the trash is accepted in the field that
// already names it, so the theme read and sent back whole still saves after its logo was trashed; a
// trashed item named anew is refused. When saving, the help center row is locked first (FOR UPDATE)
// and each item FOR SHARE, so the purge, which skips locked items and checks again, never deletes
// one the save is about to name. It returns the ids the help center names before the save.
func checkThemeMedia(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string, theme domain.HelpCenterTheme, saving bool) ([]string, error) {
	itemLock, centerLock := "", ""
	if saving {
		itemLock, centerLock = " FOR SHARE", " FOR UPDATE"
	}
	var storedLogo, storedFavicon *string
	err := tx.QueryRow(ctx, `SELECT logo_media_id::text, favicon_media_id::text FROM help_centers WHERE workspace_id=$1 AND id=NULLIF($2,'')::uuid`+centerLock,
		workspaceID, helpCenterID).Scan(&storedLogo, &storedFavicon)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	var previous []string
	for _, id := range []*string{storedLogo, storedFavicon} {
		if id != nil {
			previous = append(previous, *id)
		}
	}
	fields := map[string]string{}
	for _, item := range []struct {
		field  string
		id     *string
		stored *string
	}{{"logo_media_id", theme.LogoMediaID, storedLogo}, {"favicon_media_id", theme.FaviconMediaID, storedFavicon}} {
		if item.id == nil {
			continue
		}
		var kind string
		var trashed bool
		err := tx.QueryRow(ctx, `SELECT kind, deleted_at IS NOT NULL FROM kb_media WHERE workspace_id=$1 AND id=$2`+itemLock, workspaceID, *item.id).Scan(&kind, &trashed)
		found := !errors.Is(err, pgx.ErrNoRows)
		if found && err != nil {
			return nil, err
		}
		if problem := themeMediaProblem(found, kind == domain.KBMediaImage, trashed, item.stored, *item.id); problem != "" {
			fields[item.field] = problem
		}
	}
	if len(fields) > 0 {
		return nil, &domain.ThemeError{Code: "media_not_found", Fields: fields}
	}
	return previous, nil
}

// themeMediaProblem is why a theme field may not name the library item id ("" when it may): found in
// this workspace's library, an image, in the trash; stored is the id the field names before the save.
func themeMediaProblem(found, image, trashed bool, stored *string, id string) string {
	switch {
	case !found:
		return "No image with this id in the media library."
	case !image:
		return "This item is a video; choose an image."
	case trashed && (stored == nil || !strings.EqualFold(*stored, id)):
		return "This image is in the trash of the media library; restore it first."
	}
	return ""
}

// PutHelpCenterTheme replaces the brand of the primary help center (PutHelpCenterThemeIn).
func (s *Store) PutHelpCenterTheme(ctx context.Context, workspaceID string, theme domain.HelpCenterTheme) (domain.HelpCenterThemeView, error) {
	return s.PutHelpCenterThemeIn(ctx, workspaceID, "", theme)
}

// PutHelpCenterThemeIn replaces the brand of help center helpCenterID ("" the primary one), except the
// fields theme.Kept names, which keep what is saved, after
// domain.CheckTheme and the media check; the caller has checked the custom CSS
// (helpcenter.CheckCustomCSS), and the column bounds its size. The logo and favicon are marked kept and
// locked FOR SHARE until the save commits, so the purge, which skips locked rows and checks again,
// never deletes one the theme is about to name. A save bumps content_version, since every page shows
// the theme.
func (s *Store) PutHelpCenterThemeIn(ctx context.Context, workspaceID, helpCenterID string, theme domain.HelpCenterTheme) (domain.HelpCenterThemeView, error) {
	cleaned, _, err := domain.CheckTheme(theme)
	if err != nil {
		return domain.HelpCenterThemeView{}, err
	}
	view, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.HelpCenterThemeView, error) {
		target, err := resolveHelpCenter(ctx, tx, workspaceID, helpCenterID, true)
		if err != nil {
			return domain.HelpCenterThemeView{}, err
		}
		previous, err := checkThemeMedia(ctx, tx, workspaceID, target, cleaned, true)
		if err != nil {
			return domain.HelpCenterThemeView{}, err
		}
		colors, kept := cleaned.Colors, cleaned.Kept
		// A field the call left out (cleaned.Kept) keeps what is saved, in the row locked above.
		if _, err := tx.Exec(ctx, `UPDATE help_centers SET (`+helpCenterThemeColumns+`, updated_at)
			= ($3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,
				CASE WHEN $19 THEN home_label ELSE $20 END, CASE WHEN $21 THEN solutions_label ELSE $22 END, clock_timestamp()),
				contact_off = CASE WHEN $23 THEN contact_off ELSE $24 END,
				show_article_counts = `+keptOrChanged("show_article_counts", "$25", "$26")+`
			WHERE workspace_id=$1 AND id=$2`,
			workspaceID, target, cleaned.LogoMediaID, cleaned.FaviconMediaID, cleaned.LogoAlt, cleaned.LinkbackURL, cleaned.ContactURL, cleaned.ContactPhone,
			colors.Primary, colors.Header, colors.HeaderText, colors.Background, colors.Text, colors.Link, colors.Footer,
			cleaned.BodyFont, cleaned.HeadingFont, cleaned.CustomCSS,
			kept.HomeLabel, cleaned.HomeLabel, kept.SolutionsLabel, cleaned.SolutionsLabel,
			kept.ContactOff, cleaned.ContactOff, kept.ShowArticleCounts, cleaned.ShowArticleCounts); err != nil {
			return domain.HelpCenterThemeView{}, err
		}
		if err := putHelpCenterLinks(ctx, tx, workspaceID, target, cleaned); err != nil {
			return domain.HelpCenterThemeView{}, err
		}
		if err := bumpKB(ctx, tx, workspaceID); err != nil {
			return domain.HelpCenterThemeView{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE kb_media SET kept=true, updated_at=clock_timestamp() WHERE workspace_id=$1 AND id IN ($2::uuid,$3::uuid) AND NOT kept`,
			workspaceID, cleaned.LogoMediaID, cleaned.FaviconMediaID); err != nil {
			return domain.HelpCenterThemeView{}, err
		}
		// An image no help center shows in either field any more is kept no more, so "Remove unused"
		// and the purge treat it like any other image no article uses.
		if _, err := tx.Exec(ctx, `UPDATE kb_media m SET kept=false, updated_at=clock_timestamp()
			WHERE m.workspace_id=$1 AND m.id=ANY($2::uuid[]) AND m.kept AND NOT `+kbMediaNamedByHelpCenter, workspaceID, previous); err != nil {
			return domain.HelpCenterThemeView{}, err
		}
		return readHelpCenterTheme(ctx, tx, workspaceID, target)
	})
	if err != nil {
		return domain.HelpCenterThemeView{}, themeStoreError("put help center theme", err)
	}
	return view, nil
}

// themeStoreError passes a ThemeError and domain.ErrHelpCenterNotFound through as it is and wraps anything else.
func themeStoreError(what string, err error) error {
	var invalid *domain.ThemeError
	if err == nil || errors.As(err, &invalid) || errors.Is(err, domain.ErrHelpCenterNotFound) {
		return err
	}
	return fmt.Errorf("%s: %w", what, err)
}
