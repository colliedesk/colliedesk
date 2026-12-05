package helpcenter

import (
	"fmt"
	"strings"
)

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
type searchContact struct {
	Title, URL, Label string
}

// searchContactOf is the block for a search of query that found nothing on a page whose brand is data;
// nil when the workspace set up no contact link. A mail to the team's address starts with the words
// searched for, unless the address carries its own subject or body.
func searchContactOf(data page, query, locale string) *searchContact {
	contact := data.Contact
	if contact == nil {
		return nil
	}
	text := searchContactTextFor(locale)
	block := &searchContact{Title: text.Title, URL: contact.URL, Label: stillHelpTextFor(locale).Contact}
	if strings.HasPrefix(strings.ToLower(contact.URL), mailto) && !strings.Contains(contact.URL, "?") {
		block.URL = contact.URL + "?subject=" + mailtoEscape(fmt.Sprintf(text.Subject, query))
	}
	return block
}
