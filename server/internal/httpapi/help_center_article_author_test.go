package httpapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type helpCenterAuthorView struct {
	ShowAuthor bool `json:"show_author"`
}

type agentNamesView struct {
	DisplayName string  `json:"display_name"`
	PublicName  *string `json:"public_name"`
}

func putHelpCenterShowAuthor(t *testing.T, api http.Handler, admin, title string, show any) helpCenterAuthorView {
	t.Helper()
	body := map[string]any{"enabled": true, "title": title, "locale": "en"}
	if show != nil {
		body["show_author"] = show
	}
	var center helpCenterAuthorView
	kbCall(t, api, http.MethodPut, "/api/v1/help-center", body, admin, http.StatusOK, &center)
	return center
}

func setMyNames(t *testing.T, api http.Handler, token string, body map[string]any) agentNamesView {
	t.Helper()
	var agent agentNamesView
	kbCall(t, api, http.MethodPatch, "/api/v1/agents/me/display-name", body, token, http.StatusOK, &agent)
	return agent
}

// articleJSONLDAuthor is the author block an article page's JSON-LD carries for name.
func articleJSONLDAuthor(name string) string {
	return `"author":{"@type":"Person","name":"` + name + `"}`
}

// With show_author on, an article page names its author in its meta line and its JSON-LD by the public
// name, else the display name, never an email address; with it off, neither appears. A display name
// that is empty or an address shows no author. A deactivated author keeps their name on the page, a
// translation shows the article's author, and every change of what a page shows changes its ETag.
func TestHelpCenterArticleShowsItsAuthorWhenTurnedOn(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	admin := createSession(t, api, service, "Author Desk", "admin@author-desk.example.com")
	base := "/help/" + workspaceSlug(t, api, admin)
	enableHelpCenter(t, api, admin, "Author Answers", true)
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/languages", map[string]any{"languages": []map[string]any{{"locale": "fr", "visible": true}}}, admin, http.StatusOK, nil)
	if got := setMyNames(t, api, admin, map[string]any{"display_name": "Ada Admin", "public_name": "  Ada from Support "}); got.PublicName == nil || *got.PublicName != "Ada from Support" || got.DisplayName != "Ada Admin" {
		t.Fatalf("names after the save = %+v", got)
	}
	collection := kbCollection(t, api, admin, map[string]any{"name": "Billing"})
	article := kbArticle(t, api, admin, map[string]any{"collection_id": collection.ID, "title": "Pay by card", "status": "published", "body_md": "Any card works."})
	kbCall(t, api, http.MethodPost, "/api/v1/kb/articles/"+article.ID+"/translations", map[string]any{"locale": "fr", "title": "Payer par carte", "status": "published",
		"body_md": "Toute carte."}, admin, http.StatusCreated, nil)
	page := fmt.Sprintf("%s/a/%d-%s", base, article.Number, article.Slug)
	french := fmt.Sprintf("%s/fr/a/%d-payer-par-carte", base, article.Number)

	off := visit(site, page, "192.0.2.90")
	wantPage(t, off, http.StatusOK, []string{"Pay by card", `"@type":"Article"`}, []string{"Ada from Support", "Ada Admin", `"author"`, "meta meta-author"})
	if center := putHelpCenterShowAuthor(t, api, admin, "Author Answers", true); !center.ShowAuthor {
		t.Fatalf("PUT show_author true answered %+v", center)
	}
	var read helpCenterAuthorView
	kbCall(t, api, http.MethodGet, "/api/v1/help-center", nil, admin, http.StatusOK, &read)
	if !read.ShowAuthor {
		t.Fatalf("GET after turning show_author on = %+v", read)
	}
	if fresh := visit(site, page, "192.0.2.90", "If-None-Match", off.Header().Get("ETag")); fresh.Code != http.StatusOK {
		t.Fatalf("turning show_author on kept the ETag: %d", fresh.Code)
	}
	on := visit(site, page, "192.0.2.90")
	wantPage(t, on, http.StatusOK, []string{"By Ada from Support", articleJSONLDAuthor("Ada from Support")}, []string{"Ada Admin", "admin@author-desk.example.com"})
	wantPage(t, visit(site, page+"/print", "192.0.2.90"), http.StatusOK, []string{"By Ada from Support"}, []string{"admin@author-desk.example.com"})
	// A translation shows the article's author, in the page's language.
	wantPage(t, visit(site, french, "192.0.2.90"), http.StatusOK, []string{"Par Ada from Support", articleJSONLDAuthor("Ada from Support")}, nil)
	// A save that leaves show_author out keeps it.
	enableHelpCenter(t, api, admin, "Author Answers", true)
	wantPage(t, visit(site, page, "192.0.2.90"), http.StatusOK, []string{"By Ada from Support"}, nil)

	// Clearing the public name shows the display name, at once.
	named := visit(site, page, "192.0.2.90")
	if same := visit(site, page, "192.0.2.90", "If-None-Match", named.Header().Get("ETag")); same.Code != http.StatusNotModified {
		t.Fatalf("an unchanged page answered %d to its own ETag, want 304", same.Code)
	}
	if got := setMyNames(t, api, admin, map[string]any{"public_name": nil}); got.PublicName != nil || got.DisplayName != "Ada Admin" {
		t.Fatalf("names after clearing the public name = %+v", got)
	}
	if fresh := visit(site, page, "192.0.2.90", "If-None-Match", named.Header().Get("ETag")); fresh.Code != http.StatusOK {
		t.Fatalf("a new public name kept the ETag: %d", fresh.Code)
	}
	wantPage(t, visit(site, page, "192.0.2.90"), http.StatusOK, []string{"By Ada Admin", articleJSONLDAuthor("Ada Admin")}, []string{"Ada from Support"})
	// A display name that is an address, or none, shows no author.
	setMyNames(t, api, admin, map[string]any{"display_name": "ada@author-desk.example.com"})
	wantPage(t, visit(site, page, "192.0.2.90"), http.StatusOK, nil, []string{"ada@author-desk.example.com", "admin@author-desk.example.com", `"author"`, "meta meta-author"})
	setMyNames(t, api, admin, map[string]any{"display_name": "", "public_name": ""})
	wantPage(t, visit(site, page, "192.0.2.90"), http.StatusOK, nil, []string{"admin@author-desk.example.com", `"author"`, "meta meta-author"})

	// Credited to another member, the page shows them; deactivated, they stay its author.
	writer := joinWithRole(t, api, admin, "wren@author-desk.example.com", "agent")
	setMyNames(t, api, writer, map[string]any{"display_name": "Wren Writer"})
	writerID := memberIDByEmail(t, api, admin, "wren@author-desk.example.com")
	before := visit(site, page, "192.0.2.90")
	var current kbArticleView
	kbCall(t, api, http.MethodGet, "/api/v1/kb/articles/"+article.ID, nil, admin, http.StatusOK, &current)
	kbCall(t, api, http.MethodPatch, "/api/v1/kb/articles/"+article.ID, map[string]any{"updated_at": current.UpdatedAt, "author_agent_id": writerID}, admin, http.StatusOK, nil)
	if fresh := visit(site, page, "192.0.2.90", "If-None-Match", before.Header().Get("ETag")); fresh.Code != http.StatusOK {
		t.Fatalf("a new author kept the ETag: %d", fresh.Code)
	}
	wantPage(t, visit(site, page, "192.0.2.90"), http.StatusOK, []string{"By Wren Writer"}, []string{"wren@author-desk.example.com"})
	kbCall(t, api, http.MethodPatch, "/api/v1/agents/"+writerID, map[string]any{"active": false}, admin, http.StatusOK, nil)
	wantPage(t, visit(site, page, "192.0.2.90"), http.StatusOK, []string{"By Wren Writer"}, nil)
	// An admin gives the member who left a public name from the team list.
	var member agentNamesView
	left := visit(site, page, "192.0.2.90")
	kbCall(t, api, http.MethodPatch, "/api/v1/agents/"+writerID, map[string]any{"public_name": "Wren W."}, admin, http.StatusOK, &member)
	if member.PublicName == nil || *member.PublicName != "Wren W." {
		t.Fatalf("member after the admin's save = %+v", member)
	}
	if fresh := visit(site, page, "192.0.2.90", "If-None-Match", left.Header().Get("ETag")); fresh.Code != http.StatusOK {
		t.Fatalf("the admin's new public name kept the ETag: %d", fresh.Code)
	}
	wantPage(t, visit(site, page, "192.0.2.90"), http.StatusOK, []string{"By Wren W.", articleJSONLDAuthor("Wren W.")}, nil)

	if center := putHelpCenterShowAuthor(t, api, admin, "Author Answers", false); center.ShowAuthor {
		t.Fatalf("PUT show_author false answered %+v", center)
	}
	wantPage(t, visit(site, page, "192.0.2.90"), http.StatusOK, []string{"Pay by card"}, []string{"Wren", `"author"`, "meta meta-author"})
	wantPage(t, visit(site, page+"/print", "192.0.2.90"), http.StatusOK, nil, []string{"Wren"})
}

// A public name is a name: an address, a control character or more than 80 characters is refused and
// changes nothing, on the person's own route and on the team route. A member without
// team:manage_roles cannot rename someone else, and an id of another workspace is not found.
func TestAPublicNameIsCheckedAndStaysInItsWorkspace(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	admin := createSession(t, api, service, "Public Names", "admin@public-names.example.com")
	agent := joinWithRole(t, api, admin, "agent@public-names.example.com", "agent")
	adminID := memberIDByEmail(t, api, admin, "admin@public-names.example.com")
	setMyNames(t, api, admin, map[string]any{"public_name": "Kept name"})
	for name, body := range map[string]map[string]any{
		"address":      {"public_name": "me@public-names.example.com"},
		"at sign":      {"public_name": "Ada @ Support"},
		"too long":     {"public_name": strings.Repeat("a", 81)},
		"control":      {"public_name": "Ada\nAdmin"},
		"not a string": {"public_name": 7},
		"nothing":      {},
	} {
		// Sent around the contract's own checks: the server refuses them itself.
		for _, path := range []string{"/api/v1/agents/me/display-name", "/api/v1/agents/" + adminID} {
			response := request(t, api, http.MethodPatch, path, body, admin, nil)
			if response.Code != http.StatusBadRequest || errorCode(t, response) != "invalid_request" {
				t.Errorf("%s on %s: %d %s", name, path, response.Code, response.Body.String())
			}
		}
	}
	if response := kbCall(t, api, http.MethodPatch, "/api/v1/agents/me/display-name", map[string]any{"public_name": "a@b"}, admin, http.StatusBadRequest, nil); !strings.Contains(response.Body.String(), "not an email address") {
		t.Errorf("an address is refused without saying why: %s", response.Body.String())
	}
	var me struct {
		Agent agentNamesView `json:"agent"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/auth/me", nil, admin, http.StatusOK, &me)
	if me.Agent.PublicName == nil || *me.Agent.PublicName != "Kept name" {
		t.Fatalf("after the refusals /auth/me = %+v", me.Agent)
	}
	// 80 characters is a name.
	long := strings.Repeat("é", 80)
	if got := setMyNames(t, api, admin, map[string]any{"public_name": long}); got.PublicName == nil || *got.PublicName != long {
		t.Fatalf("80 characters = %+v", got)
	}
	// The display name stays as it is when only the public name is sent, and the other way round.
	setMyNames(t, api, admin, map[string]any{"display_name": "Ada"})
	if got := setMyNames(t, api, admin, map[string]any{"public_name": "Ada P."}); got.DisplayName != "Ada" || *got.PublicName != "Ada P." {
		t.Fatalf("public name alone = %+v", got)
	}
	if got := setMyNames(t, api, admin, map[string]any{"display_name": "Ada D."}); got.DisplayName != "Ada D." || got.PublicName == nil || *got.PublicName != "Ada P." {
		t.Fatalf("display name alone = %+v", got)
	}

	refused := kbCall(t, api, http.MethodPatch, "/api/v1/agents/"+adminID, map[string]any{"public_name": "Hijacked"}, agent, http.StatusForbidden, nil)
	if code := errorCode(t, refused); code != "permission_missing" && code != "member_outranks_you" {
		t.Errorf("agent renaming the admin: code %q", code)
	}

	other := createSession(t, api, service, "Other Names", "admin@other-names.example.com")
	otherID := memberIDByEmail(t, api, other, "admin@other-names.example.com")
	kbCall(t, api, http.MethodPatch, "/api/v1/agents/"+otherID, map[string]any{"public_name": "Crossed"}, admin, http.StatusNotFound, nil)
	kbCall(t, api, http.MethodGet, "/api/v1/auth/me", nil, other, http.StatusOK, &me)
	if me.Agent.PublicName != nil {
		t.Fatalf("another workspace's admin got a public name: %+v", me.Agent)
	}
}

// show_author on a help center by id is its own: a second help center shows authors while the primary
// does not, a save that leaves it out keeps it, and a help center of another workspace is not found.
func TestShowAuthorIsSetPerHelpCenterAndStaysInItsWorkspace(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	admin := createSession(t, api, service, "Author Centers", "admin@author-centers.example.com")
	slug := workspaceSlug(t, api, admin)
	enableHelpCenter(t, api, admin, "Main answers", true)
	setMyNames(t, api, admin, map[string]any{"public_name": "Hal Hardware"})
	hardware := createHelpCenter(t, api, admin, "Hardware", "hardware")
	cables := kbCollection(t, api, admin, map[string]any{"name": "Cables", "help_center_ids": []string{hardware.ID}})
	main := kbCollection(t, api, admin, map[string]any{"name": "Billing"})
	onHardware := kbArticle(t, api, admin, map[string]any{"collection_id": cables.ID, "title": "Plug it in", "status": "published", "body_md": "Firmly."})
	onMain := kbArticle(t, api, admin, map[string]any{"collection_id": main.ID, "title": "Pay", "status": "published", "body_md": "By card."})
	hardwarePage := fmt.Sprintf("/help/%s/hardware/a/%d-%s", slug, onHardware.Number, onHardware.Slug)
	mainPage := fmt.Sprintf("/help/%s/a/%d-%s", slug, onMain.Number, onMain.Slug)

	var changed helpCenterAuthorView
	kbCall(t, api, http.MethodPatch, "/api/v1/help-centers/"+hardware.ID, map[string]any{"show_author": true}, admin, http.StatusOK, &changed)
	if !changed.ShowAuthor {
		t.Fatalf("PATCH show_author true answered %+v", changed)
	}
	wantPage(t, visit(site, hardwarePage, "192.0.2.91"), http.StatusOK, []string{"By Hal Hardware"}, nil)
	wantPage(t, visit(site, mainPage, "192.0.2.91"), http.StatusOK, []string{"Pay"}, []string{"Hal Hardware"})
	kbCall(t, api, http.MethodPatch, "/api/v1/help-centers/"+hardware.ID, map[string]any{"title": "Hardware help"}, admin, http.StatusOK, &changed)
	if !changed.ShowAuthor {
		t.Fatalf("a PATCH without show_author turned it off: %+v", changed)
	}
	var list struct {
		HelpCenters []struct {
			ID         string `json:"id"`
			ShowAuthor bool   `json:"show_author"`
		} `json:"help_centers"`
	}
	kbCall(t, api, http.MethodGet, "/api/v1/help-centers", nil, admin, http.StatusOK, &list)
	if len(list.HelpCenters) != 2 || list.HelpCenters[0].ShowAuthor || !list.HelpCenters[1].ShowAuthor {
		t.Fatalf("list = %+v", list)
	}
	created := createHelpCenterWith(t, api, admin, map[string]any{"name": "Docs", "handle": "docs", "locale": "en", "show_author": true})
	if !created.ShowAuthor {
		t.Fatalf("created with show_author = %+v", created)
	}

	other := createSession(t, api, service, "Other Centers", "admin@other-centers.example.com")
	kbCall(t, api, http.MethodPatch, "/api/v1/help-centers/"+hardware.ID, map[string]any{"show_author": false}, other, http.StatusNotFound, nil)
	kbCall(t, api, http.MethodGet, "/api/v1/help-centers/"+hardware.ID, nil, admin, http.StatusOK, &changed)
	if !changed.ShowAuthor {
		t.Fatalf("another workspace turned show_author off: %+v", changed)
	}
	var otherCenter helpCenterAuthorView
	kbCall(t, api, http.MethodGet, "/api/v1/help-center", nil, other, http.StatusOK, &otherCenter)
	if otherCenter.ShowAuthor {
		t.Fatalf("another workspace's help center shows authors: %+v", otherCenter)
	}
}

func createHelpCenterWith(t *testing.T, api http.Handler, token string, body map[string]any) helpCenterAuthorView {
	t.Helper()
	var created helpCenterAuthorView
	kbCall(t, api, http.MethodPost, "/api/v1/help-centers", body, token, http.StatusCreated, &created)
	return created
}

// No page of a help center, its Markdown copies, llms.txt, the sitemap or robots.txt holds a team
// member's email address, whatever the author's names are and whichever help center or language is
// read (#822).
func TestHelpCenterNeverShowsATeamMemberEmail(t *testing.T) {
	api, service, _, _ := testAPIWithStorage(t)
	site := helpCenterSite(api)
	const address = "jane.author@private-mail.example"
	admin := createSession(t, api, service, "Private Authors", address)
	slug := workspaceSlug(t, api, admin)
	base := "/help/" + slug
	enableHelpCenter(t, api, admin, "Private answers", true)
	putHelpCenterShowAuthor(t, api, admin, "Private answers", true)
	putHelpCenterShowTags(t, api, admin, true)
	kbCall(t, api, http.MethodPut, "/api/v1/help-center/languages", map[string]any{"languages": []map[string]any{{"locale": "fr", "visible": true}}}, admin, http.StatusOK, nil)
	hardware := createHelpCenter(t, api, admin, "Hardware", "hardware")
	kbCall(t, api, http.MethodPatch, "/api/v1/help-centers/"+hardware.ID, map[string]any{"show_author": true}, admin, http.StatusOK, nil)
	billing := kbCollection(t, api, admin, map[string]any{"name": "Billing"})
	cables := kbCollection(t, api, admin, map[string]any{"name": "Cables", "help_center_ids": []string{hardware.ID}})
	article := kbArticle(t, api, admin, map[string]any{"collection_id": billing.ID, "title": "Pay by card", "status": "published", "body_md": "Any card works.", "tags": []string{"cards"}})
	kbCall(t, api, http.MethodPost, "/api/v1/kb/articles/"+article.ID+"/translations", map[string]any{"locale": "fr", "title": "Payer par carte", "status": "published",
		"body_md": "Toute carte."}, admin, http.StatusCreated, nil)
	plug := kbArticle(t, api, admin, map[string]any{"collection_id": cables.ID, "title": "Plug it in", "status": "published", "body_md": "Firmly."})
	paths := []string{"/", "/solutions", "/c/billing", fmt.Sprintf("/a/%d-%s", article.Number, article.Slug), fmt.Sprintf("/a/%d-%s/print", article.Number, article.Slug),
		fmt.Sprintf("/a/%d-%s.md", article.Number, article.Slug), "/search?q=card", "/search?q=nothing-here", "/missing-page", "/llms.txt", "/sitemap.xml", "/robots.txt",
		"/fr", fmt.Sprintf("/fr/a/%d-payer-par-carte", article.Number), fmt.Sprintf("/fr/a/%d-payer-par-carte.md", article.Number), "/fr/search?q=carte",
		"/hardware", "/hardware/solutions", fmt.Sprintf("/hardware/a/%d-%s", plug.Number, plug.Slug), fmt.Sprintf("/hardware/a/%d-%s.md", plug.Number, plug.Slug),
		"/hardware/llms.txt", "/hardware/sitemap.xml"}
	for _, names := range []map[string]any{
		{"display_name": "", "public_name": nil},
		{"display_name": address, "public_name": nil},
		{"display_name": "Jane " + address, "public_name": nil},
		{"display_name": address, "public_name": "Jane from Support"},
	} {
		setMyNames(t, api, admin, names)
		for _, path := range paths {
			response := visit(site, base+path, "192.0.2.92")
			body := response.Body.String()
			if strings.Contains(body, address) || strings.Contains(body, "private-mail.example") {
				t.Errorf("names %v: %s (%d) holds the team member's address:\n%s", names, path, response.Code, body)
			}
		}
	}
	// The last names give the author a public name: the article page shows it.
	wantPage(t, visit(site, fmt.Sprintf("%s/a/%d-%s", base, article.Number, article.Slug), "192.0.2.92"), http.StatusOK, []string{"By Jane from Support"}, nil)
}
