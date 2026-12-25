package helpcenter

import (
	"strings"
	"unicode"
)

// Segment is a piece of a title or an excerpt: plain text, and whether the search matched it. A
// page shows a matched piece in <mark>; the pieces joined in order are the text. No HTML is made
// from a text here, so a title that holds <script> stays text on every surface that shows it.
type Segment struct {
	T string `json:"t"`
	M bool   `json:"m"`
}

// maxSegments bounds the pieces of one text, so a text of a repeated word cannot make a long answer.
const maxSegments = 80

// sqlPunctuation is the ASCII punctuation kb_search_vector turns into a space before it splits a text
// into words (the migration of the knowledge base); a query is split the same way.
const sqlPunctuation = "!\"#$%&'()*+,/:;<=>?@[\\]^_`{|}~-"

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

// queryWords are the words of a search the way the database reads them (store.kbQuery): the text
// split at spaces and punctuation, lower case, each one matching every word that starts with it.
func queryWords(query string) [][]rune {
	var words [][]rune
	for _, field := range strings.FieldsFunc(query, func(r rune) bool { return !isWordRune(r) || strings.ContainsRune(sqlPunctuation, r) }) {
		words = append(words, lowerRunes(field))
	}
	return words
}

func lowerRunes(text string) []rune {
	runes := []rune(text)
	for i, r := range runes {
		runes[i] = unicode.ToLower(r)
	}
	return runes
}

// markWords splits text into the pieces the search matched and the rest, matching what
// SearchHelpCenterIn matches and no more: a word that starts with a word of the query, and, for a
// title, the whole query anywhere inside it (title ILIKE '%query%'). Letters are compared in lower
// case, accents kept, as the database's 'simple' search does. A text with no match is one piece.
func markWords(text, query string, title bool) []Segment {
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	lower := make([]rune, len(runes))
	for i, r := range runes {
		lower[i] = unicode.ToLower(r)
	}
	marked := make([]bool, len(runes))
	words := queryWords(query)
	if len(words) > 0 {
		for start := 0; start < len(runes); {
			if !isWordRune(runes[start]) || strings.ContainsRune(sqlPunctuation, runes[start]) {
				start++
				continue
			}
			end := start
			for end < len(runes) && isWordRune(runes[end]) && !strings.ContainsRune(sqlPunctuation, runes[end]) {
				end++
			}
			for _, word := range words {
				if len(word) <= end-start && string(lower[start:start+len(word)]) == string(word) {
					for i := start; i < start+len(word); i++ {
						marked[i] = true
					}
				}
			}
			start = end
		}
	}
	if whole := lowerRunes(strings.Join(strings.Fields(query), " ")); title && len(whole) > 0 {
		for at := 0; at+len(whole) <= len(lower); at++ {
			if string(lower[at:at+len(whole)]) == string(whole) {
				for i := at; i < at+len(whole); i++ {
					marked[i] = true
				}
			}
		}
	}
	var segments []Segment
	for from := 0; from < len(runes); {
		to := from
		for to < len(runes) && marked[to] == marked[from] {
			to++
		}
		if len(segments) == maxSegments-1 {
			// The rest is one piece, so a long text is never cut.
			segments = append(segments, Segment{T: string(runes[from:])})
			break
		}
		segments = append(segments, Segment{T: string(runes[from:to]), M: marked[from]})
		from = to
	}
	return segments
}

// plainSegments is a text with nothing matched.
func plainSegments(text string) []Segment {
	if text == "" {
		return nil
	}
	return []Segment{{T: text}}
}
