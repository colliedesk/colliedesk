package helpcenter

import (
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// handlePath splits sub, a path below the primary help center's root, into what may be the handle
// of another help center and the path below that one's root: /<handle> or /<handle>/.... A first
// segment the site routes itself or reads as a language is never a handle
// (domain.CheckHelpCenterHandle), so those pages keep their meaning.
func handlePath(sub string) (handle, rest string, ok bool) {
	after, found := strings.CutPrefix(sub, "/")
	if !found {
		return "", "", false
	}
	handle, rest, _ = strings.Cut(after, "/")
	if domain.CheckHelpCenterHandle(handle) != nil {
		return "", "", false
	}
	if rest != "" {
		rest = "/" + rest
	}
	return handle, rest, true
}

// siteAddress is the public address of the help center site (HelpCenterAddress).
func (s *Site) siteAddress(site domain.HelpCenterSite) string {
	return HelpCenterAddress(s.config.Origin, s.config.Domain, site)
}
