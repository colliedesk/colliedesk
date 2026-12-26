package helpcenter

import (
	"context"
	"net/http"
	"regexp"
)

// customerLinkPath is the page of a customer's email link: a rating request's (/r/<token>) or the feedback
// on a reply AI sent (/f/<token>), whose token is 18 bytes in base64url. No page of a help center has such
// an address: an article, a collection and another help center's pages are further segments below /<handle>.
var customerLinkPath = regexp.MustCompile(`^/[rf]/[A-Za-z0-9_-]{24}$`)

type customerLinkKey struct{}

// CustomerLinkWorkspace is the workspace whose custom domain a request for a customer's link arrived on, or
// false on the server's own hosts. Only that workspace's links open there.
func CustomerLinkWorkspace(ctx context.Context) (string, bool) {
	workspaceID, ok := ctx.Value(customerLinkKey{}).(string)
	return workspaceID, ok
}

// serveCustomerLink answers a customer's link on a host name that is not the server's: next renders the page
// on a workspace's active custom domain, whether or not its help center is open now, so a link already sent
// outlives the help center being turned off. A name that belongs to no help center (any more), and a
// browser marked as the team's (TeamCookie: the desk knows its session, this host does not), move to the
// server's address, which opens every link.
func (s *Site) serveCustomerLink(response http.ResponseWriter, request *http.Request, host string, next http.Handler) {
	workspaceID, _, found, wait, err := s.helpCenterOfHost(request, host)
	switch {
	case err != nil:
		s.writeError(response, err)
	case wait > 0:
		s.writeBusy(response, wait, "")
	case !found || teamBrowser(request):
		MoveCustomerLink(response, request, s.config.Origin)
	default:
		next.ServeHTTP(response, request.WithContext(context.WithValue(request.Context(), customerLinkKey{}, workspaceID)))
	}
}

// MoveCustomerLink sends a customer's link to the same path and query at origin, the server's address.
func MoveCustomerLink(response http.ResponseWriter, request *http.Request, origin string) {
	header := response.Header()
	securityHeaders(header)
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cache-Control", "no-store")
	http.Redirect(response, request, origin+request.URL.EscapedPath()+query(request), http.StatusTemporaryRedirect)
}
