package helpcenter

import (
	"fmt"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// byAuthorTexts write who wrote an article in its page's meta line, in each language the pages are
// written in (textKey); %s is the author's public name. A language without one uses its language's or
// English, as the rest of the page does.
var byAuthorTexts = map[string]string{
	"en": "By %s", "fr": "Par %s", "de": "Von %s", "es": "Por %s", "it": "Di %s", "pt": "Por %s", "pt-br": "Por %s",
	"nl": "Door %s", "ja": "作成者: %s", "zh-cn": "作者：%s", "ko": "작성자: %s", "vi": "Tác giả: %s", "pl": "Autor: %s",
	"sv": "Av %s", "ru": "Автор: %s",
}

// byAuthor is the meta line's "By <author>" of article on a help center that shows authors, "" when it
// shows none: the help center does not show authors, or the article has no author with a name to show
// (store helpCenterAuthorName, which never gives an email address).
func (v view) byAuthor(article domain.PublicKBArticle) string {
	if !v.site.ShowAuthor || article.Author == "" {
		return ""
	}
	format, ok := byAuthorTexts[textKey(v.locale())]
	if !ok {
		format = byAuthorTexts["en"]
	}
	return fmt.Sprintf(format, article.Author)
}
