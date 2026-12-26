package ai

import (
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

// A made-up number is hidden however its digits and separators are written: Unicode spaces and dashes,
// fullwidth forms, any script's decimal digits, characters that do not show, or a mix of them.
func TestMadeUpPhoneNumbersInUnicodeFormsAreHidden(t *testing.T) {
	f := newChatFilter(unicodeArticles(t))
	for _, number := range []string{
		"0987\u00a0654\u00a0321",      // no-break space
		"0987\u202f654\u202f321",      // narrow no-break space
		"0987\u2009654\u2009321",      // thin space
		"0987\u2007654\u2007321",      // figure space
		"0987\u3000654\u3000321",      // ideographic space
		"0987–654–321",                // en dash
		"0987—654—321",                // em dash
		"0987\u2011654\u2011321",      // non-breaking hyphen
		"0987\u2212654\u2212321",      // minus sign
		"0987－654－321",                // fullwidth hyphen-minus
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
		"๐๙๘๗๖๕๔๓๒๑",                  // Thai digits
		"𝟎𝟗𝟖𝟕 𝟔𝟓𝟒 𝟑𝟐𝟏",                // mathematical bold digits
		"𝟘𝟡𝟠𝟟 𝟞𝟝𝟜 𝟛𝟚𝟙",                // mathematical double-struck digits
		"09٨٧\u00a0６５４–3２1",           // mixed scripts and separators
		"+84\u2009(98)\u2009765–4321", // thin spaces, brackets and a dash
		"1900\u00a02000",              // two groups of a hotline
		"+987\u00a0654\u00a0321",      // no amount has a plus
		"(987)\u00a0654\u00a0321",
		"987\u00a0654\u00a0321.4455",
		"1900\u20112000", // the same with a non-breaking hyphen
		"(098)–765–4321", // brackets beside a long dash
		"+1–(415)–555–0123",
		"（０９８）–７６５–４３２１",
		"0987–65–43",             // no such month
		"0987\u05be654\u05be321", // Hebrew maqaf
		"0987\u301c654\u301c321", // wave dash
		"0987\u1806654\u1806321", // Mongolian hyphen
		"0987\ufe58654\ufe58321", // small em dash
		"0987\ufe0f654\ufe0f321", // variation selector
		"0987\u034f654\u034f321", // combining grapheme joiner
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

// A number the articles hold is shown when the answer writes it with other digits or separators.
func TestKnownNumbersInUnicodeFormsAreShown(t *testing.T) {
	shown(t, newChatFilter(unicodeArticles(t)), []string{
		"You can call ＋８４ ９１２ ３４５ ６７８ any day [#104].",
		"You can call +84\u00a0912\u00a0345\u00a0678 any day.",
		"You can call +84–912–345–678 any day.",
		"You can call +٨٤ ٩١٢ ٣٤٥ ٦٧٨ any day.",
		"The hotline is 028 3822 9999.",
		"The hotline is ๐๒๘ ๓๘๒๒ ๙๙๙๙.",
		"The fax is 028.3822.1234.",
		"Your sample order is ４４０１２２１０８８.",
		"The limit is １０．０００ orders a month.",
	})
}

// Whatever is no phone number and was shown before the filter read Unicode stays shown: list markers and
// footnotes beside a known number, prices, amounts, ranges, dates, times and versions.
func TestOrdinaryTextWithUnicodeAroundFiguresIsShown(t *testing.T) {
	articles := unicodeArticles(t) + " Sales 0912 345 678, support 028 3822 9999. Plans: 19.00 USD and 49.00 USD, 100,000 emails."
	shown(t, newChatFilter(articles), []string{
		"1️⃣ 0912 345 678",
		"① 0912 345 678",
		"1. Hotline\n1️⃣ 0912 345 678\n2️⃣ 028 3822 9999",
		"Call 0912 345 678 ① or 028 3822 9999 ②.",
		"Call 0912 345 678¹ for help.",
		"Call 0912 345 678 · 028 3822 9999.",
		"Call 0912 345 678 – 24/7.",
		"Call 0912 345 678 – 8.00–17.30 every day.",
		"Call 0912 345 678 — 24 hours a day.",
		"Plans cost 19.00–49.00 USD a month.",
		"Plans cost USD 19.00–49.00 a month.",
		"Plans cost €19.00–49.00 a month.",
		"It costs $1000–2000 a year.",
		"You get 100\u00a0000 emails a month.",
		"It costs 1\u202f299\u202f000 ₫ a year.",
		"It costs 1\u202f299\u202f–\u202f1\u202f499 € a year.",
		"It costs 1\u202f299,00 € a year.",
		// Beside a list mark or a bracket, or with decimals; the articles do not hold these amounts.
		"- 1\u202f188\u202f000 ₫ a year",
		"1) 250\u00a0000 emails a month",
		"Growth costs 99\u202f000 ₫ a month (1\u202f188\u202f000 ₫ a year).",
		"Pro costs 1\u202f388.00 USD a year.",
		"Pro costs (1\u202f388.50 USD) a year.",
		"Teams of 1–10 · 11–50 · 51–200 agents.",
		"Packs of 10 · 25 · 50 · 100 seats.",
		"Versions 2.14.3–2.15.0 are affected.",
		"We supported 2024–2026 releases.",
		"Teams with 1000–5000 orders pick Growth.",
		"Teams with １０００–５０００ orders pick Growth.",
		"Teams with 1.000–5.000 orders pick Growth.",
		"Orders #5731–5740 shipped.",
		"Released on 2026–11–15.",
		"Released on 15–11–2026.",
		"Growth is out (2026–11–15).",
		"We are open 09.00 – 17.30 every day.",
		"We are closed 15.11.–20.11. this year.",
		"It shipped on ２０２６/１１/１５, in 3–5 days.",
		"A 100 m² room holds 2³ desks.",
	})
}

// Figures the articles hold are shown when the answer joins them with Unicode characters, also when read
// together they look like one long number.
func TestFiguresFromTheArticlesJoinedWithUnicodeAreShown(t *testing.T) {
	articles := "Hotline (028)–3822–7777, open 24/7. Growth has 100,000 emails for $299.50. Plans of 10, 50 and 200 seats. " +
		"Released on November 15, 2026 at 09:00. Version 2.14.3, 2.15.0."
	shown(t, newChatFilter(articles), []string{
		"Call 028 3822 7777.",
		"Call 028\u00a03822\u00a07777\u00a024/7.",
		"Call 028–3822–7777\u00a0(24/7).",
		"Growth (100\u00a0000 emails)",
		"- 100\u00a0000 emails a month",
		"Choose 10–50–200 seats.",
		"Released on 2026\u201111\u201115.",
		"Released on ٢٠٢٦-١١-١٥.",
	})
	// Some of a made-up number's groups being in the articles is not enough.
	if out, hidden := stream(newChatFilter(articles), "Call 028\u00a03822\u00a01234.", 5); !hidden {
		t.Errorf("a changed number was shown: %q", out)
	}
	if out, hidden := stream(newChatFilter(articles+" 09 87 65 43 21"), "Call 21\u00a043\u00a065\u00a087\u00a009.", 5); !hidden {
		t.Errorf("a number of short groups was shown: %q", out)
	}
}

// shown fails when an answer the end user should read whole is hidden or changed.
func shown(t *testing.T, f *chatFilter, answers []string) {
	t.Helper()
	for _, answer := range answers {
		for _, piece := range []int{2, 5, 1000} {
			if out, hidden := stream(f, answer, piece); hidden || out != answer {
				t.Errorf("piece %d hid part of %q: %q", piece, answer, out)
			}
		}
	}
}

// A long sentence is never sent early in the middle of a number written in groups of other digits.
func TestALongSentenceIsNotCutInsideAUnicodeNumber(t *testing.T) {
	var c chatSentences
	at := time.Unix(0, 0)
	words := strings.Repeat("word ", 45) + "＋８４ ９１２\u00a0٣٤٥"
	if out := c.add(words, at); len(out) != 1 || strings.ContainsRune(out[0], '９') || !strings.HasSuffix(strings.TrimSpace(out[0]), "word") {
		t.Fatalf("early cut = %q", out)
	}
}

// An altered number is made up even when part of it is in the articles (+84 912 345 678).
func TestAPartOfAKnownNumberDoesNotVouchForTheRest(t *testing.T) {
	f := newChatFilter(unicodeArticles(t))
	for _, number := range []string{"84 912 345\u00a0999", "+84\u00a0912\u00a0345\u00a0999", "84–912–345–999"} {
		if out, hidden := stream(f, "Call "+number+" for a refund.", 5); !hidden {
			t.Errorf("%q was shown: %q", number, out)
		}
	}
}
