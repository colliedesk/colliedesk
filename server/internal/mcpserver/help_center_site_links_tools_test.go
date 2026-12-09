package mcpserver_test

import (
	"strings"
	"testing"
)

// An agent sets the header, footer and social links in one update and reads them back; the whole theme
// read and sent back saves as it is, a later update leaving the links out keeps them, and a bad link
// is refused with the field to fix.
func TestHelpCenterThemeToolsSetTheSiteLinks(t *testing.T) {
	e := newEnv(t)
	w := e.newWorkspace("Links Tools Desk", "admin@links-tools.example.com")
	admin := e.connect(w.adminTier, "")
	saved := e.ok(admin, "colliedesk_help_center_theme_update", map[string]any{"custom_css": "",
		"header_links": []any{map[string]any{"label": "Pricing", "url": "https://acme.example/pricing"}},
		"footer_links": []any{map[string]any{"label": "Blog", "url": "https://acme.example/blog"}},
		"social_links": map[string]any{"x": "https://x.com/acme"}})
	if at(t, saved, "theme", "header_links", 0, "label") != "Pricing" || at(t, saved, "theme", "social_links", "x") != "https://x.com/acme" {
		t.Fatalf("saved = %v", saved)
	}

	theme := at(t, e.ok(admin, "colliedesk_help_center_theme_get", nil), "theme").(map[string]any)
	update := map[string]any{"colors": map[string]any{"primary": "#0b5cad"}}
	for _, field := range []string{"logo_alt", "custom_css", "header_links", "footer_links", "social_links"} {
		update[field] = theme[field]
	}
	e.ok(admin, "colliedesk_help_center_theme_update", update)
	kept := e.ok(admin, "colliedesk_help_center_theme_update", map[string]any{"custom_css": "", "colors": map[string]any{"primary": "#0b5cad"}})
	if at(t, kept, "theme", "footer_links", 0, "url") != "https://acme.example/blog" || at(t, kept, "theme", "social_links", "x") != "https://x.com/acme" {
		t.Fatalf("an update leaving the links out removed them: %v", kept)
	}

	message := e.fails(admin, "colliedesk_help_center_theme_update", map[string]any{"custom_css": "",
		"header_links": []any{map[string]any{"label": "Old", "url": "http://acme.example/"}}, "social_links": map[string]any{"github": "https://gitlab.com/acme"}})
	if !strings.Contains(message, "header_links.0.url") || !strings.Contains(message, "social_links.github") {
		t.Fatalf("refusal = %q", message)
	}
}
