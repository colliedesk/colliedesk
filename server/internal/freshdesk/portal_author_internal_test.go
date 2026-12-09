package freshdesk

import (
	"os"
	"strings"
	"testing"
)

// The article page names its author outside the article's text in the default theme's fixture; the
// same page without that line, or with the name only in the article's body, its header, footer or a
// script, does not.
func TestPageNamesAuthorReadsOnlyTheAuthorLine(t *testing.T) {
	read := func(name string) string {
		page, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(page)
	}
	body := htmlWords(`<h2>Steps</h2><p>Open <b>Settings</b> and choose <a href="https://acme.example/reset">Reset</a>.</p>`)
	withAuthor, without := read("portal-article-author.html"), read("portal-article.html")
	for _, c := range []struct {
		name, page, author string
		want               bool
	}{
		{"author line", withAuthor, "Alice Agent", true},
		{"author line, other case", withAuthor, "alice agent", true},
		{"no author line", without, "Alice Agent", false},
		{"someone else", withAuthor, "Bob Former", false},
		{"name only in the body", strings.Replace(without, "and choose", "and Alice Agent chooses", 1), "Alice Agent", false},
		{"name only in a script", without, "Someone Else", false},
		{"name only in the footer", strings.Replace(without, "Contact us", "Alice Agent", 1), "Alice Agent", false},
		{"name only in the header", strings.Replace(without, ">Solutions</a></nav>", ">Alice Agent</a></nav>", 1), "Alice Agent", false},
		{"name split over inline elements", strings.Replace(withAuthor, "Created by: Alice   Agent", "Created by: <b>Alice</b> Agent", 1), "Alice Agent", true},
		{"body without its class", strings.Replace(strings.Replace(without, `class="article-body"`, `class="content"`, 1), "and choose", "and Alice Agent chooses", 1), "Alice Agent", false},
	} {
		b := body
		if strings.Contains(c.page, "Alice Agent chooses") {
			b = strings.Replace(body, "and choose", "and Alice Agent chooses", 1)
		}
		if got := pageNamesAuthor(strings.NewReader(c.page), c.author, b); got != c.want {
			t.Errorf("%s: pageNamesAuthor = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestWritePortalAuthorLines(t *testing.T) {
	var b strings.Builder
	writePortalAuthor(&b, &PortalAuthorReport{PortalSettingReport: PortalSettingReport{State: PortalSettingNotShown, Detail: "left off; the old article page showed no author."}, Unlinked: 2})
	want := "- Article author: left off; the old article page showed no author.\n- 2 articles have no author here: their Freshdesk authors have no account. Invite them, then run the import again.\n"
	if b.String() != want {
		t.Fatalf("lines = %q", b.String())
	}
	b.Reset()
	writePortalAuthor(&b, &PortalAuthorReport{PortalSettingReport: PortalSettingReport{State: PortalSettingAlreadySet}, Unlinked: 1})
	if !strings.HasSuffix(b.String(), "- 1 article has no author here: its Freshdesk author has no account. Invite them, then run the import again.\n") {
		t.Fatalf("lines = %q", b.String())
	}
	b.Reset()
	writePortalAuthor(&b, nil)
	if b.Len() != 0 {
		t.Fatalf("nil wrote %q", b.String())
	}
}
