package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
)

// themeFields are the fields a theme call takes; an agent request carrying any other is refused
// before it is stored (settingsFields).
var themeFields = []string{"logo_media_id", "favicon_media_id", "logo_alt", "linkback_url", "contact_url", "contact_phone", "colors", "body_font", "heading_font", "custom_css",
	"home_label", "solutions_label", "contact_off", "header_links", "footer_links", "social_links", "show_article_counts"}

// themeColorFields are the keys of the theme's colors object (domain.ThemeColors).
var themeColorFields = []string{"primary", "header", "header_text", "background", "text", "link", "footer"}

// themeInput is the body of PUT /help-center/theme and its check. A field left out is the default,
// except custom_css on a save (customCSSRequired) and the fields added after it (sent), which keep what
// is saved (domain.ThemeKept).
type themeInput struct {
	LogoMediaID    *string             `json:"logo_media_id"`
	FaviconMediaID *string             `json:"favicon_media_id"`
	LogoAlt        *string             `json:"logo_alt"`
	LinkbackURL    *string             `json:"linkback_url"`
	ContactURL     *string             `json:"contact_url"`
	ContactPhone   *string             `json:"contact_phone"`
	Colors         *domain.ThemeColors `json:"colors"`
	BodyFont       *string             `json:"body_font"`
	HeadingFont    *string             `json:"heading_font"`
	CustomCSS      sentText            `json:"custom_css"`
	HomeLabel      sent[string]        `json:"home_label"`
	SolutionsLabel sent[string]        `json:"solutions_label"`
	ContactOff     sent[bool]          `json:"contact_off"`
	// Left out keeps what is saved; null or empty removes (domain.ThemeKept).
	HeaderLinks sent[headerLinkList]     `json:"header_links"`
	FooterLinks sent[footerLinkList]     `json:"footer_links"`
	SocialLinks sent[domain.ThemeSocial] `json:"social_links"`
	// Left out keeps what is saved; null or false turns it off (domain.ThemeKept).
	ShowArticleCounts sent[bool] `json:"show_article_counts"`
}

// sent is a field that may be null and knows whether the body named it at all: left out, the theme
// keeps what is saved; null removes it.
type sent[T any] struct {
	Value *T
	Sent  bool
}

func (field *sent[T]) UnmarshalJSON(data []byte) error {
	field.Sent = true
	if string(data) == "null" {
		field.Value = nil
		return nil
	}
	field.Value = new(T)
	// A custom unmarshaler is outside the body decoder's DisallowUnknownFields: refuse them here too.
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(field.Value); err != nil {
		// The body decoder does not say which field a custom unmarshaler refused: the value's type does
		// (themeShapes), so the answer names the field and how to send it.
		return &themeShapeError{value: reflect.TypeOf(field.Value).Elem(), err: err}
	}
	return nil
}

// headerLinkList and footerLinkList are the two lists of links, as types of their own so that a
// refused value says which of the two it was (themeShapes).
type (
	headerLinkList []domain.ThemeLink
	footerLinkList []domain.ThemeLink
)

// themeShapeError is a sent field whose value has the wrong shape: an unknown key, a number for a text.
type themeShapeError struct {
	value reflect.Type
	err   error
}

func (refused *themeShapeError) Error() string { return refused.err.Error() }
func (refused *themeShapeError) Unwrap() error { return refused.err }

// themeShapes say how to send each field whose shape is refused with a line of its own.
var themeShapes = map[reflect.Type]string{
	reflect.TypeFor[headerLinkList]():     "header_links: each link is an object of label and url, both text.",
	reflect.TypeFor[footerLinkList]():     "footer_links: each link is an object of label and url, both text.",
	reflect.TypeFor[domain.ThemeSocial](): "social_links: an object of x, linkedin, facebook, youtube, github and instagram, each an https address or null.",
}

// themeShapeMessage is the themeShapes line for a decode error inside one of those fields, or "".
func themeShapeMessage(err error) string {
	var refused *themeShapeError
	if !errors.As(err, &refused) {
		return ""
	}
	return themeShapes[refused.value]
}

// valueOr is the value sent, or none for null or left out.
func valueOr[T any](field sent[T], none T) T {
	if field.Value == nil {
		return none
	}
	return *field.Value
}

// sentText is a string field that may be null and knows whether the body named it at all.
type sentText struct {
	Value string
	Sent  bool
}

func (text *sentText) UnmarshalJSON(data []byte) error {
	text.Sent = true
	if string(data) == "null" {
		text.Value = ""
		return nil
	}
	return json.Unmarshal(data, &text.Value)
}

// customCSSRequired answers a save without custom_css. A save replaces the whole theme, so a client that
// does not know the field (a web page loaded before it existed, an agent request filed before it) would
// remove the custom CSS without anyone choosing to; it must say what to keep.
const customCSSRequired = "Send custom_css with every save: the custom CSS to keep, or null or an empty string for none."

func (input themeInput) theme() domain.HelpCenterTheme {
	theme := domain.HelpCenterTheme{LogoMediaID: input.LogoMediaID, FaviconMediaID: input.FaviconMediaID,
		LinkbackURL: input.LinkbackURL, ContactURL: input.ContactURL, ContactPhone: input.ContactPhone,
		BodyFont: input.BodyFont, HeadingFont: input.HeadingFont}
	if input.LogoAlt != nil {
		theme.LogoAlt = *input.LogoAlt
	}
	if input.Colors != nil {
		theme.Colors = *input.Colors
	}
	theme.CustomCSS = input.CustomCSS.Value
	theme.HomeLabel, theme.Kept.HomeLabel = input.HomeLabel.Value, !input.HomeLabel.Sent
	theme.SolutionsLabel, theme.Kept.SolutionsLabel = input.SolutionsLabel.Value, !input.SolutionsLabel.Sent
	theme.ContactOff, theme.Kept.ContactOff = input.ContactOff.Value != nil && *input.ContactOff.Value, !input.ContactOff.Sent
	theme.HeaderLinks, theme.Kept.HeaderLinks = valueOr(input.HeaderLinks, headerLinkList{}), !input.HeaderLinks.Sent
	theme.FooterLinks, theme.Kept.FooterLinks = valueOr(input.FooterLinks, footerLinkList{}), !input.FooterLinks.Sent
	theme.SocialLinks, theme.Kept.SocialLinks = valueOr(input.SocialLinks, domain.ThemeSocial{}), !input.SocialLinks.Sent
	theme.ShowArticleCounts, theme.Kept.ShowArticleCounts = valueOr(input.ShowArticleCounts, false), !input.ShowArticleCounts.Sent
	return theme
}

// cleanTheme is domain.CleanTheme and the custom CSS check, which every call taking a theme runs: a
// refused text never reaches the store or a preview's <style> element.
func cleanTheme(theme domain.HelpCenterTheme) (domain.HelpCenterTheme, error) {
	cleaned, err := domain.CleanTheme(theme)
	if err != nil {
		return domain.HelpCenterTheme{}, err
	}
	if err := helpcenter.CheckCustomCSS(cleaned.CustomCSS); err != nil {
		return domain.HelpCenterTheme{}, &domain.ThemeError{Code: "custom_css_refused", Fields: map[string]string{"custom_css": err.Error()}}
	}
	return cleaned, nil
}

func decodeTheme(response http.ResponseWriter, request *http.Request) (themeInput, bool) {
	var input themeInput
	if err := decodeJSON(request, &input); err != nil {
		if message := themeShapeMessage(err); message != "" {
			writeError(response, http.StatusBadRequest, "invalid_request", message)
			return themeInput{}, false
		}
		writeError(response, http.StatusBadRequest, "invalid_request", "Send the theme as a JSON object with only these fields: "+strings.Join(themeFields, ", ")+".")
		return themeInput{}, false
	}
	return input, true
}

// writeThemeError answers a domain.ThemeError with 422, its fields and, on contrast_too_low, every check.
func writeThemeError(response http.ResponseWriter, err error) {
	var invalid *domain.ThemeError
	if !errors.As(err, &invalid) {
		writeStoreError(response, err)
		return
	}
	message := "Check the highlighted fields. Nothing was saved."
	switch invalid.Code {
	case "media_not_found":
		message = "The logo and favicon must be images of the media library, outside its trash. Nothing was saved."
	case "custom_css_refused":
		message = "The custom CSS was refused: " + invalid.Fields["custom_css"] + ". Nothing was saved."
	case "contrast_too_low":
		var lines []string
		for _, field := range slices.Sorted(maps.Keys(invalid.Fields)) {
			lines = append(lines, invalid.Fields[field])
		}
		message = strings.Join(lines, " ") + " Nothing was saved."
	}
	body := map[string]any{"code": invalid.Code, "message": message, "fields": invalid.Fields}
	if invalid.Checks != nil {
		body["checks"] = invalid.Checks
	}
	writeJSON(response, http.StatusUnprocessableEntity, map[string]any{"error": errorBody(response, body)})
}

func (a *API) getHelpCenterTheme(response http.ResponseWriter, request *http.Request) {
	helpCenterID, ok := helpCenterIDOf(response, request)
	if !ok {
		return
	}
	view, err := a.store.GetHelpCenterThemeIn(request.Context(), principal(request).Workspace.ID, helpCenterID)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, withTabDefaults(view))
}

func (a *API) putHelpCenterTheme(response http.ResponseWriter, request *http.Request) {
	helpCenterID, ok := helpCenterIDOf(response, request)
	if !ok {
		return
	}
	input, ok := decodeTheme(response, request)
	if !ok {
		return
	}
	if !input.CustomCSS.Sent {
		writeThemeError(response, &domain.ThemeError{Code: "validation_failed", Fields: map[string]string{"custom_css": customCSSRequired}})
		return
	}
	cleaned, err := cleanTheme(input.theme())
	if err != nil {
		writeThemeError(response, err)
		return
	}
	// The theme changes every public page, so settings access alone cannot publish it.
	if a.refuseUnlessHeld(response, request, principal(request), auth.PermKBArticlesPublish, nil) {
		return
	}
	view, err := a.store.PutHelpCenterThemeIn(request.Context(), principal(request).Workspace.ID, helpCenterID, cleaned)
	if err != nil {
		writeThemeError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, withTabDefaults(view))
}

// checkHelpCenterTheme runs the checks of a save and stores nothing. Contrast is an answer here, not
// an error, so an editor can show every pair while a person picks colors.
func (a *API) checkHelpCenterTheme(response http.ResponseWriter, request *http.Request) {
	helpCenterID, ok := helpCenterIDOf(response, request)
	if !ok {
		return
	}
	input, ok := decodeTheme(response, request)
	if !ok {
		return
	}
	cleaned, err := cleanTheme(input.theme())
	if err == nil {
		err = a.store.CheckHelpCenterThemeMedia(request.Context(), principal(request).Workspace.ID, helpCenterID, cleaned)
	}
	if err != nil {
		writeThemeError(response, err)
		return
	}
	checks, fields := domain.ThemeContrast(cleaned.Colors)
	writeJSON(response, http.StatusOK, map[string]any{"ok": len(fields) == 0, "checks": checks, "fields": fields})
}

// previewHelpCenterTheme renders a page of the help center with a candidate theme and saves nothing.
// Each person's previews count against the help center's page budget, so an editor left typing cannot
// load the server; a body the server cannot read counts too.
func (a *API) previewHelpCenterTheme(response http.ResponseWriter, request *http.Request) {
	helpCenterID, ok := helpCenterIDOf(response, request)
	if !ok {
		return
	}
	who := principal(request)
	if allowed, wait := a.helpCenterPages.allow("preview "+who.Workspace.ID+" "+who.Agent.ID, a.now()); !allowed {
		response.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(response, http.StatusTooManyRequests, "too_many_requests", "Too many previews in the last minute; try again in a moment.")
		return
	}
	var input struct {
		Page  string     `json:"page"`
		Theme themeInput `json:"theme"`
	}
	if err := decodeJSON(request, &input); err != nil {
		if message := themeShapeMessage(err); message != "" {
			writeError(response, http.StatusBadRequest, "invalid_request", message)
			return
		}
		writeError(response, http.StatusBadRequest, "invalid_request", "Send page (home or article) and theme, with only the theme's fields: "+strings.Join(themeFields, ", ")+".")
		return
	}
	if input.Page != helpcenter.PreviewHome && input.Page != helpcenter.PreviewArticle {
		writeThemeError(response, &domain.ThemeError{Code: "validation_failed", Fields: map[string]string{"page": "Choose home or article."}})
		return
	}
	cleaned, err := cleanTheme(input.Theme.theme())
	if err != nil {
		writeThemeError(response, err)
		return
	}
	// The logo and favicon are checked in the preview's own transaction.
	html, err := a.helpCenter.Preview(request.Context(), who.Workspace.ID, helpCenterID, cleaned, input.Page)
	if err != nil {
		writeThemeError(response, err)
		return
	}
	checks, fields := domain.ThemeContrast(cleaned.Colors)
	writeJSON(response, http.StatusOK, map[string]any{"html": string(html), "ok": len(fields) == 0, "checks": checks, "fields": fields})
}

// withTabDefaults fills in the words the header shows where the theme sets no label: the help center's
// own Home and Solutions in its primary language.
func withTabDefaults(view domain.HelpCenterThemeView) domain.HelpCenterThemeView {
	view.TabDefaults.Home, view.TabDefaults.Solutions = helpcenter.TabLabels(view.Locale)
	return view
}
