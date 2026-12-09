package helpcenter

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
)

// searchContactPath, below the root of a help center's pages, counts a click on the contact link under
// a search that found nothing, then moves the reader to the help center's own contact link. It lies
// below /search, a route no help center handle can take (domain.ReservedHelpCenterHandles).
const searchContactPath = "/search/contact"

// searchContactText is the words of the block under a search that found nothing, in one language.
// Subject holds the words searched for (%s). The link reads as the "Still need help?" block's contact
// link ("Contact us"): the workspace's name is how the team knows itself, not always what readers of
// the help center call it, and a help center title ("… Help Center") does not read as a name to
// contact. A language without a set uses its language's or English (textKey).
type searchContactText struct {
	Title, Subject string
}

var searchContactTexts = map[string]searchContactText{
	"en":    {Title: "Can’t find it?", Subject: "Can’t find: %s"},
	"fr":    {Title: "Vous ne trouvez pas ?", Subject: "Introuvable : %s"},
	"de":    {Title: "Nicht gefunden?", Subject: "Nicht gefunden: %s"},
	"es":    {Title: "¿No lo encuentras?", Subject: "No encuentro: %s"},
	"it":    {Title: "Non lo trovi?", Subject: "Non trovo: %s"},
	"pt":    {Title: "Não encontra?", Subject: "Não encontro: %s"},
	"pt-br": {Title: "Não encontrou?", Subject: "Não encontrei: %s"},
	"nl":    {Title: "Niet gevonden?", Subject: "Niet gevonden: %s"},
	"ja":    {Title: "見つかりませんか？", Subject: "見つかりません: %s"},
	"zh-cn": {Title: "没有找到？", Subject: "没有找到：%s"},
	"ko":    {Title: "찾을 수 없나요?", Subject: "찾을 수 없음: %s"},
	"vi":    {Title: "Không tìm thấy?", Subject: "Không tìm thấy: %s"},
	"pl":    {Title: "Nie możesz znaleźć?", Subject: "Nie mogę znaleźć: %s"},
	"sv":    {Title: "Hittar du inte?", Subject: "Hittar inte: %s"},
	"ru":    {Title: "Не нашли?", Subject: "Не могу найти: %s"},
}

func searchContactTextFor(locale string) searchContactText {
	if text, ok := searchContactTexts[textKey(locale)]; ok {
		return text
	}
	return searchContactTexts["en"]
}

// searchContact is the block under a search that found nothing: the team's contact link, as a plain link.
// Counted is true when the link goes through searchContactPath, which search engines need not follow.
type searchContact struct {
	Title, URL, Label string
	Counted           bool
}

// searchContactOf is the block for a search of query that found nothing on a page whose brand is data;
// nil when the help center shows no contact link. A mail to the team's address starts with the words
// searched for, unless the address carries its own subject or body. kept is what the result links of a
// kept search carry (logSearch): the link then goes through searchContactPath of root, which counts the
// click before it moves the reader on; "" links the contact address itself.
func searchContactOf(data page, query, locale, root, kept string) *searchContact {
	contact := data.Contact
	if contact == nil {
		return nil
	}
	block := &searchContact{Title: searchContactTextFor(locale).Title, URL: searchContactURL(contact.URL, query, locale),
		Label: stillHelpTextFor(locale).Contact}
	if kept != "" {
		block.URL, block.Counted = root+searchContactPath+kept+"&"+url.Values{"q": {query}}.Encode(), true
	}
	return block
}

// searchContactURL is where the contact link under a search of query that found nothing leads: contact
// itself, with a subject holding the words when it is a mail to an address that sets none.
func searchContactURL(contact, query, locale string) string {
	if query == "" || !strings.HasPrefix(strings.ToLower(contact), mailto) || strings.Contains(contact, "?") {
		return contact
	}
	return contact + "?subject=" + mailtoEscape(fmt.Sprintf(searchContactTextFor(locale).Subject, query))
}

// searchContactClick answers searchContactPath: a 303 to the help center's contact link, built from
// its settings only (never from the request, so it opens no other address), with the subject of the
// words in q. A reader's first click from a kept search that found nothing, within 24 hours, is counted
// on that search (Store.ContactKBSearch, as the help center's reader). A help center that shows no
// contact link answers its 404 page. The answer has no body, so the pages' policy is unchanged.
func (s *Site) searchContactClick(response http.ResponseWriter, request *http.Request, v view) {
	contact := v.brand.contact
	if contact == "" {
		s.writeSiteNotFound(response, v)
		return
	}
	if value := request.URL.Query().Get(searchParam); value != "" {
		if searchID, ok := s.readersSearch(request, v, value); ok {
			if err := s.config.Store.ContactKBSearch(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, searchID); err != nil {
				log.Printf("help center: record a contact click from a search of workspace %s: %v", v.site.WorkspaceID, err)
			}
		}
	}
	header := response.Header()
	securityHeaders(header)
	header.Set("Cache-Control", "no-store")
	header.Set("X-Robots-Tag", "noindex")
	header.Set("Location", searchContactURL(contact, searchWords(request), v.locale()))
	response.WriteHeader(http.StatusSeeOther)
}
