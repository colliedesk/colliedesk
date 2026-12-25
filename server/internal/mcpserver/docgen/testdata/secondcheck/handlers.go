package fixture

import (
	"context"
	"net/http"

	"github.com/colliedesk/colliedesk/server/internal/auth"
)

// setKBOrder checks publishing by itself: the docs of its tool do not list it.
func (a *API) setKBOrder(response http.ResponseWriter, request *http.Request) {
	who := principal(request)
	if a.refuseUnlessHeld(response, request, who, auth.PermKBArticlesPublish, nil) {
		return
	}
	// What the body asks decides these two, so the scan does not read them.
	if a.refuseUnlessHeld(response, request, who, auth.PermChannelsUpdate, a.published(request)) {
		return
	}
	if bodyAsks(request) && !who.Can(auth.PermHelpCenterUpdate) {
		a.writePermissionMissing(response, request, who, auth.PermHelpCenterUpdate)
		return
	}
}

// deleteKBCollection checks publishing first in its createOnce closure; the docs list it.
func (a *API) deleteKBCollection(response http.ResponseWriter, request *http.Request) {
	who := principal(request)
	a.createOnce(response, request, "delete", nil, func(ctx context.Context) (any, error) {
		if !who.Can(auth.PermKBArticlesPublish) {
			a.writePermissionMissing(response, request, who, auth.PermKBArticlesPublish)
			return nil, errAnswered
		}
		return nil, nil
	})
}

// restoreKBCollection checks publishing by itself; its tool lists it through the delete route, but its own
// row does not.
func (a *API) restoreKBCollection(response http.ResponseWriter, request *http.Request) {
	if a.refuseUnlessHeld(response, request, principal(request), auth.PermKBArticlesPublish, nil) {
		return
	}
}
