package httpapi_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/httpapi"
)

// readsConversations is what reading a conversation and its messages takes.
const readsConversations = auth.PermConversationsRead + " " + auth.PermMessagesRead

// secondPermissionRoutes are the routes that need more permissions than the one of their row: each
// says so in routeAccess (Also), so the check, the contract and the MCP docs read one place (#790).
var secondPermissionRoutes = []struct {
	method, pattern, primary, also string
}{
	{http.MethodPost, "/api/v1/webhooks", auth.PermWorkspaceUpdate, readsConversations},
	{http.MethodPatch, "/api/v1/webhooks/{id}", auth.PermWorkspaceUpdate, readsConversations},
	{http.MethodGet, "/api/v1/webhooks/{id}/deliveries", auth.PermWorkspaceUpdate, readsConversations},
	{http.MethodPost, "/api/v1/webhooks/{id}/deliveries/resend", auth.PermWorkspaceUpdate, readsConversations},
	{http.MethodGet, "/api/v1/ai/procedures/{id}/drafts", auth.PermAIAssistRead, auth.PermConversationsRead},
	{http.MethodGet, "/api/v1/time-entries/report", auth.PermResultsRead, auth.PermConversationsRead},
	{http.MethodGet, "/api/v1/time-entries/export.csv", auth.PermResultsRead, auth.PermConversationsRead},
	{http.MethodPost, "/api/v1/conversations/{id}/article-request", auth.PermConversationsRead, auth.PermKBArticlesRead},
	{http.MethodDelete, "/api/v1/conversations/{id}/article-request", auth.PermConversationsRead, auth.PermKBArticlesRead},
	{http.MethodPost, "/api/v1/conversations/{id}/messages/{messageId}/article", auth.PermKBArticlesCreate, auth.PermConversationsRead},
	{http.MethodPost, "/api/v1/conversations/{id}/saved-replies/{replyId}/apply", auth.PermConversationsUpdate, auth.PermSavedRepliesRead},
	{http.MethodGet, "/api/v1/help-centers/{id}/pending-requests", auth.PermHelpCenterRead, auth.PermContactsRead},
	{http.MethodPost, "/api/v1/conversations/{id}/ai-triage/{suggestionId}/accept", auth.PermAIAssistCreate, auth.PermConversationsUpdate},
	{http.MethodPost, "/api/v1/conversations/{id}/ai-triage/{suggestionId}/undo", auth.PermAIAssistCreate, auth.PermConversationsUpdate},
	{http.MethodPut, "/api/v1/help-center/domain", auth.PermHelpCenterUpdate, auth.PermKBArticlesPublish},
	{http.MethodDelete, "/api/v1/help-center/domain", auth.PermHelpCenterUpdate, auth.PermKBArticlesPublish},
	{http.MethodPost, "/api/v1/help-center/domain/check", auth.PermHelpCenterUpdate, auth.PermKBArticlesPublish},
	{http.MethodPut, "/api/v1/help-center/theme", auth.PermHelpCenterUpdate, auth.PermKBArticlesPublish},
	{http.MethodPut, "/api/v1/help-center/search-console", auth.PermHelpCenterUpdate, auth.PermKBArticlesPublish},
	{http.MethodDelete, "/api/v1/kb/collections/{id}", auth.PermKBArticlesDelete, auth.PermKBArticlesPublish},
	{http.MethodPost, "/api/v1/kb/collections/{id}/restore", auth.PermKBArticlesDelete, auth.PermKBArticlesPublish},
	{http.MethodPut, "/api/v1/kb/order", auth.PermKBArticlesUpdate, auth.PermKBArticlesPublish},
	{http.MethodPut, "/api/v1/kb/collections/{id}/translations/{locale}", auth.PermKBArticlesUpdate, auth.PermKBArticlesPublish},
	{http.MethodDelete, "/api/v1/kb/collections/{id}/translations/{locale}", auth.PermKBArticlesUpdate, auth.PermKBArticlesPublish},
}

func filledPath(pattern string) string {
	return strings.NewReplacer("{id}", "00000000-0000-4000-8000-000000000001", "{messageId}", "00000000-0000-4000-8000-000000000002",
		"{suggestionId}", "00000000-0000-4000-8000-000000000003", "{replyId}", "00000000-0000-4000-8000-000000000004", "{locale}", "fr").Replace(pattern)
}

// A route that needs two permissions is refused by the route table, before its handler reads the body:
// a token lacking the second one, or both, gets one 403 permission_missing naming every permission it
// lacks; a token or a person holding both passes on to the handler.
func TestASecondPermissionIsCheckedFromTheRouteTable(t *testing.T) {
	table := httpapi.RouteAccessTable()
	desk := newRequestDesk(t, "Second Permission")
	unrelated := issueCustomToken(t, desk.api, desk.admin, "Team reader", auth.PermTeamRead).Token
	for _, route := range secondPermissionRoutes {
		key := route.method + " " + route.pattern
		access := table[key]
		also := strings.Fields(route.also)
		them, holds := "it", " holds it: create a token that includes it "
		if len(also) > 1 {
			them, holds = "them", " holds them: create a token that includes them "
		}
		if access.Permission != route.primary || !slices.Equal(access.Also, also) {
			t.Errorf("%s: routeAccess has %s also %v, want %s also %v", key, access.Permission, access.Also, route.primary, also)
			continue
		}
		path := filledPath(route.pattern)
		body := map[string]any{}
		onlyPrimary := issueCustomToken(t, desk.api, desk.admin, "Only "+route.primary, route.primary).Token
		response := request(t, desk.api, route.method, path, body, onlyPrimary, nil)
		if missing, names, _ := permissionMissing(t, response); !missing || !slices.Equal(names, also) {
			t.Errorf("%s with only %s: status=%d body=%s, want 403 permission_missing naming %v", key, route.primary, response.Code, response.Body.String(), also)
		}
		if !strings.Contains(response.Body.String(), holds) {
			t.Errorf("%s with only %s: body=%s, want what is missing named as %s", key, route.primary, response.Body.String(), them)
		}
		// Lacking both: one 403 naming the route's permission first, then the second, as them.
		response = request(t, desk.api, route.method, path, body, unrelated, nil)
		all := append([]string{route.primary}, also...)
		if missing, names, _ := permissionMissing(t, response); !missing || !slices.Equal(names, all) {
			t.Errorf("%s with neither: status=%d body=%s, want one 403 naming %v", key, response.Code, response.Body.String(), all)
		}
		if text := response.Body.String(); !strings.Contains(text, "not given "+strings.Join(all, ", ")+". ") || !strings.Contains(text, " holds them: create a token that includes them ") {
			t.Errorf("%s with neither: body=%s, want both named in order, as them", key, text)
		}
		both := issueCustomToken(t, desk.api, desk.admin, "All for "+key, all...).Token
		for who, token := range map[string]string{"a token holding both": both, "an admin": desk.admin} {
			if response := request(t, desk.api, route.method, path, body, token, nil); response.Code == http.StatusForbidden {
				t.Errorf("%s by %s: status=403 body=%s, want the handler's answer", key, who, response.Body.String())
			}
		}
	}
	// A route with one permission still names only that one.
	response := request(t, desk.api, http.MethodPatch, filledPath("/api/v1/kb/collections/{id}"), map[string]any{"name": "Billing"}, unrelated, nil)
	if missing, names, _ := permissionMissing(t, response); !missing || !slices.Equal(names, []string{auth.PermKBArticlesUpdate}) {
		t.Errorf("PATCH a collection without kb_articles:update: status=%d body=%s, want 403 naming kb_articles:update only", response.Code, response.Body.String())
	}
}

// Also is read only by the check of a need row: a byHandler, person-only, anyone or operator row
// carrying one would be a second permission nobody checks.
func TestAlsoOnlyOnNeedRows(t *testing.T) {
	declared := 0
	for key, access := range httpapi.RouteAccessTable() {
		if len(access.Also) == 0 {
			continue
		}
		declared++
		if access.Permission == "" || access.ByHandler || access.Anyone || access.Closed != "" || access.Tier != "" || access.Approval || access.PersonNeeds != "" {
			t.Errorf("%s declares Also %v on a row that is not need(p)", key, access.Also)
		}
		for _, permission := range access.Also {
			if !auth.ValidPermission(permission) || permission == access.Permission {
				t.Errorf("%s: Also %q is not a second known permission", key, permission)
			}
		}
	}
	if declared != len(secondPermissionRoutes) {
		t.Errorf("%d rows declare Also, want the %d of secondPermissionRoutes", declared, len(secondPermissionRoutes))
	}
}
