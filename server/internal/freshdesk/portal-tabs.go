package freshdesk

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// The old portal's tab bar names its Home and Solutions pages; a team that renamed them ("Start",
// "Knowledge base") keeps its words in the new help center's header. The Tickets tab becomes the help
// center's request form (portal-request-form.go); a tab whose page Colliedesk does not have (Forums) is
// listed, not copied.

// What became of a tab of the old portal.
const (
	TabCarried       = "carried"
	TabAlreadySet    = "already_set"
	TabSameAsDefault = "same_as_default"
	TabNotFound      = "not_found"
	TabNotCopied     = "not_copied"
)

// PortalTabsReport says what became of the old portal's Home and Solutions tabs. A label that is the
// help center's own word for the tab in its primary language is not stored, so other languages keep
// their translation.
type PortalTabsReport struct {
	Home      string `json:"home"`
	Solutions string `json:"solutions"`
	// HomeLabel and SolutionsLabel are the labels carried over, set only when the state is carried.
	HomeLabel      string `json:"home_label,omitempty"`
	SolutionsLabel string `json:"solutions_label,omitempty"`
}

// tabReasons say why a tab of the old portal has no place in the new help center's header; any other
// page of the old portal its header links (sign in, sign up, a profile) has otherPortalPage.
const otherPortalPage = "Colliedesk has no such page"

var tabReasons = map[string]string{
	"discussions": "Colliedesk has no such page (no community forums)",
}

// portalTabLabel checks a label of the old portal's tab against the help center's rules: the reason it
// cannot be used, or "".
func portalTabLabel(label string) string {
	switch {
	case label == "":
		return "empty label"
	case utf8.RuneCountInString(label) > domain.MaxThemeLabel:
		return fmt.Sprintf("label longer than %d characters", domain.MaxThemeLabel)
	case strings.IndexFunc(label, unicode.IsControl) >= 0:
		return "label with a control character"
	}
	return ""
}

// carryOverTabs sets the help center's Home and Solutions labels from the old portal's header where the
// help center has none, and lists the tabs it has no page for.
func (r *run) carryOverTabs(ctx context.Context, page portalPage, readErr error) error {
	section := r.portalHome
	if readErr != nil {
		return nil
	}
	tabs := &PortalTabsReport{Home: TabNotFound, Solutions: TabNotFound}
	section.Tabs = tabs
	found := map[string]*portalAnchor{}
	for index := range page.Anchors {
		anchor := &page.Anchors[index]
		// A logo or an icon linking home is not the tab: its text would be the image's alt.
		if anchor.Region != portalHeader || anchor.Image {
			continue
		}
		name := r.client.portalPageOf(anchor.Href)
		switch {
		case name == "home" || name == "solutions":
			if found[name] == nil {
				found[name] = anchor
			}
		case name == "tickets":
			// The Tickets tab is the request form's (portal-request-form.go), which reports it.
		case tabReasons[name] != "":
			section.notCopied(anchor.Text, anchor.Href, tabReasons[name])
		case name != "":
			section.notCopied(anchor.Text, anchor.Href, otherPortalPage)
		}
	}
	var home, solutions *string
	for _, tab := range []struct {
		name  string
		state *string
		value **string
	}{{"home", &tabs.Home, &home}, {"solutions", &tabs.Solutions, &solutions}} {
		anchor := found[tab.name]
		if anchor == nil {
			continue
		}
		if reason := portalTabLabel(anchor.Text); reason != "" {
			*tab.state = TabNotCopied
			section.notCopied(anchor.Text, anchor.Href, reason)
			continue
		}
		label := anchor.Text
		*tab.value = &label
	}
	if home == nil && solutions == nil {
		return nil
	}
	var setHome, setSolutions bool
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) error {
		locale, err := store.PrimaryHelpCenterLocale(ctx, tx, r.workspaceID)
		if err != nil {
			return err
		}
		// The help center's own word for the tab is left unset, so it stays translated.
		defaultHome, defaultSolutions := helpcenter.TabLabels(locale)
		for _, tab := range []struct {
			value    **string
			fallback string
			state    *string
		}{{&home, defaultHome, &tabs.Home}, {&solutions, defaultSolutions, &tabs.Solutions}} {
			if *tab.value != nil && strings.EqualFold(**tab.value, tab.fallback) {
				*tab.value, *tab.state = nil, TabSameAsDefault
			}
		}
		setHome, setSolutions, err = store.CarryOverHelpCenterTabs(ctx, tx, r.workspaceID, home, solutions)
		return err
	})
	if err != nil {
		return fmt.Errorf("carry over help center tabs: %w", err)
	}
	for _, tab := range []struct {
		value *string
		set   bool
		state *string
		label *string
	}{{home, setHome, &tabs.Home, &tabs.HomeLabel}, {solutions, setSolutions, &tabs.Solutions, &tabs.SolutionsLabel}} {
		switch {
		case tab.set:
			*tab.state, *tab.label = TabCarried, *tab.value
		case tab.value != nil:
			*tab.state = TabAlreadySet
		}
	}
	return nil
}

func writePortalTabs(b *strings.Builder, tabs *PortalTabsReport) {
	if tabs == nil {
		return
	}
	for _, tab := range []struct{ name, state, label string }{{"Home", tabs.Home, tabs.HomeLabel}, {"Solutions", tabs.Solutions, tabs.SolutionsLabel}} {
		sentence := tabSentence(tab.state)
		// The label is set only when it was carried over, and then names it.
		if tab.label != "" {
			sentence = fmt.Sprintf("%q carried over to Brand (Knowledge base -> Settings -> Brand)", tab.label)
		}
		fmt.Fprintf(b, "- %s tab: %s\n", tab.name, sentence)
	}
}

func tabSentence(state string) string {
	switch state {
	case TabCarried:
		return "its label was carried over to the help center's header"
	case TabAlreadySet:
		return "the help center already has a label of its own, so it was kept"
	case TabSameAsDefault:
		return "its label is the help center's own word, so every language keeps its translation"
	case TabNotCopied:
		return "its label cannot be used (see Not copied)"
	}
	return "not in the old help center's header"
}
