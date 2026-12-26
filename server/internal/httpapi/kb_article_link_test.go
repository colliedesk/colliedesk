package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type linkedArticle struct {
	ID   string `json:"id"`
	URL  string `json:"url"`
	Link *struct {
		URL    *string `json:"url"`
		Reason *string `json:"reason"`
	} `json:"link"`
}

// linkOn reads the article list with the address each article has on help center on, and returns the
// link of article: "<address>" or "text: <reason>".
func (f *twoHelpCenters) linkOn(t *testing.T, on, article string) string {
	t.Helper()
	var page struct {
		Items []linkedArticle `json:"items"`
	}
	kbCall(t, f.api, http.MethodGet, "/api/v1/kb/articles?link_help_center_id="+on, nil, f.admin, http.StatusOK, &page)
	for _, item := range page.Items {
		if item.ID != article {
			continue
		}
		if item.Link == nil {
			return "no link field"
		}
		if (item.Link.URL == nil) == (item.Link.Reason == nil) {
			t.Fatalf("link = %+v, want an address or a reason", item.Link)
		}
		if item.Link.URL != nil {
			return *item.Link.URL
		}
		return "text: " + *item.Link.Reason
	}
	t.Fatalf("article %s is not listed", article)
	return ""
}

func (f *twoHelpCenters) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// A reply links an article where the customer of the conversation reads it: on the conversation's help
// center, at its own address, and only when that help center shows the article (#928).
func TestAnArticlesLinkIsItsAddressOnTheHelpCenterAskedFor(t *testing.T) {
	f := newTwoHelpCenters(t)
	want := func(what, on, article, link string) {
		t.Helper()
		if got := f.linkOn(t, on, article); got != link {
			t.Errorf("%s = %q, want %q", what, got, link)
		}
	}
	mainArticle, shared, cable := articlePath(f.main), articlePath(f.shared), articlePath(f.cable)
	want("shared on the primary", "primary", f.shared.ID, "https://"+hostMain+shared)
	want("shared on hardware", f.hardware, f.shared.ID, "https://"+hostHardware+shared)
	want("cable on hardware", f.hardware, f.cable.ID, "https://"+hostHardware+cable)
	want("cable on the primary", "primary", f.cable.ID, "text: not_shown")
	want("main on hardware", f.hardware, f.main.ID, "text: not_shown")
	want("main on the primary", "primary", f.main.ID, "https://"+hostMain+mainArticle)
	// Every address handed out opens.
	wantPage(t, f.at(hostHardware, cable), http.StatusOK, []string{"Replace a cable"}, nil)
	wantPage(t, f.at(hostMain, cable), http.StatusNotFound, nil, nil)

	// Without a domain of its own it is below the primary's address, so it is closed while the primary is off.
	f.exec(t, `DELETE FROM help_center_domains WHERE help_center_id=$1`, f.hardware)
	want("cable below the primary", f.hardware, f.cable.ID, "https://"+hostMain+"/hardware"+cable)
	f.exec(t, `UPDATE help_centers SET enabled=false WHERE workspace_id=$1 AND primary_help_center`, f.workspace)
	want("cable below a primary that is off", f.hardware, f.cable.ID, "text: help_center_off")
	want("main on a primary that is off", "primary", f.main.ID, "text: help_center_off")
	f.exec(t, `UPDATE help_centers SET enabled=true WHERE workspace_id=$1 AND primary_help_center`, f.workspace)
	f.exec(t, `UPDATE help_centers SET enabled=false WHERE id=$1`, f.hardware)
	want("cable on hardware turned off", f.hardware, f.cable.ID, "text: help_center_off")
	f.exec(t, `UPDATE help_centers SET enabled=true WHERE id=$1`, f.hardware)

	// Not for the help center: only help chat, or only the team, or not published.
	f.exec(t, `UPDATE kb_articles SET visibility='agents' WHERE id=$1`, f.shared.ID)
	want("agents only", f.hardware, f.shared.ID, "text: restricted")
	f.exec(t, `UPDATE kb_articles SET visibility='everyone', status='draft', published_at=NULL WHERE id=$1`, f.shared.ID)
	want("draft", f.hardware, f.shared.ID, "text: not_published")

	// A conversation keeps the id of a help center deleted since: its customers are left with the primary.
	kbCall(t, f.api, http.MethodDelete, "/api/v1/help-centers/"+f.hardware, nil, f.admin, http.StatusNoContent, nil)
	want("main on a deleted help center", f.hardware, f.main.ID, "https://"+hostMain+mainArticle)
}

// An article for signed-in customers is a link only on a help center that shows it and lets them sign in
// (Customer requests on), whatever the primary does.
func TestASignedInArticleLinksOnlyWhereItsCustomerCanSignIn(t *testing.T) {
	f := newTwoHelpCenters(t)
	f.exec(t, `UPDATE kb_articles SET visibility='signed_in' WHERE id = ANY($1::uuid[])`, []string{f.shared.ID, f.cable.ID})
	requests := func(center string, on bool) {
		t.Helper()
		f.exec(t, `DELETE FROM channels WHERE workspace_id=$1 AND type='help_center_request' AND help_center_id=$2`, f.workspace, center)
		if on {
			f.exec(t, `INSERT INTO channels (workspace_id, type, name, enabled, help_center_id) VALUES ($1, 'help_center_request', 'Requests '||$2::text, true, $2::uuid)`, f.workspace, center)
		}
	}
	var primary string
	if err := f.pool.QueryRow(context.Background(), `SELECT primary_help_center_id($1)::text`, f.workspace).Scan(&primary); err != nil {
		t.Fatal(err)
	}
	for _, at := range []struct {
		main, hardware           bool
		onMain, onHardware, only string
	}{
		{false, false, "text: no_sign_in", "text: no_sign_in", "text: no_sign_in"},
		{true, false, "https://" + hostMain + articlePath(f.shared), "text: no_sign_in", "text: no_sign_in"},
		{false, true, "text: no_sign_in", "https://" + hostHardware + articlePath(f.shared), "https://" + hostHardware + articlePath(f.cable)},
	} {
		requests(primary, at.main)
		requests(f.hardware, at.hardware)
		name := fmt.Sprintf("requests on the primary %v, on hardware %v", at.main, at.hardware)
		if got := f.linkOn(t, "primary", f.shared.ID); got != at.onMain {
			t.Errorf("%s: shared on the primary = %q, want %q", name, got, at.onMain)
		}
		if got := f.linkOn(t, f.hardware, f.shared.ID); got != at.onHardware {
			t.Errorf("%s: shared on hardware = %q, want %q", name, got, at.onHardware)
		}
		if got := f.linkOn(t, f.hardware, f.cable.ID); got != at.only {
			t.Errorf("%s: cable on hardware = %q, want %q", name, got, at.only)
		}
		if got := f.linkOn(t, "primary", f.cable.ID); got != "text: not_shown" {
			t.Errorf("%s: cable on the primary = %q", name, got)
		}
	}
}

func TestArticleLinksNameNoHelpCenterOfAnotherWorkspace(t *testing.T) {
	f := newTwoHelpCenters(t)
	other := createSession(t, f.api, f.service, "Other Links", "admin@other-links.example.com")
	kbCall(t, f.api, http.MethodGet, "/api/v1/kb/articles?link_help_center_id="+f.hardware, nil, other, http.StatusNotFound, nil)
	kbCall(t, f.api, http.MethodGet, "/api/v1/kb/articles?link_help_center_id="+strings.Repeat("-", 36), nil, f.admin, http.StatusBadRequest, nil)
	// Not asked for, it is left out and url stays the primary's.
	var page struct {
		Items []linkedArticle `json:"items"`
	}
	kbCall(t, f.api, http.MethodGet, "/api/v1/kb/articles", nil, f.admin, http.StatusOK, &page)
	for _, item := range page.Items {
		if item.Link != nil {
			t.Errorf("link without link_help_center_id = %+v", item.Link)
		}
	}
}
