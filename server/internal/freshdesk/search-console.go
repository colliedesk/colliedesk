package freshdesk

import (
	"context"
	"fmt"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

// The old portal's public home page carries the team's Search Console and Bing Webmaster Tools tokens
// in its head. The import copies them into the help center's settings, so the new help center stays
// verified when the DNS switches (docs/internals/freshdesk-import.md, "Old help center home page").
// The page is read once for every part of the import that uses it (portal-home.go).

// What became of a token: it was set, the workspace had one, the old head had none, or it has a shape
// the help center would not serve.
const (
	TokenCarried    = "carried"
	TokenAlreadySet = "already_set"
	TokenNotFound   = "not_found"
	TokenInvalid    = "invalid"
)

// SearchConsoleReport is the report's section on the tokens of the old portal. Its status is its own
// (OK, or UNVERIFIED when the page could not be read); tokens are not data, so it never changes the
// import's status. The tokens themselves are not printed.
type SearchConsoleReport struct {
	Status string `json:"status"`
	// Source is the host whose home page was read.
	Source string   `json:"source"`
	Google string   `json:"google"`
	Bing   string   `json:"bing"`
	Detail []string `json:"detail"`
}

// carryOverSearchConsole copies the old portal's tokens into the help center's settings where the
// workspace has none, and builds the report's section. A page that cannot be read is a section with
// the reason, never an error of the import.
func (r *run) carryOverSearchConsole(ctx context.Context, page portalPage, readErr error) error {
	section := &SearchConsoleReport{Status: StatusOK, Source: r.client.base.Host, Google: TokenNotFound, Bing: TokenNotFound, Detail: []string{}}
	r.searchConsole = section
	if readErr != nil {
		section.Status = StatusUnverified
		section.Detail = append(section.Detail, readErr.Error()+", so its Search Console tokens were not read. Add them in Settings -> Help center -> Search Console.")
		return nil
	}
	google, bing := page.Google, page.Bing
	// A token the help center would refuse to serve is reported and left out.
	for _, token := range []struct {
		value *string
		state *string
		name  string
	}{{&google, &section.Google, "Google"}, {&bing, &section.Bing, "Bing"}} {
		if *token.value != "" && !domain.ValidSearchConsoleToken(*token.value) {
			*token.value, *token.state = "", TokenInvalid
			section.Detail = append(section.Detail, fmt.Sprintf("The %s verification tag of the old help center is not a token the help center can serve (16 to 100 letters, digits, - or _), so it was left out.", token.name))
		}
	}
	var setGoogle, setBing bool
	err := r.db.InWorkspace(ctx, r.workspaceID, func(tx pgx.Tx) (err error) {
		setGoogle, setBing, err = store.CarryOverSearchConsole(ctx, tx, r.workspaceID, google, bing)
		return err
	})
	if err != nil {
		return fmt.Errorf("carry over search console tokens: %w", err)
	}
	for _, token := range []struct {
		value string
		set   bool
		state *string
	}{{google, setGoogle, &section.Google}, {bing, setBing, &section.Bing}} {
		switch {
		case token.set:
			*token.state = TokenCarried
		case token.value != "":
			*token.state = TokenAlreadySet
		}
	}
	return nil
}

func writeSearchConsole(b *strings.Builder, s *SearchConsoleReport) {
	if s == nil {
		return
	}
	fmt.Fprintf(b, "\n## Search Console: %s\n\n", s.Status)
	fmt.Fprintf(b, "Read from the old help center's home page on %s.\n", s.Source)
	fmt.Fprintf(b, "- Google: %s\n- Bing: %s\n", tokenSentence(s.Google), tokenSentence(s.Bing))
	for _, detail := range s.Detail {
		fmt.Fprintf(b, "- %s\n", detail)
	}
}

func tokenSentence(state string) string {
	switch state {
	case TokenCarried:
		return "carried over to the help center's settings"
	case TokenAlreadySet:
		return "the help center already has one, so it was kept"
	case TokenInvalid:
		return "found, but not a token the help center can serve"
	}
	return "no verification tag in the old help center's head"
}
