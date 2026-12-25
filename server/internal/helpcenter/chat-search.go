package helpcenter

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// Search in the help chat's frame (#344): a widget on a team's site finds an article without asking the
// AI and opens it inside the frame. A search there is the help center's search (SearchHelpCenterIn, the
// same words, language and articles), its first ChatSearchResults, read as anyone: a frame never carries
// a signed-in customer. Typing searches without keeping anything; Enter keeps the search the way the
// results page does, and an article opened from a list that was not kept keeps it then, once.

// ChatSearchResults is how many articles a search in the chat shows: the help center search's first.
const ChatSearchResults = 3

// ChatFound is one article a search in the chat found: Frame opens it in the chat's frame (with the
// search it came from), Page on the help center in a new tab.
type ChatFound struct {
	Number int64  `json:"number"`
	Title  string `json:"title"`
	Folder string `json:"folder"`
	Frame  string `json:"frame"`
	Page   string `json:"page"`
}

// ChatSearch is a search in the chat: the words, the articles found and the help center's results page.
type ChatSearch struct {
	Query   string      `json:"query"`
	Results []ChatFound `json:"results"`
	All     string      `json:"all"`
}

// chatView is the view of help center at in language lang ("" the primary one) the chat's routes read
// through: its ids, languages and addresses.
func chatView(at channels.HelpCenter, lang string) view {
	v := view{site: domain.HelpCenterSite{WorkspaceID: at.WorkspaceID, HelpCenterID: at.HelpCenterID, Languages: at.Languages, Locale: at.Look.Lang},
		base: at.Base, address: at.Address}
	return v.in(lang)
}

// SearchForChat runs a search of the chat's frame on help center at in language lang. With keep (the
// visitor pressed Enter) a reader's search is kept as the results page keeps it, and the frame links
// carry it; otherwise each link carries the signed search, kept only if the article is opened.
// framePath is the frame's article address below the help center, which the number follows; frameQuery
// what each link adds (the channel, the language).
func (s *Site) SearchForChat(request *http.Request, at channels.HelpCenter, lang, query string, keep bool, framePath, frameQuery string) (ChatSearch, error) {
	v := chatView(at, lang)
	answer := ChatSearch{Query: query, Results: []ChatFound{}, All: v.rootAddress + "/search?q=" + url.QueryEscape(query)}
	if utf8.RuneCountInString(query) < minSuggestChars {
		return answer, nil
	}
	ctx := request.Context()
	articles, err := s.config.Store.SearchHelpCenterIn(ctx, at.WorkspaceID, at.HelpCenterID, v.lang, query, ChatSearchResults)
	if err != nil {
		return answer, err
	}
	if len(articles) == 0 {
		// Enter on words that found nothing is kept too, as the results page keeps it: it is what
		// Searches that found no article lists.
		if keep && s.logsSearch(request, query) {
			s.logSearch(request, v, query, 0)
		}
		return answer, nil
	}
	t, err := s.loadTree(ctx, v)
	if err != nil {
		return answer, err
	}
	carry := ""
	if keep && s.logsSearch(request, query) {
		carry = strings.TrimPrefix(s.logSearch(request, v, query, len(articles)), "?")
	} else if token := s.suggestToken(v, query, len(articles), s.suggestBucket()); token != "" {
		carry = strings.TrimPrefix(token, "?")
	}
	for _, article := range articles {
		frame := at.Base + framePath + strconv.FormatInt(article.Number, 10) + "?" + frameQuery
		if carry != "" {
			frame += "&" + carry
		}
		found := ChatFound{Number: article.Number, Title: article.Title, Frame: frame, Page: v.rootAddress + ArticlePath(article.Number, article.Slug)}
		if carry != "" {
			// The help center's own page counts the article opened from the search, as from its results.
			found.Page += "?" + carry
		}
		if collection := t.byID[article.CollectionID]; collection != nil {
			found.Folder = collection.Name
		}
		answer.Results = append(answer.Results, found)
	}
	return answer, nil
}

// ChatArticle is an article as the chat's frame shows it: the words of the help center page, the text
// rendered as the page renders it.
type ChatArticle struct {
	Title, Collection   string
	Updated, UpdatedISO string
	UpdatedLabel        string
	Body                template.HTML
	// Page is the article on the help center.
	Page string
	// Kept is the address without the search it was opened from, once that is counted; "" when the
	// request carried none.
	Kept string
}

// ArticleForChat reads article number of help center at, in language lang, for the chat's frame: only
// an article anyone may read on the help center (a frame carries no signed-in customer). A search the
// address carries (s, or sq) counts the article opened from it and Kept says where to move. found is
// false for any other article.
func (s *Site) ArticleForChat(request *http.Request, at channels.HelpCenter, lang string, number int64) (ChatArticle, bool, error) {
	v := chatView(at, lang)
	ctx := request.Context()
	article, err := s.config.Store.HelpCenterArticleIn(ctx, at.WorkspaceID, at.HelpCenterID, number, v.lang)
	if errors.Is(err, domain.ErrKBArticleNotFound) {
		return ChatArticle{}, false, nil
	}
	if err != nil {
		return ChatArticle{}, false, err
	}
	query := request.URL.Query()
	if value := query.Get(searchParam); value != "" {
		s.openedFromSearch(request, v, value, article.ID)
	} else if value := query.Get(suggestParam); value != "" {
		s.openedFromSuggestion(request, v, value, article.ID)
	}
	found := ChatArticle{Title: article.Title, Page: v.rootAddress + ArticlePath(article.Number, article.Slug), UpdatedLabel: v.text.Updated,
		Updated: article.UpdatedAt.Format(v.text.DateFormat), UpdatedISO: article.UpdatedAt.Format(time.RFC3339)}
	if query.Has(searchParam) || query.Has(suggestParam) {
		query.Del(searchParam)
		query.Del(suggestParam)
		// A channel route sees its path below the help center; the address the browser goes to has its base.
		found.Kept = at.Base + strings.TrimPrefix(request.URL.Path, at.Base) + "?" + query.Encode()
		return found, true, nil
	}
	t, err := s.loadTree(ctx, v)
	if err != nil {
		return ChatArticle{}, false, err
	}
	if collection := t.byID[article.CollectionID]; collection != nil {
		found.Collection = collection.Name
	}
	found.Body = s.renders.article(at.WorkspaceID, article.Number, at.Base, textKey(v.locale()), article.BodyMD, article.Videos...).body
	return found, true, nil
}
