package httpapi_test

import (
	"net/http/httptest"
	"regexp"

	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
)

// searchScriptTag is the element of the search box's script on a page that has the box.
var searchScriptTag = regexp.MustCompile(`<script src="([^"]*/_/suggest\.[0-9a-f]{12}\.js)" defer></script>`)

// withoutSearchScript is body without the search box's script element.
func withoutSearchScript(body string) string { return searchScriptTag.ReplaceAllString(body, "") }

// helpCenterPolicy is the Content-Security-Policy a page of the help center carries when it has no
// chat: the strict policy (script-src 'none'), or, on a page that names the search box's script, the
// policy that allows exactly that script by its full address (helpcenter.SearchPolicy).
func helpCenterPolicy(response *httptest.ResponseRecorder) string {
	if match := searchScriptTag.FindStringSubmatch(response.Body.String()); match != nil {
		return helpcenter.SearchPolicy("https://" + testOriginHost + match[1])
	}
	return strictHelpCenterPolicy
}

// searchScriptAddress is the full address of the search box's script a page names, "" when it names none.
func searchScriptAddress(response *httptest.ResponseRecorder) string {
	if match := searchScriptTag.FindStringSubmatch(response.Body.String()); match != nil {
		return "https://" + testOriginHost + match[1]
	}
	return ""
}
