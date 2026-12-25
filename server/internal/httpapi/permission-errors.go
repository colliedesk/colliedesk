package httpapi

import (
	"net/http"
	"slices"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/auth"
)

// tokensPage is where a person makes agent tokens in the web app.
const tokensPage = "/settings#agents-heading"

// refuseByAccess answers 403 for a call routeAccess does not let through, and reports true when it did:
// a person-only route called with an agent token (person_only), or a permission the call lacks
// (permission_missing). A route with no row is closed to everyone.
func (a *API) refuseByAccess(response http.ResponseWriter, request *http.Request, route Route, who auth.Principal) bool {
	access, found := routeAccess[route.Method+" "+route.Pattern]
	switch {
	case !found || access.Closed == NotForPeople:
		writeError(response, http.StatusForbidden, "forbidden", "No session can use this route.")
		return true
	case access.Closed == PersonOnly && who.IsToken():
		writeErrorWith(response, http.StatusForbidden, "person_only",
			"Only a person signed in to Colliedesk can do this; agent tokens cannot ("+access.Why+"). It is done in the web app at "+tokensPageFor(route)+".",
			map[string]any{"where": tokensPageFor(route)})
		return true
	case access.Closed == PersonOnly && access.PersonNeeds != "" && !who.Can(access.PersonNeeds):
		a.writePermissionMissing(response, request, who, access.PersonNeeds)
		return true
	case access.Anyone || access.ByHandler || access.Closed == PersonOnly:
		return false
	case access.Permission != "":
		// One refusal names every permission of the row the call lacks, the second one (Also) included.
		needs := append([]string{access.Permission}, access.Also...)
		if slices.ContainsFunc(needs, func(permission string) bool { return !who.Can(permission) }) {
			a.writePermissionMissing(response, request, who, needs...)
			return true
		}
	}
	return false
}

// tokensPageFor is the page of the web app a person-only route is done on.
func tokensPageFor(route Route) string {
	if route.Pattern == "/api/v1/auth/tokens" {
		return tokensPage
	}
	return "/"
}

// writePermissionMissing answers 403 permission_missing for permissions the call lacks: whether the token
// or its person lacks them, and how to get them.
func (a *API) writePermissionMissing(response http.ResponseWriter, request *http.Request, who auth.Principal, permissions ...string) {
	a.writePermissionMissingHint(response, request, who, "", permissions...)
}

// writePermissionMissingHint is writePermissionMissing with one more sentence saying what to do instead.
func (a *API) writePermissionMissingHint(response http.ResponseWriter, request *http.Request, who auth.Principal, hint string, permissions ...string) {
	// The permissions are named in the order asked (the route's own first, then what it also takes).
	lacking := who.Missing(permissions)
	missing := []string{}
	for _, permission := range permissions {
		if slices.Contains(lacking, permission) && !slices.Contains(missing, permission) {
			missing = append(missing, permission)
		}
	}
	if len(missing) == 0 {
		missing = permissions
	}
	list := strings.Join(missing, ", ")
	it := "it"
	if len(missing) > 1 {
		it = "them"
	}
	name := personName(who)
	fields := map[string]any{"missing_permissions": missing}
	personLacks := false
	for _, permission := range missing {
		if !who.PersonCan(permission) {
			personLacks = true
		}
	}
	var message string
	switch {
	case who.IsToken() && who.Token.Kind == "role" && !who.Token.RoleHeld:
		// The token is stopped: what the person lacks is part of the role it follows, not (always) the
		// permission of this call, so that is what is named.
		lacking := []string{}
		for _, permission := range who.Token.Permissions {
			if !who.PersonCan(permission) {
				lacking = append(lacking, permission)
			}
		}
		fields["missing_permissions"], fields["missing_from"] = lacking, "person"
		ask, _ := a.store.NamesHolding(request.Context(), who.Workspace.ID, auth.PermTeamManageRoles)
		fields["ask"] = ask
		message = "This token follows the role " + who.Token.Role.Name + ", and " + name + " no longer holds every permission of it (" + strings.Join(lacking, ", ") +
			" missing), so it is stopped. Giving " + name + " that role (or a role with those permissions) starts it again."
	case who.IsToken() && !personLacks:
		fields["missing_from"] = "token"
		message = "This agent token was not given " + list + ". " + name + " holds " + it + ": create a token that includes " + it + " in Settings → External AI agents, then use that token."
		if who.Token.Kind == "legacy" {
			message += " This token was created before roles; tokens made since act at once."
		}
	case who.Workspace.Sandbox && !who.IsToken() && who.LimitedTo != nil && who.LimitWithholds(missing):
		// A link a token or a limited session made: the person has the permission, this session does not.
		fields["missing_from"] = "person"
		message = "You opened this sandbox with " + who.LimitedTo.Name + " rights, which do not include " + list +
			". To use your own roles, open it again from Settings in your workspace."
	default:
		fields["missing_from"] = "person"
		subject := "Your roles do"
		if who.IsToken() {
			subject = name + "'s roles do"
		}
		ask, _ := a.store.NamesHolding(request.Context(), who.Workspace.ID, auth.PermTeamManageRoles)
		fields["ask"] = ask
		message = subject + " not include " + list + ". Ask someone who can change roles"
		if len(ask) > 0 {
			message += " (" + namesPhrase(ask) + ")"
		}
		message += " for a role that includes " + it + "."
	}
	if hint != "" {
		message += " " + hint
	}
	writeErrorWith(response, http.StatusForbidden, "permission_missing", message, fields)
}

// personName is the person behind a call, by display name or email.
func personName(who auth.Principal) string {
	if name := strings.TrimSpace(who.Agent.DisplayName); name != "" {
		return name
	}
	return who.Agent.Email
}

// namesPhrase names at most two people and how many more.
func namesPhrase(names []string) string {
	if len(names) <= 2 {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:2], ", ") + " and " + itoa(len(names)-2) + " more"
}
