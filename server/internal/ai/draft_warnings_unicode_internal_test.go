package ai

import (
	"testing"
)

// numberWarnings are the numbers draftWarnings lists for reply.
func numberWarnings(reply string, c draftContext) []string {
	var out []string
	for _, w := range draftWarnings(reply, c) {
		if w.Kind == "number" {
			out = append(out, w.Value)
		}
	}
	return out
}

// A made-up number is listed however its digits and separators are written, as the draft writes it.
func TestADraftWarnsOfAMadeUpNumberInUnicodeForms(t *testing.T) {
	c := draftContext{subject: "Refund", threadText: "Customer: where is my refund?"}
	for _, number := range []string{
		"0987\u00a0654\u00a0321", // no-break space
		"0987\u202f654\u202f321", // narrow no-break space
		"0987\u2009654\u2009321", // thin space
		"0987\u3000654\u3000321", // ideographic space
		"0987\u2013654\u2013321", // en dash
		"0987\u2212654\u2212321", // minus sign
		"0987\u00b7654\u00b7321", // middle dot
		"0987\u200b654\u200b321", // zero-width space
		"0987\u00ad654\u00ad321", // soft hyphen
		"\uff10\uff19\uff18\uff17\uff16\uff15\uff14\uff13\uff12\uff11",                                             // fullwidth digits
		"\uff0b\uff18\uff14 \uff19\uff18\uff17 \uff16\uff15\uff14 \uff13\uff12\uff11",                              // fullwidth plus and digits
		"\u0660\u0669\u0668\u0667\u0666\u0665\u0664\u0663\u0662\u0661",                                             // Arabic-Indic digits
		"\u0966\u096f\u096e\u096d-\u096c\u096b\u096a-\u0969\u0968\u0967",                                           // Devanagari digits
		"\U0001d7ce\U0001d7d7\U0001d7d6\U0001d7d5 \U0001d7d4\U0001d7d3\U0001d7d2 \U0001d7d1\U0001d7d0\U0001d7cf",   // mathematical bold digits
		"09\u0668\u0667\u00a0\uff16\uff15\uff14\u20133\uff121",                                                     // mixed scripts and separators
		"⁰⁹⁸⁷ ⁶⁵⁴ ³²¹",                                                                                             // superscript digits
		"₀₉₈₇ ₆₅₄ ₃₂₁",                                                                                             // subscript digits
		"⓪⑨⑧⑦ ⑥⑤④ ③②①",                                                                                             // circled digits
		"0\u03329\u03328\u03327\u0332 6\u03325\u03324\u0332 3\u03322\u03321\u0332",                                 // combining low line after each digit
		"0\ufe0f\u20e39\ufe0f\u20e38\ufe0f\u20e37\ufe0f\u20e36\ufe0f\u20e35\ufe0f\u20e34\ufe0f\u20e33\ufe0f\u20e3", // keycap emoji
		"٠٩٨٧\u066c٦٥٤\u066c٣٢١",                                                                                   // Arabic thousands separator
		"0987–654–321",                                                                                             // a dashed number of phone length
		"12345-6789",                                                                                               // a dashed run that is no range
		"0987-654-321",                                                                                             // the same with ASCII hyphens
		"1900–1234",                                                                                                // a hotline in four and four digits
		"1900-1234",
		"1800-6789",
		"2123-4567",
		"555-1234",
		"1900-2000",
		"1900-2050",
		"2012-2045",
		"2024-2026",
		"1000-5000",
		"100-500", // six digits with ASCII hyphens are always listed
		"2026-11-15",
		"0987•654•321",     // bullets
		"０３ー１２３４ー５６７８",     // the long vowel mark
		"〇九八七六五四三二一",       // Chinese numerals
		"０９８７（６５４）３２１",     // fullwidth brackets
		"0987～654～321",     // fullwidth tildes
		"0987 **654** 321", // bold text
	} {
		got := numberWarnings("Call "+number+" for a refund. Thanks!", c)
		if len(got) != 1 || got[0] != number {
			t.Errorf("%q: number warnings = %q, want [%q]", number, got, number)
		}
	}
}

// A made-up hotline in brackets is listed like one without them.
func TestADraftWarnsOfAMadeUpHotlineInBrackets(t *testing.T) {
	c := draftContext{subject: "Refund", threadText: "Customer: where is my refund?"}
	for _, reply := range []string{"Call (1900-2000) for a refund.", "Call (1900–1234) for a refund."} {
		if got := numberWarnings(reply, c); len(got) != 1 {
			t.Errorf("%q: number warnings = %q, want one", reply, got)
		}
	}
}

// A number the conversation holds is not listed when the draft writes it with other digits or
// separators, in either direction.
func TestADraftDoesNotWarnOfAKnownNumberInAnotherForm(t *testing.T) {
	c := draftContext{subject: "Order ４４０１ ２２１０ ８８",
		threadText: "Customer: call me on +84 912 345 678 or at the office on ٠٢٨ ٣٨٢٢ ٩٩٩٩.",
		prompt:     "mention the hotline 028 3822 1234"}
	for _, reply := range []string{
		"We will call you on ＋８４ ９１２ ３４５ ６７８ today.",
		"We will call you on +84 912 345 678 today.",
		"We will call you on +٨٤ ٩١٢ ٣٤٥ ٦٧٨ today.",
		"We will call the office on 028 3822 9999.",
		"We will call the office on 028–3822–9999.",
		"Our hotline is 028 3822 1234.",
		"Our hotline is ０２８．３８２２．１２３４.",
		"Your order 4401221088 ships today.",
		"Your order 4401 2210 88 ships today.",
	} {
		if got := numberWarnings(reply, c); len(got) != 0 {
			t.Errorf("%q: number warnings = %q, want none", reply, got)
		}
	}
}

// Text that only looks numeric (prices, dates, versions, short order numbers) is not listed in any script.
func TestADraftDoesNotWarnOfOrdinaryFiguresInUnicodeForms(t *testing.T) {
	c := draftContext{subject: "Plans", threadText: "Customer: what does Growth cost?"}
	for _, reply := range []string{
		"Growth costs ４９ US dollars for up to 2,000 orders.",
		"The limit is １０．０００ orders a month.",
		"It costs 1 299,00 € a year.",
		"Version 2.14.3 fixed it, and v١.٢٤.١٠ too.",
		"Order #4821 shipped on 15/11/2026.",
		"Order #４８２１ shipped on ２０２６/１１/１５, in 3–5 days.",
		"Teams with 100–500 tickets a month pick Growth.",
		"It was released on 2026–11–15.",
		"We supported 2024–2026 releases.",
		"Teams with 1000–5000 orders pick Growth.",
		"Support is open 9–5 on weekdays.",
		"Support is open 9-5 on weekdays.",
		"A 100 m² room holds 2³ desks, see note ①.",
		"It shipped on １５.１１, at 10:30.",
		"Gói Growth giá 49 đô la cho 2.000 đơn hàng.",
	} {
		if got := numberWarnings(reply, c); len(got) != 0 {
			t.Errorf("%q: number warnings = %q, want none", reply, got)
		}
	}
}

// A number the team's procedure or a lookup's answer holds has a source, in whatever form it is written
// there. What a draft says next to a known number stays unlisted, as before.
func TestADraftDoesNotWarnOfANumberAProcedureOrALookupHoldsInAnotherForm(t *testing.T) {
	c := draftContext{subject: "Refund", threadText: "Customer: where is my refund? Call me on 0912 345 678.",
		procedure: &draftProcedure{procedureText: procedureText{steps: "Give the refund line, ０２８–３８２２–９９９９."}}, looked: []string{`{"parcel":"٤٤٠١٢٢١٠٨٨"}`}}
	for _, reply := range []string{
		"Call the refund line on 028 3822 9999.",
		"Call the refund line on 028–3822–9999 – 24/7.",
		"Your parcel is 4401221088.",
		"Your parcel is 4401\u00a02210\u00a088.",
		"We call you on 0912 345 678 – 2 tries at most.",
		"It costs $1000–2000 a year.",
	} {
		if got := numberWarnings(reply, c); len(got) != 0 {
			t.Errorf("%q: number warnings = %q, want none", reply, got)
		}
	}
	if got := numberWarnings("Your parcel is ４４０１２２１０９９.", c); len(got) != 1 {
		t.Errorf("a parcel no lookup answered: number warnings = %q, want one", got)
	}
}

// Auto-send sends only a draft with no warning, so a number listed before the check read Unicode is always
// listed still: the shapes the reader lets through (a range, a date, a known number next to a few digits)
// count only for what plain ASCII does not show.
func TestADraftStillWarnsOfEveryNumberTheASCIICheckLists(t *testing.T) {
	c := draftContext{subject: "Refund", threadText: "Customer: call me on 0912 345 678. I sent ０９８７ kg, ６５４ boxes and ３２１ pallets."}
	for _, reply := range []string{
		"Call 1900-2000 for a refund.",
		"We supported 2024-2026 releases.",
		"Teams with 1000-5000 orders pick Growth.",
		"Teams with 100-500 tickets pick Growth.",
		"Released on 2026-11-15.",
		"Call 1900-2000 – 24/7.",
		"Call 1900-2000–2100 now.",
		"Call 2024–2026 or 1900-2000.",
		"Call 0912 345 678 – 1900-2000.",
		"Call 100000–500000 now.",
		"It costs $1000-2000 a year.",
		"Call **1900-2000** now.",
		"Call 0987 654 321 now.", // digits of three amounts the customer wrote, not a number they gave
	} {
		if got := numberWarnings(reply, c); len(got) == 0 {
			t.Errorf("%q: no number warning, so auto-send would send it", reply)
		}
	}
}

// Amounts a customer lists one per line in another script are three amounts, whatever ends the lines.
func TestAmountsOnSeparateLinesDoNotVouchForANumber(t *testing.T) {
	for _, lineEnd := range []string{"\n", "\r\n", "\r", "\u2028", "\u2029", "\u0085", "\v"} {
		c := draftContext{subject: "Order", threadText: "Customer: my order:" + lineEnd + "０９８７" + lineEnd + "６５４" + lineEnd + "３２１"}
		if got := numberWarnings("Call 0987 654 321 now.", c); len(got) == 0 {
			t.Errorf("line end %q: no number warning, so auto-send would send it", lineEnd)
		}
	}
	// A number the customer wrote on one line is still known.
	c := draftContext{subject: "Call", threadText: "Customer: hello\n０９８７ ６５４ ３２１\nthanks"}
	if got := numberWarnings("We will call 0987 654 321.", c); len(got) != 0 {
		t.Errorf("a number the customer gave is listed: %v", got)
	}
}
