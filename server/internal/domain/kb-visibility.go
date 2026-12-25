package domain

import (
	"fmt"
	"slices"
	"strings"
)

// Who can see an article or a collection. An article's effective visibility is the most restrictive of
// its own and that of every live collection it is in, their parents included.
const (
	// KBVisibleEveryone is the help center, help chat and the team.
	KBVisibleEveryone = "everyone"
	// KBVisibleSignedIn is the customers signed in to My requests on the help center, and the team; help
	// chat never uses it.
	KBVisibleSignedIn = "signed_in"
	// KBVisibleHelpChat is help chat, which may quote the article without linking it, and the team.
	KBVisibleHelpChat = "help_chat"
	// KBVisibleAgents is the team only.
	KBVisibleAgents = "agents"
)

// KBVisibilities are the visibilities in the order the app lists them, from everyone to the team only.
// signed_in and help_chat do not compare: each keeps the article from someone the other shows it to.
var KBVisibilities = []string{KBVisibleEveryone, KBVisibleSignedIn, KBVisibleHelpChat, KBVisibleAgents}

// CheckKBVisibility refuses a value that is not one of KBVisibilities.
func CheckKBVisibility(visibility string) error {
	if !slices.Contains(KBVisibilities, visibility) {
		return &InvalidKBError{Message: "visibility is everyone, signed_in (customers signed in to My requests on the help center), " +
			"help_chat (help chat may use it, the help center never shows it) or agents (the team only)."}
	}
	return nil
}

// Restrictions a visibility rank holds, one bit each, as the database's kb_visibility_rank counts them.
const (
	// KBNoPage keeps the article off the help center's pages (help_chat, agents).
	KBNoPage = 1
	// KBNotAnonymous keeps the article from a visitor who did not sign in, and from help chat (signed_in,
	// agents).
	KBNotAnonymous = 2
)

// KBVisibilityRank is the set of restrictions of a visibility: 0 everyone, 1 help_chat, 2 signed_in, 3
// agents. The most restrictive of several is their bitwise OR, so signed_in with help_chat is agents.
// Anything else counts as agents, as the database's kb_visibility_rank does, so a mistake hides an
// article rather than showing it.
func KBVisibilityRank(visibility string) int {
	switch visibility {
	case KBVisibleEveryone:
		return 0
	case KBVisibleHelpChat:
		return KBNoPage
	case KBVisibleSignedIn:
		return KBNotAnonymous
	}
	return KBNoPage | KBNotAnonymous
}

// KBVisibilityName is the visibility of a rank (KBVisibilityRank).
func KBVisibilityName(rank int) string {
	switch rank {
	case 0:
		return KBVisibleEveryone
	case KBNoPage:
		return KBVisibleHelpChat
	case KBNotAnonymous:
		return KBVisibleSignedIn
	}
	return KBVisibleAgents
}

// KBVisibilityRaises reports whether moving from visibility from to visibility to lets someone see what
// from kept from them: to drops a restriction from holds. Between signed_in and help_chat it is true
// both ways.
func KBVisibilityRaises(from, to string) bool {
	return KBVisibilityRank(from)&^KBVisibilityRank(to) != 0
}

// KBNobodySignsIn is the visibility_warning of an article or a collection kept for signed-in customers
// that no help center it is on lets anyone sign in to: Customer requests is off on each of them.
// helpCenters are the names of those help centers.
func KBNobodySignsIn(helpCenters []string) string {
	if len(helpCenters) == 1 {
		return "Nobody can sign in to " + helpCenters[0] + " yet: turn on Customer requests."
	}
	return "None of the help centers that show it let customers sign in yet: turn on Customer requests."
}

// KBVisibilityCollection is the collection that keeps an article more restricted than its own
// visibility, with that collection's own visibility.
type KBVisibilityCollection struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Visibility string `json:"visibility"`
}

// KBVisibilityRaiseError refuses a change that would put published articles where more people see them
// while a collection they are in needs approval and no review approved their text as it is.
type KBVisibilityRaiseError struct {
	ArticleIDs []string
}

func (e *KBVisibilityRaiseError) Error() string {
	noun := "articles"
	if len(e.ArticleIDs) == 1 {
		noun = "article"
	}
	return fmt.Sprintf("%d %s would be shown to more people without an approved review: %s. Send each for review and approve it first.",
		len(e.ArticleIDs), noun, strings.Join(e.ArticleIDs, ", "))
}
