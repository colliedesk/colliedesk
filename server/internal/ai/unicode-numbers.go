package ai

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// chatPhone reads ASCII. unicodePhones finds the phone numbers it cannot: written with another script's digits,
// Unicode spaces or dashes, fullwidth brackets, or characters that do not show. Prices, ranges, dates and counts
// are written with those too, so only a number that starts as a phone number does counts: "+" and a country code,
// or a 0 and the rest of an area or mobile code. The others are left to chatPhone, which goes on as before.

// unicodeNumber is a run of digits and separators that holds a character other than ASCII: as the text
// writes it, and in ASCII.
type unicodeNumber struct{ written, folded string }

// phoneStart is a phone number at the start of a run, after a list mark: "+84 912 345 678" (10 digits or more), or
// "0912 345 678" (8 or more). "09.00" is a time and "000 000" the end of an amount.
var phoneStart = regexp.MustCompile(`^\s*(?:\d{1,2}[.)]\s+)?[\s(.-]*(\+\(?[1-9][\d\s().-]*\d|0[1-9]\d[\d\s().-]*\d)`)

// foldNumberRune is r in ASCII when a number may be written with it, unicode.ReplacementChar when not, and -1 for a
// character that does not show.
func foldNumberRune(r rune) rune {
	switch {
	case r < utf8.RuneSelf:
		if phoneByte(byte(r)) {
			return r
		}
	case unicode.Is(unicode.Nd, r):
		return digitValue(r)
	case unicode.Is(unicode.Zs, r):
		return ' '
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

// unicodeNumbers are the runs of six digits or more that hold a character other than ASCII.
func unicodeNumbers(text string) []unicodeNumber {
	var found []unicodeNumber
	var folded strings.Builder
	start, digits, other := -1, 0, false
	flush := func(end int) {
		if start >= 0 && other && digits >= 6 {
			found = append(found, unicodeNumber{written: strings.TrimSpace(text[start:end]), folded: folded.String()})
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
	flush(len(text))
	return found
}

// unicodePhones are the runs of text that start as a phone number, with their digits.
func unicodePhones(text string) []unicodeNumber {
	var phones []unicodeNumber
	for _, number := range unicodeNumbers(text) {
		match := phoneStart.FindStringSubmatch(number.folded)
		if match == nil {
			continue
		}
		digits := onlyDigits(match[1])
		if len(digits) >= 10 || match[1][0] == '0' && len(digits) >= 8 {
			phones = append(phones, unicodeNumber{written: number.written, folded: digits})
		}
	}
	return phones
}

// besidePhone separates a number from its hours or from another number in one chatPhone match.
var besidePhone = regexp.MustCompile(`[()\n]|\s-\s`)

// phoneForms are the digits of a chatPhone match as a whole, and of each number in it.
func phoneForms(match string) []string {
	forms := []string{onlyDigits(match)}
	if parts := besidePhone.Split(match, -1); len(parts) > 1 {
		for _, part := range parts {
			if digits := onlyDigits(part); len(digits) >= 8 {
				forms = append(forms, digits)
			}
		}
	}
	return forms
}

// knownPhone says whether the known numbers (phoneForms) hold digits, or digits start with a known number, with or
// without its country code, and go on with what stands beside it: its hours ("0912 345 678 (24/7)") or another
// known number.
func knownPhone(digits string, known []string) bool {
	for {
		longest := 0
		for _, number := range known {
			if strings.Contains(number, digits) {
				return true
			}
			for n := min(len(number), len(digits)); n >= 8 && n > longest; n-- {
				if strings.HasSuffix(number, digits[:n]) {
					longest = n
				}
			}
		}
		if longest == 0 {
			return false
		}
		digits = digits[longest:]
		if len(digits) < 8 || digits[0] != '0' {
			return true // not another phone number (phoneStart)
		}
	}
}
