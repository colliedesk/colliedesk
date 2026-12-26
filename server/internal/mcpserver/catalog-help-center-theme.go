package mcpserver

import "net/http"

const (
	// One link of the header or footer; the input and the answer share it.
	themeLinkSchema       = `{"type":"object","additionalProperties":false,"required":["label","url"],"properties":{"label":{"type":"string","minLength":1,"maxLength":40},"url":{"type":"string","maxLength":2000}}}`
	themeSocialURL        = `{"type":["string","null"],"maxLength":2000}`
	themeSocialProperties = `{"x":` + themeSocialURL + `,"linkedin":` + themeSocialURL + `,"facebook":` + themeSocialURL +
		`,"youtube":` + themeSocialURL + `,"github":` + themeSocialURL + `,"instagram":` + themeSocialURL + `}`
	themeLinkFields = `"header_links":{"type":["array","null"],"maxItems":5,"items":` + themeLinkSchema + `,"description":"After Home and Solutions: label (shown as written in every language) and https url. Left out: unchanged; null or []: none."},` +
		`"footer_links":{"type":["array","null"],"maxItems":10,"items":` + themeLinkSchema + `,"description":"In the footer row, like header_links."},` +
		`"social_links":{"type":["object","null"],"additionalProperties":false,"properties":` + themeSocialProperties + `,"description":"Footer icons: one https address per network, on its own host (X: x.com or twitter.com). Left out: unchanged; null: none."}`

	themeColorSchema = `{"type":["string","null"],"pattern":"^#[0-9a-fA-F]{6}$"}`
	themeFontSchema  = `{"type":["string","null"],"enum":["system-sans","humanist-sans","geometric-sans","classic-serif","transitional-serif","rounded-sans","mono",null]}`
	themeColors      = `"colors":{"type":"object","additionalProperties":false,"description":"Each #rrggbb or null for the default; any color set makes the pages light only.","properties":{` +
		`"primary":` + themeColorSchema + `,"header":` + themeColorSchema + `,"header_text":` + themeColorSchema + `,"background":` + themeColorSchema + `,` +
		`"text":` + themeColorSchema + `,"link":` + themeColorSchema + `,"footer":` + themeColorSchema + `}}`

	// The update replaces the whole theme, so it must say which custom CSS to keep (null or "" for none):
	// a call written before the field existed would otherwise remove it.
	themeInputSchema = `{"type":"object","additionalProperties":false,"required":["custom_css"],"properties":{` + themeInputProperties + `}}`
	// The check takes the theme and, to render a page with it, preview.
	themeCheckInputSchema = `{"type":"object","additionalProperties":false,"properties":{` + themeInputProperties +
		`,"preview":{"type":"string","enum":["home","article"],"description":"Also render this page of the help center with the theme, as the settings card shows it: html is a whole document with its own policy, the help center style sheet linked under /help/_/, the brand inline and no script."}}}`
	themeInputProperties = helpCenterIDProperty + `,"logo_media_id":{"type":["string","null"],"description":"An image of the media library (colliedesk_kb_media_list), outside its trash unless it is the logo the theme already has."},` +
		`"favicon_media_id":{"type":["string","null"],"description":"An image of the media library for the browser tab."},` +
		`"logo_alt":{"type":["string","null"],"maxLength":200,"description":"What the logo says, for screen readers; empty uses the title."},` +
		`"linkback_url":{"type":["string","null"],"maxLength":2000,"description":"Your website, absolute http or https."},` +
		`"contact_url":{"type":["string","null"],"maxLength":2000,"description":"An https address, or mailto: and one plain email address (no name, no ?subject= or ?bcc=, no %-encoding)."},` +
		`"contact_phone":{"type":["string","null"],"maxLength":40,"description":"Digits, spaces and + - ( )."},` +
		`"contact_off":{"type":["boolean","null"],"description":"Left out: unchanged. True: no page shows a contact link, whatever contact_url says; null or false: contact_url, else contact_default."},` +
		themeColors + `,"body_font":` + themeFontSchema + `,"heading_font":` + themeFontSchema +
		`,"custom_css":{"type":["string","null"],"description":"CSS served after the colors and fonts on every public page; empty or null is none. Required by the update, which would otherwise remove it. ` +
		`At most 32,768 bytes of UTF-8 (a character outside ASCII takes 2 to 4), stored and served exactly as sent. ` +
		`Refused with its line and column when it could load anything or leave its style sheet: url() and image functions, expression(), the properties behavior and -moz-binding, ` +
		`at-rules other than @media, @supports, @keyframes, @layer and @container, a backslash outside quotes, </, <!--, a control character other than tab and line ends, ` +
		`unbalanced brackets, unclosed strings or comments. The contrast checks do not cover it."}` +
		`,"home_label":` + themeLabelSchema + `,"solutions_label":` + themeLabelSchema + `,` + themeLinkFields +
		`,"show_article_counts":{"type":["boolean","null"],"description":"Left out: unchanged. True: home and Solutions show each topic's number of published articles and home cards end with View all N; null or false: off."}`
	// A tab label left out keeps what is saved, unlike the older fields.
	themeLabelSchema = `{"type":["string","null"],"maxLength":40,"description":"The header's tab on the primary language's pages, 1 to 40 characters; left out keeps it, null or \"\" shows tab_defaults."}`

	themeCheckSchema = `{"type":"object","required":["pair","field","foreground","background","ratio","required","passes","suggestion"],"properties":{` +
		`"pair":{"type":"string"},"field":{"type":"string"},"foreground":{"type":"string"},"background":{"type":"string"},` +
		`"ratio":{"type":"number"},"required":{"type":"number"},"passes":{"type":"boolean"},"suggestion":{"type":["string","null"]}}}`

	themeSchema = `{"type":"object","required":["colors","content_version","checks"],"properties":{` +
		`"logo_media_id":{"type":["string","null"]},"favicon_media_id":{"type":["string","null"]},"logo_alt":{"type":"string"},` +
		`"linkback_url":{"type":["string","null"]},"contact_url":{"type":["string","null"]},"contact_phone":{"type":["string","null"]},` +
		`"contact_off":{"type":"boolean"},"contact_default":{"type":["string","null"],"description":"Read only: mailto: the default email channel's support address, the link shown while contact_url is null."},` +
		themeColors + `,"body_font":` + themeFontSchema + `,"heading_font":` + themeFontSchema + `,"custom_css":{"type":"string"},` +
		`"home_label":{"type":["string","null"]},"solutions_label":{"type":["string","null"]},` +
		`"tab_defaults":{"type":"object","properties":{"home":{"type":"string"},"solutions":{"type":"string"}}},` +
		`"header_links":{"type":"array","items":{"type":"object"}},"footer_links":{"type":"array","items":{"type":"object"}},"social_links":{"type":"object"},` +
		`"content_version":{"type":"integer"},"updated_at":{"type":["string","null"]},"checks":{"type":"array","items":` + themeCheckSchema + `},` +
		`"show_article_counts":{"type":"boolean"}}}`

	themeContrastRule = `Every color pair must meet WCAG AA: 4.5:1 for text, links, header text, button text on the primary color and footer text, 3:1 for the primary color against the background. `
)

func helpCenterThemeGetSpec() Spec {
	return Spec{
		Name:  "colliedesk_help_center_theme_get",
		Title: "Read the help center's brand",
		Description: `Return the brand of the public help center: logo and favicon (media library ids), logo text, website and contact links, colors, fonts, custom CSS, the header's Home and Solutions labels and the header, footer and social links, ` +
			`with the contrast of every color pair (checks). A null color or font is the default look; a null label shows tab_defaults, the words of the primary language.`,
		REST:   []string{"GET /api/v1/help-center/theme"},
		Input:  helpCenterOnlyInput,
		Output: `{"type":"object","required":["theme"],"properties":{"theme":` + themeSchema + `}}`,
		run:    helpCenterThemeGet,
	}
}

func helpCenterThemeCheckSpec() Spec {
	return Spec{
		Name:  "colliedesk_help_center_theme_check",
		Title: "Check a help center brand without saving it",
		Description: `Check a candidate brand the way colliedesk_help_center_theme_update would, and save nothing. ` + themeContrastRule +
			`ok is false when a pair fails; fields then says, per color, its ratio and the nearest color that passes. A field of the wrong shape or a logo that is not a library image is an error. ` +
			`With preview (home or article), html also holds that page of the help center rendered with the theme from its published articles, the way the settings card shows it.`,
		REST:   []string{"POST /api/v1/help-center/theme/check", "POST /api/v1/help-center/theme/preview"},
		Input:  themeCheckInputSchema,
		Output: `{"type":"object","required":["ok","checks","fields"],"properties":{"ok":{"type":"boolean"},"checks":{"type":"array","items":` + themeCheckSchema + `},"fields":{"type":"object","additionalProperties":{"type":"string"}},"html":{"type":"string"}}}`,
		run:    helpCenterThemeCheck,
	}
}

func helpCenterThemeUpdateSpec() Spec {
	return Spec{
		Name:  "colliedesk_help_center_theme_update",
		Title: "Set the help center's brand",
		Description: `Replace the brand of the public help center: a field left out or null goes back to its default, so read it first with colliedesk_help_center_theme_get and send the whole theme; ` +
			`header_links, footer_links and social_links left out keep what is saved too. ` +
			`home_label and solutions_label left out keep what is saved; they show on the primary language's pages, other languages keep their translation. ` +
			themeContrastRule + `A failing pair is refused with the nearest passing color; colliedesk_help_center_theme_check tries a theme first. ` +
			`The logo and favicon must be images of the media library outside its trash; one the theme already has may stay while it is in the trash, so sending the theme back whole still saves. They are kept while the help center names them and kept no more once it names another. Fonts are the reader's own system fonts, except that the serif ones start with Noto Serif, which the help center serves. ` +
			`Custom CSS follows the theme on every page; one that could load anything is refused with its line and column. custom_css is required: send the CSS to keep, or null or "" to clear it. ` +
			`contact_off left out keeps what is saved; true hides the contact link on every page. ` +
			`show_article_counts left out keeps what is saved. ` +
			`It changes every public page, so it needs kb_articles:publish as well as help_center:update. ` +
			`It is safe to repeat.`,
		Idempotent: true,
		REST:       []string{"PUT /api/v1/help-center/theme"},
		Input:      themeInputSchema,
		Output:     `{"type":"object","required":["theme"],"properties":{"theme":` + themeSchema + `}}`,
		run:        helpCenterThemeUpdate,
	}
}

func helpCenterThemeGet(c *call, arguments map[string]any) (any, error) {
	path, _ := c.atHelpCenter("/api/v1/help-center/theme", arguments)
	var theme map[string]any
	if err := c.get(path, nil, &theme); err != nil {
		return nil, err
	}
	return map[string]any{"theme": theme}, nil
}

func helpCenterThemeCheck(c *call, arguments map[string]any) (any, error) {
	var checked map[string]any
	if page, ok := arguments["preview"]; ok {
		path, candidate := c.atHelpCenter("/api/v1/help-center/theme/preview", arguments)
		theme := make(map[string]any, len(candidate))
		for field, value := range candidate {
			if field != "preview" {
				theme[field] = value
			}
		}
		if err := c.send(http.MethodPost, path, map[string]any{"page": page, "theme": theme}, &checked); err != nil {
			return nil, err
		}
		return checked, nil
	}
	path, theme := c.atHelpCenter("/api/v1/help-center/theme/check", arguments)
	if err := c.send(http.MethodPost, path, theme, &checked); err != nil {
		return nil, err
	}
	return checked, nil
}

func helpCenterThemeUpdate(c *call, arguments map[string]any) (any, error) {
	var theme map[string]any
	path, body := c.atHelpCenter("/api/v1/help-center/theme", arguments)
	if err := c.send(http.MethodPut, path, body, &theme); err != nil {
		return nil, err
	}
	return map[string]any{"theme": theme}, nil
}
