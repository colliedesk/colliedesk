package domain

import (
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Limits of the help center theme.
const (
	MaxThemeLogoAlt = 200
	MaxThemeURL     = 2000
	MaxThemePhone   = 40
	// MaxThemeLabel bounds a label an admin writes for the help center's header (a tab, a link).
	MaxThemeLabel    = 40
	themeInvalidCode = "validation_failed"
)

// ThemeFontStacks are the fonts a help center may use: stacks of fonts already on the reader's
// system, except that the serif stacks start with Noto Serif, which the help center serves itself
// (helpcenter/static/fonts), in the languages it has every letter of: --served-serif in site.css names
// it there and is empty in any other language, so a heading has one typeface.
// system-sans and classic-serif are the default text and heading fonts.
var ThemeFontStacks = map[string]string{
	"system-sans":        `system-ui, -apple-system, "Segoe UI", Roboto, "Noto Sans", "Helvetica Neue", Arial, sans-serif`,
	"humanist-sans":      `Seravek, "Gill Sans Nova", Ubuntu, Calibri, "DejaVu Sans", source-sans-pro, sans-serif`,
	"geometric-sans":     `Avenir, "Avenir Next", Montserrat, Corbel, "URW Gothic", source-sans-pro, sans-serif`,
	"classic-serif":      `var(--served-serif) "Iowan Old Style", "Charter", "Bitstream Charter", "Sitka Text", Cambria, "Palatino Linotype", Georgia, serif`,
	"transitional-serif": `var(--served-serif) Charter, "Bitstream Charter", "Sitka Text", Cambria, serif`,
	"rounded-sans":       `ui-rounded, "Hiragino Maru Gothic ProN", Quicksand, Comfortaa, Manjari, "Arial Rounded MT", Calibri, source-sans-pro, sans-serif`,
	"mono":               `ui-monospace, "SFMono-Regular", Menlo, Consolas, "Liberation Mono", monospace`,
}

// ThemeColors are the brand colors as lowercase #rrggbb; nil is the default.
type ThemeColors struct {
	Primary    *string `json:"primary"`
	Header     *string `json:"header"`
	HeaderText *string `json:"header_text"`
	Background *string `json:"background"`
	Text       *string `json:"text"`
	Link       *string `json:"link"`
	Footer     *string `json:"footer"`
}

// fields lists each color with its field name, in the order checks and messages use.
func (c *ThemeColors) fields() []struct {
	name  string
	value **string
} {
	return []struct {
		name  string
		value **string
	}{
		{"colors.primary", &c.Primary}, {"colors.header", &c.Header}, {"colors.header_text", &c.HeaderText},
		{"colors.background", &c.Background}, {"colors.text", &c.Text}, {"colors.link", &c.Link}, {"colors.footer", &c.Footer},
	}
}

// HelpCenterTheme is the brand of a help center. A nil field is the default.
type HelpCenterTheme struct {
	LogoMediaID    *string     `json:"logo_media_id"`
	FaviconMediaID *string     `json:"favicon_media_id"`
	LogoAlt        string      `json:"logo_alt"`
	LinkbackURL    *string     `json:"linkback_url"`
	ContactURL     *string     `json:"contact_url"`
	ContactPhone   *string     `json:"contact_phone"`
	Colors         ThemeColors `json:"colors"`
	BodyFont       *string     `json:"body_font"`
	HeadingFont    *string     `json:"heading_font"`
	// CustomCSS follows the theme on every page, served exactly as saved; "" is none. Its rules are
	// helpcenter.CheckCustomCSS, which every write runs before the store.
	CustomCSS string `json:"custom_css"`
	// HomeLabel and SolutionsLabel replace the header's Home and Solutions on the pages of the help
	// center's primary language; nil is the translated word. Other languages keep their translation.
	HomeLabel      *string `json:"home_label"`
	SolutionsLabel *string `json:"solutions_label"`
	// ContactOff hides the contact link on every page, whatever ContactURL says; the phone number
	// still shows. While it is false and ContactURL is nil, the pages link the support address of the
	// workspace's default email channel (ContactDefaultLink).
	ContactOff bool `json:"contact_off"`
	// HeaderLinks follow Home and Solutions in the header, FooterLinks the footer row, in the order
	// saved; SocialLinks are icons in the footer. Labels show as written in every language.
	HeaderLinks []ThemeLink `json:"header_links"`
	FooterLinks []ThemeLink `json:"footer_links"`
	SocialLinks ThemeSocial `json:"social_links"`
	// ShowArticleCounts shows the number of published articles beside each topic and section on the
	// home cards and the Solutions page, and ends every home card with "View all N". Stored NULL until
	// someone sets it, which reads false: an import turns it on only while it is NULL.
	ShowArticleCounts bool `json:"show_article_counts"`
	// Kept names the fields a save or preview left out: they keep what is saved. Never part of an answer.
	Kept ThemeKept `json:"-"`
}

// ThemeKept marks the theme fields a call left out, which keep the saved value. Only fields added after
// custom_css have one: a call that leaves an older field out sets it back to its default, as it always
// did, while a client written before a newer field (a page loaded earlier, an agent's saved request)
// must not remove what an admin or an import set there. Null or empty still removes.
type ThemeKept struct {
	HomeLabel      bool
	SolutionsLabel bool
	ContactOff     bool
	HeaderLinks    bool
	FooterLinks    bool
	SocialLinks    bool
	// ShowArticleCounts left out keeps what is saved. A value equal to the one in effect (NULL reads
	// false) changes nothing either, so a form or an agent that sends false back for a box it did not
	// touch leaves the column NULL, for an import to turn on.
	ShowArticleCounts bool
}

// HelpCenterThemeView is the theme as the API answers it: with the help center's content version and
// the contrast of every pair it shows.
type HelpCenterThemeView struct {
	HelpCenterTheme
	ContentVersion int64        `json:"content_version"`
	UpdatedAt      *time.Time   `json:"updated_at"`
	Checks         []ThemeCheck `json:"checks"`
	// TabDefaults are the header's words in the help center's primary language (Locale), which its
	// pages show where HomeLabel or SolutionsLabel is null; the API fills them in.
	TabDefaults ThemeTabDefaults `json:"tab_defaults"`
	Locale      string           `json:"-"`
	// ContactDefault is the link the pages show while ContactURL is nil and ContactOff is false: mailto:
	// and the support address of the default email channel; nil when there is none.
	ContactDefault *string `json:"contact_default"`
}

// ThemeTabDefaults are the translated Home and Solutions of a language.
type ThemeTabDefaults struct {
	Home      string `json:"home"`
	Solutions string `json:"solutions"`
}

// ContactDefaultLink is the mailto: link of a default email channel's support address, or nil when
// there is no address or it is not one plain address a contact_url could hold (no ?, % or name), so a
// page never links header fields.
func ContactDefaultLink(address string) *string {
	if address == "" {
		return nil
	}
	link := "mailto:" + address
	if checkThemeURL(link, "mailto") != "" {
		return nil
	}
	return &link
}

// ThemeError is a theme that cannot be saved. Code is validation_failed (shape), media_not_found or
// contrast_too_low; Fields holds one message per field; Checks is set on contrast_too_low.
type ThemeError struct {
	Code   string
	Fields map[string]string
	Checks []ThemeCheck
}

func (e *ThemeError) Error() string { return "help center theme: " + e.Code }

var (
	themeMediaID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	themePhone   = regexp.MustCompile(`^[0-9 +\-()]+$`)
)

// CleanTheme trims the theme, turns empty values into defaults and lowercases colors. It refuses a
// field of the wrong shape with a ThemeError naming every bad field.
func CleanTheme(theme HelpCenterTheme) (HelpCenterTheme, error) {
	fields := map[string]string{}
	clean := func(name string, value **string, check func(string) string) {
		if *value == nil {
			return
		}
		trimmed := strings.TrimSpace(**value)
		if trimmed == "" {
			*value = nil
			return
		}
		if problem := check(trimmed); problem != "" {
			fields[name] = problem
			return
		}
		*value = &trimmed
	}
	mediaID := func(v string) string {
		if !themeMediaID.MatchString(v) {
			return "Send the id of an image of the media library."
		}
		return ""
	}
	clean("logo_media_id", &theme.LogoMediaID, mediaID)
	clean("favicon_media_id", &theme.FaviconMediaID, mediaID)
	theme.LogoAlt = strings.TrimSpace(theme.LogoAlt)
	if utf8.RuneCountInString(theme.LogoAlt) > MaxThemeLogoAlt {
		fields["logo_alt"] = "The logo's text holds at most 200 characters."
	}
	clean("linkback_url", &theme.LinkbackURL, func(v string) string { return checkThemeURL(v, "http", "https") })
	clean("contact_url", &theme.ContactURL, func(v string) string { return checkThemeURL(v, "https", "mailto") })
	clean("contact_phone", &theme.ContactPhone, func(v string) string {
		if utf8.RuneCountInString(v) > MaxThemePhone || !themePhone.MatchString(v) || strings.IndexFunc(v, func(r rune) bool { return r >= '0' && r <= '9' }) < 0 {
			return "A phone number holds digits, spaces and + - ( ), at most 40 characters."
		}
		return ""
	})
	for _, item := range theme.Colors.fields() {
		clean(item.name, item.value, func(v string) string {
			if _, ok := ParseHexColor(v); !ok {
				return "A color is written #rrggbb, such as #0b5cad."
			}
			return ""
		})
		if *item.value != nil {
			lower := strings.ToLower(**item.value)
			*item.value = &lower
		}
	}
	font := func(v string) string {
		if _, ok := ThemeFontStacks[v]; !ok {
			return "Choose one of the fonts: system-sans, humanist-sans, geometric-sans, classic-serif, transitional-serif, rounded-sans or mono."
		}
		return ""
	}
	clean("body_font", &theme.BodyFont, font)
	clean("heading_font", &theme.HeadingFont, font)
	label := func(v string) string {
		if utf8.RuneCountInString(v) > MaxThemeLabel || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return "A label holds 1 to 40 characters, with no control characters."
		}
		return ""
	}
	clean("home_label", &theme.HomeLabel, label)
	clean("solutions_label", &theme.SolutionsLabel, label)
	cleanThemeLinks(&theme, fields)
	// Custom CSS is kept as written, so what is served is what the admin sees; only blank is none.
	if strings.TrimSpace(theme.CustomCSS) == "" {
		theme.CustomCSS = ""
	}
	if len(fields) > 0 {
		return HelpCenterTheme{}, &ThemeError{Code: themeInvalidCode, Fields: fields}
	}
	return theme, nil
}

// checkThemeURL accepts an absolute address of one of the schemes: a host for http and https, an
// email address for mailto.
func checkThemeURL(value string, schemes ...string) string {
	want := "an absolute " + strings.Join(schemes, " or ") + " address"
	if utf8.RuneCountInString(value) > MaxThemeURL {
		return "An address holds at most 2,000 characters."
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return "Send " + want + "."
	}
	scheme := strings.ToLower(parsed.Scheme)
	allowed := false
	for _, s := range schemes {
		allowed = allowed || scheme == s
	}
	switch {
	case !allowed:
		return "Send " + want + "."
	case scheme == "mailto":
		if !plainMailAddress(parsed) {
			return "Write mailto: followed by one plain email address, such as mailto:help@example.com, with no name, ? or %."
		}
	case parsed.Host == "" || parsed.User != nil:
		return "Send " + want + " with a host name and no user name."
	}
	return ""
}

// plainMailAddress is true for a mailto that is one bare addr-spec: no display name or comment, no
// header fields (?bcc= would copy a stranger into every mail) and no fragment. Percent-encoding is
// refused rather than decoded, so the stored address is exactly the one shown and linked.
func plainMailAddress(parsed *url.URL) bool {
	address := parsed.Opaque
	if address == "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || strings.ContainsAny(address, "%,; <>()") {
		return false
	}
	found, err := mail.ParseAddress(address)
	return err == nil && found.Name == "" && found.Address == address
}
