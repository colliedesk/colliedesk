package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// postRequestPageAs posts a request page's form with the session cookie of My requests (nil for none).
func postRequestPageAs(site http.Handler, path string, fields [][2]string, client string, cookie *http.Cookie) *httptest.ResponseRecorder {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, field := range fields {
		_ = writer.WriteField(field[0], field[1])
	}
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.RemoteAddr, req.Host = client+":4242", testOriginHost
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Origin", testOrigin)
	req.Header.Set("User-Agent", browserAgent)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return serve(site, req)
}

// Before you send shows a visitor signed in to My requests the articles kept for signed-in customers
// too, and an anonymous visitor, a web form and the chat's search never; a request avoided with such an
// article counts only while its visitor is signed in. The page is a POST answer nothing may keep.
func TestRequestSuggestionsFollowWhatTheVisitorMayRead(t *testing.T) {
	api, service, pool := signedInAPI(t)
	f := newSignedInFixture(t, api, service, pool, "Suggest Members", "admin@suggest-members.example.com", "sm")
	session := f.signIn(t, "jane@example.com", "192.0.2.60")
	request := [][2]string{{"email", "jane@example.com"}, {"subject", "Member pricing okapism"}, {"description", "What does okapism member pricing cost?"}}
	avoided := func() string {
		return queryString(t, pool, `SELECT count(*)::text FROM kb_requests_avoided`)
	}

	// Anonymous: no article it may read matches, so the request goes at once.
	anonymous := postRequestPageAs(f.site, f.base+"/requests/new", request, "192.0.2.61", nil)
	if anonymous.Code != http.StatusSeeOther || strings.Contains(anonymous.Body.String(), "Member pricing") {
		t.Fatalf("an anonymous visitor's request: %d, holding Member pricing = %v", anonymous.Code, strings.Contains(anonymous.Body.String(), "Member pricing"))
	}

	signedIn := postRequestPageAs(f.site, f.base+"/requests/new", request, "192.0.2.62", session)
	wantPage(t, signedIn, http.StatusOK, []string{"Before you send", "Member pricing"}, []string{"Mixed note"})
	wantRequestHeaders(t, signedIn)
	if etag := signedIn.Result().Header.Get("ETag"); etag != "" {
		t.Fatalf("Before you send of a signed-in visitor has an ETag %q", etag)
	}
	token, number := hiddenOf(t, signedIn, "token"), fmt.Sprint(f.kept.article.Number)
	press := [][2]string{{"token", token}, {"article", number}}
	// Pressed without the session, the article is not one the visitor may read: nothing counts.
	wantPage(t, postRequestPageAs(f.site, f.base+"/requests/avoided", press, "192.0.2.63", nil), http.StatusOK, []string{"Glad it helped"}, nil)
	if got := avoided(); got != "0" {
		t.Fatalf("an anonymous press counted %s requests avoided for an article kept for signed-in customers", got)
	}
	wantPage(t, postRequestPageAs(f.site, f.base+"/requests/avoided", press, "192.0.2.64", session), http.StatusOK, []string{"Glad it helped"}, nil)
	if got := avoided(); got != "1" {
		t.Fatalf("the signed-in visitor's press counted %s, want 1", got)
	}

	// A web form never suggests it: its visitor is never signed in.
	var form struct {
		ChannelID string `json:"channel_id"`
	}
	kbCall(t, api, http.MethodPut, "/api/v1/channels/web-form", map[string]any{"enabled": true, "allowed_origins": []string{"https://shop.example.com"}}, f.admin, http.StatusOK, &form)
	body, _ := json.Marshal(map[string]string{"subject": "Member pricing okapism", "message": "What does okapism member pricing cost?"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/public/web-forms/"+form.ChannelID+"/suggestions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://shop.example.com")
	req.AddCookie(session)
	if response := serve(api, req); response.Code != http.StatusOK || strings.Contains(response.Body.String(), "Member pricing") {
		t.Fatalf("a web form's suggestions: %d %s", response.Code, response.Body.String())
	}
}
