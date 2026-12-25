package store

import "testing"

func TestReplyPrefixesDoNotMakeTopics(t *testing.T) {
	for subject, want := range map[string]string{
		"Re: Where is my parcel":             "Where is my parcel",
		"RE: Re: FW: Where is my parcel":     "Where is my parcel",
		"Fwd: Re[2]: Hoá đơn sai":            "Hoá đơn sai",
		"AW: WG: Rechnung":                   "Rechnung",
		"TR: SV: Antw: Rif: facture":         "facture",
		"Re:":                                "Re:",
		"Help":                               "Help",
		"Order: 12 is late":                  "Order: 12 is late",
		"  Re：  Full-width colon question  ": "Full-width colon question",
	} {
		if got := withoutReplyPrefixes(subject); got != want {
			t.Errorf("withoutReplyPrefixes(%q) = %q, want %q", subject, got, want)
		}
	}
}
