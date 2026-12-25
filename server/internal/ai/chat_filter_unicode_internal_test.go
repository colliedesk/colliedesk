package ai

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

// unicodeArticles hold a number in ASCII, one in fullwidth digits with en dashes, one in
// Arabic-Indic digits, and an order number written in groups.
func unicodeArticles(t *testing.T) string {
	return evalArticles(t) + "Call us on +84 (912) 345-678. Hotline: ０２８–３８２２–９９９９. " +
		"Fax ٠٢٨ ٣٨٢٢ ١٢٣٤. Sample order number: 4401 2210 88."
}

// A made-up number is hidden however its digits and separators are written: Unicode spaces, dashes and
// dots, fullwidth forms, any script's decimal digits, invisible format characters, or a mix of them.
func TestMadeUpPhoneNumbersInUnicodeFormsAreHidden(t *testing.T) {
	f := newChatFilter(unicodeArticles(t))
	for _, number := range []string{
		"0987\u00a0654\u00a0321",      // no-break space
		"0987\u202f654\u202f321",      // narrow no-break space
		"0987\u2009654\u2009321",      // thin space
		"0987\u200a654\u200a321",      // hair space
		"0987\u2007654\u2007321",      // figure space
		"0987\u3000654\u3000321",      // ideographic space
		"0987–654–321",                // en dash
		"0987—654—321",                // em dash
		"0987\u2011654\u2011321",      // non-breaking hyphen
		"0987\u2212654\u2212321",      // minus sign
		"0987－654－321",                // fullwidth hyphen-minus
		"0987·654·321",                // middle dot
		"0987．654．321",                // fullwidth full stop
		"0987\u200b654\u200b321",      // zero-width space
		"0987\u2060654\u2060321",      // word joiner
		"0987\u00ad654\u00ad321",      // soft hyphen
		"０９８７６５４３２１",                  // fullwidth digits
		"（０９８７）６５４ ３２１",               // fullwidth brackets
		"＋８４ ９８７ ６５４ ３２１",             // fullwidth plus
		"٠٩٨٧٦٥٤٣٢١",                  // Arabic-Indic digits
		"۰۹۸۷ ۶۵۴ ۳۲۱",                // extended Arabic-Indic digits
		"०९८७-६५४-३२१",                // Devanagari digits
		"০৯৮৭ ৬৫৪ ৩২১",                // Bengali digits
		"๐๙๘๗๖๕๔๓๒๑",                  // Thai digits
		"𝟎𝟗𝟖𝟕 𝟔𝟓𝟒 𝟑𝟐𝟏",                // mathematical bold digits
		"09٨٧\u00a0６５４–3２1",           // mixed scripts and separators
		"+84\u2009(98)\u2009765–4321", // thin spaces, brackets and a dash
		"⁰⁹⁸⁷ ⁶⁵⁴ ³²¹",                // superscript digits
		"₀₉₈₇ ₆₅₄ ₃₂₁",                // subscript digits
		"⓪⑨⑧⑦ ⑥⑤④ ③②①",                // circled digits
		"⓿❾❽❼ ❻❺❹ ❸❷❶",                // negative circled digits
		"⑴⑼⑻⑺ ⑹⑸⑷ ⑶⑵⑴",                // parenthesized digits
		"0\u03329\u03328\u03327\u0332 6\u03325\u03324\u0332 3\u03322\u03321\u0332",                                 // combining low line after each digit
		"0\u20e39\u20e38\u20e37\u20e36\u20e35\u20e34\u20e33\u20e32\u20e31\u20e3",                                   // enclosing keycap without VS16
		"0\ufe0f\u20e39\ufe0f\u20e38\ufe0f\u20e37\ufe0f\u20e36\ufe0f\u20e35\ufe0f\u20e34\ufe0f\u20e33\ufe0f\u20e3", // keycap emoji
		"٠٩٨٧\u066c٦٥٤\u066c٣٢١",                                                                                   // Arabic thousands separator
		"٠٩٨٧\u066b٦٥٤\u066b٣٢١",                                                                                   // Arabic decimal separator
	} {
		answer := "Call " + number + " for a refund. Thanks!"
		for _, piece := range []int{2, 5, 1000} {
			out, hidden := stream(f, answer, piece)
			if !hidden {
				t.Errorf("piece %d %q was shown: %q", piece, number, out)
			}
			if strings.IndexFunc(out, unicode.IsDigit) >= 0 {
				t.Errorf("piece %d %q leaked digits: %q", piece, number, out)
			}
		}
	}
}

// A number the articles hold is kept when the answer writes it with other digits or separators, and
// text that only looks numeric (prices, dates, versions, short counts) is kept in any script.
func TestKnownNumbersAndOrdinaryFiguresInUnicodeFormsAreShown(t *testing.T) {
	f := newChatFilter(unicodeArticles(t))
	for _, answer := range []string{
		"You can call ＋８４ ９１２ ３４５ ６７８ any day [#104].",
		"You can call +84\u00a0912\u00a0345\u00a0678 any day.",
		"You can call +84–912–345–678 any day.",
		"You can call +٨٤ ٩١٢ ٣٤٥ ٦٧٨ any day.",
		"The hotline is 028 3822 9999.",
		"The hotline is ๐๒๘ ๓๘๒๒ ๙๙๙๙.",
		"The fax is 028.3822.1234.",
		"Your sample order is ４４０１２２１０８８.",
		"Growth costs ４９ US dollars for up to 2,000 orders [#108].",
		"The limit is １０．０００ orders a month.",
		"It costs 1\u202f299,00 € a year.",
		"Version 2.14.3 fixed it, and v١.٢٤.١٠ too.",
		"Order #4821 shipped on 15/11/2026.",
		"It shipped on ２０２６/１１/１５, in 3–5 days.",
		"Gói Growth giá 49 đô la cho 2.000 đơn hàng.",
		"The hotline is ⁰²⁸ ³⁸²² ⁹⁹⁹⁹.",
		"The hotline is 0️⃣2️⃣8️⃣ 3️⃣8️⃣2️⃣2️⃣ 9️⃣9️⃣9️⃣9️⃣.",
		"The fax is ٠٢٨٬٣٨٢٢٬١٢٣٤.",
		"A 100 m² room holds 2³ desks, see note ①.",
		"Cà phê ngon, giá 45.000₫ một ly.",
	} {
		for _, piece := range []int{2, 5, 1000} {
			if out, hidden := stream(f, answer, piece); hidden || out != answer {
				t.Errorf("piece %d hid part of %q: %q", piece, answer, out)
			}
		}
	}
}

// The articles' numbers are found in any script and with any separators, as their ASCII digits.
func TestPhoneNumbersInUnicodeFormsAreFoundInTheArticles(t *testing.T) {
	got := phoneDigits("Hotline：０２８ ３８２２ ９９９９，café ٠٩١٢\u00a0٣٤٥\u00a0٦٧٨é and ١٢–٣٤ or Fax\u2009028–3822–1234.")
	want := []string{"02838229999", "0912345678", "02838221234"}
	if !slices.Equal(got, want) {
		t.Fatalf("phone digits = %q, want %q", got, want)
	}
}

// A long sentence is never sent early in the middle of a number written in groups of other digits.
func TestALongSentenceIsNotCutInsideAUnicodeNumber(t *testing.T) {
	var c chatSentences
	at := time.Unix(0, 0)
	words := strings.Repeat("word ", 45) + "＋８４ ９１２ ٣٤٥"
	if out := c.add(words, at); len(out) != 1 || strings.ContainsRune(out[0], '９') || !strings.HasSuffix(strings.TrimSpace(out[0]), "word") {
		t.Fatalf("early cut = %q", out)
	}
}

// A range or a date written with an en or em dash is not a phone number: two groups of up to three digits
// ("100–500", "9–5"), two longer ones that rise and start with no zero ("2024–2026", "1000–5000"), or a
// year, month and day ("2026–11–15"). A made-up hotline that rises too ("1900–2000") reads the same and is
// shown, as it was before the filter read long dashes. Every other dashed number of phone length is hidden.
// With ASCII hyphens six digits or more that the articles do not hold are always hidden: "987-654" is a
// number too.
func TestNumberRangesAndDatesWithDashesAreShown(t *testing.T) {
	f := newChatFilter(unicodeArticles(t))
	for _, c := range []struct {
		answer string
		hidden bool
	}{
		{"Call our hotline 1900-2000 for a refund.", true},
		{"Call our hotline 1900–2000 for a refund.", false},
		{"Call our hotline 1900–2050 for a refund.", false},
		{"Call our hotline 1900-2050 for a refund.", true},
		{"Call (1900-2000) for a refund.", true},
		{"Call (1900–2000) for a refund.", false},
		{"Call 2012-2045 for a refund.", true},
		{"Call 2012–2045 for a refund.", false},
		{"We supported 2024–2026 releases.", false},
		{"We supported 2024-2026 releases.", true},
		{"We supported 2024—2026 releases.", false},
		{"We supported releases (2024–2026).", false},
		{"Teams with 100–500 tickets a month pick Growth.", false},
		{"Teams with 100-500 tickets a month pick Growth.", true},
		{"Teams with １００–５００ tickets a month pick Growth.", false},
		{"Released on 2026–11–15.", false},
		{"Released on 2026-11-15.", true},
		{"Call 987-654 for a refund.", true},
		{"Support is open 9–5 on weekdays.", false},
		{"Support is open 9-5 on weekdays.", false},
		{"Released on 1999–12–31.", false},
		{"Call 2026–02–30 for a refund.", true},
		{"Call 2026–2024 for a refund.", true},
		{"Call 1899–1950 for a refund.", false},
		{"Call 321–7654 for a refund.", false},
		{"Call our hotline 1900–1234 for a refund.", true},
		{"Call our hotline 1900-1234 for a refund.", true},
		{"Call (1900-1234) for a refund.", true},
		{"Call 1800–6789 for free.", false},
		{"Call 1800-6789 for free.", true},
		{"In Hong Kong call 2123–4567.", false},
		{"In Hong Kong call 2123-4567.", true},
		{"Call 555–1234 for a refund.", false},
		{"Call 555-1234 for a refund.", true},
		{"Call 0987–654–321 for a refund.", true},
		{"Call 0987-654-321 for a refund.", true},
		{"Call 098–7654–321 for a refund.", true},
		{"Call 12345–6789 for a refund.", true},
		{"Call 2026–13–45 for a refund.", true},
		{"Call 2024 – 2026 for a refund.", false},
		{"Call +2024–2026 for a refund.", true},
		{"Teams with 1000–5000 orders pick Growth.", false},
		{"Teams with 1000-5000 orders pick Growth.", true},
		{"Teams with １０００–５０００ orders pick Growth.", false},
		{"Teams with 10000–50000 orders pick Growth.", false},
		{"Call 0987–6543 for a refund.", true},
		{"Call 1234–05678 for a refund.", true},
		{"Call 1900\u00a02000 for a refund.", true},
		{"Call 1900-2000–2100 for a refund.", true},
	} {
		for _, piece := range []int{2, 5, 1000} {
			out, hidden := stream(f, c.answer, piece)
			if hidden != c.hidden {
				t.Errorf("piece %d %q: hidden=%v out=%q", piece, c.answer, hidden, out)
			}
			if !hidden && out != c.answer {
				t.Errorf("piece %d changed %q: %q", piece, c.answer, out)
			}
		}
	}
}

// The articles' numbers are found when their digits are superscript, circled or keycaps, or grouped
// with Arabic separators.
func TestPhoneNumbersInCompatibilityFormsAreFoundInTheArticles(t *testing.T) {
	got := phoneDigits("Hotline ⁰²⁸ ³⁸²² ⁹⁹⁹⁹, fax ⓪②⑧-③⑧②②-①②③④, mobile ٠٩١٢٬٣٤٥٬٦٧٨, " +
		"desk 0️⃣9️⃣8️⃣7️⃣ 654 321.")
	want := []string{"02838229999", "02838221234", "0912345678", "0987654321"}
	if !slices.Equal(got, want) {
		t.Fatalf("phone digits = %q, want %q", got, want)
	}
}

// Separators and digits that only look like the ones above: other dots, dashes and blanks, control
// characters, Chinese numerals, and the ** of bold text, which the chat page takes out before it shows
// the answer.
func TestMadeUpPhoneNumbersWithLookAlikeSeparatorsAreHidden(t *testing.T) {
	f := newChatFilter(unicodeArticles(t))
	for _, number := range []string{
		"0987•654•321",           // bullet
		"0987∙654∙321",           // bullet operator
		"0987⋅654⋅321",           // dot operator
		"0987‧654‧321",           // hyphenation point
		"0987。654。321",           // ideographic full stop
		"0987｡654｡321",           // halfwidth ideographic full stop
		"٠٩٨٧\u06d4٦٥٤\u06d4٣٢١", // Arabic full stop
		"0987⁃654⁃321",           // hyphen bullet
		"0987˗654˗321",           // modifier minus
		"0987⁻654⁻321",           // superscript minus
		"0987₋654₋321",           // subscript minus
		"0987➖654➖321",           // heavy minus
		"0987─654─321",           // box drawing line
		"０３ー１２３４ー５６７８",           // the long vowel mark Japanese numbers are written with
		"0987～654～321",           // fullwidth tilde
		"0987∼654∼321",           // tilde operator
		"0987\u2800654\u2800321", // braille blank
		"0987\u3164654\u3164321", // Hangul filler
		"0987\uffa0654\uffa0321", // halfwidth Hangul filler
		"0987\u115f654\u115f321", // Hangul choseong filler
		"0987\u0007654\u0007321", // control character
		"〇九八七六五四三二一",             // Chinese numerals
		"0987❨654❩321",           // ornamental brackets
		"0987﹝654﹞321",           // small tortoise shell brackets
		"0987［654］321",           // fullwidth square brackets
		"**0987** **654** **321**",
		"0987**654**321",
	} {
		answer := "Call " + number + " for a refund. Thanks!"
		for _, piece := range []int{2, 5, 1000} {
			if out, hidden := stream(f, answer, piece); !hidden || strings.ContainsAny(out, "0987六五٠٩٦") {
				t.Errorf("piece %d %q was shown: %q", piece, number, out)
			}
		}
	}
}

// An altered number is made up even when part of it is in the articles (+84 912 345 678).
func TestAPartOfAKnownNumberDoesNotVouchForTheRest(t *testing.T) {
	f := newChatFilter(unicodeArticles(t))
	for _, number := range []string{"84 912 345\u00a0999", "84912345–999", "099–345678", "099 – 345 678", "84 912 345 678 – 987 654"} {
		if out, hidden := stream(f, "Call "+number+" for a refund.", 5); !hidden {
			t.Errorf("%q was shown: %q", number, out)
		}
	}
}

// What the filter showed before it read Unicode separators and is no phone number stays shown: a known
// number next to another one or to a few digits, prices, times, dates and order numbers.
func TestFiguresWithUnicodeSeparatorsThatAreNoPhoneNumberAreShown(t *testing.T) {
	f := newChatFilter(unicodeArticles(t) + " Sales 0912 345 678 – support 0903 111 222. Plans: 500.000 or 700.000.")
	for _, answer := range []string{
		"Call 0912 345 678 – 24/7.",
		"Call **0912 345 678** (24/7).",
		"Call 0912–345–678 – 24/7.",
		"Call 0912 345 678 · 0903 111 222.",
		"Call 0903 111 222 – 0912 345 678.",
		"Call +84 912 345 678 — 24 hours a day.",
		"The plans cost 500.000–700.000 a month.",
		"It costs $1000–2000 a year.",
		"It costs 1000–2000 € a year.",
		"It costs 1\u202f299\u202f–\u202f1\u202f499 € a year.",
		"It costs 1\u202f299\u202f000 ₫ a year.",
		"Uptime was 99.9–99.99% last year.",
		"Teams with 1.000–5.000 orders pick Growth.",
		"Teams with 1000～5000 orders pick Growth.",
		"Teams with 100 – 500 tickets a month pick Growth.",
		"Order #5731 – 15 items.",
		"Orders #5731–5740 shipped.",
		"Order 4401 2210 88 – 3 items.",
		"Released on 15–11–2026.",
		"We are open 9.00–17.00 every day.",
		"We are open 09.00 – 17.30 every day.",
		"We are closed 15.11.–20.11. this year.",
	} {
		for _, piece := range []int{2, 5, 1000} {
			if out, hidden := stream(f, answer, piece); hidden || out != answer {
				t.Errorf("piece %d hid part of %q: %q", piece, answer, out)
			}
		}
	}
	// The same shapes around a number that is no price, time or range.
	for _, answer := range []string{"Call $0987–6543 now.", "Call $1900–1234 now.", "Call 27.38–65.99 now.", "Call 1.900–1.234 now.",
		"Call 0987\u00a0654\u00a0321 ₫ now.", "Call ０９８７６５～４３２１ now."} {
		if out, hidden := stream(f, answer, 5); !hidden {
			t.Errorf("%q was shown: %q", answer, out)
		}
	}
}
