package helpcenter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// suggestPath is where a help center answers the words typed so far.
	suggestPath = "/search/suggest"
	// suggestResults is how many articles the list shows: the first of the results page's.
	suggestResults = 8
	// suggestExcerptChars is how much of the first line of an article the list shows.
	suggestExcerptChars = 120
	// minSuggestChars is how many characters start a list.
	minSuggestChars = 2
)

// suggestion is one article of the list. A page shows each piece of title and excerpt as text, a
// matched one in <mark>.
type suggestion struct {
	Title      []Segment `json:"title"`
	URL        string    `json:"url"`
	Collection string    `json:"collection"`
	Excerpt    []Segment `json:"excerpt"`
}

type suggestions struct {
	Query   string       `json:"query"`
	Label   string       `json:"label"`
	Results []suggestion `json:"results"`
}

func (s *Site) now() time.Time {
	if s.config.Now != nil {
		return s.config.Now()
	}
	return time.Now()
}

// suggestBucket is the hour the answer belongs to: a link in it is valid for the hour and the next,
// and the ETag changes with it, so a cached answer never keeps a link that has expired.
func (s *Site) suggestBucket() int64 { return s.now().Unix() / 3600 }

// suggest answers the words typed so far with the first articles of the results page for them (the
// same search, language and visibility: SearchHelpCenterIn on this help center), as JSON. It writes
// nothing and counts no search: the links carry a signed token, and a reader who opens one counts it
// (openedFromSuggestion). The answer is the same for everyone, so it is cached like the pages.
func (s *Site) suggest(response http.ResponseWriter, request *http.Request, v view) {
	query := searchWords(request)
	bucket := s.suggestBucket()
	sum := sha256.Sum256([]byte(v.etag + "\x00" + query + "\x00" + strconv.FormatInt(bucket, 10)))
	if fresh(response, request, `"`+hex.EncodeToString(sum[:12])+`"`) {
		return
	}
	words := suggestTextFor(v.locale())
	answer := suggestions{Query: query, Label: words.None, Results: []suggestion{}}
	if utf8.RuneCountInString(query) >= minSuggestChars {
		articles, err := s.config.Store.SearchHelpCenterIn(request.Context(), v.site.WorkspaceID, v.site.HelpCenterID, v.lang, query, suggestResults)
		if err != nil {
			s.writeError(response, err)
			return
		}
		var t tree
		if len(articles) > 0 {
			if t, err = s.loadTree(request.Context(), v); err != nil {
				s.writeError(response, err)
				return
			}
		}
		token := s.suggestToken(v, query, len(articles), bucket)
		for _, article := range articles {
			item := suggestion{Title: markWords(article.Title, query, true), URL: v.root + ArticlePath(article.Number, article.Slug) + token,
				Excerpt: markWords(excerpt(article.Excerpt, suggestExcerptChars), query, false)}
			if collection := t.byID[article.CollectionID]; collection != nil {
				item.Collection = collection.Name
			}
			answer.Results = append(answer.Results, item)
		}
		switch len(answer.Results) {
		case 0:
		case 1:
			answer.Label = words.One
		default:
			answer.Label = fmt.Sprintf(words.N, len(answer.Results))
		}
	}
	body, err := json.Marshal(answer)
	if err != nil {
		s.writeError(response, err)
		return
	}
	header := response.Header()
	securityHeaders(header)
	header.Set("Content-Type", "application/json; charset=utf-8")
	header.Set("Content-Length", strconv.Itoa(len(body)))
	if v.site.Trial {
		header.Set("X-Robots-Tag", "noindex")
	}
	response.WriteHeader(http.StatusOK)
	if request.Method != http.MethodHead {
		_, _ = response.Write(body)
	}
}

// isSuggestPath reports whether sub, the path below a help center's root, is its suggestions.
func isSuggestPath(sub string) bool { return strings.HasSuffix(sub, suggestPath) }
