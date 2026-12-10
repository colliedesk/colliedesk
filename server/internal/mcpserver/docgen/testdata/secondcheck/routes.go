// Package fixture is read by TestHandlerChecksGateNamesTheFix, never built: a route table whose handlers
// check a second permission, one of them not in the docs of its tool.
package fixture

import "net/http"

func (a *API) routeSpecs() []routeSpec {
	handlers := []http.HandlerFunc{
		a.setKBOrder, a.deleteKBCollection, a.restoreKBCollection,
	}
	return pair(handlers)
}
