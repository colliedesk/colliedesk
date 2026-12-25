package ai

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// A phone number can be written with any script's decimal digits and with any Unicode space, dash or
// dot between its groups, or with invisible characters inside it ("0912 345 678" with no-break spaces,
// "０９１２–３４５–６７８", "٠٩١٢٣٤٥٦٧٨"). foldPhones writes all of them the one way chatPhone reads,
// for the answer and for the articles alike, so a number the articles hold in one form is known in any
// other and a made-up number is found however it is written.

// minPhoneDigits is how many digits a number has at least to be checked.
const minPhoneDigits = 6

// foldedText is a text as foldPhones writes it, with the bytes of the text each folded byte stands for:
// text[from[i]:to[i]] was written as folded[i]. Only its ASCII matters, so it is read a byte at a time.
type foldedText struct {
	folded   []byte
	from, to []int
}

// foldPhones reads text with every decimal digit as its ASCII digit, every digit-like symbol
// (superscript, subscript, circled, parenthesized) and Chinese numeral as its digit, every space and
// blank as ' ', every dash as '-', wave dashes as '~', dots and the Arabic decimal and thousands
// separators as '.', other brackets and the compatibility forms of + ( ) . as those, and what does not
// show dropped: format and control characters, combining marks (an underline, a keycap and its
// variation selector) and the ** of bold text. The folded text is only read for numbers, never shown,
// so dropping an accent is harmless.
func foldPhones(text string) foldedText {
	f := foldedText{folded: make([]byte, 0, len(text)), from: make([]int, 0, len(text)), to: make([]int, 0, len(text))}
	for at := 0; at < len(text); {
		if strings.HasPrefix(text[at:], "**") {
			at += 2
			continue
		}
		r, size := utf8.DecodeRuneInString(text[at:])
		end := at + size
		switch w := foldPhoneRune(r); {
		case w >= 0:
			if w >= utf8.RuneSelf {
				w = utf8.RuneSelf // any other character: no part of a number
			}
			f.folded, f.from, f.to = append(f.folded, byte(w)), append(f.from, at), append(f.to, end)
		case unicode.In(r, unicode.Mn, unicode.Me) && len(f.to) > 0:
			// A combining mark is part of the character before it (the keycap of "1️⃣").
			f.to[len(f.to)-1] = end
		}
		at = end
	}
	return f
}

// madeUpNumbers are the numbers of six digits or more in text, as text writes them, that known does not
// hold. ascii is the pattern of a number written in ASCII; folded is the same for folded text. What ascii
// finds must be known, whatever its shape. A number that only folding shows is also let through when it
// is no phone number (ordinaryFigure) or is a known number with a few digits next to it
// (knownWithRest): folding joins what stands around a dash or a no-break space, so "0912 345 678 – 24/7"
// would read as one long number. numbers are the known numbers, each whole.
func madeUpNumbers(text string, ascii, folded *regexp.Regexp, known func(digits string) bool, numbers func() []string) []string {
	if strings.IndexFunc(text, func(r rune) bool { f := foldPhoneRune(r); return f >= '0' && f <= '9' }) < 0 {
		return nil
	}
	unknown := func(number string) bool {
		digits := onlyDigits(number)
		return len(digits) >= minPhoneDigits && !known(digits)
	}
	var madeUp []string
	f := foldPhones(text)
	for _, match := range folded.FindAllIndex(f.folded, -1) {
		number := string(f.folded[match[0]:match[1]])
		if !unknown(number) {
			continue
		}
		from, to := f.from[match[0]], f.to[match[1]-1]
		if !slices.ContainsFunc(ascii.FindAllString(text[from:to], -1), unknown) &&
			(ordinaryFigure(number, text[:from], text[to:]) || f.knownWithRest(text, match, numbers())) {
			continue
		}
		madeUp = append(madeUp, strings.TrimSpace(text[from:to]))
	}
	return madeUp
}

var (
	phoneGroup = regexp.MustCompile(`\d+`)
	// phoneListSeparator stands between two numbers of a list, not inside one.
	phoneListSeparator = regexp.MustCompile(`\s+[-.~]\s+|\s*\n\s*`)
	// groupedAmount is an amount with its thousands grouped: "1.000", "1 299 000".
	groupedAmount = regexp.MustCompile(`^[1-9]\d{0,2}(?:[ .]\d{3})+$`)
	plainAmount   = regexp.MustCompile(`^(?:0|[1-9]\d{0,4})(?:\.\d{1,2})?$`)
	shortNumber   = regexp.MustCompile(`^\d{1,5}$`)
	// clockOrDay is a time (9.00, 17.30) or a day and month (15.11.) written with a dot.
	clockOrDay = regexp.MustCompile(`^(?:(?:[01]?\d|2[0-4])\.[0-5]\d|(?:0?[1-9]|[12]\d|3[01])\.(?:0?[1-9]|1[0-2])\.?)$`)
	// amountBefore and amountAfter mark a number as a price, a share or an order number.
	amountBefore = regexp.MustCompile(`(?:\p{Sc}\s*|#)$`)
	amountAfter  = regexp.MustCompile(`^[\s\p{Zs}]*[\p{Sc}%]`)
)

// ordinaryFigure reports whether a number found only by folding, with the text before and after it, is
// a date, a price or a range and not a phone number. Every other form is read as a phone number. Two plain
// groups are a range when they rise and neither starts with a zero ("2024–2026", "1000–5000"). A made-up
// hotline that rises too ("1900–2000") reads the same: nothing but a guess tells the two apart, so it is
// shown, as it was before long dashes were read. "1900–1234", which falls, is no range.
func ordinaryFigure(number, before, after string) bool {
	number = strings.TrimPrefix(number, "(")
	for _, layout := range []string{"2006-01-02", "02-01-2006"} {
		if _, err := time.Parse(layout, number); err == nil {
			return true
		}
	}
	marked := amountBefore.MatchString(before) || amountAfter.MatchString(after)
	at := strings.IndexAny(number, "-~")
	if at < 0 {
		return marked && groupedAmount.MatchString(number)
	}
	from, to := strings.TrimSpace(number[:at]), strings.TrimSpace(number[at+1:])
	switch {
	case shortNumber.MatchString(from) && shortNumber.MatchString(to):
		// "100–500", "9–5", "#5731 – 15 items", "1000～5000"; a phone number is not written so.
		if len(from) <= 3 && len(to) <= 3 || min(len(from), len(to)) <= 2 || number[at] == '~' {
			return true
		}
		if from[0] != '0' && to[0] != '0' && amountOf(from) < amountOf(to) {
			return true
		}
	case clockOrDay.MatchString(from) && clockOrDay.MatchString(to):
		return true
	case groupedAmount.MatchString(from) && groupedAmount.MatchString(to):
		// Seven digits or more in groups of three are a price only with a currency sign.
		return amountOf(from) < amountOf(to) && (marked || len(onlyDigits(from)) < minPhoneDigits && len(onlyDigits(to)) < minPhoneDigits)
	}
	return marked && plainAmount.MatchString(from) && plainAmount.MatchString(to) && amountOf(from) < amountOf(to)
}

// amountOf is the value of a groupedAmount, a plainAmount or a shortNumber.
func amountOf(text string) float64 {
	if groupedAmount.MatchString(text) {
		text = onlyDigits(text)
	}
	value, _ := strconv.ParseFloat(text, 64) //nolint:errcheck // every pattern is a number
	return value
}

// knownWithRest reports whether the number at match is one or more known numbers, each whole, and
// fewer than six digits next to them ("0912 345 678 – 24/7"). It is cut only where text breaks a number
// for a reader of ASCII or has a separator of a list, and a known number may miss its first digits (the
// country code) only when nothing stands before it, so an altered number is never taken for a known one.
func (f foldedText) knownWithRest(text string, match []int, numbers []string) bool {
	run := f.folded[match[0]:match[1]]
	type part struct {
		digits string
		cut    bool // whether a number may start here
	}
	var parts []part
	last := 0
	for _, group := range phoneGroup.FindAllIndex(run, -1) {
		cut := last == 0
		if !cut {
			between := text[f.to[match[0]+last-1]:f.from[match[0]+group[0]]]
			cut = strings.IndexFunc(between, func(r rune) bool { return r >= utf8.RuneSelf || !phoneByte(byte(r)) || r == '~' }) >= 0 ||
				phoneListSeparator.Match(run[last:group[0]])
		}
		parts = append(parts, part{string(run[group[0]:group[1]]), cut})
		last = group[1]
	}
	found, rest := false, 0
	for i := 0; i < len(parts); {
		end, digits := 0, ""
		for j := i; j < len(parts) && parts[i].cut; j++ {
			digits += parts[j].digits
			if (j+1 == len(parts) || parts[j+1].cut) && len(digits) >= minPhoneDigits &&
				slices.ContainsFunc(numbers, func(known string) bool { return known == digits || i == 0 && strings.HasSuffix(known, digits) }) {
				end = j + 1
			}
		}
		if end > 0 {
			found, i = true, end
			continue
		}
		rest += len(parts[i].digits)
		i++
	}
	return found && rest < minPhoneDigits
}

// foldPhoneRune is the rune foldPhones writes for r, or -1 when it drops r.
func foldPhoneRune(r rune) rune {
	switch {
	case r < ' ' && !unicode.IsSpace(r) || r == 0x7f:
		return -1
	case r < utf8.RuneSelf:
		return r
	case r == 'ー':
		// The long vowel mark, which Japanese numbers are written with ("０３ー１２３４ー５６７８").
		return '-'
	case r == '\u115f' || r == '\u1160' || r == '\u3164' || r == '\uffa0' || r == '\u2800':
		// The Hangul fillers and the braille blank show nothing.
		return ' '
	case unicode.IsLetter(r):
		if r >= '一' && r <= '零' {
			if d := strings.IndexRune(chineseDigits, r); d >= 0 {
				return '0' + rune(utf8.RuneCountInString(chineseDigits[:d]))
			}
		}
		// Most text outside ASCII is letters (accents, other alphabets): one lookup keeps them.
		return r
	case unicode.IsDigit(r):
		return digitValue(r)
	case unicode.IsSpace(r):
		return ' '
	case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Mn, unicode.Me):
		return -1
	case unicode.Is(unicode.No, r):
		return digitLikeValue(r)
	case r == '〇':
		return '0'
	case strings.ContainsRune("〜～∼", r):
		return '~'
	case unicode.Is(unicode.Pd, r) || strings.ContainsRune("−⁃˗⁻₋➖─━", r):
		return '-'
	case strings.ContainsRune("·・•∙⋅‧٫٬۔。｡", r):
		return '.'
	case strings.ContainsRune("［〔﹝❨❪", r):
		return '('
	case strings.ContainsRune("］〕﹞❩❫", r):
		return ')'
	case unicode.In(r, unicode.Po, unicode.Ps, unicode.Pe, unicode.Sm):
		// Fullwidth and small forms: NFKC makes '＋' '+', '（' '(' and '．' '.'.
		if k := norm.NFKC.String(string(r)); len(k) == 1 && strings.Contains("+().", k) {
			return rune(k[0])
		}
	}
	return r
}

// chineseDigits are the numerals of a number read digit by digit, in order from zero (〇 is no letter).
const chineseDigits = "零一二三四五六七八九"

// digitValue is the ASCII digit of a decimal digit (Unicode Nd). Unicode encodes each script's digits
// as a run of ten from zero, and the runs of unicode.Nd start at a zero, so a digit's value is its
// distance from the start of its run, modulo ten (the mathematical digits are five runs in one).
func digitValue(r rune) rune {
	at := sort.Search(len(nd32), func(i int) bool { return nd32[i].Hi >= uint32(r) })
	if at < len(nd32) && nd32[at].Lo <= uint32(r) {
		return '0' + (r-rune(nd32[at].Lo))%10
	}
	return r
}

// digitLikeValue is the ASCII digit of a symbol that shows one digit (Unicode No with a digit value:
// ² ₃ ④ ⑷ ⒌ ⓿ ❶ ➀ ➊ 🄁), or r itself for any other number such as ½ or ⑩. Old scripts' numerals
// with no zero (Ethiopic, Brahmi) are left as they are: no phone number is written in them.
func digitLikeValue(r rune) rune {
	for _, run := range digitLikeRuns {
		if r >= run.lo && r <= run.hi {
			return run.first + r - run.lo
		}
	}
	return r
}

// digitLikeRuns are runs of No symbols whose digit values count up from first.
var digitLikeRuns = []struct{ lo, hi, first rune }{
	{'²', '³', '2'}, {'¹', '¹', '1'},
	{'⁰', '⁰', '0'}, {'⁴', '⁹', '4'}, // superscript
	{'₀', '₉', '0'}, // subscript
	{'①', '⑨', '1'}, {'⑴', '⑼', '1'}, {'⒈', '⒐', '1'}, {'⓪', '⓪', '0'},
	{'⓵', '⓽', '1'}, {'⓿', '⓿', '0'}, // circled, parenthesized, full stop, double and negative circled
	{'❶', '❾', '1'}, {'➀', '➈', '1'}, {'➊', '➒', '1'}, // dingbats
	{'🄀', '🄀', '0'}, {'🄁', '🄊', '0'}, // digit full stop, digit comma
}

// nd32 is unicode.Nd as one sorted list of 32-bit ranges.
var nd32 = func() []unicode.Range32 {
	var ranges []unicode.Range32
	for _, r := range unicode.Nd.R16 {
		ranges = append(ranges, unicode.Range32{Lo: uint32(r.Lo), Hi: uint32(r.Hi), Stride: uint32(r.Stride)})
	}
	return append(ranges, unicode.Nd.R32...)
}()

// phoneWordRune is a rune of a word that may be one group of a phone number.
func phoneWordRune(r rune) bool {
	f := foldPhoneRune(r)
	return f < 0 || f >= '0' && f <= '9' || strings.ContainsRune("+().~*-", f)
}
