package ai

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// chatPhone and numberPattern read ASCII. unicodeNumbers finds what they cannot: a number written with
// another script's digits, Unicode spaces or dashes, fullwidth brackets, or characters that do not show.
// It rewrites such a run in ASCII and leaves the judging to those patterns, so a number is held to the
// same rule however it is written. It does not guess what a figure means; the three forms below that text
// writes for amounts, ranges and dates stay as they are, and the patterns go on reading them as before.

// unicodeNumber is a run of digits and separators that holds a character other than ASCII: as the text
// writes it, and folded to ASCII.
type unicodeNumber struct{ written, folded string }

const longDashes = "\u2012\u2013\u2014\u2015"

var (
	// groupedAmount: a thousands group between no-break or thin spaces ("100 000", "1 299.50"), as many languages
	// write it, with the list mark, bracket or full stop a sentence puts beside it.
	groupedAmount = regexp.MustCompile(`^(?:\d{1,2}[.)]\s)?[\s(-]*[1-9]\d{0,2}(?:[\x{a0}\x{202f}\x{2009}]\d{3})+(?:[.,]\d{1,2})?[\s().,-]*$`)
	// dashedGroups: three groups or more joined by long dashes ("0987–654–321"). Two are a range
	// ("2024–2026"), and a dash with spaces around it separates two things ("0912 345 678 – 24/7").
	dashedGroups = regexp.MustCompile(`\(?\d+\)?(?:[` + longDashes + `]\(?\d+\)?){2,}`)
	realDate     = regexp.MustCompile(`^(?:(?:19|20)\d\d\D(?:0?[1-9]|1[0-2])\D(?:0?[1-9]|[12]\d|3[01])|(?:0?[1-9]|[12]\d|3[01])\D(?:0?[1-9]|[12]\d|3[01])\D(?:19|20)\d\d)$`)
	digitGroup   = regexp.MustCompile(`\d+`)
)

// foldNumberRune is r in ASCII when a number may be written with it, unicode.ReplacementChar when not,
// and -1 for a character that does not show. A Unicode space or long dash stays itself: what it means
// depends on the groups around it (foldNumber).
func foldNumberRune(r rune) rune {
	switch {
	case r < utf8.RuneSelf:
		if phoneByte(byte(r)) {
			return r
		}
	case unicode.Is(unicode.Nd, r):
		return digitValue(r)
	case unicode.Is(unicode.Zs, r), strings.ContainsRune(longDashes, r):
		return r
	case unicode.Is(unicode.Cf, r), unicode.Is(unicode.Variation_Selector, r), r == '\u034f':
		return -1
	case unicode.Is(unicode.Pd, r), r == '\u2212':
		return '-'
	case strings.ContainsRune("（）＋．", r):
		return r - '！' + '!'
	}
	return unicode.ReplacementChar
}

// digitValue is a decimal digit of any script as ASCII: each range of unicode.Nd starts at a zero and
// holds whole sets of ten.
func digitValue(r rune) rune {
	for _, digits := range unicode.Nd.R16 {
		if r >= rune(digits.Lo) && r <= rune(digits.Hi) {
			return '0' + (r-rune(digits.Lo))%10
		}
	}
	for _, digits := range unicode.Nd.R32 {
		if r >= rune(digits.Lo) && r <= rune(digits.Hi) {
			return '0' + (r-rune(digits.Lo))%10
		}
	}
	return unicode.ReplacementChar
}

// foldNumber writes a run of foldNumberRune characters in ASCII, as far as its groups are one number.
func foldNumber(run string) string {
	run = dashedGroups.ReplaceAllStringFunc(run, func(groups string) string {
		if realDate.MatchString(strings.Trim(groups, "()")) {
			return groups
		}
		return strings.Map(func(r rune) rune {
			if r >= utf8.RuneSelf {
				return '-'
			}
			return r
		}, groups)
	})
	parts := strings.FieldsFunc(run, func(r rune) bool { return strings.ContainsRune(longDashes, r) })
	for i, part := range parts {
		if groupedAmount.MatchString(part) {
			continue
		}
		parts[i] = strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Zs, r) {
				return ' '
			}
			return r
		}, part)
	}
	return strings.Join(parts, "–")
}

func unicodeNumbers(text string) []unicodeNumber {
	var found []unicodeNumber
	var folded strings.Builder
	start, digits, other := -1, 0, false
	flush := func(end int) {
		if start >= 0 && other && digits >= 6 {
			found = append(found, unicodeNumber{written: strings.TrimSpace(text[start:end]), folded: foldNumber(folded.String())})
		}
		folded.Reset()
		start, digits, other = -1, 0, false
	}
	for at, r := range text {
		f := foldNumberRune(r)
		if f == unicode.ReplacementChar {
			if start >= 0 {
				flush(at)
			}
			continue
		}
		if start < 0 {
			start = at
		}
		other = other || r >= utf8.RuneSelf
		if f >= '0' && f <= '9' {
			digits++
		}
		if f >= 0 {
			folded.WriteRune(f)
		}
	}
	if start >= 0 {
		flush(len(text))
	}
	return found
}

// figuresFrom says whether number is a real date, or every group of its digits is a figure of its own in the
// articles: plan sizes or a known hotline with its hours, which an answer joined ("10–50–200 seats"). Short
// groups alone ("09 87 65") are too common to say so.
func (f *chatFilter) figuresFrom(number string) bool {
	if realDate.MatchString(number) {
		return true
	}
	if f.groups == nil {
		f.groups = map[string]bool{}
		for _, group := range digitGroup.FindAllString(f.text, -1) {
			f.groups[group] = true
		}
		for _, run := range unicodeNumbers(f.text) {
			for _, group := range digitGroup.FindAllString(run.folded, -1) {
				f.groups[group] = true
			}
		}
	}
	long := false
	for _, group := range digitGroup.FindAllString(number, -1) {
		if !f.groups[group] {
			return false
		}
		long = long || len(group) >= 3
	}
	return long
}
