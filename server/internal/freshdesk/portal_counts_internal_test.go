package freshdesk

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// The counts fixture is the default theme's home page with its knowledge base: each folder's name link
// holds its number in a span, a "View all N" link follows, category headings show none. Links in a
// script, the header or the footer are not folder links.
func TestParsePortalHomeReadsTheFolderLinks(t *testing.T) {
	file, err := os.Open("testdata/portal-home-counts.html")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	page := parsePortalHome(file)
	want := []portalFolderLink{
		{ID: 1, Category: true, Text: "Getting started", Lead: "Getting started"},
		{ID: 11, Text: "Basics 3", CountText: "3", Lead: "Basics 3"},
		{ID: 11, Text: "View all 3"},
		{ID: 2, Category: true, Text: "Billing", Lead: "Billing"},
		{ID: 21, Text: "Invoices 1", CountText: "1", Lead: "Invoices 1"},
		{ID: 21, Text: "View all 1"},
		{ID: 99, Text: "A folder the import does not know 12"},
	}
	// The Lead of a link that is not alone in its parent is that parent's text, or none when longer
	// than maxFolderLead; compare the rest field by field.
	if len(page.Folders) != len(want) {
		t.Fatalf("folders:\n got %+v\nwant %+v", page.Folders, want)
	}
	for i, got := range page.Folders {
		w := want[i]
		if got.ID != w.ID || got.Category != w.Category || got.Text != w.Text || got.CountText != w.CountText || w.Lead != "" && got.Lead != w.Lead {
			t.Errorf("folder %d = %+v, want %+v", i, got, w)
		}
	}
	// The header and footer are read as before.
	if len(page.Anchors) != 18 {
		t.Errorf("anchors = %d", len(page.Anchors))
	}
}

func TestPortalFolderOf(t *testing.T) {
	for href, want := range map[string]struct {
		id       int64
		category bool
		ok       bool
	}{
		"/support/solutions/folders/11":                         {11, false, true},
		"/fr/support/solutions/folders/11-bases/":               {11, false, true},
		"https://help.acme.example/support/solutions/2-billing": {2, true, true},
		"/pt-BR/support/solutions/2":                            {2, true, true},
		"/support/solutions/articles/101-welcome":               {},
		"/support/solutions":                                    {},
		"/support/solutions/folders/11/edit":                    {},
		"javascript:/support/solutions/folders/11":              {},
	} {
		id, category, ok := portalFolderOf(href)
		if id != want.id || category != want.category || ok != want.ok {
			t.Errorf("%s = %d %v %v, want %+v", href, id, category, ok, want)
		}
	}
}

// A folder shows a number by a span of its own, by its name and a number beside it in its link or its
// parent (in brackets or not), never by a view-all link alone; at least half the known folders must.
func TestCountsShown(t *testing.T) {
	// Folders by id; a category link is left out before its name is looked up.
	names := func(id int64) string {
		return map[int64]string{11: "Basics", 21: "Invoices", 31: "Account (EU)", 41: "Invoices 2024"}[id]
	}
	for _, c := range []struct {
		name  string
		links []portalFolderLink
		want  portalCounts
		shown bool
	}{
		{"span", []portalFolderLink{{ID: 11, Text: "Basics 3", CountText: "3"}, {ID: 21, Text: "Invoices"}}, portalCounts{2, 1, true}, true},
		{"brackets in the link", []portalFolderLink{{ID: 11, Text: "basics (3)"}, {ID: 21, Text: "Invoices [1,204]"}}, portalCounts{2, 2, true}, true},
		{"number in the parent", []portalFolderLink{{ID: 31, Text: "Account (EU)", Lead: "Account (EU) 7"}}, portalCounts{1, 1, true}, true},
		{"number first", []portalFolderLink{{ID: 11, Text: "Basics", Lead: "12 Basics"}}, portalCounts{1, 1, true}, true},
		{"view all alone", []portalFolderLink{{ID: 11, Text: "Basics"}, {ID: 11, Text: "View all 3"}}, portalCounts{1, 0, false}, false},
		{"less than half", []portalFolderLink{{ID: 1, Category: true, Text: "Getting started"}, {ID: 11, Text: "Basics", CountText: "3"},
			{ID: 21, Text: "Invoices"}, {ID: 31, Text: "Account (EU)"}}, portalCounts{3, 1, true}, false},
		{"no number", []portalFolderLink{{ID: 11, Text: "Basics", Lead: "Basics Read the basics"}, {ID: 41, Text: "Invoices 2024"}}, portalCounts{2, 0, false}, false},
		{"unknown folder", []portalFolderLink{{ID: 99, Text: "Other 4", CountText: "4"}}, portalCounts{0, 0, false}, false},
		// Freshdesk shows the count beside folders only: category headings never weigh against them.
		{"more categories than folders", []portalFolderLink{{ID: 1, Category: true, Text: "Getting started"}, {ID: 2, Category: true, Text: "Billing"},
			{ID: 3, Category: true, Text: "Account"}, {ID: 4, Category: true, Text: "Security"},
			{ID: 11, Text: "Basics 3", CountText: "3"}, {ID: 21, Text: "Invoices 1", CountText: "1"}, {ID: 31, Text: "Account (EU) 2", CountText: "2"}},
			portalCounts{3, 3, true}, true},
		{"none", nil, portalCounts{}, false},
	} {
		got := countsShown(c.links, names)
		if !reflect.DeepEqual(got, c.want) || got.shown() != c.shown {
			t.Errorf("%s: %+v shown %v, want %+v %v", c.name, got, got.shown(), c.want, c.shown)
		}
	}
}

// A number inside a script or a template is not markup, and a parent too long to be a folder's name
// and number gives no Lead.
func TestParsePortalHomeFolderEdges(t *testing.T) {
	page := parsePortalHome(strings.NewReader(`<body><main>` +
		`<template><a href="/support/solutions/folders/11">Basics <span>3</span></a></template>` +
		`<div><a href="/support/solutions/folders/21">Invoices</a><script>var n = 9;</script></div>` +
		`<p>` + strings.Repeat("word ", 50) + `<a href="/support/solutions/folders/31">Account</a> 7</p>` +
		`</main></body>`))
	if len(page.Folders) != 2 {
		t.Fatalf("folders = %+v", page.Folders)
	}
	if got := page.Folders[0]; got.ID != 21 || got.Lead != "Invoices" {
		t.Errorf("script text read: %+v", got)
	}
	if got := page.Folders[1]; got.ID != 31 || got.Lead != "" {
		t.Errorf("long parent read: %+v", got)
	}
}
