package helpcenter

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/workspacehost"
)

// The team's own visits on a help center's own hosts (docs/internals/knowledge-base.md › Views and
// uses). The app's session cookie is the app's host's alone, so on a custom domain or the workspace's
// host a team member previewing an article looked like a reader. The app's links to those pages carry
// teamMark; the help center, seeing the app's address as Referer, moves to the same address without it
// (or the workspace's own desk) and keeps TeamCookie on that host, and that browser's visits are not counted. Nothing else reads the
// cookie: forged, it only leaves its own visits uncounted. No script, no token, nothing about the person.

// TeamCookie marks a browser a team member opened the help center in from the app; named like the
// help center's other cookie (cd_reader), apart from the teamMark parameter that sets it.
const TeamCookie = "cd_team"

// teamMark is the query parameter the app's links to the help center's pages carry.
const teamMark = "colliedesk_team"

// teamKeptFor is how long the cookie lasts: a month of previews, then the next one from the app sets it again.
const teamKeptFor = 30 * 24 * time.Hour

// teamBrowser reports whether request comes from a browser marked as the team's on this host.
func teamBrowser(request *http.Request) bool {
	_, err := request.Cookie(TeamCookie)
	return err == nil
}

// markTeam answers a GET of a page (pageSub) on a help center's own host (a custom domain, the
// workspace's host) that carries teamMark and comes from the app (fromApp): a 303 to the
// same path and the rest of the query on this host, setting TeamCookie. The page is not served, so no
// view is counted. Without the app's Referer (a link copied and shared) the mark is ignored and the page
// is served as to anyone. It reports whether it answered.
func (s *Site) markTeam(response http.ResponseWriter, request *http.Request, at address, v view, pageSub string) bool {
	if request.Method != http.MethodGet || at.host == "" && !at.workspaceHost || !strings.Contains(request.URL.RawQuery, teamMark) {
		return false
	}
	if pageSub != "/" && pageSub != "" && pageSub != "/search" && !strings.HasPrefix(pageSub, "/c/") && !strings.HasPrefix(pageSub, "/a/") {
		return false
	}
	query := request.URL.Query()
	if _, ok := query[teamMark]; !ok || !s.fromApp(request, v.site.Slug) {
		return false
	}
	query.Del(teamMark)
	// Only the request's own path and query, as one path on this host: never a host it names.
	location := "/" + strings.TrimLeft(request.URL.EscapedPath(), `/\`)
	if rest := query.Encode(); rest != "" {
		location += "?" + rest
	}
	http.SetCookie(response, &http.Cookie{Name: TeamCookie, Value: "1", Path: "/", MaxAge: int(teamKeptFor.Seconds()), HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: !strings.HasPrefix(v.address, "http://")})
	header := response.Header()
	securityHeaders(header)
	header.Del("ETag")
	header.Set("Cache-Control", "no-store")
	header.Set("Location", location)
	response.WriteHeader(http.StatusSeeOther)
	return true
}

// fromApp reports whether request's Referer is a page of the app: on APP_ORIGIN, or on the desk of the
// workspace whose help center this is (<slug>.<HELP_CENTER_DOMAIN>, where a server with a help center
// domain runs each workspace's app). Never another workspace's host.
func (s *Site) fromApp(request *http.Request, slug string) bool {
	referer, err := url.Parse(request.Referer())
	if err != nil || referer.Host == "" {
		return false
	}
	for _, app := range []string{s.config.Origin, workspacehost.Origin(s.config.Origin, s.config.Domain, slug)} {
		origin, err := url.Parse(app)
		if err == nil && origin.Host != "" && strings.EqualFold(referer.Scheme, origin.Scheme) && strings.EqualFold(referer.Host, origin.Host) {
			return true
		}
	}
	return false
}
